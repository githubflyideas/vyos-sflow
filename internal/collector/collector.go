// Package collector receives only sFlow v5 over UDP and hands records to the pipeline.
package collector

import (
	"context"
	"encoding/binary"
	"fmt"
	"log"
	"net"
	"net/netip"
	"runtime/debug"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/decode/sflow"
	"github.com/githubflyideas/vyos-sflow/internal/flow"
)

// Sink receives decoded data.
type Sink interface {
	Submit([]flow.Record)
	SubmitCounters([]flow.IfCounters)
}

// Listener is one UDP socket.
type Listener struct {
	Addr      string
	Proto     string // the protocol the port is meant for; informational
	conn      *net.UDPConn
	RcvBuf    int // bytes the OS granted
	Packets   atomic.Uint64
	Bytes     atomic.Uint64
	Undecoded atomic.Uint64
	Dropped   atomic.Uint64 // datagrams from a blocked source
	Panics    atomic.Uint64 // datagrams whose decode panicked
	LastErr   atomic.Value
}

// Collector owns listeners and decoder state.
type Collector struct {
	sink Sink
	ifc  map[ifKey]*ifState // per interface: device counters against samples
	// the one device sFlow is taken from (see stream.go), guarded by mu
	lockOn   bool
	locked   netip.Addr
	lockPath string
	lockErr  string
	// when the bound device last sent, and the rejected count at that
	// moment, so silence and what was turned away during it can be shown
	lockedSeen   time.Time
	rejectedBase uint64
	lockStarted  time.Time // when LockFirst ran; the floor for unknown silence
	lockSaved    time.Time // when the lock file was last written
	savedSeen    time.Time // the state that write carried
	savedTotal   uint64
	// RejectedStreams counts datagrams dropped for coming from another device
	RejectedStreams atomic.Uint64

	mu       sync.Mutex
	sf       map[sfKey]*sfState
	sfAgents map[netip.Addr]*sfAgent
	// purging counts in-progress deletions per exporter (agent address):
	// its datagrams are discarded without recreating state until the
	// deletion finishes. The one-device binding is separate and is
	// never touched by a deletion.
	purging   map[netip.Addr]int
	Listeners []*Listener
	Skewed    atomic.Uint64
	// InvalidSamples counts flow samples refused for declaring a value
	// no real packet carries: a sampling rate of zero or beyond the
	// accepted limit, or an impossible frame length. They are counted
	// per exporter as well and shown on the sources page, so a device
	// sending them never reads as healthy while its samples are dropped.
	InvalidSamples atomic.Uint64
	// StateLimited counts refused new agents/subagents (datagrams) and new
	// sources (samples) at the hard caps. Existing identities keep working.
	StateLimited atomic.Uint64
	// Block drops datagrams from the sources in it, before anything is
	// decoded. Nil means nothing is blocked.
	Block *Blocklist
	// Live marks records with implausible timestamps for correction.
	Live bool
}

type sfKey struct {
	agent    netip.Addr
	subAgent uint32
	source   uint64
}

type sfState struct {
	lastPool, lastSeq, lastDrops uint32
	init                         bool
	winDrops, winRecv            float64
	winDg, winDgLost             uint64 // the agent's datagram counts when the window began
	evalAt                       time.Time
	eff                          float64
	rate                         uint32
	drops                        uint64
}

type sfAgent struct {
	addr      netip.Addr
	datagrams uint64
	samples   uint64
	counters  uint64
	lostDgram uint64
	lastSeq   map[uint32]uint32
	lastSeen  time.Time
	firstSeen time.Time // the agent's first datagram
	decodeErr uint64
	invalid   uint64 // samples refused for impossible declared values
}

func New(sink Sink) *Collector {
	return &Collector{sink: sink, sf: map[sfKey]*sfState{}, sfAgents: map[netip.Addr]*sfAgent{}, purging: map[netip.Addr]int{}, Live: true}
}

// Listen opens a UDP socket; proto is only a label.
func (c *Collector) Listen(addr, proto string) (*Listener, error) {
	ua, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp", ua)
	if err != nil {
		return nil, fmt.Errorf("listen %s (%s): %w", addr, proto, err)
	}
	want := 16 << 20
	conn.SetReadBuffer(want)
	if readBufSize(conn) < want {
		forceReadBuf(conn, want)
	}
	l := &Listener{Addr: addr, Proto: proto, conn: conn}
	l.RcvBuf = readBufSize(conn)
	if l.RcvBuf > 0 && l.RcvBuf < 4<<20 {
		log.Printf("collector: %s receive buffer is only %d KB; bursts may be lost (raise net.core.rmem_max on Linux)", addr, l.RcvBuf/1024)
	}
	c.mu.Lock()
	c.Listeners = append(c.Listeners, l)
	c.mu.Unlock()
	return l, nil
}

// LocalAddr is the bound address (useful when the port was 0).
func (l *Listener) LocalAddr() string { return l.conn.LocalAddr().String() }

// Serve reads from l until ctx ends.
func (c *Collector) Serve(ctx context.Context, l *Listener) {
	go func() { <-ctx.Done(); l.conn.Close() }()
	buf := make([]byte, 65535)
	for {
		n, from, err := l.conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			l.LastErr.Store(err.Error())
			time.Sleep(10 * time.Millisecond)
			continue
		}
		l.Packets.Add(1)
		l.Bytes.Add(uint64(n))
		// Blocked senders are dropped here, before the decoder: nothing
		// is parsed, nothing is stored, nothing reaches the rules. The
		// packet is still counted above, because it did arrive on the
		// socket and a listener that under-reports what reached it is
		// harder to diagnose than one that reports a drop.
		if c.Block != nil && c.Block.Has(from.Addr().Unmap()) {
			l.Dropped.Add(1)
			continue
		}
		if !c.handleSafely(l, buf[:n], from.Addr().Unmap(), time.Now()) {
			l.Undecoded.Add(1)
		}
	}
}

// handleSafely keeps one datagram from taking the process down with it.
// A panic in a decoder is a bug and the log says so, with a stack; but
// anyone who can reach the port can send the packet that triggers it, and
// an analyser that dies on a packet it cannot parse is worse than one that
// counts it and reads the next. The datagram is counted as undecoded too,
// because it was.
func (c *Collector) handleSafely(l *Listener, b []byte, from netip.Addr, now time.Time) (ok bool) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		ok = false
		l.Panics.Add(1)
		l.LastErr.Store(fmt.Sprintf("panic decoding %d bytes from %s: %v", len(b), from, r))
		log.Printf("collector: panic decoding %d bytes from %s: %v\n%s", len(b), from, r, debug.Stack())
	}()
	return c.Handle(b, from, now)
}

// Handle decodes one datagram. It reports whether it was understood.
func (c *Collector) Handle(b []byte, from netip.Addr, now time.Time) bool {
	if len(b) < 4 {
		return false
	}
	if binary.BigEndian.Uint32(b) == 5 {
		return c.handleSFlow(b, from, now)
	}
	return false
}

// Tick expires idle sFlow state and persists blocklist counters; call periodically.
// maxAgents caps tracked sFlow agents; agentIdle is how long a silent
// agent is remembered.
const (
	maxAgents    = 10000
	maxSources   = 65536 // global (agent, subagent, source) sampling states
	maxSubAgents = 64    // per agent; bounded even for counter-only datagrams
	agentIdle    = 24 * time.Hour
	// maxRate is the largest declared sampling rate accepted, 1 in
	// 16.7 million: the same limit the pipeline applies to the
	// multiplier, enforced here so the refusal is counted against the
	// exporter that sent it.
	maxRate = 1 << 24
)

func (c *Collector) Tick(now time.Time) {
	c.mu.Lock()
	for k, st := range c.ifc {
		if now.Sub(st.cur.t) > time.Hour {
			delete(c.ifc, k)
		}
	}
	for a, ag := range c.sfAgents {
		if now.Sub(ag.lastSeen) > agentIdle {
			delete(c.sfAgents, a)
		}
	}
	for k := range c.sf {
		if c.sfAgents[k.agent] == nil {
			delete(c.sf, k)
		}
	}
	c.saveLock(now, false)
	c.mu.Unlock()
	// The drop counts of blocked sources live in memory on the receive
	// path; this is where they reach the file.
	if c.Block != nil {
		if err := c.Block.Flush(); err != nil {
			log.Printf("collector: blocklist: %v", err)
		}
	}

}

func (c *Collector) handleSFlow(b []byte, from netip.Addr, now time.Time) bool {
	// another device's datagram is dropped before it is decoded; it is
	// reported as refused, not as undecoded
	c.mu.Lock()
	ok := c.admit(from)
	c.mu.Unlock()
	if !ok {
		return true
	}
	d, err := sflow.Decode(b, now)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.admit(from) { // another device took the place while this decoded
		return true
	}
	if err == nil && d != nil {
		c.take(from, now) // the first sFlow datagram decides the device
	}
	if c.lockOn && from == c.locked {
		// the bound device is alive; rejections before this moment are
		// not part of any silence that follows
		c.lockedSeen = now
		c.rejectedBase = c.RejectedStreams.Load()
	}
	agentAddr := from
	if d != nil && d.Agent.IsValid() {
		agentAddr = d.Agent.Unmap()
	}
	if c.purging[agentAddr] > 0 {
		return true // being deleted: discard without recreating state
	}
	ag := c.sfAgents[agentAddr]
	if ag == nil {
		if len(c.sfAgents) >= maxAgents {
			c.StateLimited.Add(1)
			return false // too many agents (spoofed sources?); counted as undecoded
		}
		ag = &sfAgent{addr: agentAddr, lastSeq: map[uint32]uint32{}}
		c.sfAgents[agentAddr] = ag
	}
	ag.lastSeen = now
	if ag.firstSeen.IsZero() {
		ag.firstSeen = now
	}
	if d == nil {
		ag.decodeErr++
		return false
	}
	if err != nil {
		ag.decodeErr++
		return false // never publish the valid prefix of a malformed datagram
	}
	if _, ok := ag.lastSeq[d.SubAgent]; !ok && len(ag.lastSeq) >= maxSubAgents {
		c.StateLimited.Add(1)
		return false
	}
	ag.datagrams++
	if last, ok := ag.lastSeq[d.SubAgent]; ok {
		if gap := d.Seq - last - 1; gap > 0 && gap < 1<<20 {
			ag.lostDgram += uint64(gap)
		}
	}
	ag.lastSeq[d.SubAgent] = d.Seq

	recs := make([]flow.Record, 0, len(d.Flows))
	for i := range d.Flows {
		s := &d.Flows[i]
		ag.samples++
		// A sample declaring a sampling rate of zero carries no
		// measurement — 1-in-0 is not a rate — and neither does one
		// declaring a rate beyond the accepted limit or an impossible
		// frame length. Such samples are refused and counted, never
		// measured at face value, and they must not touch the tracked
		// rate state either. The count is shown per exporter, so the
		// refusal is visible instead of reading as a healthy source.
		if s.Rate == 0 || s.Rate > maxRate || s.Invalid {
			ag.invalid++
			c.InvalidSamples.Add(1)
			continue
		}
		st := c.sf[sfKey{agentAddr, d.SubAgent, s.SourceID}]
		if st == nil {
			if len(c.sf) >= maxSources {
				c.StateLimited.Add(1)
				continue
			}
			st = &sfState{evalAt: now}
			c.sf[sfKey{agentAddr, d.SubAgent, s.SourceID}] = st
		}
		if !st.update(s, now, ag) || !s.Decoded {
			continue
		}
		r := s.Record
		r.Exporter = agentAddr
		if st.eff > 0 {
			r.Mult = st.eff
		}
		// The effective rate, raised by the drops the agent reports, is
		// held to the same limit as the declared rate: beyond it the
		// sample is refused and counted here rather than dropped
		// further down with nothing shown against this exporter.
		if r.Mult > maxRate {
			ag.invalid++
			c.InvalidSamples.Add(1)
			continue
		}
		recs = append(recs, r)
	}
	for i := range d.Counters {
		d.Counters[i].Exporter = agentAddr
	}
	ag.counters += uint64(len(d.Counters))
	c.noteFlows(agentAddr, recs)
	c.noteCounters(agentAddr, d.Counters, now)
	c.sink.Submit(recs)
	c.sink.SubmitCounters(d.Counters)
	return true
}

// update tracks the effective sampling rate: the rate the agent declares,
// raised only by the samples the agent says it dropped before sending (its
// drop counter). No sequence number is used to guess at losses, neither
// the samples' nor the datagrams', and neither is sample_pool. On an H3C
// switch every one of them ran ahead of what was sent, by a fifth up to
// more than half, while the declared rate matched the interface counters
// of both sampled ports, in and out, within a few percent: each guess at
// loss scaled the traffic past the counters (1.2 to 2.3 times). Gaps in
// the datagram numbers are still shown as possible loss, not counted in.
func (st *sfState) update(s *sflow.FlowSample, now time.Time, ag *sfAgent) bool {
	// the same sample delivered again adds nothing
	if st.init && s.Seq == st.lastSeq && s.Pool == st.lastPool {
		return false
	}
	if !st.init || s.Rate != st.rate {
		// first sample, or the agent's configured rate changed: what was
		// measured against the old one is dropped, so the new samples are
		// not scaled by it, and the declared rate applies until there is
		// enough to measure.
		if st.init {
			st.eff = 0
		}
		st.winDrops, st.winRecv = 0, 0
		st.winDg, st.winDgLost = ag.datagrams, ag.lostDgram
		st.evalAt = now
	}
	st.rate = s.Rate
	if st.init {
		st.winRecv++
		if dd := s.Drops - st.lastDrops; dd < 1<<31 {
			st.drops += uint64(dd)
			st.winDrops += float64(dd)
		}
	}
	st.init = true
	st.lastPool, st.lastSeq, st.lastDrops = s.Pool, s.Seq, s.Drops
	if now.Sub(st.evalAt) >= 30*time.Second && st.winRecv >= 30 {
		cfg := float64(s.Rate)
		e := cfg * (st.winRecv + st.winDrops) / st.winRecv
		if e > cfg*4 {
			e = cfg // implausible: a counter reset, not three quarters lost
		}
		st.eff = e
		st.winDrops, st.winRecv = 0, 0
		st.winDg, st.winDgLost = ag.datagrams, ag.lostDgram
		st.evalAt = now
	}
	return true
}

// SourceInfo summarises one exporter for the UI.
type SourceInfo struct {
	// Exporter and AgentAddress are the agent address from the sFlow
	// header, not necessarily the UDP source address that was accepted.
	Exporter     string  `json:"exporter"`
	AgentAddress string  `json:"agent_address"`
	Proto        string  `json:"proto"`
	Domain       uint32  `json:"domain"`
	Packets      uint64  `json:"packets"`
	Records      uint64  `json:"records"`
	LostPct      float64 `json:"lost_pct"`
	LostRecords  uint64  `json:"lost_records"`
	// the loss split by where it happened: on the way (gaps in sequence
	// numbers) and in the device itself (sFlow's own drop counter)
	TransitPct    float64 `json:"transit_pct"`
	DropPct       float64 `json:"drop_pct"`
	Sampling      string  `json:"sampling"`
	SamplingState string  `json:"sampling_state"`
	Effective     float64 `json:"effective,omitempty"`
	LossComp      float64 `json:"loss_comp,omitempty"`
	Pending       int     `json:"pending"`
	NoTemplate    uint64  `json:"no_template"`
	Templates     int     `json:"templates"`
	Counters      uint64  `json:"counters"`
	DecodeErrors  uint64  `json:"decode_errors"`
	// InvalidSamples counts this exporter's samples refused for
	// impossible declared values (see Collector.InvalidSamples).
	InvalidSamples uint64    `json:"invalid_samples,omitempty"`
	LastSeen       time.Time `json:"last_seen"`
	FirstSeen      time.Time `json:"first_seen,omitempty"`
	// WaitStep is what this exporter's data is held for: "templates" or
	// "sampling"; empty when nothing is held.
	WaitStep  string        `json:"wait_step,omitempty"`
	ClockSkew time.Duration `json:"clock_skew_ns"`
	// NetFlow/IPFIX: the templates received (id and field ids), shown when
	// the sampling rate is not declared
	TemplateInfo []string `json:"template_info,omitempty"`
	// NetFlow/IPFIX: whether the templates carry flowDirection ("yes"/"no")
	DirField string `json:"dir_field,omitempty"`
}

// WaitStep names the stage an exporter's records are held at: templates
// first (nothing can be read without one), then the sampling rate.
func WaitStep(templates int, noTemplate uint64, samplingState string) string {
	switch {
	case templates == 0 && noTemplate > 0:
		return "templates"
	case samplingState == "waiting":
		return "sampling"
	}
	return ""
}

// Sources lists every exporter seen. The tables are copied under the
// lock and everything else — grouping, percentages, formatting, sorting —
// happens after it is released: this runs every few seconds, and with a
// full table (10,000 agents, 65,536 sampling states) the arithmetic held
// the receive path still for as long as it took. Exporters being deleted
// are left out.
func (c *Collector) Sources() []SourceInfo {
	type agentSnap struct {
		addr                                 netip.Addr
		datagrams, samples, counters, lostDg uint64
		decodeErr, invalid                   uint64
		lastSeen, firstSeen                  time.Time
		drops                                uint64
		rates                                []uint32 // distinct, sorted
		effSum, effN                         float64
	}
	c.mu.Lock()
	agents := make([]agentSnap, 0, len(c.sfAgents))
	for _, ag := range c.sfAgents {
		if c.purging[ag.addr] > 0 {
			continue // being deleted
		}
		agents = append(agents, agentSnap{addr: ag.addr, datagrams: ag.datagrams, samples: ag.samples,
			counters: ag.counters, lostDg: ag.lostDgram, decodeErr: ag.decodeErr, invalid: ag.invalid,
			lastSeen: ag.lastSeen, firstSeen: ag.firstSeen})
	}
	type stateSnap struct {
		agent netip.Addr
		rate  uint32
		drops uint64
		eff   float64
	}
	states := make([]stateSnap, 0, len(c.sf))
	for k, st := range c.sf {
		states = append(states, stateSnap{agent: k.agent, rate: st.rate, drops: st.drops, eff: st.eff})
	}
	c.mu.Unlock()

	index := make(map[netip.Addr]int, len(agents))
	for i := range agents {
		index[agents[i].addr] = i
	}
	for _, st := range states {
		i, ok := index[st.agent]
		if !ok {
			continue
		}
		ag := &agents[i]
		ag.drops += st.drops
		pos := 0
		for pos < len(ag.rates) && ag.rates[pos] < st.rate {
			pos++
		}
		if pos == len(ag.rates) || ag.rates[pos] != st.rate {
			ag.rates = append(ag.rates, 0)
			copy(ag.rates[pos+1:], ag.rates[pos:])
			ag.rates[pos] = st.rate
		}
		if st.eff > 0 {
			ag.effSum += st.eff
			ag.effN++
		}
	}
	out := make([]SourceInfo, 0, len(agents))
	rateText := map[uint32]string{}
	for i := range agents {
		ag := &agents[i]
		addr := ag.addr.String()
		si := SourceInfo{Exporter: addr, AgentAddress: addr, Proto: flow.SrcSFlow.String(), Packets: ag.datagrams, Records: ag.samples,
			Counters: ag.counters, DecodeErrors: ag.decodeErr, InvalidSamples: ag.invalid,
			LastSeen: ag.lastSeen, FirstSeen: ag.firstSeen, SamplingState: "known"}
		if len(ag.rates) == 0 && ag.invalid > 0 {
			// nothing usable has arrived, only samples refused for
			// impossible declared values: the rate is not "known"
			si.SamplingState = "invalid"
		}
		drops := ag.drops
		// lost on the way: datagrams missing from the agent's numbering,
		// counted as the share of datagrams; dropped by the agent: its drop
		// counter, as the share of samples
		var transit float64
		if t := ag.datagrams + ag.lostDg; t > 0 {
			transit = float64(ag.lostDg) / float64(t)
		}
		lost := uint64(0)
		if transit > 0 && transit < 1 {
			lost = uint64(float64(ag.samples) * transit / (1 - transit))
		}
		si.LostRecords = lost + drops
		si.TransitPct = transit * 100
		if t := ag.samples + drops; t > 0 {
			si.DropPct = float64(drops) / float64(t) * 100
		}
		if t := ag.samples + si.LostRecords; t > 0 {
			si.LostPct = float64(si.LostRecords) / float64(t) * 100
		}
		for j, r := range ag.rates {
			if j > 0 {
				si.Sampling += ", "
			}
			text := rateText[r]
			if text == "" {
				text = fmt.Sprintf("1:%d", r)
				rateText[r] = text
			}
			si.Sampling += text
			if j == 3 {
				si.Sampling += "…"
				break
			}
		}
		if ag.effN > 0 {
			si.Effective = ag.effSum / ag.effN
		}
		out = append(out, si)
	}
	order := make([]int, len(out))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool { return out[order[i]].Exporter < out[order[j]].Exporter })
	sorted := make([]SourceInfo, len(out))
	for i, j := range order {
		sorted[i] = out[j]
	}
	return sorted
}
