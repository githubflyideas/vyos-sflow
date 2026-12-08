package sflow

import (
	"encoding/binary"
	"net/netip"
	"testing"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/encode"
)

// An extended_gateway record (1003) is skipped by its declared length like
// any record the analyzer does not use: the sample still decodes from its
// packet header. Typical exporters send no AS data, so no AS ranking is
// built from it.
func TestExtendedGatewayRecordSkipped(t *testing.T) {
	w := func(b []byte, v uint32) []byte { return binary.BigEndian.AppendUint32(b, v) }
	hdr, flen := encode.Frame(netip.MustParseAddr("10.10.3.27"), netip.MustParseAddr("203.0.113.66"), 50522, 443, 6, 0, 1400, 0x10)
	raw := w(w(w(w(nil, 1), flen), 4), uint32(len(hdr))) // ethernet, frame len, FCS stripped, header len
	raw = append(raw, hdr...)
	for len(raw)%4 != 0 {
		raw = append(raw, 0)
	}
	gw := w(nil, 1)               // next hop: IPv4
	gw = append(gw, 192, 0, 2, 1) // next hop address
	gw = w(w(w(gw, 65000), 65100), 0)
	gw = w(gw, 1)       // one AS path segment
	gw = w(w(gw, 2), 2) // AS_SEQUENCE, two ASes
	gw = w(w(gw, 3356), 15169)
	sample := w(w(w(w(w(nil, 5), 3), 1000), 400000), 0) // seq, source, rate, pool, drops
	sample = w(w(sample, 3), 9)                         // in, out
	sample = w(sample, 2)                               // two records
	sample = w(w(sample, 1), uint32(len(raw)))          // raw packet header
	sample = append(sample, raw...)
	sample = w(w(sample, 1003), uint32(len(gw))) // extended_gateway
	sample = append(sample, gw...)
	pkt := w(w(nil, 5), 1) // version, agent address type IPv4
	pkt = append(pkt, 10, 0, 0, 2)
	pkt = w(w(w(w(pkt, 0), 1), 1000), 1) // sub-agent, seq, uptime, one sample
	pkt = w(w(pkt, 1), uint32(len(sample)))
	pkt = append(pkt, sample...)
	d, err := Decode(pkt, time.Unix(1700000000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Flows) != 1 || !d.Flows[0].Decoded || d.Flows[0].Record.DstPort != 443 {
		t.Fatalf("got %+v", d.Flows)
	}
}
