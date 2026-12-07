package store

import (
	"database/sql"
	"fmt"
	"log"
	"sort"
	"time"
)

// The long history: wire bytes per UTC hour and application, nothing else.
// The summaries are kept up to eight days; this table keeps 125 days of
// hourly totals for the History page's 120-day chart, stacked by
// application like every other. No hosts, no clients, no filters: long-term
// detail is out of scope for this project.
//
// An hour is the same hour on every whole-hour clock, so the chart needs
// no cutting on the viewer's clock.
const historySchema = `CREATE TABLE IF NOT EXISTS r_hour (ts TIMESTAMP, app VARCHAR, wire UBIGINT, exporter VARCHAR DEFAULT '')`

const (
	historyKeep    = 125 * 24 * time.Hour // 120 days drawn, with room
	historyRewrite = 24 * time.Hour       // late minutes arrive well within this
)

// rollupHistory rewrites the recent hours of r_hour from r_ts. It is called
// by Retain with the appenders flushed and before r_ts is cut, so every row
// of r_ts is visible to it.
//
// The window is rewritten, not appended to: r_ts takes rows for a minute
// after that minute is gone (late samples, a segment sealed after a
// restart), and an hour copied once would lose them for good. Deleting and
// inserting the window in one transaction also means a reader sees the old
// hours or the new ones, never the gap between, and a pass that fails
// leaves the old ones for the next to replace.
//
// The window reaches back to the newest hour already written when that is
// further than a day (the collector was down), and to the oldest complete
// hour of r_ts when nothing is written yet (the first run after an
// upgrade). It never reaches into an hour that the cleanup, or the disk
// guard, has begun to cut: that hour would be rewritten smaller than it was.
func (s *Store) rollupHistory(now, rollCut time.Time) error {
	now, rollCut = now.UTC(), rollCut.UTC()
	safe := rollCut.Truncate(time.Hour)
	if safe.Before(rollCut) {
		safe = safe.Add(time.Hour)
	}
	from := now.Add(-historyRewrite).Truncate(time.Hour)
	var newest sql.NullTime
	if err := s.DB.QueryRow(`SELECT max(ts) FROM r_hour`).Scan(&newest); err != nil {
		return err
	}
	if !newest.Valid {
		from = safe
	} else if n := newest.Time.UTC(); n.Before(from) {
		from = n
	}
	if from.Before(safe) {
		from = safe
	}
	// Nor into hours the disk guard has cut from the summaries: their
	// r_ts rows are gone, and rewriting would shrink the hourly totals
	// that were already taken from them.
	if cut := s.SummaryGuardCut(); from.Before(cut) {
		from = cut
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`DELETE FROM r_hour WHERE ts >= ?`, from); err != nil {
		return err
	}
	if _, err = tx.Exec(`INSERT INTO r_hour
		SELECT date_trunc('hour', ts), app,
		       CAST(CASE WHEN sum(wire) > 18446744073709551615::HUGEINT THEN 18446744073709551615::HUGEINT ELSE sum(wire) END AS UBIGINT),
		       coalesce(exporter, '')
		FROM r_ts WHERE ts >= ? AND ts < ? GROUP BY 1, 2, 4`, from, now); err != nil {
		return err
	}
	if _, err = tx.Exec(`DELETE FROM r_hour WHERE ts < ?`, now.Add(-historyKeep)); err != nil {
		return err
	}
	return tx.Commit()
}

// logHistory runs rollupHistory for Retain. A failure is logged and the
// cleanup goes on: flow detail must never be kept past its time for the
// sake of a chart.
func (s *Store) logHistory(now, rollCut time.Time) {
	if err := s.rollupHistory(now, rollCut); err != nil {
		log.Printf("store: history: %v", err)
	}
}

// History is the History page's fixed chart: wire bytes per hour for the
// HistoryHours hours before the one now falls in, for the k largest
// applications of the period and the rest as __other__. Values are null for
// an hour nothing was recorded in (the collector was down, or had not
// started), so the chart leaves a gap instead of drawing an hour without
// traffic; the first hour recorded is left out too, as it may be partial.
type History struct {
	Step   int64        `json:"step"` // seconds: one hour
	Times  []int64      `json:"times"`
	Names  []string     `json:"names"`
	Values [][]*float64 `json:"values"` // [series][hour] bytes
}

// HistoryHours is 120 days.
const HistoryHours = 120 * 24

func (s *Store) History(now time.Time, k int) (*History, error) {
	if k <= 0 || k > 20 {
		return nil, fmt.Errorf("bad top %d", k)
	}
	to := now.UTC().Truncate(time.Hour) // the current hour is not over
	from := to.Add(-HistoryHours * time.Hour)
	h := &History{Step: 3600, Times: make([]int64, HistoryHours), Names: []string{}, Values: [][]*float64{}}
	for i := range h.Times {
		h.Times[i] = from.Add(time.Duration(i) * time.Hour).UnixMilli()
	}
	var first sql.NullTime
	if err := s.DB.QueryRow(`SELECT min(ts) FROM r_hour`).Scan(&first); err != nil {
		return nil, err
	}
	if !first.Valid {
		return h, nil
	}
	if f := first.Time.UTC().Add(time.Hour); f.After(from) {
		from = f
	}
	windows := s.unsummarisedWindows()
	rows, err := s.DB.Query(`SELECT ts, app, wire FROM r_hour WHERE ts >= ? AND ts < ?`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type pt struct {
		i    int
		app  string
		wire float64
	}
	var pts []pt
	tot := map[string]float64{}
	start := h.Times[0]
	for rows.Next() {
		var ts time.Time
		var p pt
		var w uint64
		if err := rows.Scan(&ts, &p.app, &w); err != nil {
			return nil, err
		}
		p.i = int((ts.UTC().UnixMilli() - start) / time.Hour.Milliseconds())
		if p.i < 0 || p.i >= HistoryHours {
			continue
		}
		if inUnsummarised(ts.UTC(), windows) {
			continue // may still hold a deleted device: a gap, not a total
		}
		p.wire = float64(w)
		pts = append(pts, p)
		tot[p.app] += p.wire
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(pts) == 0 {
		return h, nil
	}
	apps := make([]string, 0, len(tot))
	for a := range tot {
		apps = append(apps, a)
	}
	sort.Slice(apps, func(i, j int) bool {
		if tot[apps[i]] != tot[apps[j]] {
			return tot[apps[i]] > tot[apps[j]]
		}
		return apps[i] < apps[j]
	})
	idx := map[string]int{}
	for i, a := range apps {
		if i < k {
			idx[a] = i
			h.Names = append(h.Names, a)
		} else {
			idx[a] = k
		}
	}
	if len(apps) > k {
		h.Names = append(h.Names, "__other__")
	}
	h.Values = make([][]*float64, len(h.Names))
	for i := range h.Values {
		h.Values[i] = make([]*float64, HistoryHours)
	}
	for _, p := range pts {
		// an hour with any data has a value in every series, zero if absent
		if h.Values[0][p.i] == nil {
			for i := range h.Values {
				h.Values[i][p.i] = new(float64)
			}
		}
		*h.Values[idx[p.app]][p.i] += p.wire
	}
	return h, nil
}
