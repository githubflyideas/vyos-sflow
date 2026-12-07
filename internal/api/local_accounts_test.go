package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/githubflyideas/vyos-sflow/internal/auth"
)

// This machine's own token is reported as the administrator by /api/me,
// so the account calls take it too; it still cannot remove the
// administrator.
func TestLocalTokenManagesAccounts(t *testing.T) {
	dir := t.TempDir()
	for _, u := range []string{"admin", "bob"} {
		if err := auth.Set(dir, u, "a long enough password"); err != nil {
			t.Fatal(err)
		}
	}
	fc := auth.NewFileChecker(dir, nil)
	s := &Server{Check: fc.Check, Exists: fc.Exists, Accounts: fc, DataDir: dir, LocalTok: "machine-token", sessions: map[string]session{}}
	mux := http.NewServeMux()
	for p, h := range map[string]http.HandlerFunc{"GET /api/me": s.me, "GET /api/users": s.listUsers, "DELETE /api/users": s.deleteUser} {
		mux.Handle(p, s.auth(h))
	}
	call := func(method, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Authorization", "Bearer machine-token")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	var me struct{ Admin bool }
	if w := call("GET", "/api/me"); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &me) != nil || !me.Admin {
		t.Fatalf("me: %d %s", w.Code, w.Body)
	}
	if w := call("GET", "/api/users"); w.Code != 200 || !strings.Contains(w.Body.String(), "bob") {
		t.Fatalf("users: %d %s", w.Code, w.Body)
	}
	if w := call("DELETE", "/api/users?user=admin"); w.Code != http.StatusBadRequest {
		t.Fatalf("deleting the administrator: %d %s", w.Code, w.Body)
	}
	if w := call("DELETE", "/api/users?user=bob"); w.Code != 200 {
		t.Fatalf("deleting bob: %d %s", w.Code, w.Body)
	}
}
