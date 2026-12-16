package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The API tokens are made on first start, kept across restarts, rotated
// by replacing the file, and disabled by emptying it.
func TestEnsureAPITokens(t *testing.T) {
	dir := t.TempDir()
	rw, ro := ensureAPITokens(dir)
	if len(rw) != 48 || len(ro) != 48 || rw == ro {
		t.Fatalf("made tokens %q %q", rw, ro)
	}
	for _, name := range []string{"api-token", "api-token-readonly"} {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %v, want 0600", name, fi.Mode().Perm())
		}
	}
	if rw2, ro2 := ensureAPITokens(dir); rw2 != rw || ro2 != ro {
		t.Errorf("restart changed tokens: %q %q", rw2, ro2)
	}
	// Replacing the contents rotates; emptying disables and stays empty.
	if err := os.WriteFile(filepath.Join(dir, "api-token"), []byte("my-own-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "api-token-readonly"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	rw3, ro3 := ensureAPITokens(dir)
	if rw3 != "my-own-token" || ro3 != "" {
		t.Errorf("rotated/disabled tokens %q %q", rw3, ro3)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "api-token-readonly")); len(b) != 0 {
		t.Errorf("disabled token file was refilled: %q", b)
	}
}

// The same value in both files cannot be both tiers: the read-only tier
// is disabled until the files differ, so it cannot silently grant write.
func TestEnsureAPITokensIdenticalDisablesReadOnly(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"api-token", "api-token-readonly"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("same-value\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rw, ro := ensureAPITokens(dir)
	if rw != "same-value" || ro != "" {
		t.Errorf("identical tokens: rw %q ro %q, want read-only disabled", rw, ro)
	}
}
