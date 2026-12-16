package main

import (
	"os"
	"strings"
	"testing"
)

// The Linux entrypoint cannot run on every developer host; real UDP behavior
// is covered in collector and full service persistence is a Linux/CGO gate.
func TestProductionOneDeviceAndRetentionWiring(t *testing.T) {
	b, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	// sFlow is taken from one device, the first that sends, kept in the data
	// directory; the old header-identity gate (agent and sub-agent given in
	// the configuration) stays gone
	for _, required := range []string{"AcceptRetentionChange: cfg.Accept48hRetention", "RawDays: store.RecordDays", "RollupDays: cfg.RollupDays()", "col.LockFirst(cfg.Data)"} {
		if !strings.Contains(src, required) {
			t.Errorf("missing retention boundary: %s", required)
		}
	}
	for _, forbidden := range []string{"SetAllowedStream(", "EnforceSingleStream: true", "StreamAgent:", "StreamSubAgent:", "VYOS_SFLOW_AGENT"} {
		if strings.Contains(src, forbidden) {
			t.Errorf("obsolete identity gate: %s", forbidden)
		}
	}
}
