package store

import (
	"testing"
	"time"
)

// A range of two hours that lies wholly past the flow records is answered
// from the hourly summaries, which is how the History page ranks a day long
// ago; one inside the records still reads them.
func TestShortRangePastTheRecordsUsesSummaries(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	s := openHistory(t, &now)
	h := time.Date(2026, 11, 30, 4, 0, 0, 0, time.UTC)
	for i, ip := range []string{"10.0.0.1", "10.0.0.2"} {
		if _, err := s.DB.Exec(`INSERT INTO r_host (ts, ip, role, internal, bytes, wire, pkts, flows) VALUES (?, ?, 1, true, 5, ?, 1, 1)`, h.Add(time.Duration(i)*time.Hour), ip, 100*(i+1)); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.TopNBy(Query{From: h, To: h.Add(2 * time.Hour)}, "host", 10, "wire")
	if err != nil || len(rows) != 2 || rows[0].Key != "10.0.0.2" || rows[0].Wire != 200 {
		t.Fatalf("old two hours: %+v %v", rows, err)
	}
	// the two sides are listed apart, as the TOP page has them
	if _, err := s.DB.Exec(`INSERT INTO r_host (ts, ip, role, internal, bytes, wire, pkts, flows) VALUES (?, '198.51.100.7', 2, false, 5, 700, 1, 1)`, h); err != nil {
		t.Fatal(err)
	}
	cl, err := s.TopNBy(Query{From: h, To: h.Add(2 * time.Hour)}, "client", 33, "wire")
	if err != nil || len(cl) != 2 || cl[0].Key != "10.0.0.2" {
		t.Fatalf("clients: %+v %v", cl, err)
	}
	sv, err := s.TopNBy(Query{From: h, To: h.Add(2 * time.Hour)}, "server", 33, "wire")
	if err != nil || len(sv) != 1 || sv[0].Key != "198.51.100.7" || sv[0].Wire != 700 {
		t.Fatalf("servers: %+v %v", sv, err)
	}
	if _, err := s.DB.Exec(`INSERT INTO r_host (ts, ip, role, internal, bytes, wire, pkts, flows) VALUES (?, '10.0.0.9', 1, true, 5, 900, 1, 1)`, now.Add(-3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	rows, err = s.TopNBy(Query{From: now.Add(-4 * time.Hour), To: now.Add(-2 * time.Hour)}, "host", 10, "wire")
	if err != nil || len(rows) != 0 {
		t.Fatalf("recent two hours must read the flow records, which hold none here: %+v %v", rows, err)
	}
}
