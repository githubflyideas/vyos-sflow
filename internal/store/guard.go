package store

import (
	"database/sql"
	"log"
	"os"
	"path/filepath"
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
//
// Removing old data only helps once there is old data to remove. A disk
// that fills inside the first hour has nothing the guard may take, so
// the writes themselves are checked before they happen: when free space
// reaches the critical level, new flow rows are dropped and counted
// (see DiskDropped) instead of filling the disk, sealing is deferred,
// and the summaries — smaller, and the long-term record — keep a lower
// floor so they are the last to stop. Space already freed inside the
// database file by earlier removals is reusable without growing the
// file, and counts toward what may be written. When space returns,
// writing resumes on its own; nothing has to be deleted by hand.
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

	// guardAbsoluteFree is the floor under every write, however much
	// reusable space the database file holds: the log still touches
	// the file system before it is folded away.
	guardAbsoluteFree = 512 << 10

	// Estimated bytes a written row takes before the space is settled,
	// write-ahead log included. Measured near 150 bytes of log and 55
	// bytes of database for a high-entropy flow row; the estimates are
	// deliberately above that, so a batch that passes the check cannot
	// fill the disk on its own. Writes are checked in chunks of this
	// many rows, so a large batch stops part-way instead of whole.
	flowRowWriteBytes    = 256
	summaryRowWriteBytes = 256
	sealRowWriteBytes    = 96
	writeChunkRows       = 1000
	summaryChunkRows     = 2000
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
	// pressure is set while writes are being turned away or deferred
	// for space, so the status reports the disk short at once rather
	// than at the next hourly pass. It clears when a write check finds
	// space comfortably above the critical level again.
	pressure bool
	// credit is reusable space inside the database file that a
	// removal deliberately freed, measured across that removal.
	// Writes may spend it once. The file's free blocks as a whole are
	// not credited: folding the log rewrites blocks and frees others,
	// so the raw count regenerates as data grows and crediting it
	// would let writes run until the file suddenly extends.
	credit uint64
	// summaryCut is when the summaries were cut to by the guard (zero
	// when never); summaryDeficit is the shortage that cut covered, so
	// a disk that stays short does not ratchet the summaries away a
	// tranche at a time — only a worsening shortage cuts more.
	summaryCut     time.Time
	summaryDeficit uint64
}

// GuardCut returns the time before which the guard removed flow detail
// early in its last pass (zero when it did not), and whether the disk is
// short: still short after that pass, or turning writes away now.
func (s *Store) GuardCut() (time.Time, bool) {
	s.guard.mu.Lock()
	defer s.guard.mu.Unlock()
	return s.guard.cut, s.guard.short || s.guard.pressure
}

// DiskDropped is how many flow rows and summary rows have been dropped
// since the store opened because the disk had no room for them. The
// dropping is deliberate — the alternative is a full disk — and it is
// counted, never silent.
func (s *Store) DiskDropped() uint64 { return s.diskDropped.Load() }

func (s *Store) setPressure(on bool) {
	s.guard.mu.Lock()
	was := s.guard.pressure
	s.guard.pressure = on
	s.guard.mu.Unlock()
	if on && !was {
		log.Printf("store: disk guard: free space is critically low; new records are being dropped and counted rather than filling the disk")
	}
}

// noteDiskDropped counts rows turned away for space.
func (s *Store) noteDiskDropped(n int) {
	if n <= 0 {
		return
	}
	s.diskDropped.Add(uint64(n))
	s.setPressure(true)
}

// writeAllowance reports how many of the want estimated bytes may be
// written now without taking free space below its floor, and how much
// of that the file system's own free space covers. Flow rows keep the
// critical level plus a margin free; summaries, the smaller and
// longer-lived record, may write down to half the critical level.
// Space a removal deliberately freed inside the database file is
// reusable without growing the file, so writes may spend that credit
// on top of the allowance — but a write funded by it still passes
// through the write-ahead log on the file system first, so callers
// chunk those writes to bound the dip. Sealing writes a new file, so
// it is never credit-funded. A file system that cannot be measured
// allows everything, as before.
func (s *Store) writeAllowance(want uint64, summaries, credit bool) (allow, onDisk uint64) {
	free, total, ok := s.opt.DiskSpace(s.opt.Dir)
	if !ok || total == 0 {
		return want, want
	}
	critical := guardCritical(total)
	if free > critical+guardWriteMargin(critical) {
		s.setPressure(false)
	}
	if free <= guardAbsoluteFree || free <= critical/2 {
		s.setPressure(true)
		return 0, 0
	}
	floor := critical + guardWriteMargin(critical)
	if summaries {
		floor = critical / 2
	}
	if free > floor {
		onDisk = free - floor
	}
	allow = onDisk
	if allow >= want {
		return want, want
	}
	// Credit is spent cautiously: folding the log rewrites blocks
	// before it frees them, so a credit-funded write can still take
	// file-system space first. However the credit turns out, one
	// write may not plan to take free space below half the critical
	// level.
	if cap := free - critical/2; credit && allow < cap {
		allow += s.spendCredit(min(want-allow, cap-allow))
	}
	if allow < want {
		s.setPressure(true)
	}
	return allow, onDisk
}

// internalFreeBytes is the space inside the database file that earlier
// removals freed and new writes can reuse without growing the file. It
// is only asked for when the file system alone cannot cover a write.
func (s *Store) internalFreeBytes() uint64 {
	rows, err := s.DB.Query(`PRAGMA database_size`)
	if err != nil {
		return 0
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return 0
	}
	var blockSize, freeBlocks int64
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return 0
		}
		for i, col := range cols {
			n, ok := vals[i].(int64)
			if !ok {
				continue
			}
			switch col {
			case "block_size":
				blockSize = n
			case "free_blocks":
				freeBlocks = n
			}
		}
	}
	if err := rows.Err(); err != nil || blockSize <= 0 || freeBlocks <= 0 {
		return 0
	}
	return uint64(blockSize) * uint64(freeBlocks)
}

// foldWAL checkpoints early when the write-ahead log is large beside
// the space left: folding it grows the database file by less than the
// log holds and then removes the log, so done while there is still
// room it hands space back instead of meeting a full disk later — on
// the next write, or replaying the log at the next start. On a healthy
// disk the log's own threshold governs and this never fires. The write
// lock must be held, with the appenders flushed.
func (s *Store) foldWAL() {
	fi, err := os.Stat(filepath.Join(s.opt.Dir, "traffic66.duckdb.wal"))
	if err != nil || fi.Size() <= 256<<10 {
		return
	}
	free, total, ok := s.opt.DiskSpace(s.opt.Dir)
	if !ok || total == 0 {
		return
	}
	critical := guardCritical(total)
	var headroom uint64
	if free > critical {
		headroom = free - critical
	}
	// Near the floor, fold a small log rather than a large one: the
	// checkpoint itself takes room, in proportion to what it folds.
	if uint64(fi.Size())*2 <= headroom && free > critical+guardWriteMargin(critical) {
		return
	}
	if _, err := s.DB.Exec(`CHECKPOINT`); err != nil {
		log.Printf("store: disk guard: checkpoint: %v", err)
		s.setPressure(true)
	}
}

// checkpoint folds the write-ahead log unless free space is below half
// the critical level, where the fold itself is left for a later pass:
// what the pass removed stays removed in the log, and the next pass
// retries. Retain holds the write lock.
func (s *Store) checkpoint() error {
	free, total, ok := s.opt.DiskSpace(s.opt.Dir)
	if ok && total > 0 && free < guardCritical(total)/2 {
		s.setPressure(true)
		log.Printf("store: disk guard: %d MB free of %d MB: checkpoint deferred", free>>20, total>>20)
		return nil
	}
	_, err := s.DB.Exec(`CHECKPOINT`)
	return err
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

// guardWriteMargin is kept free above the critical level by the
// flow-row writes, so the write-ahead log, a checkpoint and the small
// writes that are never dropped (accounts, metadata) always have room.
func guardWriteMargin(critical uint64) uint64 {
	return min(max(critical/2, 1<<20), 16<<20)
}

// creditFreedSpace records reusable space a removal freed inside the
// database file, measured across the removal, for writes to spend.
func (s *Store) creditFreedSpace(before uint64) {
	after := s.internalFreeBytes()
	if after <= before {
		return
	}
	s.guard.mu.Lock()
	s.guard.credit += after - before
	s.guard.mu.Unlock()
}

// spendCredit takes up to want bytes of freed-space credit.
func (s *Store) spendCredit(want uint64) uint64 {
	s.guard.mu.Lock()
	defer s.guard.mu.Unlock()
	use := min(s.guard.credit, want)
	s.guard.credit -= use
	return use
}

// DiskCritical reports whether free space has reached the level at
// which writes start being turned away. The pipeline asks once a minute
// so a disk filling between hourly passes is answered within the
// minute, while there is still room for the removal itself.
func (s *Store) DiskCritical() bool {
	free, total, ok := s.opt.DiskSpace(s.opt.Dir)
	return ok && total > 0 && free < guardCritical(total)+guardWriteMargin(guardCritical(total))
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
	if free < guardCritical(total)+guardWriteMargin(guardCritical(total)) {
		// Writes are being turned away, so detail that has not been
		// sealed into a segment yet is removed on the same terms as
		// sealed detail: older than the last hour, never newer. Its
		// space becomes reusable inside the database file, which is
		// what lets recording resume without the disk growing. The
		// summaries of those hours stay.
		short = true
		var unsealed bool
		if err := s.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM hot WHERE ts < ?)`, limit).Scan(&unsealed); err == nil && unsealed && limit.After(cut) {
			cut = limit
		}
	}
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
