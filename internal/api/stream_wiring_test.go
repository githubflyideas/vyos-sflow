package api

import (
	"os"
	"strings"
	"testing"
)

func TestStreamDiagnosticAndQueryWiring(t *testing.T) {
	for file, required := range map[string][]string{
		"cleanup.go": {`validateCleanupRequest(r)`, `s.Pipe.Purge(time.Time{})`, `"estimate": all`},

		"handlers.go": {`"stream": s.Col.StreamStatus()`, `"history_days": s.Store.SummaryDays()`},

		// freeing the bound device's place stays administrator-only
		"server.go": {`adminAPI("POST /api/cleanup/device", s.postReleaseDevice)`},
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range required {
			if !strings.Contains(string(b), text) {
				t.Errorf("%s missing %s", file, text)
			}
		}
	}
}
