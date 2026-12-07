package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"log"
	"sort"
	"time"

	duckdb "github.com/duckdb/duckdb-go/v2"
)

// The summaries are bounded in size, whatever arrives. Three bounds work
// together:
//
//   - Rows merge: a summary row is keyed by its bucket and dimensions
//     (a minute for r_ts, five minutes for r_host and r_dim) and repeated
//     partial rows for the same key add into the one row, instead of
//     piling up a row per flush. Five-minute buckets keep the shape of
//     the hour; a host active all hour is twelve rows, not sixty.
//   - Cardinality is capped per hour: at most maxHostsPerHour distinct
//     hosts, maxAppsPerHour distinct applications, and so on. Keys past
//     the cap fold into an "__other__" row, so totals stay exact and
//     only the tail of a ranking loses its names. The caps are far above
//     what a small office or branch produces in an hour; they bite only
//     when the distinct values in an hour are not real traffic shape.
//   - The disk guard can remove the oldest summaries when space is
//     critically low (see guard.go), so even the capped worst case
//     cannot fill the disk.
//
// With the caps, one hour of summaries is at most about
// (8192 hosts + 3072 dimension values) × 12 buckets + 512 applications ×
// 60 minutes ≈ 166k rows, and the 125 days of hourly totals at most
// 512 × 3000 ≈ 1.5M rows. At the measured ~48 bytes a row that is a
// worst case near 8 MB an hour of summaries — reached only with every
// admitted key active in every bucket — against a legitimate hour's
// few thousand rows.
const (
	overflowKey       = "__other__"
	maxHostsPerHour   = 8192
	maxAppsPerHour    = 512
	maxASPerHour      = 2048
	maxDimValsPerHour = 2048
)

// SummaryBucket is the bucket the host and dimension summaries are keyed
// by. The pipeline keys its accumulators with it; r_ts stays per minute,
// which is what the charts draw.
const SummaryBucket = 5 * time.Minute

func dimCap(dim string) int {
	switch dim {
	case "app":
		return maxAppsPerHour
	case "as":
		return maxASPerHour
	default:
		return maxDimValsPerHour
	}
}

type hostID struct {
	ip       string
	role     uint8
	internal bool
}

// hourAdmission is the set of summary keys admitted for one hour. It is
// seeded from what is already stored, so the cap holds across restarts,
// and dropped once the hour is well past; late rows for a dropped hour
// seed it again from the database, which is the truth either way.
type hourAdmission struct {
	hosts     map[hostID]struct{}
	hostsFull bool // stored hosts already at the cap; the set may be partial
	apps      map[string]struct{}
	appsFull  bool
	dims      map[string]map[string]struct{}
	dimsFull  map[string]bool
}

// SummaryFolded is how many summary rows have folded into the overflow
// bucket since the store opened.
func (s *Store) SummaryFolded() uint64 { return s.folded.Load() }

// admission returns the admitted-key sets for an hour, seeding them from
// the stored summaries on first use. The write lock must be held.
func (s *Store) admission(hour time.Time) (*hourAdmission, error) {
	if a := s.adm[hour]; a != nil {
		return a, nil
	}
	a := &hourAdmission{
		hosts:    map[hostID]struct{}{},
		apps:     map[string]struct{}{},
		dims:     map[string]map[string]struct{}{},
		dimsFull: map[string]bool{},
	}
	to := hour.Add(time.Hour)
	rows, err := s.DB.Query(`SELECT ip, role, internal FROM r_host
		WHERE ts >= ? AND ts < ? AND ip <> ? GROUP BY 1, 2, 3 LIMIT ?`,
		hour, to, overflowKey, maxHostsPerHour+1)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id hostID
		if err := rows.Scan(&id.ip, &id.role, &id.internal); err != nil {
			rows.Close()
			return nil, err
		}
		a.hosts[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	a.hostsFull = len(a.hosts) > maxHostsPerHour

	rows, err = s.DB.Query(`SELECT v FROM (
			SELECT app AS v FROM r_ts WHERE ts >= ? AND ts < ?
			UNION SELECT val FROM r_dim WHERE dim = 'app' AND ts >= ? AND ts < ?)
		WHERE v <> ? LIMIT ?`, hour, to, hour, to, overflowKey, maxAppsPerHour+1)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return nil, err
		}
		a.apps[v] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	a.appsFull = len(a.apps) > maxAppsPerHour

	if s.adm == nil {
		s.adm = map[time.Time]*hourAdmission{}
	}
	s.adm[hour] = a
	return a, nil
}

// dimAdmission seeds and returns the admitted values of one dimension for
// an hour. The write lock must be held.
func (s *Store) dimAdmission(a *hourAdmission, hour time.Time, dim string) (map[string]struct{}, error) {
	if set := a.dims[dim]; set != nil {
		return set, nil
	}
	set := map[string]struct{}{}
	rows, err := s.DB.Query(`SELECT val FROM r_dim
		WHERE dim = ? AND ts >= ? AND ts < ? AND val <> ? GROUP BY 1 LIMIT ?`,
		dim, hour, hour.Add(time.Hour), overflowKey, dimCap(dim)+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		set[v] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	a.dims[dim] = set
	a.dimsFull[dim] = len(set) > dimCap(dim)
	return set, nil
}

// evictAdmission drops admitted-key sets for hours that are well past or
// have been cut by the disk guard. The write lock must be held.
func (s *Store) evictAdmission() {
	keep := s.opt.Now().UTC().Add(-4 * time.Hour).Truncate(time.Hour)
	if cut := s.SummaryGuardCut(); cut.After(keep) {
		keep = cut
	}
	for hour := range s.adm {
		if hour.Before(keep) {
			delete(s.adm, hour)
		}
	}
}

// foldRollups applies the retention cut and the per-hour cardinality caps
// to one flush of rollups, folding keys past a cap into the overflow
// bucket. Totals are preserved exactly; only names past the cap are lost.
// Admission within a flush is largest-first, so the biggest talkers keep
// their names. The write lock must be held.
func (s *Store) foldRollups(ts map[TSKey]*Counters, host map[HostKey]*Counters, dim map[DimKey]*Counters, cut time.Time) (map[TSKey]*Counters, map[HostKey]*Counters, map[DimKey]*Counters, error) {
	ots := map[TSKey]*Counters{}
	ohost := map[HostKey]*Counters{}
	odim := map[DimKey]*Counters{}
	addTS := func(k TSKey, c *Counters) {
		if v := ots[k]; v != nil {
			v.Add(*c)
		} else {
			cc := *c
			ots[k] = &cc
		}
	}
	addHost := func(k HostKey, c *Counters) {
		if v := ohost[k]; v != nil {
			v.Add(*c)
		} else {
			cc := *c
			ohost[k] = &cc
		}
	}
	addDim := func(k DimKey, c *Counters) {
		if v := odim[k]; v != nil {
			v.Add(*c)
		} else {
			cc := *c
			odim[k] = &cc
		}
	}

	// Hosts, grouped by hour, largest first.
	byHour := map[time.Time][]HostKey{}
	for k := range host {
		if k.TS.Before(cut) {
			continue
		}
		hour := k.TS.UTC().Truncate(time.Hour)
		byHour[hour] = append(byHour[hour], k)
	}
	for hour, keys := range byHour {
		a, err := s.admission(hour)
		if err != nil {
			return nil, nil, nil, err
		}
		sort.Slice(keys, func(i, j int) bool {
			wi, wj := host[keys[i]].Wire, host[keys[j]].Wire
			if wi != wj {
				return wi > wj
			}
			return keys[i].IP < keys[j].IP
		})
		for _, k := range keys {
			id := hostID{k.IP, k.Role, k.Internal}
			if k.IP == overflowKey {
				addHost(k, host[k])
				continue
			}
			if _, ok := a.hosts[id]; ok {
				addHost(k, host[k])
				continue
			}
			if !a.hostsFull && len(a.hosts) < maxHostsPerHour {
				a.hosts[id] = struct{}{}
				addHost(k, host[k])
				continue
			}
			s.folded.Add(1)
			orig := k
			k.IP = overflowKey
			addHost(k, host[orig])
		}
	}

	// Applications: r_ts rows and r_dim app rows share one admission, so
	// an application is named in both or folded in both.
	appWire := map[time.Time]map[string]uint64{} // hour -> app -> largest wire this flush
	noteApp := func(ts time.Time, app string, wire uint64) {
		hour := ts.UTC().Truncate(time.Hour)
		m := appWire[hour]
		if m == nil {
			m = map[string]uint64{}
			appWire[hour] = m
		}
		if wire > m[app] {
			m[app] = wire
		}
	}
	for k, c := range ts {
		if !k.TS.Before(cut) {
			noteApp(k.TS, k.App, c.Wire)
		}
	}
	for k, c := range dim {
		if k.Dim == "app" && !k.TS.Before(cut) {
			noteApp(k.TS, k.Val, c.Wire)
		}
	}
	foldApp := map[time.Time]map[string]bool{} // hour -> app -> folded?
	for hour, m := range appWire {
		a, err := s.admission(hour)
		if err != nil {
			return nil, nil, nil, err
		}
		apps := make([]string, 0, len(m))
		for app := range m {
			apps = append(apps, app)
		}
		sort.Slice(apps, func(i, j int) bool {
			if m[apps[i]] != m[apps[j]] {
				return m[apps[i]] > m[apps[j]]
			}
			return apps[i] < apps[j]
		})
		fold := map[string]bool{}
		for _, app := range apps {
			if app == overflowKey {
				continue
			}
			if _, ok := a.apps[app]; ok {
				continue
			}
			if !a.appsFull && len(a.apps) < maxAppsPerHour {
				a.apps[app] = struct{}{}
				continue
			}
			fold[app] = true
		}
		foldApp[hour] = fold
	}
	appFolded := func(ts time.Time, app string) bool {
		return foldApp[ts.UTC().Truncate(time.Hour)][app]
	}
	for k, c := range ts {
		if k.TS.Before(cut) {
			continue
		}
		if appFolded(k.TS, k.App) {
			s.folded.Add(1)
			k.App = overflowKey
		}
		addTS(k, c)
	}

	// The other dimensions, grouped by hour and dimension.
	type hourDim struct {
		hour time.Time
		dim  string
	}
	byHourDim := map[hourDim][]DimKey{}
	for k, c := range dim {
		if k.TS.Before(cut) {
			continue
		}
		if k.Dim == "app" {
			if appFolded(k.TS, k.Val) {
				s.folded.Add(1)
				k.Val = overflowKey
			}
			addDim(k, c)
			continue
		}
		hd := hourDim{k.TS.UTC().Truncate(time.Hour), k.Dim}
		byHourDim[hd] = append(byHourDim[hd], k)
	}
	for hd, keys := range byHourDim {
		a, err := s.admission(hd.hour)
		if err != nil {
			return nil, nil, nil, err
		}
		set, err := s.dimAdmission(a, hd.hour, hd.dim)
		if err != nil {
			return nil, nil, nil, err
		}
		sort.Slice(keys, func(i, j int) bool {
			wi, wj := dim[keys[i]].Wire, dim[keys[j]].Wire
			if wi != wj {
				return wi > wj
			}
			return keys[i].Val < keys[j].Val
		})
		for _, k := range keys {
			if k.Val == overflowKey {
				addDim(k, dim[k])
				continue
			}
			if _, ok := set[k.Val]; ok {
				addDim(k, dim[k])
				continue
			}
			if !a.dimsFull[hd.dim] && len(set) < dimCap(hd.dim) {
				set[k.Val] = struct{}{}
				addDim(k, dim[k])
				continue
			}
			s.folded.Add(1)
			orig := k
			k.Val = overflowKey
			addDim(k, dim[orig])
		}
	}
	return ots, ohost, odim, nil
}

// satSum is a saturating sum of a counter column, as SQL.
func satSum(col string) string {
	return fmt.Sprintf(`CAST(CASE WHEN sum(%s) > 18446744073709551615::HUGEINT THEN 18446744073709551615::HUGEINT ELSE sum(%s) END AS UBIGINT)`, col, col)
}

// satAddSQL is a saturating add of an excluded counter, as SQL.
func satAddSQL(table, col string) string {
	return fmt.Sprintf(`%s = CAST(least(%s.%s::HUGEINT + excluded.%s::HUGEINT, 18446744073709551615::HUGEINT) AS UBIGINT)`,
		col, table, col, col)
}

// writeRollups stores one folded flush. In merged mode each table is
// staged through a temporary table and merged into the summary table on
// its key, so a key is one row however many flushes touched it. In legacy
// mode (the migration to keyed tables could not be done) rows append as
// they always have; the caps and the guard still bound the growth, at
// sixty rows a key an hour instead of twelve. The write lock must be held.
func (s *Store) writeRollups(ts map[TSKey]*Counters, host map[HostKey]*Counters, dim map[DimKey]*Counters) error {
	if !s.merged {
		for k, c := range ts {
			if err := s.appTS.AppendRow(k.TS.UTC(), k.App, c.Bytes, c.Wire, c.Pkts, c.Flows, k.Exporter); err != nil {
				return err
			}
		}
		for k, c := range host {
			if err := s.appHost.AppendRow(k.TS.UTC(), k.IP, k.Role, k.Internal, c.Bytes, c.Wire, c.Pkts, c.Flows, k.Exporter); err != nil {
				return err
			}
		}
		for k, c := range dim {
			if err := s.appDim.AppendRow(k.TS.UTC(), k.Dim, k.Val, c.Bytes, c.Wire, c.Pkts, c.Flows, k.Exporter); err != nil {
				return err
			}
		}
		return s.flushAppenders()
	}
	exec := func(q string) error {
		_, err := s.wconn.(driver.ExecerContext).ExecContext(context.Background(), q, nil)
		return err
	}
	stage := func(table, ddl, conflict string, rows func(app *duckdb.Appender) error) error {
		if err := exec(`CREATE OR REPLACE TEMP TABLE stage_` + table + ` (` + ddl + `)`); err != nil {
			return err
		}
		app, err := duckdb.NewAppenderFromConn(s.wconn, "", "stage_"+table)
		if err != nil {
			return err
		}
		if err := rows(app); err != nil {
			app.Close()
			return err
		}
		if err := app.Flush(); err != nil {
			app.Close()
			return err
		}
		if err := app.Close(); err != nil {
			return err
		}
		q := `INSERT INTO ` + table + ` SELECT * FROM stage_` + table +
			` ON CONFLICT (` + conflict + `) DO UPDATE SET ` +
			satAddSQL(table, "bytes") + `, ` + satAddSQL(table, "wire") + `, ` +
			satAddSQL(table, "pkts") + `, ` + satAddSQL(table, "flows")
		if err := exec(q); err != nil {
			return err
		}
		return exec(`DROP TABLE stage_` + table)
	}
	if len(ts) > 0 {
		err := stage("r_ts", `ts TIMESTAMP, app VARCHAR, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT, exporter VARCHAR`,
			"ts, app, exporter", func(app *duckdb.Appender) error {
				for k, c := range ts {
					if err := app.AppendRow(k.TS.UTC(), k.App, c.Bytes, c.Wire, c.Pkts, c.Flows, k.Exporter); err != nil {
						return err
					}
				}
				return nil
			})
		if err != nil {
			return err
		}
	}
	if len(host) > 0 {
		err := stage("r_host", `ts TIMESTAMP, ip VARCHAR, role UTINYINT, internal BOOLEAN, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT, exporter VARCHAR`,
			"ts, ip, role, internal, exporter", func(app *duckdb.Appender) error {
				for k, c := range host {
					if err := app.AppendRow(k.TS.UTC(), k.IP, k.Role, k.Internal, c.Bytes, c.Wire, c.Pkts, c.Flows, k.Exporter); err != nil {
						return err
					}
				}
				return nil
			})
		if err != nil {
			return err
		}
	}
	if len(dim) > 0 {
		err := stage("r_dim", `ts TIMESTAMP, dim VARCHAR, val VARCHAR, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT, exporter VARCHAR`,
			"ts, dim, val, exporter", func(app *duckdb.Appender) error {
				for k, c := range dim {
					if err := app.AppendRow(k.TS.UTC(), k.Dim, k.Val, c.Bytes, c.Wire, c.Pkts, c.Flows, k.Exporter); err != nil {
						return err
					}
				}
				return nil
			})
		if err != nil {
			return err
		}
	}
	return nil
}

// summaryTables describes the summary tables and their keys, for the
// migration to keyed (merged) tables.
var summaryTables = []struct {
	name string
	ddl  string
	keys string
}{
	{"r_ts", `ts TIMESTAMP, app VARCHAR, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT, exporter VARCHAR DEFAULT ''`, "ts, app, exporter"},
	{"r_host", `ts TIMESTAMP, ip VARCHAR, role UTINYINT, internal BOOLEAN, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT, exporter VARCHAR DEFAULT ''`, "ts, ip, role, internal, exporter"},
	{"r_dim", `ts TIMESTAMP, dim VARCHAR, val VARCHAR, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT, exporter VARCHAR DEFAULT ''`, "ts, dim, val, exporter"},
}

// migrateSummaries rebuilds any summary table that has no primary key
// into a keyed table, merging duplicate keys with saturating sums. It
// runs once, at open, after the open gates. A failure leaves the old
// tables and legacy append mode: starting with unbounded summaries is
// better than not starting, and the caps and guard still apply.
func (s *Store) migrateSummaries() {
	keyed := map[string]bool{}
	// A table counts as keyed only when its primary key includes the
	// exporter: the merge upsert conflicts on the full key, exporter
	// included, so a key without it (a database from before summaries
	// carried the exporter) is rebuilt like an unkeyed one.
	rows, err := s.DB.Query(`SELECT table_name FROM information_schema.key_column_usage
		WHERE table_schema = 'main' AND column_name = 'exporter'
		AND table_name IN ('r_ts', 'r_host', 'r_dim')`)
	if err != nil {
		log.Printf("store: summary tables: %v; keeping append mode", err)
		return
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err == nil {
			keyed[name] = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		log.Printf("store: summary tables: %v; keeping append mode", err)
		return
	}
	// All or nothing: a half-keyed set of tables in append mode would
	// refuse duplicate rows the append path legitimately writes.
	tx, err := s.DB.Begin()
	if err != nil {
		log.Printf("store: summary tables: %v; keeping append mode", err)
		return
	}
	defer tx.Rollback()
	var rebuilt []string
	for _, t := range summaryTables {
		if keyed[t.name] {
			continue
		}
		if err := rebuildSummary(tx, t.name, t.ddl, t.keys); err != nil {
			log.Printf("store: rebuilding %s as a keyed table failed (%v); keeping append mode", t.name, err)
			return
		}
		rebuilt = append(rebuilt, t.name)
	}
	if err := tx.Commit(); err != nil {
		log.Printf("store: summary tables: %v; keeping append mode", err)
		return
	}
	if len(rebuilt) > 0 {
		log.Printf("store: summary tables %v rebuilt as keyed tables; duplicate rows merged", rebuilt)
	}
	s.merged = true
}

func rebuildSummary(tx *sql.Tx, name, ddl, keys string) error {
	if _, err := tx.Exec(`CREATE TABLE ` + name + `_new (` + ddl + `, PRIMARY KEY (` + keys + `))`); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO ` + name + `_new (` + keys + `, bytes, wire, pkts, flows) SELECT ` + keys + `, ` +
		satSum("bytes") + `, ` + satSum("wire") + `, ` + satSum("pkts") + `, ` + satSum("flows") +
		` FROM ` + name + ` GROUP BY ` + keys); err != nil {
		return err
	}
	if _, err := tx.Exec(`DROP TABLE ` + name); err != nil {
		return err
	}
	_, err := tx.Exec(`ALTER TABLE ` + name + `_new RENAME TO ` + name)
	return err
}
