package store

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// Heavy rankings asked for all at once — several pages, or one page and
// its refresh — must queue, not fail. The database memory limit is
// shared by every query running at once, so the pool is bounded; and a
// connection opened after a query has spilled to the temporary
// directory must still come up ready.
func TestConcurrentRankingsQueueInsteadOfFailing(t *testing.T) {
	s, err := Open(Options{Dir: t.TempDir(), Threads: 1, MemoryFraction: 0.01})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := s.DB.Stats().MaxOpenConnections; got != 4 {
		t.Fatalf("pool bound %d, want 4", got)
	}
	ts := time.Now().UTC().Add(-time.Hour).Truncate(time.Minute)
	const n = 60000
	rows := make([]Row, 0, 10000)
	for i := 0; i < n; i++ {
		client := fmt.Sprintf("10.%d.%d.%d", (i>>16)%256, (i>>8)%256, i%256)
		rows = append(rows, Row{
			TS:  ts.Add(time.Duration(i%3600) * time.Second),
			Src: client, Dst: "198.51.100.7", Client: client, Server: "198.51.100.7",
			Proto: 6, SvcPort: 443, App: "HTTPS", Wire: 1000, Bytes: 900, Pkts: 1, Flows: 1,
			Exporter: "10.0.2.15",
		})
		if len(rows) == 10000 {
			if err := s.AppendRows(rows); err != nil {
				t.Fatal(err)
			}
			rows = rows[:0]
		}
	}
	q := Query{From: ts.Add(-time.Hour), To: ts.Add(2 * time.Hour)}
	const total = 32
	var wg sync.WaitGroup
	errs := make([]error, total)
	sem := make(chan struct{}, 16)
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			_, errs[i] = s.TopN(q, "client", 33)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent ranking %d of %d: %v", i, total, err)
		}
	}
}
