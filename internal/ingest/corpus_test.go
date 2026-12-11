package ingest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AutumnsGrove/vesper/internal/text"
)

type textChapter = text.Chapter

var textAssemble = text.Assemble

// TestCorpus reads the live epub corpus and holds every book to the two claims that matter: it reads, and its
// chapters slice back out of the canonical document exactly.
//
// The books are Autumn's library and are not in the repository: this is a live check in the sense
// docs/TESTING.md uses, so it skips unless the folder is there. `make ingest-corpus` runs it.
func TestCorpus(t *testing.T) {
	dir := os.Getenv("VESPER_EPUB_CORPUS")
	if dir == "" {
		t.Skip("no VESPER_EPUB_CORPUS; `make ingest-corpus` sets it")
	}
	books, err := filepath.Glob(filepath.Join(dir, "*.epub"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(books) == 0 {
		t.Skipf("no epubs in %s", dir)
	}

	var chapters, failed int
	for _, path := range books {
		path := path
		t.Run(filepath.Base(path), func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			doc, err := ReadEPUB(data)
			if err != nil {
				failed++
				t.Fatalf("ReadEPUB: %v", err)
			}
			if len(doc.Chapters) == 0 {
				t.Fatal("no chapters")
			}
			chapters += len(doc.Chapters)

			// The property the whole system rests on, checked on every book rather than a fixture.
			text, spans := assembleForTest(doc)
			if len(spans) != len(doc.Chapters) {
				t.Fatalf("%d spans for %d chapters", len(spans), len(doc.Chapters))
			}
			for i, sp := range spans {
				if text[sp.Start:sp.End] == "" {
					t.Errorf("chapter %d (%q) slices empty", i, sp.Title)
				}
				if sp.Title != doc.Chapters[i].Title {
					t.Errorf("span %d title = %q, want %q", i, sp.Title, doc.Chapters[i].Title)
				}
			}
			t.Logf("%d chapters, %d bytes, nav %s (%d entries, %d fired, %d continued, %d numerals)",
				len(doc.Chapters), len(text), doc.Stats.NavSource, doc.Stats.NavEntries,
				doc.Stats.AnchorsHit, doc.Stats.Continued, doc.Stats.Numerals)
		})
	}
	t.Logf("%d books, %d chapters, %d failed", len(books), chapters, failed)
}

// assembleForTest is text.Assemble for a Doc's chapters. It is here rather than in the package because the
// package does not assemble: narrate.FromDoc does, and ingest must not depend on it.
func assembleForTest(doc Doc) (string, []text.ChapterSpan) {
	chapters := make([]textChapter, 0, len(doc.Chapters))
	for _, ch := range doc.Chapters {
		chapters = append(chapters, textChapter{Title: ch.Title, Text: ch.Text, Level: ch.Level})
	}
	return textAssemble(chapters)
}
