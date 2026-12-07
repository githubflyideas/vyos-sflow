package collector

import (
	"net/netip"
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
