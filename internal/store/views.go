package store

import (
	"strings"
	"time"
)

// Use summaries only for unfiltered, complete hourly windows: over six hours
// long, or any length once the flow records no longer reach back to them. Never widen
// an explicit range or read an older bucket beyond the allowed query window.
// Hours a deleted device still counts in are read from the flow records
// while those reach back to them; past the records, the summaries are all
// there is, so they answer rather than leave the hours empty for every
// device.
func (s *Store) rollupOK(q Query, hosts bool) bool {
	pastRecords := q.To.Before(s.opt.Now().UTC().Add(-RecordDays * 24 * time.Hour))
	return !q.IncludeDup && len(q.Filters) == 0 && (q.span() > 6*time.Hour || pastRecords) && (pastRecords || s.summariesOK(q)) && q.From.Equal(q.From.Truncate(time.Hour)) && q.To.Equal(q.To.Truncate(time.Hour))
}
func (s *Store) rollups(q Query, sqlq string) (string, []any, error) {
	for _, table := range []string{"r_ts", "r_host", "r_dim"} {
		sqlq = strings.ReplaceAll(sqlq, "{"+table+"}", table)
	}
	return sqlq, nil, nil
}
