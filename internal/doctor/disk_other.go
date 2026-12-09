//go:build !linux && !darwin

package doctor

import "errors"

// freeBytes is unavailable here; the disk check reports that it could not measure rather than inventing a
// number. The box is Linux and the development machine is macOS, so this is the one file nobody runs.
func freeBytes(dir string) (int64, error) {
	return 0, errors.New("free space is not measured on this platform")
}
