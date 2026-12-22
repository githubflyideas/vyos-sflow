package main

import (
	"net"
	"net/netip"
	"os"

	"github.com/githubflyideas/vyos-sflow/internal/settings"
)

// promptAddresses asks for the Web address, then the sFlow address, at an
// interactive start. Explicit options and headless starts are never asked.
func promptAddresses(cfg *settings.Config, in, out *os.File) error {
	if err := promptWebAddress(cfg, in, out); err != nil {
		return err
	}
	return promptSFlowAddress(cfg, in, out)
}

func promptWebAddress(cfg *settings.Config, in, out *os.File) error {
	interactive, local, err := promptContext(in, out)
	if err != nil {
		return err
	}
	return cfg.PromptWebAddress(interactive, in, out, local)
}

func promptSFlowAddress(cfg *settings.Config, in, out *os.File) error {
	interactive, local, err := promptContext(in, out)
	if err != nil {
		return err
	}
	return cfg.PromptSFlowAddress(interactive, in, out, local)
}

// promptContext reports whether both ends are a terminal and, if so, the
// addresses of this machine for the list.
func promptContext(in, out *os.File) (bool, []settings.LocalAddr, error) {
	interactive := isTerminal(in) && isTerminal(out)
	var local []settings.LocalAddr
	if interactive {
		ifaces, err := net.Interfaces()
		if err != nil {
			return false, nil, err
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
	return interactive, local, nil
}
