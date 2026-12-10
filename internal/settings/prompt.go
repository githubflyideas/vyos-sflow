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
// Three choices only: the first detected private LAN address first as the
// recommendation, then 127.0.0.1, then 0.0.0.0. Enter keeps 127.0.0.1:
// exposing the Web UI takes an explicit choice. Typing a raw private local
// IP, 127.0.0.1 or 0.0.0.0 also works, as before. Listening on several
// addresses at once stays available through -addr, not the prompt.
func (c *Config) PromptWebAddress(interactive bool, in io.Reader, out io.Writer, local []LocalAddr) error {
	if !interactive || c.addrExplicit {
		return nil
	}
	addr, err := chooseAddress(in, out, local, "Web address (Enter keeps this machine only)", "web address", "to listen on several addresses use -addr with a comma-separated list", c.Addr)
	if err != nil {
		return err
	}
	c.Addr = addr
	return nil
}

// PromptSFlowAddress changes only the sFlow listener, the way PromptWebAddress
// changes the Web one: the same three choices, Enter keeps this machine only,
// and an explicit -listen or VYOS_SFLOW_LISTEN, a service, a container or a
// script never reads stdin or prompts. The port stays as it is.
func (c *Config) PromptSFlowAddress(interactive bool, in io.Reader, out io.Writer, local []LocalAddr) error {
	if !interactive || c.listenExplicit {
		return nil
	}
	addr, err := chooseAddress(in, out, local, "sFlow address (Enter keeps this machine only; the router's own sFlow arrives there)", "sFlow address", "sFlow listens on one address; set it with -listen", c.Listen)
	if err != nil {
		return err
	}
	c.Listen = addr
	return nil
}

// chooseAddress shows the list, reads one answer and returns the chosen
// listener, with the port of current.
func chooseAddress(in io.Reader, out io.Writer, local []LocalAddr, title, noun, commaHint, current string) (string, error) {
	var choices []webChoice
	for _, a := range local {
		ip := a.IP.Unmap()
		if ip.Is4() && ip.IsPrivate() {
			choices = append(choices, webChoice{ip.String(), ip.String() + " (LAN)"})
			break
		}
	}
	loopback := len(choices) + 1
	choices = append(choices,
		webChoice{"127.0.0.1", "127.0.0.1 (this machine only)"},
		webChoice{"0.0.0.0", "0.0.0.0 (all interfaces)"},
	)
	var b strings.Builder
	b.WriteString(title + ":\n")
	for i, ch := range choices {
		mark := ""
		if i+1 == loopback {
			mark = "  <- Enter"
		}
		fmt.Fprintf(&b, "  %d) %s%s\n", i+1, ch.label, mark)
	}
	fmt.Fprintf(&b, "Choose [%d], or type another LAN IP address: ", loopback)
	if _, err := fmt.Fprint(out, b.String()); err != nil {
		return "", err
	}
	line, err := bufio.NewReader(io.LimitReader(in, 1024)).ReadString('\n')
	if err != nil {
		return "", fmt.Errorf("read %s: %w", noun, err)
	}
	hosts, err := parseChoice(strings.TrimSpace(line), choices, loopback, local, noun, commaHint)
	if err != nil {
		return "", err
	}
	_, port, err := net.SplitHostPort(current)
	if err != nil {
		return "", err
	}
	addrs := make([]string, len(hosts))
	for i, h := range hosts {
		addrs[i] = net.JoinHostPort(h, port)
	}
	return strings.Join(addrs, ","), nil
}

func parseChoice(line string, choices []webChoice, loopback int, local []LocalAddr, noun, commaHint string) ([]string, error) {
	if line == "" {
		return []string{"127.0.0.1"}, nil
	}
	if strings.Contains(line, ",") {
		return nil, fmt.Errorf("%s choice %q: pick one number or one IP here; %s", noun, line, commaHint)
	}
	if n, err := strconv.Atoi(line); err == nil {
		if n < 1 || n > len(choices) {
			return nil, fmt.Errorf("%s choice %d is not in the list (1 to %d); Enter keeps 127.0.0.1", noun, n, len(choices))
		}
		return []string{choices[n-1].host}, nil
	}
	host, err := parseRawHost(line, local, noun)
	if err != nil {
		return nil, err
	}
	return []string{host}, nil
}

func parseRawHost(host string, local []LocalAddr, noun string) (string, error) {
	if host == "0.0.0.0" || host == "::" {
		return host, nil
	}
	addr, err := netip.ParseAddr(host)
	if err != nil || addr.Zone() != "" || !(addr.IsPrivate() || addr.Unmap().IsLoopback()) {
		return "", fmt.Errorf("%s must be a choice number, a private local IP, 0.0.0.0 for all interfaces, or Enter for loopback only", noun)
	}
	if addr.Unmap().IsLoopback() {
		return addr.Unmap().String(), nil
	}
	for _, a := range local {
		if a.IP.Unmap() == addr.Unmap() {
			return addr.Unmap().String(), nil
		}
	}
	return "", fmt.Errorf("%s %s is not assigned to a local interface", noun, host)
}
