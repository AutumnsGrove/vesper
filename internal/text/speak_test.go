package text

import (
	"strings"
	"testing"
)

// speak is the common case: speak and check the text.
func speak(t *testing.T, canonical, want string) Spoken {
	t.Helper()
	got := Speak(canonical)
	if got.Text != want {
		t.Errorf("Speak(%q) = %q, want %q", canonical, got.Text, want)
	}
	assertTiles(t, got)
	return got
}

// assertTiles checks the invariant the whole map rests on: the pieces cover the spoken text exactly
// once, from 0 to len, in order, and every canonical offset is inside the canonical string.
func assertTiles(t *testing.T, s Spoken) {
	t.Helper()
	at := 0
	for i, p := range s.Pieces {
		if p.SpokenStart != at {
			t.Fatalf("piece %d starts at %d, want %d (text %q)", i, p.SpokenStart, at, s.Text)
		}
		if p.SpokenEnd <= p.SpokenStart {
			t.Fatalf("piece %d is empty: %+v", i, p)
		}
		if p.CanonicalEnd <= p.CanonicalStart {
			t.Fatalf("piece %d has no canonical span: %+v", i, p)
		}
		at = p.SpokenEnd
	}
	if at != len(s.Text) {
		t.Fatalf("pieces cover %d bytes of %d: %q", at, len(s.Text), s.Text)
	}
}

// canonicalOf maps the first occurrence of needle in the spoken text back and returns the canonical
// text it belongs to.
func canonicalOf(t *testing.T, s Spoken, canonical, needle string) string {
	t.Helper()
	i := strings.Index(s.Text, needle)
	if i < 0 {
		t.Fatalf("%q not in spoken text %q", needle, s.Text)
	}
	span, ok := s.Canonical(Span{Start: i, End: i + len(needle)})
	if !ok {
		t.Fatalf("Canonical(%q) failed", needle)
	}
	return canonical[span.Start:span.End]
}

func TestSpeakDeletesQuotationMarks(t *testing.T) {
	const canonical = `She said, "He said, 'Don't,' and left." Then she left too.`
	spoken := speak(t, canonical, "She said, He said, Don't, and left. Then she left too.")

	// The apostrophe inside Don't is part of the word and must survive; the two that quote it must not.
	if got := canonicalOf(t, spoken, canonical, "Don't"); got != "Don't" {
		t.Errorf("Don't maps to %q, want %q", got, "Don't")
	}
}

func TestSpeakTurnsDashesIntoAPause(t *testing.T) {
	canonical := "It was — as ever — too late, and the last bus had gone."
	speak(t, canonical, "It was, as ever, too late, and the last bus had gone.")
}

func TestSpeakDropsADashThatOpensALine(t *testing.T) {
	// Dialogue: the dash marks an interruption, and a comma at the start of a sentence is not speech.
	speak(t, "— Well, then.", "Well, then.")
	speak(t, "First.\n— Second.", "First.\nSecond.")
}

func TestSpeakTurnsAnEllipsisIntoAPause(t *testing.T) {
	speak(t, "He waited... and waited... and then, finally, nothing.",
		"He waited, and waited, and then, finally, nothing.")
	speak(t, "He waited… and waited.", "He waited, and waited.")
}

func TestSpeakLeavesWhatTheEngineAlreadySays(t *testing.T) {
	// Measured: misaki already says "twelve pounds and ninety nine pence" and "nineteen seventy-two".
	// Expanding these here would create a second spelling of the same words.
	for _, canonical := range []string{
		"It cost £12.99, or about $16.40, in 1972.",
		"He paid 4,250 dollars on the 3rd of March, in 1984.",
		"Dr. Smith met Mr. Oakes at 5 p.m., not 5 a.m.",
		"The U.S.A. and the U.K. disagreed.",
		"Tea, coffee, etc., and so on.",
	} {
		speak(t, canonical, canonical)
	}
}

func TestSpeakExpandsTheMeasuredAbbreviations(t *testing.T) {
	cases := []struct{ canonical, want string }{
		{"It happened on Jan. 5th.", "It happened on January 5th."},
		{"By Nov. it was over.", "By November it was over."},
		{"The Mar. meeting moved.", "The March meeting moved."},
		{"It took approx. 40 minutes.", "It took approximately 40 minutes."},
		{"See ch. 4, pp. 80-92.", "See chapter 4, pages 80-92."},
		{"He worked for Acme Co. for a year.", "He worked for Acme Company for a year."},
		{"Acme, Inc. is a company.", "Acme, Incorporated is a company."},
		{"She read the e.g. example.", "She read the for example example."},
	}
	for _, c := range cases {
		speak(t, c.canonical, c.want)
	}
}

func TestSpeakDecidesStAndFtByContext(t *testing.T) {
	cases := []struct{ canonical, want string }{
		{"St. Swithin's Day is in July.", "Saint Swithin's Day is in July."},
		{"She lives on 42nd St.", "She lives on 42nd Street."},
		// The closing quote is deleted, so the sentence's stop has to survive it.
		{"He lives on 42nd St.\" Then he left.", "He lives on 42nd Street. Then he left."},
		// A capitalised next word is a new sentence for an address, and part of a name for a title.
		{"He lives on Main St. Then he left.", "He lives on Main Street. Then he left."},
		{"They reached Ft. Worth by noon.", "They reached Fort Worth by noon."},
		// The commonest saint form, after an article, a preposition or a verb.
		{"The St. Louis arch is old.", "The Saint Louis arch is old."},
		{"On St. Mark's Place, he waited.", "On Saint Mark's Place, he waited."},
		{"A St. Bernard barked.", "A Saint Bernard barked."},
		{"See St. Mark's Ave. Then turn.", "See Saint Mark's Avenue. Then turn."},
		// A street name at the start of a sentence is still a street.
		{"He waited. Main St. was closed.", "He waited. Main Street was closed."},
		// A name ending the previous sentence, then a saint: the terminal mark makes it a new sentence.
		{"He met Mark. St. Louis was next.", "He met Mark. Saint Louis was next."},
		{"He thanked John.\nSt. Paul's was closed.", "He thanked John.\nSaint Paul's was closed."},
		{"He met Mark.\n\nSt. Louis was next.", "He met Mark.\n\nSaint Louis was next."},
		{"He met Mark! St. Louis is far.", "He met Mark! Saint Louis is far."},
		{"He met Mark… St. Louis was next.", "He met Mark, Saint Louis was next."},
		// Nouns that introduce a place or a person rather than naming a street.
		{"Mount St. Helens erupted.", "Mount Saint Helens erupted."},
		{"Port St. Lucie is in Florida.", "Port Saint Lucie is in Florida."},
		{"Lake St. Clair is calm.", "Lake Saint Clair is calm."},
		{"Pope St. John wrote it.", "Pope Saint John wrote it."},
		// The same nouns also open street names, and the next word tells them apart.
		{"King St. was closed.", "King Street was closed."},
		{"Lake St. was closed.", "Lake Street was closed."},
		{"Fort St. was closed.", "Fort Street was closed."},
		{"Point St. was closed.", "Point Street was closed."},
		{"Fort St. John is in BC.", "Fort Saint John is in BC."},
		// A possessive is the same name, not a new word.
		{"Lake St. Clair's shore is calm.", "Lake Saint Clair's shore is calm."},
		{"Mount St. Helens's peak is high.", "Mount Saint Helens's peak is high."},
		{"King St. Mary's Road was closed.", "King Saint Mary's Road was closed."},
		// A shared noun before a capital is a street by default: a new sentence is far more likely
		// than an unusual place name, and only a known saint name counts as one.
		{"We drove to King St. Then we left.", "We drove to King Street. Then we left."},
		{"We drove to King St. Traffic was bad.", "We drove to King Street. Traffic was bad."},
		{"We drove to Lake St. Water was cold.", "We drove to Lake Street. Water was cold."},
		{"He walked to Point St. Nothing moved.", "He walked to Point Street. Nothing moved."},
		{"Turn at King St. Near the bank.", "Turn at King Street. Near the bank."},
		{"We drove to King St.\nNear the bank.", "We drove to King Street.\nNear the bank."},
		{"We drove to King St.", "We drove to King Street."},
		{"Main St. is closed.", "Main Street is closed."},
		{"It stands 900 ft. tall.", "It stands 900 feet tall."},
	}
	for _, c := range cases {
		speak(t, c.canonical, c.want)
	}
}

func TestSpeakKeepsTheStopOnlyWhereASentenceEnds(t *testing.T) {
	cases := []struct{ canonical, want string }{
		// A capitalised next word is another sentence: restore the stop.
		{"Acme Co. It grew fast.", "Acme Company. It grew fast."},
		// A single newline is inside a paragraph, not the end of a sentence: no stop invented.
		{"He worked for Acme Co.\nfor a year.", "He worked for Acme Company\nfor a year."},
		{"past 42nd St.\nHe waited... and then", "past 42nd Street.\nHe waited, and then"},
		// A paragraph break is an end.
		{"Acme Co.\n\nIt grew fast.", "Acme Company.\n\nIt grew fast."},
		// Ranks and titles are followed by a name by construction: no stop in the middle of it.
		{"They met Capt. Smith at dawn.", "They met Captain Smith at dawn."},
		{"Gen. Lee surrendered.", "General Lee surrendered."},
		{"Prof. Smith lectured.", "Professor Smith lectured."},
		{"She read Rev. Jones.", "She read Reverend Jones."},
		{"It lies below Mt. Everest.", "It lies below Mount Everest."},
		// A title at the end of a sentence still ends it.
		{"They climbed Mt.", "They climbed Mount."},
		// The exemption follows the sense, not the case of the abbreviation.
		{"The ft. Lauderdale trip was long.", "The fort Lauderdale trip was long."},
	}
	for _, c := range cases {
		speak(t, c.canonical, c.want)
	}
}

func TestSpeakDoesNotDoubleAPause(t *testing.T) {
	cases := []struct{ canonical, want string }{
		{"He paused, — then left.", "He paused, then left."},
		{"He paused; — then left.", "He paused; then left."},
		{"He paused... — then left.", "He paused, then left."},
	}
	for _, c := range cases {
		speak(t, c.canonical, c.want)
	}
}

func TestSpeakFoldsLigatures(t *testing.T) {
	const canonical = "The ﬁrst oﬃce is oﬀ the ﬂoor."
	spoken := speak(t, canonical, "The first office is off the floor.")

	if got := canonicalOf(t, spoken, canonical, "first"); got != "ﬁrst" {
		t.Errorf("first maps to %q, want the ligature it came from", got)
	}
}

func TestSpeakExpandsOnlyTheNumberedNo(t *testing.T) {
	speak(t, "No. 5 is the one you want.", "Number 5 is the one you want.")
	// The word itself: the g2p already says "no", so touching it would be a change for no reason.
	speak(t, "No, thank you.", "No, thank you.")
	speak(t, "The answer was no.", "The answer was no.")
}

func TestSpeakMapsAWordBeforeADashExactly(t *testing.T) {
	// The space before a dash is dropped from the spoken form. If the copy piece keeps it on the
	// canonical side, every word inside that run maps to the whole run: "began" would cover
	// "it began ", which is how the highlight drifts a sentence while the audio is right.
	const canonical = "it began — as if"
	spoken := speak(t, canonical, "it began, as if")

	if got := canonicalOf(t, spoken, canonical, "began"); got != "began" {
		t.Errorf("began maps to %q, want %q", got, "began")
	}
	if got := canonicalOf(t, spoken, canonical, "it"); got != "it" {
		t.Errorf("it maps to %q, want %q", got, "it")
	}
	if got := canonicalOf(t, spoken, canonical, "as"); got != "as" {
		t.Errorf("as maps to %q, want %q", got, "as")
	}
}

func TestSpeakMapsAReplacementBackToItsAbbreviation(t *testing.T) {
	const canonical = "It happened on Jan. 5th."
	spoken := speak(t, canonical, "It happened on January 5th.")

	if got := canonicalOf(t, spoken, canonical, "January"); got != "Jan." {
		t.Errorf("January maps to %q, want %q", got, "Jan.")
	}
	// A word after the replacement still maps to itself, offset by the change in length.
	if got := canonicalOf(t, spoken, canonical, "5th"); got != "5th" {
		t.Errorf("5th maps to %q, want %q", got, "5th")
	}
}

func TestSpeakMapsEveryPieceInsideTheCanonicalText(t *testing.T) {
	const canonical = `She said, "No. 5 is on St. Mark's Ave. — near 42nd St." Then she left…`

	spoken := Speak(canonical)
	assertTiles(t, spoken)

	at := 0
	for i, p := range spoken.Pieces {
		if p.CanonicalStart < at {
			t.Errorf("piece %d goes backwards: %+v", i, p)
		}
		if p.CanonicalEnd > len(canonical) {
			t.Errorf("piece %d ends outside the canonical text: %+v", i, p)
		}
		at = p.CanonicalEnd
	}

	// And the whole spoken string maps to a span inside the canonical string.
	span, ok := spoken.Canonical(Span{Start: 0, End: len(spoken.Text)})
	if !ok {
		t.Fatal("Canonical(full) failed")
	}
	if span.Start != 0 || span.End > len(canonical) {
		t.Errorf("full span = %+v, want inside the canonical text", span)
	}
}

func TestCanonicalRejectsBadSpans(t *testing.T) {
	spoken := Speak("One sentence.")
	for _, span := range []Span{
		{Start: 0, End: 0},
		{Start: 3, End: 3},
		{Start: -1, End: 2},
		{Start: 0, End: len(spoken.Text) + 1},
	} {
		if _, ok := spoken.Canonical(span); ok {
			t.Errorf("Canonical(%+v) = true, want false", span)
		}
	}
}

func TestSpeakOnEmptyInput(t *testing.T) {
	spoken := Speak("")
	if spoken.Text != "" {
		t.Errorf("Text = %q, want empty", spoken.Text)
	}
	if len(spoken.Pieces) != 0 {
		t.Errorf("pieces = %+v, want none", spoken.Pieces)
	}
}

func TestSpeakIsIdempotentOnItsRules(t *testing.T) {
	// Running the spoken text through again must not change it further: if a rule emitted something a
	// later rule would touch, the two would fight on every pass.
	for _, canonical := range []string{
		`"He said, 'Don't,' and left."`,
		"It was — as ever — too late.",
		"He waited... and waited.",
		"It happened on Jan. 5th.",
		"St. Swithin's Day.",
	} {
		once := Speak(canonical).Text
		twice := Speak(once).Text
		if once != twice {
			t.Errorf("not stable: %q -> %q -> %q", canonical, once, twice)
		}
	}
}
