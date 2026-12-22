package pipeline

import (
	"fmt"
	"net/netip"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/flow"
	"github.com/githubflyideas/vyos-sflow/internal/store"
)

func (p *Pipeline) ingestQueued(q queuedRecords) {
	p.gateRW.RLock()
	defer p.gateRW.RUnlock()
	if q.epoch != p.epoch.Load() {
		return
	}
	// Records queued before their exporter's deletion carry an admission
	// sequence at or below the deletion's cutoff and are dropped here;
	// other exporters in the same batch are untouched.
	p.gateMu.Lock()
	kept := q.records
	if len(p.purgeCutoffs) > 0 || len(p.purging) > 0 {
		kept = make([]flow.Record, 0, len(q.records))
		for _, r := range q.records {
			key := exporterKey(r.Exporter)
			if p.purging[key] > 0 {
				continue
			}
			if cutoff, ok := p.purgeCutoffs[key]; ok && q.seq <= cutoff {
				continue
			}
			kept = append(kept, r)
		}
	}
	p.gateMu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.noteDelay(kept, time.Now())
	for i := range kept {
		p.process(&kept[i])
	}
}

// Purge clears all flow history, including queued records and detached flush
// batches. Only a zero time is accepted by the manual cleanup contract. The
// store's internal cutoff operation remains available for automatic retention.
// Identity/policy metadata, authentication, configuration and legacy business
// data are not flow history and are never cleared here.
func (p *Pipeline) Purge(before time.Time) (store.PurgeSize, error) {
	if !before.IsZero() {
		return store.PurgeSize{}, fmt.Errorf("manual cleanup only supports clearing all flow history")
	}
	p.queueMu.Lock()
	defer p.queueMu.Unlock()
	p.ioMu.Lock()
	defer p.ioMu.Unlock()
	p.mu.Lock()
	defer p.mu.Unlock()
	// Keep all accepted in-memory history and its generation intact unless
	// downstream deletion succeeds. In particular, a catalog/permission
	// failure must not silently discard queued or already-dequeued records.
	result, err := p.st.PurgeBefore(time.Time{})
	if err != nil {
		p.fail(err)
		return result, err
	}
	p.epoch.Add(1)
	for {
		select {
		case <-p.in:
			continue
		default:
			goto drained
		}
	}
drained:
	p.forgetLocked(time.Time{})
	clear(p.dedup)
	p.newest = time.Time{}
	return result, nil
}

// PurgeExporter deletes everything one device exported. The deletion
// gate opens first, so records queued before it are invalidated by the
// admission cutoff and records arriving during the deletion are discarded;
// what is still held in memory is written first, so that it is deleted
// with the rest. Other exporters keep flowing throughout.
func (p *Pipeline) PurgeExporter(exporter string) (store.PurgeSize, error) {
	p.BeginExporterPurge(exporter)
	defer p.EndExporterPurge(exporter)

	p.ioMu.Lock()
	defer p.ioMu.Unlock()
	p.mu.Lock()
	batch := p.batch
	p.batch = nil
	rTS, rHost, rDim := p.rTS, p.rHost, p.rDim
	p.rTS = map[store.TSKey]*store.Counters{}
	p.rHost = map[store.HostKey]*store.Counters{}
	p.rDim = map[store.DimKey]*store.Counters{}
	// Forget this exporter's first reports, so another device's queued
	// copy of a shared flow counts instead of being marked duplicate
	// against a report that no longer exists.
	if addr, err := netip.ParseAddr(exporter); err == nil {
		addr = addr.Unmap()
		for _, minute := range p.dedup {
			for key, origin := range minute {
				if origin.exporter == addr {
					delete(minute, key)
				}
			}
		}
		delete(p.expStr, addr)
	}
	p.mu.Unlock()

	if len(batch) > 0 {
		diskDropped := p.st.DiskDropped()
		if err := p.st.AppendRows(batch); err != nil {
			p.fail(err)
		} else if dropped := p.st.DiskDropped() - diskDropped; dropped < uint64(len(batch)) {
			p.Rows.Add(uint64(len(batch)) - dropped)
		}
	}
	if len(rTS)+len(rHost)+len(rDim) > 0 {
		if err := p.st.AppendRollups(rTS, rHost, rDim); err != nil {
			p.fail(err)
		}
	}
	return p.st.PurgeExporter(exporter)
}
