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
// 48-hour cleanup has begun to cut is never rewritten smaller, even when it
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

// A year is kept, and no more.
func TestHistoryKeepsAYear(t *testing.T) {
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	s := openHistory(t, &now)
	for _, d := range []int{367, 300} {
		if _, err := s.DB.Exec(`INSERT INTO r_hour VALUES (?, 'HTTPS', 1)`, now.AddDate(0, 0, -d)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Retain(now); err != nil {
		t.Fatal(err)
	}
	if _, ok := hourWire(t, s, now.AddDate(0, 0, -367), "HTTPS"); ok {
		t.Error("a day over a year old is kept")
	}
	if _, ok := hourWire(t, s, now.AddDate(0, 0, -300), "HTTPS"); !ok {
		t.Error("a day within the year is gone")
	}
	// the 48-hour cleanup never reaches it
	var n int
	s.DB.QueryRow(`SELECT count(*) FROM r_hour`).Scan(&n)
	if n != 1 {
		t.Errorf("r_hour has %d rows, want 1", n)
	}
	// clearing all flow data clears it too
	if _, err := s.PurgeBefore(time.Time{}); err != nil {
		t.Fatal(err)
	}
	s.DB.QueryRow(`SELECT count(*) FROM r_hour`).Scan(&n)
	if n != 0 {
		t.Errorf("r_hour keeps %d rows after clearing everything", n)
	}
}

// Days are the viewer's days; the first day is left out when recording
// began after its midnight; a day with nothing recorded is null; the
// applications past the top k are summed as __other__.
func TestHistoryViewerDays(t *testing.T) {
	now := time.Date(2026, 3, 5, 3, 0, 0, 0, time.UTC) // noon on the 5th in Tokyo
	s := openHistory(t, &now)
	for _, r := range []struct {
		ts   time.Time
		app  string
		wire uint64
	}{
		{time.Date(2026, 3, 2, 15, 0, 0, 0, time.UTC), "HTTPS", 1},   // 00:00 on the 3rd, Tokyo
		{time.Date(2026, 3, 3, 14, 0, 0, 0, time.UTC), "HTTPS", 100}, // 23:00 on the 3rd, Tokyo
		{time.Date(2026, 3, 3, 15, 0, 0, 0, time.UTC), "HTTPS", 200}, // 00:00 on the 4th, Tokyo
		{time.Date(2026, 3, 3, 16, 0, 0, 0, time.UTC), "DNS", 7},
		{time.Date(2026, 3, 3, 17, 0, 0, 0, time.UTC), "NTP", 3},
		{time.Date(2026, 3, 4, 16, 0, 0, 0, time.UTC), "HTTPS", 9}, // the 5th, Tokyo: today, left out
	} {
		if _, err := s.DB.Exec(`INSERT INTO r_hour VALUES (?, ?, ?)`, r.ts, r.app, r.wire); err != nil {
			t.Fatal(err)
		}
	}
	val := func(h *History, name string, i int) *float64 {
		for k, n := range h.Names {
			if n == name {
				return h.Values[k][i]
			}
		}
		t.Fatalf("no series %q in %v", name, h.Names)
		return nil
	}
	tokyo, err := s.History(Query{ZoneOffset: 9 * time.Hour}, now, 2)
	if err != nil {
		t.Fatal(err)
	}
	last := HistoryDays - 1
	if len(tokyo.Times) != HistoryDays || tokyo.Times[last] != time.Date(2026, 3, 3, 15, 0, 0, 0, time.UTC).UnixMilli() {
		t.Fatalf("last day starts %v, want midnight on the 4th in Tokyo", time.UnixMilli(tokyo.Times[last]).UTC())
	}
	if got := tokyo.Names; len(got) != 3 || got[0] != "HTTPS" || got[1] != "DNS" || got[2] != "__other__" {
		t.Fatalf("names %v, want HTTPS, DNS, __other__", got)
	}
	if v := val(tokyo, "HTTPS", last-1); v == nil || *v != 101 {
		t.Errorf("Tokyo 3rd = %v, want 101", v)
	}
	if v := val(tokyo, "HTTPS", last); v == nil || *v != 200 {
		t.Errorf("Tokyo 4th = %v, want 200", v)
	}
	if v := val(tokyo, "__other__", last); v == nil || *v != 3 {
		t.Errorf("Tokyo 4th other = %v, want 3", v)
	}
	if v := val(tokyo, "__other__", last-1); v == nil || *v != 0 {
		t.Errorf("a recorded day without the app = %v, want 0", v)
	}
	if v := val(tokyo, "HTTPS", last-2); v != nil {
		t.Errorf("a day with nothing recorded = %v, want null", *v)
	}
	// on UTC, recording began at 15:00 on the 2nd: that day is left out
	utc, err := s.History(Query{}, now, 8)
	if err != nil {
		t.Fatal(err)
	}
	if v := val(utc, "HTTPS", last-2); v != nil {
		t.Errorf("UTC 2nd, partial = %v, want null", *v)
	}
	if v := val(utc, "HTTPS", last-1); v == nil || *v != 300 {
		t.Errorf("UTC 3rd = %v, want 300", v)
	}
	if v := val(utc, "HTTPS", last); v == nil || *v != 9 {
		t.Errorf("UTC 4th = %v, want 9", v)
	}
}

func TestHistoryEmpty(t *testing.T) {
	now := time.Date(2026, 3, 5, 3, 0, 0, 0, time.UTC)
	s := openHistory(t, &now)
	h, err := s.History(Query{}, now, 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Times) != HistoryDays || len(h.Names) != 0 || len(h.Values) != 0 {
		t.Fatalf("empty history: %d days, names %v", len(h.Times), h.Names)
	}
}
