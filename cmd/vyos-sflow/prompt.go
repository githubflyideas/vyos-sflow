package main

import (
	"net"
	"net/netip"
	"os"

	"github.com/githubflyideas/vyos-sflow/internal/settings"
)

func promptWebAddress(cfg *settings.Config, in, out *os.File) error {
	interactive := isTerminal(in) && isTerminal(out)
	var local []settings.LocalAddr
	if interactive {
		ifaces, err := net.Interfaces()
		if err != nil {
			return err
		}
		for _, iface := range ifaces {
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, a := range addrs {
				if p, err := netip.ParsePrefix(a.String()); err == nil {
					local = append(local, settings.LocalAddr{IP: p.Addr(), Iface: iface.Name})
				}
			}
		}
	}
	return cfg.PromptWebAddress(interactive, in, out, local)
}
