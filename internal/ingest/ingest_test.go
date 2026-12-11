package ingest

import (
	"context"
	"errors"
	"testing"
)

func TestIngestTextIsOneChapter(t *testing.T) {
	doc, err := Ingest(context.Background(), Source{Text: "Some words to read.", Name: "A title"})
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if doc.Title != "A title" || doc.Source != "paste" {
		t.Errorf("doc = %+v", doc)
	}
	if len(doc.Chapters) != 1 {
		t.Fatalf("got %d chapters, want 1", len(doc.Chapters))
	}
	// The text is untouched: normalising is the job of the package that owns the string, and doing it here
	// would be a second place that decides what the canonical text is.
	if doc.Chapters[0].Text != "Some words to read." {
		t.Errorf("text was changed: %q", doc.Chapters[0].Text)
	}
	if doc.Chapters[0].Level != 1 {
		t.Errorf("level = %d, want 1", doc.Chapters[0].Level)
	}
}

// An empty paste is a request with nothing in it, so it comes back as a document the builder refuses as empty,
// not as "this box cannot read that": the two refusals are different statuses and mean different things.
func TestIngestEmptyTextIsNotUnsupported(t *testing.T) {
	doc, err := Ingest(context.Background(), Source{Text: ""})
	if err != nil {
		t.Fatalf("Ingest refused empty text as %v; the builder owns that refusal", err)
	}
	if len(doc.Chapters) != 1 {
		t.Fatalf("got %d chapters, want 1 empty one", len(doc.Chapters))
	}
}

func TestIngestRefusesALinkForNow(t *testing.T) {
	if _, err := Ingest(context.Background(), Source{URL: "https://example.com/story"}); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("err = %v, want ErrUnsupported", err)
	}
}

func TestIngestHonoursACancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Ingest(ctx, Source{Text: "words"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}
