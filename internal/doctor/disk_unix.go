//go:build linux || darwin

package doctor

import (
	"fmt"
	"math"

	"golang.org/x/sys/unix"
)

// freeBytes is the space available to this user, not the total free space: a disk with 40 GB free and no
// quota for the container user is a full disk for our purposes.
func freeBytes(dir string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, fmt.Errorf("statfs %s: %w", dir, err)
	}
	// The field types differ between Linux and macOS (uint64/int64/uint32), so the multiplication goes
	// through float64, which is exact well past any real disk. A disk big enough to overflow an int64 is not
	// a disk this service will meet; the clamp keeps the conversion honest either way.
	avail := float64(st.Bavail) * float64(st.Bsize)
	if avail > math.MaxInt64 {
		return math.MaxInt64, nil
	}
	return int64(avail), nil //nolint:gosec // bounded by the clamp above
}
