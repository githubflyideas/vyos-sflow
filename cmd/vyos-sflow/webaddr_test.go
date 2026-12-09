package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/githubflyideas/vyos-sflow/internal/settings"
	"github.com/githubflyideas/vyos-sflow/internal/tui"
)

func TestMultiBindServesEveryAddress(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := probe.Addr().(*net.TCPAddr).Port
	probe.Close()
	dir := t.TempDir()
	cfg, err := settings.Parse([]string{"-data", dir,
		"-addr", fmt.Sprintf("127.0.0.2:%d,127.0.0.1:%d", port, port),
		"-listen", "127.0.0.1:0"}, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan tui.Options, 1)
	done := make(chan error, 1)
	go func() { done <- serveConfigured(ctx, cfg, "", ready) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	select {
	case <-ready:
	case <-time.After(30 * time.Second):
		t.Fatal("service not ready")
	}
	for _, host := range []string{"127.0.0.1", "127.0.0.2"} {
		resp, err := (&http.Client{Timeout: 5 * time.Second}).Get(fmt.Sprintf("http://%s:%d/healthz", host, port))
		if err != nil {
			t.Fatalf("%s: %v", host, err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s healthz %d", host, resp.StatusCode)
		}
	}
	url, err := os.ReadFile(filepath.Join(dir, ".tui-url"))
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf("http://127.0.0.1:%d", port); string(url) != want {
		t.Fatalf(".tui-url %q want %q (loopback preferred)", url, want)
	}
}

func TestLocalURLChoice(t *testing.T) {
	for _, tc := range []struct {
		addrs []string
		want  string
	}{
		{[]string{"192.168.1.2:8066"}, "http://192.168.1.2:8066"},
		{[]string{"192.168.1.2:8066", "127.0.0.1:8066"}, "http://127.0.0.1:8066"},
		{[]string{"0.0.0.0:8066"}, "http://127.0.0.1:8066"},
		{[]string{"[::]:8066"}, "http://127.0.0.1:8066"},
	} {
		if got := localURL("http", tc.addrs); got != tc.want {
			t.Errorf("%v: %s want %s", tc.addrs, got, tc.want)
		}
	}
}

func TestStartupExposedMessages(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	logStartup("http", []string{"192.168.1.2:8066", "127.0.0.1:8066"}, "0.0.0.0:6343", "/srv/flows", true)
	for _, text := range []string{
		"Open http://192.168.1.2:8066 in your browser.",
		"check the VyOS firewall: allow TCP 8066 (web) and UDP 6343 (sFlow)",
		"default password is still set",
	} {
		if !strings.Contains(buf.String(), text) {
			t.Errorf("missing %q in: %s", text, buf.String())
		}
	}
	buf.Reset()
	logStartup("http", []string{"127.0.0.1:8066"}, "0.0.0.0:6343", "/srv/flows", true)
	for _, text := range []string{"Listening on 127.0.0.1 only. To access it from another machine:", "1. Restart and select the LAN address.", "2. Run ssh -N -L 8066:127.0.0.1:8066 <user>@<router-ip> on your client, then open http://127.0.0.1:8066 in your browser.", "3. Configure a reverse proxy on this machine, proxying to 127.0.0.1:8066."} {
		if !strings.Contains(buf.String(), text) {
			t.Errorf("missing %q in: %s", text, buf.String())
		}
	}
	if strings.Contains(buf.String(), "default password is still set") {
		t.Error("loopback-only startup nagged about the default password")
	}
}

func TestStartupWildcardWarning(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	logStartup("http", []string{"0.0.0.0:8066"}, "0.0.0.0:6343", "/srv/flows", true)
	for _, text := range []string{"listening on all interfaces, including WAN", "allow TCP 8066 (web) and UDP 6343 (sFlow) only where intended", "default password is still set"} {
		if !strings.Contains(buf.String(), text) {
			t.Errorf("missing %q in: %s", text, buf.String())
		}
	}
}
