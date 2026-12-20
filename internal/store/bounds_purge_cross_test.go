package store

import (
	"fmt"
	"testing"
	"time"
)

// The cardinality caps and per-exporter deletion compose: traffic that
// folded into the overflow bucket still carries its exporter, so
// deleting that exporter removes exactly its share — named rows and
// overflow alike — and leaves the other exporter's summaries and the
// totals honest. Traffic arriving after the deletion is stored again;
// the deleted history does not come back.
func TestPurgeAfterFolding(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	disk := &fakeDisk{free: 50 << 30, total: 100 << 30}
	s := openBounds(t, &now, disk)
	bucket := now.Add(-time.Hour)
	const expA, expB = "192.0.2.1", "192.0.2.2"

	host := map[HostKey]*Counters{}
	// 9000 hosts from A past the 8192 cap: the tail folds into the
	// overflow bucket. Five heavy hosts from B keep their names.
	for i := 0; i < 9000; i++ {
		ip := fmt.Sprintf("10.%d.%d.%d", (i>>16)&255, (i>>8)&255, i&255)
		host[HostKey{TS: bucket, IP: ip, Role: 1, Internal: true, Exporter: expA}] = &Counters{Wire: 10, Flows: 1}
	}
	for i := 0; i < 5; i++ {
		ip := fmt.Sprintf("172.16.0.%d", i+1)
		host[HostKey{TS: bucket, IP: ip, Role: 1, Internal: true, Exporter: expB}] = &Counters{Wire: 1000, Flows: 1}
	}
	err := s.AppendRollups(
		map[TSKey]*Counters{
			{TS: bucket, App: "HTTPS", Exporter: expA}: {Wire: 90000, Flows: 9000},
			{TS: bucket, App: "HTTPS", Exporter: expB}: {Wire: 5000, Flows: 5},
		},
		host,
		map[DimKey]*Counters{
			{TS: bucket, Dim: "app", Val: "HTTPS", Exporter: expA}: {Wire: 90000, Flows: 9000},
			{TS: bucket, Dim: "app", Val: "HTTPS", Exporter: expB}: {Wire: 5000, Flows: 5},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`INSERT INTO r_hour VALUES (?, 'HTTPS', 90000, ?), (?, 'HTTPS', 5000, ?)`,
		bucket, expA, bucket, expB); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, `SELECT sum(wire) FROM r_host`); n != 95000 {
		t.Fatalf("r_host wire before purge %d, want 95000", n)
	}
	if n := countRows(t, s, `SELECT coalesce(sum(wire),0) FROM r_host WHERE ip = '__other__' AND exporter = ?`, expA); n == 0 {
		t.Fatal("no overflow row for the folded exporter; the cap did not fold")
	}
	if s.SummaryFolded() == 0 {
		t.Fatal("SummaryFolded is 0; the cap did not fold")
	}

	if _, err := s.PurgeExporter(expA); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"r_ts", "r_host", "r_dim", "r_hour"} {
		if n := countRows(t, s, `SELECT count(*) FROM `+table+` WHERE exporter = ?`, expA); n != 0 {
			t.Fatalf("%s still has %d rows for the deleted exporter", table, n)
		}
		if n := countRows(t, s, `SELECT coalesce(sum(wire),0) FROM `+table+` WHERE exporter = ?`, expB); n != 5000 {
			t.Fatalf("%s wire for the remaining exporter %d, want 5000", table, n)
		}
	}

	// New traffic from the deleted exporter is stored again, and only
	// the new traffic: the purged history stays gone.
	err = s.AppendRollups(nil,
		map[HostKey]*Counters{{TS: bucket, IP: "10.9.9.9", Role: 1, Internal: true, Exporter: expA}: {Wire: 77, Flows: 1}},
		nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, `SELECT coalesce(sum(wire),0) FROM r_host WHERE exporter = ?`, expA); n != 77 {
		t.Fatalf("r_host wire for exporter after new traffic %d, want 77 (no resurrection)", n)
	}
}
