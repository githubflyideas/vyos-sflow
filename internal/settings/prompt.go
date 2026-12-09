package settings

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// LocalAddr is one address assigned to a local interface, for the prompt list.
type LocalAddr struct {
	IP    netip.Addr
	Iface string
}

type webChoice struct{ host, label string }

// PromptWebAddress changes only the Web listener. Explicit flags/environment
// and non-interactive callers never read stdin or emit a prompt.
//
// The list puts detected private LAN addresses first as the recommendation,
// but Enter keeps 127.0.0.1: exposing the Web UI takes an explicit choice.
// Several numbers separated by commas bind several addresses; typing a raw
// private local IP, 127.0.0.1 or 0.0.0.0 also works, as before.
func (c *Config) PromptWebAddress(interactive bool, in io.Reader, out io.Writer, local []LocalAddr) error {
	if !interactive || c.addrExplicit {
		return nil
	}
	var choices []webChoice
	seen := map[netip.Addr]bool{}
	for _, a := range local {
		ip := a.IP.Unmap()
		if !ip.Is4() || !ip.IsPrivate() || seen[ip] {
			continue
		}
		seen[ip] = true
		label := ip.String() + " (LAN)"
		if a.Iface != "" {
			label = fmt.Sprintf("%s (%s, LAN)", ip, a.Iface)
		}
		choices = append(choices, webChoice{ip.String(), label})
	}
	loopback := len(choices) + 1
	choices = append(choices,
		webChoice{"127.0.0.1", "127.0.0.1 (this machine only)"},
		webChoice{"0.0.0.0", "0.0.0.0 (all interfaces)"},
	)
	var b strings.Builder
	b.WriteString("Web address (comma for several, Enter keeps this machine only):\n")
	for i, ch := range choices {
		mark := ""
		if i+1 == loopback {
			mark = "  <- Enter"
		}
		fmt.Fprintf(&b, "  %d) %s%s\n", i+1, ch.label, mark)
	}
	fmt.Fprintf(&b, "Choose [%d]: ", loopback)
	if _, err := fmt.Fprint(out, b.String()); err != nil {
		return err
	}
	line, err := bufio.NewReader(io.LimitReader(in, 1024)).ReadString('\n')
	if err != nil {
		return fmt.Errorf("read Web address: %w", err)
	}
	hosts, err := parseChoice(strings.TrimSpace(line), choices, loopback, local)
	if err != nil {
		return err
	}
	_, port, err := net.SplitHostPort(c.Addr)
	if err != nil {
		return err
	}
	addrs := make([]string, len(hosts))
	for i, h := range hosts {
		addrs[i] = net.JoinHostPort(h, port)
	}
	c.Addr = strings.Join(addrs, ",")
	return nil
}

func parseChoice(line string, choices []webChoice, loopback int, local []LocalAddr) ([]string, error) {
	if line == "" {
		return []string{"127.0.0.1"}, nil
	}
	var hosts []string
	add := func(h string) {
		for _, x := range hosts {
			if x == h {
				return
			}
		}
		hosts = append(hosts, h)
	}
	for _, tok := range strings.Split(line, ",") {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			return nil, fmt.Errorf("web address choice %q has an empty item; choose numbers like 1 or 1,%d, or type a private local IP", line, loopback)
		}
		if n, err := strconv.Atoi(tok); err == nil {
			if n < 1 || n > len(choices) {
				return nil, fmt.Errorf("web address choice %d is not in the list (1 to %d); Enter keeps 127.0.0.1", n, len(choices))
			}
			add(choices[n-1].host)
			continue
		}
		host, err := parseRawHost(tok, local)
		if err != nil {
			return nil, err
		}
		add(host)
	}
	for _, h := range hosts {
		if (h == "0.0.0.0" || h == "::") && len(hosts) > 1 {
			return nil, fmt.Errorf("web address %s already covers every interface; choose it on its own", h)
		}
	}
	return hosts, nil
}

func parseRawHost(host string, local []LocalAddr) (string, error) {
	if host == "0.0.0.0" || host == "::" {
		return host, nil
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || addr.Zone() != "" || !(addr.IsPrivate() || addr.Unmap().IsLoopback()) {
		return "", fmt.Errorf("web address must be a choice number, a private local IP, 0.0.0.0 for all interfaces, or Enter for loopback only")
	}
	if addr.Unmap().IsLoopback() {
		return addr.Unmap().String(), nil
	}
	for _, a := range local {
		if a.IP.Unmap() == addr.Unmap() {
			return addr.Unmap().String(), nil
		}
	}
	return "", fmt.Errorf("web address %s is not assigned to a local interface", host)
}
