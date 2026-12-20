//go:build !linux && !darwin && !freebsd

package store

// diskSpace is not measured here: the disk guard stays off.
func diskSpace(string) (free, total uint64, ok bool) { return 0, 0, false }
