package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/auth"
	"github.com/githubflyideas/vyos-sflow/internal/tlscert"
)

func contractServer(t *testing.T) http.Handler {
	t.Helper()
	fc := auth.NewFileChecker("", map[string]string{"admin": "admin-secret-1"})
	s := &Server{Accounts: fc, Check: fc.Check, Exists: fc.Exists, Static: fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}}}
	h := s.Handler()
	// every request comes from the signed-in administrator
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		signIn(s, r, "admin")
		h.ServeHTTP(w, r)
	})
}

func call(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// errorOf reads an error answer and checks its shape: JSON, a known code
// and a message.
func errorOf(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("%d answered as %q: %s", w.Code, ct, w.Body)
	}
	var e struct{ Error, Message string }
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil {
		t.Fatalf("not JSON: %s", w.Body)
	}
	if _, ok := errorText[e.Error]; !ok || e.Message == "" {
		t.Fatalf("error %q is not in the code table, or has no message: %s", e.Error, w.Body)
	}
	return e.Error
}

// A wrong method is 405 with Allow and the JSON error, for every route;
// nothing runs.
func TestWrongMethodIs405WithAllow(t *testing.T) {
	h := contractServer(t)
	s := &Server{}
	s.Handler()
	byPath := map[string][]string{}
	var paths []string
	for _, pat := range s.routes {
		method, path, _ := strings.Cut(pat, " ")
		path = strings.Replace(path, "{name}", "x.png", 1)
		if _, ok := byPath[path]; !ok {
			paths = append(paths, path)
		}
		byPath[path] = append(byPath[path], method)
	}
	for _, path := range paths {
		methods := byPath[path]
		wrongs := []string{"PUT"}
		if slices.Contains(methods, "PUT") {
			wrongs = []string{"PATCH"}
		}
		if !slices.Contains(methods, "GET") {
			// GET is probed too: it is the one method the web catch-all
			// would otherwise swallow and answer with a plain-text 404
			wrongs = append(wrongs, "GET")
		}
		for _, wm := range wrongs {
			w := call(h, wm, path, "")
			if w.Code != http.StatusMethodNotAllowed {
				t.Errorf("%s %s: %d; want 405", wm, path, w.Code)
				continue
			}
			for _, m := range methods {
				if !strings.Contains(w.Header().Get("Allow"), m) {
					t.Errorf("%s %s: Allow %q does not list %s", wm, path, w.Header().Get("Allow"), m)
				}
			}
			if code := errorOf(t, w); code != "method_not_allowed" {
				t.Errorf("%s %s: code %q", wm, path, code)
			}
		}
	}
}

// An unknown API path is a JSON 404, whatever the method; the web pages
// are still served.
func TestUnknownRouteIsJSON404(t *testing.T) {
	h := contractServer(t)
	for _, c := range []struct{ method, path string }{{"GET", "/api/nope"}, {"POST", "/api/nope"}, {"GET", "/api/v1/nope"}, {"GET", "/api/v2/me"}, {"DELETE", "/api/"}, {"DELETE", "/api/v1/"}} {
		w := call(h, c.method, c.path, "")
		if w.Code != http.StatusNotFound || errorOf(t, w) != "not_found" {
			t.Errorf("%s %s: %d %s", c.method, c.path, w.Code, w.Body)
		}
	}
	if w := call(h, "GET", "/", ""); w.Code != 200 {
		t.Errorf("the web page: %d", w.Code)
	}
}

// A body that is not JSON is bad_json, and the decoder's own wording does
// not reach the client.
func TestBadBodyIsACode(t *testing.T) {
	h := contractServer(t)
	for _, path := range []string{"/api/login", "/api/resolve"} {
		w := call(h, "POST", path, `{"ips": 7`)
		if w.Code != 400 || errorOf(t, w) != "bad_json" {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
		if strings.Contains(w.Body.String(), "unexpected") || strings.Contains(w.Body.String(), "json:") {
			t.Errorf("%s: decoder text reached the client: %s", path, w.Body)
		}
	}
}

// Request fields are snake_case; the capitalised names earlier clients
// sent still work.
func TestLowercaseAndOldFieldNames(t *testing.T) {
	h := contractServer(t)
	for _, body := range []string{`{"user":"admin","password":"wrong-password-1"}`, `{"User":"admin","Password":"wrong-password-1"}`} {
		w := call(h, "POST", "/api/login", body)
		if w.Code != http.StatusUnauthorized || errorOf(t, w) != "wrong_login" {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
}

// A session ends a week after sign-in however often it is used, and a
// user keeps at most sessionsPerUser of them.
func TestSessionLimits(t *testing.T) {
	fc := auth.NewFileChecker("", map[string]string{"admin": "admin-secret-1"})
	s := &Server{Accounts: fc, Check: fc.Check, Exists: fc.Exists, Static: fstest.MapFS{}}
	h := s.Handler()
	login := func() string {
		r := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"user":"admin","password":"admin-secret-1"}`))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		for _, c := range w.Result().Cookies() {
			if c.Name == cookieName {
				return c.Value
			}
		}
		t.Fatalf("no session: %d %s", w.Code, w.Body)
		return ""
	}
	me := func(tok string) int {
		r := httptest.NewRequest("GET", "/api/me", nil)
		r.AddCookie(&http.Cookie{Name: cookieName, Value: tok})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	tok := login()
	// signed in eight days ago and used ever since: over the week
	s.mu.Lock()
	se := s.sessions[tok]
	se.created = se.created.Add(-8 * 24 * time.Hour)
	s.sessions[tok] = se
	s.mu.Unlock()
	if c := me(tok); c != http.StatusUnauthorized {
		t.Errorf("a session older than a week answered %d", c)
	}
	first := login()
	for range sessionsPerUser {
		login()
	}
	s.mu.Lock()
	n := 0
	for _, v := range s.sessions {
		if v.user == "admin" {
			n++
		}
	}
	s.mu.Unlock()
	if n != sessionsPerUser {
		t.Errorf("%d sessions kept, want %d", n, sessionsPerUser)
	}
	if c := me(first); c != http.StatusUnauthorized {
		t.Errorf("the oldest session survived %d newer ones: %d", sessionsPerUser, c)
	}
}

// Every answer under /api/ that is not a success is the JSON error, the
// manual's missing image included.
func TestManualNotFoundIsJSON(t *testing.T) {
	h := contractServer(t)
	for _, path := range []string{"/api/manual/images/missing.png", "/api/manual/images/..%2fx"} {
		w := call(h, "GET", path, "")
		if w.Code != http.StatusNotFound || errorOf(t, w) != "not_found" {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
}

// /tls.crt hands out the certificate in use, self-signed or given at start,
// and only the certificate: a key kept in the same file never leaves.
func TestCertificateDownload(t *testing.T) {
	dir := t.TempDir()
	cert := "-----BEGIN CERTIFICATE-----\nMIIBszCCAVmgAwIBAgIUZm9yLXRlc3Qtb25seS1ub3QtYS1jZXJ0MAoGCCqGSM49\n-----END CERTIFICATE-----\n"
	key := "-----BEGIN PRIVATE KEY-----\nMIGHAgEAMBMGByqGSM49AgEGCCqGSM49AwEHBG0wawIBAQQgc2VjcmV0LWtleQ==\n-----END PRIVATE KEY-----\n"
	path := dir + "/both.pem"
	if err := os.WriteFile(path, []byte(key+cert), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Server{Static: fstest.MapFS{}, Cert: &tlscert.Info{SelfSigned: false, CertPath: path}}
	h := s.Handler()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/tls.crt", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), "BEGIN CERTIFICATE") {
		t.Fatalf("a certificate given at start: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "PRIVATE KEY") || strings.Contains(w.Body.String(), "c2VjcmV0") {
		t.Fatalf("the private key left with the certificate: %s", w.Body)
	}
	// With no certificate in use the answer is the JSON error, not a
	// plain-text 404.
	s2 := &Server{Static: fstest.MapFS{}}
	w2 := httptest.NewRecorder()
	s2.Handler().ServeHTTP(w2, httptest.NewRequest("GET", "/tls.crt", nil))
	if w2.Code != http.StatusNotFound || errorOf(t, w2) != "not_found" {
		t.Errorf("no certificate: %d %s", w2.Code, w2.Body)
	}
}

// docs/openapi.json describes exactly the routes the server registers, and
// its error codes are exactly the code table.
func TestOpenAPIMatchesTheRoutes(t *testing.T) {
	b, err := os.ReadFile("../../docs/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths      map[string]map[string]json.RawMessage
		Components struct {
			Schemas struct {
				Error struct {
					Properties struct {
						Error struct{ Enum []string }
					}
				}
			}
		}
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	var documented, registered []string
	for p, ops := range doc.Paths {
		for m := range ops {
			documented = append(documented, strings.ToUpper(m)+" /api/v1"+p)
		}
	}
	s := &Server{}
	s.Handler()
	registered = append(registered, s.routes...)
	sort.Strings(documented)
	sort.Strings(registered)
	if strings.Join(documented, "\n") != strings.Join(registered, "\n") {
		t.Errorf("docs/openapi.json and the route table differ:\ndocumented:\n%s\nregistered:\n%s", strings.Join(documented, "\n"), strings.Join(registered, "\n"))
	}
	var codes []string
	for c := range errorText {
		codes = append(codes, c)
	}
	enum := doc.Components.Schemas.Error.Properties.Error.Enum
	sort.Strings(codes)
	sort.Strings(enum)
	if strings.Join(codes, ",") != strings.Join(enum, ",") {
		t.Errorf("error codes documented %v, in the code table %v", enum, codes)
	}

	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	paths := raw["paths"].(map[string]any)
	op := func(path, method string) map[string]any {
		return paths[path].(map[string]any)[method].(map[string]any)
	}
	// The key read answers have real schemas, not a bare object.
	for path, ref := range map[string]string{
		"/status": "#/components/schemas/Status", "/topn": "#/components/schemas/TopN",
		"/records": "#/components/schemas/Records", "/sources": "#/components/schemas/Sources",
	} {
		resp := op(path, "get")["responses"].(map[string]any)["200"].(map[string]any)
		schema := resp["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
		if schema["$ref"] != ref {
			t.Errorf("%s schema %v, want %s", path, schema, ref)
		}
	}
	schemas := raw["components"].(map[string]any)["schemas"].(map[string]any)
	for name, fields := range map[string][]string{
		"Status": {"stream", "listen", "addrs"}, "TopN": {"dim", "rows"},
		"Records": {"rows", "from", "to"}, "Sources": {"sources", "ifaces", "stale", "blocked"},
	} {
		props := schemas[name].(map[string]any)["properties"].(map[string]any)
		for _, f := range fields {
			if props[f] == nil {
				t.Errorf("%s schema lacks %s", name, f)
			}
		}
	}
	// No manual image is shipped, so the retained route documents 404,
	// never a 200 it cannot answer.
	mi := op("/manual/images/{name}", "get")["responses"].(map[string]any)
	if mi["200"] != nil || mi["404"] == nil {
		t.Errorf("manual image responses %v", mi)
	}
	// Records say that longer ranges are truncated to 24 hours.
	foundRange := false
	for _, v := range op("/records", "get")["parameters"].([]any) {
		param := v.(map[string]any)
		if param["name"] == "range" {
			foundRange = strings.Contains(param["description"].(string), "truncated to 24h")
		}
	}
	if !foundRange {
		t.Error("records range does not document the 24-hour truncation")
	}
	// Administrator requirements are machine-readable and accurate:
	// reading and deleting cleanup are both administrator-only.
	for _, c := range []struct {
		path, method string
		admin        bool
	}{
		{"/cleanup", "get", true}, {"/cleanup", "post", true},
		{"/cleanup/exporter", "post", true}, {"/cleanup/device", "post", true},
		{"/users", "get", true}, {"/users", "post", true}, {"/users", "delete", true},
		{"/status", "get", false},
	} {
		if got := op(c.path, c.method)["x-admin-required"]; got != c.admin {
			t.Errorf("%s %s x-admin-required %v, want %v", c.method, c.path, got, c.admin)
		}
	}
}
