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

// A text file is a 501 with a sentence that says what to do, because that half of S2 has not landed yet.
func TestUploadRefusesFormatsThatAreNotReadYet(t *testing.T) {
	w := newWorld(t)
	rec := w.post(t, "/api/v1/documents?name=notes.md", []byte("# A heading\n\nWords."), "text/markdown")
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d, want 501: %s", rec.Code, rec.Body)
	}
}
