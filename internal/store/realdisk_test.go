package store

import (
	"fmt"
	"os"
	"testing"
	"time"
)

// The guard tests elsewhere fake the file system's free space. This one runs
// on a real small file system (VYOS_REALDISK is a directory on, say, a 32 MB
// tmpfs): a small router disk is always under the 1 GB the guard wants free,
// so every pass removes all the detail it may, and must leave the store
// healthy: the last hour kept, the summaries whole, writing and reopening
// still working, and the disk with more free space than before.
func TestGuardOnARealSmallDisk(t *testing.T) {
	root := os.Getenv("VYOS_REALDISK")
	if root == "" {
		t.Skip("set VYOS_REALDISK to a directory on a small file system")
	}
	dir, err := os.MkdirTemp(root, "guard-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	open := func() *Store {
		s, err := Open(Options{Dir: dir, Threads: 1, RawDays: RecordDays, RollupDays: 2, Now: func() time.Time { return now }, DiskSpace: diskSpace})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := open()
	const hours = 24
	start := now.Add(-hours * time.Hour)
	for h := 0; h < hours; h++ {
		ts := start.Add(time.Duration(h)*time.Hour + 30*time.Minute)
		rows := make([]Row, 4000)
		for i := range rows {
			// distinct addresses and ports so the Parquet segment has real size
			rows[i] = Row{TS: ts, Src: fmt.Sprintf("10.%d.%d.%d", h, i/250, i%250), Dst: fmt.Sprintf("203.0.%d.%d", i/250, i%250), SPort: uint16(1024 + i), DPort: 443, Proto: 6,
				Client: fmt.Sprintf("10.%d.%d.%d", h, i/250, i%250), Server: fmt.Sprintf("203.0.%d.%d", i/250, i%250), App: "HTTPS", Exporter: "127.0.0.1", Bytes: 1000 + uint64(i), Wire: 1000 + uint64(i), Pkts: 1, Flows: 1}
		}
		if err := s.AppendRows(rows); err != nil {
			t.Fatalf("hour %d: %v", h, err)
		}
		addMinute(t, s, ts.Truncate(time.Minute), "HTTPS", 1000)
		if err := s.Seal(ts.Add(time.Hour)); err != nil {
			t.Fatalf("seal %d: %v", h, err)
		}
	}
	freeBefore, total, ok := diskSpace(dir)
	if !ok || total > 1<<30 {
		t.Fatalf("not a small file system: %d bytes, ok %v", total, ok)
	}
	var before int
	s.DB.QueryRow(`SELECT count(*) FROM segments`).Scan(&before)
	if err := s.Retain(now); err != nil {
		t.Fatalf("the guard pass failed: %v", err)
	}
	var after, minutes, hourRows int
	s.DB.QueryRow(`SELECT count(*) FROM segments`).Scan(&after)
	s.DB.QueryRow(`SELECT count(*) FROM r_ts`).Scan(&minutes)
	s.DB.QueryRow(`SELECT count(*) FROM r_hour`).Scan(&hourRows)
	freeAfter, _, _ := diskSpace(dir)
	cut, short := s.GuardCut()
	t.Logf("disk %d MB: segments %d -> %d, free %d -> %d MB, cut %v short %v, minutes %d, hours %d", total>>20, before, after, freeBefore>>20, freeAfter>>20, cut.Format(time.RFC3339), short, minutes, hourRows)
	if before != hours || after >= before || after < 1 {
		t.Errorf("segments %d -> %d: the oldest should go, the last hour stay", before, after)
	}
	if cut.IsZero() || !short {
		t.Errorf("a small disk is always short of 1 GB: cut %v short %v", cut, short)
	}
	if freeAfter <= freeBefore {
		t.Errorf("no space was freed: %d -> %d", freeBefore, freeAfter)
	}
	if minutes != hours || hourRows < hours-1 {
		t.Errorf("summaries touched: %d minute rows, %d hour rows", minutes, hourRows)
	}
	// still writable, and the history is still there after a restart
	if err := s.AppendRows([]Row{flowRow(now.Add(-10*time.Minute), 500)}); err != nil {
		t.Fatalf("writing after the guard: %v", err)
	}
	if err := s.Seal(now); err != nil {
		t.Fatalf("sealing after the guard: %v", err)
	}
	s.Close()
	s = open()
	defer s.Close()
	var again int
	s.DB.QueryRow(`SELECT count(*) FROM r_hour`).Scan(&again)
	if again < hours-1 {
		t.Errorf("hourly history after reopening: %d", again)
	}
}
