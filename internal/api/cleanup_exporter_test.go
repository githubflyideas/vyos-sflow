package api

import (
	"context"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/collector"
	"github.com/githubflyideas/vyos-sflow/internal/encode"
	"github.com/githubflyideas/vyos-sflow/internal/pipeline"
	"github.com/githubflyideas/vyos-sflow/internal/store"
)

// Deleting one device's data clears its collector state and stored
// summaries, but neither frees the one device's place nor blocks the
// device: it can send again, and releasing the place is separate.
func TestCleanupExporterClearsStateKeepsBinding(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(store.Options{Dir: dir, Threads: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	p := pipeline.New(pipeline.Config{}, st)
	ctx, cancel := context.WithCancel(context.Background())
	go p.Run(ctx)
	c := collector.New(p)
	if err := c.LockFirst(dir); err != nil {
		t.Fatal(err)
	}
	s := &Server{Store: st, Pipe: p, Col: c}
	device := netip.MustParseAddr("192.0.2.1") // the bound UDP source
	target := netip.MustParseAddr("198.51.100.66")
	other := netip.MustParseAddr("198.51.100.1")
	now := time.Now().UTC().Truncate(time.Second)
	seq := map[netip.Addr]uint32{}
	send := func(agent netip.Addr, src string, at time.Time) {
		t.Helper()
		seq[agent]++
		h, size := encode.Frame(netip.MustParseAddr(src), netip.MustParseAddr("203.0.113.9"), 1234, 443, 6, 0, 100, 0x10)
		b := encode.SFlow(agent, 7, seq[agent], seq[agent]*1000,
			[]encode.SFlowSample{{Seq: seq[agent], SourceID: 1, Rate: 100, Pool: seq[agent] * 100, Header: h, FrameLen: size}},
			[]encode.SFlowCounter{{Seq: seq[agent], IfIndex: 1, Speed: 1_000_000_000, InOctets: uint64(seq[agent]) * 1000, InPkts: seq[agent]}})
		if !c.Handle(b, device, at) {
			t.Fatal("valid datagram rejected")
		}
	}
	for i := 0; i < 3; i++ {
		send(target, "10.0.0.66", now.Add(-time.Minute))
		send(other, "10.0.0.1", now.Add(-time.Minute))
	}
	if got := c.StreamStatus(); !got.Configured || got.Agent != device.String() {
		t.Fatalf("binding before purge: %+v", got)
	}
	if len(c.Sources()) != 2 {
		t.Fatalf("sources before purge: %+v", c.Sources())
	}

	req := httptest.NewRequest("POST", "/api/cleanup/exporter", strings.NewReader(`{"exporter":"198.51.100.66","confirm":true}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.postPurgeExporter(w, req)
	if w.Code != 200 {
		t.Fatalf("purge exporter: %d %s", w.Code, w.Body)
	}
	// Queued records of the other device still land; the target's do not.
	waitRows := func(exporter string, want int) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			var n int
			if err := st.DB.QueryRow(`SELECT count(*) FROM hot WHERE exporter = ?`, exporter).Scan(&n); err != nil {
				t.Fatal(err)
			}
			if n == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("rows for %s = %d, want %d", exporter, n, want)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	waitRows(other.String(), 3)
	waitRows(target.String(), 0)

	sources := c.Sources()
	if len(sources) != 1 || sources[0].Exporter != other.String() {
		t.Fatalf("sources after purge: %+v, want only the other device", sources)
	}
	for _, ic := range c.IfaceChecks(now) {
		if ic.Exporter == target.String() {
			t.Fatalf("interface state survives purge: %+v", ic)
		}
	}
	if got := c.StreamStatus(); !got.Configured || got.Agent != device.String() {
		t.Fatalf("purge freed the device's place: %+v", got)
	}
	var targetRows, otherRows int
	if err := st.DB.QueryRow(`SELECT count(*) FILTER (WHERE exporter = ?), count(*) FILTER (WHERE exporter = ?) FROM hot`, target.String(), other.String()).Scan(&targetRows, &otherRows); err != nil {
		t.Fatal(err)
	}
	if targetRows != 0 || otherRows != 3 {
		t.Fatalf("stored rows target=%d other=%d, want 0/3", targetRows, otherRows)
	}
	var targetSummary int
	if err := st.DB.QueryRow(`SELECT count(*) FROM r_ts WHERE exporter = ?`, target.String()).Scan(&targetSummary); err != nil || targetSummary != 0 {
		t.Fatalf("target summary rows %d %v, want 0", targetSummary, err)
	}

	// The device is not blocked: new data after the deletion is stored
	// and its diagnostics start again from there.
	send(target, "10.0.0.66", now)
	waitRows(target.String(), 1)
	sources = c.Sources()
	found := false
	for _, si := range sources {
		if si.Exporter == target.String() {
			found = true
			if si.Records != 1 {
				t.Fatalf("target diagnostics after resending: %+v, want 1 record", si)
			}
		}
	}
	if !found {
		t.Fatalf("target does not reappear after resending: %+v", sources)
	}
	if err := st.DB.QueryRow(`SELECT count(*) FROM hot WHERE exporter = ?`, target.String()).Scan(&targetRows); err != nil || targetRows != 1 {
		t.Fatalf("target rows after resending %d %v, want 1", targetRows, err)
	}

	// Releasing the place is the separate operation and keeps the data.
	req = httptest.NewRequest("POST", "/api/cleanup/device", strings.NewReader(`{"confirm":true}`))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	s.postReleaseDevice(w, req)
	if w.Code != 200 {
		t.Fatalf("release device: %d %s", w.Code, w.Body)
	}
	if got := c.StreamStatus(); got.Configured {
		t.Fatalf("release did not free the place: %+v", got)
	}
	if err := st.DB.QueryRow(`SELECT count(*) FROM hot WHERE exporter = ?`, target.String()).Scan(&targetRows); err != nil || targetRows != 1 {
		t.Fatalf("release deleted stored data: %d rows %v", targetRows, err)
	}
	cancel()
	<-p.Done()
}
