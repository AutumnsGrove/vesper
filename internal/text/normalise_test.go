package text

import "testing"

func TestNormaliseLineEndings(t *testing.T) {
	got := Normalise("one\r\ntwo\rthree")
	if want := "one\ntwo\nthree"; got != want {
		t.Errorf("Normalise = %q, want %q", got, want)
	}
}

func TestNormaliseCollapsesEveryKindOfSpace(t *testing.T) {
	// A non-breaking space, a tab and a wide space pasted out of a page are all one space.
	got := Normalise("one\u00a0two\tthree\u2003four   five")
	if want := "one two three four five"; got != want {
		t.Errorf("Normalise = %q, want %q", got, want)
	}
}

func TestNormaliseRepairsAHyphenatedLineBreak(t *testing.T) {
	got := Normalise("This is the exam-\nple of a word the typesetter broke.")
	if want := "This is the example of a word the typesetter broke."; got != want {
		t.Errorf("Normalise = %q, want %q", got, want)
	}
}

func TestNormaliseKeepsAHyphenAcrossAParagraphBreak(t *testing.T) {
	// A blank line means the author meant the hyphen, not the typesetter.
	got := Normalise("self-\n\ncontained")
	if want := "self-\n\ncontained"; got != want {
		t.Errorf("Normalise = %q, want %q", got, want)
	}
}

func TestNormaliseKeepsOneParagraphBreak(t *testing.T) {
	got := Normalise("\n\nOne.\n\n\n\nTwo.\n\n")
	if want := "One.\n\nTwo."; got != want {
		t.Errorf("Normalise = %q, want %q", got, want)
	}
}

func TestNormaliseLeavesProseAlone(t *testing.T) {
	// The canonical text is what is displayed, so a paragraph that needs nothing must come back byte
	// for byte. Smart quotes and apostrophes are display, not noise.
	in := "“Don’t,” she said — and left.\n\nIt cost £12.99 in 1972."
	if got := Normalise(in); got != in {
		t.Errorf("Normalise changed text that needed nothing:\n got %q\nwant %q", got, in)
	}
}

func TestNormaliseOnEmptyInput(t *testing.T) {
	for _, in := range []string{"", "   ", "\n\n\n", "\t\r\n "} {
		if got := Normalise(in); got != "" {
			t.Errorf("Normalise(%q) = %q, want empty", in, got)
		}
	}
}
