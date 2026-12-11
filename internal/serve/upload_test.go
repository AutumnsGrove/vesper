package serve

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An epub posted as its raw bytes with the name in the query, which is how the browser sends one. The content
// type is deliberately absent: fetch omits it for a blob whose type is empty, and that was the case the first
// version of this handler sent to the JSON branch.
func TestUploadAnEpub(t *testing.T) {
	w := newWorld(t)
	data, err := os.ReadFile(filepath.Join("..", "ingest", "testdata", "books", "ncx-only.epub"))
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}

	rec := w.post(t, "/api/v1/documents?name=book.epub", data, "")
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201: %s", rec.Code, rec.Body)
	}
	doc := decodeBody[documentJSON](t, rec)
	if len(doc.Chapters) != 3 {
		t.Fatalf("got %d chapters, want 3: %+v", len(doc.Chapters), doc.Chapters)
	}
	if doc.Chapters[1].Title != "Two" {
		t.Errorf("chapter 1 title = %q, want the NCX's", doc.Chapters[1].Title)
	}
	if !strings.Contains(doc.Text, "Second.") {
		t.Errorf("text = %q", doc.Text)
	}
}

// A file that is not a book answers 400, not 500: a bad upload is the client's, and the log should not call it a
// fault on the box.
func TestUploadRefusesAFileThatIsNotABook(t *testing.T) {
	w := newWorld(t)
	rec := w.post(t, "/api/v1/documents?name=scan.epub", []byte("%PDF-1.7 not a zip at all"), "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body)
	}
}

// A markdown file arrives as chapters, the same way an epub does.
func TestUploadMarkdown(t *testing.T) {
	w := newWorld(t)
	body := []byte("# First\n\nWords.\n\n## Second\n\nMore words.")
	rec := w.post(t, "/api/v1/documents?name=notes-on-reading.md", body, "text/markdown")
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201: %s", rec.Code, rec.Body)
	}
	doc := decodeBody[documentJSON](t, rec)
	if doc.Source != "md" || doc.Title != "Notes on reading" {
		t.Errorf("doc = %q / %q", doc.Title, doc.Source)
	}
	if len(doc.Chapters) != 2 || doc.Chapters[1].Level != 2 {
		t.Fatalf("chapters = %+v", doc.Chapters)
	}
}

// A format this box does not read is a 501 with a sentence that says what to do, not a 500.
func TestUploadRefusesFormatsThatAreNotReadYet(t *testing.T) {
	w := newWorld(t)
	rec := w.post(t, "/api/v1/documents?name=paper.pdf", []byte("%PDF-1.7"), "application/pdf")
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501: %s", rec.Code, rec.Body)
	}
}
