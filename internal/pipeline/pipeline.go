// Package pipeline turns flow records into stored rows: it enriches them,
// normalises byte counts to the link layer, spreads long flows over the
// minutes they covered, marks duplicate reports and maintains rollups.
package pipeline

import (
	"context"
	"hash/maphash"
	"log"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/enrich"
	"github.com/githubflyideas/vyos-sflow/internal/flow"
	"github.com/githubflyideas/vyos-sflow/internal/store"
)

// Config tunes the pipeline.
type Config struct {
	// L2Overhead is added per packet to IP-layer byte counts to estimate
	// link-layer octets (Ethernet header + FCS = 18).
	L2Overhead int
}

// Pipeline is safe for concurrent Submit calls.
type Pipeline struct {
	dmu    sync.Mutex
	delays delayHist // how late data arrives
	cfg    Config
	st     *store.Store

	in       chan queuedRecords
	epoch    atomic.Uint64
	ioMu     sync.Mutex // serializes flush snapshots/writes with cleanup
	queueMu  sync.Mutex // serializes admission with shutdown
	stopping bool
	done     chan struct{}
	runOnce  sync.Once

	// gateMu guards the per-exporter deletion gate: while an exporter is
	// being deleted, its records are discarded on arrival and records
	// queued before the deletion are recognised by their generation.
	gateMu       sync.Mutex
	gateRW       sync.RWMutex // processing holds read; opening a gate takes write
	purging      map[string]int
	purgeCutoffs map[string]uint64
	admitSeq     atomic.Uint64

	mu    sync.Mutex
	batch []store.Row
	rTS   map[store.TSKey]*store.Counters
	rHost map[store.HostKey]*store.Counters
	rDim  map[store.DimKey]*store.Counters
	// lastRetain is when retention last ran, for the disk guard's
	// early trigger. Only the run loop touches it.
	lastRetain time.Time
	dedup      map[time.Time]map[uint64]dedupOrigin // minute → 5-tuple hash → first reporter
	newest     time.Time                            // newest minute in dedup
	seed       maphash.Seed
	// expStr caches each exporter's address as text. Formatting an address
	// allocates, and every record carries one, but an installation has tens
	// of exporters, not millions. Capped so a forged source address cannot
	// grow it without bound; past the cap the string is formatted as before.
	expStr map[netip.Addr]string
	// slbuf is reused by minuteSlices, which is called once per record and
	// otherwise allocates a slice each time. Held under p.mu, like the batch.
	slbuf []slice

	Records atomic.Uint64
	// Implausible counts records refused for a sampling rate or byte count
	// no real export carries.
	Implausible atomic.Uint64
	Rows        atomic.Uint64
	DupRows     atomic.Uint64
	// DedupFull counts flows not checked for duplicates because the minute
	// already held dedupMaxPerMinute flows.
	DedupFull       atomic.Uint64
	Dropped         atomic.Uint64
	CounterSamples  atomic.Uint64
	DroppedCounters atomic.Uint64
	WriteErrs       atomic.Uint64
	lastErr         atomic.Value
	lastErrAt       atomic.Int64 // unix nanoseconds of the latest write error
}

type queuedRecords struct {
	records []flow.Record
	epoch   uint64
	// seq is the admission sequence; a batch queued before an exporter's
	// deletion carries a sequence at or below that deletion's cutoff and
	// its records for the exporter are dropped.
	seq uint64
}

type dedupOrigin struct {
	hash     uint32
	exporter netip.Addr
}

type dkey struct {
	src, dst     netip.Addr
	sport, dport uint16
	proto        uint8
}

type origin struct {
	exporter netip.Addr
	domain   uint32
	obs      uint64
	inIf     uint32
	outIf    uint32
	dir      uint8
}

func New(cfg Config, st *store.Store) *Pipeline {
	if cfg.L2Overhead <= 0 {
		cfg.L2Overhead = 18
	}
	return &Pipeline{
		cfg: cfg, st: st,
		done:         make(chan struct{}),
		in:           make(chan queuedRecords, 4096),
		purging:      map[string]int{},
		purgeCutoffs: map[string]uint64{},
		rTS:          map[store.TSKey]*store.Counters{},
		rHost:        map[store.HostKey]*store.Counters{},
		rDim:         map[store.DimKey]*store.Counters{},
		dedup:        map[time.Time]map[uint64]dedupOrigin{},
		seed:         maphash.MakeSeed(),
		expStr:       map[netip.Addr]string{},
	}
}

// exporterKey is the stored form of an exporter address.
func exporterKey(a netip.Addr) string { return a.Unmap().String() }

// BeginExporterPurge opens the deletion gate for one exporter: its
// records are discarded on arrival until the matching EndExporterPurge,
// and records queued before the gate opened are invalidated by the
// admission-sequence cutoff. The API holds the gate across
// collector-state cleanup so nothing for the exporter can land between
// deletion and cleanup.
func (p *Pipeline) BeginExporterPurge(exporter string) {
	// Wait out records already admitted and being processed, so the
	// deletion snapshot that follows cannot miss them.
	p.gateRW.Lock()
	defer p.gateRW.Unlock()
	p.gateMu.Lock()
	defer p.gateMu.Unlock()
	p.purging[exporter]++
	p.purgeCutoffs[exporter] = p.admitSeq.Load()
}

// EndExporterPurge closes one BeginExporterPurge gate.
func (p *Pipeline) EndExporterPurge(exporter string) {
	p.gateMu.Lock()
	defer p.gateMu.Unlock()
	if p.purging[exporter] <= 1 {
		delete(p.purging, exporter)
	} else {
		p.purging[exporter]--
	}
}

// admitRecords drops records of exporters being deleted.
func (p *Pipeline) admitRecords(recs []flow.Record) []flow.Record {
	p.gateMu.Lock()
	defer p.gateMu.Unlock()
	if len(p.purging) == 0 {
		return recs
	}
	kept := make([]flow.Record, 0, len(recs))
	for _, r := range recs {
		if p.purging[exporterKey(r.Exporter)] == 0 {
			kept = append(kept, r)
		}
	}
	return kept
}

// Submit queues records; when the queue is full they are counted as dropped.
// Records of an exporter being deleted are discarded, not dropped: the
// deletion is what they arrived during.
func (p *Pipeline) Submit(recs []flow.Record) {
	if len(recs) == 0 {
		return
	}
	p.queueMu.Lock()
	defer p.queueMu.Unlock()
	if p.stopping {
		p.Dropped.Add(uint64(len(recs)))
		return
	}
	seq := p.admitSeq.Add(1)
	recs = p.admitRecords(recs)
	if len(recs) == 0 {
		return
	}
	select {
	case p.in <- queuedRecords{records: recs, epoch: p.epoch.Load(), seq: seq}:
	default:
		p.Dropped.Add(uint64(len(recs)))
	}
}

// SubmitCounters records reception diagnostics without retaining counter payloads.
func (p *Pipeline) SubmitCounters(c []flow.IfCounters) {
	if len(c) == 0 {
		return
	}
	p.queueMu.Lock()
	defer p.queueMu.Unlock()
	if p.stopping {
		p.DroppedCounters.Add(uint64(len(c)))
		return
	}
	p.gateMu.Lock()
	kept := 0
	for _, x := range c {
		if p.purging[exporterKey(x.Exporter)] == 0 {
			kept++
		}
	}
	p.gateMu.Unlock()
	p.CounterSamples.Add(uint64(kept))
}

// Ingest processes records synchronously (used for backfill). Records of
// an exporter being deleted are discarded, as in Submit.
func (p *Pipeline) Ingest(recs []flow.Record) {
	p.gateRW.RLock()
	defer p.gateRW.RUnlock()
	recs = p.admitRecords(recs)
	p.mu.Lock()
	for i := range recs {
		p.process(&recs[i])
	}
	p.mu.Unlock()
}

// Done closes after cancellation has drained accepted queues and final writes
// have returned. Inspect WriteErrs/LastError: completion is not durability proof.
func (p *Pipeline) Done() <-chan struct{} { return p.done }

// Run processes queued records until ctx ends, then stops admission, drains
// accepted flow records, and attempts final row and rollup writes.
// Call once; concurrent calls wait for the same run to finish.
func (p *Pipeline) Run(ctx context.Context) {
	p.runOnce.Do(func() { p.run(ctx) })
}

func (p *Pipeline) run(ctx context.Context) {
	defer close(p.done)
	rowTick := time.NewTicker(time.Second)
	rollTick := time.NewTicker(time.Minute)
	sealTick := time.NewTicker(5 * time.Minute)
	// data older than the 48 hours kept is removed once an hour
	retainTick := time.NewTicker(time.Hour)
	defer retainTick.Stop()
	defer rowTick.Stop()
	defer rollTick.Stop()
	defer sealTick.Stop()
	for {
		select {
		case <-ctx.Done():
			// Stop admission before draining: concurrent Submit calls are either
			// accepted before this point or counted as dropped, never stranded.
			p.queueMu.Lock()
			p.stopping = true
			p.queueMu.Unlock()
			for {
				select {
				case recs := <-p.in:
					p.ingestQueued(recs)
					p.mu.Lock()
					big := len(p.batch) > 50000
					p.mu.Unlock()
					if big {
						p.FlushRows()
					}
				default:
					goto drainDone
				}
			}
		drainDone:
			p.FlushRows()
			p.FlushRollups()
			return
		case recs := <-p.in:
			p.ingestQueued(recs)
			p.mu.Lock()
			big := len(p.batch) > 50000
			p.mu.Unlock()
			if big {
				p.FlushRows()
			}
		case <-rowTick.C:
			p.FlushRows()
		case now := <-rollTick.C:
			p.FlushRollups()
			p.updateSettle(now)
			// The disk guard runs hourly; a disk filling between
			// passes is answered within the minute once space is
			// critical, while there is still room to remove data.
			// At most once in ten minutes: removal does not return
			// space to the file system, so a disk that stays
			// critical must not be answered every minute.
			if now.Sub(p.lastRetain) >= 10*time.Minute && p.st.DiskCritical() {
				p.lastRetain = now
				if err := p.st.Retain(now); err != nil {
					p.fail(err)
				}
			}
		case now := <-sealTick.C:
			p.FlushRows()
			if err := p.st.Seal(now); err != nil {
				p.fail(err)
			}
		case now := <-retainTick.C:
			p.lastRetain = now
			if err := p.st.Retain(now); err != nil {
				p.fail(err)
			}
		}
	}
}

func (p *Pipeline) fail(err error) {
	p.WriteErrs.Add(1)
	p.lastErr.Store(err.Error())
	p.lastErrAt.Store(time.Now().UnixNano())
	log.Printf("pipeline: %v", err)
}

// FailedSince reports whether a write failed at or after t. A health check
// asks about the last few minutes: one error long ago, from which writing
// recovered, does not leave the service unhealthy until it restarts.
func (p *Pipeline) FailedSince(t time.Time) bool {
	at := p.lastErrAt.Load()
	return at != 0 && at >= t.UnixNano()
}

// LastError returns the most recent write error text, if any.
func (p *Pipeline) LastError() string {
	if v, ok := p.lastErr.Load().(string); ok {
		return v
	}
	return ""
}

// FlushRows writes pending rows.
func (p *Pipeline) FlushRows() {
	p.ioMu.Lock()
	defer p.ioMu.Unlock()
	p.mu.Lock()
	b := p.batch
	p.batch = nil
	p.mu.Unlock()
	if len(b) == 0 {
		return
	}
	if err := p.st.AppendRows(b); err != nil {
		p.fail(err)
		return
	}
	p.Rows.Add(uint64(len(b)))
}

// Forget drops what is held in memory from before t (everything for a
// zero t): the rows not written yet and the summaries of the minute being
// added up. Deleting data calls it first, or up to a minute of what was
// deleted would be written back a moment later.
func (p *Pipeline) Forget(t time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.forgetLocked(t)
}

func (p *Pipeline) forgetLocked(t time.Time) {
	old := func(ts time.Time) bool { return t.IsZero() || ts.Before(t) }
	p.batch = slices.DeleteFunc(p.batch, func(r store.Row) bool { return old(r.TS) })
	for k := range p.rTS {
		if old(k.TS) {
			delete(p.rTS, k)
		}
	}
	for k := range p.rHost {
		if old(k.TS) {
			delete(p.rHost, k)
		}
	}
	for k := range p.rDim {
		if old(k.TS) {
			delete(p.rDim, k)
		}
	}
}

// FlushRollups writes accumulated rollup rows.
func (p *Pipeline) FlushRollups() {
	p.ioMu.Lock()
	defer p.ioMu.Unlock()
	p.mu.Lock()
	ts, host, dim := p.rTS, p.rHost, p.rDim
	p.rTS, p.rHost, p.rDim = map[store.TSKey]*store.Counters{}, map[store.HostKey]*store.Counters{}, map[store.DimKey]*store.Counters{}
	p.mu.Unlock()
	if len(ts)+len(host)+len(dim) == 0 {
		return
	}
	if err := p.st.AppendRollups(ts, host, dim); err != nil {
		p.fail(err)
	}
}

func ipv4num(a netip.Addr) uint32 {
	if !a.Is4() {
		return 0
	}
	b := a.As4()
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

// maxExporterStrings bounds the exporter string cache. Records arrive over
// UDP, so the source address cannot be trusted to be one of a few devices.
const maxExporterStrings = 4096

// exporterStr returns the exporter address as text, from the cache when it
// is already there; p.mu must be held.
func (p *Pipeline) exporterStr(a netip.Addr) string {
	a = a.Unmap()
	if s, ok := p.expStr[a]; ok {
		return s
	}
	s := a.String()
	if len(p.expStr) < maxExporterStrings {
		p.expStr[a] = s
	}
	return s
}

// process converts one record to rows; p.mu must be held.
func (p *Pipeline) process(r *flow.Record) {
	p.Records.Add(1)
	src, dst := r.Src.Unmap(), r.Dst.Unmap()
	if !src.IsValid() || !dst.IsValid() {
		return
	}
	mult := r.Mult
	if mult <= 0 {
		mult = 1
	}
	// Exports arrive over UDP from anyone who can reach the port. A
	// sampling rate or a byte count no device produces is refused, so that
	// one forged packet cannot add exabytes to the totals.
	if mult > maxMult || float64(r.Bytes)*mult > maxRecordBytes || float64(r.Packets)*mult > maxRecordBytes {
		p.noteImplausible(r)
		return
	}
	srcIsClient := enrich.Role(r)
	client, server := src, dst
	cport, sport := r.SrcPort, r.DstPort
	if !srcIsClient {
		client, server = dst, src
		cport, sport = r.DstPort, r.SrcPort
	}
	_ = cport
	cliInt, srvInt := enrich.Internal(client), enrich.Internal(server)
	var dir uint8
	switch {
	case cliInt && !srvInt:
		dir = store.DirOutbound
	case !cliInt && srvInt:
		dir = store.DirInbound
	case cliInt && srvInt:
		dir = store.DirInternal
	default:
		dir = store.DirTransit
	}
	// The peer is the external end of the flow; its AS is the one the router
	// reported for that address. Without BGP the router reports none (0).
	var peerAS uint32
	cliAS, srvAS := r.SrcAS, r.DstAS
	if !srcIsClient {
		cliAS, srvAS = srvAS, cliAS
	}
	switch dir {
	case store.DirOutbound:
		peerAS = srvAS
	case store.DirInbound:
		peerAS = cliAS
	}
	svcPort := sport
	if r.Proto != 6 && r.Proto != 17 && r.Proto != 132 {
		svcPort = 0
	}
	app := enrich.App(r.Proto, svcPort)

	pkts := float64(r.Packets) * mult
	var wire, l3 float64
	if r.L2 {
		wire = float64(r.Bytes) * mult
		l3 = math.Max(0, wire-pkts*18)
	} else {
		l3 = float64(r.Bytes) * mult
		oh := float64(p.cfg.L2Overhead)
		if r.VLAN != 0 {
			oh += 4
		}
		wire = l3 + pkts*oh
	}

	// client and server are src and dst, in one order or the other, so the
	// two strings are formatted once and shared rather than built twice.
	srcStr, dstStr := src.String(), dst.String()
	cliStr, srvStr := srcStr, dstStr
	if !srcIsClient {
		cliStr, srvStr = dstStr, srcStr
	}
	base := store.Row{
		Src: srcStr, Dst: dstStr, SPort: r.SrcPort, DPort: r.DstPort, Proto: r.Proto,
		Client: cliStr, Server: srvStr, Cli4: ipv4num(client), Srv4: ipv4num(server),
		SvcPort: svcPort, App: app, Exporter: p.exporterStr(r.Exporter), SrcType: uint8(r.Source),
		InIf: r.InIf, OutIf: r.OutIf, VLAN: r.VLAN, Encap: uint8(r.Encap), Dir: dir,

		TCPFlags: r.TCPFlags, Mult: float32(mult), SampKnown: r.SamplingKnown, CliInt: cliInt, SrvInt: srvInt,
		PeerASN: peerAS,
	}
	key := dkey{src, dst, r.SrcPort, r.DstPort, r.Proto}
	org2 := origin{r.Exporter, r.Domain, r.Observation, r.InIf, r.OutIf, r.Direction}

	slices := p.minuteSlices(r.Start, r.End)
	// Each minute gets the rounded running total minus what earlier minutes
	// got, so the shares are never negative and add up exactly. (Rounding
	// each share on its own could leave the last one below zero, which
	// wrapped to nearly 2^64 as an unsigned counter.)
	var cum float64
	var bDone, wDone, pDone uint64
	for i, sl := range slices {
		row := base
		// Instant samples keep receipt time in raw storage; only dedup and
		// aggregates use aligned buckets. Span fixtures retain minute shares.
		row.TS = sl.t
		cum += sl.frac
		if i == len(slices)-1 {
			cum = 1
			row.Flows = 1
		}
		b, w, pk := share(l3, cum, bDone), share(wire, cum, wDone), share(pkts, cum, pDone)
		bDone, wDone, pDone = bDone+b, wDone+w, pDone+pk
		row.Bytes, row.Wire, row.Pkts = b, w, pk
		row.Dup = p.isDup(sl.t.Truncate(time.Minute), key, org2)
		p.batch = append(p.batch, row)
		if row.Dup {
			p.DupRows.Add(1)
			continue
		}
		p.rollup(&row)
	}
}

// minuteSlices splits the record's span into minute buckets, reusing the
// pipeline's buffer. The result is valid until the next call, which is why
// process consumes it before returning; p.mu must be held.
func (p *Pipeline) minuteSlices(start, end time.Time) []slice {
	p.slbuf = minuteSlices(p.slbuf[:0], start, end)
	return p.slbuf
}

// dedupWindow is how far back reports of the same minute are compared:
// exporters report a flow up to their active timeout (plus any wait for a
// sampling rate) after it happened.
const dedupWindow = 8 * time.Minute

// dedupMaxPerMinute caps the flows remembered per minute (about 25 MB), so a
// flood of distinct flows cannot grow memory beyond 8 × that. Flows beyond
// it are counted in DedupFull and treated as not duplicated.
var dedupMaxPerMinute = 1_000_000

// isDup reports whether another observation point already reported this
// packet direction in this minute.
//
// Only hashes are kept: 64 bits of the 5-tuple and 32 of the observation
// point, about 25 bytes per flow and minute instead of about 200. At the
// design rate (300,000 flows a minute, nearly all with distinct ports) the
// table holds about 60 MB. Two different flows in the same minute share a
// 64-bit hash with a probability of about 1 in 10^9 per minute.
func (p *Pipeline) isDup(t time.Time, k dkey, o origin) bool {
	if t.After(p.newest) {
		p.newest = t
		for m := range p.dedup {
			if m.Before(t.Add(-dedupWindow)) {
				delete(p.dedup, m)
			}
		}
	}
	if t.Before(p.newest.Add(-dedupWindow)) {
		return false // older than anything kept: nothing to compare with
	}
	m := p.dedup[t]
	if m == nil {
		m = map[uint64]dedupOrigin{}
		p.dedup[t] = m
	}
	kh := maphash.Comparable(p.seed, k)
	oh := uint32(maphash.Comparable(p.seed, o))
	prev, ok := m[kh]
	if !ok {
		if len(m) >= dedupMaxPerMinute {
			if p.DedupFull.Add(1) == 1 {
				log.Printf("pipeline: more than %d distinct flows in a minute; flows beyond that are not checked for duplicates", dedupMaxPerMinute)
			}
			return false
		}
		m[kh] = dedupOrigin{hash: oh, exporter: o.exporter.Unmap()}
		return false
	}
	return prev.hash != oh
}

func (p *Pipeline) rollup(r *store.Row) {
	c := store.Counters{Bytes: r.Bytes, Wire: r.Wire, Pkts: r.Pkts, Flows: uint64(r.Flows)}
	add := func(m map[store.DimKey]*store.Counters, k store.DimKey) {
		if v := m[k]; v != nil {
			v.Add(c)
		} else {
			cc := c
			m[k] = &cc
		}
	}
	tk := store.TSKey{TS: r.TS.Truncate(time.Minute), App: r.App, Exporter: r.Exporter}
	if v := p.rTS[tk]; v != nil {
		v.Add(c)
	} else {
		cc := c
		p.rTS[tk] = &cc
	}
	// Host and dimension summaries are keyed by five-minute buckets:
	// the shape of the hour is kept (twelve rows a host an hour, not
	// sixty), and repeated flushes merge into the bucket's row. The
	// exporter is part of the key, so deleting a device removes its
	// summaries exactly.
	bucket := r.TS.Truncate(store.SummaryBucket)
	for _, hk := range [...]store.HostKey{{TS: bucket, IP: r.Client, Role: 1, Internal: r.CliInt, Exporter: r.Exporter}, {TS: bucket, IP: r.Server, Role: 2, Internal: r.SrvInt, Exporter: r.Exporter}} {
		if v := p.rHost[hk]; v != nil {
			v.Add(c)
		} else {
			cc := c
			p.rHost[hk] = &cc
		}
	}
	dims := [...]store.DimKey{
		{TS: bucket, Dim: "app", Val: r.App, Exporter: r.Exporter},
		{TS: bucket, Dim: "proto", Val: strconv.Itoa(int(r.Proto)), Exporter: r.Exporter},
	}
	for _, k := range dims {
		add(p.rDim, k)
	}
	if r.PeerASN != 0 {
		add(p.rDim, store.DimKey{TS: bucket, Dim: "as", Val: strconv.FormatUint(uint64(r.PeerASN), 10), Exporter: r.Exporter})
	}
}

// The pipeline tracks how late data arrives: the time from the start of a
// flow to its arrival here, weighted by its bytes. Until a flow is exported
// the minutes it covers are incomplete. sFlow arrives at once; NetFlow and
// IPFIX after the device's active timeout. The delay used is the one by
// which 97% of the bytes have arrived, over the last two minutes.
var delayEdges = []time.Duration{2 * time.Second, 5 * time.Second, 10 * time.Second, 20 * time.Second, 30 * time.Second,
	45 * time.Second, time.Minute, 90 * time.Second, 2 * time.Minute}

const maxSettle = 2 * time.Minute

type delayHist struct{ cur, prev [10]float64 }

func (p *Pipeline) noteDelay(recs []flow.Record, now time.Time) {
	p.dmu.Lock()
	defer p.dmu.Unlock()
	for i := range recs {
		r := &recs[i]
		d, b := now.Sub(r.Start), float64(r.Bytes)*max(r.Mult, 1)
		k := len(delayEdges)
		for j, e := range delayEdges {
			if d <= e {
				k = j
				break
			}
		}
		p.delays.cur[k] += max(b, 1)
	}
}

// updateSettle tells the store how far back data is complete.
func (p *Pipeline) updateSettle(time.Time) {
	p.dmu.Lock()
	h := p.delays
	p.delays.prev, p.delays.cur = p.delays.cur, [10]float64{}
	p.dmu.Unlock()
	var sum [10]float64
	tot := 0.0
	for k := range sum {
		sum[k] = h.cur[k] + h.prev[k]
		tot += sum[k]
	}
	if tot == 0 {
		return
	}
	s, acc := maxSettle, 0.0
	for k, e := range delayEdges {
		acc += sum[k]
		if acc >= 0.97*tot {
			s = e
			break
		}
	}
	store.SetSettle(s + time.Second)
}

// Limits on one record, far above anything a device exports: a sampling
// rate of 1 in 16.7 million, and 64 TiB counted for a single record.
const (
	maxMult        = 1 << 24
	maxRecordBytes = 1 << 46
)

// noteImplausible counts a refused record and says so in the log: the
// first one, then every thousandth.
func (p *Pipeline) noteImplausible(r *flow.Record) {
	if n := p.Implausible.Add(1); n == 1 || n%1000 == 0 {
		log.Printf("pipeline: refused %d record(s) with an impossible sampling rate, size or time; latest from %s", n, r.Exporter)
	}
}
