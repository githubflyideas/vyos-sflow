package settings

import (
	"crypto/tls"
	"flag"
	"fmt"
	"math"
	"net"
	"net/netip"
	"path"
	"path/filepath"
	"strconv"
	"strings"
)

// retention-days is how far back the History page's day-by-day rankings
// reach: 2 by default, which is the 48 hours the TOP page has and needs no
// more; 3 to 7 opt in, the number being the oldest day tab (a setting of 5
// gives the days 2, 3, 4 and 5 days ago). A whole calendar day that far back
// needs one more day of hourly totals, which RollupDays works out. The flow
// records themselves stay 48 hours either way.
// maxDetailDays is one less than store.DetailDays (the store tests that);
// settings does not import the store.
const (
	defaultDetailDays = 2
	maxDetailDays     = 7
)

// RollupDays is how many days of hourly totals the setting needs: the day
// 5 days ago is whole only if 6 days are kept.
func (c Config) RollupDays() int {
	if c.RetentionDays > defaultDetailDays {
		return c.RetentionDays + 1
	}
	return c.RetentionDays
}

// DefaultData keeps its historical spelling ("vyso") on purpose: existing
// direct-execution installs store accounts and history there, and renaming
// it would silently start new users with an empty directory.
const DefaultData = "./vyso_sflow_data"

// DefaultAddr keeps the Web UI on loopback unless an address is chosen
// explicitly (flag, environment or the interactive prompt). sFlow keeps
// DefaultListen on all interfaces so remote exporters keep working.
const (
	DefaultAddr   = "127.0.0.1:8066"
	DefaultListen = "0.0.0.0:6343"
)

// Config is the Linux service's explicitly configured runtime boundary.
type Config struct {
	addrExplicit                              bool
	listenExplicit                            bool
	Accept48hRetention                        bool
	Addr, Listen, Data, User, TLSCert, TLSKey string
	RetentionDays, DBThreads                  int
	MemoryFraction                            float64
	// AllowRemoteHTTP is a deprecated compatibility field and has no effect.
	AllowRemoteHTTP bool
}

// Parse validates environment values first; explicit flags then override them.
// Passwords are deliberately not flags or fields that a diagnostic can print.
func Parse(args []string, getenv func(string) string) (Config, error) {
	c := Config{Addr: DefaultAddr, Listen: DefaultListen, Data: DefaultData, User: "admin", RetentionDays: defaultDetailDays, DBThreads: 1, MemoryFraction: 0.05}
	fs := flag.NewFlagSet("vyos-sflow serve", flag.ContinueOnError)

	fs.BoolVar(&c.Accept48hRetention, "accept-48h-retention", false, "explicitly accept migration of existing history to the rolling retention policy (needed only when it would delete history)")
	fs.StringVar(&c.Addr, "addr", c.Addr, "web/API address, comma-separated for several (loopback 127.0.0.1 by default; use a private interface IP or 0.0.0.0 for remote access)")
	fs.StringVar(&c.Listen, "listen", c.Listen, "one sFlow-only UDP address (all interfaces by default; private interface recommended)")
	fs.StringVar(&c.Data, "data", c.Data, "persistent data directory")
	fs.StringVar(&c.User, "user", c.User, "initial administrator")
	fs.StringVar(&c.TLSCert, "tls-cert", "", "TLS certificate PEM")
	fs.StringVar(&c.TLSKey, "tls-key", "", "TLS private key PEM")
	fs.IntVar(&c.RetentionDays, "retention-days", c.RetentionDays, "how far back the History page ranks, in days: 2 (the default), or 3 to 7 for the days 2 to that many days ago; flow records stay 48 hours")
	fs.IntVar(&c.DBThreads, "db-threads", c.DBThreads, "DuckDB query threads")
	fs.Float64Var(&c.MemoryFraction, "memory", c.MemoryFraction, "database memory fraction; Go uses a separate soft budget")
	fs.BoolVar(&c.AllowRemoteHTTP, "allow-remote-http", false, "deprecated no-op; HTTP is allowed on any configured interface")
	for env, name := range map[string]string{"ACCEPT_48H_RETENTION": "accept-48h-retention", "ADDR": "addr", "LISTEN": "listen", "DATA": "data", "USER": "user", "TLS_CERT": "tls-cert", "TLS_KEY": "tls-key", "RETENTION_DAYS": "retention-days", "DB_THREADS": "db-threads", "MEMORY_FRACTION": "memory", "ALLOW_REMOTE_HTTP": "allow-remote-http"} {
		if value := getenv("VYOS_SFLOW_" + env); value != "" {
			if err := fs.Set(name, value); err != nil {
				return c, fmt.Errorf("invalid VYOS_SFLOW_%s: %w", env, err)
			}
		}
	}
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	if fs.NArg() != 0 {
		return c, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "addr":
			c.addrExplicit = true
		case "listen":
			c.listenExplicit = true
		}
	})

	if c.RetentionDays < defaultDetailDays || c.RetentionDays > maxDetailDays {
		return c, fmt.Errorf("retention-days must be from %d to %d", defaultDetailDays, maxDetailDays)
	}
	if c.DBThreads < 1 || c.DBThreads > 256 {
		return c, fmt.Errorf("db-threads must be between 1 and 256")
	}
	if math.IsNaN(c.MemoryFraction) || math.IsInf(c.MemoryFraction, 0) || c.MemoryFraction <= 0 || c.MemoryFraction > 0.5 {
		return c, fmt.Errorf("memory must be finite and in (0,0.5]")
	}
	if c.Data == "" {
		return c, fmt.Errorf("data directory must not be empty")
	}
	if !path.IsAbs(c.Data) {
		abs, err := filepath.Abs(c.Data)
		if err != nil {
			return c, fmt.Errorf("resolve data directory: %w", err)
		}
		c.Data = abs
	}
	if c.User == "" || len(c.User) > 64 || strings.ContainsAny(c.User, ": \t\r\n") {
		return c, fmt.Errorf("invalid initial user")
	}
	if (c.TLSCert == "") != (c.TLSKey == "") {
		return c, fmt.Errorf("tls-cert and tls-key must be configured together")
	}
	if c.TLSCert != "" {
		if _, err := tls.LoadX509KeyPair(c.TLSCert, c.TLSKey); err != nil {
			return c, fmt.Errorf("invalid TLS certificate/key pair: %w", err)
		}
	}
	for _, addr := range append([]string{c.Listen}, c.Addrs()...) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return c, fmt.Errorf("invalid listen address %q: %w", addr, err)
		}
		n, err := strconv.Atoi(port)
		if err != nil || n < 0 || n > 65535 {
			return c, fmt.Errorf("invalid port in %q", addr)
		}
		if host != "" && host != "localhost" {
			if _, err := netip.ParseAddr(host); err != nil {
				return c, fmt.Errorf("address must use a numeric IP or localhost: %q", addr)
			}
		}
	}
	seen := map[string]bool{}
	for _, addr := range c.Addrs() {
		if seen[addr] {
			return c, fmt.Errorf("web address %q is listed twice; list each address once", addr)
		}
		seen[addr] = true
		host, _, _ := net.SplitHostPort(addr)
		if (host == "0.0.0.0" || host == "::" || host == "") && len(c.Addrs()) > 1 {
			return c, fmt.Errorf("web address %q already covers every interface; use it on its own", addr)
		}
	}
	return c, nil
}

// Addrs is the Web listener list: Addr holds one host:port, or several
// separated by commas to listen on several addresses at once.
func (c Config) Addrs() []string {
	parts := strings.Split(c.Addr, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}
