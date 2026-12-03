package store

import (
	"fmt"
	"time"
)

// DaySlot is one stretch of a day and what led it.
type DaySlot struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Wire is all the traffic of the stretch, not just the rows listed.
	Wire uint64   `json:"wire"`
	Rows []TopRow `json:"rows"`
}

// DaySlots ranks each step-long stretch of [from, to) by dim, the top limit
// of each, from the hourly summaries only: the flow records do not reach
// back far enough for a day that long ago, and the summaries cost a few
// dozen rows however busy the link. from, to and step are whole hours.
func (s *Store) DaySlots(from, to time.Time, step time.Duration, dim string, limit int) ([]DaySlot, error) {
	if step < time.Hour || step%time.Hour != 0 || !to.After(from) || to.Sub(from) > 26*time.Hour {
		return nil, fmt.Errorf("a day is cut into whole hours, at most 26")
	}
	var out []DaySlot
	for t := from; t.Before(to); t = t.Add(step) {
		end := t.Add(step)
		if end.After(to) {
			end = to
		}
		rows, err := s.TopNBy(Query{From: t, To: end, Summary: true}, dim, limit, "wire")
		if err != nil {
			return nil, err
		}
		var wire uint64
		if err := s.DB.QueryRow(`SELECT coalesce(CAST(CASE WHEN sum(wire) > 18446744073709551615::HUGEINT THEN 18446744073709551615::HUGEINT ELSE sum(wire) END AS UBIGINT),0) FROM r_hour WHERE ts>=? AND ts<?`, t.UTC(), end.UTC()).Scan(&wire); err != nil {
			return nil, err
		}
		out = append(out, DaySlot{From: t.UTC(), To: end.UTC(), Wire: wire, Rows: rows})
	}
	return out, nil
}
