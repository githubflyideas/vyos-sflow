package api

import (
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/collector"
	"github.com/githubflyideas/vyos-sflow/internal/store"
)

func parseQuery(r *http.Request) (store.Query, error) {
	v := r.URL.Query()
	from, to, err := historyWindow(v, time.Now().UTC())
	q := store.Query{From: from, To: to}
	if err != nil {
		return q, err
	}
	if f := v.Get("f"); f != "" {
		if err := json.Unmarshal([]byte(f), &q.Filters); err != nil {
			return q, fmt.Errorf("bad filters: %w", err)
		}
		if len(q.Filters) > 20 {
			return q, errors.New("too many filters")
		}
	}
	if err := store.ValidateFilters(q.Filters); err != nil {
		return q, err
	}
	q.IncludeDup = v.Get("dup") == "1"
	q.ZoneOffset = zoneOffset(v.Get("tz"))
	return q, nil
}

// zoneOffset reads the viewer's offset from UTC, in minutes ahead of it,
// as the browser reports it. Anything outside the range real zones occupy
// is ignored rather than refused: a wrong offset would only shift the
// columns, and no chart is worth failing a request over.
func zoneOffset(s string) time.Duration {
	m, err := strconv.Atoi(s)
	if err != nil || m < -14*60 || m > 14*60 {
		return 0
	}
	return time.Duration(m) * time.Minute
}

func limitParam(r *http.Request, def int) int {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n <= 0 {
		return def
	}
	if n > 1000 {
		n = 1000
	}
	return n
}

// ---------------------------------------------------------------- overview

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	q, err := parseQuery(r)
	if err != nil {
		fail(w, err)
		return
	}
	out := map[string]any{"from": q.From.UnixMilli(), "to": q.To.UnixMilli()}
	tot, err := s.Store.Sums(q)
	if err != nil {
		fail(w, err)
		return
	}
	out["totals"] = tot
	nowQ := q
	nowQ.To = time.Now().UTC().Truncate(time.Minute)
	nowQ.From = nowQ.To.Add(-5 * time.Minute)
	if nt, err := s.Store.Sums(nowQ); err == nil {
		out["now_bps"] = float64(nt.Wire) * 8 / 300
	}

	se, err := s.Store.SeriesByApp(q, 8)
	if err != nil {
		fail(w, err)
		return
	}
	out["series"] = se
	// the totals cover the same period as the chart: when minutes of it
	// have no data, the numbers are partial and say so
	out["partial"] = se.Partial
	// Inbound and outbound are what came in and what went out through
	// the interface sFlow samples on, the busiest one.
	switch r.URL.Query().Get("dir") {
	case "", "in", "out":
	default:
		apiError(w, http.StatusBadRequest, "bad_dir")
		return
	}
	if dir := r.URL.Query().Get("dir"); dir == "in" || dir == "out" {
		// every port sFlow is enabled on, so a link made of several
		// member ports, each sampled on its own, is shown whole; the
		// busiest interface of the records when there is no collector
		var ifk string
		if s.Col != nil {
			ifk = strings.Join(s.Col.SampledIfaces(), ",")
		}
		if ifk == "" {
			var err error
			if ifk, err = s.Store.BusiestIface(q); err != nil {
				fail(w, err)
				return
			}
		}
		out["dir_iface"] = ifk
		ds := &store.Series{Times: se.Times, Step: se.Step, SettledTo: se.SettledTo, DataFrom: se.DataFrom}
		if ifk != "" {
			qd := q
			qd.IncludeDup = true
			qd.Filters = append(append([]store.Filter{}, q.Filters...), store.Filter{Field: map[string]string{"in": "iface_in", "out": "iface_out"}[dir], Value: ifk})
			if ds, err = s.Store.SeriesByApp(qd, 8); err != nil {
				fail(w, err)
				return
			}
		}
		out["dir_series"] = ds
	}
	peak, peakAt := 0.0, int64(0)
	for i := range se.Times {
		sum := 0.0
		for _, v := range se.Values {
			if v[i] != nil {
				sum += *v[i]
			}
		}
		if sum > peak {
			peak, peakAt = sum, se.Times[i]
		}
	}
	out["peak_bps"], out["peak_at"] = peak, peakAt
	writeJSON(w, http.StatusOK, out)
}

// ---------------------------------------------------------------- lists

func (s *Server) topn(w http.ResponseWriter, r *http.Request) {
	q, err := parseQuery(r)
	if err != nil {
		fail(w, err)
		return
	}
	dim, by := r.URL.Query().Get("dim"), r.URL.Query().Get("by")
	if by == "" {
		by = "wire"
	}
	if d := q.To.Sub(q.From); d > store.RecordDays*24*time.Hour {
		// beyond the flow records only the hourly summaries answer: whole
		// hours, ending with the hour now is in
		q.To = q.To.Truncate(time.Hour).Add(time.Hour)
		q.From = q.To.Add(-d.Round(time.Hour))
	}
	rows, err := s.Store.TopNBy(q, dim, limitParam(r, 66), by, r.URL.Query().Get("asc") == "1")
	if err != nil {
		fail(w, err)
		return
	}
	partial, err := s.Store.Partial(q)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"dim": dim, "rows": rows, "partial": partial})
}

// ---------------------------------------------------------------- sources

type sourceOut struct {
	collector.SourceInfo
	Status string   `json:"status"` // ok, warn, bad
	Issues []string `json:"issues"`
	RecPS  float64  `json:"rec_per_sec"`
	// Blocked rows are ones whose datagrams are being dropped. A source
	// blocked a while ago stops appearing here at all, because nothing it
	// sends is decoded any more, which is why the page is also given the
	// whole blocklist separately.
	Blocked bool `json:"blocked,omitempty"`
}

var srcRate = struct {
	last map[string]uint64
	at   time.Time
	ps   map[string]float64
}{last: map[string]uint64{}, ps: map[string]float64{}}

func srcKey(si collector.SourceInfo) string {
	return si.Exporter + "|" + si.Proto + "|" + strconv.Itoa(int(si.Domain))
}

// sampleSources updates per-exporter record rates; called every few seconds.
func (s *Server) sampleSources(now time.Time) {
	// List the sources before taking s.mu: that lock also guards the
	// sessions, and a full table must not keep sign-ins waiting.
	srcs := s.Col.Sources()
	s.mu.Lock()
	defer s.mu.Unlock()
	dt := now.Sub(srcRate.at).Seconds()
	for _, si := range srcs {
		k := srcKey(si)
		if last, ok := srcRate.last[k]; ok && dt > 0.5 {
			r := float64(si.Records-last) / dt
			if old, ok := srcRate.ps[k]; ok {
				r = old*0.6 + r*0.4
			}
			srcRate.ps[k] = r
		}
		srcRate.last[k] = si.Records
	}
	srcRate.at = now
}

func (s *Server) sources(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	out := []sourceOut{}
	stale := []map[string]any{}
	srcs := s.Col.Sources()
	ifaces := s.Col.IfaceChecks(now)
	agrees := countersAgree(ifaces)
	// s.mu guards the sessions as well as these rates; hold it only to
	// read the rates out, not for the whole listing.
	s.mu.Lock()
	recPS := make(map[string]float64, len(srcs))
	for _, si := range srcs {
		recPS[srcKey(si)] = srcRate.ps[srcKey(si)]
	}
	s.mu.Unlock()
	active := map[string]bool{}
	for _, si := range srcs {
		if now.Sub(si.LastSeen) < 2*time.Minute {
			active[si.Exporter] = true
		}
	}
	for _, si := range srcs {
		o := sourceOut{SourceInfo: si, Status: "ok", Issues: []string{}}
		o.RecPS = recPS[srcKey(si)]
		issue := func(level, code string) {
			o.Issues = append(o.Issues, code)
			if level == "bad" || o.Status == "ok" {
				o.Status = level
			}
		}
		if now.Sub(si.LastSeen) > 2*time.Minute {
			issue("bad", "silent")
		}
		switch si.SamplingState {
		case "waiting":
			issue("warn", "waiting_sampling")
		case "assumed1":
			issue("warn", "assumed_unsampled")
		}
		// Gaps in the datagram numbers are only a hint: some switches (H3C)
		// skip numbers while sending everything. Where the device's own
		// interface counters agree with the samples, nothing is missing and
		// the hint is not shown.
		if si.TransitPct >= 1 && !agrees[si.Exporter] {
			issue("warn", "loss")
		}
		if si.DropPct >= 1 {
			issue("warn", "agent_drops")
		}
		if si.NoTemplate > 0 && si.Templates == 0 {
			issue("warn", "no_template")
		}
		if si.ClockSkew > 2*time.Minute || si.ClockSkew < -2*time.Minute {
			issue("warn", "clock_skew")
		}
		if si.DecodeErrors > 0 && si.DecodeErrors*100 > si.Packets {
			issue("warn", "decode_errors")
		}
		if si.InvalidSamples > 0 {
			issue("warn", "invalid_samples")
		}
		// silent for an hour while the same device sends otherwise (a
		// changed export version or domain): listed apart, not as a fault
		if now.Sub(si.LastSeen) > time.Hour && active[si.Exporter] {
			stale = append(stale, map[string]any{"exporter": si.Exporter, "proto": si.Proto, "domain": si.Domain, "last_seen": si.LastSeen})
			continue
		}
		out = append(out, o)
	}
	ls := []map[string]any{}
	for _, l := range s.Col.Listeners {
		ls = append(ls, map[string]any{"addr": l.Addr, "proto": l.Proto, "packets": l.Packets.Load(),
			"undecoded": l.Undecoded.Load(), "dropped": l.Dropped.Load(), "panics": l.Panics.Load(), "rcvbuf": l.RcvBuf})
	}
	blocked := []collector.Block{}
	res := map[string]any{"sources": out, "listeners": ls, "stale": stale, "stream": s.Col.StreamStatus(), "ifaces": ifaces,
		"state_limited": s.Col.StateLimited.Load(), "blocked": blocked}
	if s.Col != nil && s.Col.Block != nil {
		bl := s.Col.Block.List()
		res["blocked"] = bl
		on := make(map[string]bool, len(bl))
		for _, b := range bl {
			on[b.Address] = true
		}
		for i := range out {
			out[i].Blocked = on[out[i].Exporter]
		}
		for _, st := range stale {
			if a, ok := st["exporter"].(string); ok && on[a] {
				st["blocked"] = true
			}
		}
	}

	writeJSON(w, http.StatusOK, res)
}

// ---------------------------------------------------------------- misc

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	u := s.Store.Usage()
	s.rates.mu.Lock()
	rec, rows := s.rates.recPerSec, s.rates.rowRate
	s.rates.mu.Unlock()
	// Disk: what is used and free, and, once there is a day of data, how much
	// the kept days of detail will need at the current rate. Retention
	// deletes older data, so the disk does not fill as long as that fits.
	free := diskFree(s.DataDir)
	need := int64(-1)
	if !u.Oldest.IsZero() {
		age := time.Since(u.Oldest).Hours() / 24
		if age >= 1 && u.DiskBytes > 0 {
			need = int64(float64(u.DiskBytes) / age * float64(s.Store.RetentionDays()))
		}
	}
	guardCut, diskShort := s.Store.GuardCut()
	guardMs := int64(0)
	if !guardCut.IsZero() {
		guardMs = guardCut.UnixMilli()
	}
	summaryGuardMs := int64(0)
	if t := s.Store.SummaryGuardCut(); !t.IsZero() {
		summaryGuardMs = t.UnixMilli()
	}
	warn := 0
	listen := s.Listen
	if listen == nil {
		listen = []ListenInfo{}
	}
	srcs := s.Col.Sources()
	for _, si := range srcs {
		if si.SamplingState == "waiting" || si.LostPct >= 1 || si.InvalidSamples > 0 || time.Since(si.LastSeen) > 2*time.Minute {
			warn++
		}
	}
	stream := s.Col.StreamStatus()
	if stream.Silent {
		warn++ // the bound device is silent and others are being turned away
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version": s.Version, "build": s.BuildKind, "tls": s.certInfo(), "now": time.Now().UnixMilli(), "settle_s": store.Settle().Seconds(), "demo": s.Demo, "uptime": int64(time.Since(s.Started).Seconds()),
		"records_per_sec": rec, "rows_per_sec": rows, "dropped": s.Pipe.Dropped.Load(), "dup_rows": s.Pipe.DupRows.Load(), "dedup_full": s.Pipe.DedupFull.Load(),
		"counter_samples": s.Pipe.CounterSamples.Load(), "dropped_counters": s.Pipe.DroppedCounters.Load(), "history_days": s.Store.SummaryDays(), "write_errors": s.Pipe.WriteErrs.Load(), "implausible": s.Pipe.Implausible.Load(), "invalid_samples": s.Col.InvalidSamples.Load(), "last_error": s.Pipe.LastError(),
		"disk_bytes": u.DiskBytes, "disk_free": free, "disk_need": need, "retention_days": s.Store.RetentionDays(), "oldest": u.Oldest.UnixMilli(), "guard_cut": guardMs, "disk_short": diskShort,
		"summary_guard_cut": summaryGuardMs, "summary_folded": s.Store.SummaryFolded(), "disk_dropped": s.Store.DiskDropped(),
		"hot_rows": u.HotRows, "segments": u.Segments, "segment_rows": u.SegmentRows,
		"dns_upstream": s.DNS.Upstream(), "dns_queries": s.DNS.Queries,
		"waiting": s.waitingOn(srcs), "source_warnings": warn, "skewed": s.Col.Skewed.Load(), "state_limited": s.Col.StateLimited.Load(), "go": runtime.Version(),
		"sources": len(srcs), "listen": listen, "addrs": LocalIPs(), "stream": stream,
	})
}

func (s *Server) resolve(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IPs []string `json:"ips"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
		fail(w, err)
		return
	}
	if len(in.IPs) > 500 {
		in.IPs = in.IPs[:500]
	}
	out := map[string]string{}
	var ask []string
	for _, ip := range in.IPs {
		_, err := netip.ParseAddr(ip)
		if err != nil {
			continue
		}
		ask = append(ask, ip)
	}
	for ip, n := range s.DNS.Lookup(ask, 800*time.Millisecond) {
		out[ip] = n
	}
	writeJSON(w, http.StatusOK, out)
}

// series: a measure over time split by one dimension (top values and the
// rest), for the detail charts.
func (s *Server) series(w http.ResponseWriter, r *http.Request) {
	q, err := parseQuery(r)
	if err != nil {
		fail(w, err)
		return
	}
	v := r.URL.Query()
	measure := v.Get("measure")
	if measure == "" {
		measure = "wire"
	}
	top, _ := strconv.Atoi(v.Get("top"))
	se, err := s.Store.SeriesBy(q, v.Get("by"), measure, top)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, se)
}

// history is the History page's 120-day chart: traffic per hour by
// application. It takes nothing: the period is always the 120 days before
// the current hour, and nothing can be filtered.
func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	h, err := s.Store.History(time.Now(), 8)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

// certDownload serves the certificate the web UI is using, so it can be
// checked or added to a trust store. It needs no sign-in: the same bytes
// are handed to anyone who opens the page, and somebody who does not
// trust the certificate yet cannot sign in to fetch it.
func (s *Server) certDownload(w http.ResponseWriter, r *http.Request) {
	if s.Cert == nil || s.Cert.CertPath == "" {
		apiError(w, http.StatusNotFound, "not_found")
		return
	}
	b, err := os.ReadFile(s.Cert.CertPath)
	if err != nil {
		apiError(w, http.StatusNotFound, "not_found")
		return
	}
	// Only the certificates: a file given with -tls-cert may hold the
	// private key as well, and that must never leave.
	var out []byte
	for {
		var blk *pem.Block
		blk, b = pem.Decode(b)
		if blk == nil {
			break
		}
		if blk.Type == "CERTIFICATE" {
			out = append(out, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: blk.Bytes})...)
		}
	}
	if len(out) == 0 {
		apiError(w, http.StatusNotFound, "not_found")
		return
	}
	w.Header().Set("Content-Type", "application/x-pem-file")
	w.Header().Set("Content-Disposition", `attachment; filename="vyos-sflow.crt"`)
	w.Write(out)
}

// certInfo describes the certificate the web UI is served with, so the
// settings page can show the fingerprint a browser warned about. nil over
// plain HTTP.
func (s *Server) certInfo() any {
	if s.Cert == nil {
		return nil
	}
	return map[string]any{
		"self_signed": s.Cert.SelfSigned,
		"names":       s.Cert.Names,
		"fingerprint": s.Cert.Fingerprint,
		"expires":     s.Cert.NotAfter.UTC().Format("2006-01-02"),
	}
}

// putIface names, tags or marks one interface as the default.

// records is the newest flow records, a page at a time (at most 500 rows,
// 100 by default), over at most a day; offset is how many newer ones to
// skip, and more says whether another page follows.
func (s *Server) records(w http.ResponseWriter, r *http.Request) {
	q, err := parseQuery(r)
	if err != nil {
		fail(w, err)
		return
	}
	if q.To.Sub(q.From) > 24*time.Hour {
		q.From = q.To.Add(-24 * time.Hour)
	}
	limit := min(limitParam(r, 100), 500)
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	offset = min(max(offset, 0), 100000)
	rows, err := s.Store.Records(q, limit+1, offset)
	if err != nil {
		fail(w, err)
		return
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows, "from": q.From, "to": q.To, "limit": limit, "offset": offset, "more": more})
}

// countersAgree lists the devices whose sampled interfaces carry, by the
// samples, what their own counters say they carried (within 15%, in each
// direction with traffic): their samples are all arriving.
func countersAgree(ifs []collector.IfaceCheck) map[string]bool {
	out := map[string]bool{}
	bad := map[string]bool{}
	for _, ic := range ifs {
		for _, d := range [][2]float64{{ic.EstInBps, ic.DevInBps}, {ic.EstOutBps, ic.DevOutBps}} {
			if d[1] < 1e6 { // too little traffic to judge by
				continue
			}
			if r := d[0] / d[1]; r < 0.85 || r > 1.15 {
				bad[ic.Exporter] = true
			} else {
				out[ic.Exporter] = true
			}
		}
	}
	for e := range bad {
		delete(out, e)
	}
	return out
}
