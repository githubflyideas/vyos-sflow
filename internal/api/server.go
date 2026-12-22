// Package api serves the JSON API and the embedded web UI.
package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/githubflyideas/vyos-sflow/internal/tlscert"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/auth"
	"github.com/githubflyideas/vyos-sflow/internal/collector"
	"github.com/githubflyideas/vyos-sflow/internal/dnsres"
	"github.com/githubflyideas/vyos-sflow/internal/pipeline"

	"github.com/githubflyideas/vyos-sflow/internal/store"
)

// Server wires the API together.
type Server struct {
	routes []string // the API routes, as "METHOD /path", set by Handler
	Store  *store.Store
	Pipe   *pipeline.Pipeline
	Col    *collector.Collector

	DNS *dnsres.Resolver

	Static    fs.FS
	Version   string
	BuildKind string // "official" for what we release, "community" otherwise
	// Cert describes the certificate the web UI is served with, nil over
	// plain HTTP. The settings page shows its fingerprint so somebody can
	// check the one their browser warned about.
	Cert     *tlscert.Info
	Demo     bool
	Users    map[string]string          // fixed passwords (tests)
	Check    func(user, pw string) bool // login check; replaces Users when set
	Exists   func(user string) bool     // whether a user still exists; signed-in sessions of deleted users end
	LocalTok string                     // token for the TUI on this machine
	// APITok and APITokRO are the persistent API tokens for scripts, kept
	// in the data directory (api-token, api-token-readonly). The first
	// may do everything the local token may; the second may only read.
	// Either may be empty, which disables it.
	APITok   string
	APITokRO string
	// Accounts is the password file: changing passwords and managing users
	// from the web UI. Nil in tests and when it does not apply.
	Accounts *auth.FileChecker

	Started time.Time
	DataDir string
	// Listen is the UDP collectors, for the first-run guide on Overview.
	Listen []ListenInfo

	mu        sync.Mutex
	cleanupMu sync.Mutex // serializes history deletion and device release
	sessions  map[string]session
	fails     failLimiter
	rates     rates
}

// A session lasts sessionIdle after its last use and never longer than
// sessionMax after sign-in: used every day, a stolen cookie still stops
// working within a week. A user has at most sessionsPerUser at a time; a
// new sign-in beyond that ends the oldest.
const (
	sessionIdle     = 12 * time.Hour
	sessionMax      = 7 * 24 * time.Hour
	sessionsPerUser = 32
)

type session struct {
	user    string
	exp     time.Time
	created time.Time
	// mustChange: signed in with the default password; only changing it
	// is allowed until then
	mustChange bool
}

type ctxKey struct{}

// userOf returns the signed-in user of a request ("" for the TUI token).
func userOf(r *http.Request) string {
	u, _ := r.Context().Value(ctxKey{}).(string)
	return u
}

// localKey marks a request that arrived on this machine's own token
// rather than as a signed-in user: the TUI, and the subcommands that
// read the data directory. It is a key of its own rather than a reserved
// user name, so no account can be named to impersonate it.
type localKey struct{}

// local reports whether the request carries this machine's token.
func local(r *http.Request) bool {
	v, _ := r.Context().Value(localKey{}).(bool)
	return v
}

// tierKey carries which API token tier a request arrived on: "read_write"
// or "read_only". It is absent for a signed-in user.
type tierKey struct{}

// tokenTier reports the request's token tier, "" for a signed-in user.
func tokenTier(r *http.Request) string {
	v, _ := r.Context().Value(tierKey{}).(string)
	return v
}

// apiPath is the request path with the version prefix taken off, so a
// check written against /api/... holds for /api/v1/... too.
func apiPath(r *http.Request) string {
	if rest, ok := strings.CutPrefix(r.URL.Path, "/api/v1/"); ok {
		return "/api/" + rest
	}
	return r.URL.Path
}

// allowedBeforeChange are the calls a session that must change its
// password may make.
var allowedBeforeChange = map[string]bool{"/api/me": true, "/api/password": true, "/api/status": true}

const cookieName = "t66s"

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	s.sessions = map[string]session{}
	if s.Started.IsZero() {
		s.Started = time.Now()
	}
	if s.Pipe != nil && s.Col != nil {
		go s.sampleRates()
	}
	mux := http.NewServeMux()
	s.routes = nil
	var registered []string
	// route registers an API route under both /api/v1/... and the older
	// /api/... spelling, so scripts written against either keep working.
	// s.routes keeps the canonical /api/v1 form: it is the list the API
	// description is held equal to.
	route := func(pattern string, h http.Handler) {
		method, path, _ := strings.Cut(pattern, " ")
		v1 := method + " /api/v1" + strings.TrimPrefix(path, "/api")
		s.routes = append(s.routes, v1)
		registered = append(registered, pattern, v1)
		mux.Handle(pattern, h)
		mux.Handle(v1, h)
	}
	route("POST /api/login", s.sameOriginOnly(s.login))
	route("POST /api/logout", s.sameOriginOnly(s.logout))

	mux.HandleFunc("GET /logo", s.logo)
	route("GET /api/loginhint", http.HandlerFunc(s.loginHint))
	mux.HandleFunc("GET /tls.crt", s.certDownload)
	api := func(pattern string, h http.HandlerFunc) { route(pattern, s.auth(h)) }
	// adminAPI is api plus the administrator check. The permission belongs
	// in this table rather than inside each handler: a new route's gate is
	// then a decision someone makes while writing the route down, instead
	// of one they can forget to make at all.
	adminAPI := func(pattern string, h http.HandlerFunc) { api(pattern, s.adminOnly(h)) }
	api("GET /api/status", s.status)
	api("GET /api/openapi.json", s.openAPI)
	api("GET /api/manual", s.manual)
	api("GET /api/manual/images/{name}", s.manualImage)
	api("GET /api/me", s.me)
	api("POST /api/password", s.changePassword)
	api("GET /api/users", s.listUsers)
	api("POST /api/users", s.putUser)
	api("DELETE /api/users", s.deleteUser)
	api("GET /api/overview", s.data((*Server).overview))
	api("GET /api/topn", s.data((*Server).topn))
	api("GET /api/series", s.data((*Server).series))
	api("GET /api/history", s.data((*Server).history))
	api("GET /api/records", s.data((*Server).records))
	api("GET /api/sources", s.sources)
	api("POST /api/resolve", s.resolve)
	adminAPI("GET /api/cleanup", s.getCleanup)
	adminAPI("POST /api/cleanup", s.postCleanup)
	adminAPI("POST /api/cleanup/exporter", s.postPurgeExporter)
	adminAPI("POST /api/cleanup/device", s.postReleaseDevice)

	// methodsByPath lists the methods each API path takes, so a request
	// with a wrong one can be told which ones are allowed
	paths := map[string]bool{}
	methodsByPath := map[string][]string{}
	for _, p := range registered {
		m, path, _ := strings.Cut(p, " ")
		path = strings.TrimSuffix(path, "{name}")
		paths[path] = true
		methodsByPath[path] = append(methodsByPath[path], m)
	}
	for _, ms := range methodsByPath {
		sort.Strings(ms)
	}

	static := http.FileServer(http.FS(s.Static))
	// GET only: a route that matched every method would answer for the API
	// paths too, and the mux would never say 405 to a wrong method
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			// A known API path asked with GET, which is not one of its
			// methods: this catch-all is the only pattern that matches,
			// and the file server would answer a plain-text 404. Say
			// 405 with Allow instead; the API wrapper turns it into
			// the JSON error, as it does for the mux's own 405s.
			ms := methodsByPath[r.URL.Path]
			if ms == nil {
				ms = methodsByPath["/api/manual/images/"]
			}
			w.Header().Set("Allow", strings.Join(ms, ", "))
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		// no-cache on every file: after an upgrade the browser must not keep
		// the old app.js or app.css (the embedded files carry no date to
		// revalidate against, so a cached copy could outlive the program)
		w.Header().Set("Cache-Control", "no-cache")
		static.ServeHTTP(w, r)
	})
	known := func(path string) bool {
		if paths[path] {
			return true
		}
		for _, prefix := range []string{"/api/manual/images/", "/api/v1/manual/images/"} {
			if strings.HasPrefix(path, prefix) && len(path) > len(prefix) {
				return true
			}
		}
		return false
	}
	return securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			mux.ServeHTTP(w, r)
			return
		}
		if !known(r.URL.Path) {
			apiError(w, http.StatusNotFound, "not_found")
			return
		}
		mux.ServeHTTP(&jsonStatus{ResponseWriter: w}, r)
	}))
}

// jsonStatus turns the mux's own plain-text 405 into the API's JSON error;
// the Allow header the mux set stays.
type jsonStatus struct {
	http.ResponseWriter
	swallow bool
}

func (j *jsonStatus) WriteHeader(code int) {
	if code == http.StatusMethodNotAllowed && !j.swallow {
		j.swallow = true
		apiError(j.ResponseWriter, code, "method_not_allowed")
		return
	}
	j.ResponseWriter.WriteHeader(code)
}

func (j *jsonStatus) Write(b []byte) (int, error) {
	if j.swallow {
		return len(b), nil
	}
	return j.ResponseWriter.Write(b)
}

func (j *jsonStatus) Unwrap() http.ResponseWriter { return j.ResponseWriter }

// failLimiter locks out a client address after repeated failed logins.
type failLimiter struct {
	mu  sync.Mutex
	m   map[string]*failState
	now func() time.Time
}

type failState struct {
	n           int
	first, lock time.Time
}

const (
	maxFails   = 5
	failWindow = time.Minute
	lockFor    = time.Minute
)

func clientIP(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return h
}

func (f *failLimiter) clock() time.Time {
	if f.now != nil {
		return f.now()
	}
	return time.Now()
}

// blocked reports whether ip is locked out.
func (f *failLimiter) blocked(ip string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.m[ip]
	return st != nil && f.clock().Before(st.lock)
}

// fail records a failed attempt and reports whether it locked ip out.
func (f *failLimiter) fail(ip string) (locked bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.clock()
	if f.m == nil {
		f.m = map[string]*failState{}
	}
	if len(f.m) > 10000 { // forget stale entries
		for k, v := range f.m {
			if now.Sub(v.first) > failWindow && now.After(v.lock) {
				delete(f.m, k)
			}
		}
	}
	st := f.m[ip]
	if st == nil || now.Sub(st.first) > failWindow {
		st = &failState{first: now}
		f.m[ip] = st
	}
	st.n++
	if st.n >= maxFails {
		st.lock = now.Add(lockFor)
		st.n, st.first = 0, now
		return true
	}
	return false
}

func (f *failLimiter) ok(ip string) {
	f.mu.Lock()
	delete(f.m, ip)
	f.mu.Unlock()
}

func tooMany(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "60")
	apiError(w, http.StatusTooManyRequests, "too_many_attempts")
}

func (s *Server) auth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			apiError(w, http.StatusForbidden, "cross_origin")
			return
		}
		if tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "); tok != "" {
			// The terminal view's token and the read-write API token may
			// do everything a token may; the read-only API token may only
			// read, so it can be handed to a monitoring system.
			tier := ""
			for _, cand := range []struct {
				tok, tier string
			}{{s.LocalTok, "read_write"}, {s.APITok, "read_write"}, {s.APITokRO, "read_only"}} {
				if cand.tok != "" && subtle.ConstantTimeCompare([]byte(tok), []byte(cand.tok)) == 1 {
					tier = cand.tier
					break
				}
			}
			if tier != "" {
				// A token is not an escape hatch from first-login
				// onboarding. Recheck the account file so changing the
				// password unlocks local clients without restarting the
				// service.
				if !s.Demo && s.Accounts != nil && s.Accounts.HasDefault() && !allowedBeforeChange[apiPath(r)] {
					apiError(w, http.StatusForbidden, "change_password")
					return
				}
				if tier == "read_only" && r.Method != http.MethodGet && r.Method != http.MethodHead {
					apiError(w, http.StatusForbidden, "read_only")
					return
				}
				ctx := context.WithValue(r.Context(), localKey{}, true)
				ctx = context.WithValue(ctx, tierKey{}, tier)
				next(w, r.WithContext(ctx))
				return
			}
		}
		// HTTP Basic is not taken: scripts use an API token, and a
		// password is given only at /api/login, where failures are slowed
		// and locked out, and never again with every request.
		if c, err := r.Cookie(cookieName); err == nil {
			s.mu.Lock()
			se, ok := s.sessions[c.Value]
			if ok && s.Exists != nil && !s.Exists(se.user) {
				delete(s.sessions, c.Value)
				ok = false
			}
			if ok && time.Now().Before(se.exp) && time.Now().Before(se.created.Add(sessionMax)) {
				se.exp = time.Now().Add(sessionIdle)
				if end := se.created.Add(sessionMax); se.exp.After(end) {
					se.exp = end
				}
				s.sessions[c.Value] = se
				s.mu.Unlock()
				if se.mustChange && !allowedBeforeChange[apiPath(r)] {
					apiError(w, http.StatusForbidden, "change_password")
					return
				}
				next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, se.user)))
				return
			}
			s.mu.Unlock()
		}
		apiError(w, http.StatusUnauthorized, "login")
	})
}

// mustChangeNow reports whether a caller signing in with this password has
// to change it before doing anything else: it is the password every
// installation starts with, and this is neither the demo (deliberately
// open) nor an installation whose accounts came from -password (nothing
// here can change those).
func (s *Server) mustChangeNow(password string) bool {
	return !s.Demo && s.Accounts != nil && !s.Accounts.Fixed() && password == auth.DefaultPassword
}

func (s *Server) checkPassword(u, p string) bool {
	if s.Check != nil {
		return s.Check(u, p)
	}
	want, ok := s.Users[u]
	return ok && subtle.ConstantTimeCompare([]byte(want), []byte(p)) == 1
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		User     string `json:"user"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		apiError(w, http.StatusBadRequest, "bad_json")
		return
	}
	ip := clientIP(r)
	if s.fails.blocked(ip) {
		audit(r, "login refused while locked out", "user", in.User)
		tooMany(w)
		return
	}
	if !s.checkPassword(in.User, in.Password) {
		audit(r, "login failed", "user", in.User)
		if s.fails.fail(ip) {
			audit(r, "login locked out for a minute", "user", in.User)
		}
		time.Sleep(500 * time.Millisecond)
		apiError(w, http.StatusUnauthorized, "wrong_login")
		return
	}
	s.fails.ok(ip)
	b := make([]byte, 24)
	rand.Read(b)
	tok := hex.EncodeToString(b)
	s.mu.Lock()
	now := time.Now()
	for k, v := range s.sessions {
		if now.After(v.exp) {
			delete(s.sessions, k)
		}
	}
	// the default password of a new installation is changed before
	// anything else (not in the demo, nor with -password)
	must := s.mustChangeNow(in.Password)
	var mine []string
	for k, v := range s.sessions {
		if v.user == in.User {
			mine = append(mine, k)
		}
	}
	if len(mine) >= sessionsPerUser {
		sort.Slice(mine, func(i, j int) bool { return s.sessions[mine[i]].created.Before(s.sessions[mine[j]].created) })
		for _, k := range mine[:len(mine)-sessionsPerUser+1] {
			delete(s.sessions, k)
		}
	}
	s.sessions[tok] = session{user: in.User, exp: now.Add(sessionIdle), created: now, mustChange: must}
	s.mu.Unlock()
	audit(r, "login", "user", in.User)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: tok, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: secureCookie(r)})
	writeJSON(w, http.StatusOK, map[string]any{"user": in.User, "must_change": must})
}

// secureCookie says whether the session cookie may carry the Secure
// attribute. It is set whenever the request reached us over TLS, directly
// or through a proxy that says so, and not otherwise: a Secure cookie on a
// plain HTTP installation is dropped by the browser, and nobody could sign
// in. traffic66 is run both ways, so this is decided per request rather
// than configured.
func secureCookie(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	// Only the first value counts; a proxy appends and the one it added is
	// the one describing the hop we can see.
	proto, _, _ := strings.Cut(r.Header.Get("X-Forwarded-Proto"), ",")
	return strings.EqualFold(strings.TrimSpace(proto), "https")
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		s.mu.Lock()
		se, had := s.sessions[c.Value]
		delete(s.sessions, c.Value)
		s.mu.Unlock()
		if had {
			audit(r, "logout", "user", se.user)
		}
	}
	// The clearing cookie must match the one it replaces on the attributes
	// browsers compare, or the real one is left in place.
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: secureCookie(r)})
	writeJSON(w, http.StatusOK, map[string]string{})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("api: encode: %v", err)
	}
}

// duckErr matches DuckDB's error format ("Out of Memory Error: …").
var duckErr = regexp.MustCompile(`\b[A-Z][A-Za-z]* Error: `)

// fail answers a failed request. Mistakes in the request (a bad filter)
// are returned as they are. Database failures are logged in full and the
// browser gets only their kind, so pages can say "the database is at its
// memory limit" instead of showing SQL.
func fail(w http.ResponseWriter, err error) {
	msg := err.Error()
	kind := ""
	switch {
	case strings.Contains(msg, "Out of Memory") || strings.Contains(msg, "memory_limit") || strings.Contains(msg, "failed to allocate"):
		kind = "memory"
	case duckErr.MatchString(msg) || strings.Contains(msg, "database") || strings.Contains(msg, "driver:"):
		kind = "storage"
	}
	var pe *fs.PathError
	var le *os.LinkError
	var re requestError
	switch {
	case kind != "":
		log.Printf("api: database (%s): %v", kind, err)
		w.Header().Set("Retry-After", "30")
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "database_" + kind, "message": errorText["database_"+kind], "kind": kind})
	case errors.As(err, &pe) || errors.As(err, &le):
		// a file could not be read or written: the reason goes to the log,
		// not the server's paths to the browser
		log.Printf("api: %v", err)
		apiError(w, http.StatusInternalServerError, "file")
	case isJSONError(err):
		apiError(w, http.StatusBadRequest, "bad_json")
	case errors.As(err, &re):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request", "message": re.msg})
	default:
		// a refusal worded by the code that refused it (a filter, a range,
		// a cleanup request): its wording is ours, so it is the message
		log.Printf("api: refused: %v", err)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request", "message": msg})
	}
}

// rates samples pipeline counters once per second.
type rates struct {
	mu                 sync.Mutex
	recPerSec, rowRate float64
	lastRec, lastRow   uint64
}

func (s *Server) sampleRates() {
	t := time.NewTicker(time.Second)
	n := 0
	for now := range t.C {
		if n++; n%5 == 0 {
			s.sampleSources(now)
		}
		rec, row := s.Pipe.Records.Load(), s.Pipe.Rows.Load()
		s.rates.mu.Lock()
		s.rates.recPerSec = s.rates.recPerSec*0.8 + float64(rec-s.rates.lastRec)*0.2
		s.rates.rowRate = s.rates.rowRate*0.8 + float64(row-s.rates.lastRow)*0.2
		s.rates.lastRec, s.rates.lastRow = rec, row
		s.rates.mu.Unlock()
	}
}

// sameOrigin refuses a change requested by a page from another origin: a
// browser sends Origin and Sec-Fetch-Site with such requests, and the
// session cookie would otherwise go with them. Reads, and programs that
// send neither header (the terminal UI, scripts), are not affected.
func sameOrigin(r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return true
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" || site == "same-site" {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		// A reverse proxy that rewrites Host passes the one the browser
		// used in X-Forwarded-Host.
		fwd := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Host"), ",")[0])
		if err != nil || (u.Host != r.Host && (fwd == "" || u.Host != fwd)) || (u.Scheme != "http" && u.Scheme != "https") {
			return false
		}
	}
	return true
}

// sameOriginOnly applies sameOrigin to a handler that needs no session:
// signing in or out from another site's page is refused too.
func (s *Server) sameOriginOnly(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			apiError(w, http.StatusForbidden, "cross_origin")
			return
		}
		h(w, r)
	})
}
