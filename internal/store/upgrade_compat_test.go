package store

import (
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/settings"
)

// Everyone who runs an earlier release must be able to start this one with
// the settings they already have, with their history whole, unless it keeps
// less than before (then the old consent flag is asked for, as it always
// was). Each case writes a database as that release left it (what it
// recorded as its retention policy), then opens it the way cmd/vyos-sflow
// does: from the settings the person runs with.
func TestUpgradeFromEarlierReleases(t *testing.T) {
	now := time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	cases := []struct {
		name         string
		raw, rollup  int      // what that release recorded
		args         []string // what the person runs with now
		env          map[string]string
		consentAsked bool // keeping less than before
	}{
		{"1.2 to 1.3, default", 2, 2, nil, nil, false},
		{"1.5.0, default", 2, 2, nil, nil, false},
		{"1.2 to 1.3, now asking for 7", 2, 2, []string{"-retention-days", "7"}, nil, false},
		{"1.5.1 with retention-days 5, now asking for 7", 2, 5, []string{"-retention-days", "7"}, nil, false},
		{"1.5.1 with retention-days 5, unchanged", 2, 5, []string{"-retention-days", "5"}, nil, false},
		{"1.5.1 with RETENTION_DAYS=5 in the environment", 2, 5, nil, map[string]string{"VYOS_SFLOW_RETENTION_DAYS": "5"}, false},
		{"1.5.2 and 1.5.3 with retention-days 6, unchanged", 2, 6, []string{"-retention-days", "6"}, nil, false},
		{"1.5.2 and 1.5.3 with RETENTION_DAYS=6 in the environment", 2, 6, nil, map[string]string{"VYOS_SFLOW_RETENTION_DAYS": "6"}, false},
		{"1.5.2 with 6 days, back to the default", 2, 6, nil, nil, true},
		{"1.5.2 with 6 days, now asking for 3 (keeps 4 of totals, was 6)", 2, 6, []string{"-retention-days", "3"}, nil, true},
		{"1.4.1 or 1.5.0 with 5 days of records, asking for 5", 5, 5, []string{"-retention-days", "5"}, nil, true},
		{"1.4.1 or 1.5.0 with 5 days of records, back to the default", 5, 5, nil, nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			old, err := Open(Options{Dir: dir, Threads: 1, RawDays: c.raw, RollupDays: c.rollup, Now: clock})
			if err != nil {
				t.Fatal(err)
			}
			hours := now.Add(-4 * 24 * time.Hour).Truncate(time.Hour) // four days ago: inside every long keep
			if _, err = old.DB.Exec(`INSERT INTO r_host (ts, ip, role, internal, bytes, wire, pkts, flows) VALUES (?, '10.0.0.1', 1, true, 5, 700, 1, 1)`, hours); err != nil {
				t.Fatal(err)
			}
			if _, err = old.DB.Exec(`INSERT INTO r_hour (ts, app, wire) VALUES (?, 'HTTPS', 700)`, hours); err != nil {
				t.Fatal(err)
			}
			recent := now.Add(-90 * time.Minute)
			if err = old.AppendRollups(map[TSKey]*Counters{{TS: recent, App: "HTTPS"}: {Wire: 50}}, nil, nil); err != nil {
				t.Fatal(err)
			}
			if _, err = old.DB.Exec(`INSERT INTO r_hour (ts, app, wire) VALUES (?, 'HTTPS', 50)`, recent.Truncate(time.Hour)); err != nil {
				t.Fatal(err)
			}
			if err = old.AppendRows([]Row{flowRow(now.Add(-30*time.Hour), 100)}); err != nil {
				t.Fatal(err)
			}
			old.Close()

			getenv := func(k string) string { return c.env[k] }
			cfg, err := settings.Parse(c.args, getenv)
			if err != nil {
				t.Fatalf("the settings they run with are refused: %v", err)
			}
			open := func(consent bool) (*Store, error) {
				return Open(Options{Dir: dir, Threads: 1, RawDays: RecordDays, RollupDays: cfg.RollupDays(), AcceptRetentionChange: consent, Now: clock})
			}
			s, err := open(false)
			if c.consentAsked {
				if err == nil {
					s.Close()
					t.Fatal("kept less than before without being asked")
				}
				if !strings.Contains(err.Error(), "-accept-48h-retention") {
					t.Fatalf("refused without saying what to do: %v", err)
				}
				if s, err = open(true); err != nil {
					t.Fatalf("refused with consent: %v", err)
				}
			} else if err != nil {
				t.Fatalf("an upgrade that keeps as much as before was refused: %v", err)
			}
			defer s.Close()
			var n int
			s.DB.QueryRow(`SELECT count(*) FROM hot`).Scan(&n)
			if n != 1 {
				t.Errorf("flow records from 30 hours ago: %d, want 1", n)
			}
			// the totals from four days ago stay when the new keep reaches them
			want := 0
			if cfg.RollupDays() >= 4 { // the cut keeps an hour that falls exactly on it
				want = 1
			}
			s.DB.QueryRow(`SELECT count(*) FROM r_host`).Scan(&n)
			if n != want {
				t.Errorf("hourly host totals from four days ago: %d, want %d", n, want)
			}
			// the 120-day chart keeps every hour it had, the four-day-old one and the recent one
			s.DB.QueryRow(`SELECT count(*) FROM r_hour`).Scan(&n)
			if n != 2 {
				t.Errorf("the 120-day chart's hours: %d, want 2", n)
			}
		})
	}
}
