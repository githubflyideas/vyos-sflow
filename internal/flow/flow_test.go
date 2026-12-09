package flow

import "testing"

func TestUnsupportedSourceIDsAreUnknown(t *testing.T) {
	for _, s := range []Source{2, 3, 4} {
		if got := s.String(); got != "unknown" {
			t.Errorf("unsupported source %d advertised as %q", s, got)
		}
	}
	if SrcSFlow != 1 || SrcCapture != 5 {
		t.Fatal("persisted source IDs changed")
	}
}

// The names are shown in the pages and the API, and the source numbers are
// stored: neither may drift.
func TestSourceAndEncapNames(t *testing.T) {
	for s, want := range map[Source]string{SrcUnknown: "unknown", SrcSFlow: "sFlow v5", SrcCapture: "capture"} {
		if got := s.String(); got != want {
			t.Errorf("source %d is %q, want %q", s, got, want)
		}
	}
	for e, want := range map[Encap]string{EncapNone: "", EncapGRE: "GRE", EncapIPIP: "IPIP", Encap6in4: "6in4",
		EncapIP6in6: "IPv6-in-IPv6", EncapVXLAN: "VXLAN", EncapGENEVE: "GENEVE", EncapMPLS: "MPLS", Encap(200): ""} {
		if got := e.String(); got != want {
			t.Errorf("encap %d is %q, want %q", e, got, want)
		}
	}
}
