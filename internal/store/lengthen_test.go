package store

import (
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/settings"
)

// Keeping longer deletes nothing the recorded policy would have kept, so a
// database written under 48 hours opens under five days without consent and
// with its history whole; keeping shorter still needs it.
func TestLengtheningNeedsNoConsent(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	s, err := Open(Options{Dir: dir, Threads: 1, RawDays: 2, RollupDays: 2, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.AppendRows([]Row{flowRow(now.Add(-30*time.Hour), 100)}); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s, err = Open(Options{Dir: dir, Threads: 1, RawDays: DetailDays, RollupDays: DetailDays, Now: clock})
	if err != nil {
		t.Fatalf("lengthening refused: %v", err)
	}
	var n int
	s.DB.QueryRow(`SELECT count(*) FROM hot`).Scan(&n)
	s.Close()
	if n != 1 {
		t.Fatalf("history after lengthening: %d rows, want 1", n)
	}

	if s, err = Open(Options{Dir: dir, Threads: 1, RawDays: 1, RollupDays: 1, Now: clock}); err == nil {
		s.Close()
		t.Fatal("shortening accepted without consent")
	} else if !strings.Contains(err.Error(), "-accept-48h-retention") {
		t.Fatal(err)
	}
}

// The longest the settings allow is the longest the store keeps; two days
// is the default.
func TestSettingsKeepTheStoreDays(t *testing.T) {
	c, err := settings.Parse(nil, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if c.RetentionDays != 2 {
		t.Fatalf("default is %d days, want 2", c.RetentionDays)
	}
	c, err = settings.Parse([]string{"-retention-days", "7"}, func(string) string { return "" })
	if err != nil || c.RollupDays() != DetailDays {
		t.Fatalf("the longest setting keeps %d days of totals (%v), the store %d", c.RollupDays(), err, DetailDays)
	}
	if _, err = settings.Parse([]string{"-retention-days", "8"}, func(string) string { return "" }); err == nil {
		t.Fatal("settings allow more days than the store keeps")
	}
}
