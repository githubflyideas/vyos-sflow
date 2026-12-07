package collector

import (
	"errors"
	"fmt"
	"log"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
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
//
// The place is never freed on its own, however long the device stays
// silent: an automatic expiry would hand it to whoever waited, or to
// whoever silenced the real device. Instead the silence is shown — when
// the device last sent, and how much from other devices was turned away
// since — so the operator can free the place by hand. The last-heard
// time and the rejected count are kept in LockFile under the address, so
// a restart does not reset the silence to zero.

// LockFirst turns the one-device rule on and reads the device kept in dir
// (none yet when the file is missing). An empty dir keeps the device in
// memory only, as the temporary terminal view does. Call before Serve.
func (c *Collector) LockFirst(dir string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lockOn = true
	c.lockStarted = time.Now()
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
	lines := strings.Split(string(b), "\n")
	line := strings.TrimSpace(lines[0])
	if line == "" {
		return nil
	}
	a, err := netip.ParseAddr(line)
	if err != nil {
		return fmt.Errorf("%s: %q is not an address; delete the file to take the next device that sends", c.lockPath, line)
	}
	c.locked = a.Unmap()
	// The second line, when present, is "<last heard, unix seconds>
	// <rejected total> <rejected when last heard>". A file from before
	// it existed has only the address; the silence then counts from
	// this start, which understates it but never invents a time.
	if len(lines) > 1 {
		f := strings.Fields(lines[1])
		if len(f) == 3 {
			seen, e1 := strconv.ParseInt(f[0], 10, 64)
			total, e2 := strconv.ParseUint(f[1], 10, 64)
			base, e3 := strconv.ParseUint(f[2], 10, 64)
			if e1 == nil && e2 == nil && e3 == nil && seen > 0 && base <= total {
				c.lockedSeen = time.Unix(seen, 0)
				c.RejectedStreams.Store(total)
				c.rejectedBase = base
			}
		}
	}
	return nil
}

// saveLock writes the device and its silence state to LockFile. Called
// with c.mu held, at most once a minute unless forced, so the receive
// path never touches the disk. A failure is logged and shown in the
// status, as in take; the device stays bound either way.
func (c *Collector) saveLock(now time.Time, force bool) {
	if c.lockPath == "" || !c.locked.IsValid() {
		return
	}
	if !force && now.Sub(c.lockSaved) < time.Minute {
		return
	}
	if !force && c.lockedSeen.Equal(c.savedSeen) && c.RejectedStreams.Load() == c.savedTotal {
		return // nothing new to keep
	}
	c.lockSaved = now
	c.savedSeen = c.lockedSeen
	c.savedTotal = c.RejectedStreams.Load()
	body := c.locked.String() + "\n"
	if !c.lockedSeen.IsZero() {
		body += fmt.Sprintf("%d %d %d\n", c.lockedSeen.Unix(), c.RejectedStreams.Load(), c.rejectedBase)
	}
	tmp := c.lockPath + ".tmp"
	err := os.WriteFile(tmp, []byte(body), 0o600)
	if err == nil {
		err = os.Rename(tmp, c.lockPath)
	}
	if err != nil {
		os.Remove(tmp)
		c.lockErr = err.Error()
		log.Printf("collector: sFlow device %s accepted, but not kept for the next start: %v", c.locked, err)
		return
	}
	c.lockErr = ""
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
func (c *Collector) take(from netip.Addr, now time.Time) {
	if !c.lockOn || c.locked.IsValid() || !from.IsValid() {
		return
	}
	c.locked = from
	c.lockedSeen = now
	c.rejectedBase = c.RejectedStreams.Load()
	c.lockErr = ""
	c.saveLock(now, true)
	if c.lockErr == "" && c.lockPath != "" {
		log.Printf("collector: sFlow is taken from %s only; datagrams from other addresses are dropped", from)
	}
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
	c.lockedSeen = time.Time{}
	c.rejectedBase = c.RejectedStreams.Load()
	c.lockErr = ""
	if c.lockPath != "" {
		if err := os.Remove(c.lockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return was, err
		}
	}
	log.Printf("collector: %s is no longer the accepted UDP source; the next UDP source to send takes its place", was)
	return was, nil
}

// SilenceWarnAfter is how long the bound device may stay silent, while
// other devices are being turned away, before the pages warn about it.
// A router that merely reboots is back well within the hour; one that
// was replaced is not coming back at all.
const SilenceWarnAfter = time.Hour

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
	// LastSeenMs is when the device last sent, unix milliseconds; 0 when
	// it has not sent since before this state was kept.
	LastSeenMs int64 `json:"last_seen_ms,omitempty"`
	// SilentSeconds is how long it has been since the device last sent
	// (or since this service started, when that is all that is known).
	SilentSeconds int64 `json:"silent_seconds,omitempty"`
	// RejectedSinceSilence counts datagrams from other devices turned
	// away since the bound device last sent.
	RejectedSinceSilence uint64 `json:"rejected_since_silence,omitempty"`
	// Silent warns: silent past SilenceWarnAfter while other devices
	// it is the operator's call, never automatic.
	Silent bool `json:"silent,omitempty"`
}

func (c *Collector) StreamStatus() StreamStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := StreamStatus{Enforced: c.lockOn, Configured: c.locked.IsValid(), Rejected: c.RejectedStreams.Load(), Message: c.lockErr}
	if s.Configured {
		s.Agent = c.locked.String()
		s.SourceAddress = s.Agent
		s.Blocked = c.Block != nil && c.Block.Blocked(c.locked)
		since := c.lockedSeen
		if !since.IsZero() {
			s.LastSeenMs = since.UnixMilli()
		} else {
			since = c.lockStarted
		}
		if !since.IsZero() {
			if age := time.Since(since); age > 0 {
				s.SilentSeconds = int64(age / time.Second)
			}
			if s.Rejected > c.rejectedBase {
				s.RejectedSinceSilence = s.Rejected - c.rejectedBase
			}
			s.Silent = time.Since(since) > SilenceWarnAfter && s.RejectedSinceSilence > 0
		}
	}
	return s
}
