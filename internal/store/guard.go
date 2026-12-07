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
// enough is free again; the last hour is never removed. The summaries (the
// minute and hourly totals behind the charts and the History rankings, and
// r_hour) are small and are the point of keeping them, so they are not
// touched.
const (
	guardShare = 10        // percent of the file system kept free
	guardMin   = 1 << 30   // counted as no less than this
	guardMax   = 5 << 30   // and no more than this
	guardKeep  = time.Hour // never remove detail newer than this
	guardStep  = time.Microsecond
)

// defaultDiskSpace measures the real file system; the package's tests
// replace it, so that what they find does not depend on the disk they run on.
var defaultDiskSpace = diskSpace

type guardState struct {
	mu    sync.Mutex
	cut   time.Time // detail before this was removed early; zero when not
	short bool      // still short after removing all that may go
}

// GuardCut returns the time before which the guard removed flow detail
// early in its last pass (zero when it did not), and whether the disk was
// still short after it.
func (s *Store) GuardCut() (time.Time, bool) {
	s.guard.mu.Lock()
	defer s.guard.mu.Unlock()
	return s.guard.cut, s.guard.short
}

// DiskShort reports whether the file system the data is on has less free
// than the guard keeps. It is cheap, so it is asked every few minutes: the
// hourly pass alone leaves an hour in which a sampling rate set too low
// can fill a small disk.
func (s *Store) DiskShort() bool {
	free, total, ok := s.opt.DiskSpace(s.opt.Dir)
	return ok && total > 0 && free < guardNeed(total)
}

func guardNeed(total uint64) uint64 {
	return min(max(total/100*guardShare, guardMin), guardMax)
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
	need := guardNeed(total)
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
