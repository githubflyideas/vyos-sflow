package collector

import (
	"context"
	"encoding/hex"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/encode"
)

func streamPacket(agent string, sub, source uint32) []byte {
	a := netip.MustParseAddr(agent)
	hdr, size := encode.Frame(netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("10.0.0.2"), uint16(source), 443, 6, 0, 100, 0x10)
	return encode.SFlow(a, sub, source, 1000, []encode.SFlowSample{{Seq: source, SourceID: source, Rate: 100, Pool: 100, Header: hdr, FrameLen: size}}, nil)
}

var (
	devA = netip.MustParseAddr("192.0.2.1")
	devB = netip.MustParseAddr("198.51.100.2")
)

// The first device to send sFlow is the only one taken; another device's
// datagrams are dropped before they are decoded, counted, and leave no
// trace in the device list.
func TestFirstDeviceIsTheOnlyOne(t *testing.T) {
	sink := &countSink{}
	c := New(sink)
	if err := c.LockFirst(""); err != nil {
		t.Fatal(err)
	}
	if st := c.StreamStatus(); !st.Enforced || st.Configured {
		t.Fatalf("before any device: %+v", st)
	}
	now := time.Now()
	if !c.Handle(streamPacket("10.9.9.9", 0, 1), devA, now) || sink.records != 1 {
		t.Fatal("first device refused")
	}
	// another device, whatever agent address it puts in its datagrams
	for _, agent := range []string{"10.9.9.9", "198.51.100.2"} {
		if !c.Handle(streamPacket(agent, 0, 2), devB, now) {
			t.Fatal("a refused datagram is reported as undecoded")
		}
	}
	if !c.Handle(encode.SFlow(devB, 0, 3, 1000, nil, []encode.SFlowCounter{{IfIndex: 1}}), devB, now) {
		t.Fatal("refused counters reported as undecoded")
	}
	if sink.records != 1 || sink.counters != 0 || len(c.Sources()) != 1 {
		t.Fatalf("other device counted: records %d counters %d sources %+v", sink.records, sink.counters, c.Sources())
	}
	if !c.Handle(streamPacket("10.9.9.9", 0, 4), devA, now) || sink.records != 2 {
		t.Fatal("the device is refused after another one tried")
	}
	st := c.StreamStatus()
	if !st.Enforced || !st.Configured || st.Agent != devA.String() || st.SourceAddress != devA.String() || st.Rejected != 3 {
		t.Fatalf("status %+v", st)
	}
	// The accepted identity is the UDP source; the source list names the
	// different agent address carried in the sFlow header.
	if srcs := c.Sources(); len(srcs) != 1 || srcs[0].Exporter != "10.9.9.9" || srcs[0].AgentAddress != "10.9.9.9" {
		t.Fatalf("sources %+v", srcs)
	}
}

// Only sFlow takes the place: a stray packet of something else, or a
// broken datagram, arriving first does not lock out the real device.
func TestOnlySFlowTakesThePlace(t *testing.T) {
	c := New(&countSink{})
	c.LockFirst("")
	now := time.Now()
	for _, raw := range nonSFlowFixtures {
		b, _ := hex.DecodeString(raw)
		c.Handle(b, devB, now)
	}
	good := streamPacket("192.0.2.1", 0, 1)
	c.Handle(good[:len(good)-1], devB, now)
	if c.StreamStatus().Configured {
		t.Fatalf("taken by a datagram that is not sFlow: %+v", c.StreamStatus())
	}
	if !c.Handle(good, devA, now) || c.StreamStatus().Agent != devA.String() {
		t.Fatalf("real device not taken: %+v", c.StreamStatus())
	}
}

// The device is kept in the data directory: after a restart another device
// still cannot take its place. Release frees it for the next one.
func TestDeviceSurvivesRestartUntilReleased(t *testing.T) {
	dir := t.TempDir()
	start := func() (*Collector, *countSink) {
		sink := &countSink{}
		c := New(sink)
		if err := c.LockFirst(dir); err != nil {
			t.Fatal(err)
		}
		return c, sink
	}
	now := time.Now()
	c, _ := start()
	c.Handle(streamPacket("192.0.2.1", 0, 1), netip.MustParseAddr("::ffff:192.0.2.1").Unmap(), now)
	if b, err := os.ReadFile(filepath.Join(dir, LockFile)); err != nil || strings.SplitN(string(b), "\n", 2)[0] != devA.String() {
		t.Fatalf("not kept: %q %v", b, err)
	}
	c, sink := start() // restart
	if st := c.StreamStatus(); st.Agent != devA.String() {
		t.Fatalf("after restart: %+v", st)
	}
	c.Handle(streamPacket("198.51.100.2", 0, 1), devB, now)
	if sink.records != 0 {
		t.Fatal("another device took the place at restart")
	}
	was, err := c.Release()
	if err != nil || was != devA {
		t.Fatalf("release: %v %v", was, err)
	}
	if _, err := os.Stat(filepath.Join(dir, LockFile)); !os.IsNotExist(err) {
		t.Fatalf("file left: %v", err)
	}
	c.Handle(streamPacket("198.51.100.2", 0, 2), devB, now)
	if sink.records != 1 || c.StreamStatus().Agent != devB.String() {
		t.Fatalf("next device not taken: %+v", c.StreamStatus())
	}
	c, _ = start()
	if c.StreamStatus().Agent != devB.String() {
		t.Fatal("new device not kept")
	}
}

func TestBrokenDeviceFile(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, LockFile), []byte("not-an-address\n"), 0600)
	if err := New(nil).LockFirst(dir); err == nil || !strings.Contains(err.Error(), "delete the file") {
		t.Fatalf("broken file: %v", err)
	}
	os.WriteFile(filepath.Join(dir, LockFile), []byte("\n"), 0600)
	c := New(nil)
	if err := c.LockFirst(dir); err != nil || c.StreamStatus().Configured {
		t.Fatalf("empty file: %v %+v", err, c.StreamStatus())
	}
}

// One device is one address, not one socket: its datagrams may come from
// several source ports (a restart of its agent, or one per sampler).
func TestDeviceIsAnAddressNotAPort(t *testing.T) {
	sink := &countSink{}
	c := New(sink)
	c.LockFirst("")
	l, err := c.Listen("127.0.0.1:0", "sflow")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); c.Serve(ctx, l) }()
	defer func() { cancel(); <-done }()
	for _, source := range []uint32{1, 2} {
		conn, err := net.Dial("udp", l.LocalAddr())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if _, err = conn.Write(streamPacket("192.0.2.1", 0, source)); err != nil {
			t.Fatal(err)
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if ss := c.Sources(); len(ss) == 1 && ss[0].Records == 2 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
	if sink.records != 2 || c.RejectedStreams.Load() != 0 || c.StreamStatus().Agent != "127.0.0.1" {
		t.Fatalf("records %d rejected %d status %+v", sink.records, c.RejectedStreams.Load(), c.StreamStatus())
	}
}

// A blocked address never becomes the device: it is dropped before the
// rule is asked.
func TestBlockedAddressDoesNotTakeThePlace(t *testing.T) {
	c := New(&countSink{})
	c.LockFirst("")
	b, _ := NewBlocklist("")
	if err := b.Add(netip.MustParseAddr("127.0.0.1"), "", time.Now()); err != nil {
		t.Fatal(err)
	}
	c.Block = b
	l, err := c.Listen("127.0.0.1:0", "sflow")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); c.Serve(ctx, l) }()
	conn, err := net.Dial("udp", l.LocalAddr())
	if err != nil {
		t.Fatal(err)
	}
	conn.Write(streamPacket("192.0.2.1", 0, 1))
	conn.Close()
	deadline := time.Now().Add(3 * time.Second)
	for l.Dropped.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
	if l.Dropped.Load() != 1 || c.StreamStatus().Configured {
		t.Fatalf("dropped %d status %+v", l.Dropped.Load(), c.StreamStatus())
	}
}

// When the blocklist holds the accepted device, nothing can arrive: the
// status says so, instead of leaving an empty page to be explained.
func TestStatusSaysTheDeviceIsBlocked(t *testing.T) {
	c := New(&countSink{})
	c.LockFirst("")
	b, _ := NewBlocklist("")
	c.Block = b
	c.Handle(streamPacket("192.0.2.1", 0, 1), devA, time.Now())
	if c.StreamStatus().Blocked {
		t.Fatal("blocked before anything is on the list")
	}
	if err := b.Add(devA, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if st := c.StreamStatus(); !st.Blocked || st.Agent != devA.String() {
		t.Fatalf("status %+v", st)
	}
	for i := 0; i < 3; i++ {
		c.StreamStatus() // asking is not a drop
	}
	if n := b.List()[0].Dropped; n != 0 {
		t.Fatalf("status counted %d drops", n)
	}
	b.Remove(devA)
	if c.StreamStatus().Blocked {
		t.Fatal("still blocked after removal")
	}
}

// A bound device that goes silent while another device is turned away
// is warned about, with the silence length and the turned-away count;
// an active device, and a silent one nobody is trying to replace, are
// not. The place is never freed on its own.
func TestSilentDeviceWarns(t *testing.T) {
	c := New(&countSink{})
	c.LockFirst("")
	now := time.Now()
	c.Handle(streamPacket("192.0.2.1", 0, 1), devA, now)
	if st := c.StreamStatus(); st.Silent || st.LastSeenMs == 0 {
		t.Fatalf("active device: %+v", st)
	}
	// another device tries, but the bound one was just heard: no warning
	c.Handle(streamPacket("198.51.100.2", 0, 1), devB, now)
	if st := c.StreamStatus(); st.Silent || st.RejectedSinceSilence != 1 {
		t.Fatalf("just heard: %+v", st)
	}
	// the bound device sends again, then goes silent for two hours
	// while the other keeps trying
	c.Handle(streamPacket("192.0.2.1", 0, 2), devA, now)
	c.mu.Lock()
	c.lockedSeen = now.Add(-2 * time.Hour)
	c.mu.Unlock()
	for i := 0; i < 3; i++ {
		c.Handle(streamPacket("198.51.100.2", 0, uint32(2+i)), devB, now)
	}
	st := c.StreamStatus()
	if !st.Silent || st.RejectedSinceSilence != 3 || st.SilentSeconds < 2*3600 || st.Agent != devA.String() {
		t.Fatalf("silent device: %+v", st)
	}
	// the bound device returning clears the warning and the count
	c.Handle(streamPacket("192.0.2.1", 0, 3), devA, time.Now())
	if st := c.StreamStatus(); st.Silent || st.RejectedSinceSilence != 0 {
		t.Fatalf("device back: %+v", st)
	}
}

// Silence with nobody turned away is not warned about: a quiet router
// is not a replaced one.
func TestQuietDeviceDoesNotWarn(t *testing.T) {
	c := New(&countSink{})
	c.LockFirst("")
	now := time.Now()
	c.Handle(streamPacket("192.0.2.1", 0, 1), devA, now.Add(-3*time.Hour))
	if st := c.StreamStatus(); st.Silent || st.SilentSeconds < 3*3600 {
		t.Fatalf("quiet device: %+v", st)
	}
}

// The silence and the rejected count survive a restart, so replacing
// the router and restarting the service does not reset the warning.
func TestSilenceSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	c := New(&countSink{})
	if err := c.LockFirst(dir); err != nil {
		t.Fatal(err)
	}
	c.Handle(streamPacket("192.0.2.1", 0, 1), devA, now.Add(-2*time.Hour))
	for i := 0; i < 5; i++ {
		c.Handle(streamPacket("198.51.100.2", 0, uint32(1+i)), devB, now)
	}
	c.Tick(now) // persists the silence state
	c2 := New(&countSink{})
	if err := c2.LockFirst(dir); err != nil {
		t.Fatal(err)
	}
	st := c2.StreamStatus()
	if !st.Silent || st.Rejected != 5 || st.RejectedSinceSilence != 5 || st.Agent != devA.String() {
		t.Fatalf("after restart: %+v", st)
	}
	// releasing clears the warning state for the next device
	if _, err := c2.Release(); err != nil {
		t.Fatal(err)
	}
	c2.Handle(streamPacket("198.51.100.2", 0, 9), devB, time.Now())
	if st := c2.StreamStatus(); st.Silent || st.Agent != devB.String() {
		t.Fatalf("next device: %+v", st)
	}
}

// The device may be an IPv6 address. It is kept and read back in text
// form, another IPv6 address is refused, and an IPv4-mapped form of an
// IPv4 device is the same device.
func TestIPv6DeviceIdentity(t *testing.T) {
	dir := t.TempDir()
	v6a, v6b := netip.MustParseAddr("2001:db8::1"), netip.MustParseAddr("2001:db8::2")
	now := time.Now()
	sink := &countSink{}
	c := New(sink)
	if err := c.LockFirst(dir); err != nil {
		t.Fatal(err)
	}
	if !c.Handle(streamPacket("192.0.2.9", 0, 1), v6a, now) || sink.records != 1 {
		t.Fatal("first IPv6 device refused")
	}
	c.Handle(streamPacket("192.0.2.9", 0, 2), v6b, now)
	if sink.records != 1 || c.StreamStatus().Rejected != 1 {
		t.Fatalf("second IPv6 device counted: records %d %+v", sink.records, c.StreamStatus())
	}
	if b, _ := os.ReadFile(filepath.Join(dir, LockFile)); strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0]) != "2001:db8::1" {
		t.Fatalf("kept as %q", b)
	}
	sink = &countSink{}
	c = New(sink)
	if err := c.LockFirst(dir); err != nil || c.StreamStatus().Agent != "2001:db8::1" {
		t.Fatalf("after restart: %v %+v", err, c.StreamStatus())
	}
	c.Handle(streamPacket("192.0.2.9", 0, 3), v6a, now)
	if sink.records != 1 {
		t.Fatal("the IPv6 device is refused after a restart")
	}
	// an IPv4 device seen through a dual-stack socket as ::ffff:a.b.c.d
	c = New(&countSink{})
	c.LockFirst("")
	c.Handle(streamPacket("10.9.9.9", 0, 1), netip.MustParseAddr("::ffff:192.0.2.1").Unmap(), now)
	if c.StreamStatus().Agent != "192.0.2.1" {
		t.Fatalf("mapped address kept as %q", c.StreamStatus().Agent)
	}
}
