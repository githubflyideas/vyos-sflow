package store

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// PurgeExporter deletes everything stored for one device: flow records,
// the minute and hourly summaries, and the 120-day hourly totals.
//
// Summaries written by current versions carry the exporter, so that
// device's rows are deleted directly. Older summaries have no exporter;
// for the hours where flow records remain, those hours are rebuilt from
// the records left after deletion. That also keeps a flow another device
// reported counting through that device's copy. Unattributed summary
// history older than the flow records cannot be separated by device; if
// it overlaps the deleted device's hours, the overlap is remembered (see
// unsummarised) so long-range queries do not silently use it.
func (s *Store) PurgeExporter(exporter string) (PurgeSize, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	var done PurgeSize
	if err := s.flushAppenders(); err != nil {
		return done, err
	}

	src := s.Source(time.Time{}, time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC))
	var first, last time.Time
	var detailRows int64
	if err := s.DB.QueryRow(`SELECT count(*), coalesce(min(ts), TIMESTAMP '1970-01-01'), coalesce(max(ts), TIMESTAMP '1970-01-01') FROM `+src+` WHERE exporter = ?`, exporter).Scan(&detailRows, &first, &last); err != nil {
		return done, err
	}
	summaryFirst, summaryLast, hasSummaries, err := s.exporterSummaryRange(exporter)
	if err != nil {
		return done, err
	}
	if detailRows == 0 && !hasSummaries {
		return done, nil
	}

	// Flow records first, promoting another device's copy of a shared
	// flow where the deleted device's copy was the one that counted.
	defer s.loadSegments()
	if detailRows > 0 {
		res, err := s.DB.Exec(`DELETE FROM hot WHERE exporter = ?`, exporter)
		if err != nil {
			return done, err
		}
		if _, err := s.DB.Exec(`UPDATE hot SET dup = false WHERE rowid IN (SELECT rowid FROM (SELECT rowid, ` + promoteDup + ` AS keep FROM hot WINDOW k AS (PARTITION BY ` + dupKey + `)) WHERE keep = false)`); err != nil {
			return done, err
		}
		hot, _ := res.RowsAffected()
		done.Rows += hot
		s.segMu.RLock()
		segs := append([]segment(nil), s.segCache...)
		s.segMu.RUnlock()
		for _, g := range segs {
			dropped, _, err := s.dropFromSegment(g, exporter)
			if err != nil {
				return done, fmt.Errorf("purge %s: %w", g.path, err)
			}
			done.Rows += dropped
			if dropped > 0 {
				done.Files++
			}
		}
		if err := s.loadSegments(); err != nil {
			return done, err
		}
	}

	// Attributed summaries and hourly totals for this device go wherever
	// they are, including hours whose flow records have already expired.
	for _, table := range []string{"r_ts", "r_host", "r_dim", "r_hour"} {
		if _, err := s.DB.Exec(`DELETE FROM `+table+` WHERE exporter = ?`, exporter); err != nil {
			return done, err
		}
	}

	var rebuiltFrom, rebuiltTo time.Time
	if detailRows > 0 {
		affectedFrom := first.UTC().Truncate(time.Hour)
		affectedTo := last.UTC().Truncate(time.Hour).Add(time.Hour)
		// Rebuilding an hour from flow records is exact only where the
		// records for the whole hour remain. Before the raw-retention or
		// disk-guard cut they may not, so rebuild from the first whole
		// hour after the cut and remember any unattributed overlap before
		// it instead of guessing.
		completeFrom := s.opt.Now().UTC().Add(-time.Duration(s.opt.RawDays) * 24 * time.Hour)
		if cut, _ := s.GuardCut(); cut.After(completeFrom) {
			completeFrom = cut
		}
		if rollCut := s.opt.Now().UTC().Add(-time.Duration(s.opt.RollupDays) * 24 * time.Hour); rollCut.After(completeFrom) {
			completeFrom = rollCut
		}
		rebuiltFrom = affectedFrom
		if completeFrom.After(rebuiltFrom) {
			rebuiltFrom = completeFrom.Truncate(time.Hour)
			if rebuiltFrom.Before(completeFrom) {
				rebuiltFrom = rebuiltFrom.Add(time.Hour)
			}
		}
		rebuiltTo = affectedTo
		if rebuiltFrom.Before(rebuiltTo) {
			if err := s.rebuildSummaries(rebuiltFrom, rebuiltTo); err != nil {
				return done, err
			}
			if err := s.subtractUnsummarised(rebuiltFrom, rebuiltTo); err != nil {
				return done, err
			}
		}
		if affectedFrom.Before(rebuiltFrom) {
			overlapTo := rebuiltFrom
			if overlapTo.After(affectedTo) {
				overlapTo = affectedTo
			}
			if unknown, err := s.hasUnattributedAggregates(affectedFrom, overlapTo); err != nil {
				return done, err
			} else if unknown {
				if err := s.addUnsummarised(affectedFrom, overlapTo); err != nil {
					return done, err
				}
			}
		}
	} else if hasSummaries {
		// No flow records remain to rebuild from. Attributed rows are
		// gone; unattributed rows in the same hours may still hold this
		// device's older traffic, so long-range queries must not use
		// those hours as if they were clean.
		if unknown, err := s.hasUnattributedAggregates(summaryFirst, summaryLast); err != nil {
			return done, err
		} else if unknown {
			if err := s.addUnsummarised(summaryFirst, summaryLast); err != nil {
				return done, err
			}
		}
	}

	s.dsMu.Lock()
	s.dsTS, s.dsAt = time.Time{}, time.Time{}
	s.dsMu.Unlock()
	return done, nil
}

// exporterSummaryRange is the span of attributed summary and hourly-total
// rows for one exporter. The end is exclusive.
func (s *Store) exporterSummaryRange(exporter string) (first, last time.Time, ok bool, err error) {
	var n int64
	var mn, mx time.Time
	err = s.DB.QueryRow(`SELECT count(*), coalesce(min(ts), TIMESTAMP '1970-01-01'), coalesce(max(ts), TIMESTAMP '1970-01-01') FROM (
		SELECT ts FROM r_ts WHERE exporter = ?
		UNION ALL SELECT ts FROM r_host WHERE exporter = ?
		UNION ALL SELECT ts FROM r_dim WHERE exporter = ?
		UNION ALL SELECT ts FROM r_hour WHERE exporter = ?)`, exporter, exporter, exporter, exporter).Scan(&n, &mn, &mx)
	if err != nil || n == 0 {
		return first, last, false, err
	}
	return mn.UTC().Truncate(time.Hour), mx.UTC().Truncate(time.Hour).Add(time.Hour), true, nil
}

const clampSum = `CAST(CASE WHEN sum(%[1]s) > 18446744073709551615::HUGEINT THEN 18446744073709551615::HUGEINT ELSE sum(%[1]s) END AS UBIGINT)`

func clampCol(col string) string { return fmt.Sprintf(clampSum, col) }

// rebuildSummaries replaces the summaries and hourly totals of whole
// hours [from, to) with aggregates of the flow records that remain.
func (s *Store) rebuildSummaries(from, to time.Time) error {
	src := s.Source(from, to)
	counters := clampCol("bytes") + ", " + clampCol("wire") + ", " + clampCol("pkts") + ", " + clampCol("flows")
	stmts := []struct {
		sql  string
		args []any
	}{
		{`DELETE FROM r_ts WHERE ts >= ? AND ts < ?`, []any{from, to}},
		{`INSERT INTO r_ts SELECT date_trunc('minute', ts), app, ` + counters + `, exporter FROM ` + src + ` WHERE ts >= ? AND ts < ? AND NOT dup GROUP BY 1, 2, exporter`, []any{from, to}},
		{`DELETE FROM r_host WHERE ts >= ? AND ts < ?`, []any{from, to}},
		{`INSERT INTO r_host
			SELECT time_bucket(INTERVAL '5' MINUTE, ts), client, 1, cli_int, ` + counters + `, exporter FROM ` + src + ` WHERE ts >= ? AND ts < ? AND NOT dup GROUP BY 1, 2, 3, 4, exporter
			UNION ALL
			SELECT time_bucket(INTERVAL '5' MINUTE, ts), server, 2, srv_int, ` + counters + `, exporter FROM ` + src + ` WHERE ts >= ? AND ts < ? AND NOT dup GROUP BY 1, 2, 3, 4, exporter`, []any{from, to, from, to}},
		{`DELETE FROM r_dim WHERE ts >= ? AND ts < ?`, []any{from, to}},
		{`INSERT INTO r_dim
			SELECT time_bucket(INTERVAL '5' MINUTE, ts), 'app', app, ` + counters + `, exporter FROM ` + src + ` WHERE ts >= ? AND ts < ? AND NOT dup GROUP BY 1, 2, 3, exporter
			UNION ALL
			SELECT time_bucket(INTERVAL '5' MINUTE, ts), 'proto', CAST(proto AS VARCHAR), ` + counters + `, exporter FROM ` + src + ` WHERE ts >= ? AND ts < ? AND NOT dup GROUP BY 1, 2, 3, exporter
			UNION ALL
			SELECT time_bucket(INTERVAL '5' MINUTE, ts), 'as', CAST(peer_asn AS VARCHAR), ` + counters + `, exporter FROM ` + src + ` WHERE ts >= ? AND ts < ? AND NOT dup AND peer_asn <> 0 GROUP BY 1, 2, 3, exporter`, []any{from, to, from, to, from, to}},
		{`DELETE FROM r_hour WHERE ts >= ? AND ts < ?`, []any{from, to}},
		{`INSERT INTO r_hour SELECT date_trunc('hour', ts), app, ` + clampCol("wire") + `, coalesce(exporter, '') FROM r_ts WHERE ts >= ? AND ts < ? GROUP BY 1, 2, exporter`, []any{from, to}},
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt.sql, stmt.args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) hasUnattributedAggregates(from, to time.Time) (bool, error) {
	var found bool
	err := s.DB.QueryRow(`SELECT EXISTS(
		SELECT 1 FROM r_ts WHERE coalesce(exporter, '') = '' AND ts >= ? AND ts < ?
		UNION ALL SELECT 1 FROM r_host WHERE coalesce(exporter, '') = '' AND ts >= ? AND ts < ?
		UNION ALL SELECT 1 FROM r_dim WHERE coalesce(exporter, '') = '' AND ts >= ? AND ts < ?
		UNION ALL SELECT 1 FROM r_hour WHERE coalesce(exporter, '') = '' AND ts >= ? AND ts < ?)`,
		from, to, from, to, from, to, from, to).Scan(&found)
	return found, err
}

// hasAggregates reports whether any summary or hourly-total row remains
// in [from, to); remembered windows expire only when none do.
func (s *Store) hasAggregates(from, to time.Time) (bool, error) {
	var found bool
	err := s.DB.QueryRow(`SELECT EXISTS(
		SELECT 1 FROM r_ts WHERE ts >= ? AND ts < ?
		UNION ALL SELECT 1 FROM r_host WHERE ts >= ? AND ts < ?
		UNION ALL SELECT 1 FROM r_dim WHERE ts >= ? AND ts < ?
		UNION ALL SELECT 1 FROM r_hour WHERE ts >= ? AND ts < ?)`,
		from, to, from, to, from, to, from, to).Scan(&found)
	return found, err
}

func (s *Store) hasSummaries(from, to time.Time) (bool, error) {
	var found bool
	err := s.DB.QueryRow(`SELECT EXISTS(
		SELECT 1 FROM r_ts WHERE ts >= ? AND ts < ?
		UNION ALL SELECT 1 FROM r_host WHERE ts >= ? AND ts < ?
		UNION ALL SELECT 1 FROM r_dim WHERE ts >= ? AND ts < ?)`,
		from, to, from, to, from, to).Scan(&found)
	return found, err
}

// dropFromSegment rewrites one hourly file without a device's records, or
// removes it when nothing else is left.
func (s *Store) dropFromSegment(g segment, exporter string) (dropped int64, removed bool, err error) {
	src := "'" + sqlPath(g.path) + "'"
	var total, keep int64
	var mn, mx time.Time
	if err := s.DB.QueryRow(`SELECT count(*), count(*) FILTER (WHERE exporter <> ?), coalesce(min(ts) FILTER (WHERE exporter <> ?), TIMESTAMP '1970-01-01'), coalesce(max(ts) FILTER (WHERE exporter <> ?), TIMESTAMP '1970-01-01') FROM read_parquet(`+src+`)`,
		exporter, exporter, exporter).Scan(&total, &keep, &mn, &mx); err != nil {
		return 0, false, err
	}
	if keep == total {
		return 0, false, nil
	}
	if keep == 0 {
		if err := os.Remove(g.path); err != nil && !os.IsNotExist(err) {
			return 0, false, err
		}
		if _, err := s.DB.Exec(`DELETE FROM segments WHERE path = ?`, g.path); err != nil {
			return 0, false, err
		}
		os.Remove(filepath.Dir(g.path))
		return total, true, nil
	}
	tmp := g.path + ".purge"
	q := fmt.Sprintf(`COPY (SELECT * REPLACE (`+promoteDup+` AS dup) FROM read_parquet(%s) WHERE exporter <> ? WINDOW k AS (PARTITION BY `+dupKey+`) ORDER BY ts, client) TO '%s' (FORMAT parquet, COMPRESSION zstd, ROW_GROUP_SIZE 122880)`, src, sqlPath(tmp))
	if _, err := s.DB.Exec(q, exporter); err != nil {
		os.Remove(tmp)
		return 0, false, err
	}
	if err := os.Rename(tmp, g.path); err != nil {
		os.Remove(tmp)
		return 0, false, err
	}
	if _, err := s.DB.Exec(`UPDATE segments SET min_ts = ?, max_ts = ?, rows = ? WHERE path = ?`, mn, mx, keep, g.path); err != nil {
		return 0, false, err
	}
	return total - keep, false, nil
}

const unsummarisedKey = "unsummarised"

// unsummarised windows are hours whose summaries may still hold a deleted
// device's traffic because they were written before summaries carried an
// exporter and the flow records needed to rebuild them are gone. The meta
// value is space-separated RFC3339 from/to pairs; the original single
// pair written by older versions parses as one window.
type timeWindow struct{ from, to time.Time }

func (s *Store) unsummarisedWindows() []timeWindow {
	fields := strings.Fields(s.Meta(unsummarisedKey))
	var out []timeWindow
	for i := 0; i+1 < len(fields); i += 2 {
		from, err1 := time.Parse(time.RFC3339, fields[i])
		to, err2 := time.Parse(time.RFC3339, fields[i+1])
		if err1 == nil && err2 == nil && from.Before(to) {
			out = append(out, timeWindow{from.UTC(), to.UTC()})
		}
	}
	return mergeWindows(out)
}

func mergeWindows(windows []timeWindow) []timeWindow {
	if len(windows) == 0 {
		return nil
	}
	sort.Slice(windows, func(i, j int) bool { return windows[i].from.Before(windows[j].from) })
	out := []timeWindow{windows[0]}
	for _, w := range windows[1:] {
		last := &out[len(out)-1]
		if !w.from.After(last.to) {
			if w.to.After(last.to) {
				last.to = w.to
			}
			continue
		}
		out = append(out, w)
	}
	return out
}

func (s *Store) setUnsummarisedWindows(windows []timeWindow) error {
	windows = mergeWindows(windows)
	if len(windows) == 0 {
		_, err := s.DB.Exec(`DELETE FROM meta WHERE k = ?`, unsummarisedKey)
		return err
	}
	parts := make([]string, 0, len(windows)*2)
	for _, w := range windows {
		parts = append(parts, w.from.UTC().Format(time.RFC3339), w.to.UTC().Format(time.RFC3339))
	}
	return s.SetMeta(unsummarisedKey, strings.Join(parts, " "))
}

func (s *Store) addUnsummarised(from, to time.Time) error {
	if !from.Before(to) {
		return nil
	}
	return s.setUnsummarisedWindows(append(s.unsummarisedWindows(), timeWindow{from.UTC(), to.UTC()}))
}

func (s *Store) subtractUnsummarised(from, to time.Time) error {
	var out []timeWindow
	for _, w := range s.unsummarisedWindows() {
		if !from.Before(w.to) || !to.After(w.from) {
			out = append(out, w)
			continue
		}
		if w.from.Before(from) {
			out = append(out, timeWindow{w.from, from.UTC()})
		}
		if to.Before(w.to) {
			out = append(out, timeWindow{to.UTC(), w.to})
		}
	}
	return s.setUnsummarisedWindows(out)
}

// pruneUnsummarised expires windows the summaries no longer reach: past
// the cutoff, or with no summary rows left in them at all.
func (s *Store) pruneUnsummarised(cutoff time.Time) error {
	var out []timeWindow
	for _, w := range s.unsummarisedWindows() {
		if w.from.Before(cutoff) {
			w.from = cutoff.UTC()
		}
		if !w.from.Before(w.to) {
			continue
		}
		found, err := s.hasAggregates(w.from, w.to)
		if err != nil {
			return err
		}
		if found {
			out = append(out, w)
		}
	}
	return s.setUnsummarisedWindows(out)
}

func (s *Store) clearUnsummarised() error {
	return s.setUnsummarisedWindows(nil)
}

// unsummarisedOverlap reports whether q overlaps a remembered window
// that still has summary rows in it.
func (s *Store) unsummarisedOverlap(q Query) bool {
	for _, w := range s.unsummarisedWindows() {
		if q.From.Before(w.to) && q.To.After(w.from) {
			from, to := q.From, q.To
			if w.from.After(from) {
				from = w.from
			}
			if w.to.Before(to) {
				to = w.to
			}
			if found, err := s.hasSummaries(from, to); err == nil && found {
				return true
			}
		}
	}
	return false
}

// inUnsummarised reports whether an hour falls in a remembered window.
func inUnsummarised(ts time.Time, windows []timeWindow) bool {
	for _, w := range windows {
		if !ts.Before(w.from) && ts.Before(w.to) {
			return true
		}
	}
	return false
}

// summariesOK reports whether the summaries can answer for q: not when it
// overlaps hours a deleted device may still count in.
func (s *Store) summariesOK(q Query) bool {
	return !s.unsummarisedOverlap(q)
}

// StoredExporter is one device with stored traffic.
type StoredExporter struct {
	// Exporter and ExporterAddress are the stored sFlow header agent
	// address. Deleting by it does not change the accepted UDP source.
	Exporter        string    `json:"exporter"`
	ExporterAddress string    `json:"exporter_address"`
	Rows            int64     `json:"rows"`
	Wire            uint64    `json:"wire"`
	Last            time.Time `json:"last"`
}

// StoredExporters lists the devices that have stored traffic, most
// traffic first. A device whose flow records have expired but whose
// summaries or hourly totals remain is still listed, so it can still be
// deleted; its row count is then zero.
func (s *Store) StoredExporters() ([]StoredExporter, error) {
	src := s.Source(time.Time{}, time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC))
	rows, err := s.DB.Query(`WITH detail AS (
			SELECT exporter, count(*) AS rows,
			       CAST(CASE WHEN sum(wire) > 18446744073709551615::HUGEINT THEN 18446744073709551615::HUGEINT ELSE sum(wire) END AS UBIGINT) AS wire,
			       max(ts) AS last
			FROM ` + src + ` GROUP BY exporter),
		summary AS (
			SELECT exporter,
			       CAST(CASE WHEN sum(wire) > 18446744073709551615::HUGEINT THEN 18446744073709551615::HUGEINT ELSE sum(wire) END AS UBIGINT) AS wire,
			       max(ts) AS last
			FROM r_ts WHERE coalesce(exporter, '') <> '' GROUP BY exporter),
		hourly AS (
			SELECT exporter,
			       CAST(CASE WHEN sum(wire) > 18446744073709551615::HUGEINT THEN 18446744073709551615::HUGEINT ELSE sum(wire) END AS UBIGINT) AS wire,
			       max(ts) AS last
			FROM r_hour WHERE coalesce(exporter, '') <> '' GROUP BY exporter)
		SELECT coalesce(d.exporter, sm.exporter, h.exporter),
		       coalesce(d.rows, 0),
		       coalesce(d.wire, h.wire, sm.wire, 0),
		       greatest(coalesce(d.last, TIMESTAMP '1970-01-01'), coalesce(sm.last, TIMESTAMP '1970-01-01'), coalesce(h.last, TIMESTAMP '1970-01-01'))
		FROM detail d
		FULL OUTER JOIN summary sm ON sm.exporter = d.exporter
		FULL OUTER JOIN hourly h ON h.exporter = coalesce(d.exporter, sm.exporter)
		ORDER BY 3 DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StoredExporter{}
	for rows.Next() {
		var e StoredExporter
		if err := rows.Scan(&e.Exporter, &e.Rows, &e.Wire, &e.Last); err != nil {
			return nil, err
		}
		e.ExporterAddress = e.Exporter
		out = append(out, e)
	}
	return out, rows.Err()
}

// A flow two devices reported is stored twice, the later copy marked as a
// duplicate and left out of the totals. When the device whose copy counted
// is deleted, the flow would be counted by nobody: one remaining copy of
// each such flow (same minute and key as the pipeline's duplicate check)
// counts instead.
const (
	dupKey     = "ts, src, dst, sport, dport, proto"
	promoteDup = "CASE WHEN dup AND NOT bool_or(NOT dup) OVER k AND row_number() OVER (PARTITION BY " + dupKey + " ORDER BY exporter) = 1 THEN false ELSE dup END"
)
