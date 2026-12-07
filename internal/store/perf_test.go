package store

import (
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"
)

// The History page asks for one two-hour ranking per stretch of the chosen
// day. This fills the hourly totals of a busy network for the longest keep (7
// days back) and times every ranking the five or six tabs can ask for. It is
// slow to fill, so it runs only when VYOS_PERF is set (CI sets it small).
// VYOS_PERF_IPS is how many distinct hosts talk in each hour and role.
func TestHistoryRankingsOnABusyNetwork(t *testing.T) {
	if os.Getenv("VYOS_PERF") == "" {
		t.Skip("set VYOS_PERF=1 to run")
	}
	ips := 20000
	if v, err := strconv.Atoi(os.Getenv("VYOS_PERF_IPS")); err == nil && v > 0 {
		ips = v
	}
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	s, err := Open(Options{Dir: t.TempDir(), Threads: 1, RawDays: RecordDays, RollupDays: DetailDays, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	start := now.Truncate(time.Hour).Add(-(DetailDays*24 - 1) * time.Hour)
	hours := DetailDays*24 - 1
	t0 := time.Now()
	for _, role := range []int{1, 2} {
		q := fmt.Sprintf(`INSERT INTO r_host (ts, ip, role, internal, bytes, wire, pkts, flows) SELECT ?::TIMESTAMP + to_hours(h), '10.' || ((i // 65536) %% 256) || '.' || ((i // 256) %% 256) || '.' || (i %% 256), %d, true, (i %% 977 + 1) * 1000, (i %% 977 + 1) * 1100, 10, 2 FROM range(%d) a(h), range(%d) b(i)`, role, hours, ips)
		if _, err = s.DB.Exec(q, start); err != nil {
			t.Fatal(err)
		}
	}
	for _, dim := range []string{"app", "proto", "as"} {
		q := fmt.Sprintf(`INSERT INTO r_dim (ts, dim, val, bytes, wire, pkts, flows) SELECT ?::TIMESTAMP + to_hours(h), '%s', 'v' || i, i * 1000, i * 1100, 10, 2 FROM range(%d) a(h), range(300) b(i)`, dim, hours)
		if _, err = s.DB.Exec(q, start); err != nil {
			t.Fatal(err)
		}
	}
	var rows int64
	s.DB.QueryRow(`SELECT count(*) FROM r_host`).Scan(&rows)
	t.Logf("seeded %d host rows in %v", rows, time.Since(t0).Round(time.Millisecond))
	var worst time.Duration
	var total time.Duration
	n := 0
	for ago := 3; ago <= DetailDays-1; ago++ {
		day := now.Truncate(24 * time.Hour).Add(-time.Duration(ago) * 24 * time.Hour)
		for stretch := 0; stretch < 12; stretch++ {
			from := day.Add(time.Duration(stretch) * 2 * time.Hour)
			for _, c := range []struct {
				dim   string
				limit int
			}{{"client", 33}, {"server", 33}, {"app", 66}, {"proto", 66}, {"as", 66}} {
				t1 := time.Now()
				got, err := s.TopNBy(Query{From: from, To: from.Add(2 * time.Hour)}, c.dim, c.limit, "wire")
				d := time.Since(t1)
				if err != nil || len(got) == 0 {
					t.Fatalf("%d days ago, stretch %d, %s: %d rows, %v", ago, stretch, c.dim, len(got), err)
				}
				total += d
				n++
				if d > worst {
					worst = d
				}
			}
		}
	}
	t.Logf("%d rankings over %d host rows: worst %v, mean %v, a tab (12 stretches x client+server) about %v",
		n, rows, worst.Round(time.Millisecond), (total / time.Duration(n)).Round(time.Millisecond), (total / time.Duration(n) * 36).Round(time.Millisecond))
	if worst > 5*time.Second {
		t.Errorf("a single ranking took %v", worst)
	}
}
