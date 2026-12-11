package store

import (
	"os"
	"path/filepath"
	"testing"
)

// Segment deletion refuses paths outside the data directory, so a
// hand-edited catalog cannot turn cleanup into deleting other files.
func TestRemoveSegmentRefusesOutsideDataDir(t *testing.T) {
	dir := t.TempDir()
	s := &Store{opt: Options{Dir: dir}}
	outside := filepath.Join(t.TempDir(), "elsewhere.parquet")
	if err := os.WriteFile(outside, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.removeSegment(outside); err == nil {
		t.Error("outside path accepted")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("outside file was deleted: %v", err)
	}
	inside := filepath.Join(dir, "raw", "2026-12-11", "seg.parquet")
	if err := os.MkdirAll(filepath.Dir(inside), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.removeSegment(inside); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(inside); !os.IsNotExist(err) {
		t.Errorf("inside file not deleted: %v", err)
	}
	if s.insideDataDir(dir) {
		t.Error("the data directory itself counts as inside")
	}
}
