package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/githubflyideas/vyos-sflow/internal/collector"
)

// lockedTo returns a collector that takes sFlow from addr only, as one that
// read it back at start.
func lockedTo(t *testing.T, addr string) (*collector.Collector, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, collector.LockFile), []byte(addr+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c := collector.New(nil)
	if err := c.LockFirst(dir); err != nil {
		t.Fatal(err)
	}
	return c, dir
}

// The one-device rule is about what is received. Queries over what is
// stored, other devices' older data included, are not narrowed by it.
func TestDataRoutesDoNotFilterByDevice(t *testing.T) {
	c, _ := lockedTo(t, "192.0.2.1")
	s := &Server{Col: c}
	reached := false
	h := s.data(func(*Server, http.ResponseWriter, *http.Request) { reached = true })
	for _, f := range []string{`[{"f":"exporter","v":"192.0.2.2"}]`, `[{"f":"exporter","v":"192.0.2.1","neg":true}]`, ``} {
		reached = false
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("GET", "/api/topn?f="+url.QueryEscape(f), nil))
		if w.Code != 200 || !reached {
			t.Fatalf("query %s blocked: %d", f, w.Code)
		}
	}
}

func TestSourcesShowTheDevice(t *testing.T) {
	c, _ := lockedTo(t, "2001:db8::1")
	c.RejectedStreams.Add(12)
	s := &Server{Col: c}
	w := httptest.NewRecorder()
	s.sources(w, httptest.NewRequest("GET", "/api/sources", nil))
	var got struct {
		Stream collector.StreamStatus `json:"stream"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Stream.Enforced || !got.Stream.Configured || got.Stream.Agent != "2001:db8::1" || got.Stream.Rejected != 12 {
		t.Fatalf("device missing: %s", w.Body)
	}
}

// "Accept another device" frees the place and forgets the kept address;
// it needs a confirmation and a JSON body.
func TestReleaseDevice(t *testing.T) {
	c, dir := lockedTo(t, "192.0.2.1")
	s := &Server{Col: c}
	post := func(body, ctype string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/cleanup/device", strings.NewReader(body))
		r.Header.Set("Content-Type", ctype)
		w := httptest.NewRecorder()
		s.postReleaseDevice(w, r)
		return w
	}
	if w := post(`{}`, "application/json"); w.Code != http.StatusBadRequest {
		t.Fatalf("no confirmation: %d", w.Code)
	}
	if w := post(`{"confirm":true}`, "text/plain"); w.Code != http.StatusBadRequest {
		t.Fatalf("not JSON: %d", w.Code)
	}
	if !c.StreamStatus().Configured {
		t.Fatal("released without confirmation")
	}
	w := post(`{"confirm":true}`, "application/json")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"released":"192.0.2.1"`) {
		t.Fatalf("release: %d %s", w.Code, w.Body)
	}
	if st := c.StreamStatus(); !st.Enforced || st.Configured {
		t.Fatalf("still bound: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(dir, collector.LockFile)); !os.IsNotExist(err) {
		t.Fatalf("kept address not removed: %v", err)
	}
	if w := post(`{"confirm":true}`, "application/json"); w.Code != 200 || strings.Contains(w.Body.String(), "released") {
		t.Fatalf("second release: %d %s", w.Code, w.Body)
	}
}
