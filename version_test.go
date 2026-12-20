package vyossflow

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// The embedded version is the VERSION file, in plain X.Y.Z form: the
// release machinery (tags, archive names, image tags) builds on it.
func TestVersionIsTheVersionFile(t *testing.T) {
	b, err := os.ReadFile("VERSION")
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.TrimSpace(string(b)); Version != want {
		t.Fatalf("Version = %q, VERSION file = %q", Version, want)
	}
	if !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`).MatchString(Version) {
		t.Fatalf("Version = %q, want X.Y.Z", Version)
	}
}
