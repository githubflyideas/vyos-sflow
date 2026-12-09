package main

import (
	"log"
	"net"
	"net/netip"
	"strings"
)

var version = "1.5.13"
var commit = "unknown"

func logStartup(scheme string, addrs []string, listen, data string, defaultPassword bool) {
	log.Printf("vyos-sflow %s: %s://%s; sFlow UDP %s; data %s", version, scheme, strings.Join(addrs, ", "+scheme+"://"), listen, data)
	log.Print("Security notice: bind HTTP and sFlow to a private/internal interface and restrict access with firewall rules. TLS is optional; configure -tls-cert and -tls-key to encrypt web access. No routes or firewall rules are changed automatically.")
	if scheme == "http" {
		log.Print("Security notice: HTTP traffic is unencrypted, including credentials; avoid untrusted networks.")
	}
	exposed := ""
	for _, addr := range addrs {
		host, port, err := net.SplitHostPort(addr)
		if err != nil || loopbackOnly(addr) {
			continue
		}
		if ip, err := netip.ParseAddr(host); err == nil && ip.IsUnspecified() {
			exposed = scheme + "://<router-ip>:" + port
		} else {
			exposed = scheme + "://" + addr
		}
		break
	}
	if exposed == "" {
		log.Print("Listening on 127.0.0.1 only. Open it via SSH tunnel (ssh -N -L 8066:127.0.0.1:8066 <user>@<router-ip>), a reverse proxy on this machine, or restart and choose the LAN address.")
		return
	}
	log.Printf("Open %s in your browser.", exposed)
	log.Print("If the page does not open, check the VyOS firewall: allow TCP 8066 (web) and UDP 6343 (sFlow) to the router itself.")
	if defaultPassword {
		log.Print("The default password is still set; sign in and change it now.")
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
