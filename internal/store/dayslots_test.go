package store

import (
	"strings"
	"testing"
	"time"
)

// A day long past the flow records is ranked from the hourly summaries, in
// two-hour stretches, ten at most to a stretch, with each stretch's whole
// traffic beside them.
func TestDaySlotsFromSummaries(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	s := openHistory(t, &now)
	day := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	ins := func(h int, ip string, wire int) {
		ts := day.Add(time.Duration(h) * time.Hour)
		if _, err := s.DB.Exec(`INSERT INTO r_host VALUES (?, ?, 1, true, ?, ?, 1, 1)`, ts, ip, wire, wire); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB.Exec(`INSERT INTO r_hour VALUES (?, 'HTTPS', ?)`, ts, wire); err != nil {
			t.Fatal(err)
		}
	}
	ins(0, "10.0.0.1", 100) // slot 0: hours 0 and 1
	ins(1, "10.0.0.2", 300)
	ins(1, "10.0.0.1", 50)
	ins(5, "10.0.0.3", 70)    // slot 2: hours 4 and 5
	for i := 0; i < 12; i++ { // slot 3 has twelve hosts: only ten come back
		ins(6, "10.0.1."+string(rune('a'+i)), 10+i)
	}
	slots, err := s.DaySlots(day, day.Add(24*time.Hour), 2*time.Hour, "host", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(slots) != 12 {
		t.Fatalf("%d slots, want 12", len(slots))
	}
	if r := slots[0].Rows; len(r) != 2 || r[0].Key != "10.0.0.2" || r[0].Wire != 300 || r[1].Key != "10.0.0.1" || r[1].Wire != 150 || slots[0].Wire != 450 {
		t.Errorf("slot 0: %+v wire %d", slots[0].Rows, slots[0].Wire)
	}
	if len(slots[1].Rows) != 0 || slots[1].Wire != 0 {
		t.Errorf("an empty stretch lists %+v", slots[1])
	}
	if r := slots[2].Rows; len(r) != 1 || r[0].Key != "10.0.0.3" {
		t.Errorf("slot 2: %+v", r)
	}
	if len(slots[3].Rows) != 10 {
		t.Errorf("slot 3 lists %d, want 10", len(slots[3].Rows))
	}
	if !slots[11].To.Equal(day.Add(24 * time.Hour)) {
		t.Errorf("last stretch ends %v", slots[11].To)
	}
	// the other dimensions read the summaries as well
	if _, err := s.DB.Exec(`INSERT INTO r_dim VALUES (?, 'app', 'HTTPS', 5, 5, 1, 1)`, day.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	app, err := s.DaySlots(day, day.Add(24*time.Hour), 2*time.Hour, "app", 10)
	if err != nil || len(app[0].Rows) != 1 || app[0].Rows[0].Key != "HTTPS" {
		t.Errorf("app: %+v %v", app[0].Rows, err)
	}
	// a day cut at a half hour, or too long, or on an unknown dimension, is refused
	if _, err := s.DaySlots(day.Add(30*time.Minute), day.Add(24*time.Hour), 2*time.Hour, "host", 10); err == nil || !strings.Contains(err.Error(), "whole hours") {
		t.Errorf("half-hour start: %v", err)
	}
	if _, err := s.DaySlots(day, day.Add(48*time.Hour), 2*time.Hour, "host", 10); err == nil {
		t.Error("two days in one call")
	}
	if _, err := s.DaySlots(day, day.Add(24*time.Hour), 2*time.Hour, "nope", 10); err == nil {
		t.Error("unknown dimension")
	}
}
