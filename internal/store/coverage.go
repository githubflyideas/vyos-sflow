package store

import (
	"fmt"
	"time"
)

// Coverage is which minutes of a period have any data recorded at all. A
// minute with nothing recorded is not a minute of no traffic: the device
// may have been silent, the collector down, or the data deleted. The
// charts leave such minutes out (null, a gap) instead of drawing them as
// zero, the same way the 120-day chart leaves out an hour nothing was
// recorded in, and totals over a period with such minutes are marked
// partial rather than presented as complete.
//
// Coverage is read from the same place the numbers are: the minute
// summaries for a period they answer, the flow records otherwise. It is
// not filtered: a minute that has traffic but none matching a filter is a
// true zero for that filter, not a gap.
func (s *Store) coveredMinutes(q Query, rollup bool) (map[int64]bool, error) {
	var sqlq string
	if rollup {
		sqlq = `SELECT DISTINCT ts FROM r_ts WHERE ts >= ? AND ts < ?`
	} else {
		sqlq = fmt.Sprintf(`SELECT DISTINCT time_bucket(INTERVAL '60 seconds', ts) FROM %s WHERE ts >= ? AND ts < ?`,
			s.Source(q.From, q.To))
	}
	rows, err := s.DB.Query(sqlq, q.From.UTC(), q.To.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var ts time.Time
		if err := rows.Scan(&ts); err != nil {
			return nil, err
		}
		out[ts.UTC().Truncate(time.Minute).Unix()] = true
	}
	return out, rows.Err()
}

// partialData reports whether the period is missing data: it starts
// before the stored data begins, or a whole minute inside it has nothing
// recorded. The minutes still arriving at the end of a live period do not
// count here; settled_to marks those, and a total that will still grow by
// the last minute is a different thing from one with a hole in it. The
// part-minutes at the edges of the period do not count either.
func partialData(q Query, covered map[int64]bool, dataFrom, settled time.Time) bool {
	if !dataFrom.IsZero() && dataFrom.After(q.From) {
		return true
	}
	end := q.To
	if settled.Before(end) {
		end = settled
	}
	if time.Since(q.To) < 2*time.Minute {
		if c := time.Now().UTC().Truncate(time.Minute); c.Before(end) {
			end = c
		}
	}
	for m := q.From.UTC().Truncate(time.Minute); ; m = m.Add(time.Minute) {
		if m.Before(q.From.UTC()) {
			continue
		}
		if !m.Add(time.Minute).After(end) {
			if !covered[m.Unix()] {
				return true
			}
			continue
		}
		return false
	}
}

// Partial reports whether totals or rankings over q would be missing
// data, in the sense of partialData. It is what the overview and topn
// answers carry next to their numbers.
func (s *Store) Partial(q Query) (bool, error) {
	rollup := s.rollupOK(q, false)
	covered, err := s.coveredMinutes(q, rollup)
	if err != nil {
		return false, err
	}
	return partialData(q, covered, s.DataStart(), settledTo(q.To, rollup)), nil
}

// finishValues turns the accumulated per-bucket values into the series
// that is sent: a bucket no minute of which has data is null in every
// series (a gap), a bucket with data holds a number in every series, zero
// where that series had none. It also settles the partial mark. vals is
// [series][bucket]; present marks buckets a point landed in, which count
// as covered whatever the coverage read said.
func (s *Store) finishValues(se *Series, q Query, start time.Time, step time.Duration, rollup bool, vals [][]float64, present []bool) error {
	covered, err := s.coveredMinutes(q, rollup)
	if err != nil {
		return err
	}
	n := len(se.Times)
	bucketCovered := make([]bool, n)
	for m := range covered {
		ti := int(time.Unix(m, 0).UTC().Sub(start) / step)
		if ti >= 0 && ti < n {
			bucketCovered[ti] = true
		}
	}
	for i, p := range present {
		if p {
			bucketCovered[i] = true
		}
	}
	se.Values = make([][]*float64, len(vals))
	for i := range vals {
		se.Values[i] = make([]*float64, n)
		for ti := 0; ti < n; ti++ {
			if bucketCovered[ti] {
				v := vals[i][ti]
				se.Values[i][ti] = &v
			}
		}
	}
	dataFrom := s.DataStart()
	se.DataFrom = dataFromMark(start, dataFrom)
	se.Partial = partialData(q, covered, dataFrom, settledTo(q.To, rollup))
	return nil
}
