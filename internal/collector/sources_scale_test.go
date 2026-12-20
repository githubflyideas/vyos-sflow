package collector

import (
	"net/netip"
	"sort"
	"testing"
	"time"
)

// A full table (10,000 agents, 65,536 sampling states) must be listed in
// well under a second: the page asks for it every few seconds while the
// collector's lock is held, so a slow listing stops the receive path.
func TestSourcesFullTableIsQuick(t *testing.T) {
	c := New(&countSink{})
	base := netip.MustParseAddr("10.0.0.0").As4()
	addr := func(i int) netip.Addr {
		return netip.AddrFrom4([4]byte{base[0], byte(i >> 16), byte(i >> 8), byte(i)})
	}
	for i := 0; i < maxAgents; i++ {
		c.sfAgents[addr(i)] = &sfAgent{addr: addr(i), lastSeen: time.Now()}
	}
	for i := 0; i < maxSources; i++ {
		a := addr(i % maxAgents)
		c.sf[sfKey{agent: a, source: uint64(i)}] = &sfState{rate: 100 + uint32(i%3), drops: 1, eff: 2}
	}
	start := time.Now()
	out := c.Sources()
	if d := time.Since(start); d > time.Second {
		t.Fatalf("listing %d agents took %v", len(out), d)
	}
	if len(out) != maxAgents {
		t.Fatalf("%d agents listed", len(out))
	}
	// agent 0 owns states 0, 10000, 20000, ... : 7 of them (0..60000)
	for _, s := range out {
		if s.Exporter == addr(0).String() {
			if s.LostRecords != 7 || s.Effective != 2 {
				t.Fatalf("agent 0: lost %d effective %v", s.LostRecords, s.Effective)
			}
			return
		}
	}
	t.Fatal("agent 0 missing")
}

// Listing the sources must not hold the collector lock while it works:
// the receive path waits on that lock for every datagram, and the listing
// runs every few seconds. With a full table the wait used to be as long
// as the whole listing; now the tables are copied under the lock and the
// arithmetic happens after it is released.
func TestSourcesListingDoesNotStallTheReceivePath(t *testing.T) {
	c := New(&countSink{})
	base := netip.MustParseAddr("10.0.0.0").As4()
	addr := func(i int) netip.Addr {
		return netip.AddrFrom4([4]byte{base[0], byte(i >> 16), byte(i >> 8), byte(i)})
	}
	for i := 0; i < maxAgents; i++ {
		c.sfAgents[addr(i)] = &sfAgent{addr: addr(i), lastSeen: time.Now(), datagrams: 100, samples: 700, lastSeq: map[uint32]uint32{}}
	}
	for i := 0; i < maxSources; i++ {
		a := addr(i % maxAgents)
		c.sf[sfKey{agent: a, source: uint64(i)}] = &sfState{rate: 100 + uint32(i%3), drops: 1, eff: 2}
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				c.Sources()
				c.IfaceChecks(time.Now())
			}
		}
	}()
	// Datagrams keep arriving while the listing runs: they must be
	// handled, and the lock they need must not be held for the listing.
	pkt := streamPacket("10.0.0.1", 0, 1)
	waits := make([]time.Duration, 0, 200)
	for i := 0; i < 200; i++ {
		start := time.Now()
		c.mu.Lock()
		waits = append(waits, time.Since(start))
		c.mu.Unlock()
		c.Handle(pkt, devA, time.Now())
		time.Sleep(time.Millisecond)
	}
	close(stop)
	<-done
	sort.Slice(waits, func(i, j int) bool { return waits[i] < waits[j] })
	if p95 := waits[len(waits)*95/100]; p95 > 50*time.Millisecond {
		t.Fatalf("receive lock wait p95 %v while listing a full table", p95)
	}
}
