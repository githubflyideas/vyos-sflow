package sflow

import (
	"encoding/binary"
	"testing"

	"github.com/githubflyideas/vyos-sflow/internal/flow"
)

// gatewayRecord builds an extended_gateway record body with an IPv4 next
// hop: router AS, source AS, source peer AS, then the destination path.
func gatewayRecord(as, srcAS uint32, segments ...[]uint32) []byte {
	w := func(b []byte, v uint32) []byte { return binary.BigEndian.AppendUint32(b, v) }
	b := w(nil, 1)                  // next hop: IPv4
	b = append(b, 192, 0, 2, 1)     // next hop address
	b = w(w(w(b, as), srcAS), 0)    // as, src_as, src_peer_as
	b = w(b, uint32(len(segments))) // dst_as_path segment count
	for _, s := range segments {
		b = w(w(b, 2), uint32(len(s))) // AS_SEQUENCE, length
		for _, a := range s {
			b = w(b, a)
		}
	}
	return b
}

func TestGatewayDestinationAS(t *testing.T) {
	long := make([]uint32, 70) // longer than a segment was ever read
	for i := range long {
		long[i] = 64500 // prepended
	}
	long[len(long)-1] = 64501
	for _, tc := range []struct {
		name    string
		body    []byte
		wantDst uint32
	}{
		{"one segment", gatewayRecord(65000, 65100, []uint32{3356, 15169}), 15169},
		{"two segments", gatewayRecord(65000, 65100, []uint32{3356}, []uint32{174, 13335}), 13335},
		{"no path: the router's own AS", gatewayRecord(65000, 65100), 65000},
		{"a segment over 64 ASes", gatewayRecord(65000, 65100, long, []uint32{64502}), 64502},
		{"one long segment", gatewayRecord(65000, 65100, long), 64501},
	} {
		var rec flow.Record
		gatewayAS(tc.body, &rec)
		if rec.DstAS != tc.wantDst || rec.SrcAS != 65100 {
			t.Errorf("%s: dst=%d src=%d, want dst=%d src=65100", tc.name, rec.DstAS, rec.SrcAS, tc.wantDst)
		}
	}
}

// A path cut short is not read as if its last word were the destination.
func TestGatewayTruncatedPath(t *testing.T) {
	body := gatewayRecord(65000, 65100, []uint32{3356, 15169})
	var rec flow.Record
	gatewayAS(body[:len(body)-2], &rec)
	if rec.DstAS != 65000 {
		t.Errorf("dst=%d, want the router's AS 65000", rec.DstAS)
	}
	// a forged segment length must end at the record, not spin
	forged := gatewayRecord(65000, 65100, []uint32{3356})
	binary.BigEndian.PutUint32(forged[len(forged)-8:], 0xFFFFFFFF)
	gatewayAS(forged, &rec)
}
