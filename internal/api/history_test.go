package api

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/store"
)

func TestHistoryWindow(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 34, 56, 789000000, time.UTC)
	for _, tc := range []struct {
		q    string
		span time.Duration
		bad  bool
	}{
		{"", time.Hour, false}, {"range=15m", 15 * time.Minute, false}, {"range=30m", 30 * time.Minute, false}, {"range=1h", time.Hour, false}, {"range=2h", 2 * time.Hour, false}, {"range=4h", 4 * time.Hour, false}, {"range=6h", 6 * time.Hour, false}, {"range=8h", 8 * time.Hour, false}, {"range=12h", 12 * time.Hour, false}, {"range=18h", 18 * time.Hour, false}, {"range=1d", 24 * time.Hour, false}, {"range=2d", 48 * time.Hour, false}, {"range=24h", 24 * time.Hour, false}, {"range=48h", 48 * time.Hour, false}, {"range=3d", 72 * time.Hour, false}, {"range=4d", 96 * time.Hour, false}, {"range=5d", 5 * 24 * time.Hour, false}, {"range=6d", 6 * 24 * time.Hour, false}, {"range=7d", 7 * 24 * time.Hour, false}, {"range=8d", 8 * 24 * time.Hour, false}, {"range=9d", 0, true}, {"range=30d", 0, true},
		{"range=", 0, true}, {"range=unknown", 0, true}, {"from=1", 0, true}, {"to=1", 0, true}, {"from=&to=", 0, true},
		{fmt.Sprintf("range=30d&from=%d&to=%d", now.Add(-time.Hour).UnixMilli(), now.UnixMilli()), 0, true},
		{fmt.Sprintf("from=%d&to=%d", now.Add(-9*24*time.Hour).UnixMilli(), now.UnixMilli()), 0, true},
		{fmt.Sprintf("from=%d&to=%d", now.Add(-10*24*time.Hour).UnixMilli(), now.Add(-8*24*time.Hour).UnixMilli()), 0, true},
		{fmt.Sprintf("from=%d&to=%d", now.Add(-48*time.Hour).UnixMilli(), now.UnixMilli()), 48 * time.Hour, false},
		{fmt.Sprintf("from=%d&to=%d", now.UnixMilli(), now.Add(time.Hour).UnixMilli()), 0, true},
		{fmt.Sprintf("from=%d&to=%d", now.Add(-5*24*time.Hour).UnixMilli(), now.UnixMilli()), 5 * 24 * time.Hour, false},
		{fmt.Sprintf("from=%d&to=%d", now.Add(-8*24*time.Hour-time.Millisecond).UnixMilli(), now.Add(-time.Millisecond).UnixMilli()), 0, true},
		{fmt.Sprintf("from=%d&to=%d", now.Add(-8*24*time.Hour).UnixMilli(), now.Add(-24*time.Hour).UnixMilli()), 7 * 24 * time.Hour, false},
		{fmt.Sprintf("from=%d&to=%d", now.Add(-8*24*time.Hour).UnixMilli(), now.UnixMilli()), 8 * 24 * time.Hour, false},
		{fmt.Sprintf("range=9d&from=%d&to=%d", now.Add(-time.Hour).UnixMilli(), now.UnixMilli()), 0, true},
	} {
		v, _ := url.ParseQuery(tc.q)
		from, to, err := historyWindow(v, now)
		if (err != nil) != tc.bad {
			t.Errorf("%q err=%v want bad=%v", tc.q, err, tc.bad)
			continue
		}
		if err == nil && (to.Sub(from) != tc.span || from.Before(now.Add(-8*24*time.Hour))) {
			t.Errorf("%q range %s..%s", tc.q, from, to)
		}
	}
}

// The overview answers with what its page draws and nothing else: ranking
// every address of two days for a list no page shows made the 24- and
// 48-hour views take many seconds.
func TestOverviewOmitsWhatNoPageShows(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(store.Options{Dir: dir, Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := &Server{Store: st}
	w := httptest.NewRecorder()
	s.overview(w, httptest.NewRequest("GET", "/api/overview?range=48h", nil))
	if w.Code != 200 {
		t.Fatalf("overview: %d %s", w.Code, w.Body)
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"totals", "series", "now_bps", "peak_bps"} {
		if _, ok := out[k]; !ok {
			t.Errorf("overview lacks %q", k)
		}
	}
	for _, k := range []string{"top_hosts", "top_apps", "proto"} {
		if _, ok := out[k]; ok {
			t.Errorf("overview still computes %q", k)
		}
	}
	if strings.Contains(string(out["totals"]), "hosts") {
		t.Errorf("overview still counts hosts: %s", out["totals"])
	}
}

// The TOP page's ranges end now and reach back exactly their span: a record
// just inside 2h/18h/2d counts, one just outside does not.
func TestTopRangesReachExactlyTheirSpan(t *testing.T) {
	st, err := store.Open(store.Options{Dir: t.TempDir(), Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now().UTC().Truncate(time.Second)
	ages := []struct {
		ip  string
		age time.Duration
	}{
		{"10.0.0.1", 119 * time.Minute},             // inside 2h
		{"10.0.0.2", 121 * time.Minute},             // outside 2h, inside 18h
		{"10.0.0.3", 17*time.Hour + 59*time.Minute}, // inside 18h
		{"10.0.0.4", 18*time.Hour + time.Minute},    // outside 18h, inside 2d
		{"10.0.0.5", 47*time.Hour + 59*time.Minute}, // inside 2d
		{"10.0.0.6", 48*time.Hour + time.Minute},    // outside 2d
	}
	var rows []store.Row
	for _, a := range ages {
		rows = append(rows, store.Row{TS: now.Add(-a.age), Src: a.ip, Dst: "10.0.1.1",
			Client: a.ip, Server: "10.0.1.1", App: "HTTPS", Exporter: "127.0.0.1",
			Bytes: 1000, Wire: 1000, Pkts: 1, Flows: 1})
	}
	if err := st.AppendRows(rows); err != nil {
		t.Fatal(err)
	}
	s := &Server{Store: st}
	for _, tc := range []struct {
		rng  string
		want []string
	}{
		{"2h", []string{"10.0.0.1"}},
		{"18h", []string{"10.0.0.1", "10.0.0.2", "10.0.0.3"}},
		{"2d", []string{"10.0.0.1", "10.0.0.2", "10.0.0.3", "10.0.0.4", "10.0.0.5"}},
	} {
		w := httptest.NewRecorder()
		s.topn(w, httptest.NewRequest("GET", "/api/topn?dim=client&range="+tc.rng, nil))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", tc.rng, w.Code, w.Body)
		}
		var out struct {
			Rows []store.TopRow `json:"rows"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		got := map[string]bool{}
		for _, r := range out.Rows {
			got[r.Key] = true
		}
		if len(got) != len(tc.want) {
			t.Errorf("%s: clients %v, want %v", tc.rng, got, tc.want)
		}
		for _, ip := range tc.want {
			if !got[ip] {
				t.Errorf("%s: missing %s (got %v)", tc.rng, ip, got)
			}
		}
	}
}

// The AS ranking is gone: dim=as is refused like any unknown dimension,
// with the unified JSON error.
func TestTopNRefusesASDimension(t *testing.T) {
	st, err := store.Open(store.Options{Dir: t.TempDir(), Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := &Server{Store: st}
	w := httptest.NewRecorder()
	s.topn(w, httptest.NewRequest("GET", "/api/topn?dim=as&range=1h", nil))
	if w.Code != 400 {
		t.Fatalf("dim=as: %d %s", w.Code, w.Body)
	}
	var e struct{ Error, Message string }
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil || e.Error != "bad_request" || e.Message == "" {
		t.Fatalf("dim=as error shape: %s (%v)", w.Body, err)
	}
}
