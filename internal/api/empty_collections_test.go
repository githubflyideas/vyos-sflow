package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/githubflyideas/vyos-sflow/internal/collector"
	"github.com/githubflyideas/vyos-sflow/internal/store"
)

// Empty collections are JSON arrays, never null: a client should not
// need a special case for "nothing yet".
func TestEmptyCollectionsAreArrays(t *testing.T) {
	st, err := store.Open(store.Options{Dir: t.TempDir(), Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := &Server{Store: st, Col: collector.New(nil)}

	w := httptest.NewRecorder()
	s.sources(w, httptest.NewRequest("GET", "/api/sources", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("sources: %d %s", w.Code, w.Body)
	}
	for _, want := range []string{`"sources":[]`, `"ifaces":[]`, `"stale":[]`, `"listeners":[]`, `"blocked":[]`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("sources body lacks %s: %s", want, w.Body)
		}
	}

	w = httptest.NewRecorder()
	s.getCleanup(w, httptest.NewRequest("GET", "/api/cleanup", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"exporters":[]`) {
		t.Fatalf("cleanup: %d %s", w.Code, w.Body)
	}
}
