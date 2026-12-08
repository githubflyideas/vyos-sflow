package store

import (
	"database/sql"
	"fmt"
	"testing"
	"time"

	duckdb "github.com/duckdb/duckdb-go/v2"
)

func openBounds(t *testing.T, now *time.Time, disk *fakeDisk) *Store {
	t.Helper()
	s, err := Open(Options{Dir: t.TempDir(), Threads: 1, RawDays: 2, RollupDays: 8,
		Now: func() time.Time { return *now }, DiskSpace: disk.space})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func countRows(t *testing.T, s *Store, q string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := s.DB.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Repeated flushes for the same bucket and key merge into one row; the
// next five-minute bucket is its own row.
func TestSummaryRowsMerge(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	disk := &fakeDisk{free: 50 << 30, total: 100 << 30}
	s := openBounds(t, &now, disk)
	bucket := now.Add(-time.Hour)
	for i := 0; i < 3; i++ {
		err := s.AppendRollups(
			map[TSKey]*Counters{{TS: bucket, App: "HTTPS"}: {Wire: 100, Flows: 1}},
			map[HostKey]*Counters{{TS: bucket, IP: "10.0.0.1", Role: 1, Internal: true}: {Wire: 100, Flows: 1}},
			map[DimKey]*Counters{{TS: bucket, Dim: "app", Val: "HTTPS"}: {Wire: 100, Flows: 1}},
		)
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_host`); n != 1 {
		t.Fatalf("r_host rows %d, want 1 merged row", n)
	}
	if n := countRows(t, s, `SELECT sum(wire) FROM r_host`); n != 300 {
		t.Fatalf("r_host wire %d, want 300", n)
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_ts`); n != 1 {
		t.Fatalf("r_ts rows %d, want 1 merged row", n)
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_dim`); n != 1 {
		t.Fatalf("r_dim rows %d, want 1 merged row", n)
	}
	// the next bucket is a second row, not merged into the first
	err := s.AppendRollups(nil,
		map[HostKey]*Counters{{TS: bucket.Add(SummaryBucket), IP: "10.0.0.1", Role: 1, Internal: true}: {Wire: 50}},
		nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_host`); n != 2 {
		t.Fatalf("r_host rows %d, want 2 buckets", n)
	}
}

// Distinct keys past the per-hour caps fold into the overflow bucket;
// totals stay exact and the biggest talkers keep their names.
func TestSummaryCardinalityCaps(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	disk := &fakeDisk{free: 50 << 30, total: 100 << 30}
	s := openBounds(t, &now, disk)
	bucket := now.Add(-time.Hour)

	hosts := map[HostKey]*Counters{}
	var hostWire uint64
	for i := 0; i < maxHostsPerHour+500; i++ {
		w := uint64(i + 1)
		hostWire += w
		hosts[HostKey{TS: bucket, IP: fmt.Sprintf("10.%d.%d.%d", i>>16, i>>8&255, i&255), Role: 1, Internal: true}] = &Counters{Wire: w, Flows: 1}
	}
	ts := map[TSKey]*Counters{}
	dim := map[DimKey]*Counters{}
	var appWire uint64
	for i := 0; i < maxAppsPerHour+200; i++ {
		w := uint64(1000 + i)
		appWire += w
		app := fmt.Sprintf("TCP/%d", 10000+i)
		ts[TSKey{TS: bucket, App: app}] = &Counters{Wire: w, Flows: 1}
		dim[DimKey{TS: bucket, Dim: "app", Val: app}] = &Counters{Wire: w, Flows: 1}
	}
	var dimWire uint64
	for i := 0; i < maxDimValsPerHour+300; i++ {
		w := uint64(10 + i)
		dimWire += w
		dim[DimKey{TS: bucket, Dim: "proto", Val: fmt.Sprint(100000 + i)}] = &Counters{Wire: w, Flows: 1}
	}
	if err := s.AppendRollups(ts, hosts, dim); err != nil {
		t.Fatal(err)
	}

	if n := countRows(t, s, `SELECT count(DISTINCT ip) FROM r_host`); n != maxHostsPerHour+1 {
		t.Errorf("distinct hosts %d, want cap+overflow %d", n, maxHostsPerHour+1)
	}
	if n := countRows(t, s, `SELECT sum(wire) FROM r_host`); n != int64(hostWire) {
		t.Errorf("r_host wire %d, want exact total %d", n, hostWire)
	}
	// the largest host kept its name; the smallest folded
	big := fmt.Sprintf("10.%d.%d.%d", (maxHostsPerHour+499)>>16, (maxHostsPerHour+499)>>8&255, (maxHostsPerHour+499)&255)
	if n := countRows(t, s, `SELECT count(*) FROM r_host WHERE ip = ?`, big); n != 1 {
		t.Errorf("largest host %s not named", big)
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_host WHERE ip = '10.0.0.0'`); n != 0 {
		t.Errorf("smallest host kept its name past the cap")
	}
	if n := countRows(t, s, `SELECT count(DISTINCT app) FROM r_ts`); n != maxAppsPerHour+1 {
		t.Errorf("distinct apps %d, want cap+overflow %d", n, maxAppsPerHour+1)
	}
	if n := countRows(t, s, `SELECT sum(wire) FROM r_ts`); n != int64(appWire) {
		t.Errorf("r_ts wire %d, want exact total %d", n, appWire)
	}
	if n := countRows(t, s, `SELECT count(DISTINCT val) FROM r_dim WHERE dim = 'app'`); n != maxAppsPerHour+1 {
		t.Errorf("distinct dim apps %d, want cap+overflow %d", n, maxAppsPerHour+1)
	}
	if n := countRows(t, s, `SELECT count(DISTINCT val) FROM r_dim WHERE dim = 'proto'`); n != maxDimValsPerHour+1 {
		t.Errorf("distinct dim values %d, want cap+overflow %d", n, maxDimValsPerHour+1)
	}
	if n := countRows(t, s, `SELECT sum(wire) FROM r_dim WHERE dim = 'proto'`); n != int64(dimWire) {
		t.Errorf("r_dim proto wire %d, want exact total %d", n, dimWire)
	}
	if s.SummaryFolded() == 0 {
		t.Error("folded counter did not move")
	}

	// the next hour admits afresh
	next := bucket.Add(time.Hour)
	err := s.AppendRollups(nil,
		map[HostKey]*Counters{{TS: next, IP: "10.0.0.0", Role: 1, Internal: true}: {Wire: 5}},
		nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_host WHERE ip = '10.0.0.0'`); n != 1 {
		t.Errorf("next hour did not admit a fresh host")
	}
}

// The cap holds across a restart: admission is seeded from what is stored.
func TestSummaryCapsAcrossRestart(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	disk := &fakeDisk{free: 50 << 30, total: 100 << 30}
	dir := t.TempDir()
	open := func() *Store {
		s, err := Open(Options{Dir: dir, Threads: 1, RawDays: 2, RollupDays: 8,
			Now: func() time.Time { return now }, DiskSpace: disk.space})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	bucket := now.Add(-time.Hour)
	s := open()
	hosts := map[HostKey]*Counters{}
	for i := 0; i < maxHostsPerHour; i++ {
		hosts[HostKey{TS: bucket, IP: fmt.Sprintf("10.%d.%d.%d", i>>16, i>>8&255, i&255), Role: 1, Internal: true}] = &Counters{Wire: 10}
	}
	if err := s.AppendRollups(nil, hosts, nil); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s = open()
	defer s.Close()
	err := s.AppendRollups(nil, map[HostKey]*Counters{
		{TS: bucket, IP: "192.0.2.1", Role: 1, Internal: true}: {Wire: 7}, // new: folds
		{TS: bucket, IP: "10.0.0.0", Role: 1, Internal: true}:  {Wire: 3}, // admitted: merges
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_host WHERE ip = '192.0.2.1'`); n != 0 {
		t.Error("new host admitted past the cap after restart")
	}
	if n := countRows(t, s, `SELECT sum(wire) FROM r_host WHERE ip = '__other__'`); n != 7 {
		t.Errorf("overflow wire %d, want 7", n)
	}
	if n := countRows(t, s, `SELECT sum(wire) FROM r_host WHERE ip = '10.0.0.0'`); n != 13 {
		t.Errorf("admitted host wire %d, want 13 merged", n)
	}
}

// A database from before keyed summaries is rebuilt at open: duplicate
// rows merge, totals are preserved, and new rows merge from then on.
func TestSummaryMigrationMerges(t *testing.T) {
	dir := t.TempDir()
	c, err := duckdb.NewConnector(dir+"/traffic66.duckdb", nil)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(c)
	stmts := []string{
		`CREATE TABLE hot (ts TIMESTAMP)`,
		`CREATE TABLE segments (path VARCHAR PRIMARY KEY, min_ts TIMESTAMP, max_ts TIMESTAMP, rows UBIGINT)`,
		`CREATE TABLE r_ts (ts TIMESTAMP, app VARCHAR, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT)`,
		`CREATE TABLE r_host (ts TIMESTAMP, ip VARCHAR, role UTINYINT, internal BOOLEAN, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT)`,
		`CREATE TABLE r_dim (ts TIMESTAMP, dim VARCHAR, val VARCHAR, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT)`,
		`CREATE TABLE meta (k VARCHAR PRIMARY KEY, v VARCHAR)`,
		`INSERT INTO meta VALUES ('flow_retention_policy', 'rolling-v1:raw=2:rollup=8')`,
		`INSERT INTO r_host VALUES ('2026-11-02 11:00:00', '10.0.0.1', 1, true, 0, 100, 0, 1)`,
		`INSERT INTO r_host VALUES ('2026-11-02 11:00:00', '10.0.0.1', 1, true, 0, 250, 0, 2)`,
		`INSERT INTO r_host VALUES ('2026-11-02 11:00:00', '10.0.0.2', 1, true, 0, 40, 0, 1)`,
		`INSERT INTO r_ts VALUES ('2026-11-02 11:00:00', 'HTTPS', 0, 100, 0, 1)`,
		`INSERT INTO r_ts VALUES ('2026-11-02 11:00:00', 'HTTPS', 0, 100, 0, 1)`,
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	c.Close()

	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	disk := &fakeDisk{free: 50 << 30, total: 100 << 30}
	s, err := Open(Options{Dir: dir, Threads: 1, RawDays: 2, RollupDays: 8,
		Now: func() time.Time { return now }, DiskSpace: disk.space})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if !s.merged {
		t.Fatal("migration did not produce keyed tables")
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_host`); n != 2 {
		t.Fatalf("r_host rows %d, want 2 after merge", n)
	}
	if n := countRows(t, s, `SELECT sum(wire) FROM r_host WHERE ip = '10.0.0.1'`); n != 350 {
		t.Fatalf("merged wire %d, want 350", n)
	}
	if n := countRows(t, s, `SELECT sum(wire) FROM r_ts`); n != 200 {
		t.Fatalf("r_ts wire %d, want 200", n)
	}
	bucket := time.Date(2026, 11, 2, 11, 0, 0, 0, time.UTC)
	if err := s.AppendRollups(nil,
		map[HostKey]*Counters{{TS: bucket, IP: "10.0.0.1", Role: 1, Internal: true}: {Wire: 50}}, nil); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, `SELECT sum(wire) FROM r_host WHERE ip = '10.0.0.1'`); n != 400 {
		t.Fatalf("wire after append %d, want 400 merged into the migrated row", n)
	}
}

// If the rebuild cannot be done, the store still opens in append mode and
// the caps still fold.
func TestSummaryMigrationFallback(t *testing.T) {
	dir := t.TempDir()
	c, err := duckdb.NewConnector(dir+"/traffic66.duckdb", nil)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(c)
	stmts := []string{
		`CREATE TABLE r_ts (ts TIMESTAMP, app VARCHAR, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT)`,
		`CREATE TABLE r_host (ts TIMESTAMP, ip VARCHAR, role UTINYINT, internal BOOLEAN, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT)`,
		`CREATE TABLE r_dim (ts TIMESTAMP, dim VARCHAR, val VARCHAR, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT)`,
		`CREATE TABLE meta (k VARCHAR PRIMARY KEY, v VARCHAR)`,
		`INSERT INTO meta VALUES ('flow_retention_policy', 'rolling-v1:raw=2:rollup=8')`,
		`CREATE VIEW r_host_new AS SELECT 1 AS x`, // blocks the rebuild
	}
	for _, q := range stmts {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	c.Close()

	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	disk := &fakeDisk{free: 50 << 30, total: 100 << 30}
	s, err := Open(Options{Dir: dir, Threads: 1, RawDays: 2, RollupDays: 8,
		Now: func() time.Time { return now }, DiskSpace: disk.space})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.merged {
		t.Fatal("merged mode claimed although the rebuild was blocked")
	}
	bucket := now.Add(-time.Hour)
	hosts := map[HostKey]*Counters{}
	for i := 0; i < maxHostsPerHour+10; i++ {
		hosts[HostKey{TS: bucket, IP: fmt.Sprintf("10.%d.%d.%d", i>>16, i>>8&255, i&255), Role: 1, Internal: true}] = &Counters{Wire: 1}
	}
	if err := s.AppendRollups(nil, hosts, nil); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, `SELECT count(DISTINCT ip) FROM r_host`); n != maxHostsPerHour+1 {
		t.Errorf("distinct hosts %d in append mode, want cap+overflow %d", n, maxHostsPerHour+1)
	}
	if n := countRows(t, s, `SELECT sum(wire) FROM r_host`); n != maxHostsPerHour+10 {
		t.Errorf("wire %d in append mode, want exact total %d", n, maxHostsPerHour+10)
	}
	// duplicate minute rows still append: no table was left keyed
	for i := 0; i < 2; i++ {
		if err := s.AppendRollups(
			map[TSKey]*Counters{{TS: bucket, App: "HTTPS"}: {Wire: 10}}, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if n := countRows(t, s, `SELECT sum(wire) FROM r_ts`); n != 20 {
		t.Errorf("r_ts wire %d in append mode, want 20", n)
	}
}

// seedSummaryHours writes hostsPerHour distinct hosts and one minute row
// for each of the hours before now.
func seedSummaryHours(t *testing.T, s *Store, now time.Time, hours, hostsPerHour int) {
	t.Helper()
	for h := hours; h >= 1; h-- {
		bucket := now.Add(-time.Duration(h) * time.Hour)
		hosts := map[HostKey]*Counters{}
		for i := 0; i < hostsPerHour; i++ {
			hosts[HostKey{TS: bucket, IP: fmt.Sprintf("10.%d.%d.%d", h, i>>8, i&255), Role: 1, Internal: true}] = &Counters{Wire: 100}
		}
		ts := map[TSKey]*Counters{{TS: bucket, App: "HTTPS"}: {Wire: 1000}}
		if err := s.AppendRollups(ts, hosts, nil); err != nil {
			t.Fatal(err)
		}
	}
}

// Below the reserve but above critical, summaries are left whole: on a
// small disk the reserve can never be met, and the summaries are the
// point of keeping them.
func TestGuardLeavesSummariesAboveCritical(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	disk := &fakeDisk{free: 50 << 30, total: 100 << 30}
	s := openBounds(t, &now, disk)
	seedSummaryHours(t, s, now, 10, 100)
	before := countRows(t, s, `SELECT count(*) FROM r_host`)
	disk.free = 100 << 20 // below the 5 GB reserve, above the 64 MB critical
	if err := s.Retain(now); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_host`); n != before {
		t.Errorf("r_host rows %d -> %d above critical", before, n)
	}
	if !s.SummaryGuardCut().IsZero() {
		t.Errorf("summary cut %v above critical", s.SummaryGuardCut())
	}
}

// Critically low: the oldest summary hours go, the current hour stays,
// the cut persists and is not resurrected, a disk that stays short does
// not ratchet further, and a worsening shortage cuts more. The hourly
// totals taken from cut hours are not rewritten smaller.
func TestGuardCutsSummariesWhenCritical(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	disk := &fakeDisk{free: 50 << 30, total: 64 << 20} // critical = 4 MB
	s := openBounds(t, &now, disk)
	seedSummaryHours(t, s, now, 10, 1000)
	// current hour data must survive
	if err := s.AppendRollups(nil,
		map[HostKey]*Counters{{TS: now, IP: "10.9.9.9", Role: 1, Internal: true}: {Wire: 5}}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Retain(now); err != nil { // write r_hour while healthy
		t.Fatal(err)
	}
	hourBefore := countRows(t, s, `SELECT coalesce(sum(wire),0) FROM r_hour`)

	disk.free = (4 << 20) - (100 << 10) // deficit 100 KB -> ~2500 rows
	if err := s.Retain(now); err != nil {
		t.Fatal(err)
	}
	cut := s.SummaryGuardCut()
	if cut.IsZero() {
		t.Fatal("no summary cut when critical")
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_host WHERE ts < ?`, cut); n != 0 {
		t.Errorf("%d host rows before the cut %v", n, cut)
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_host WHERE ip = '10.9.9.9'`); n != 1 {
		t.Error("current hour summary was cut")
	}
	remaining := countRows(t, s, `SELECT count(*) FROM r_host`)
	if remaining >= 10000 {
		t.Errorf("nothing was cut: %d rows remain", remaining)
	}
	// hourly totals from cut hours stand
	if err := s.Retain(now); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, `SELECT coalesce(sum(wire),0) FROM r_hour`); n != hourBefore {
		t.Errorf("r_hour wire %d -> %d after summary cut", hourBefore, n)
	}
	// same shortage again: no ratchet
	if n := countRows(t, s, `SELECT count(*) FROM r_host`); n != remaining {
		t.Errorf("second pass at the same shortage cut more: %d -> %d", remaining, n)
	}
	// late rows for a cut hour do not resurrect it
	old := cut.Add(-time.Hour)
	if err := s.AppendRollups(nil,
		map[HostKey]*Counters{{TS: old, IP: "10.8.8.8", Role: 1, Internal: true}: {Wire: 5}}, nil); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_host WHERE ip = '10.8.8.8'`); n != 0 {
		t.Error("cut summary hour was resurrected by a late row")
	}
	// a worsening shortage cuts more
	disk.free = 3 << 20
	if err := s.Retain(now); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_host`); n >= remaining {
		t.Errorf("worsening shortage cut nothing more: %d rows", n)
	}
	if _, short := s.GuardCut(); !short {
		t.Error("critical disk not reported short")
	}
}

// The hourly totals are cut last, oldest first, keeping their last day.
func TestGuardCutsHourlyTotalsLast(t *testing.T) {
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	disk := &fakeDisk{free: 50 << 30, total: 64 << 20}
	s := openBounds(t, &now, disk)
	// 10 days of hourly totals, written directly
	for h := 240; h >= 1; h-- {
		ts := now.Add(-time.Duration(h) * time.Hour)
		if _, err := s.DB.Exec(`INSERT INTO r_hour VALUES (?, 'HTTPS', 1000, '')`, ts); err != nil {
			t.Fatal(err)
		}
	}
	seedSummaryHours(t, s, now, 2, 10) // few summaries
	disk.free = 0                      // deficit 4 MB -> ~100k rows wanted
	if err := s.Retain(now); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_hour WHERE ts < ?`, now.Add(-24*time.Hour)); n != 0 {
		t.Errorf("%d hourly rows older than a day remain", n)
	}
	if n := countRows(t, s, `SELECT count(*) FROM r_hour`); n == 0 {
		t.Error("hourly totals cut past their last day")
	}
}
