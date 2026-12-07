package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	duckdb "github.com/duckdb/duckdb-go/v2"
)

func exporterStore(t *testing.T, now time.Time) *Store {
	t.Helper()
	s, err := Open(Options{Dir: t.TempDir(), Threads: 1, RawDays: 30, RollupDays: 400, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func summaryWire(t *testing.T, s *Store, table string) uint64 {
	t.Helper()
	var wire uint64
	if err := s.DB.QueryRow("SELECT coalesce(sum(wire),0) FROM " + table).Scan(&wire); err != nil {
		t.Fatal(err)
	}
	return wire
}

// Summaries written before they carried an exporter are rebuilt for the
// deleted device's hours from the flow records that remain.
func TestPurgeExporterRebuildsUnattributedSummaries(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Hour)
	s := exporterStore(t, now)
	hour := now.Add(-3 * time.Hour)
	good := flowRow(hour.Add(10*time.Minute), 1000)
	good.Exporter, good.Client, good.Src = "10.0.0.1", "10.1.1.1", "10.1.1.1"
	good.CliInt = true
	bad := flowRow(hour.Add(10*time.Minute), 2000)
	bad.Exporter, bad.Client, bad.Src = "10.0.0.66", "10.1.1.2", "10.1.1.2"
	bad.CliInt = true
	if err := s.AppendRows([]Row{good, bad}); err != nil {
		t.Fatal(err)
	}
	// One unattributed aggregate of both devices, as an older version
	// would have written it.
	stmts := []string{
		`INSERT INTO r_ts (ts, app, bytes, wire, pkts, flows) VALUES (?, 'HTTPS', 3000, 3000, 2, 2)`,
		`INSERT INTO r_host (ts, ip, role, internal, bytes, wire, pkts, flows) VALUES (?, '10.1.1.1', 1, true, 1000, 1000, 1, 1)`,
		`INSERT INTO r_host (ts, ip, role, internal, bytes, wire, pkts, flows) VALUES (?, '10.1.1.2', 1, true, 2000, 2000, 1, 1)`,
		`INSERT INTO r_dim (ts, dim, val, bytes, wire, pkts, flows) VALUES (?, 'app', 'HTTPS', 3000, 3000, 2, 2)`,
		`INSERT INTO r_hour (ts, app, wire) VALUES (?, 'HTTPS', 3000)`,
	}
	for _, q := range stmts {
		ts := hour
		if strings.Contains(q, "r_ts") {
			ts = hour.Add(10 * time.Minute)
		}
		if _, err := s.DB.Exec(q, ts); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.PurgeExporter("10.0.0.66"); err != nil {
		t.Fatal(err)
	}
	if got := summaryWire(t, s, "r_ts"); got != 1000 {
		t.Errorf("r_ts wire %d, want 1000", got)
	}
	if got := summaryWire(t, s, "r_dim"); got != 2000 { // app + proto, rebuilt
		t.Errorf("r_dim wire %d, want 2000", got)
	}
	if got := summaryWire(t, s, "r_hour"); got != 1000 {
		t.Errorf("r_hour wire %d, want 1000", got)
	}
	var hostWire uint64
	var badHost int
	if err := s.DB.QueryRow(`SELECT coalesce(sum(wire),0), count(*) FILTER (WHERE ip = '10.1.1.2') FROM r_host`).Scan(&hostWire, &badHost); err != nil {
		t.Fatal(err)
	}
	if hostWire != 2000 || badHost != 0 { // client + server of the remaining device
		t.Errorf("r_host wire %d bad-host rows %d, want 2000/0", hostWire, badHost)
	}
	var attributed int
	if err := s.DB.QueryRow(`SELECT count(*) FROM r_ts WHERE exporter = '10.0.0.1'`).Scan(&attributed); err != nil || attributed != 1 {
		t.Errorf("rebuilt r_ts attribution: %d rows %v, want 1", attributed, err)
	}
	if windows := s.unsummarisedWindows(); len(windows) != 0 {
		t.Errorf("unsummarised windows after rebuild: %+v", windows)
	}
}

// A device whose flow records have expired but whose attributed
// summaries remain is still listed and can still be deleted.
func TestPurgeExporterSummaryOnly(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Hour)
	s := exporterStore(t, now)
	hour := now.Add(-10 * 24 * time.Hour)
	for _, e := range []struct {
		exporter string
		wire     int
	}{{"10.0.0.1", 1000}, {"10.0.0.66", 2000}} {
		stmts := []string{
			`INSERT INTO r_ts VALUES (?, 'HTTPS', ?, ?, 1, 1, ?)`,
			`INSERT INTO r_host VALUES (?, '10.1.1.1', 1, true, ?, ?, 1, 1, ?)`,
			`INSERT INTO r_dim VALUES (?, 'app', 'HTTPS', ?, ?, 1, 1, ?)`,
			`INSERT INTO r_hour VALUES (?, 'HTTPS', ?, ?)`,
		}
		for i, q := range stmts {
			var err error
			if i == 3 {
				_, err = s.DB.Exec(q, hour, e.wire, e.exporter)
			} else {
				_, err = s.DB.Exec(q, hour, e.wire, e.wire, e.exporter)
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	exps, err := s.StoredExporters()
	if err != nil || len(exps) != 2 {
		t.Fatalf("stored exporters %+v %v, want both summary-only devices", exps, err)
	}
	for _, e := range exps {
		if e.Rows != 0 {
			t.Errorf("%s rows %d, want 0 (summaries only)", e.Exporter, e.Rows)
		}
	}
	if _, err := s.PurgeExporter("10.0.0.66"); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"r_ts", "r_host", "r_dim", "r_hour"} {
		if got := summaryWire(t, s, table); got != 1000 {
			t.Errorf("%s wire %d, want 1000", table, got)
		}
	}
	exps, err = s.StoredExporters()
	if err != nil || len(exps) != 1 || exps[0].Exporter != "10.0.0.1" {
		t.Fatalf("stored exporters after purge %+v %v", exps, err)
	}
}

// Remembered summary windows refuse long ranges honestly while the
// summaries they describe remain, and expire with them.
func TestUnsummarisedWindowsExpire(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Hour)
	s := exporterStore(t, now)
	from, to := now.Add(-72*time.Hour), now.Add(-48*time.Hour)
	if _, err := s.DB.Exec(`INSERT INTO r_host (ts, ip, role, internal, bytes, wire, pkts, flows) VALUES (?, '10.1.1.1', 1, true, 1000, 1000, 1, 1)`, now.Add(-60*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.addUnsummarised(from, to); err != nil {
		t.Fatal(err)
	}
	_, err := s.TopN(Query{From: now.Add(-72 * time.Hour), To: now}, "host", 10)
	if err == nil || !strings.Contains(err.Error(), "deleted device") {
		t.Fatalf("topn over remembered window: %v, want an honest refusal", err)
	}
	// Deleting the summaries the window describes expires it.
	if _, err := s.PurgeBefore(to); err != nil {
		t.Fatal(err)
	}
	if windows := s.unsummarisedWindows(); len(windows) != 0 {
		t.Fatalf("windows after summary deletion: %+v", windows)
	}
	rows, err := s.TopN(Query{From: now.Add(-72 * time.Hour), To: now}, "host", 10)
	if err != nil || len(rows) != 0 {
		t.Fatalf("topn on empty data: %v %+v", err, rows)
	}
	// Clearing everything clears a remembered window too.
	if _, err := s.DB.Exec(`INSERT INTO r_host (ts, ip, role, internal, bytes, wire, pkts, flows) VALUES (?, '10.1.1.1', 1, true, 1000, 1000, 1, 1)`, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.addUnsummarised(now.Add(-2*time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PurgeBefore(time.Time{}); err != nil {
		t.Fatal(err)
	}
	if s.Meta(unsummarisedKey) != "" {
		t.Fatalf("unsummarised meta survives full clear: %q", s.Meta(unsummarisedKey))
	}
	rows, err = s.TopN(Query{From: now.Add(-72 * time.Hour), To: now}, "host", 10)
	if err != nil || len(rows) != 0 {
		t.Fatalf("topn after full clear: %v %+v", err, rows)
	}
}

// A database written before summaries carried an exporter opens with
// its aggregate history whole and unattributed.
func TestSummaryExporterMigration(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().UTC().Truncate(time.Hour)
	connector, err := duckdb.NewConnector(filepath.Join(dir, "traffic66.duckdb"), nil)
	if err != nil {
		t.Fatal(err)
	}
	db := sql.OpenDB(connector)
	for _, q := range []string{
		`CREATE TABLE hot (` + flowCols + `)`,
		`CREATE TABLE segments (path VARCHAR PRIMARY KEY, min_ts TIMESTAMP, max_ts TIMESTAMP, rows UBIGINT)`,
		`CREATE TABLE r_ts (ts TIMESTAMP, app VARCHAR, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT)`,
		`CREATE TABLE r_host (ts TIMESTAMP, ip VARCHAR, role UTINYINT, internal BOOLEAN, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT)`,
		`CREATE TABLE r_dim (ts TIMESTAMP, dim VARCHAR, val VARCHAR, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT)`,
		`CREATE TABLE r_hour (ts TIMESTAMP, app VARCHAR, wire UBIGINT)`,
		`CREATE TABLE meta (k VARCHAR PRIMARY KEY, v VARCHAR)`,
		`INSERT INTO meta VALUES ('flow_retention_policy', 'rolling-v1:raw=30:rollup=400')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO r_ts VALUES (?, 'HTTPS', 1000, 1000, 1, 1)`, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO r_hour VALUES (?, 'HTTPS', 1000)`, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	connector.Close()

	s, err := Open(Options{Dir: dir, Threads: 1, RawDays: 30, RollupDays: 400, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, table := range []string{"r_ts", "r_host", "r_dim", "r_hour"} {
		var columns int
		if err := s.DB.QueryRow(`SELECT count(*) FROM information_schema.columns WHERE table_schema = 'main' AND table_name = ? AND column_name = 'exporter'`, table).Scan(&columns); err != nil || columns != 1 {
			t.Fatalf("%s exporter column: %d %v", table, columns, err)
		}
	}
	if got := summaryWire(t, s, "r_ts"); got != 1000 {
		t.Errorf("migrated r_ts wire %d, want 1000", got)
	}
	var exporter string
	if err := s.DB.QueryRow(`SELECT exporter FROM r_ts`).Scan(&exporter); err != nil || exporter != "" {
		t.Errorf("migrated exporter %q %v, want unattributed", exporter, err)
	}
}

// Unattributed hourly totals that may hold a deleted device are left as
// a gap in the 120-day chart, not drawn as a total.
func TestPurgeExporterHistoryGapForUnattributedHour(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Hour)
	s := exporterStore(t, now)
	stmts := []struct {
		q    string
		args []any
	}{
		{`INSERT INTO r_hour VALUES (?, 'HTTPS', 500, '10.0.0.1')`, []any{now.Add(-6 * time.Hour)}},
		{`INSERT INTO r_hour VALUES (?, 'HTTPS', 700, '10.0.0.1')`, []any{now.Add(-5 * time.Hour)}},
		{`INSERT INTO r_hour VALUES (?, 'HTTPS', 1000, '10.0.0.1')`, []any{now.Add(-3 * time.Hour)}},
		{`INSERT INTO r_hour (ts, app, wire) VALUES (?, 'HTTPS', 3000)`, []any{now.Add(-3 * time.Hour)}},
		{`INSERT INTO r_ts VALUES (?, 'HTTPS', 2000, 2000, 1, 1, '10.0.0.66')`, []any{now.Add(-3 * time.Hour)}},
		{`INSERT INTO r_hour VALUES (?, 'HTTPS', 2000, '10.0.0.66')`, []any{now.Add(-3 * time.Hour)}},
	}
	for _, stmt := range stmts {
		if _, err := s.DB.Exec(stmt.q, stmt.args...); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.PurgeExporter("10.0.0.66"); err != nil {
		t.Fatal(err)
	}
	h, err := s.History(now, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Values) != 1 {
		t.Fatalf("history series: %+v", h.Names)
	}
	at := func(hoursAgo int) *float64 {
		return h.Values[0][HistoryHours-hoursAgo]
	}
	if v := at(5); v == nil || *v != 700 {
		t.Fatalf("clean hour: %v, want 700", v)
	}
	if v := at(3); v != nil {
		t.Fatalf("unattributed hour drawn as %v, want a gap", *v)
	}
}
