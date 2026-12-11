package store

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
)

// PurgeSize is what deleting the data before a time would remove.
type PurgeSize struct {
	Files int   `json:"files"` // hourly flow files
	Bytes int64 `json:"bytes"` // their size on disk
	Rows  int64 `json:"rows"`  // flow records, in files and not yet in files
}

// PurgeSizeBefore estimates PurgeBefore(before); a zero time means all data.
func (s *Store) PurgeSizeBefore(before time.Time) PurgeSize {
	var p PurgeSize
	s.segMu.RLock()
	for _, g := range s.segCache {
		if before.IsZero() || g.max.Before(before) {
			p.Files++
			if fi, err := os.Stat(g.path); err == nil {
				p.Bytes += fi.Size()
			}
		}
	}
	s.segMu.RUnlock()
	var n sql.NullInt64
	if before.IsZero() {
		s.DB.QueryRow(`SELECT coalesce(sum(rows),0) FROM segments`).Scan(&n)
	} else {
		s.DB.QueryRow(`SELECT coalesce(sum(rows),0) FROM segments WHERE max_ts < ?`, before.UTC()).Scan(&n)
		// files reaching past the time lose only their older records
		// (their size shrinks in proportion)
		s.segMu.RLock()
		var cut []segment
		for _, g := range s.segCache {
			if g.min.Before(before) && !g.max.Before(before) {
				cut = append(cut, g)
			}
		}
		s.segMu.RUnlock()
		for _, g := range cut {
			var m, all int64
			s.DB.QueryRow(`SELECT count(*) FILTER (WHERE ts < ?), count(*) FROM read_parquet('`+sqlPath(g.path)+`')`, before.UTC()).Scan(&m, &all)
			n.Int64 += m
			if fi, err := os.Stat(g.path); err == nil && all > 0 {
				p.Bytes += fi.Size() * m / all
			}
		}
	}
	p.Rows = n.Int64
	var h int64
	if before.IsZero() {
		s.DB.QueryRow(`SELECT count(*) FROM hot`).Scan(&h)
	} else {
		s.DB.QueryRow(`SELECT count(*) FROM hot WHERE ts < ?`, before.UTC()).Scan(&h)
	}
	p.Rows += h
	return p
}

// PurgeBefore deletes everything recorded before a time: flow records,
// and basic summaries. Obsolete business tables are left untouched.
// A zero time deletes all retained flow data. Flow files before the time are deleted; a
// file that reaches past it is rewritten without the older records.
func (s *Store) PurgeBefore(before time.Time) (PurgeSize, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	all := before.IsZero()
	var done PurgeSize
	if err := s.flushAppenders(); err != nil {
		return done, err
	}
	// Include missing files in the catalog: a full clear must remove their
	// metadata too, and must not silently skip a failed prior deletion.
	catalog, err := s.DB.Query(`SELECT path,min_ts,max_ts FROM segments`)
	if err != nil {
		return done, err
	}
	var old []segment
	for catalog.Next() {
		var g segment
		if err := catalog.Scan(&g.path, &g.min, &g.max); err != nil {
			catalog.Close()
			return done, err
		}
		if all || g.max.Before(before) {
			old = append(old, g)
		}
	}
	err = catalog.Err()
	catalog.Close()
	if err != nil {
		return done, err
	}
	// Refresh even on a partial failure so subsequent readers never reuse
	// a cache entry for a file that this attempt already removed.
	defer s.loadSegments()
	for _, g := range old {
		fi, _ := os.Stat(g.path)
		var rows int64
		if err := s.DB.QueryRow(`SELECT rows FROM segments WHERE path = ?`, g.path).Scan(&rows); err != nil {
			return done, err
		}
		if err := s.removeSegment(g.path); err != nil {
			if errors.Is(err, errOutsideDataDir) {
				continue
			}
			return done, fmt.Errorf("purge %s: %w", g.path, err)
		}
		if _, err := s.DB.Exec(`DELETE FROM segments WHERE path = ?`, g.path); err != nil {
			return done, err
		}
		if s.insideDataDir(filepath.Dir(g.path)) {
			os.Remove(filepath.Dir(g.path)) // the day's directory, once empty
		}
		done.Files++
		done.Rows += rows
		if fi != nil {
			done.Bytes += fi.Size()
		}
	}
	if !all {
		s.segMu.RLock()
		var cut []segment
		for _, g := range s.segCache {
			if g.min.Before(before) && !g.max.Before(before) {
				cut = append(cut, g)
			}
		}
		s.segMu.RUnlock()
		for _, g := range cut {
			n, err := s.trimSegment(g, before)
			if err != nil {
				return done, fmt.Errorf("purge %s: %w", g.path, err)
			}
			done.Rows += n
		}
	}
	if err := s.loadSegments(); err != nil {
		return done, err
	}
	if err := s.appHot.Flush(); err != nil {
		return done, err
	}
	cond, args := "ts < ?", []any{before.UTC()}
	if all {
		cond, args = "true", nil
	}
	if r, err := s.DB.Exec(`DELETE FROM hot WHERE `+cond, args...); err == nil {
		n, _ := r.RowsAffected()
		done.Rows += n
	} else {
		return done, err
	}
	for _, t := range []string{"r_ts", "r_host", "r_dim", "r_hour"} {
		if _, err := s.DB.Exec(`DELETE FROM `+t+` WHERE `+cond, args...); err != nil {
			return done, err
		}
	}
	// Remembered summary windows expire with the summaries they describe:
	// clearing everything clears them too, so an empty store answers
	// long ranges with empty results, not with a stale refusal.
	if all {
		if err := s.clearUnsummarised(); err != nil {
			return done, err
		}
	} else if err := s.pruneUnsummarised(before); err != nil {
		return done, err
	}
	if _, err := s.DB.Exec(`CHECKPOINT`); err != nil {
		return done, fmt.Errorf("purge: checkpoint: %w", err)
	}
	log.Printf("store: purged %d files, %d flow records (before %v)", done.Files, done.Rows, before)
	s.dsMu.Lock()
	s.dsTS, s.dsAt = time.Time{}, time.Time{}
	s.dsMu.Unlock()
	return done, nil
}

// trimSegment rewrites a flow file without its records before a time and
// returns how many it dropped.
func (s *Store) trimSegment(g segment, before time.Time) (int64, error) {
	var total, keep int64
	var mn sql.NullTime
	src := "'" + sqlPath(g.path) + "'"
	if err := s.DB.QueryRow(`SELECT count(*), count(*) FILTER (WHERE ts >= ?), min(ts) FILTER (WHERE ts >= ?) FROM read_parquet(`+src+`)`, before.UTC(), before.UTC()).Scan(&total, &keep, &mn); err != nil {
		return 0, err
	}
	tmp := g.path + ".trim"
	q := fmt.Sprintf(`COPY (SELECT * FROM read_parquet(%s) WHERE ts >= ? ORDER BY ts, client) TO '%s' (FORMAT parquet, COMPRESSION zstd, ROW_GROUP_SIZE 122880)`, src, sqlPath(tmp))
	if _, err := s.DB.Exec(q, before.UTC()); err != nil {
		os.Remove(tmp)
		return 0, err
	}
	if err := os.Rename(tmp, g.path); err != nil {
		os.Remove(tmp)
		return 0, err
	}
	if _, err := s.DB.Exec(`UPDATE segments SET min_ts = ?, rows = ? WHERE path = ?`, mn.Time, keep, g.path); err != nil {
		return 0, err
	}
	return total - keep, nil
}

var errOutsideDataDir = errors.New("segment path outside the data directory")

// insideDataDir reports whether path lies inside the data directory.
// Segment paths come from the catalog; a catalog edited by hand, or a
// data directory moved since the rows were written, must not turn
// retention or cleanup into deleting files elsewhere.
func (s *Store) insideDataDir(path string) bool {
	dir, err := filepath.Abs(s.opt.Dir)
	if err != nil {
		return false
	}
	p, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !filepath.IsAbs(rel) &&
		len(rel) > 3 && rel[:3] != ".."+string(filepath.Separator)
}

// removeSegment unlinks a segment file only when it is inside the data
// directory; otherwise it logs and leaves the file (and its catalog row)
// alone, so the refusal stays visible instead of silently repeating.
func (s *Store) removeSegment(path string) error {
	if !s.insideDataDir(path) {
		log.Printf("store: refusing to delete %s: outside the data directory %s", path, s.opt.Dir)
		return errOutsideDataDir
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
