package store

import (
	"os"
	"testing"
)

// The tests run with plenty of disk space free, whatever disk they are on:
// a small TMPDIR would otherwise set the disk guard off and remove flow
// detail the tests expect to find. The guard's own tests give their own
// DiskSpace; TestGuardOnARealSmallDisk measures the real one.
func TestMain(m *testing.M) {
	defaultDiskSpace = func(string) (uint64, uint64, bool) { return 1 << 40, 1 << 41, true }
	os.Exit(m.Run())
}
