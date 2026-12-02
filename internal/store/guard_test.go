package store

import (
	"os"
	"testing"
	"time"
)

// fakeDisk is a file system of total bytes whose free space the test sets.
type fakeDisk struct{ free, total uint64 }

func (d *fakeDisk) space(string) (uint64, uint64, bool) { return d.free, d.total, true }

// openGuarded opens a store keeping five days, with hours of flow detail
// sealed one segment per hour ending at now, and their minute summaries.
func openGuarded(t *testing.T, now *time.Time, disk *fakeDisk, hours int) *Store {
	t.Helper()
	s, err := Open(Options{Dir: t.TempDir(), Threads: 1, RawDays: 5, RollupDays: 5, Now: func() time.Time { return *now }, DiskSpace: disk.space})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	start := now.Add(-time.Duration(hours) * time.Hour)
	for h := 0; h < hours; h++ {
		ts := start.Add(time.Duration(h)*time.Hour + 30*time.Minute)
		if err := s.AppendRows([]Row{{TS: ts, Src: "10.0.0.1", Dst: "203.0.113.9", DPort: 443, Proto: 6, Client: "10.0.0.1", Server: "203.0.113.9", App: "HTTPS", Bytes: 1000, Wire: 1000, Pkts: 1, Flows: 1}}); err != nil {
			t.Fatal(err)
		}
		addMinute(t, s, ts.Truncate(time.Minute), "HTTPS", 1000)
		if err := s.Seal(ts.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func segmentCount(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	if err := s.DB.QueryRow(`SELECT count(*) FROM segments`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestGuardLeavesAHealthyDisk(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	disk := &fakeDisk{free: 50 << 30, total: 100 << 30}
	s := openGuarded(t, &now, disk, 10)
	before := segmentCount(t, s)
	if err := s.Retain(now); err != nil {
		t.Fatal(err)
	}
	if got := segmentCount(t, s); got != before {
		t.Fatalf("segments %d -> %d on a healthy disk", before, got)
	}
	if cut, short := s.GuardCut(); !cut.IsZero() || short {
		t.Fatalf("guard reports cut %v short %v on a healthy disk", cut, short)
	}
}

// Short of space, the oldest segments go first, whole, until enough is
// free; the minute summaries start where the detail does; the hourly
// history keeps every hour; and the next pass does not rewrite an hour the
// guard cut into.
func TestGuardRemovesOldestDetailFirst(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	disk := &fakeDisk{free: 50 << 30, total: 100 << 30}
	s := openGuarded(t, &now, disk, 10)
	if err := s.Retain(now); err != nil { // write the hourly history
		t.Fatal(err)
	}
	var seg int64
	fi, err := os.Stat(s.segCache[0].path)
	if err != nil {
		t.Fatal(err)
	}
	seg = fi.Size()
	// short by a little more than two segments: three must go
	disk.free = 5<<30 - uint64(2*seg) - 1 // 100 GB keeps 5 GB
	if err := s.Retain(now); err != nil {
		t.Fatal(err)
	}
	if got := segmentCount(t, s); got != 7 {
		t.Fatalf("%d segments left, want 7", got)
	}
	cut, short := s.GuardCut()
	want := now.Add(-7*time.Hour - 30*time.Minute) // the third segment's last row, 04:30
	if !cut.After(want) || cut.After(want.Add(time.Second)) || short {
		t.Fatalf("cut %v short %v, want just after %v, not short", cut, short, want)
	}
	var old int
	s.DB.QueryRow(`SELECT count(*) FROM r_ts WHERE ts < ?`, cut).Scan(&old)
	if old != 0 {
		t.Errorf("%d minute rows kept before the cut", old)
	}
	var hours int
	s.DB.QueryRow(`SELECT count(*) FROM r_hour`).Scan(&hours)
	if hours != 10 {
		t.Errorf("hourly history has %d hours, want all 10", hours)
	}
	if f := s.guardFloor(); !f.Equal(cut) {
		t.Errorf("floor %v, want %v", f, cut)
	}
	// with space again, a later pass leaves the cut hours as they were
	disk.free = 50 << 30
	now = now.Add(-30 * time.Minute) // keep the window over the cut hour
	if err := s.Retain(now.Add(30 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	if w, _ := hourWire(t, s, want.Truncate(time.Hour), "HTTPS"); w != 1000 {
		t.Errorf("hour cut into = %d, want 1000 kept", w)
	}
}

// Never the last hour; still short is reported, not hidden.
func TestGuardKeepsTheLastHour(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	disk := &fakeDisk{free: 0, total: 100 << 30}
	s := openGuarded(t, &now, disk, 4)
	if err := s.Retain(now); err != nil {
		t.Fatal(err)
	}
	var last int
	s.DB.QueryRow(`SELECT count(*) FROM segments WHERE max_ts >= ?`, now.Add(-time.Hour)).Scan(&last)
	if last != 1 {
		t.Fatalf("last hour's segment: %d, want kept", last)
	}
	if _, short := s.GuardCut(); !short {
		t.Error("an empty disk is not reported short")
	}
}
