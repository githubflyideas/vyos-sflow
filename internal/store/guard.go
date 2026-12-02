package store

import (
	"log"
	"os"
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
// enough is free again; the last hour is never removed. The minute
// summaries are cut at the same point so every view starts together; the
// hourly history (r_hour) is not touched: it is small and is the point of
// keeping it.
const (
	guardShare = 10        // percent of the file system kept free
	guardMin   = 1 << 30   // counted as no less than this
	guardMax   = 5 << 30   // and no more than this
	guardKeep  = time.Hour // never remove detail newer than this
	guardStep  = time.Microsecond
)

type guardState struct {
	mu    sync.Mutex
	cut   time.Time // detail before this was removed early; zero when not
	short bool      // still short after removing all that may go
}

// guardFloorKey keeps the latest point the guard ever cut to, across
// restarts: the hourly history must not rewrite an hour cut into.
const guardFloorKey = "disk_guard_floor"

func (s *Store) guardFloor() time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s.Meta(guardFloorKey))
	return t.UTC()
}

// GuardCut returns the time before which the guard removed flow detail
// early in its last pass (zero when it did not), and whether the disk was
// still short after it.
func (s *Store) GuardCut() (time.Time, bool) {
	s.guard.mu.Lock()
	defer s.guard.mu.Unlock()
	return s.guard.cut, s.guard.short
}

// guardCuts moves the cleanup's cut points later when the disk is short.
// It is called by Retain, which holds the write lock.
func (s *Store) guardCuts(now, rawCut, rollCut time.Time) (time.Time, time.Time) {
	free, total, ok := s.opt.DiskSpace(s.opt.Dir)
	var cut time.Time
	short := false
	defer func() {
		s.guard.mu.Lock()
		s.guard.cut, s.guard.short = cut, short
		s.guard.mu.Unlock()
	}()
	if !ok || total == 0 {
		return rawCut, rollCut
	}
	need := min(max(total/100*guardShare, guardMin), guardMax)
	if free >= need {
		return rawCut, rollCut
	}
	want := need - free
	rows, err := s.DB.Query(`SELECT path, max_ts FROM segments WHERE max_ts >= ? ORDER BY max_ts`, rawCut)
	if err != nil {
		log.Printf("store: disk guard: %v", err)
		return rawCut, rollCut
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
		return rawCut, rollCut
	}
	log.Printf("store: disk guard: %d MB free of %d MB: removing flow detail before %s early", free>>20, total>>20, cut.Format(time.RFC3339))
	if cut.After(s.guardFloor()) {
		if err := s.SetMeta(guardFloorKey, cut.Format(time.RFC3339Nano)); err != nil {
			log.Printf("store: disk guard: %v", err)
		}
	}
	if cut.After(rawCut) {
		rawCut = cut
	}
	if cut.After(rollCut) {
		rollCut = cut
	}
	return rawCut, rollCut
}
