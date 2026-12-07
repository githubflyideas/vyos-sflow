package store

import (
	"database/sql"
	"testing"
	"time"
)

func openHistory(t *testing.T, now *time.Time) *Store {
	t.Helper()
	s, err := Open(Options{Dir: t.TempDir(), Threads: 1, Now: func() time.Time { return *now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func addMinute(t *testing.T, s *Store, ts time.Time, app string, wire uint64) {
	t.Helper()
	if err := s.AppendRollups(map[TSKey]*Counters{{TS: ts, App: app}: {Wire: wire}}, nil, nil); err != nil {
		t.Fatal(err)
	}
}

func hourWire(t *testing.T, s *Store, hour time.Time, app string) (uint64, bool) {
	t.Helper()
	var w sql.NullInt64
	if err := s.DB.QueryRow(`SELECT sum(wire) FROM r_hour WHERE ts = ? AND app = ?`, hour.UTC(), app).Scan(&w); err != nil {
		t.Fatal(err)
	}
	return uint64(w.Int64), w.Valid
}

// Minutes that reach r_ts after their hour was copied are counted when the
// window is rewritten; a copy made once would lose them for good.
func TestHistoryTakesLateMinutes(t *testing.T) {
	now := time.Date(2026, 10, 30, 12, 30, 0, 0, time.UTC)
	s := openHistory(t, &now)
	h := time.Date(2026, 10, 30, 10, 0, 0, 0, time.UTC)
	addMinute(t, s, h.Add(5*time.Minute), "HTTPS", 100)
	addMinute(t, s, h.Add(5*time.Minute), "HTTPS", 20) // a second partial row of the same minute
	if err := s.Retain(now); err != nil {
		t.Fatal(err)
	}
	if w, _ := hourWire(t, s, h, "HTTPS"); w != 120 {
		t.Fatalf("10:00 = %d, want 120", w)
	}
	addMinute(t, s, h.Add(7*time.Minute), "HTTPS", 50) // late
	now = now.Add(time.Hour)
	if err := s.Retain(now); err != nil {
		t.Fatal(err)
	}
	if w, _ := hourWire(t, s, h, "HTTPS"); w != 170 {
		t.Fatalf("10:00 after a late minute = %d, want 170", w)
	}
	// rewriting is idempotent: nothing new, nothing doubled
	if err := s.Retain(now); err != nil {
		t.Fatal(err)
	}
	if w, _ := hourWire(t, s, h, "HTTPS"); w != 170 {
		t.Fatalf("10:00 after a second pass = %d, want 170", w)
	}
}

// The first run takes every complete hour r_ts still has, and an hour the
// cleanup has begun to cut is never rewritten smaller, even when it
// is the newest hour written (nothing came in since: the window reaches
// back to it).
func TestHistoryBackfillAndCutHour(t *testing.T) {
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	s := openHistory(t, &now)
	old := now.Add(-48 * time.Hour) // 12:00 two days back: the oldest whole hour
	addMinute(t, s, old.Add(10*time.Minute), "SSH", 10)
	addMinute(t, s, old.Add(50*time.Minute), "SSH", 30)
	if err := s.Retain(now); err != nil {
		t.Fatal(err)
	}
	if w, _ := hourWire(t, s, old, "SSH"); w != 40 {
		t.Fatalf("backfilled hour = %d, want 40", w)
	}
	// half an hour on, r_ts has lost 12:10 but not 12:50
	now = now.Add(30 * time.Minute)
	// two passes: the first rewrites before it cuts, the second finds the
	// hour already cut
	for i := 0; i < 2; i++ {
		if err := s.Retain(now); err != nil {
			t.Fatal(err)
		}
	}
	var left int
	s.DB.QueryRow(`SELECT count(*) FROM r_ts WHERE ts < ?`, old.Add(time.Hour)).Scan(&left)
	if left != 1 {
		t.Fatalf("fixture: r_ts keeps %d rows of the cut hour, want 1", left)
	}
	if w, _ := hourWire(t, s, old, "SSH"); w != 40 {
		t.Fatalf("hour being cut = %d, want 40 untouched", w)
	}
}

// 125 days are kept, and no more.
func TestHistoryKeeps125Days(t *testing.T) {
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	s := openHistory(t, &now)
	for _, d := range []int{126, 124} {
		if _, err := s.DB.Exec(`INSERT INTO r_hour (ts, app, wire) VALUES (?, 'HTTPS', 1)`, now.AddDate(0, 0, -d)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Retain(now); err != nil {
		t.Fatal(err)
	}
	if _, ok := hourWire(t, s, now.AddDate(0, 0, -126), "HTTPS"); ok {
		t.Error("an hour over 125 days old is kept")
	}
	if _, ok := hourWire(t, s, now.AddDate(0, 0, -124), "HTTPS"); !ok {
		t.Error("an hour within 125 days is gone")
	}
	// clearing all flow data clears it too
	if _, err := s.PurgeBefore(time.Time{}); err != nil {
		t.Fatal(err)
	}
	var n int
	s.DB.QueryRow(`SELECT count(*) FROM r_hour`).Scan(&n)
	if n != 0 {
		t.Errorf("r_hour keeps %d rows after clearing everything", n)
	}
}

// 120 days of hours ending before the current one; the first hour recorded
// left out as possibly partial; an hour with nothing recorded null; the
// applications past the top k summed as __other__.
func TestHistoryHours(t *testing.T) {
	now := time.Date(2026, 3, 5, 10, 20, 0, 0, time.UTC)
	s := openHistory(t, &now)
	cur := now.Truncate(time.Hour)
	for _, r := range []struct {
		ago  int // hours before the current hour
		app  string
		wire uint64
	}{
		{6, "HTTPS", 1}, // the first recorded: left out
		{5, "HTTPS", 100}, {5, "DNS", 7}, {5, "NTP", 3},
		{3, "HTTPS", 50},
		{0, "HTTPS", 9}, // the current hour: not over, left out
	} {
		if _, err := s.DB.Exec(`INSERT INTO r_hour (ts, app, wire) VALUES (?, ?, ?)`, cur.Add(-time.Duration(r.ago)*time.Hour), r.app, r.wire); err != nil {
			t.Fatal(err)
		}
	}
	h, err := s.History(now, 2)
	if err != nil {
		t.Fatal(err)
	}
	last := HistoryHours - 1
	if len(h.Times) != HistoryHours || h.Times[last] != cur.Add(-time.Hour).UnixMilli() || h.Step != 3600 {
		t.Fatalf("hours: %d, last %v, step %d", len(h.Times), time.UnixMilli(h.Times[last]).UTC(), h.Step)
	}
	if got := h.Names; len(got) != 3 || got[0] != "HTTPS" || got[1] != "DNS" || got[2] != "__other__" {
		t.Fatalf("names %v, want HTTPS, DNS, __other__", got)
	}
	at := func(name string, ago int) *float64 {
		for k, n := range h.Names {
			if n == name {
				return h.Values[k][HistoryHours-ago]
			}
		}
		t.Fatalf("no series %q", name)
		return nil
	}
	if v := at("HTTPS", 6); v != nil {
		t.Errorf("first recorded hour = %v, want left out", *v)
	}
	if v := at("HTTPS", 5); v == nil || *v != 100 {
		t.Errorf("5 hours ago = %v, want 100", v)
	}
	if v := at("__other__", 5); v == nil || *v != 3 {
		t.Errorf("5 hours ago other = %v, want 3", v)
	}
	if v := at("DNS", 3); v == nil || *v != 0 {
		t.Errorf("a recorded hour without the app = %v, want 0", v)
	}
	if v := at("HTTPS", 4); v != nil {
		t.Errorf("an hour with nothing recorded = %v, want null", *v)
	}
}

func TestHistoryEmpty(t *testing.T) {
	now := time.Date(2026, 3, 5, 3, 0, 0, 0, time.UTC)
	s := openHistory(t, &now)
	h, err := s.History(now, 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Times) != HistoryHours || len(h.Names) != 0 || len(h.Values) != 0 {
		t.Fatalf("empty history: %d hours, names %v", len(h.Times), h.Names)
	}
}
