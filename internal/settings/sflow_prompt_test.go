package settings

import (
	"bytes"
	"io"
	"net/netip"
	"strings"
	"testing"
)

var promptLocal = []LocalAddr{
	{IP: netip.MustParseAddr("192.168.1.2"), Iface: "eth0"},
	{IP: netip.MustParseAddr("fd00::1"), Iface: "eth0"},
	{IP: netip.MustParseAddr("8.8.8.8"), Iface: "eth1"},
}

// The sFlow listener is chosen at an interactive start just as the Web
// address is: the list, Enter for this machine only, and nothing at all for
// a service, a container, a script or an explicit option.
func TestSFlowAddressPrompt(t *testing.T) {
	for _, tc := range []struct {
		name        string
		args        []string
		env         string
		tty         bool
		input, want string
		bad         bool
	}{
		{name: "headless keeps the default", want: "0.0.0.0:6343"},
		{name: "enter keeps this machine only", tty: true, input: "\n", want: "127.0.0.1:6343"},
		{name: "LAN by number", tty: true, input: "1\n", want: "192.168.1.2:6343"},
		{name: "loopback by number", tty: true, input: "2\n", want: "127.0.0.1:6343"},
		{name: "all interfaces by number", tty: true, input: "3\n", want: "0.0.0.0:6343"},
		{name: "manual LAN IP", tty: true, input: "192.168.1.2\n", want: "192.168.1.2:6343"},
		{name: "all interfaces typed", tty: true, input: "0.0.0.0\n", want: "0.0.0.0:6343"},
		{name: "several refused", tty: true, input: "1,2\n", bad: true},
		{name: "number out of the list", tty: true, input: "9\n", bad: true},
		{name: "public address refused", tty: true, input: "8.8.8.8\n", bad: true},
		{name: "not on this machine", tty: true, input: "192.168.1.3\n", bad: true},
		{name: "garbage", tty: true, input: "router\n", bad: true},
		{name: "end of input", tty: true, bad: true},
		{name: "flag", tty: true, args: []string{"-listen", "0.0.0.0:7000"}, want: "0.0.0.0:7000"},
		{name: "environment", tty: true, env: "0.0.0.0:7001", want: "0.0.0.0:7001"},
		{name: "explicit default is still explicit", tty: true, args: []string{"-listen", "0.0.0.0:6343"}, want: "0.0.0.0:6343"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Parse(tc.args, func(k string) string {
				if k == "VYOS_SFLOW_LISTEN" {
					return tc.env
				}
				return ""
			})
			if err != nil {
				t.Fatal(err)
			}
			var in io.Reader = strings.NewReader(tc.input)
			skip := !tc.tty || len(tc.args) > 0 || tc.env != ""
			if skip {
				in = forbiddenReader{}
			}
			var out bytes.Buffer
			err = c.PromptSFlowAddress(tc.tty, in, &out, promptLocal)
			if (err != nil) != tc.bad {
				t.Fatalf("err=%v", err)
			}
			if !tc.bad && c.Listen != tc.want {
				t.Fatalf("listen=%s want=%s", c.Listen, tc.want)
			}
			if c.Addr != "127.0.0.1:8066" {
				t.Fatalf("the sFlow prompt altered the Web address: %s", c.Addr)
			}
			if skip && out.Len() != 0 {
				t.Fatal("a headless or explicit start prompted")
			}
		})
	}
}

func TestSFlowPromptShape(t *testing.T) {
	c, err := Parse(nil, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := c.PromptSFlowAddress(true, strings.NewReader("\n"), &out, promptLocal); err != nil {
		t.Fatal(err)
	}
	want := "sFlow address (Enter keeps this machine only; the router's own sFlow arrives there):\n" +
		"  1) 192.168.1.2 (LAN)\n" +
		"  2) 127.0.0.1 (this machine only)  <- Enter\n" +
		"  3) 0.0.0.0 (all interfaces)\n" +
		"Choose [2], or type another LAN IP address: "
	if out.String() != want {
		t.Fatalf("prompt:\n%s\nwant:\n%s", out.String(), want)
	}
}

// The prompt asks only where to listen: a custom port stays.
func TestSFlowPromptKeepsThePort(t *testing.T) {
	c, err := Parse(nil, func(k string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	c.Listen = "0.0.0.0:16343"
	if err := c.PromptSFlowAddress(true, strings.NewReader("1\n"), io.Discard, promptLocal); err != nil {
		t.Fatal(err)
	}
	if c.Listen != "192.168.1.2:16343" {
		t.Fatalf("listen=%s", c.Listen)
	}
}

// A comma answer at the sFlow prompt points at -listen, not -addr: sFlow
// listens on one address.
func TestSFlowPromptCommaNamesListen(t *testing.T) {
	c, err := Parse(nil, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	err = c.PromptSFlowAddress(true, strings.NewReader("1,2\n"), io.Discard, promptLocal)
	if err == nil || !strings.Contains(err.Error(), "-listen") || strings.Contains(err.Error(), "-addr") {
		t.Fatalf("err=%v", err)
	}
}
