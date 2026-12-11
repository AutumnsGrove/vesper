package ingest

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

// The bounds. A 25 MiB upload of XHTML compresses about five to one, so a total decompressed cap of
// 128 MiB is generous for a real book and still refuses a bomb by two orders of magnitude.
const (
	MaxEntries      = 2000
	MaxEntryBytes   = 32 << 20
	MaxTotalBytes   = 128 << 20
	MaxEntryNameLen = 255
)

var (
	// ErrTooManyEntries is an archive with more files than a book has.
	ErrTooManyEntries = errors.New("archive has more entries than the cap")
	// ErrEntryTooLarge is one entry that decompresses past the per-entry cap.
	ErrEntryTooLarge = errors.New("archive entry is larger than the per-entry cap")
	// ErrTotalTooLarge is an archive that decompresses past the total cap, which is what a bomb does.
	ErrTotalTooLarge = errors.New("archive decompresses to more than the total cap")
	// ErrUnsafePath is a name that would leave the archive: absolute, traversing, or a duplicate.
	ErrUnsafePath = errors.New("archive entry name is not a clean relative path")
	// ErrMissingEntry is a spine or container pointing at a file the archive does not contain.
	ErrMissingEntry = errors.New("archive does not contain the named entry")
)

// Guard is a zip reader that has to be asked for anything it hands out. Every read goes through the
// caps, and the running total is kept here rather than in the caller, so no code path can forget it.
type Guard struct {
	z        *zip.Reader
	maxEntry int64
	maxTotal int64

	read   int64
	seen   map[string]bool
	byName map[string]*zip.File
}

// OpenGuarded parses the central directory and refuses the archive outright if it is too big to be a
// book before decompressing anything.
func OpenGuarded(data []byte) (*Guard, error) {
	return OpenGuardedWith(bytes.NewReader(data), int64(len(data)), MaxEntryBytes, MaxTotalBytes)
}

// OpenGuardedWith is the same with the caps spelled out, so a test can shrink them to kilobytes.
func OpenGuardedWith(r io.ReaderAt, size int64, maxEntry, maxTotal int64) (*Guard, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, fmt.Errorf("%w: it is not even a zip: %w", ErrNotBook, err)
	}
	if len(z.File) > MaxEntries {
		return nil, fmt.Errorf("%w: %d entries", ErrTooManyEntries, len(z.File))
	}

	g := &Guard{z: z, maxEntry: maxEntry, maxTotal: maxTotal, byName: make(map[string]*zip.File, len(z.File))}
	seen := make(map[string]bool, len(z.File))
	for _, f := range z.File {
		name, err := cleanEntryName(f.Name)
		if err != nil {
			return nil, err
		}
		if seen[name] {
			// A duplicate name is how a "same file, different content" trick gets in. One name, one entry.
			return nil, fmt.Errorf("%w: %q appears twice", ErrUnsafePath, name)
		}
		seen[name] = true
		g.byName[name] = f
	}
	g.seen = seen
	return g, nil
}

// cleanEntryName rejects anything that could leave the extraction root, and normalises the rest so a
// lookup by the path an OPF wrote and the path the zip stored agree.
func cleanEntryName(name string) (string, error) {
	switch {
	case name == "", len(name) > MaxEntryNameLen:
		return "", fmt.Errorf("%w: %q", ErrUnsafePath, name)
	case strings.ContainsRune(name, '\\'):
		// A backslash is a separator on Windows and a filename character here. Refuse rather than pick.
		return "", fmt.Errorf("%w: %q has a backslash", ErrUnsafePath, name)
	case strings.HasPrefix(name, "/"), path.IsAbs(name), strings.Contains(name, ":"):
		return "", fmt.Errorf("%w: %q is absolute", ErrUnsafePath, name)
	}
	clean := path.Clean(name)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("%w: %q walks up", ErrUnsafePath, name)
	}
	return clean, nil
}

// Has reports whether a name is present, for the "spine points at a missing file" path.
func (g *Guard) Has(name string) bool {
	clean, err := cleanEntryName(name)
	if err != nil {
		return false
	}
	_, ok := g.byName[clean]
	return ok
}

// Read returns one entry's bytes, enforcing both caps. The limit reader is what makes the total cap
// true for a declared-size lie as well as a declared-size truth.
func (g *Guard) Read(name string) ([]byte, error) {
	clean, err := cleanEntryName(name)
	if err != nil {
		return nil, err
	}
	f, ok := g.byName[clean]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrMissingEntry, clean)
	}
	// The header's size is unsigned and the caps are ours, so compare in uint64 rather than converting the
	// header down, which is where an overflow would hide.
	if g.maxEntry >= 0 && f.UncompressedSize64 > uint64(g.maxEntry) {
		return nil, fmt.Errorf("%w: %q declares %d bytes", ErrEntryTooLarge, clean, f.UncompressedSize64)
	}
	remaining := g.maxTotal - g.read
	if remaining <= 0 {
		return nil, fmt.Errorf("%w: already read %d bytes", ErrTotalTooLarge, g.read)
	}
	limit := min(g.maxEntry, remaining)

	rc, err := f.Open()
	if err != nil {
		// A header the zip reader cannot make sense of is the file's fault, not the box's.
		return nil, fmt.Errorf("%w: open %q: %w", ErrNotBook, clean, err)
	}
	defer rc.Close()

	var buf bytes.Buffer
	n, err := io.Copy(&buf, io.LimitReader(rc, limit+1))
	if err != nil {
		// A decompression or checksum failure inside an otherwise readable zip. The two size refusals below
		// stay their own sentinels, because those are 413 and this is a 400.
		return nil, fmt.Errorf("%w: read %q: %w", ErrNotBook, clean, err)
	}
	if n > limit {
		if limit == remaining {
			return nil, fmt.Errorf("%w: past %d bytes", ErrTotalTooLarge, g.maxTotal)
		}
		return nil, fmt.Errorf("%w: %q is larger than %d bytes", ErrEntryTooLarge, clean, g.maxEntry)
	}
	g.read += n
	return buf.Bytes(), nil
}

// Total reports how many decompressed bytes have been handed out, which the note quotes.
func (g *Guard) Total() int64 { return g.read }
