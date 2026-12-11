package narrate

import (
	"strings"
	"testing"

	"github.com/AutumnsGrove/vesper/internal/ingest"
	"github.com/AutumnsGrove/vesper/internal/text"
)

// FromDoc is where the one coordinate space is made, so the property is: every chunk lies inside exactly one
// chapter, every chapter's offsets slice its own text, and the ids run without a hole.
func TestFromDocBuildsPerChapterChunks(t *testing.T) {
	doc := ingest.Doc{
		Title:  "Two Chapters",
		Source: "epub",
		Chapters: []ingest.Chapter{
			{Title: "One", Text: "The first chapter. It has two sentences.", Level: 1},
			{Title: "Two", Text: "The second chapter, which is shorter.", Level: 2},
		},
	}
	nd, err := FromDoc(doc)
	if err != nil {
		t.Fatalf("FromDoc: %v", err)
	}
	if nd.SourceKind != "epub" || nd.Title != "Two Chapters" {
		t.Errorf("document = %q / %q", nd.Title, nd.SourceKind)
	}
	if len(nd.Chapters) != 2 {
		t.Fatalf("got %d chapters, want 2", len(nd.Chapters))
	}
	if nd.Chapters[1].Level != 2 {
		t.Errorf("chapter 2 level = %d, want 2", nd.Chapters[1].Level)
	}

	// The chapter spans have to be the ones text.Assemble reports, because that function is the only thing
	// allowed to build the string.
	body, spans := text.Assemble([]text.Chapter{{Title: "One", Text: doc.Chapters[0].Text}, {Title: "Two", Text: doc.Chapters[1].Text}})
	if body != nd.Text {
		t.Fatalf("the stored text is not what Assemble builds:\n got %q\nwant %q", nd.Text, body)
	}
	for i, sp := range spans {
		if nd.Chapters[i].Start != sp.Start || nd.Chapters[i].End != sp.End {
			t.Errorf("chapter %d spans %d..%d, Assemble says %d..%d", i, nd.Chapters[i].Start, nd.Chapters[i].End, sp.Start, sp.End)
		}
	}
	if nd.Chapters[1].Start != nd.Chapters[0].End+2 {
		t.Errorf("chapters are not separated by one blank line: %d then %d", nd.Chapters[0].End, nd.Chapters[1].Start)
	}

	// Every chunk inside one chapter, and the chunk text is exactly the slice it claims.
	seenSecond := false
	for i, ch := range nd.Chunks {
		if ch.Idx != i {
			t.Errorf("chunk %d has idx %d", i, ch.Idx)
		}
		if ch.Text != nd.Text[ch.Start:ch.End] {
			t.Errorf("chunk %d text does not match its offsets", i)
		}
		chapter := nd.Chapters[ch.ChapterIdx]
		if ch.Start < chapter.Start || ch.End > chapter.End {
			t.Errorf("chunk %d (%d..%d) crosses chapter %d (%d..%d)", i, ch.Start, ch.End, ch.ChapterIdx, chapter.Start, chapter.End)
		}
		if ch.ChapterIdx == 1 {
			seenSecond = true
		}
		if !strings.Contains(nd.Text[chapter.Start:chapter.End], ch.Text) {
			t.Errorf("chunk %d text is not inside its chapter's text: %q", i, ch.Text)
		}
	}
	if !seenSecond {
		t.Error("no chunk belongs to the second chapter, so chapters after the first are never narrated")
	}
}

// The chapter boundary survives a hyphen, which is the difference between assembling and joining.
func TestFromDocKeepsAChapterBoundaryAtAHyphen(t *testing.T) {
	nd, err := FromDoc(ingest.Doc{Chapters: []ingest.Chapter{
		{Title: "One", Text: "The inter-"},
		{Title: "Two", Text: "national stakes were high."},
	}})
	if err != nil {
		t.Fatalf("FromDoc: %v", err)
	}
	if !strings.Contains(nd.Text, "The inter-\n\nnational") {
		t.Fatalf("the two chapters were glued together: %q", nd.Text)
	}
}

// A document that is only whitespace is refused as empty, which is the 400 the API gives for an empty paste.
func TestFromDocRefusesNothingToRead(t *testing.T) {
	for _, chapters := range [][]ingest.Chapter{
		{{Title: "One", Text: " \n\n\t "}},
		{{Title: "One", Text: "..."}, {Title: "Two", Text: "---"}},
	} {
		if _, err := FromDoc(ingest.Doc{Chapters: chapters}); err == nil {
			t.Errorf("FromDoc %+v = nil, want a refusal", chapters)
		}
	}
}

// A chapter that names nothing is named after the document, and a document with no title takes its first line.
func TestFromDocTitleFallbacks(t *testing.T) {
	nd, err := FromDoc(ingest.Doc{Chapters: []ingest.Chapter{{Text: "The first line is the title."}}})
	if err != nil {
		t.Fatalf("FromDoc: %v", err)
	}
	if nd.Title != "The first line is the title." {
		t.Errorf("document title = %q", nd.Title)
	}
	if nd.Chapters[0].Title != nd.Title {
		t.Errorf("chapter title = %q, want the document's", nd.Chapters[0].Title)
	}
	if nd.SourceKind != "paste" {
		t.Errorf("a document with no source kind = %q, want paste", nd.SourceKind)
	}
}

// A chapter that normalises to nothing is dropped by Assemble, and that must not shift the level of the chapter
// after it: the level travels with its own chapter rather than in a slice indexed by span position.
func TestFromDocLevelsSurviveDroppedChapters(t *testing.T) {
	nd, err := FromDoc(ingest.Doc{Chapters: []ingest.Chapter{
		{Title: "Front matter", Text: "   ", Level: 2},
		{Title: "Actual", Text: "Actual words here.", Level: 3},
	}})
	if err != nil {
		t.Fatalf("FromDoc: %v", err)
	}
	if len(nd.Chapters) != 1 {
		t.Fatalf("got %d chapters, want 1", len(nd.Chapters))
	}
	if nd.Chapters[0].Level != 3 {
		t.Errorf("level = %d, want 3 (the empty chapter before it was dropped)", nd.Chapters[0].Level)
	}
}

// A title of spaces is no title: the chapter falls back to the document's, as an empty one does.
func TestFromDocTrimsChapterTitles(t *testing.T) {
	nd, err := FromDoc(ingest.Doc{
		Title:    "   ",
		Chapters: []ingest.Chapter{{Title: "   ", Text: "The first line is the title."}},
	})
	if err != nil {
		t.Fatalf("FromDoc: %v", err)
	}
	if nd.Title != "The first line is the title." {
		t.Errorf("document title = %q", nd.Title)
	}
	if nd.Chapters[0].Title != nd.Title {
		t.Errorf("chapter title = %q, want %q", nd.Chapters[0].Title, nd.Title)
	}
}
