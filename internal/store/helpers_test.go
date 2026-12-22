// Test helpers.

package store

import "testing"

// fakeDisk is a file system of total bytes whose free space the test sets.
type fakeDisk struct{ free, total uint64 }

func (d *fakeDisk) space(string) (uint64, uint64, bool) { return d.free, d.total, true }
func countRows(t *testing.T, s *Store, q string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := s.DB.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
func segmentCount(t *testing.T, s *Store) int {
	t.Helper()
	var n int
	if err := s.DB.QueryRow(`SELECT count(*) FROM segments`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

