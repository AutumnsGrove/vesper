package ingest

import (
	"strings"
	"testing"
)

const markdownDoc = `---
title: Notes on reading
tags: [books]
---

# First chapter

A paragraph with a [link](https://example.com) and an image ![diagram](x.png) in it.

## Second chapter

    indented code is not a fence, so it stays

` + "```sh\nrm -rf /\n```" + `

| column | other |
|---|---|
| one | two |

After the table.

### A subsection

It belongs to the second chapter, because a subsection is not a chapter.

## Third chapter

The end.`

func TestReadMarkdownChapters(t *testing.T) {
	doc, err := ReadMarkdown([]byte(markdownDoc), "notes-on-reading.md")
	if err != nil {
		t.Fatalf("ReadMarkdown: %v", err)
	}
	if doc.Source != "md" || doc.Title != "Notes on reading" {
		t.Errorf("doc = %q / %q", doc.Title, doc.Source)
	}
	wantTitles := []string{"First chapter", "Second chapter", "Third chapter"}
	if len(doc.Chapters) != len(wantTitles) {
		t.Fatalf("got %d chapters, want %d: %+v", len(doc.Chapters), len(wantTitles), doc.Chapters)
	}
	wantLevels := []int{1, 2, 2}
	for i, want := range wantTitles {
		if doc.Chapters[i].Title != want {
			t.Errorf("chapter %d title = %q, want %q", i, doc.Chapters[i].Title, want)
		}
		if doc.Chapters[i].Level != wantLevels[i] {
			t.Errorf("chapter %d level = %d, want %d", i, doc.Chapters[i].Level, wantLevels[i])
		}
	}

	first := doc.Chapters[0].Text
	if !strings.Contains(first, "A paragraph with a link and an image") {
		t.Errorf("link text or image removal is wrong: %q", first)
	}
	if strings.Contains(first, "example.com") || strings.Contains(first, "x.png") {
		t.Errorf("a link target or image reference survived: %q", first)
	}

	second := doc.Chapters[1].Text
	if strings.Contains(second, "rm -rf") {
		t.Errorf("fenced code survived: %q", second)
	}
	if strings.Contains(second, "| column |") || strings.Contains(second, "|---|") {
		t.Errorf("a table survived: %q", second)
	}
	if !strings.Contains(second, "After the table.") {
		t.Errorf("text after the table was dropped: %q", second)
	}
	if !strings.Contains(second, "A subsection") || !strings.Contains(second, "not a chapter") {
		t.Errorf("a subsection heading was lost: %q", second)
	}
	if !strings.Contains(second, "indented code is not a fence") {
		t.Errorf("an indented line was treated as a fence: %q", second)
	}

	for _, ch := range doc.Chapters {
		if strings.Contains(ch.Text, "title: Notes on reading") {
			t.Errorf("front matter survived in %q", ch.Title)
		}
	}
}

// A file with no headings is one chapter, named from the file.
func TestReadMarkdownWithoutHeadings(t *testing.T) {
	doc, err := ReadMarkdown([]byte("Just prose.\n\nTwo paragraphs."), "notes.md")
	if err != nil {
		t.Fatalf("ReadMarkdown: %v", err)
	}
	if len(doc.Chapters) != 1 || doc.Chapters[0].Title != "" {
		t.Fatalf("chapters = %+v", doc.Chapters)
	}
	if doc.Title != "Notes" {
		t.Errorf("document title = %q, want Notes", doc.Title)
	}
}

func TestReadMarkdownRefusesAnEmptyFile(t *testing.T) {
	for _, in := range []string{"", "   \n\n", "```\nonly code\n```"} {
		if _, err := ReadMarkdown([]byte(in), "empty.md"); err == nil {
			t.Errorf("ReadMarkdown(%q) accepted an empty file", in)
		}
	}
}

// "#hashtag" is not a heading: the space is required, or every tagged word becomes a chapter.
func TestATXHeadingNeedsASpace(t *testing.T) {
	if _, _, ok := atxHeading("#hashtag"); ok {
		t.Error("#hashtag was read as a heading")
	}
	if lvl, text, ok := atxHeading("## Two"); !ok || lvl != 2 || text != "Two" {
		t.Errorf("atxHeading = %d, %q, %v", lvl, text, ok)
	}
	if _, _, ok := atxHeading("####### seven"); ok {
		t.Error("seven hashes was read as a heading")
	}
}

// A plain text file is one chapter, and the file's name is the document's.
func TestReadTextIsOneChapter(t *testing.T) {
	doc, err := ReadText([]byte("Some prose."), "letter.txt")
	if err != nil {
		t.Fatalf("ReadText: %v", err)
	}
	if doc.Source != "txt" || len(doc.Chapters) != 1 {
		t.Fatalf("doc = %+v", doc)
	}
	if doc.Chapters[0].Text != "Some prose." {
		t.Errorf("text = %q", doc.Chapters[0].Text)
	}
	if doc.Title != "letter.txt" {
		t.Errorf("title = %q, want the file name", doc.Title)
	}
}

// Both formats arrive through the same door as an epub: bytes and a name.
func TestIngestDispatchesTextFormats(t *testing.T) {
	md, err := Ingest(t.Context(), Source{Data: []byte("# One\n\nWords."), Name: "a.md"}, nil)
	if err != nil {
		t.Fatalf("markdown: %v", err)
	}
	if md.Source != "md" || len(md.Chapters) != 1 {
		t.Errorf("markdown doc = %+v", md)
	}
	txt, err := Ingest(t.Context(), Source{Data: []byte("Words."), Name: "a.txt"}, nil)
	if err != nil {
		t.Fatalf("text: %v", err)
	}
	if txt.Source != "txt" {
		t.Errorf("text source = %q", txt.Source)
	}
	if _, err := Ingest(t.Context(), Source{Data: []byte("x"), Name: "a.pdf"}, nil); err == nil {
		t.Error("a pdf was accepted")
	}
}
