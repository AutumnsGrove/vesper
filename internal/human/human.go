// Package human formats the few numbers a person reads in a report. It exists so a byte count is written the
// same way in doctor and in `vesper snapshot`, and so the rounding has a test rather than two copies.
package human

import "fmt"

var units = [...]string{"KiB", "MiB", "GiB", "TiB", "PiB", "EiB"}

// Bytes is a size in binary units with one decimal, because a disk is measured in powers of two and "1.4 MiB"
// is easier to hold than 1468006. Below 1 KiB it stays in bytes, where a decimal would be noise.
func Bytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	value := float64(n)
	i := -1
	for value >= 1024 && i < len(units)-1 {
		value /= 1024
		i++
	}
	return fmt.Sprintf("%.1f %s", value, units[i])
}
