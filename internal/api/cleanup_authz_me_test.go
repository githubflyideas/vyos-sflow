package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/githubflyideas/vyos-sflow/internal/auth"
	"github.com/githubflyideas/vyos-sflow/internal/store"
)

// The cleanup page's data is administrator-only to read as well as to
// delete. This machine's token keeps its administrator data calls, but
// /api/me names it as local rather than as the signed-in administrator,
// matching the account calls it cannot make.
func TestCleanupReadAndLocalTokenIdentity(t *testing.T) {
	dir := t.TempDir()
	for _, u := range [][2]string{{"admin", "admin-password-1"}, {"alice", "alice-password-1"}} {
		if err := auth.Set(dir, u[0], u[1]); err != nil {
			t.Fatal(err)
		}
	}
	st, err := store.Open(store.Options{Dir: t.TempDir(), Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	fc := auth.NewFileChecker(dir, nil)
	s := &Server{Store: st, Check: fc.Check, Exists: fc.Exists, Accounts: fc, DataDir: dir, LocalTok: "local-token"}
	h := s.Handler()
	call := func(method, path, body, user string, localToken bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr = "192.0.2.1:1"
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		if user != "" {
			signIn(s, r, user)
		}
		if localToken {
			r.Header.Set("Authorization", "Bearer local-token")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	errorCode := func(w *httptest.ResponseRecorder) string {
		var out struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("error response is not JSON: %d %s: %v", w.Code, w.Body, err)
		}
		return out.Error
	}

	if w := call("GET", "/api/cleanup", "", "alice", false); w.Code != http.StatusForbidden || errorCode(w) != "not_admin" {
		t.Fatalf("non-admin cleanup read: %d %s", w.Code, w.Body)
	}
	if w := call("GET", "/api/cleanup", "", "admin", false); w.Code != http.StatusOK {
		t.Fatalf("admin cleanup read: %d %s", w.Code, w.Body)
	}
	if w := call("GET", "/api/cleanup", "", "", true); w.Code != http.StatusOK {
		t.Fatalf("local token cleanup read: %d %s", w.Code, w.Body)
	}

	for _, tc := range []struct {
		user      string
		local     bool
		wantAdmin bool
		wantLocal bool
	}{
		{user: "admin", wantAdmin: true},
		{user: "alice"},
		{local: true, wantLocal: true},
	} {
		w := call("GET", "/api/me", "", tc.user, tc.local)
		var me struct {
			User  string `json:"user"`
			Admin bool   `json:"admin"`
			Local bool   `json:"local"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &me); err != nil || w.Code != http.StatusOK {
			t.Fatalf("me for user=%q local=%v: %d %s: %v", tc.user, tc.local, w.Code, w.Body, err)
		}
		if me.User != tc.user || me.Admin != tc.wantAdmin || me.Local != tc.wantLocal {
			t.Errorf("me for user=%q local=%v: %+v", tc.user, tc.local, me)
		}
	}

	for _, tc := range []struct {
		method string
		path   string
		body   string
		code   string
	}{
		{"GET", "/api/users", "", "not_admin"},
		{"POST", "/api/users", `{"user":"bob","password":"bob-password-123"}`, "not_admin"},
		{"DELETE", "/api/users?user=alice", "", "not_admin"},
		{"POST", "/api/password", `{"old":"admin-password-1","new":"replacement-password-1"}`, "wrong_old"},
	} {
		if w := call(tc.method, tc.path, tc.body, "", true); w.Code != http.StatusForbidden || errorCode(w) != tc.code {
			t.Errorf("local token %s %s: %d %s, want 403 %s", tc.method, tc.path, w.Code, w.Body, tc.code)
		}
	}
}
