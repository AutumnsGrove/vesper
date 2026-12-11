package ingest

import (
	"archive/zip"
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestTooManyEntries(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i <= MaxEntries; i++ {
		if _, err := zw.Create("f" + string(rune('a'+i%26)) + strings.Repeat("x", i%3) + ".xhtml"); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenGuarded(buf.Bytes()); !errors.Is(err, ErrTooManyEntries) {
		t.Fatalf("err = %v, want ErrTooManyEntries", err)
	}
}

// A 25 MiB upload that decompresses to gigabytes is the bomb the caps exist for. The per-entry cap is
// what stops it before the read, and the limit reader is what stops it when the header lies.
func TestEntryTooLarge(t *testing.T) {
	big := bytes.Repeat([]byte("a"), 2<<20)
	data := zipOf(t, map[string]string{"huge.xhtml": string(big)})

	g, err := OpenGuardedWith(bytes.NewReader(data), int64(len(data)), 1<<20, MaxTotalBytes)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := g.Read("huge.xhtml"); !errors.Is(err, ErrEntryTooLarge) {
		t.Fatalf("err = %v, want ErrEntryTooLarge", err)
	}
}

// The total cap is a running total across entries, not a per-entry notion: three entries that are each
// fine can still add up to more than the book is allowed to decompress.
func TestTotalTooLarge(t *testing.T) {
	chunk := strings.Repeat("b", 400<<10)
	data := zipOf(t, map[string]string{
		"a.xhtml": chunk,
		"b.xhtml": chunk,
		"c.xhtml": chunk,
	})

	g, err := OpenGuardedWith(bytes.NewReader(data), int64(len(data)), 512<<10, 900<<10)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := g.Read("a.xhtml"); err != nil {
		t.Fatalf("first entry: %v", err)
	}
	if _, err := g.Read("b.xhtml"); err != nil {
		t.Fatalf("second entry: %v", err)
	}
	if _, err := g.Read("c.xhtml"); !errors.Is(err, ErrTotalTooLarge) {
		t.Fatalf("err = %v, want ErrTotalTooLarge (read %d bytes)", err, g.Total())
	}
}

func TestUnsafePaths(t *testing.T) {
	// The unit first, so a name that archive/zip refuses to write is still covered.
	for _, name := range []string{
		"../evil.xhtml",
		"OEBPS/../../evil.xhtml",
		"/etc/passwd",
		`OEBPS\ch1.xhtml`,
		"C:/windows/x.xhtml",
		"",
		strings.Repeat("a", MaxEntryNameLen+1),
		"..",
	} {
		if _, err := cleanEntryName(name); !errors.Is(err, ErrUnsafePath) {
			t.Errorf("cleanEntryName(%q) = %v, want ErrUnsafePath", name, err)
		}
	}
	if got, err := cleanEntryName("OEBPS/./ch1.xhtml"); err != nil || got != "OEBPS/ch1.xhtml" {
		t.Errorf("cleanEntryName kept a redundant segment: %q, %v", got, err)
	}

	// Then the archive, because a real book has one of these in the central directory and never calls
	// cleanEntryName by hand.
	for _, name := range []string{"../evil.xhtml", "/etc/passwd", `OEBPS\ch1.xhtml`} {
		if _, err := OpenGuarded(zipWithRawName(t, name)); !errors.Is(err, ErrUnsafePath) {
			t.Errorf("archive with %q: err = %v, want ErrUnsafePath", name, err)
		}
	}
}

// zipWithRawName writes one entry with the name exactly as given, because archive/zip's Create would
// otherwise be the only thing between this test and the real thing.
func zipWithRawName(t *testing.T, name string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.CreateRaw(&zip.FileHeader{Name: name, Method: zip.Store})
	if err != nil {
		t.Fatalf("create raw %q: %v", name, err)
	}
	if _, err := w.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Two entries with one name is how "the file you checked is not the file you read" gets in.
func TestDuplicateEntryName(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, body := range []string{"first", "second"} {
		w, err := zw.Create("OEBPS/ch1.xhtml")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenGuarded(buf.Bytes()); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("err = %v, want ErrUnsafePath", err)
	}
}

func TestReadMissingEntry(t *testing.T) {
	data := zipOf(t, map[string]string{"OEBPS/ch1.xhtml": "<p>fine</p>"})
	g, err := OpenGuarded(data)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := g.Read("OEBPS/ch2.xhtml"); !errors.Is(err, ErrMissingEntry) {
		t.Fatalf("err = %v, want ErrMissingEntry", err)
	}
	if !g.Has("OEBPS/ch1.xhtml") || g.Has("OEBPS/ch2.xhtml") {
		t.Error("Has disagrees with Read")
	}
}

// A container that points outside the archive is refused by the same guard as a hostile entry name.
func TestContainerRootfileTraversal(t *testing.T) {
	data := zipOf(t, map[string]string{
		"META-INF/container.xml": `<?xml version="1.0"?>
<container><rootfiles><rootfile full-path="../content.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`,
		"OEBPS/content.opf": `<?xml version="1.0"?><package><spine><itemref idref="c1"/></spine></package>`,
	})
	_, err := ReadEPUB(data)
	if !errors.Is(err, ErrMissingEntry) && !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("err = %v, want a refusal", err)
	}
}

// Something that is not a zip at all, or a zip that is not a book, is a refusal the API turns into a 400: a bad
// upload is not a box fault.
func TestBrokenBooksAreNotBoxFaults(t *testing.T) {
	_, err := ReadEPUB([]byte("%PDF-1.7 not a zip at all"))
	if !errors.Is(err, ErrNotBook) {
		t.Errorf("a pdf named .epub gave %v, want ErrNotBook", err)
	}
	for name, files := range map[string]map[string]string{
		"no container": {"OEBPS/content.opf": "<package/>"},
		"no rootfile": {
			"META-INF/container.xml": `<container><rootfiles></rootfiles></container>`,
		},
		"empty spine": {
			"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OEBPS/content.opf"/></rootfiles></container>`,
			"OEBPS/content.opf":      `<package><manifest/><spine/></package>`,
		},
		"no chapters": {
			"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OEBPS/content.opf"/></rootfiles></container>`,
			"OEBPS/content.opf":      `<package><manifest><item id="c1" href="c1.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="c1"/></spine></package>`,
			"OEBPS/c1.xhtml":         `<html><body><p> </p></body></html>`,
		},
		"spine names a missing id": {
			"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OEBPS/content.opf"/></rootfiles></container>`,
			"OEBPS/content.opf":      `<package><manifest><item id="c1" href="c1.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="c9"/></spine></package>`,
			"OEBPS/c1.xhtml":         `<html><body><p>Words.</p></body></html>`,
		},
		"unreadable opf": {
			"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OEBPS/content.opf"/></rootfiles></container>`,
			"OEBPS/content.opf":      `<package><spine><`,
		},
	} {
		if _, err := ReadEPUB(zipOf(t, files)); !errors.Is(err, ErrNotBook) {
			t.Errorf("%s: err = %v, want ErrNotBook", name, err)
		}
	}
}

// A zip whose entry data is corrupt is the client's file, not a fault on the box: the checksum failure inside
// io.Copy has to carry ErrNotBook like the rest of them.
func TestCorruptEntryIsNotABoxFault(t *testing.T) {
	data := zipOf(t, map[string]string{"OEBPS/ch1.xhtml": "hellohellohello"})
	corrupt := bytes.Replace(data, []byte("hellohellohello"), []byte("HELLOHELLOHELLO"), 1)
	if bytes.Equal(corrupt, data) {
		t.Fatal("the fixture did not contain the payload to corrupt")
	}
	g, err := OpenGuarded(corrupt)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if _, err := g.Read("OEBPS/ch1.xhtml"); !errors.Is(err, ErrNotBook) {
		t.Fatalf("err = %v, want ErrNotBook", err)
	}
}
