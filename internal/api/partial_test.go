package api

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/store"
)

// The overview and topn answers mark a period with minutes of no data
// partial, next to the totals and rankings that do not cover it whole.
func TestOverviewAndTopnMarkPartialPeriods(t *testing.T) {
	st, err := store.Open(store.Options{Dir: t.TempDir(), Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	begin := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Minute)
	var rows []store.Row
	for m := 0; m < 40; m++ {
		if m >= 10 && m < 30 {
			continue // twenty silent minutes
		}
		rows = append(rows, store.Row{TS: begin.Add(time.Duration(m) * time.Minute),
			Src: "10.0.0.1", Dst: "10.0.0.2", Client: "10.0.0.1", Server: "10.0.0.2",
			App: "HTTPS", Exporter: "127.0.0.1", InIf: 3, Bytes: 750000, Wire: 750000, Pkts: 1, Flows: 1})
	}
	if err := st.AppendRows(rows); err != nil {
		t.Fatal(err)
	}
	s := &Server{Store: st}
	span := fmt.Sprintf("from=%d&to=%d", begin.UnixMilli(), begin.Add(40*time.Minute).UnixMilli())
	for _, path := range []string{"/api/overview?" + span, "/api/topn?dim=host&" + span} {
		w := httptest.NewRecorder()
		if path[5] == 'o' {
			s.overview(w, httptest.NewRequest("GET", path, nil))
		} else {
			s.topn(w, httptest.NewRequest("GET", path, nil))
		}
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out["partial"] != true {
			t.Errorf("%s: partial = %v, want true (%s)", path, out["partial"], w.Body)
		}
	}
	// a fully covered stretch of the same data is not partial
	span = fmt.Sprintf("from=%d&to=%d", begin.UnixMilli(), begin.Add(10*time.Minute).UnixMilli())
	w := httptest.NewRecorder()
	s.topn(w, httptest.NewRequest("GET", "/api/topn?dim=host&"+span, nil))
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["partial"] != false {
		t.Errorf("covered topn partial = %v, want false", out["partial"])
	}
}
