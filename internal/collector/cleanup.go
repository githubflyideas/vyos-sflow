package collector

import "net/netip"

// ClearHistory runs the deletion of stored history with ingest held, so no
// record is submitted while it runs. Lock order is collector -> sink: the
// callback must not call back into Collector.
func (c *Collector) ClearHistory(clearHistory func() error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return clearHistory()
}

// BeginExporterPurge opens the deletion gate for one exporter (its agent
// address): its datagrams are discarded without recreating collector
// state until FinishExporterPurge. The one-device binding and the
// blocklist are not touched: deleting a device's data neither frees its
// place nor blocks it.
func (c *Collector) BeginExporterPurge(exporter netip.Addr) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.purging == nil {
		c.purging = map[netip.Addr]int{}
	}
	c.purging[exporter.Unmap()]++
}

// FinishExporterPurge closes one BeginExporterPurge gate. On success it
// also forgets the exporter's agent, sampling and interface state, so
// Sources does not keep showing counts for data that was deleted; if
// the device sends again afterwards, its state starts from there. On
// failure the state is kept, as the data was.
func (c *Collector) FinishExporterPurge(exporter netip.Addr, success bool) {
	exporter = exporter.Unmap()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.purging[exporter] <= 1 {
		delete(c.purging, exporter)
	} else {
		c.purging[exporter]--
	}
	if !success || c.purging[exporter] > 0 {
		return
	}
	delete(c.sfAgents, exporter)
	for key := range c.sf {
		if key.agent == exporter {
			delete(c.sf, key)
		}
	}
	for key := range c.ifc {
		if key.agent == exporter {
			delete(c.ifc, key)
		}
	}
}
