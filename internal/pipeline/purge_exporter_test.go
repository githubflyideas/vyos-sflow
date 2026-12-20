package pipeline

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/flow"
	"github.com/githubflyideas/vyos-sflow/internal/store"
)

// Deleting one device takes its traffic out of every view: recent rows,
// sealed hourly files, and long ranges that the summaries would answer.
func TestPurgeExporter(t *testing.T) {
	p, st := setup(t)
	now := time.Now().UTC().Truncate(time.Hour)
	good, bad := netip.MustParseAddr("10.0.0.1"), netip.MustParseAddr("10.0.0.66")
	var recs []flow.Record
	for i := 0; i < 600; i++ { // ten hours, one record a minute from each
		ts := now.Add(-10*time.Hour + time.Duration(i)*time.Minute)
		for i, e := range []netip.Addr{good, bad} {
			cli := []netip.Addr{netip.MustParseAddr("10.1.1.1"), netip.MustParseAddr("10.1.1.2")}[i] // different traffic, not one flow seen twice
			recs = append(recs, flow.Record{Start: ts, End: ts.Add(30 * time.Second), Src: cli, Dst: netip.MustParseAddr("198.51.100.9"),
				SrcPort: 40000, DstPort: 443, Proto: 6, Bytes: 1000, Packets: 1, Mult: 1, SamplingKnown: true, L2: true, Exporter: e, Source: flow.SrcSFlow,
				InIf: 1})
		}
	}
	p.Ingest(recs)
	p.FlushRows()
	p.FlushRollups()
	if err := st.Seal(now.Add(2 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := st.Retain(now); err != nil { // populate the 120-day hourly totals
		t.Fatal(err)
	}
	long := store.Query{From: now.Add(-12 * time.Hour), To: now} // whole hours, over 6 h: summaries
	before, err := st.Totals(long)
	if err != nil || before.Wire != 2*600*1000 {
		t.Fatalf("before: %+v %v", before, err)
	}
	done, err := p.PurgeExporter(bad.String())
	if err != nil || done.Rows != 600 {
		t.Fatalf("purge: %+v %v", done, err)
	}
	for _, q := range []store.Query{long, {From: now.Add(-2 * time.Hour), To: now}} {
		got, err := st.Totals(q)
		want := uint64(q.To.Sub(q.From) / time.Minute * 1000)
		if want > 600*1000 {
			want = 600 * 1000
		}
		if err != nil || got.Wire != want {
			t.Fatalf("after, %v: wire %d %v, want %d", q.To.Sub(q.From), got.Wire, err, want)
		}
	}
	exps, _ := st.StoredExporters()
	if len(exps) != 1 || exps[0].Exporter != good.String() || exps[0].ExporterAddress != good.String() {
		t.Fatalf("stored exporters %+v", exps)
	}
	// The summaries and the 120-day totals themselves hold only the
	// remaining device, including after the next retention pass rewrites
	// the recent hourly totals from the summaries.
	for pass := 0; pass < 2; pass++ {
		for _, table := range []string{"r_ts", "r_host", "r_dim", "r_hour"} {
			var wire uint64
			var badRows int
			if err := st.DB.QueryRow("SELECT coalesce(sum(wire),0), count(*) FILTER (WHERE exporter = ?) FROM "+table, bad.String()).Scan(&wire, &badRows); err != nil {
				t.Fatal(err)
			}
			want := uint64(600 * 1000)
			if table == "r_host" || table == "r_dim" {
				want *= 2 // client+server, or app+proto
			}
			if wire != want || badRows != 0 {
				t.Fatalf("pass %d %s: wire %d bad rows %d, want %d/0", pass, table, wire, badRows, want)
			}
		}
		if err := st.Retain(now); err != nil {
			t.Fatal(err)
		}
	}
	// A three-day ranking is answered from the summaries, and clearing
	// everything afterwards leaves an empty answer, not a stale refusal.
	rows, err := st.TopN(store.Query{From: now.Add(-72 * time.Hour), To: now}, "host", 10)
	if err != nil || len(rows) == 0 {
		t.Fatalf("topn 3d after purge: %v %+v", err, rows)
	}
	if _, err := p.Purge(time.Time{}); err != nil {
		t.Fatal(err)
	}
	rows, err = st.TopN(store.Query{From: now.Add(-72 * time.Hour), To: now}, "host", 10)
	if err != nil || len(rows) != 0 {
		t.Fatalf("topn 3d on empty data: %v %+v", err, rows)
	}
}

// Flows both devices reported, the deleted one first, in step: the other
// device's copies were duplicates and must count once it is gone.
func TestPurgeExporterKeepsSharedFlows(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Hour)
	mk := func(e string, ts time.Time) flow.Record {
		return flow.Record{Start: ts, End: ts.Add(30 * time.Second), Src: netip.MustParseAddr("10.1.1.1"), Dst: netip.MustParseAddr("198.51.100.9"),
			SrcPort: 40000, DstPort: 443, Proto: 6, Bytes: 1000, Packets: 1, Mult: 1, SamplingKnown: true, L2: true,
			Exporter: netip.MustParseAddr(e), Source: flow.SrcSFlow, InIf: 1}
	}
	p, st := setup(t)
	p2, st2 := setup(t)
	for i := 0; i < 600; i++ {
		ts := now.Add(-10*time.Hour + time.Duration(i)*time.Minute)
		p.Ingest([]flow.Record{mk("10.0.0.66", ts), mk("10.0.0.1", ts)})
		p2.Ingest([]flow.Record{mk("10.0.0.1", ts)})
	}
	for _, x := range []*Pipeline{p, p2} {
		x.FlushRows()
		x.FlushRollups()
	}
	for _, s := range []*store.Store{st, st2} {
		if err := s.Seal(now.Add(-3 * time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if p.DupRows.Load() == 0 {
		t.Fatal("no duplicates to begin with")
	}
	if _, err := p.PurgeExporter("10.0.0.66"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []store.Query{{From: now.Add(-12 * time.Hour), To: now}, {From: now.Add(-2 * time.Hour), To: now}} {
		a, _ := st.Totals(q)
		b, _ := st2.Totals(q)
		if a.Wire != b.Wire || a.Wire == 0 {
			t.Fatalf("%v: after purge wire %d, the other device alone %d", q.To.Sub(q.From), a.Wire, b.Wire)
		}
	}
}

func purgeRecord(exporter, client string, ts time.Time) flow.Record {
	return flow.Record{Start: ts, End: ts, Src: netip.MustParseAddr(client), Dst: netip.MustParseAddr("198.51.100.9"),
		SrcPort: 40000, DstPort: 443, Proto: 6, Bytes: 1000, Packets: 1, Mult: 1, SamplingKnown: true, L2: true,
		Exporter: netip.MustParseAddr(exporter), Source: flow.SrcSFlow, InIf: 1}
}

func drainPipeline(p *Pipeline) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p.Run(ctx)
}

// Records queued before a deletion do not come back when the queue
// drains afterwards; the other exporter's queued records are kept.
func TestPurgeExporterQueuedRecords(t *testing.T) {
	p, st := setup(t)
	now := time.Now().UTC().Truncate(time.Minute)
	for i := 0; i < 100; i++ {
		ts := now.Add(time.Duration(i) * time.Minute)
		p.Submit([]flow.Record{purgeRecord("10.0.0.1", "10.1.1.1", ts), purgeRecord("10.0.0.66", "10.1.1.2", ts)})
	}
	if _, err := p.PurgeExporter("10.0.0.66"); err != nil {
		t.Fatal(err)
	}
	drainPipeline(p)
	var good, bad int
	if err := st.DB.QueryRow(`SELECT count(*) FILTER (WHERE exporter='10.0.0.1'), count(*) FILTER (WHERE exporter='10.0.0.66') FROM hot`).Scan(&good, &bad); err != nil {
		t.Fatal(err)
	}
	if good != 100 || bad != 0 {
		t.Fatalf("queued records after purge: good=%d bad=%d, want 100/0", good, bad)
	}
	var wire uint64
	if err := st.DB.QueryRow(`SELECT coalesce(sum(wire),0) FROM r_ts`).Scan(&wire); err != nil || wire != 100*1000 {
		t.Fatalf("summary wire %d %v, want %d", wire, err, 100*1000)
	}
}

// While the deletion gate is open, the deleted exporter's arriving
// records are discarded and other exporters keep flowing.
func TestPurgeExporterGateDiscardsArrivals(t *testing.T) {
	p, st := setup(t)
	now := time.Now().UTC().Truncate(time.Minute)
	p.BeginExporterPurge("10.0.0.66")
	p.Submit([]flow.Record{purgeRecord("10.0.0.66", "10.1.1.2", now), purgeRecord("10.0.0.1", "10.1.1.1", now)})
	p.Ingest([]flow.Record{purgeRecord("10.0.0.66", "10.1.1.2", now.Add(time.Minute)), purgeRecord("10.0.0.1", "10.1.1.1", now.Add(time.Minute))})
	p.EndExporterPurge("10.0.0.66")
	drainPipeline(p)
	var good, bad int
	if err := st.DB.QueryRow(`SELECT count(*) FILTER (WHERE exporter='10.0.0.1'), count(*) FILTER (WHERE exporter='10.0.0.66') FROM hot`).Scan(&good, &bad); err != nil {
		t.Fatal(err)
	}
	if good != 2 || bad != 0 {
		t.Fatalf("gate arrivals: good=%d bad=%d, want 2/0", good, bad)
	}
}

// The deleted device reported a shared flow first and the other
// device's copy is still queued: after deletion the queued copy counts.
func TestPurgeExporterQueuedSharedFlow(t *testing.T) {
	p, st := setup(t)
	now := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	p.Ingest([]flow.Record{purgeRecord("10.0.0.66", "10.1.1.1", now)})
	p.Submit([]flow.Record{purgeRecord("10.0.0.1", "10.1.1.1", now)})
	if _, err := p.PurgeExporter("10.0.0.66"); err != nil {
		t.Fatal(err)
	}
	drainPipeline(p)
	tot, err := st.Totals(store.Query{From: now.Add(-time.Hour), To: now.Add(time.Hour)})
	if err != nil || tot.Wire != 1000 {
		t.Fatalf("shared flow after purge: %+v %v, want wire 1000", tot, err)
	}
	var wire uint64
	if err := st.DB.QueryRow(`SELECT coalesce(sum(wire),0) FROM r_ts`).Scan(&wire); err != nil || wire != 1000 {
		t.Fatalf("summary wire %d %v, want 1000", wire, err)
	}
}

// With the pipeline running and traffic arriving throughout, the
// deleted exporter's records do not land and the other exporter's do.
func TestPurgeExporterLiveTraffic(t *testing.T) {
	p, st := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	go p.Run(ctx)
	now := time.Now().UTC().Truncate(time.Minute)
	p.BeginExporterPurge("10.0.0.66")
	for i := 0; i < 100; i++ {
		ts := now.Add(time.Duration(i) * time.Minute)
		p.Submit([]flow.Record{purgeRecord("10.0.0.66", "10.1.1.2", ts), purgeRecord("10.0.0.1", "10.1.1.1", ts)})
		if i == 50 {
			if _, err := p.PurgeExporter("10.0.0.66"); err != nil {
				t.Fatal(err)
			}
		}
	}
	p.EndExporterPurge("10.0.0.66")
	cancel()
	<-p.Done()
	var good, bad int
	if err := st.DB.QueryRow(`SELECT count(*) FILTER (WHERE exporter='10.0.0.1'), count(*) FILTER (WHERE exporter='10.0.0.66') FROM hot`).Scan(&good, &bad); err != nil {
		t.Fatal(err)
	}
	if good != 100 || bad != 0 {
		t.Fatalf("live traffic during purge: good=%d bad=%d, want 100/0", good, bad)
	}
}
