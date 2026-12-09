package chunk

import (
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// texts of the shapes the splitter has to survive. The first is the paragraph X1 got wrong.
var corpus = map[string]string{
	"willows": "\"Hang spring-cleaning!\" and bolted out of the house. The Mole said \"O blow!\" and also \"Hang " +
		"spring-cleaning!\", and bolted out of the house without even waiting for his coat. It was a bright " +
		"morning in the early part of the year; yet its sun was hot on his fur, and so he went on.",
	"titles":    "Dr. Watson met Mrs. Hudson at 221B Baker St. on Tuesday. J. R. R. Tolkien was not there.",
	"ellipsis":  "He waited... and waited. Then, finally... She came.",
	"numbers":   "It cost 3.5 million, or 1,000 each at 10:30 sharp. Nobody paid.",
	"paragraph": "The first paragraph has no full stop at the end\n\nThe second begins here. It has two sentences.",
	"unicode":   "Ça va très bien. 你好,世界。 It was “fine”. ‘Really?’ she asked.",
	"crlf":      "One line.\r\nAnother line.\r\n\r\nNew paragraph.",
}

func pieces(s string, spans []Span) []string {
	out := make([]string, len(spans))
	for i, span := range spans {
		out[i] = s[span.Start:span.End]
	}
	return out
}

func TestSplitTilesTheText(t *testing.T) {
	for name, s := range corpus {
		t.Run(name, func(t *testing.T) {
			spans := Split(s)
			if len(spans) == 0 {
				t.Fatal("no chunks")
			}

			// Every non-space byte is in exactly one chunk, in order, and nothing else is.
			var covered strings.Builder
			prev := 0
			for _, span := range spans {
				if span.Start < prev || span.End <= span.Start || span.End > len(s) {
					t.Fatalf("span %v is out of order or out of range (previous end %d, len %d)", span, prev, len(s))
				}
				chunk := s[span.Start:span.End]
				if first, _ := utf8.DecodeRuneInString(chunk); unicode.IsSpace(first) {
					t.Errorf("chunk %q starts on whitespace", chunk)
				}
				if last, _ := utf8.DecodeLastRuneInString(chunk); unicode.IsSpace(last) {
					t.Errorf("chunk %q ends on whitespace", chunk)
				}
				if !utf8.ValidString(chunk) {
					t.Errorf("chunk %q is not valid UTF-8: a cut landed inside a rune", chunk)
				}
				covered.WriteString(strings.Join(strings.Fields(chunk), ""))
				prev = span.End
			}
			if want := strings.Join(strings.Fields(s), ""); covered.String() != want {
				t.Errorf("chunks cover %q, want %q", covered.String(), want)
			}
		})
	}
}

func TestSplitIsDeterministic(t *testing.T) {
	for name, s := range corpus {
		if !slices.Equal(Split(s), Split(s)) {
			t.Errorf("%s: two splits of the same text differ, which would re-render the same document", name)
		}
	}
}

func TestSplitSentences(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"plain", "One. Two! Three?", []string{"One.", "Two!", "Three?"}},
		{
			"a closing quote followed by lower case is not the end",
			`He said "O blow!" and also "Hang it!", and bolted. Then he stopped.`,
			[]string{`He said "O blow!" and also "Hang it!", and bolted.`, "Then he stopped."},
		},
		{
			"a closing quote followed by a capital is the end",
			`He said "Stop!" Then he ran.`,
			[]string{`He said "Stop!"`, "Then he ran."},
		},
		{"titles do not end a sentence", "Dr. Watson came. Mrs. Hudson left.", []string{"Dr. Watson came.", "Mrs. Hudson left."}},
		{"initials do not end a sentence", "J. R. R. Tolkien wrote it.", []string{"J. R. R. Tolkien wrote it."}},
		{"I is not an initial", "So did I. Then we left.", []string{"So did I.", "Then we left."}},
		{"a decimal and a thousands separator", "It cost 3.5 million, or 1,000 each.", []string{"It cost 3.5 million, or 1,000 each."}},
		{"ellipsis then capital", "He waited... She came.", []string{"He waited...", "She came."}},
		{"ellipsis then lower case", "He waited... and then left.", []string{"He waited... and then left."}},
		{"a blank line always breaks", "no stop here\n\nNext paragraph", []string{"no stop here", "Next paragraph"}},
		{"a single newline does not", "one line\nstill the same thought. Next.", []string{"one line\nstill the same thought.", "Next."}},
		{"crlf", "One.\r\nTwo.\r\n\r\nThree.", []string{"One.", "Two.", "Three."}},
		{"empty", "", nil},
		{"only space", " \n\n \t", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := pieces(tt.in, Split(tt.in))
			if !slices.Equal(got, tt.want) {
				t.Errorf("Split(%q)\n got  %q\n want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestALongSentenceIsCutAtItsClauses(t *testing.T) {
	// Ninety words in clauses of ten: no clause is over the bound, so every cut should be on a comma.
	clause := "the quick brown fox jumped over the lazy old dog,"
	s := strings.Repeat(clause+" ", 9) + "and then it slept."
	spans := Split(s)

	if len(spans) < 2 {
		t.Fatalf("a %d-word sentence came back as %d chunk(s)", len(strings.Fields(s)), len(spans))
	}
	for _, chunk := range pieces(s, spans) {
		if n := len(strings.Fields(chunk)); n > MaxWords {
			t.Errorf("chunk has %d words, want at most %d: %q", n, MaxWords, chunk)
		}
	}
	for _, chunk := range pieces(s, spans[:len(spans)-1]) {
		if !strings.HasSuffix(chunk, ",") {
			t.Errorf("a cut that was not at a comma: %q", chunk)
		}
	}
}

func TestACutAtAClauseCarriesNoSpaceIntoTheChunk(t *testing.T) {
	// Clause spans tile a sentence, so the clause after a comma starts at the space that follows it. A cut
	// there must not take the space with it: a chunk's text is what SegmentID hashes, so the same words would
	// be a different segment from the ones at the start of a chunk.
	clause := "the quick brown fox jumped over the lazy old dog,"
	s := strings.Repeat(clause+" ", 9) + "and then it slept."

	spans := Split(s)
	if len(spans) < 2 {
		t.Fatalf("a %d-word sentence came back as %d chunk(s)", len(strings.Fields(s)), len(spans))
	}
	for _, chunk := range pieces(s, spans) {
		if first, _ := utf8.DecodeRuneInString(chunk); unicode.IsSpace(first) {
			t.Errorf("chunk starts on whitespace: %q", chunk)
		}
		if last, _ := utf8.DecodeLastRuneInString(chunk); unicode.IsSpace(last) {
			t.Errorf("chunk ends on whitespace: %q", chunk)
		}
	}
}

func TestWordsOnSeparateLinesAreStillCut(t *testing.T) {
	// A single newline is whitespace like any other, and the word count is the one strings.Fields makes.
	// Cutting only at spaces would answer a hundred words on a hundred lines with one over-bound chunk.
	s := strings.Repeat("word\n", 100) + "end."
	for _, chunk := range pieces(s, Split(s)) {
		if n := len(strings.Fields(chunk)); n > MaxWords {
			t.Errorf("chunk has %d words, want at most %d: %q", n, MaxWords, chunk)
		}
		if len(chunk) > MaxBytes {
			t.Errorf("chunk is %d bytes, want at most %d", len(chunk), MaxBytes)
		}
	}
}

func TestAClauselessSentenceIsCutAtWords(t *testing.T) {
	s := strings.TrimSpace(strings.Repeat("word ", 130)) + "."
	spans := Split(s)

	if len(spans) != 4 {
		t.Fatalf("130 words became %d chunks, want 4 (40, 40, 40, 10)", len(spans))
	}
	for _, chunk := range pieces(s, spans) {
		if n := len(strings.Fields(chunk)); n > MaxWords {
			t.Errorf("chunk has %d words, want at most %d", n, MaxWords)
		}
	}
}

func TestABlockOfCharactersWithNoSpaceIsCutAtARuneBoundary(t *testing.T) {
	s := strings.Repeat("é", MaxBytes) // two bytes each, 1800 bytes, no spaces anywhere
	spans := Split(s)

	if len(spans) < 2 {
		t.Fatalf("%d bytes came back as %d chunk(s)", len(s), len(spans))
	}
	for _, chunk := range pieces(s, spans) {
		if len(chunk) > MaxBytes {
			t.Errorf("chunk is %d bytes, want at most %d", len(chunk), MaxBytes)
		}
		if !utf8.ValidString(chunk) {
			t.Errorf("a cut landed inside a rune: %q", chunk)
		}
	}
	if got := strings.Join(pieces(s, spans), ""); got != s {
		t.Error("the pieces do not rebuild the original")
	}
}

func TestNoChunkIsOverTheBound(t *testing.T) {
	long := strings.Repeat("A fairly ordinary sentence, with a clause or two; and a bit more. ", 400)
	for _, chunk := range pieces(long, Split(long)) {
		if len(chunk) > MaxBytes || len(strings.Fields(chunk)) > MaxWords {
			t.Fatalf("chunk over the bound (%d bytes, %d words): %q", len(chunk), len(strings.Fields(chunk)), chunk)
		}
	}
}
