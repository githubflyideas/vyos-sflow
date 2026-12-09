package settings

import (
	"bytes"
	"io"
	"net/netip"
	"strings"
	"testing"
)

type webPrompter interface {
	PromptWebAddress(bool, io.Reader, io.Writer, []LocalAddr) error
}
type forbiddenReader struct{}

func (forbiddenReader) Read([]byte) (int, error) { panic("headless/explicit startup read input") }

func TestOptionalWebPrompt(t *testing.T) {
	for _, tc := range []struct {
		name        string
		args        []string
		env         string
		tty         bool
		input, want string
		bad         bool
	}{
		{name: "headless", want: "127.0.0.1:8066"},
		{name: "blank", tty: true, input: "\n", want: "127.0.0.1:8066"},
		{name: "explicit all interfaces", tty: true, input: "0.0.0.0\n", want: "0.0.0.0:8066"},
		{name: "explicit all interfaces v6", tty: true, input: "::\n", want: "[::]:8066"},
		{name: "loopback", tty: true, input: "127.0.0.1\n", want: "127.0.0.1:8066"},
		{name: "loopback v6", tty: true, input: "::1\n", want: "[::1]:8066"},
		{name: "private local", tty: true, input: "192.168.1.2\n", want: "192.168.1.2:8066"},
		{name: "private v6", tty: true, input: "fd00::1\n", want: "[fd00::1]:8066"},
		{name: "not local", tty: true, input: "192.168.1.3\n", bad: true},
		{name: "public", tty: true, input: "8.8.8.8\n", bad: true},
		{name: "EOF", tty: true, bad: true},
		{name: "flag", tty: true, args: []string{"-addr", "127.0.0.1:9999"}, want: "127.0.0.1:9999"},
		{name: "environment", tty: true, env: "127.0.0.1:9998", want: "127.0.0.1:9998"},
		{name: "explicit wildcard flag", tty: true, args: []string{"-addr", "0.0.0.0:8066"}, want: "0.0.0.0:8066"},
		{name: "explicit wildcard environment", env: "0.0.0.0:8066", want: "0.0.0.0:8066"},
		{name: "choose LAN by number", tty: true, input: "1\n", want: "192.168.1.2:8066"},
		{name: "choose loopback by number", tty: true, input: "2\n", want: "127.0.0.1:8066"},
		{name: "choose all by number", tty: true, input: "3\n", want: "0.0.0.0:8066"},
		{name: "multi LAN and loopback", tty: true, input: "1,2\n", want: "192.168.1.2:8066,127.0.0.1:8066"},
		{name: "multi raw IPs", tty: true, input: "192.168.1.2,127.0.0.1\n", want: "192.168.1.2:8066,127.0.0.1:8066"},
		{name: "duplicate choice deduped", tty: true, input: "2,2\n", want: "127.0.0.1:8066"},
		{name: "number out of list", tty: true, input: "9\n", bad: true},
		{name: "empty item", tty: true, input: "1,\n", bad: true},
		{name: "wildcard combined", tty: true, input: "1,3\n", bad: true},
		{name: "garbage", tty: true, input: "router\n", bad: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := Parse(tc.args, func(k string) string {
				if k == "VYOS_SFLOW_ADDR" {
					return tc.env
				}
				return ""
			})
			if err != nil {
				t.Fatal(err)
			}
			p, ok := any(&c).(webPrompter)
			if !ok {
				t.Fatal("optional Web prompt is not implemented")
			}
			var in io.Reader = strings.NewReader(tc.input)
			skip := !tc.tty || len(tc.args) > 0 || tc.env != ""
			if skip {
				in = forbiddenReader{}
			}
			var out bytes.Buffer
			err = p.PromptWebAddress(tc.tty, in, &out, []LocalAddr{{IP: netip.MustParseAddr("192.168.1.2"), Iface: "eth0"}, {IP: netip.MustParseAddr("fd00::1"), Iface: "eth0"}, {IP: netip.MustParseAddr("8.8.8.8"), Iface: "eth1"}})
			if (err != nil) != tc.bad {
				t.Fatalf("err=%v", err)
			}
			if !tc.bad && c.Addr != tc.want {
				t.Fatalf("addr=%s want=%s", c.Addr, tc.want)
			}
			if c.Listen != "0.0.0.0:6343" {
				t.Fatal("Web prompt altered UDP")
			}
			if skip && out.Len() != 0 {
				t.Fatal("headless/explicit startup prompted")
			}
		})
	}
}

func TestPromptListShape(t *testing.T) {
	c, err := Parse(nil, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	local := []LocalAddr{
		{IP: netip.MustParseAddr("192.168.1.2"), Iface: "eth0"},
		{IP: netip.MustParseAddr("10.0.0.1"), Iface: "eth1"},
		{IP: netip.MustParseAddr("192.168.1.2"), Iface: "eth0"},
		{IP: netip.MustParseAddr("127.0.0.1"), Iface: "lo"},
	}
	if err := c.PromptWebAddress(true, strings.NewReader("\n"), &out, local); err != nil {
		t.Fatal(err)
	}
	want := "Web address (comma for several, Enter keeps this machine only):\n" +
		"  1) 192.168.1.2 (eth0, LAN)\n" +
		"  2) 10.0.0.1 (eth1, LAN)\n" +
		"  3) 127.0.0.1 (this machine only)  <- Enter\n" +
		"  4) 0.0.0.0 (all interfaces)\n" +
		"Choose [3]: "
	if out.String() != want {
		t.Fatalf("prompt:\n%s\nwant:\n%s", out.String(), want)
	}
	if c.Addr != "127.0.0.1:8066" {
		t.Fatalf("Enter gave %s, want loopback", c.Addr)
	}
}

func TestPromptWithoutLAN(t *testing.T) {
	c, err := Parse(nil, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := c.PromptWebAddress(true, strings.NewReader("2\n"), &out, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "  1) 127.0.0.1 (this machine only)  <- Enter\n  2) 0.0.0.0 (all interfaces)\nChoose [1]: ") {
		t.Fatalf("prompt without LAN:\n%s", out.String())
	}
	if c.Addr != "0.0.0.0:8066" {
		t.Fatalf("choice 2 gave %s", c.Addr)
	}
}

func TestAddrListValidation(t *testing.T) {
	for _, tc := range []struct {
		addr string
		bad  bool
	}{
		{"127.0.0.1:8066,192.168.1.2:8066", false},
		{"127.0.0.1:8066,127.0.0.1:8066", true},
		{"0.0.0.0:8066,127.0.0.1:8066", true},
		{"127.0.0.1:8066,garbage", true},
	} {
		_, err := Parse([]string{"-addr", tc.addr}, func(string) string { return "" })
		if (err != nil) != tc.bad {
			t.Errorf("-addr %q err=%v bad=%v", tc.addr, err, tc.bad)
		}
	}
}
