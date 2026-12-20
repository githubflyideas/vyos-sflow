// Package store keeps flows in DuckDB: the current hour in a table, older
// hours as Parquet files, plus small rollup tables for long time ranges.
package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	duckdb "github.com/duckdb/duckdb-go/v2"
)

// Row is one stored flow slice (one flow, one minute).
type Row struct {
	TS       time.Time
	Src, Dst string
	SPort    uint16
	DPort    uint16
	Proto    uint8
	Client   string
	Server   string
	Cli4     uint32
	Srv4     uint32
	SvcPort  uint16
	App      string
	Bytes    uint64
	Wire     uint64
	Pkts     uint64
	Flows    uint32
	Exporter string
	SrcType  uint8
	InIf     uint32
	OutIf    uint32
	VLAN     uint16
	Encap    uint8
	Dir      uint8
	// The legacy enrichment columns (peer_cc, peer_asn, peer_org, segment,
	// threat) remain blank on new writes, preserving old DuckDB/Parquet
	// schemas without rewriting or deleting user data.
	PeerCC    string
	PeerOrg   string
	Segment   string
	Threat    string
	TCPFlags  uint8
	Mult      float32
	SampKnown bool
	Dup       bool
	CliInt    bool
	SrvInt    bool
}

// Direction values stored in Row.Dir.
const (
	DirOutbound = 1 // internal client, external server
	DirInbound  = 2 // external client, internal server
	DirInternal = 3
	DirTransit  = 4
)

const flowCols = `ts TIMESTAMP, src VARCHAR, dst VARCHAR, sport USMALLINT, dport USMALLINT, proto UTINYINT,
	client VARCHAR, server VARCHAR, cli4 UINTEGER, srv4 UINTEGER, svc_port USMALLINT, app VARCHAR,
	bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UINTEGER, exporter VARCHAR, src_type UTINYINT,
	in_if UINTEGER, out_if UINTEGER, vlan USMALLINT, encap UTINYINT, dir UTINYINT,
	peer_cc VARCHAR, peer_asn UINTEGER, peer_org VARCHAR, segment VARCHAR, threat VARCHAR,
	tcp_flags UTINYINT, mult FLOAT, samp_known BOOLEAN, dup BOOLEAN, cli_int BOOLEAN, srv_int BOOLEAN`

var schema = []string{
	`CREATE TABLE IF NOT EXISTS hot (` + flowCols + `)`,
	`CREATE TABLE IF NOT EXISTS segments (path VARCHAR PRIMARY KEY, min_ts TIMESTAMP, max_ts TIMESTAMP, rows UBIGINT)`,
	`CREATE TABLE IF NOT EXISTS r_ts (ts TIMESTAMP, app VARCHAR, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT, exporter VARCHAR DEFAULT '', PRIMARY KEY (ts, app, exporter))`,
	`CREATE TABLE IF NOT EXISTS r_host (ts TIMESTAMP, ip VARCHAR, role UTINYINT, internal BOOLEAN, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT, exporter VARCHAR DEFAULT '', PRIMARY KEY (ts, ip, role, internal, exporter))`,
	`CREATE TABLE IF NOT EXISTS r_dim (ts TIMESTAMP, dim VARCHAR, val VARCHAR, bytes UBIGINT, wire UBIGINT, pkts UBIGINT, flows UBIGINT, exporter VARCHAR DEFAULT '', PRIMARY KEY (ts, dim, val, exporter))`,
	`CREATE TABLE IF NOT EXISTS meta (k VARCHAR PRIMARY KEY, v VARCHAR)`,
	historySchema,
}

// Options configure a Store.
type Options struct {
	Dir                   string
	MemoryFraction        float64 // share of physical memory DuckDB may use
	Threads               int
	RawDays               int // flow record retention
	RollupDays            int // summary retention
	AcceptRetentionChange bool
	EnforceSingleStream   bool
	StreamAgent           string
	StreamSubAgent        uint32
	// Now is an injectable clock for deterministic retention tests.
	Now func() time.Time
	// DiskSpace reports free and total bytes of the file system holding
	// Dir; tests inject it. nil measures the real one.
	DiskSpace func(dir string) (free, total uint64, ok bool)
}

// Store owns the DuckDB database and the Parquet directory.
type Store struct {
	opt   Options
	guard guardState
	conn  *duckdb.Connector
	DB    *sql.DB

	wmu     sync.Mutex // guards appenders and sealing
	wconn   driver.Conn
	appHot  *duckdb.Appender
	appTS   *duckdb.Appender
	appHost *duckdb.Appender
	appDim  *duckdb.Appender

	// merged is whether the summary tables are keyed, so rollup rows
	// merge on their key; adm holds the per-hour admitted summary keys
	// and folded counts rows folded into the overflow bucket (see
	// summaries.go). adm is guarded by wmu.
	merged bool
	adm    map[time.Time]*hourAdmission
	folded atomic.Uint64
	// diskDropped counts rows the disk guard turned away for space
	// (see guard.go).
	diskDropped atomic.Uint64

	segMu    sync.RWMutex
	segCache []segment

	dsMu             sync.Mutex // guards the cached start of the data
	dsAt             time.Time  // when dsTS was read
	dsTS             time.Time
	retentionMu      sync.RWMutex
	retentionErr     string
	retentionSuccess time.Time
}

type segment struct {
	path     string
	min, max time.Time
}

// Open creates or opens the store in opt.Dir.
func Open(opt Options) (*Store, error) {
	if opt.MemoryFraction <= 0 {
		opt.MemoryFraction = 0.10
	}
	if opt.Threads <= 0 {
		// Leave a core for collection on bigger machines; collection needs
		// well under one core at the design rate, so two threads is safe.
		opt.Threads = runtime.NumCPU() - 1
		if opt.Threads < 2 {
			opt.Threads = min(2, runtime.NumCPU())
		}
	}
	if opt.RawDays <= 0 {
		opt.RawDays = 2
	}
	if opt.RollupDays <= 0 {
		opt.RollupDays = 2
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.DiskSpace == nil {
		opt.DiskSpace = defaultDiskSpace
	}
	// The database keeps its upstream file name on purpose: existing data
	// directories hold history in traffic66.duckdb, and renaming it would
	// make an upgraded binary start with an empty database.
	_, statErr := os.Stat(filepath.Join(opt.Dir, "traffic66.duckdb"))
	existed := statErr == nil
	if statErr != nil && !os.IsNotExist(statErr) {
		return nil, statErr
	}
	if err := os.MkdirAll(filepath.Join(opt.Dir, "raw"), 0o755); err != nil {
		return nil, err
	}
	// DuckDB spills large queries to tmp; it must exist and be writable
	// before the first connection sets temp_directory.
	tmp := filepath.Join(opt.Dir, "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return nil, fmt.Errorf("cannot create the database's temporary directory %s: %w", tmp, err)
	}
	memMB := int64(float64(totalMemory()) * opt.MemoryFraction / (1 << 20))
	if memMB < 256 {
		memMB = 256
	}
	init := func(ex driver.ExecerContext) error {
		for _, q := range []string{
			fmt.Sprintf("SET memory_limit='%dMB'", memMB),
			fmt.Sprintf("SET threads=%d", opt.Threads),
			"SET preserve_insertion_order=false",
		} {
			if _, err := ex.ExecContext(context.Background(), q, nil); err != nil {
				return fmt.Errorf("database setup failed (%s): %w", q, err)
			}
		}
		return nil
	}
	// Everything DuckDB needs is linked in: never download or load
	// extensions, and keep DuckDB's home in the data directory so it does not
	// look up the user's home (which a static build cannot do reliably).
	// temp_directory is set here, once, not in the per-connection setup
	// above: DuckDB refuses to switch it after the current one has been
	// used, so a connection the pool opened after a query had spilled
	// failed its setup and the request it served failed with it.
	dsn := filepath.Join(opt.Dir, "traffic66.duckdb") + "?" + url.Values{
		"autoinstall_known_extensions": {"false"},
		"autoload_known_extensions":    {"false"},
		"home_directory":               {opt.Dir},
		"temp_directory":               {tmp},
	}.Encode()
	c, err := duckdb.NewConnector(dsn, init)
	if err != nil {
		if strings.Contains(err.Error(), "lock") {
			return nil, fmt.Errorf("the data directory %s is in use by another vyos-sflow process (%w)", opt.Dir, err)
		}
		return nil, fmt.Errorf("cannot open the database in %s: %w", opt.Dir, err)
	}
	s := &Store{opt: opt, conn: c, DB: sql.OpenDB(c)}
	// A bounded pool: the memory limit above is shared by every query
	// running at once, so an unbounded pool lets a burst of page loads
	// start more heavy aggregations than the limit can hold and they
	// fail instead of queueing. Four at a time keeps the pages
	// responsive — one query already uses the threads — and the rest
	// wait their turn in the pool.
	s.DB.SetMaxOpenConns(4)
	s.DB.SetMaxIdleConns(4)
	opened := false
	defer func() {
		if !opened {
			s.Close()
		}
	}()
	if err := s.authorizeOpen(existed); err != nil {
		return nil, err
	}
	for _, q := range schema {
		if _, err := s.DB.Exec(q); err != nil {
			return nil, fmt.Errorf("schema: %w", err)
		}
	}
	// Summaries written before exporter attribution existed keep an empty
	// exporter. They are not guessed at here: deleting a device rebuilds
	// the affected hours from the flow records that remain (see
	// PurgeExporter), and unattributed rows outside those hours stay as
	// the aggregate history they always were.
	for _, table := range []string{"r_ts", "r_host", "r_dim", "r_hour"} {
		var columns int
		if err := s.DB.QueryRow(`SELECT count(*) FROM information_schema.columns WHERE table_schema = 'main' AND table_name = ? AND column_name = 'exporter'`, table).Scan(&columns); err != nil {
			return nil, fmt.Errorf("schema: %w", err)
		}
		if columns > 0 {
			continue
		}
		if _, err := s.DB.Exec(`ALTER TABLE ` + table + ` ADD COLUMN exporter VARCHAR DEFAULT ''`); err != nil {
			return nil, fmt.Errorf("schema: %w", err)
		}
		if _, err := s.DB.Exec(`UPDATE ` + table + ` SET exporter = '' WHERE exporter IS NULL`); err != nil {
			return nil, fmt.Errorf("schema: %w", err)
		}
	}
	s.migrateSummaries()
	s.loadSummaryGuard()
	if err := s.openAppenders(); err != nil {
		return nil, fmt.Errorf("cannot open the database for writing: %w", err)
	}
	if err := s.loadSegments(); err != nil {
		return nil, err
	}
	if err := s.Retain(opt.Now()); err != nil {
		return nil, err
	}
	if err := s.recordPolicy(); err != nil {
		return nil, err
	}
	if err := s.repairWrapped(); err != nil {
		log.Printf("store: %v", err)
	}
	log.Printf("store: %s, DuckDB memory limit %d MB, %d threads", opt.Dir, memMB, opt.Threads)
	opened = true
	return s, nil
}

func sqlPath(p string) string { return strings.ReplaceAll(filepath.ToSlash(p), "'", "''") }

func (s *Store) openAppenders() error {
	var err error
	s.wconn, err = s.conn.Connect(context.Background())
	if err != nil {
		return err
	}
	open := func(t string) *duckdb.Appender {
		if err != nil {
			return nil
		}
		var a *duckdb.Appender
		a, err = duckdb.NewAppenderFromConn(s.wconn, "", t)
		return a
	}
	s.appHot = open("hot")
	if !s.merged {
		// Legacy append mode: keyed tables are written by merging
		// staged rows instead (see summaries.go).
		s.appTS, s.appHost, s.appDim = open("r_ts"), open("r_host"), open("r_dim")
	}
	return err
}

// flushAppenders flushes whichever appenders are open.
func (s *Store) flushAppenders() error {
	for _, a := range []*duckdb.Appender{s.appHot, s.appTS, s.appHost, s.appDim} {
		if a == nil {
			continue
		}
		if err := a.Flush(); err != nil {
			return err
		}
	}
	return nil
}

// AppendRows writes flow slices. Rows older than the retention are
// skipped; when the disk is critically low the rows that do not fit
// above the guard's floor are dropped and counted instead of filling
// the disk (see guard.go). The check is per chunk, so a large batch
// stops part-way and the space a checkpoint hands back is seen by the
// next chunk.
func (s *Store) AppendRows(rows []Row) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	cut := s.opt.Now().UTC().Add(-time.Duration(s.opt.RawDays) * 24 * time.Hour)
	fresh := rows[:0:0]
	for i := range rows {
		if !rows[i].TS.Before(cut) {
			fresh = append(fresh, rows[i])
		}
	}
	// A batch that fits whole is written in one flush, as before; only
	// near the floor does the write chunk and re-check.
	chunk := writeChunkRows
	if want := uint64(len(fresh)) * flowRowWriteBytes; want > 0 {
		if _, onDisk := s.writeAllowance(want, false, false); onDisk >= want {
			chunk = len(fresh)
		}
	}
	for len(fresh) > 0 {
		want := uint64(min(len(fresh), chunk)) * flowRowWriteBytes
		allow, _ := s.writeAllowance(want, false, true)
		n := int(allow / flowRowWriteBytes)
		if n == 0 {
			s.noteDiskDropped(len(fresh))
			return nil
		}
		n = min(n, chunk, len(fresh))
		for i := range fresh[:n] {
			r := &fresh[i]
			if err := s.appHot.AppendRow(r.TS.UTC(), r.Src, r.Dst, r.SPort, r.DPort, r.Proto, r.Client, r.Server, r.Cli4, r.Srv4,
				r.SvcPort, r.App, r.Bytes, r.Wire, r.Pkts, r.Flows, r.Exporter, r.SrcType, r.InIf, r.OutIf, r.VLAN, r.Encap, r.Dir,
				r.PeerCC, 0, r.PeerOrg, r.Segment, r.Threat, r.TCPFlags, r.Mult, r.SampKnown, r.Dup, r.CliInt, r.SrvInt); err != nil {
				return err
			}
		}
		if err := s.appHot.Flush(); err != nil {
			return err
		}
		fresh = fresh[n:]
		s.foldWAL()
	}
	return nil
}

// Counters is one rollup accumulator.
type Counters struct{ Bytes, Wire, Pkts, Flows uint64 }

func (c *Counters) Add(o Counters) {
	c.Bytes = satAdd(c.Bytes, o.Bytes)
	c.Wire = satAdd(c.Wire, o.Wire)
	c.Pkts = satAdd(c.Pkts, o.Pkts)
	c.Flows = satAdd(c.Flows, o.Flows)
}

// satAdd adds without wrapping around past the largest value.
func satAdd(a, b uint64) uint64 {
	if a+b < a {
		return ^uint64(0)
	}
	return a + b
}

type TSKey struct {
	TS       time.Time
	App      string
	Exporter string
}
type HostKey struct {
	TS       time.Time
	IP       string
	Role     uint8
	Internal bool
	Exporter string
}
type DimKey struct {
	TS       time.Time
	Dim, Val string
	Exporter string
}

// AppendRollups writes one flush of rollup rows. Rows older than the
// summary retention, or than the disk guard's summary cut, are dropped;
// keys past the per-hour cardinality caps fold into the overflow bucket
// (see summaries.go), and rows merge on their key. When the disk is
// critically low the rows that do not fit above the summaries' floor
// are dropped and counted, as flow rows are (see guard.go). The count
// is of folded rows, what would have been written.
func (s *Store) AppendRollups(ts map[TSKey]*Counters, host map[HostKey]*Counters, dim map[DimKey]*Counters) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	cut := s.opt.Now().UTC().Add(-time.Duration(s.opt.RollupDays) * 24 * time.Hour)
	if g := s.SummaryGuardCut(); g.After(cut) {
		cut = g
	}
	ots, ohost, odim, err := s.foldRollups(ts, host, dim, cut)
	if err != nil {
		return err
	}
	s.evictAdmission()
	chunk := summaryChunkRows
	if total := len(ots) + len(ohost) + len(odim); total > 0 {
		if want := uint64(total) * summaryRowWriteBytes; want > 0 {
			if _, onDisk := s.writeAllowance(want, true, false); onDisk >= want {
				chunk = total
			}
		}
	}
	for len(ots)+len(ohost)+len(odim) > 0 {
		remaining := len(ots) + len(ohost) + len(odim)
		want := uint64(min(remaining, chunk)) * summaryRowWriteBytes
		allow, _ := s.writeAllowance(want, true, true)
		n := int(allow / summaryRowWriteBytes)
		if n == 0 {
			s.noteDiskDropped(remaining)
			return nil
		}
		take := min(n, chunk, remaining)
		var subTS map[TSKey]*Counters
		var subHost map[HostKey]*Counters
		var subDim map[DimKey]*Counters
		subTS, ots = takeEntries(ots, take)
		take -= len(subTS)
		subHost, ohost = takeEntries(ohost, take)
		take -= len(subHost)
		subDim, odim = takeEntries(odim, take)
		if err := s.writeRollups(subTS, subHost, subDim); err != nil {
			return err
		}
		s.foldWAL()
	}
	return nil
}

// takeEntries splits up to n entries off m, returning them and the rest.
func takeEntries[K comparable](m map[K]*Counters, n int) (map[K]*Counters, map[K]*Counters) {
	if n <= 0 || len(m) == 0 {
		return nil, m
	}
	if n >= len(m) {
		return m, nil
	}
	sub := make(map[K]*Counters, n)
	for k, v := range m {
		sub[k] = v
		delete(m, k)
		if len(sub) == n {
			break
		}
	}
	return sub, m
}

// Seal moves every hot row older than the current hour (with a grace
// period for late records) into a Parquet file. The file is written
// before the rows leave the hot table, so sealing takes room of its
// own: when the disk is critically low it is deferred, the rows stay
// where they are, and a later pass seals them once there is room.
func (s *Store) Seal(now time.Time) error {
	boundary := now.UTC().Add(-5 * time.Minute).Truncate(time.Hour)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if err := s.appHot.Flush(); err != nil {
		return err
	}
	freedBefore := s.internalFreeBytes()
	var n int64
	var mn, mx sql.NullTime
	if err := s.DB.QueryRow(`SELECT count(*), min(ts), max(ts) FROM hot WHERE ts < ?`, boundary).Scan(&n, &mn, &mx); err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	want := uint64(n) * sealRowWriteBytes
	if allow, _ := s.writeAllowance(want, false, false); allow < want {
		s.setPressure(true)
		log.Printf("store: disk guard: sealing %d rows deferred until there is room", n)
		return nil
	}
	name := fmt.Sprintf("%s_%d.parquet", mx.Time.UTC().Format("2006-01-02T15"), now.UnixNano())
	path := filepath.Join(s.opt.Dir, "raw", mx.Time.UTC().Format("2006-01-02"), name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	q := fmt.Sprintf(`COPY (SELECT * FROM hot WHERE ts < ? ORDER BY ts, client) TO '%s' (FORMAT parquet, COMPRESSION zstd, ROW_GROUP_SIZE 122880)`, sqlPath(path))
	if _, err := s.DB.Exec(q, boundary); err != nil {
		return fmt.Errorf("seal: %w", err)
	}
	// the file, the summaries of what is in it and the rows leaving the hot
	// table change together, so no query counts them twice or not at all
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO segments VALUES (?, ?, ?, ?)`, path, mn.Time, mx.Time, n); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM hot WHERE ts < ?`, boundary); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := s.loadSegments(); err != nil {
		return err
	}
	if _, err := s.DB.Exec(`CHECKPOINT`); err != nil {
		return fmt.Errorf("seal: checkpoint: %w", err)
	}
	log.Printf("store: sealed %d rows into %s", n, filepath.Base(path))
	s.creditFreedSpace(freedBefore)
	return s.loadSegments()
}

func (s *Store) loadSegments() error {
	rows, err := s.DB.Query(`SELECT path, min_ts, max_ts FROM segments ORDER BY min_ts`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var segs []segment
	for rows.Next() {
		var g segment
		if err := rows.Scan(&g.path, &g.min, &g.max); err != nil {
			return err
		}
		if _, err := os.Stat(g.path); err == nil {
			segs = append(segs, g)
		}
	}
	s.segMu.Lock()
	s.segCache = segs
	s.segMu.Unlock()
	return rows.Err()
}

// Source returns a SQL relation over all flow rows overlapping [from, to).
func (s *Store) Source(from, to time.Time) string {
	s.segMu.RLock()
	var files []string
	for _, g := range s.segCache {
		if g.max.Before(from.UTC()) || !g.min.Before(to.UTC()) {
			continue
		}
		files = append(files, "'"+sqlPath(g.path)+"'")
	}
	s.segMu.RUnlock()
	if len(files) == 0 {
		return "hot"
	}
	return fmt.Sprintf("(SELECT * FROM hot UNION ALL BY NAME SELECT * FROM read_parquet([%s]))", strings.Join(files, ","))
}

// DataStart is the time of the oldest stored row, raw or summarised, or
// zero when nothing is stored. It is read again at most once a minute; it
// only moves later (retention), so a stale value is harmless.
func (s *Store) DataStart() time.Time {
	s.dsMu.Lock()
	defer s.dsMu.Unlock()
	if !s.dsTS.IsZero() && time.Since(s.dsAt) < time.Minute {
		return s.dsTS
	}
	var t sql.NullTime
	s.DB.QueryRow(`SELECT min(m) FROM (SELECT min(ts) AS m FROM hot UNION ALL SELECT min(min_ts) FROM segments UNION ALL SELECT min(ts) FROM r_ts)`).Scan(&t)
	s.dsTS, s.dsAt = time.Time{}, time.Now()
	if t.Valid {
		s.dsTS = t.Time.UTC()
	}
	return s.dsTS
}

// Usage reports stored rows and bytes on disk.
type Usage struct {
	HotRows     int64
	Segments    int
	SegmentRows int64
	DiskBytes   int64
	Oldest      time.Time
}

func (s *Store) Usage() Usage {
	var u Usage
	s.DB.QueryRow(`SELECT count(*) FROM hot`).Scan(&u.HotRows)
	var mn sql.NullTime
	s.DB.QueryRow(`SELECT count(*), coalesce(sum(rows),0), min(min_ts) FROM segments`).Scan(&u.Segments, &u.SegmentRows, &mn)
	if mn.Valid {
		u.Oldest = mn.Time
	} else {
		var h sql.NullTime
		s.DB.QueryRow(`SELECT min(ts) FROM hot`).Scan(&h)
		u.Oldest = h.Time
	}
	filepath.Walk(s.opt.Dir, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			u.DiskBytes += info.Size()
		}
		return nil
	})
	return u
}

// Close flushes and closes everything.
func (s *Store) Close() error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	for _, a := range []*duckdb.Appender{s.appHot, s.appTS, s.appHost, s.appDim} {
		if a != nil {
			a.Close()
		}
	}
	if s.wconn != nil {
		s.wconn.Close()
	}
	s.DB.Close()
	return s.conn.Close()
}

// TotalMemory is the machine's physical memory in bytes.
func TotalMemory() uint64 { return totalMemory() }

// RetentionDays is how many days of flow records are kept.
func (s *Store) RetentionDays() int { return s.opt.RawDays }

// SummaryDays is how far back the History rankings reach, in days: the
// hourly totals (host, application, protocol) they read are kept one
// more day than that, so that the oldest day is whole. 2 means none.
func (s *Store) SummaryDays() int {
	if s.opt.RollupDays > 2 {
		return s.opt.RollupDays - 1
	}
	return s.opt.RollupDays
}
