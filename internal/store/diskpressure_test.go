package store

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The write-side guard: a disk that fills before there is old detail to
// remove must turn new rows away and count them, keep the store
// healthy, and resume by itself when space returns. The fake disk is
// 64 MB, so the critical level is 4 MB and flow rows keep 6 MB free.

func openPressure(t *testing.T, now *time.Time, disk *fakeDisk) *Store {
	t.Helper()
	s, err := Open(Options{Dir: t.TempDir(), Threads: 1, RawDays: 5, RollupDays: 5,
		Now: func() time.Time { return *now }, DiskSpace: disk.space})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func pressureRows(ts time.Time, n int) []Row {
	rows := make([]Row, n)
	for i := range rows {
		rows[i] = Row{TS: ts, Src: fmt.Sprintf("192.168.%d.%d", i/250, i%250),
			Dst: fmt.Sprintf("203.0.%d.%d", i/250, i%250), SPort: uint16(1024 + i),
			DPort: 443, Proto: 6, Client: fmt.Sprintf("192.168.%d.%d", i/250, i%250),
			Server: fmt.Sprintf("203.0.%d.%d", i/250, i%250), App: "HTTPS",
			Exporter: "127.0.0.1", Bytes: 1000, Wire: 1000, Pkts: 1, Flows: 1}
	}
	return rows
}

func hotCount(t *testing.T, s *Store) int64 {
	t.Helper()
	return countRows(t, s, `SELECT count(*) FROM hot`)
}

// At the floor, a whole batch is dropped and counted, the store stays
// readable, the pressure is reported, and writing resumes when space
// returns — no restart, nothing deleted by hand.
func TestDiskPressureDropsAndResumes(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 37, 0, 0, time.UTC) // not on the hour
	// A big disk: critical is 64 MB, flow rows keep 65 MB free, and
	// short reports pressure rather than the unmet reserve.
	disk := &fakeDisk{free: 50 << 30, total: 100 << 30}
	s := openPressure(t, &now, disk)
	if err := s.AppendRows(pressureRows(now, 100)); err != nil {
		t.Fatal(err)
	}
	disk.free = 65 << 20 // exactly the flow floor: critical + margin
	if err := s.AppendRows(pressureRows(now, 10000)); err != nil {
		t.Fatalf("dropping must not be an error: %v", err)
	}
	if got := s.DiskDropped(); got != 10000 {
		t.Errorf("disk_dropped %d, want 10000", got)
	}
	if got := hotCount(t, s); got != 100 {
		t.Errorf("hot rows %d, want the original 100", got)
	}
	if _, short := s.GuardCut(); !short {
		t.Error("pressure not reported short")
	}
	// Summaries keep a lower floor and still write at the flow floor.
	host := map[HostKey]*Counters{{TS: now, IP: "192.168.0.1", Role: 1, Internal: true}: {Wire: 5}}
	if err := s.AppendRollups(nil, host, nil); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_host`); n != 1 {
		t.Errorf("summary rows %d at the flow floor, want 1", n)
	}
	// Below the summaries' floor (half the critical level) they are
	// dropped and counted too.
	disk.free = 16 << 20
	host = map[HostKey]*Counters{{TS: now, IP: "192.168.0.2", Role: 1, Internal: true}: {Wire: 5}}
	if err := s.AppendRollups(nil, host, nil); err != nil {
		t.Fatal(err)
	}
	if got := s.DiskDropped(); got != 10001 {
		t.Errorf("disk_dropped %d, want 10001", got)
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_host`); n != 1 {
		t.Errorf("summary rows %d below the summaries' floor, want 1", n)
	}
	// Space returns: writing resumes and the pressure clears.
	disk.free = 50 << 30
	if err := s.AppendRows(pressureRows(now, 50)); err != nil {
		t.Fatal(err)
	}
	if got := hotCount(t, s); got != 150 {
		t.Errorf("hot rows %d after space returned, want 150", got)
	}
	if _, short := s.GuardCut(); short {
		t.Error("pressure still reported after space returned")
	}
}

// A batch that only partly fits is written part-way, and every row is
// accounted for: written plus dropped is the batch.
func TestDiskPressurePartialBatch(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 37, 0, 0, time.UTC)
	disk := &fakeDisk{free: 60 << 20, total: 64 << 20}
	s := openPressure(t, &now, disk)
	if err := s.AppendRows(pressureRows(now, 10)); err != nil {
		t.Fatal(err)
	}
	// Room above the floor for about a thousand rows: free space
	// shrinks by whatever the data directory grows, as on a real disk.
	base := dirBytes(t, s.opt.Dir)
	s.opt.DiskSpace = func(string) (uint64, uint64, bool) {
		grown := dirBytes(t, s.opt.Dir) - base
		free := int64(6<<20) + 1000*flowRowWriteBytes - grown
		if free < 0 {
			free = 0
		}
		return uint64(free), 64 << 20, true
	}
	if err := s.AppendRows(pressureRows(now, 5000)); err != nil {
		t.Fatal(err)
	}
	written := hotCount(t, s) - 10
	dropped := int64(s.DiskDropped())
	if written <= 0 || dropped <= 0 {
		t.Errorf("written %d dropped %d, want both some", written, dropped)
	}
	if written+dropped != 5000 {
		t.Errorf("written %d + dropped %d != 5000", written, dropped)
	}
}

// Sealing is deferred under pressure — the rows stay in the hot table —
// and happens once there is room.
func TestDiskPressureDefersSeal(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 37, 0, 0, time.UTC)
	disk := &fakeDisk{free: 60 << 20, total: 64 << 20}
	s := openPressure(t, &now, disk)
	old := now.Add(-2 * time.Hour)
	if err := s.AppendRows(pressureRows(old, 2000)); err != nil {
		t.Fatal(err)
	}
	disk.free = 5 << 20
	if err := s.Seal(now); err != nil {
		t.Fatalf("a deferred seal must not be an error: %v", err)
	}
	if got := segmentCount(t, s); got != 0 {
		t.Errorf("segments %d under pressure, want 0", got)
	}
	if got := hotCount(t, s); got != 2000 {
		t.Errorf("hot rows %d after deferred seal, want 2000", got)
	}
	disk.free = 60 << 20
	if err := s.Seal(now); err != nil {
		t.Fatal(err)
	}
	if got := segmentCount(t, s); got != 1 {
		t.Errorf("segments %d after space returned, want 1", got)
	}
}

// Under pressure the retention pass removes unsealed detail older than
// the last hour — the same terms as sealed detail — and never the last
// hour itself, so recording can resume into the freed space.
func TestDiskPressureRetainKeepsLastHour(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 37, 0, 0, time.UTC)
	disk := &fakeDisk{free: 60 << 20, total: 64 << 20}
	s := openPressure(t, &now, disk)
	if err := s.AppendRows(pressureRows(now.Add(-2*time.Hour), 300)); err != nil {
		t.Fatal(err)
	}
	if err := s.AppendRows(pressureRows(now.Add(-10*time.Minute), 200)); err != nil {
		t.Fatal(err)
	}
	disk.free = 4 << 20 // at the critical level
	if err := s.Retain(now); err != nil {
		t.Fatal(err)
	}
	if got := hotCount(t, s); got != 200 {
		t.Errorf("hot rows %d, want only the last hour's 200", got)
	}
	cut, short := s.GuardCut()
	if !short {
		t.Error("critical disk not reported short")
	}
	if want := now.Add(-time.Hour); cut.Before(want) || cut.After(want.Add(time.Second)) {
		t.Errorf("guard cut %v, want about %v", cut, want)
	}
	// Even with nothing free at all, the last hour stays and the pass
	// itself does not fail.
	disk.free = 0
	if err := s.Retain(now); err != nil {
		t.Fatalf("retain on a full disk: %v", err)
	}
	if got := hotCount(t, s); got != 200 {
		t.Errorf("hot rows %d on a full disk, want the last hour's 200", got)
	}
	if err := s.AppendRows(pressureRows(now, 100)); err != nil {
		t.Fatal(err)
	}
	if got := s.DiskDropped(); got != 100 {
		t.Errorf("disk_dropped %d on a full disk, want 100", got)
	}
}

// A file system that cannot be measured keeps the old behaviour:
// everything is written.
func TestDiskPressureUnmeasuredDiskWrites(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 37, 0, 0, time.UTC)
	s, err := Open(Options{Dir: t.TempDir(), Threads: 1, RawDays: 5, RollupDays: 5,
		Now:       func() time.Time { return now },
		DiskSpace: func(string) (uint64, uint64, bool) { return 0, 0, false }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.AppendRows(pressureRows(now, 100)); err != nil {
		t.Fatal(err)
	}
	if got := hotCount(t, s); got != 100 {
		t.Errorf("hot rows %d on an unmeasured disk, want 100", got)
	}
	if got := s.DiskDropped(); got != 0 {
		t.Errorf("disk_dropped %d on an unmeasured disk, want 0", got)
	}
}

func dirBytes(t *testing.T, dir string) int64 {
	t.Helper()
	var total int64
	err := filepath.Walk(dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return total
}

// Space a removal frees inside the database file is credited to new
// writes once: after the retention pass removes old unsealed detail
// under pressure, recording resumes into that space even though the
// file system's free space has not moved.
func TestDiskPressureFreedSpaceCredit(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 37, 0, 0, time.UTC)
	disk := &fakeDisk{free: 60 << 20, total: 64 << 20}
	s := openPressure(t, &now, disk)
	if err := s.AppendRows(pressureRows(now.Add(-2*time.Hour), 20000)); err != nil {
		t.Fatal(err)
	}
	if err := s.Retain(now); err != nil { // fold the log while healthy
		t.Fatal(err)
	}
	disk.free = 5 << 20 // below the flow floor
	if err := s.AppendRows(pressureRows(now, 100)); err != nil {
		t.Fatal(err)
	}
	if got := s.DiskDropped(); got != 100 {
		t.Fatalf("disk_dropped %d at the floor before any removal, want 100", got)
	}
	if err := s.Retain(now); err != nil { // removes the old detail
		t.Fatal(err)
	}
	if got := hotCount(t, s); got != 0 {
		t.Fatalf("hot rows %d after the removal, want 0", got)
	}
	if err := s.AppendRows(pressureRows(now, 1000)); err != nil {
		t.Fatal(err)
	}
	if got := hotCount(t, s); got == 0 {
		t.Error("no rows written into the freed space")
	}
	if got := s.DiskDropped(); got > 100+1000 {
		t.Errorf("disk_dropped %d, want at most the two batches", got)
	}
}
