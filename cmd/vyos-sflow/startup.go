package main

import (
	"log"
	"net"
	"net/netip"
	"strings"

	vyossflow "github.com/githubflyideas/vyos-sflow"
)

// version is the release version: the VERSION file embedded by the
// root package, unless the release build stamps it with
// -ldflags "-X main.version=..." (it stamps the same value, read
// from the same file, so the two can never disagree in a release).
var version string
var commit = "unknown"

func init() {
	if version == "" {
		version = vyossflow.Version
	}
}

func logStartup(scheme string, addrs []string, listen, data string, defaultPassword bool) {
	log.Printf("vyos-sflow %s: %s://%s; sFlow UDP %s; data %s", version, scheme, strings.Join(addrs, ", "+scheme+"://"), listen, data)
	log.Print("Security notice: bind HTTP and sFlow to a private/internal interface and restrict access with firewall rules. TLS is optional; configure -tls-cert and -tls-key to encrypt web access. No routes or firewall rules are changed automatically.")
	if scheme == "http" {
		log.Print("Security notice: HTTP traffic is unencrypted, including credentials; avoid untrusted networks.")
	}
	lan, wildcard := "", ""
	for _, addr := range addrs {
		host, port, err := net.SplitHostPort(addr)
		if err != nil || loopbackOnly(addr) {
			continue
		}
		if ip, err := netip.ParseAddr(host); err == nil && ip.IsUnspecified() {
			wildcard = port
		} else if lan == "" {
			lan = scheme + "://" + addr
		}
	}
	switch {
	case wildcard != "":
		log.Print("Warning: listening on all interfaces, including WAN. Check the firewall: allow TCP 8066 (web) and UDP 6343 (sFlow) only where intended.")
		if defaultPassword {
			log.Print("The default password is still set; sign in and change it now.")
		}
	case lan != "":
		log.Printf("Open %s in your browser.", lan)
		log.Print("If the page does not open, check the VyOS firewall: allow TCP 8066 (web) and UDP 6343 (sFlow) to the router itself.")
		if defaultPassword {
			log.Print("The default password is still set; sign in and change it now.")
		}
	default:
		log.Print("Listening on 127.0.0.1 only. To access it from another machine:\n" +
			"1. Restart and select the LAN address.\n" +
			"2. Run ssh -N -L 8066:127.0.0.1:8066 <user>@<router-ip> on your client, then open http://127.0.0.1:8066 in your browser.\n" +
			"3. Configure a reverse proxy on this machine, proxying to 127.0.0.1:8066.")
	}
}

func loopbackOnly(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}
