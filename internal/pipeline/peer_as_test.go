package pipeline

import (
	"net/netip"
	"testing"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/flow"
	"github.com/githubflyideas/vyos-sflow/internal/store"
)

// The peer AS is the AS of the external end, whichever way the flow ran;
// internal flows and flows without an AS have none. The ranking reads the
// same from the flows and from the hourly summary.
func TestTopNByPeerAS(t *testing.T) {
	p, st := setup(t)
	hour := time.Now().UTC().Truncate(time.Hour)
	ts := hour.Add(-3*time.Hour + 5*time.Minute)
	in, out := netip.MustParseAddr("10.1.1.1"), netip.MustParseAddr("10.1.1.2")
	ext1, ext2 := netip.MustParseAddr("198.51.100.9"), netip.MustParseAddr("203.0.113.5")
	exp := netip.MustParseAddr("10.0.0.1")
	rec := func(src, dst netip.Addr, sport, dport uint16, srcAS, dstAS uint32, bytes uint64) flow.Record {
		return flow.Record{Start: ts, End: ts.Add(30 * time.Second), Src: src, Dst: dst, SrcPort: sport, DstPort: dport,
			Proto: 6, Bytes: bytes, Packets: 1, Mult: 1, SamplingKnown: true, Exporter: exp, Source: flow.SrcSFlow,
			SrcAS: srcAS, DstAS: dstAS}
	}
	p.Ingest([]flow.Record{
		// outbound: the server's AS is the destination's
		rec(in, ext1, 50000, 443, 64500, 15169, 1000),
		// inbound: the client's AS is the source's
		rec(ext2, in, 50001, 22, 13335, 64500, 2000),
		// the reply direction of the first flow's kind: external source is the server
		rec(ext1, out, 443, 50002, 15169, 64500, 4000),
		// internal to internal, and an external peer the router gave no AS for
		rec(in, out, 50003, 445, 64500, 64500, 8000),
		rec(in, ext2, 50004, 80, 64500, 0, 16000),
	})
	p.FlushRows()
	p.FlushRollups()
	want := map[string]uint64{"15169": 5000, "13335": 2000}
	for name, q := range map[string]store.Query{
		"flows":   {From: hour.Add(-4 * time.Hour), To: hour.Add(-2 * time.Hour)},
		"summary": {From: hour.Add(-8 * time.Hour), To: hour},
	} {
		top, err := st.TopN(q, "as", 66)
		if err != nil {
			t.Fatal(name, err)
		}
		got := map[string]uint64{}
		for _, r := range top {
			got[r.Key] = r.Bytes
		}
		if len(got) != len(want) {
			t.Fatalf("%s: %+v", name, top)
		}
		for k, v := range want {
			if got[k] != v {
				t.Fatalf("%s: AS%s %d, want %d (%+v)", name, k, got[k], v, top)
			}
		}
	}
}
