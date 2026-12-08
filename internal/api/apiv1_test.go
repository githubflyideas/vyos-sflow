package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/githubflyideas/vyos-sflow/internal/auth"
	"github.com/githubflyideas/vyos-sflow/internal/store"
)

// The API is formally versioned: every route answers under /api/v1 and
// under the older /api spelling, and the two API token tiers behave as
// documented — read-only reads, read-write also changes and uses the
// administrator data calls, neither manages accounts.
func TestAPIV1AndTokenTiers(t *testing.T) {
	dir := t.TempDir()
	if err := auth.Set(dir, "admin", "admin-password-1"); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(store.Options{Dir: t.TempDir(), Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	fc := auth.NewFileChecker(dir, nil)
	s := &Server{Store: st, Check: fc.Check, Exists: fc.Exists, Accounts: fc, DataDir: dir,
		Static:   fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}},
		LocalTok: "tui-token", APITok: "rw-token", APITokRO: "ro-token"}
	h := s.Handler()
	call := func(method, path, body, bearer string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.RemoteAddr = "192.0.2.1:1"
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	code := func(w *httptest.ResponseRecorder) string {
		var out struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatalf("error response is not JSON: %d %s", w.Code, w.Body)
		}
		return out.Error
	}
	me := func(path, bearer string) (int, map[string]any) {
		w := call("GET", path, "", bearer)
		var out map[string]any
		if w.Code == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
				t.Fatalf("me is not JSON: %s", w.Body)
			}
		}
		return w.Code, out
	}

	// Both spellings answer, and /me names the tier truthfully.
	for _, path := range []string{"/api/me", "/api/v1/me"} {
		if c, out := me(path, "ro-token"); c != 200 || out["token"] != "read_only" || out["local"] != true || out["admin"] != false {
			t.Errorf("%s read-only: %d %v", path, c, out)
		}
		if c, out := me(path, "rw-token"); c != 200 || out["token"] != "read_write" || out["local"] != true || out["admin"] != false {
			t.Errorf("%s read-write: %d %v", path, c, out)
		}
		if c, out := me(path, "tui-token"); c != 200 || out["token"] != "read_write" {
			t.Errorf("%s terminal token: %d %v", path, c, out)
		}
		if c, _ := me(path, ""); c != http.StatusUnauthorized {
			t.Errorf("%s no token: %d", path, c)
		}
		if c, _ := me(path, "wrong-token"); c != http.StatusUnauthorized {
			t.Errorf("%s wrong token: %d", path, c)
		}
	}
	// A signed-in user has no token tier.
	{
		r := httptest.NewRequest("GET", "/api/v1/me", nil)
		signIn(s, r, "admin")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out["token"] != "" || out["admin"] != true {
			t.Errorf("signed-in me: %d %v %v", w.Code, out, err)
		}
	}

	// Read-only reads the data calls but changes nothing and does not
	// reach the administrator calls, reading included.
	for _, path := range []string{"/api/manual", "/api/v1/manual", "/api/v1/openapi.json"} {
		if w := call("GET", path, "", "ro-token"); w.Code != 200 {
			t.Errorf("read-only GET %s: %d %s", path, w.Code, w.Body)
		}
	}
	for _, c := range []struct{ method, path, body string }{
		{"POST", "/api/v1/resolve", `{"ips":["192.0.2.1"]}`},
		{"POST", "/api/cleanup", `{"confirm":true}`},
		{"POST", "/api/v1/cleanup/device", `{"confirm":true}`},
		{"DELETE", "/api/v1/users", `{"user":"admin"}`},
		{"POST", "/api/v1/password", `{"old":"x","new":"y"}`},
	} {
		if w := call(c.method, c.path, c.body, "ro-token"); w.Code != http.StatusForbidden || code(w) != "read_only" {
			t.Errorf("read-only %s %s: %d %s", c.method, c.path, w.Code, w.Body)
		}
	}
	if w := call("GET", "/api/v1/cleanup", "", "ro-token"); w.Code != http.StatusForbidden || code(w) != "not_admin" {
		t.Errorf("read-only GET cleanup: %d %s", w.Code, w.Body)
	}

	// Read-write keeps the administrator data calls; account management
	// still needs the signed-in administrator.
	if w := call("GET", "/api/v1/cleanup", "", "rw-token"); w.Code != 200 {
		t.Errorf("read-write GET cleanup: %d %s", w.Code, w.Body)
	}
	if w := call("POST", "/api/v1/cleanup/device", `{"confirm":true}`, "rw-token"); w.Code == http.StatusForbidden {
		t.Errorf("read-write POST cleanup/device refused at the gate: %d %s", w.Code, w.Body)
	}
	if w := call("GET", "/api/v1/users", "", "rw-token"); w.Code != http.StatusForbidden {
		t.Errorf("read-write GET users: %d %s", w.Code, w.Body)
	}

	// The served description is the shipped one: version 1.x, /api/v1 base.
	{
		w := call("GET", "/api/v1/openapi.json", "", "ro-token")
		var doc struct {
			Info struct {
				Version string `json:"version"`
			} `json:"info"`
			Servers []struct {
				URL string `json:"url"`
			} `json:"servers"`
			Paths map[string]any `json:"paths"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &doc); err != nil {
			t.Fatalf("served openapi is not JSON: %v", err)
		}
		if !strings.HasPrefix(doc.Info.Version, "1.") || len(doc.Servers) == 0 || doc.Servers[0].URL != "/api/v1" {
			t.Errorf("served openapi version/base: %q %v", doc.Info.Version, doc.Servers)
		}
		if doc.Paths["/openapi.json"] == nil || doc.Paths["/status"] == nil {
			t.Errorf("served openapi paths lack entries: %v", doc.Paths)
		}
	}

	// Wrong methods are 405 under both spellings.
	for _, path := range []string{"/api/me", "/api/v1/me", "/api/login", "/api/v1/login"} {
		if w := call("PUT", path, "", "rw-token"); w.Code != http.StatusMethodNotAllowed || code(w) != "method_not_allowed" {
			t.Errorf("PUT %s: %d %s", path, w.Code, w.Body)
		}
	}
}
