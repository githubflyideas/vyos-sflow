package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/githubflyideas/vyos-sflow/internal/auth"
)

// loginHint tells the sign-in page whether to show the default password:
// always in the demo, and while some user of a new installation still has it.
func (s *Server) loginHint(w http.ResponseWriter, r *http.Request) {
	def := s.Demo || (s.Accounts != nil && s.Accounts.HasDefault())
	out := map[string]any{"demo": s.Demo, "default": def}
	// The demo is meant to be signed into by strangers, so it still says
	// how. A real installation does not: this call has no session behind
	// it, so anyone who can reach the port was being handed the account
	// and the password while nobody had got round to changing them.
	//
	// Nothing is lost by it. Whoever started the process already has the
	// password: the first start prints "sign in as user %q with password
	// %q" on the console. The flag stays, so the sign-in page can still
	// say that this installation is on its first password and where to
	// read it; the flag on its own tells an attacker no more than one
	// sign-in attempt would.
	if s.Demo {
		out["user"], out["password"] = "admin", auth.DefaultPassword
	}
	writeJSON(w, http.StatusOK, out)
}

// me describes the caller: whether a signed-in user manages the others,
// whether they must change the default password, and whether passwords can
// be changed here at all (not when given with -password). A token caller is
// marked local instead of being reported as the administrator, and token
// names its tier ("read_write" or "read_only"; empty for a signed-in user):
// a read-write token may use the administrator data calls, but no token is
// a signed-in user and none can manage accounts or passwords.
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	u := userOf(r)
	isLocal := local(r)
	out := map[string]any{"user": u, "admin": !isLocal && s.isAdmin(r), "local": isLocal, "token": tokenTier(r), "must_change": false, "fixed": true, "ldap": false}
	if s.Accounts != nil {
		out["fixed"] = s.Accounts.Fixed()
	}
	if c, err := r.Cookie(cookieName); err == nil {
		s.mu.Lock()
		out["must_change"] = s.sessions[c.Value].mustChange
		s.mu.Unlock()
	}
	writeJSON(w, http.StatusOK, out)
}

// accounts returns the password file when it can be changed from here.
func (s *Server) accounts(w http.ResponseWriter) *auth.FileChecker {
	if s.Accounts == nil || s.Accounts.Fixed() || s.DataDir == "" {
		apiError(w, http.StatusConflict, "fixed")
		return nil
	}
	return s.Accounts
}

func checkNew(pw string) error {
	if len([]rune(pw)) < auth.MinLength {
		return errors.New("too_short")
	}
	if pw == auth.DefaultPassword {
		return errors.New("default")
	}
	return nil
}

// changePassword sets the signed-in user's own password; the old one is
// asked for again.
func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	a := s.accounts(w)
	if a == nil {
		return
	}
	var in struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		apiError(w, http.StatusBadRequest, "bad_json")
		return
	}
	u := userOf(r)
	if u == "" || !s.checkPassword(u, in.Old) {
		audit(r, "password change refused: wrong current password", "user", u)
		apiError(w, http.StatusForbidden, "wrong_old")
		return
	}
	if err := checkNew(in.New); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := auth.Set(s.DataDir, u, in.New); err != nil {
		fail(w, err)
		return
	}
	audit(r, "password changed", "user", u)
	// A password is changed because the old one is no longer trusted, so
	// the sessions it opened go with it. The one making the change stays:
	// logging somebody out of the tab they are working in, as a reward for
	// changing their password, teaches them not to.
	var keep string
	if c, err := r.Cookie(cookieName); err == nil {
		keep = c.Value
	}
	s.mu.Lock()
	for k, se := range s.sessions {
		if se.user != u {
			continue
		}
		if k == keep {
			se.mustChange = false
			s.sessions[k] = se
			continue
		}
		delete(s.sessions, k)
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{})
}

// admin answers 403 unless the signed-in user manages the others.
func (s *Server) admin(w http.ResponseWriter, r *http.Request) *auth.FileChecker {
	a := s.accounts(w)
	if a == nil {
		return nil
	}
	if u := userOf(r); u == "" || u != a.Admin() {
		apiError(w, http.StatusForbidden, "not_admin")
		return nil
	}
	return a
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	a := s.admin(w, r)
	if a == nil {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": a.Users(), "admin": a.Admin()})
}

// putUser adds a user, or, with reset, sets a new password for one.
func (s *Server) putUser(w http.ResponseWriter, r *http.Request) {
	a := s.admin(w, r)
	if a == nil {
		return
	}
	var in struct {
		User     string `json:"user"`
		Password string `json:"password"`
		Reset    bool   `json:"reset"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil {
		apiError(w, http.StatusBadRequest, "bad_json")
		return
	}
	in.User = strings.TrimSpace(in.User)
	if in.User == "" || strings.ContainsAny(in.User, ": \t\r\n") || strings.HasPrefix(in.User, "#") || len(in.User) > 64 {
		apiError(w, http.StatusBadRequest, "bad_user")
		return
	}
	if err := checkNew(in.Password); err != nil {
		apiError(w, http.StatusBadRequest, err.Error())
		return
	}
	// Adding a name that is taken would quietly replace that person's
	// password; changing it is a reset, asked for as one.
	exists := false
	for _, u := range a.Users() {
		if u == in.User {
			exists = true
		}
	}
	switch {
	case exists && !in.Reset:
		apiError(w, http.StatusConflict, "exists")
		return
	case !exists && in.Reset:
		apiError(w, http.StatusNotFound, "no_user")
		return
	}
	if err := auth.Set(s.DataDir, in.User, in.Password); err != nil {
		fail(w, err)
		return
	}
	if in.Reset {
		audit(r, "password reset", "user", in.User)
	} else {
		audit(r, "user created", "user", in.User)
	}
	if in.Reset {
		// a password is reset because the old one is no longer trusted, so
		// the sessions it opened go with it
		s.mu.Lock()
		for k, se := range s.sessions {
			if se.user == in.User {
				delete(s.sessions, k)
			}
		}
		s.mu.Unlock()
	}
	writeJSON(w, http.StatusOK, map[string]string{})
}

// deleteUser removes a user; their open sessions end. The administrator
// cannot remove themselves.
func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	a := s.admin(w, r)
	if a == nil {
		return
	}
	u := r.URL.Query().Get("user")
	if u == "" {
		var in struct {
			User string `json:"user"`
		}
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in)
		u = in.User
	}
	if u == userOf(r) {
		apiError(w, http.StatusBadRequest, "self")
		return
	}
	if err := auth.Delete(s.DataDir, u); err != nil {
		switch {
		case errors.Is(err, auth.ErrLastUser):
			apiError(w, http.StatusBadRequest, "last_user")
		case strings.HasPrefix(err.Error(), "no user"):
			apiError(w, http.StatusNotFound, "no_user")
		default:
			fail(w, err)
		}
		return
	}
	audit(r, "user deleted", "user", u)
	writeJSON(w, http.StatusOK, map[string]string{})
}
