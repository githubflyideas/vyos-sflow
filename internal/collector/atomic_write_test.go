package collector

import (
	"bytes"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A link planted at the old predictable temp name must not be followed:
// the write goes to a randomly named temp file and renames over the path.
func TestWriteAtomicIgnoresPlantedTempLink(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(dir, "victim.txt")
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, BlockFile)
	if err := os.Symlink(victim, path+".tmp"); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := writeAtomic(path, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep" {
		t.Errorf("planted link was followed: victim is %q", b)
	}
	if b, _ := os.ReadFile(path); string(b) != "new" {
		t.Errorf("written body %q", b)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, want 0600", fi.Mode().Perm())
	}
}

// An unusable blocklist line blocks nobody (fail open) but is logged, so
// a mistyped address is visible instead of silently doing nothing.
func TestBlocklistLogsUnusableLine(t *testing.T) {
	dir := t.TempDir()
	body := "192.0.2.1\nnot-an-address\n"
	if err := os.WriteFile(filepath.Join(dir, BlockFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(old)
	b, err := NewBlocklist(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.List()) != 1 {
		t.Errorf("usable lines kept: %d, want 1", len(b.List()))
	}
	if !strings.Contains(buf.String(), "not-an-address") {
		t.Errorf("unusable line not logged: %q", buf.String())
	}
}
