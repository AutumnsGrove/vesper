package ingest

import (
	"fmt"
	"regexp"
	"strings"
)

// ReadText reads a plain text file. A text file has no structure to find, so it is one chapter, named after the
// file or, later, its first line.
func ReadText(data []byte, name string) (Doc, error) {
	return Doc{
		Title:    strings.TrimSpace(name),
		Source:   "txt",
		Chapters: []Chapter{{Text: string(data), Level: 1}},
	}, nil
}

// ReadMarkdown reads a markdown file as chapters. The rules are the plan's (§6.1, Q6), and they are thin on
// purpose: a markdown library is not worth a dependency for this, and every rule here has one right answer.
//
//   - A level 1 or 2 ATX heading starts a chapter and names it. A deeper heading is content: it stays in the
//     text of the chapter it sits in, because a book's subsections are not chapters to a reader.
//   - Fenced code is dropped: it is not prose, and a voice reading a shell block is worse than a gap.
//   - Tables are dropped, for the same reason.
//   - An image is dropped; a link keeps its text and loses its target, because the target is not readable.
//   - Front matter (a leading --- block) is dropped, since it is metadata rather than the document.
//
// Whatever is left is the chapter's text, with its paragraphs and their blank lines intact: text.Assemble
// normalises it later, and only there.
func ReadMarkdown(data []byte, name string) (Doc, error) {
	src := strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(src, "\n")
	lines = dropFrontMatter(lines)

	doc := Doc{Source: "md", Title: titleFromName(name)}
	var chapters []Chapter
	var current []string
	title, level := "", 0

	flush := func() {
		text := strings.TrimSpace(strings.Join(current, "\n"))
		if text != "" || title != "" {
			if level < 1 {
				level = 1
			}
			chapters = append(chapters, Chapter{Title: title, Text: text, Level: level})
		}
		current = current[:0]
	}

	inFence := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if lvl, text, ok := atxHeading(line); ok {
			if lvl > 2 {
				// A heading deeper than a chapter is a line of the text, not a chapter: it keeps its words and
				// none of its rank.
				current = append(current, text)
				continue
			}
			flush()
			title, level = text, lvl
			continue
		}
		if isTableRow(trimmed) {
			continue
		}
		current = append(current, cleanInline(line))
	}
	flush()

	if len(chapters) == 0 {
		return Doc{}, fmt.Errorf("%w: there is nothing in that file to read", ErrNotBook)
	}
	doc.Chapters = chapters
	return doc, nil
}

// dropFrontMatter removes a leading --- block, which is metadata rather than the document.
func dropFrontMatter(lines []string) []string {
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.TrimSpace(line) != "---" {
			return lines
		}
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "---" {
				return lines[j+1:]
			}
		}
		return lines
	}
	return lines
}

// atxHeading reads a "# Heading" line. The space is required, so "#hashtag" is not a heading.
func atxHeading(line string) (level int, text string, ok bool) {
	trimmed := strings.TrimLeft(line, " ")
	if len(trimmed)-len(strings.TrimLeft(trimmed, "#")) == 0 {
		return 0, "", false
	}
	n := len(trimmed) - len(strings.TrimLeft(trimmed, "#"))
	if n > 6 {
		return 0, "", false
	}
	rest := trimmed[n:]
	if !strings.HasPrefix(rest, " ") {
		return 0, "", false
	}
	return n, strings.TrimSpace(cleanInline(rest)), true
}

// isTableRow answers whether a line is part of a markdown table.
func isTableRow(trimmed string) bool {
	return strings.HasPrefix(trimmed, "|") && strings.HasSuffix(trimmed, "|") && strings.Count(trimmed, "|") >= 2
}

var (
	imageRe = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	linkRe  = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	// The HTML a markdown file usually carries: a stray <br>, a span. Dropped rather than read aloud.
	tagRe = regexp.MustCompile(`</?[A-Za-z][^>]*>`)
)

// cleanInline turns a line into what a voice can read: an image goes, a link keeps its text, and simple tags go.
func cleanInline(line string) string {
	line = imageRe.ReplaceAllString(line, "")
	line = linkRe.ReplaceAllString(line, "$1")
	line = tagRe.ReplaceAllString(line, "")
	return line
}

// titleFromName is the document's name from its file name: "notes-on-reading.md" is "Notes on reading".
func titleFromName(name string) string {
	base := name
	if i := strings.LastIndexAny(base, "/\\"); i >= 0 {
		base = base[i+1:]
	}
	if i := strings.LastIndexByte(base, '.'); i > 0 {
		base = base[:i]
	}
	base = strings.NewReplacer("-", " ", "_", " ").Replace(base)
	base = strings.Join(strings.Fields(base), " ")
	if base == "" {
		return ""
	}
	r := []rune(base)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}
