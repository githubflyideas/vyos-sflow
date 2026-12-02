package store

import (
	"database/sql"
	"fmt"
	"log"
	"sort"
	"time"
)

// The year of history: wire bytes per UTC hour and application, nothing
// else. Flow detail and the minute summaries are kept 48 hours; this table
// keeps a year of hourly totals so the overview can draw the same
// stacked-by-application picture over a year. No hosts, no clients, no
// filters: long-term detail is out of scope for this project.
//
// It is stored by the hour, not by the day, because a day is the viewer's
// day: the query cuts days on the viewer's clock like every other chart,
// which a table of UTC days could not.
const historySchema = `CREATE TABLE IF NOT EXISTS r_hour (ts TIMESTAMP, app VARCHAR, wire UBIGINT)`

const (
	historyKeep    = 366 * 24 * time.Hour // a full year of the viewer's days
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
	// The disk guard may have cut r_ts after rollCut: never reach into an
	// hour it cut into.
	if f := s.guardFloor(); f.After(rollCut) {
		g := f.Truncate(time.Hour)
		if g.Before(f) {
			g = g.Add(time.Hour)
		}
		if from.Before(g) {
			from = g
		}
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
		       CAST(CASE WHEN sum(wire) > 18446744073709551615::HUGEINT THEN 18446744073709551615::HUGEINT ELSE sum(wire) END AS UBIGINT)
		FROM r_ts WHERE ts >= ? AND ts < ? GROUP BY 1, 2`, from, now); err != nil {
		return err
	}
	if _, err = tx.Exec(`DELETE FROM r_hour WHERE ts < ?`, now.Add(-historyKeep)); err != nil {
		return err
	}
	return tx.Commit()
}

// logHistory runs rollupHistory for Retain. A failure is logged and the
// cleanup goes on: the 48-hour data must never be kept past its time for
// the sake of a chart.
func (s *Store) logHistory(now, rollCut time.Time) {
	if err := s.rollupHistory(now, rollCut); err != nil {
		log.Printf("store: history: %v", err)
	}
}

// History is a year of the viewer's days: wire bytes per day for the k
// largest applications of the year, the rest as __other__. Values are null
// on a day nothing was recorded (the collector was down, or had not started
// yet), so the chart leaves a gap instead of drawing a day without traffic.
type History struct {
	Step   int64        `json:"step"` // seconds: one day
	Times  []int64      `json:"times"`
	Names  []string     `json:"names"`
	Values [][]*float64 `json:"values"` // [series][day] bytes
}

// HistoryDays is how many days History returns, ending yesterday.
const HistoryDays = 365

// History returns the days before the one now falls in, on q's clock;
// q.From and q.To are not used. Today is left out: it is not over.
func (s *Store) History(q Query, now time.Time, k int) (*History, error) {
	if k <= 0 || k > 20 {
		return nil, fmt.Errorf("bad top %d", k)
	}
	day := 24 * time.Hour
	to := q.localTrunc(now, day)
	from := to.Add(-HistoryDays * day)
	h := &History{Step: 86400, Times: make([]int64, HistoryDays), Names: []string{}, Values: [][]*float64{}}
	for i := range h.Times {
		h.Times[i] = from.Add(time.Duration(i) * day).UnixMilli()
	}
	// The first day recorded is partial unless recording began at its
	// midnight; drawn, it would read as a day of little traffic.
	var first sql.NullTime
	if err := s.DB.QueryRow(`SELECT min(ts) FROM r_hour`).Scan(&first); err != nil {
		return nil, err
	}
	if !first.Valid {
		return h, nil
	}
	if f := q.localTrunc(first.Time, day); f.Before(first.Time.UTC()) {
		if f = f.Add(day); f.After(from) {
			from = f
		}
	}
	rows, err := s.DB.Query(`SELECT `+q.bucketSQL(day)+` AS d, app,
		CAST(CASE WHEN sum(wire) > 18446744073709551615::HUGEINT THEN 18446744073709551615::HUGEINT ELSE sum(wire) END AS UBIGINT)
		FROM r_hour WHERE ts >= ? AND ts < ? GROUP BY 1, 2`, from, to)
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
		var d time.Time
		var p pt
		var w uint64
		if err := rows.Scan(&d, &p.app, &w); err != nil {
			return nil, err
		}
		p.i = int((d.UTC().UnixMilli() - start) / day.Milliseconds())
		if p.i < 0 || p.i >= HistoryDays {
			continue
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
		h.Values[i] = make([]*float64, HistoryDays)
	}
	for _, p := range pts {
		// a day with any data has a value in every series, zero if absent
		if h.Values[0][p.i] == nil {
			for i := range h.Values {
				h.Values[i][p.i] = new(float64)
			}
		}
		*h.Values[idx[p.app]][p.i] += p.wire
	}
	return h, nil
}
