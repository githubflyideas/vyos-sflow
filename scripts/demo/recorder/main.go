// Builds a database of simulated traffic for the static demo and serves the
// real API over it, so a recorder can keep the answers. Not part of the product.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"time"

	vyossflow "github.com/githubflyideas/vyos-sflow"
	"github.com/githubflyideas/vyos-sflow/internal/api"
	"github.com/githubflyideas/vyos-sflow/internal/collector"
	"github.com/githubflyideas/vyos-sflow/internal/dnsres"
	"github.com/githubflyideas/vyos-sflow/internal/encode"
	"github.com/githubflyideas/vyos-sflow/internal/flow"
	"github.com/githubflyideas/vyos-sflow/internal/pipeline"
	"github.com/githubflyideas/vyos-sflow/internal/sim"
	"github.com/githubflyideas/vyos-sflow/internal/store"
	"github.com/githubflyideas/vyos-sflow/internal/web"
)

func main() {
	dir := flag.String("data", "/tmp/demo-db", "")
	addr := flag.String("addr", "127.0.0.1:18066", "")
	days := flag.Int("days", 8, "")
	scale := flag.Float64("scale", 1, "")
	flag.Parse()
	now := time.Now().UTC()
	st, err := store.Open(store.Options{Dir: *dir, Threads: 2, RawDays: store.RecordDays, RollupDays: store.DetailDays})
	if err != nil {
		log.Fatal(err)
	}
	pipe := pipeline.New(pipeline.Config{L2Overhead: 18}, st)
	col := collector.New(pipe)
	s := sim.New(now, 7)
	s.SessionScale = *scale
	skip := flag.Arg(0) == "serve"
	from := now.Add(-time.Duration(*days) * 24 * time.Hour).Truncate(time.Hour)
	t0 := time.Now()
	n := 0
	if skip {
		from = now
	}
	for h := from; h.Before(now); h = h.Add(time.Hour) {
		end := h.Add(time.Hour)
		if end.After(now) {
			end = now
		}
		today := now.Sub(h) < 24*time.Hour
		s.Backfill(h, end, today, func(rs []flow.Record, _ []flow.IfCounters) {
			n += len(rs)
			pipe.Ingest(rs)
		})
		pipe.FlushRows()
		pipe.FlushRollups()
		if err := st.Seal(end.Add(10 * time.Minute)); err != nil {
			log.Fatal(err)
		}
		if h.Hour() == 0 {
			fmt.Fprintf(os.Stderr, "%s %d records %v\n", h.Format("01-02"), n, time.Since(t0).Round(time.Second))
		}
	}
	if !skip {
		if err := st.Retain(now); err != nil {
			log.Fatal(err)
		}
	}
	if !skip {
		if _, err := st.DB.Exec(`INSERT INTO r_hour SELECT ts - to_days(7*k), app, CAST(wire * (1 - 0.006*k) * (0.9 + 0.2*random()) AS BIGINT), exporter
			FROM r_hour, range(1, 18) t(k) WHERE ts >= ?::TIMESTAMP - INTERVAL 7 DAY AND ts - to_days(7*k) >= ?::TIMESTAMP - INTERVAL 120 DAY
			AND ts - to_days(7*k) < (SELECT min(ts) FROM r_hour)`, now, now); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Fprintf(os.Stderr, "done: %d records in %v\n", n, time.Since(t0).Round(time.Second))
	srv := &api.Server{DNS: dnsres.New(dnsres.Options{PerSecond: 1, MaxConcurr: 1, TTL: time.Hour}), Store: st, Pipe: pipe, Col: col, Static: web.FS(), Version: vyossflow.Version, BuildKind: "official",
		Users: map[string]string{"demo": "demo"}, Started: now.Add(-9 * 24 * time.Hour), DataDir: *dir,
		Listen: []api.ListenInfo{{Name: "sflow", Port: "6343"}}}
	ctx := context.Background()
	go pipe.Run(ctx)
	go func() {
		last := time.Now().UTC()
		seq := map[netip.Addr]uint32{}
		samp := map[[2]uint32]uint32{}
		expID := func(a netip.Addr) uint32 { b := a.As4(); return uint32(b[3]) }
		for range time.Tick(5 * time.Second) {
			t := time.Now().UTC()
			recs, _ := s.Records(last, t.Sub(last), true)
			byExp := map[netip.Addr][]encode.SFlowSample{}
			for _, r := range recs {
				ipLen := int(r.Bytes / max(r.Packets, 1))
				for i := uint64(0); i < r.Packets; i++ {
					k := [2]uint32{expID(r.Exporter), r.InIf}
					samp[k]++
					h, fl := encode.Frame(r.Src, r.Dst, r.SrcPort, r.DstPort, r.Proto, r.VLAN, ipLen, r.TCPFlags)
					byExp[r.Exporter] = append(byExp[r.Exporter], encode.SFlowSample{Seq: samp[k], SourceID: r.InIf, Rate: r.Sampling, Pool: samp[k] * r.Sampling, In: r.InIf, Out: r.OutIf, FrameLen: fl, Header: h})
				}
			}
			for exp, fs := range byExp {
				var ctrs []encode.SFlowCounter
				for _, c := range s.DeviceCounters(t, exp) {
					ctrs = append(ctrs, encode.SFlowCounter{Seq: uint32(t.Unix()), IfIndex: c.IfIndex, Speed: c.Speed, InOctets: c.InOctets, OutOctets: c.OutOctets, InPkts: uint32(c.InPkts), OutPkts: uint32(c.OutPkts)})
				}
				for i := 0; i < len(fs); i += 8 {
					j := min(i+8, len(fs))
					var cs []encode.SFlowCounter
					if i == 0 {
						cs = ctrs
					}
					seq[exp]++
					col.Handle(encode.SFlow(exp, 0, seq[exp], uint32(t.Sub(now.Add(-9*24*time.Hour)).Milliseconds()), fs[i:j], cs), exp, t)
				}
			}
			col.Tick(t)
			last = t
		}
	}()
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Fprintln(os.Stderr, "serving", *addr)
	log.Fatal(http.Serve(ln, srv.Handler()))
}
