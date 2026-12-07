package collector

import (
	"errors"
	"fmt"
	"log"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
)

// LockFile, in the data directory, holds the address of the one device
// sFlow is taken from.
const LockFile = "sflow-device.txt"

// The collector takes sFlow from one device only: the first one that
// sends. vyos-sflow is meant for the router it runs on, whose own sFlow
// arrives from 127.0.0.1; it may also run on another machine for one
// router. Either way there is one device, and a datagram from any other
// address is dropped on arrival, before it is decoded, and counted.
//
// The device is the UDP source address, the one a firewall sees, not the
// agent address inside the datagram. It is kept in LockFile, so a restart
// does not hand the place to whichever device sends next. Release frees it
// (the cleanup page's "accept another device"), and then the next
// device to send takes it.

// LockFirst turns the one-device rule on and reads the device kept in dir
// (none yet when the file is missing). An empty dir keeps the device in
// memory only, as the temporary terminal view does. Call before Serve.
func (c *Collector) LockFirst(dir string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lockOn = true
	if dir == "" {
		return nil
	}
	c.lockPath = filepath.Join(dir, LockFile)
	b, err := os.ReadFile(c.lockPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	line := strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0])
	if line == "" {
		return nil
	}
	a, err := netip.ParseAddr(line)
	if err != nil {
		return fmt.Errorf("%s: %q is not an address; delete the file to take the next device that sends", c.lockPath, line)
	}
	c.locked = a.Unmap()
	return nil
}

// admit reports whether a datagram from this address may be decoded. With
// no device yet it may: decoding it decides whether it is sFlow, and only
// sFlow takes the place (see take). Called with c.mu held.
func (c *Collector) admit(from netip.Addr) bool {
	if !c.lockOn || !c.locked.IsValid() || from == c.locked {
		return true
	}
	c.RejectedStreams.Add(1)
	return false
}

// take makes from the device, when there is none yet. It is called for a
// datagram that decoded as sFlow, with c.mu held. Failing to write the
// file does not refuse the device: it is kept for this run, and the error
// is logged and shown in the status.
func (c *Collector) take(from netip.Addr) {
	if !c.lockOn || c.locked.IsValid() || !from.IsValid() {
		return
	}
	c.locked = from
	c.lockErr = ""
	if c.lockPath == "" {
		return
	}
	tmp := c.lockPath + ".tmp"
	err := os.WriteFile(tmp, []byte(from.String()+"\n"), 0o600)
	if err == nil {
		err = os.Rename(tmp, c.lockPath)
	}
	if err != nil {
		os.Remove(tmp)
		c.lockErr = err.Error()
		log.Printf("collector: UDP source %s accepted, but not kept for the next start: %v", from, err)
		return
	}
	log.Printf("collector: sFlow is taken from %s only; datagrams from other addresses are dropped", from)
}

// Release frees the device's place, so that the next device to send takes
// it. It returns the address that had it (invalid when none had).
func (c *Collector) Release() (netip.Addr, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	was := c.locked
	if !was.IsValid() {
		return was, nil
	}
	c.locked = netip.Addr{}
	c.lockErr = ""
	if c.lockPath != "" {
		if err := os.Remove(c.lockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return was, err
		}
	}
	log.Printf("collector: %s is no longer the accepted UDP source; the next UDP source to send takes its place", was)
	return was, nil
}

// StreamStatus is the one-device rule as the status and sources pages
// show it.
type StreamStatus struct {
	Enforced   bool `json:"enforced"`   // the rule is on
	Configured bool `json:"configured"` // a device has taken the place
	// Agent is the accepted UDP source address. The name is kept for
	// compatibility; SourceAddress says the same thing without implying
	// it is the agent address inside the sFlow header.
	Agent         string `json:"agent"`
	SourceAddress string `json:"source_address"`
	Rejected      uint64 `json:"rejected_streams"`
	Message       string `json:"message,omitempty"` // the device could not be kept
	Blocked       bool   `json:"blocked,omitempty"` // the device is on the blocklist: nothing arrives
}

func (c *Collector) StreamStatus() StreamStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := StreamStatus{Enforced: c.lockOn, Configured: c.locked.IsValid(), Rejected: c.RejectedStreams.Load(), Message: c.lockErr}
	if s.Configured {
		s.Agent = c.locked.String()
		s.SourceAddress = s.Agent
		s.Blocked = c.Block != nil && c.Block.Blocked(c.locked)
	}
	return s
}
