package collector

import (
	"net/netip"
	"testing"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/encode"
	"github.com/githubflyideas/vyos-sflow/internal/flow"
)

type recordSink struct{ recs []flow.Record }

func (s *recordSink) Submit(r []flow.Record)           { s.recs = append(s.recs, r...) }
func (s *recordSink) SubmitCounters([]flow.IfCounters) {}

// A sample declaring an impossible value — a sampling rate of zero or
// beyond the accepted limit, or a frame length of zero — is refused,
// counted against its exporter, and shown as such: the source must not
// read as healthy while its samples are being dropped. A normal small
// frame and a rate at the limit are accepted as before.
func TestInvalidSamplesRefusedAndCounted(t *testing.T) {
	agent := netip.MustParseAddr("192.0.2.1")
	at := time.Unix(1700000000, 0)
	hdr, size := encode.Frame(agent, netip.MustParseAddr("192.0.2.2"), 1234, 443, 6, 0, 100, 0x10)
	for _, tc := range []struct {
		name        string
		rate        uint32
		frameLen    uint32
		wantRecords int
		wantInvalid uint64
		wantState   string
	}{
		{"rate zero", 0, size, 0, 1, "invalid"},
		{"rate over limit", maxRate + 1, size, 0, 1, "invalid"},
		{"rate at limit", maxRate, size, 1, 0, "known"},
		{"frame length zero", 100, 0, 0, 1, "invalid"},
		{"smallest ethernet frame", 100, 64, 1, 0, "known"},
		{"normal", 100, size, 1, 0, "known"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sink := &recordSink{}
			c := New(sink)
			b := encode.SFlow(agent, 0, 1, 1000, []encode.SFlowSample{{Seq: 1, SourceID: 1, Rate: tc.rate, Pool: 100, In: 1, Out: 2, FrameLen: tc.frameLen, Header: hdr}}, nil)
			if !c.Handle(b, agent, at) {
				t.Fatal("datagram not handled")
			}
			if len(sink.recs) != tc.wantRecords {
				t.Fatalf("delivered %d records, want %d", len(sink.recs), tc.wantRecords)
			}
			src := c.Sources()
			if len(src) != 1 {
				t.Fatalf("sources: %+v", src)
			}
			if src[0].InvalidSamples != tc.wantInvalid || c.InvalidSamples.Load() != tc.wantInvalid {
				t.Fatalf("invalid samples source=%d total=%d, want %d", src[0].InvalidSamples, c.InvalidSamples.Load(), tc.wantInvalid)
			}
			if src[0].SamplingState != tc.wantState {
				t.Fatalf("sampling state %q, want %q", src[0].SamplingState, tc.wantState)
			}
		})
	}
}

// Valid and invalid samples from the same exporter: the valid ones are
// measured, the invalid ones counted, and the known rate still shows.
func TestInvalidSamplesMixedWithValid(t *testing.T) {
	agent := netip.MustParseAddr("192.0.2.1")
	at := time.Unix(1700000000, 0)
	hdr, size := encode.Frame(agent, netip.MustParseAddr("192.0.2.2"), 1234, 443, 6, 0, 100, 0x10)
	sink := &recordSink{}
	c := New(sink)
	send := func(seq uint32, rate, frameLen uint32) {
		b := encode.SFlow(agent, 0, seq, 1000, []encode.SFlowSample{{Seq: seq, SourceID: 1, Rate: rate, Pool: seq * 100, In: 1, Out: 2, FrameLen: frameLen, Header: hdr}}, nil)
		if !c.Handle(b, agent, at) {
			t.Fatalf("datagram %d not handled", seq)
		}
	}
	send(1, 100, size)
	send(2, 0, size)
	send(3, 100, 0)
	send(4, maxRate+1, size)
	send(5, 100, size)
	if len(sink.recs) != 2 {
		t.Fatalf("delivered %d records, want 2", len(sink.recs))
	}
	src := c.Sources()
	if len(src) != 1 || src[0].InvalidSamples != 3 || src[0].Sampling != "1:100" || src[0].SamplingState != "known" {
		t.Fatalf("sources: %+v", src)
	}
	if got := c.InvalidSamples.Load(); got != 3 {
		t.Fatalf("total invalid %d, want 3", got)
	}
}

// The effective rate, raised by reported drops, is held to the same
// limit as the declared rate, and a sample beyond it is refused and
// counted rather than dropped further down unshown.
func TestEffectiveRateOverLimitRefusedAndCounted(t *testing.T) {
	agent := netip.MustParseAddr("192.0.2.1")
	at := time.Unix(1700000000, 0)
	hdr, size := encode.Frame(agent, netip.MustParseAddr("192.0.2.2"), 1234, 443, 6, 0, 100, 0x10)
	sink := &recordSink{}
	c := New(sink)
	send := func(seq uint32) {
		b := encode.SFlow(agent, 0, seq, 1000, []encode.SFlowSample{{Seq: seq, SourceID: 1, Rate: maxRate, Pool: seq * 100, In: 1, Out: 2, FrameLen: size, Header: hdr}}, nil)
		if !c.Handle(b, agent, at) {
			t.Fatalf("datagram %d not handled", seq)
		}
	}
	send(1)
	// as if reported drops had raised the effective rate past the limit
	c.sf[sfKey{agent, 0, 1}].eff = 2 * maxRate
	send(2)
	if len(sink.recs) != 1 {
		t.Fatalf("delivered %d records, want 1", len(sink.recs))
	}
	if got := c.Sources()[0].InvalidSamples; got != 1 {
		t.Fatalf("invalid samples %d, want 1", got)
	}
}
