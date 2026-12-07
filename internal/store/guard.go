package store

import (
	"database/sql"
	"log"
	"os"
	"strconv"
	"sync"
	"time"
)

// The disk guard. How much flow detail takes depends on the traffic and on
// the sampling rate the router is configured with, neither of which is ours
// to choose, so the days of detail are a ceiling, not a promise: when the
// file system the data is on runs short, the oldest detail goes early.
//
// Short means less than a tenth of the file system free, counted as no
// less than 1 GB and no more than 5 GB: a small router disk keeps 1 GB, and
// a large disk shared with other things is not emptied for a percentage.
// Only sealed Parquet segments are removed, whole and oldest first, until
// enough is free again; the last hour is never removed.
//
// The summaries are bounded already (see summaries.go), and they are the
// point of keeping them, so the reserve above does not touch them: on a
// small disk the reserve can never be met, and cutting the summaries for
// it would leave nothing but the last hour, always. They are removed
// only when space is critically low — a sixteenth of the file system,
// counted as no less than 4 MB and no more than 64 MB — oldest hour
// first, and only enough to cover the shortage. Deleting rows does not
// shrink the database file; it makes the space reusable inside it, so
// writing continues without the file growing into a full disk. The
// hourly totals (r_hour) go last, and never the last day of them.
const (
	guardShare = 10        // percent of the file system kept free
	guardMin   = 1 << 30   // counted as no less than this
	guardMax   = 5 << 30   // and no more than this
	guardKeep  = time.Hour // never remove detail newer than this
	guardStep  = time.Microsecond

	guardCriticalShare = 16       // a sixteenth of the file system
	guardCriticalMin   = 4 << 20  // counted as no less than this
	guardCriticalMax   = 64 << 20 // and no more than this
	// summaryRowBytes estimates a summary row's share of the database
	// file, for deciding how many rows a shortage takes. Measured near
	// 48 bytes for host rows; the other tables are smaller.
	summaryRowBytes = 40
)

const (
	summaryGuardCutKey     = "summary_guard_cut"
	summaryGuardDeficitKey = "summary_guard_deficit"
)

// defaultDiskSpace measures the real file system; the package's tests
// replace it, so that what they find does not depend on the disk they run on.
var defaultDiskSpace = diskSpace

type guardState struct {
	mu    sync.Mutex
	cut   time.Time // detail before this was removed early; zero when not
	short bool      // still short after removing all that may go
	// summaryCut is when the summaries were cut to by the guard (zero
	// when never); summaryDeficit is the shortage that cut covered, so
	// a disk that stays short does not ratchet the summaries away a
	// tranche at a time — only a worsening shortage cuts more.
	summaryCut     time.Time
	summaryDeficit uint64
}

// GuardCut returns the time before which the guard removed flow detail
// early in its last pass (zero when it did not), and whether the disk was
// still short after it.
func (s *Store) GuardCut() (time.Time, bool) {
	s.guard.mu.Lock()
	defer s.guard.mu.Unlock()
	return s.guard.cut, s.guard.short
}

// SummaryGuardCut returns the time the guard has cut the summaries to
// (zero when it never has). Summary rows older than it are not written
// again, and the hourly totals are not rewritten from before it.
func (s *Store) SummaryGuardCut() time.Time {
	s.guard.mu.Lock()
	defer s.guard.mu.Unlock()
	return s.guard.summaryCut
}

// guardCritical is the free space below which summaries may be removed.
func guardCritical(total uint64) uint64 {
	return min(max(total/guardCriticalShare, guardCriticalMin), guardCriticalMax)
}

// DiskCritical reports whether free space is below the critical level at
// which the guard removes summaries. The pipeline asks once a minute so
// a disk filling between hourly passes is answered within the minute,
// while there is still room for the removal itself.
func (s *Store) DiskCritical() bool {
	free, total, ok := s.opt.DiskSpace(s.opt.Dir)
	return ok && total > 0 && free < guardCritical(total)
}

// loadSummaryGuard reads the persisted summary cut, so a restart does
// not resurrect summaries the guard removed.
func (s *Store) loadSummaryGuard() {
	s.guard.mu.Lock()
	defer s.guard.mu.Unlock()
	if v := s.Meta(summaryGuardCutKey); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			s.guard.summaryCut = t.UTC()
		}
	}
	if v := s.Meta(summaryGuardDeficitKey); v != "" {
		if n, err := strconv.ParseUint(v, 10, 64); err == nil {
			s.guard.summaryDeficit = n
		}
	}
}

func (s *Store) saveSummaryGuard() {
	s.guard.mu.Lock()
	cut, deficit := s.guard.summaryCut, s.guard.summaryDeficit
	s.guard.mu.Unlock()
	if !cut.IsZero() {
		if err := s.SetMeta(summaryGuardCutKey, cut.Format(time.RFC3339)); err != nil {
			log.Printf("store: disk guard: %v", err)
		}
	}
	if err := s.SetMeta(summaryGuardDeficitKey, strconv.FormatUint(deficit, 10)); err != nil {
		log.Printf("store: disk guard: %v", err)
	}
}

// guardCut moves the flow detail's cut point later when the disk is short.
// It is called by Retain, which holds the write lock.
func (s *Store) guardCut(now, rawCut time.Time) time.Time {
	free, total, ok := s.opt.DiskSpace(s.opt.Dir)
	var cut time.Time
	short := false
	defer func() {
		s.guard.mu.Lock()
		s.guard.cut, s.guard.short = cut, short
		s.guard.mu.Unlock()
	}()
	if !ok || total == 0 {
		return rawCut
	}
	need := min(max(total/100*guardShare, guardMin), guardMax)
	if free >= need {
		return rawCut
	}
	want := need - free
	rows, err := s.DB.Query(`SELECT path, max_ts FROM segments WHERE max_ts >= ? ORDER BY max_ts`, rawCut)
	if err != nil {
		log.Printf("store: disk guard: %v", err)
		return rawCut
	}
	defer rows.Close()
	limit := now.UTC().Add(-guardKeep)
	var freed uint64
	for rows.Next() && freed < want {
		var path string
		var mx time.Time
		if err := rows.Scan(&path, &mx); err != nil {
			log.Printf("store: disk guard: %v", err)
			break
		}
		if !mx.Before(limit) {
			break
		}
		if fi, err := os.Stat(path); err == nil {
			freed += uint64(fi.Size())
		}
		cut = mx.UTC().Add(guardStep)
	}
	short = freed < want
	if cut.IsZero() {
		log.Printf("store: disk guard: %d MB free of %d MB and no flow detail older than an hour to remove", free>>20, total>>20)
		return rawCut
	}
	log.Printf("store: disk guard: %d MB free of %d MB: removing flow detail before %s early", free>>20, total>>20, cut.Format(time.RFC3339))
	if cut.After(rawCut) {
		rawCut = cut
	}
	return rawCut
}

// cutSummaries removes the oldest summaries when free space is critically
// low, after the detail has been cut. It removes only enough rows to
// cover the shortage that has not been covered before, oldest hour
// first, keeping the current hour; the hourly totals go last, keeping
// their last day. It reports whether anything was removed. Retain holds
// the write lock.
func (s *Store) cutSummaries(now time.Time) (bool, error) {
	free, total, ok := s.opt.DiskSpace(s.opt.Dir)
	if !ok || total == 0 {
		return false, nil
	}
	critical := guardCritical(total)
	s.guard.mu.Lock()
	covered := s.guard.summaryDeficit
	s.guard.mu.Unlock()
	if free >= critical {
		if covered != 0 {
			s.guard.mu.Lock()
			s.guard.summaryDeficit = 0
			s.guard.mu.Unlock()
			s.saveSummaryGuard()
		}
		return false, nil
	}
	deficit := critical - free
	if deficit <= covered {
		return false, nil // already cut for this much shortage
	}
	rowsWanted := (deficit-covered)/summaryRowBytes + 1
	var rowsCut int64
	var cutTo time.Time

	floor := now.UTC().Truncate(time.Hour)
	for rowsCut < int64(rowsWanted) {
		var oldest sql.NullTime
		err := s.DB.QueryRow(`SELECT min(ts) FROM (
			SELECT min(ts) AS ts FROM r_ts
			UNION ALL SELECT min(ts) FROM r_host
			UNION ALL SELECT min(ts) FROM r_dim)`).Scan(&oldest)
		if err != nil {
			return rowsCut > 0, err
		}
		if !oldest.Valid || !oldest.Time.UTC().Before(floor) {
			break
		}
		hourEnd := oldest.Time.UTC().Truncate(time.Hour).Add(time.Hour)
		if hourEnd.After(floor) {
			hourEnd = floor
		}
		for _, table := range []string{"r_ts", "r_host", "r_dim"} {
			res, err := s.DB.Exec(`DELETE FROM `+table+` WHERE ts < ?`, hourEnd)
			if err != nil {
				return rowsCut > 0, err
			}
			n, _ := res.RowsAffected()
			rowsCut += n
		}
		cutTo = hourEnd
	}

	hourFloor := now.UTC().Add(-24 * time.Hour).Truncate(time.Hour)
	hourCut := false
	for rowsCut < int64(rowsWanted) {
		var oldest sql.NullTime
		if err := s.DB.QueryRow(`SELECT min(ts) FROM r_hour`).Scan(&oldest); err != nil {
			return rowsCut > 0, err
		}
		if !oldest.Valid || !oldest.Time.UTC().Before(hourFloor) {
			break
		}
		hourEnd := oldest.Time.UTC().Truncate(time.Hour).Add(time.Hour)
		if hourEnd.After(hourFloor) {
			hourEnd = hourFloor
		}
		res, err := s.DB.Exec(`DELETE FROM r_hour WHERE ts < ?`, hourEnd)
		if err != nil {
			return rowsCut > 0, err
		}
		n, _ := res.RowsAffected()
		rowsCut += n
		hourCut = true
	}

	s.guard.mu.Lock()
	if cutTo.After(s.guard.summaryCut) {
		s.guard.summaryCut = cutTo
	}
	s.guard.summaryDeficit = deficit
	s.guard.short = true // critical is below the reserve by construction
	s.guard.mu.Unlock()
	s.saveSummaryGuard()
	s.evictAdmission()
	log.Printf("store: disk guard: %d MB free of %d MB: removed %d summary rows before %s (hourly totals cut: %v)",
		free>>20, total>>20, rowsCut, cutTo.Format(time.RFC3339), hourCut)
	return rowsCut > 0, nil
}
