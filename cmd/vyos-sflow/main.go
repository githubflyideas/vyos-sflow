//go:build linux

// Command vyos-sflow is the Linux, sFlow-only traffic66 derivative.
package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/api"
	"github.com/githubflyideas/vyos-sflow/internal/auth"
	"github.com/githubflyideas/vyos-sflow/internal/bootstrap"
	"github.com/githubflyideas/vyos-sflow/internal/collector"
	"github.com/githubflyideas/vyos-sflow/internal/dnsres"
	"github.com/githubflyideas/vyos-sflow/internal/pipeline"
	"github.com/githubflyideas/vyos-sflow/internal/settings"
	"github.com/githubflyideas/vyos-sflow/internal/store"
	"github.com/githubflyideas/vyos-sflow/internal/tlscert"
	"github.com/githubflyideas/vyos-sflow/internal/tui"
	"github.com/githubflyideas/vyos-sflow/internal/web"
)

const usage = `vyos-sflow — Linux sFlow analytics with embedded DuckDB
Usage:
  vyos-sflow [serve] [flags]   receive sFlow and serve local analytics
  vyos-sflow tui [flags]       connect the terminal UI
  vyos-sflow passwd [flags]    set a persisted account password
  vyos-sflow version

Only sFlow v5 is accepted. NetFlow/IPFIX, packet capture and PCAP import are not included.
Use "vyos-sflow serve -h" for options. See packaging/ and docs/VYOS.md for installation.

Powered by githubflyideas/traffic66
`

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Printf("vyos-sflow: %v", err)
		os.Exit(1)
	}
}
func run(args []string) error {
	command := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command, args = args[0], args[1:]
	}
	if len(args) > 0 && (args[0] == "--version" || args[0] == "-version") {
		command = "version"
	}
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		if command == "serve" && len(os.Args) <= 2 {
			command = "help"
		}
	}
	switch command {
	case "version":
		fmt.Printf("vyos-sflow %s (%s)\n", version, commit)
		return nil
	case "help":
		fmt.Print(usage)
		return nil
	case "serve":
		return serve(args)
	case "tui":
		return runTUI(args)
	case "passwd":
		return passwd(args)
	default:
		return fmt.Errorf("unknown command %q; use 'vyos-sflow help'", command)
	}
}

func serve(args []string) (result error) {
	cfg, err := settings.Parse(args, os.Getenv)
	if err != nil {
		return err
	}
	if err := promptAddresses(&cfg, os.Stdin, os.Stdout); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return serveConfigured(ctx, cfg, os.Getenv("VYOS_SFLOW_PASSWORD"), nil)
}

// serveConfigured owns every resource it opens, and returns only after the
// producers have stopped, the pipeline has drained, and storage has closed.
func serveConfigured(ctx context.Context, cfg settings.Config, initialPassword string, ready chan<- tui.Options) (result error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	checker, err := bootstrap.Ensure(cfg.Data, cfg.User, initialPassword)
	if err != nil {
		return err
	}
	if os.Getenv("GOMEMLIMIT") == "" {
		lim := int64(float64(store.TotalMemory()) * cfg.MemoryFraction)
		if lim < 256<<20 {
			lim = 256 << 20
		}
		debug.SetMemoryLimit(lim)
	}
	st, err := store.Open(store.Options{Dir: cfg.Data, MemoryFraction: cfg.MemoryFraction, Threads: cfg.DBThreads, RawDays: store.RecordDays, RollupDays: cfg.RollupDays(), AcceptRetentionChange: cfg.Accept48hRetention})
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, st.Close()) }()
	pipe := pipeline.New(pipeline.Config{L2Overhead: 18}, st)
	col := collector.New(pipe)
	// sFlow is taken from one device: the first that sends (see collector.LockFirst)
	if err = col.LockFirst(cfg.Data); err != nil {
		return err
	}
	col.Block, err = collector.NewBlocklist(cfg.Data)
	if err != nil {
		return err
	}
	listener, err := col.Listen(cfg.Listen, "sflow")
	if err != nil {
		return err
	}
	// Producers stop first. The pipeline's independent context remains live
	// until every producer has exited, and is drained before closing DuckDB.
	producers, stopProducers := context.WithCancel(context.Background())
	pipeCtx, stopPipe := context.WithCancel(context.Background())
	pipeDone := make(chan struct{})
	go func() { defer close(pipeDone); pipe.Run(pipeCtx) }()
	var wg sync.WaitGroup
	launch := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }
	launch(func() { col.Serve(producers, listener) })
	launch(func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-producers.Done():
				return
			case now := <-ticker.C:
				col.Tick(now)
			}
		}
	})
	defer func() {
		stopProducers()
		wg.Wait()
		stopPipe()
		<-pipeDone
		if err := col.Block.Flush(); err != nil {
			result = errors.Join(result, err)
		}
		if n := pipe.WriteErrs.Load(); n > 0 {
			result = errors.Join(result, fmt.Errorf("%d storage errors during this run: %s", n, pipe.LastError()))
		}
	}()
	tokenBytes := make([]byte, 24)
	if _, err := rand.Read(tokenBytes); err != nil {
		return err
	}
	token := hex.EncodeToString(tokenBytes)
	tokenPath := filepath.Join(cfg.Data, ".tui-token")
	if err := writePrivate(tokenPath, token); err != nil {
		return err
	}
	defer os.Remove(tokenPath)
	// The API tokens for scripts live in the data directory and survive
	// restarts, so a monitoring system can be given the read-only one
	// once. They are made on first start; no setting turns them on.
	apiTok, apiTokRO := ensureAPITokens(cfg.Data)
	_, port, _ := net.SplitHostPort(listener.LocalAddr())
	srv := &api.Server{Store: st, Pipe: pipe, Col: col, DNS: dnsres.New(dnsres.Options{PerSecond: 50, MaxConcurr: 32, TTL: 10 * time.Minute}),
		Static: web.FS(), Version: version, BuildKind: "community", Check: checker.Check, Exists: checker.Exists, Accounts: checker, LocalTok: token, APITok: apiTok, APITokRO: apiTokRO, DataDir: cfg.Data, Started: time.Now(),
		Listen: []api.ListenInfo{{Name: "sflow", Port: port}}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if st.DB.PingContext(ctx) != nil || pipe.FailedSince(time.Now().Add(-5*time.Minute)) {
			http.Error(w, "storage unhealthy", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, "{\"status\":\"ok\",\"version\":%q}\n", version)
	})
	mux.Handle("/", srv.Handler())
	// One listener per chosen address, one server and one TLS certificate
	// for all of them.
	var lns []net.Listener
	closeListeners := func() {
		for _, ln := range lns {
			ln.Close()
		}
	}
	for _, addr := range cfg.Addrs() {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			closeListeners()
			return err
		}
		lns = append(lns, ln)
	}
	defer closeListeners()
	scheme := "http"
	if cfg.TLSCert != "" || cfg.TLSKey != "" {
		// the page shows what it is served with: names, expiry and the
		// fingerprint a browser warning quotes, and /tls.crt hands it out
		conf, info, err := tlscert.Load(cfg.Data, cfg.TLSCert, cfg.TLSKey)
		if err != nil {
			return err
		}
		srv.Cert = &info
		for i, ln := range lns {
			lns[i] = tls.NewListener(ln, conf)
		}
		scheme = "https"
	}
	hs := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second}
	httpDone := make(chan error, len(lns))
	for _, ln := range lns {
		go func(ln net.Listener) { httpDone <- hs.Serve(ln) }(ln)
	}
	bound := make([]string, len(lns))
	for i, ln := range lns {
		bound[i] = ln.Addr().String()
	}
	// tui -data finds this run's web address here, so a service on a port
	// other than 8066 can still be attached to
	urlPath := filepath.Join(cfg.Data, ".tui-url")
	local := localURL(scheme, bound)
	if err := writePrivate(urlPath, local); err != nil {
		return err
	}
	defer os.Remove(urlPath)
	logStartup(scheme, bound, listener.LocalAddr(), cfg.Data, checker.HasDefault())
	if ready != nil {
		select {
		case ready <- tui.Options{URL: local, Token: token}:
		case <-ctx.Done():
		}
	}
	select {
	case <-ctx.Done():
	case err := <-httpDone:
		if !errors.Is(err, http.ErrServerClosed) {
			result = err
		}
	}
	stopProducers()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := hs.Shutdown(shutdown); err != nil {
		hs.Close()
		result = errors.Join(result, err)
	}
	return result
}

func dataDefault() string {
	if d := os.Getenv("VYOS_SFLOW_DATA"); d != "" {
		return d
	}
	return settings.DefaultData
}
func runTUI(args []string) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	return runTUICommand(ctx, args, commandHooks{
		sessionHooks: sessionHooks{backend: temporaryBackend, view: tui.Run},
		terminal:     tui.IsTerminal, getenv: os.Getenv, available: localServiceAvailable, secret: tui.ReadSecret,
	})
}

func temporaryBackend(ctx context.Context, dir, listen string, ready chan<- tui.Options) error {
	// Ignore persistent-service environment settings. Only the newly created
	// owned directory receives this private, initialized session account.
	cfg, err := settings.Parse([]string{"-data", dir, "-addr", "127.0.0.1:0", "-listen", listen}, func(string) string { return "" })
	if err != nil {
		return err
	}
	return serveConfigured(ctx, cfg, auth.Generate(), ready)
}
func passwd(args []string) error {
	fs := flag.NewFlagSet("passwd", flag.ContinueOnError)
	data := fs.String("data", dataDefault(), "service data directory")
	user := fs.String("user", "admin", "account name")
	generate := fs.Bool("generate", false, "generate and print a new password")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *user == "" || strings.ContainsAny(*user, ": \t\r\n") || len(*user) > 64 {
		return fmt.Errorf("a user name cannot be empty or contain spaces or colons")
	}
	pw := os.Getenv("VYOS_SFLOW_PASSWORD")
	if *generate {
		pw = auth.Generate()
	} else if pw == "" {
		a, err := tui.ReadSecret("new password: ")
		if err != nil {
			return err
		}
		b, err := tui.ReadSecret("again: ")
		if err != nil {
			return err
		}
		if a != b {
			return fmt.Errorf("passwords differ")
		}
		pw = a
	}
	if len(pw) < 12 {
		return fmt.Errorf("use at least 12 characters")
	}
	if err := os.MkdirAll(*data, 0700); err != nil {
		return err
	}
	es, err := auth.Load(*data)
	if err != nil {
		return err
	}
	what := "added the new user"
	for _, e := range es {
		if e.User == *user {
			what = "changed the password of"
		}
	}
	if err := auth.Set(*data, *user, pw); err != nil {
		return err
	}
	if *generate {
		fmt.Println(pw)
	}
	fmt.Printf("%s %s; restart the service to end sessions opened with an old password\n", what, *user)
	return nil
}

// localURL is how a program on this machine reaches the web UI: loopback
// when it is bound, an all-interfaces address through loopback, otherwise
// the first bound address.
func localURL(scheme string, addrs []string) string {
	for _, a := range addrs {
		if host, _, err := net.SplitHostPort(a); err == nil && (host == "127.0.0.1" || host == "::1") {
			return scheme + "://" + a
		}
	}
	best := ""
	for _, a := range addrs {
		host, port, err := net.SplitHostPort(a)
		if err != nil {
			continue
		}
		ip := net.ParseIP(host)
		switch {
		case ip != nil && ip.IsLoopback():
			return scheme + "://" + net.JoinHostPort(host, port)
		case ip == nil || ip.IsUnspecified():
			if best == "" {
				best = scheme + "://" + net.JoinHostPort("127.0.0.1", port)
			}
		case best == "":
			best = scheme + "://" + net.JoinHostPort(host, port)
		}
	}
	if best == "" {
		return scheme + "://127.0.0.1:8066"
	}
	return best
}

// ensureAPITokens returns the read-write and read-only API tokens,
// making each on first start and keeping it across restarts: the files
// api-token and api-token-readonly in the data directory, readable only
// by this user. A file that exists is used as it stands, so replacing
// its contents rotates the token; an empty file disables that tier and
// is not refilled. A token that cannot be made or read is reported and
// left disabled rather than stopping the service: collection matters
// more than the script interface.
func ensureAPITokens(dataDir string) (readWrite, readOnly string) {
	for _, f := range []struct {
		name string
		out  *string
	}{{"api-token", &readWrite}, {"api-token-readonly", &readOnly}} {
		path := filepath.Join(dataDir, f.name)
		b, err := os.ReadFile(path)
		if err == nil {
			*f.out = strings.TrimSpace(string(b))
			continue
		}
		if !os.IsNotExist(err) {
			log.Printf("api token %s: %v (that tier is disabled)", path, err)
			continue
		}
		raw := make([]byte, 24)
		if _, err := rand.Read(raw); err != nil {
			log.Printf("api token %s: %v (that tier is disabled)", path, err)
			continue
		}
		*f.out = hex.EncodeToString(raw)
		if err := writePrivate(path, *f.out+"\n"); err != nil {
			log.Printf("api token %s: %v (that tier is disabled)", path, err)
			*f.out = ""
			continue
		}
		log.Printf("api token made: %s", path)
	}
	if readWrite != "" && readWrite == readOnly {
		// One value cannot be both tiers: authentication matches the
		// read-write tier first, so the read-only file would silently
		// grant write access. Disable it until the files differ.
		log.Printf("api token: api-token and api-token-readonly hold the same value; the read-only tier is disabled until they differ")
		readOnly = ""
	}
	return readWrite, readOnly
}

// writePrivate writes a file only this user can read. A file left by an
// earlier run is removed first rather than written over: os.WriteFile keeps
// the permissions an existing file has, so a token written into a file
// someone had made readable, or a link they had put there, would be
// readable to them too.
func writePrivate(path, content string) error {
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(content); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
