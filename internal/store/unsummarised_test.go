package store

import (
	"testing"
	"time"
)

// The hours a deleted device still counts in are read from the flow records
// only while summaries for them are kept. Once retention has removed those
// summaries the note goes, so it does not widen with every deletion for
// good.
func TestUnsummarisedNoteEndsWithItsSummaries(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	s, err := Open(Options{Dir: t.TempDir(), Threads: 1, RawDays: RecordDays, RollupDays: 7, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// still within the summaries kept: the note stays
	if err := s.noteUnsummarised(now.Add(-72*time.Hour), now.Add(-70*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.Retain(now); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := s.unsummarised(); !ok {
		t.Fatal("note removed while its summaries are kept")
	}
	// a week later those summaries are gone, and so is the note
	later := now.Add(8 * 24 * time.Hour)
	if err := s.Retain(later); err != nil {
		t.Fatal(err)
	}
	if f, to, ok := s.unsummarised(); ok {
		t.Fatalf("note %v–%v kept after its summaries went", f, to)
	}
	if !s.summariesOK(Query{From: now.Add(-72 * time.Hour), To: now}) {
		t.Fatal("summaries still refused")
	}
}

// DiskShort is the guard's own test of free space, asked between its
// hourly passes.
func TestDiskShort(t *testing.T) {
	for _, c := range []struct {
		free, total uint64
		short       bool
	}{
		{2 << 30, 8 << 30, false},   // 2 GB free of 8: more than the 1 GB kept
		{512 << 20, 8 << 30, true},  // 512 MB free of 8 GB
		{6 << 30, 100 << 30, false}, // 6 GB free of 100: above the 5 GB cap
		{4 << 30, 100 << 30, true},
	} {
		s := &Store{opt: Options{DiskSpace: func(string) (uint64, uint64, bool) { return c.free, c.total, true }}}
		if got := s.DiskShort(); got != c.short {
			t.Errorf("free %d of %d: short %v, want %v", c.free>>20, c.total>>20, got, c.short)
		}
	}
	s := &Store{opt: Options{DiskSpace: func(string) (uint64, uint64, bool) { return 0, 0, false }}}
	if s.DiskShort() {
		t.Error("short when the disk cannot be measured")
	}
}

// A deleted device's hours that have passed out of the flow records are
// answered from the summaries: reading the records there would show
// nothing at all, for every device, on the History page's day tabs.
func TestDeletedDeviceHoursPastTheRecordsUseSummaries(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	s, err := Open(Options{Dir: t.TempDir(), Threads: 1, RawDays: RecordDays, RollupDays: 7, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	h := now.Add(-72 * time.Hour)
	host := map[HostKey]*Counters{{TS: h, IP: "10.1.1.1", Role: 1, Internal: true}: {Bytes: 1000, Wire: 1000, Pkts: 1, Flows: 1}}
	ts := map[TSKey]*Counters{{TS: h, App: "HTTPS"}: {Bytes: 1000, Wire: 1000, Pkts: 1, Flows: 1}}
	if err := s.AppendRollups(ts, host, nil); err != nil {
		t.Fatal(err)
	}
	// a device was deleted when this hour was still in the flow records
	if err := s.noteUnsummarised(h.Add(-time.Hour), h.Add(10*time.Hour)); err != nil {
		t.Fatal(err)
	}
	rows, err := s.TopN(Query{From: h, To: h.Add(2 * time.Hour)}, "client", 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("day tab after a deletion: %d rows %v", len(rows), err)
	}
}
