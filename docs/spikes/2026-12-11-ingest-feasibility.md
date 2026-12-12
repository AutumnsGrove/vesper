# 2026-12-11 · F1-lite, can S2 ingest be pure Go?

This is F1 (§6.1 of `docs/handoffs/2026-12-11-night-session.md`) cut to its three load-bearing questions,
with one hour's budget: **Q1** an epub read with the standard library into clean text and a real chapter
list, **Q3** chapter offsets that survive normalisation, **Q4** the zip and SSRF bounds. Written on
2026-12-11 against `main` at `968768b`, on the Mac mini, branch `spike/ingest`.

The code is throwaway and lives in `docs/spikes/ingest/`, its own module, nothing of it imported by
`internal/` and nothing of it in the product's `go.mod`. The measurements are the committed tests:

    cd docs/spikes/ingest && go test -v ./...

37 tests, 2,738 lines of Go across nine files, no network and no fixture files: every epub is built in the
test from string literals and every URL test uses `httptest`.

**Amended later the same day, in pull request #37:** §6 answers Q2, the last question the
note left open, with a harness in `docs/spikes/ingest/cmp` and `docs/spikes/ingest/cmd/extractcmp`. That
half needs the network and its table is recorded here rather than asserted; the offline half (`go test
./...`, which now also runs `cmp`) is unchanged in kind.

---

## 0. The verdict

| Part | Answer | The condition |
|---|---|---|
| **Epub** (Q1) | **Go**, with one new dependency | `golang.org/x/net/html` for the content documents; the package documents (container, OPF, NCX) need nothing beyond `archive/zip` and `encoding/xml`. Chapters come from the contents anchors, preferring the id the contents page quotes when a boundary carries two, and folding our split files back into the chapter they belong to. Four real books agree. |
| **Chapter offsets** (Q3) | **Go**, no condition | Normalise each chapter, join with a blank line, count at the join, never re-normalise the joined string. Proved against the real `internal/text.Normalise`, not a copy. |
| **Hostile input** (Q4) | **Go**, no condition | A guarded reader for the zip and a dial-time check for the URL. Both are small and both have a test per case. |
| **URL extraction** (Q2) | **Go, hand-written** (chosen 2026-12-11) | The hand pass and the two ports were level on the ten pages, so the dependency decided it. Autumn chose the hand-written pass, which lands as D34 and `internal/ingest/url.go` in the URL slice (#38), not in this one. The measurement and its bias are in §6. |
| **speed on more books** (Q5) | **Mostly answered** | 45 books, 172 KB to 3.2 MB of text, 7 to 89 ms, median 15. The largest is 79% of the 4 MiB text cap and the deadline is 30 s, so the bound is not in doubt; a book *at* the cap is still unmeasured. |
| **md/txt** (Q6) | **Answered, and shipped** | `internal/ingest/markdown.go` landed in `d6f1a19` after this note was written: level 1 and 2 ATX headings are chapters, deeper headings stay as text, fenced code, tables, images and a leading front-matter block are dropped, links keep their text, and a text file is one chapter. |

---

## 1. Q1: an epub with the standard library

The whole pipeline, in `docs/spikes/ingest/epub.go`:

1. `archive/zip`, through the guard from Q4, so every entry read is counted before it is decompressed.
2. `META-INF/container.xml` → `encoding/xml` → the OPF path.
3. The OPF → `encoding/xml` → `dc:title`, `dc:creator`, the manifest, the spine, and the item whose
   `properties` contains `nav`.
4. The nav document → `golang.org/x/net/html` → contents entries, in order, with their anchors; or the
   NCX, when a book has no nav, through `encoding/xml`.
5. Each spine document → `x/net/html` → paragraphs, skipping `script`, `style`, `head`, the contents
   document and any `<nav>`.
6. Chapters split where the contents page says: file names first, then anchors. A file the contents never
   names belongs to the chapter it falls inside; a recognised section heading the contents forgot (Prologue,
   Foreword) starts one anyway; and furniture before the contents list's first chapter is dropped.
   Paragraphs are joined with one blank line (the shape `text.Normalise` keeps).

### The one measurement that decides the dependency

XHTML is not XML. It carries named entities, and `encoding/xml` refuses them:

    TestXMLEntityIsWhyNotEncodingXML
      encoding/xml: invalid character entity &nbsp; (no semicolon)

So the content documents need a tokenizer and `x/net/html` is the standard library's in all but address.
The package documents stay on `encoding/xml`, which is exactly what they are for.

### Forty-five real books

*Moby-Dick* was the first live check, three more came from Autumn's Downloads, and then her whole library:
**45 epubs**, 0.2 to 18.3 MB, trade paperbacks, translated fiction, self-published ADHD books, Project
Gutenberg, Calibre exports and iCloud purchases. All are **live checks, not committed**; the committed
fixtures are hand-built epubs of a few hundred bytes.

What the corpus says, in one line each:

| | |
|---|---|
| books read | **45 of 45**, 1,979 chapters |
| read failures | **0** |
| spans that did not slice back exactly | **0** (1,979 chapters, every one checked) |
| largest text | 3,293,000 bytes, *Infinite Jest*, 79% of the 4 MiB cap |
| slowest | 89 ms, also *Infinite Jest*, against a 30 s deadline |
| median | 15 ms |
| fewest chapters | 7 (*Before the Coffee Gets Cold*) |
| books whose contents anchors fired | 11 |
| books needing the numeral fallback | 1 |
| smallest / largest book | 172 KB / 3.2 MB of text |
| books read chapter-per-file | 33 |

Four of the 45 needed a rule the first four books had not taught, and each rule is now a test:

**1. The NCX is not optional.** Every book carries one, and some have no nav document at all. Reading only
the epub 3 nav left *A System for Writing* with 21 chapters called "Chapter 1" to "Chapter 21" and its
contents page unread. Reading the NCX gave its 13 real entries (`TestNCXSuppliesChapters`,
`TestNavWinsOverNCX`).

**2. One chapter boundary carries two ids, and the contents page names the second.** Gutenberg's epubmaker
writes:

```html
<p><a id="link2HCH0009"><!-- H2 anchor --></a></p>
<div style="height: 4em;"><br/><br/><br/><br/></div>
<h2 id="pgepubid00013">CHAPTER 9. The Sermon.</h2>
```

A walker that keeps the first id on the boundary keeps `link2HCH0009`, which no contents entry names, and
the match silently finds nothing: *Moby-Dick* came out as 19 chapters instead of 147, with blocks of ten
stuck together. All 145 anchors *are* in the body. Preferring the id the contents page quotes
(`TestAnchorBeatsTheFirstIDAtABoundary`) is all it took.

**3. A file the contents page never names, with no heading, is a split of the chapter before it.** Calibre
cuts books into `text/part0000_split_013.html`, gives every piece the same garbage `<title>`, and gives the
pieces no headings. Giving each one a chapter turned a 13-chapter book into 30 (`TestSplitFilesContinue
TheChapterBefore`).

**4. A title page headed with the chapter's own words must not become a chapter of its own.** Four books
had a second chapter called "Chapter 1": the leading group's heading and the first contents entry agreed.
Folding the leading group into the chapter it introduces fixed all four (`TestFrontMatterWithTheChapter
TitleFolds`), and where a chapter has no name at all the file's own name is the last resort before
numbering (`01_Cover.xhtml` is "Cover"), with numbering skipping numbers a real chapter already has.

**5. The contents list is the chapter list; a book's own table of contents is furniture, not a chapter.**
Found on *Hyperion* after the corpus pass, and the reason this rule exists. Its spine opens with a cover
image, then a second table-of-contents page (an HTML list of links, which is not the NCX), then the review
quotes and the series list, and only then the first chapter the NCX names. Read by the old rules the book
opened on its own contents page titled "Chapter 1", and every tale and journal marked `<h1>` between the
numbered chapters became a top-level chapter the book's contents page does not have: 19 chapters for a
book whose NCX lists 11. The Prologue, a bold `<div>` the NCX forgot, was glued onto the Dedication.

The rule now: when a contents list exists, it is the chapter list *between its first and last named
entries*. A file it does not name there belongs to the chapter it falls inside, *heading or not*. A
first paragraph that is a standard section word (Prologue, Epilogue, Foreword, Preface, Introduction,
Afterword) starts a chapter the list forgot. Before the first named entry, a file is dropped only when
its *content and structure* say furniture: a furniture word in the heading, `<title>` or first line; a
page that is mostly link text (a contents page, per-line or inline, and this one is checked even when the
page has a heading, so `<h1>Contents</h1>` is furniture); or an unheaded page that either names itself a
list and is only short punctuation-free labels (a series list) or is a praise page (quotations credited
to a publication). The credit's leading token decides: a publication subject ("says the New York Times
Book Review", "— Kirkus Reviews", with plural and magazine names matched) is a credit, while a pronoun or a
speech verb with a person for a subject ("she said, reading the Times", "asked Jane") is a dialogue tag.
The subject ends at the first comma, so "said the man, checking the time" is a tag, and the quoted body is
never scanned for a publication word. Bare quotations are tagless dialogue and
short unpunctuated lines are verse unless the page names itself a list, so both are kept; so is anything
that reads as sentences. Everything
else falls through to the normal title path. A *headed* file before the first entry or after the last is a
chapter the list forgot and keeps its heading, because a partial list that starts late or stops early must
not drop or mulch real chapters. That book reads as Title Page, Copyright Page,
Dedication, Prologue, One to Six, Epilogue, Also by Dan Simmons, with every tale inside the numbered
chapter it belongs to (`TestContentsListIsTheChapterList`). A book with no contents list at all keeps the
heading rule, because its headings are the only structure there is.

Two more things worth writing down:

- **A contents page can be wrong in the source**, and the reader should repeat it rather than fix it.
  *A World of My Own*'s nav literally says `eCopyright`, and *Kundera* numbers its chapters 1 to 29 again
  in every part, so five of the 45 books have repeated chapter titles that are the book's own doing. A
  title repeated is not by itself a bug.
- **One book's contents page is broken, and the structure was somewhere else.** *House of Leaves* has 252
  spine files, an NCX with one entry in it, no headings at all and 252 files called `unnamed`. Its chapters
  are real, though: the book puts a chapter number alone in a paragraph, `I` to `XXIII`, with the book's own
  `XXXXX` between XVI and XVII. Reading those, and only when the contents page is degenerate like this,
  gives **24 chapters** where there was one chapter of 1.1 MB, and `Stats.Numerals` counts 23 of them.
  The rule is deliberately narrower than a heading heuristic, and narrower than the first version of it:
  the numeral must be valid roman syntax, **printed in upper case**, starting at I and counting up. A file
  with no numeral in it joins the chapter before it *only if it has no heading and no contents name of its
  own, anchored or file-level*, because a book with no contents page but real `<h1>` headings is not
  degenerate and its headings must keep making chapters, and a degenerate book's single entry may point at
  an anchor inside a middle file. A lone lower-case `i` is a page number, and a page number does not start a
  chapter because it is neither upper case nor I.

### Prior art: ebook2audiobook

[DrewThomasson/ebook2audiobook](https://github.com/DrewThomasson/ebook2audiobook) is the popular project
with the closest pipeline, so it was read before designing `internal/ingest`. It converts **everything**
through Calibre's `ebook-convert` into one predictable epub shape (`--epub-version=3`,
`--page-breaks-before=h1,h2,h3,h4,h5`, `--chapter-mark=pagebreak`, `--flow-size=0`), reads that with
`ebooklib`, cleans the HTML with BeautifulSoup, takes chapters from the TOC with heuristics behind it, and
splits sentences with a regex or Stanza before synthesising one audio file per sentence.

What is worth taking:

- **The one-shape idea.** Their parser is small because Calibre has already flattened 20 input formats
  into one. Vesper cannot shell out to Calibre (one Go binary, no runtime dependencies, and Calibre is a
  Python application under GPL-3), so the equivalent is to make *our* epub reader good and let epub be the
  destination format, which is what this spike measured: 45 of 45 books, no failures.
- **Their heading heuristic**, for text that has no markup left: all caps up to eight words, title case up
  to five, only the first line of a block. That is a measured rule from a project that sees far more
  badly-formed books than we do, and it is worth having on the shelf for OCR'd input.
- **Their honesty about chapter quality**: their README recommends epub or mobi because "automatic chapter
  detection" is unreliable elsewhere, which matches exactly what the corpus above shows.

What is deliberately not taken:

- **Their heading heuristic, applied to epubs.** It was implemented here and measured: on the 45 books it
  changed 12 first chapter titles and improved none of them. `East of Eden`'s front matter became
  "PENGUIN BOOKS", *A Tale of Two Cities* lost its real title for "Table of Contents", and one book gained
  "ACCLAIM FOR HARUKl MURAKAMI' S". A heading-shaped first line in an epub is usually front-matter
  furniture, not a chapter name, so the rule was reverted rather than kept "because a big project has it".
  It is the right rule for OCR, where there is nothing else; there is something else here.

  The book that did need structure out of its own text got a **narrower** rule than theirs: *House of
  Leaves* is only readable because a paragraph that is validly a roman numeral, starting at I and counting
  up, is a chapter, and the `XXXXX` the book itself prints is refused by the roman round trip. Their
  heuristic would have taken "PENGUIN BOOKS" as a chapter name; this one cannot.
- **Synthesis by sentence with no map back to the text.** That design cannot draw a highlight over the
  word being spoken, which is the whole product (PLAN.md). Vesper's segments are content-addressed and
  carry per-word timings; theirs are one file per sentence with a sentence-level VTT, which is a different
  product with a different ceiling.

### Stats, so S2 notices a book being read wrongly

`EPUB.Stats` carries what a log line needs: which document supplied the chapter list (`nav`, `ncx` or
`spine`), how many entries it had, how many of those named an anchor, how many anchors fired, and where
the titles came from (`FromNav`, `FromHeading`, `FromTitle`, `Fallback`, `Continued`). Every real failure
in this section showed up as a number in that struct before it showed up in a chapter list, and nothing
else in the system would have noticed at all.

### The other things it got right

- The contents document is in the spine of most epubs and is skipped, so no chapter is a list of numbers.
- `&nbsp;`, `&mdash;` and friends decode through the tokenizer; `strings.Fields` then collapses the
  non-breaking space, so the text has no doubled spaces.
- An epub 2 chapter that declares `iso-8859-1` is widened to UTF-8 before the tokenizer sees it
  (`charset.go`). Strict latin-1 would be wrong: the label means **windows-1252** under the WHATWG encoding
  standard, which is how every browser reads it, so 0x80 to 0x9F become curly quotes and dashes rather than
  C1 control characters. `TestLatin1ChapterIsWindows1252` puts those bytes through `ReadEPUB` and asserts the
  controls are gone. The table is 32 characters and a hand-rolled loop, because `x/text` is a second module
  for one page of code.

---

## 2. Q3: the offsets survive normalisation

The construction is four lines in `internal/text/assemble.go`, where it lives beside `Normalise`, and it
is the whole answer:

```go
for each chapter:  n := Normalise(chapter.Text)     // final length, before any offset is counted
                   start := len(doc); doc += "\n\n" + n; span = {start, len(doc)}
```

**The join is a blank line, and that is load-bearing.** `Normalise` merges a line ending in a hyphen with
the line after it. Joined with a single newline and normalised *again*, the last word of one chapter would
absorb the first word of the next and every offset after it would move. A blank line is a paragraph
boundary to `Normalise`, so no later pass can glue two chapters together.

`TestAssembleDoesNotJoinAWordAcrossChapters` pins that, and `TestAssembleIsNotNormaliseOfTheJoin` pins the
corollary, which belongs on the record
before S2 starts:

> **The canonical text of a book is not `Normalise(the raw chapters joined)`.** It is the normalised
> chapters joined. Normalising the join is a different string with different offsets. `Assemble` is the
> only way to build it, and nobody may "simplify" it later.

What the tests prove, against the real `internal/text.Normalise` through a `replace`:

| Test | What it pins |
|---|---|
| `TestAssembleSlicesExactly` | every span slices back to exactly its normalised chapter, including a `exam-\nple` hyphen join and curly quotes; spans are separated by exactly one blank line |
| `TestAssembleDoesNotJoinAWordAcrossChapters` | a chapter ending `inter-` and the next starting `national` stay two chapters |
| `TestAssembleIsNotNormaliseOfTheJoin` | normalising the joined text is a different string with different offsets, which is why the construction is the only way |
| `TestAssembleSkipsEmptyChapters` | a whitespace-only chapter leaves no span and no run of blank lines |
| `TestAssembleOffsetsAreBytes` | offsets are UTF-8 bytes: `Ça va`, `très`, and a Japanese sentence all slice on rune boundaries, and a normalised slice is the same length as its span |

One consequence worth writing down for the reader UI: a chapter's `End` is the start of the next chapter's
blank line, so `doc[start:end]` never includes the separator. Slicing across chapters is `End + 2`.

---

## 3. Q4: hostile input, bounded

### The zip

| Bound | Value | Why that number |
|---|---|---|
| entries | 2,000 | a book has tens; a bomb has thousands |
| per entry | 32 MiB | a single XHTML file larger than this is not a chapter |
| total decompressed | 128 MiB | a 25 MiB upload of XHTML compresses about five to one, so 125 MiB is the honest ceiling |
| name | clean relative path, ≤ 255 bytes, no `\`, no `:`, no leading `/`, no `..`, no duplicate | one name, one entry, inside the archive |

Every read goes through `Guard.Read`, which checks the declared size, then reads through an
`io.LimitReader` at the cap, so a header that lies is caught by the reader rather than trusted.

| Hostile case | What happens | Test |
|---|---|---|
| 2,000+ entries | refused at open, before decompressing | `TestTooManyEntries` |
| one entry that decompresses past 32 MiB | `ErrEntryTooLarge` | `TestEntryTooLarge` |
| three acceptable entries that add up past the total | `ErrTotalTooLarge` on the third | `TestTotalTooLarge` |
| `../evil.xhtml`, `/etc/passwd`, `OEBPS\ch1.xhtml`, `C:/…`, empty, 256-byte name | `ErrUnsafePath`, at open | `TestUnsafePaths` |
| two entries with one name | `ErrUnsafePath` | `TestDuplicateEntryName` |
| the spine points at a file the zip does not have | `ErrMissingEntry`, naming the file | `TestReadEPUBMissingSpineFile` |
| `container.xml` points at `../content.opf` | refused by the same guard | `TestContainerRootfileTraversal` |
| an epub with no nav at all | falls back to the spine, no error | `TestReadEPUBWithoutNavFallsBackToSpine` |

Not covered tonight: a nav that loops, and a nav whose anchors point at themselves. Both are cheap tests
once the nav is a graph instead of a list, which it is not yet.

### The URL

One rule, applied at the only moment it cannot be argued with: **`net.Dialer.Control`**. It receives the
address *after* resolution, on the connection that is about to be made, so a name that answers public to
the policy check and private to the connect cannot get through.

| Refused | Prefixes |
|---|---|
| loopback, this host | `127.0.0.0/8`, `0.0.0.0/8`, `::1/128`, `::/128` |
| private | `10.0.0.0/8`, `172.16.0.0/12`, `192.168.0.0/16` |
| link-local, metadata | `169.254.0.0/16`, `fe80::/10` |
| **the tailnet** | `100.64.0.0/10`, `fc00::/7` |
| multicast, reserved, benchmarking | `224.0.0.0/4`, `240.0.0.0/4`, `198.18.0.0/15`, `ff00::/8`, `192.0.0.0/24` |

`::ffff:127.0.0.1` is unmapped to `127.0.0.1` first, and the test table includes both, plus `100.63.` and
`100.128.` as the neighbours that must stay allowed.

**A zone is refused outright.** `netip.Prefix.Contains` answers false for any address carrying one, so
`::1%lo` and `fe80::1%lo` would slip past every prefix in that table: the first version of this check let
`http://[::1%25lo]:PORT/` read a loopback server. Nothing she pastes has a zone in it, so it is refused
rather than stripped (`TestFetchRefusesLoopback` runs that exact URL).

| Bound | Value | Test |
|---|---|---|
| scheme | `http`, `https` only | `TestRefusedRequests` |
| credentials in the URL | refused, because they end up in a log and a referrer | `TestRefusedRequests` |
| body | 5 MiB, read through a limit reader | `TestBodyCap` |
| deadline | 10 s, on the context and the client | `TestDeadline` |
| redirects | 3, then `ErrTooManyRedirects` | `TestRedirectCap` |
| every hop | dials again, and therefore checks again | `TestDialCheckedPerHop` |
| a zoned literal | refused: `::1%lo`, `fe80::1%lo` | `TestBlockedAddresses`, `TestFetchRefusesLoopback` |

Two things the tests taught that the design note has to keep:

- **A same-origin redirect does not dial again**, so it reuses the connection whose address was already
  checked. That is correct, but it means the per-hop guarantee is "every connection is checked", not
  "every hop is re-checked". The first version of `TestDialCheckedPerHop` asserted two dials for a
  same-origin redirect and failed at one.
- `url.Parse("not a url at all")` succeeds with an empty scheme, so the scheme check is what refuses it.
  The sentinel is `ErrBadScheme`, not `ErrBadURL`.

---

## 4. The dependency, checked rather than remembered

| | |
|---|---|
| module | `golang.org/x/net` |
| package | `golang.org/x/net/html` (the tokenizer only) |
| version | `v0.63.0`, released **2026-11-17** |
| licence | BSD-3-Clause (`~/go/pkg/mod/golang.org/x/net@v0.63.0/LICENSE`) |
| cgo | none. `CGO_ENABLED=0 go build ./...` succeeds and `go list -deps` reports no `.CgoFiles` in the graph |
| maintainer | the Go team, `go.googlesource.com/net` |
| what it replaces | a hand-written HTML tokenizer, which is the thing STANDARDS §1 says a dependency may exist to replace |
| cost | one module in `go.mod`, one line in `go.sum`, no transitive modules (`go mod why` reports nothing for `x/text`) |

`golang.org/x/net/html` is where `html.Parse` users already are, and the standard library's own tests use
it. The alternative that would keep the dependency count at zero is `encoding/xml` with an
entity-expanding `CharsetReader`, which is a rewrite of a tokenizer by another name.

---

## 5. The proposed `internal/ingest` design

One page, as the brief asks. Nothing of this is built.

```go
// Package ingest turns a source she handed us into the one canonical document.
func Ingest(ctx context.Context, src Source) (*Doc, error)

type Source struct {           // exactly one field set
    Text string                // pasted text, or a file we read
    URL  string                // S2's fetch, when she asks for a link
    Name string                // filename, for the title fallback and the content type
}

type Doc struct {
    Title    string
    Author   string
    Chapters []Chapter         // Title, Text, in reading order
    Source   string            // "text", "epub", "md", "url"
}
```

- **One text string, built once.** `internal/ingest` returns chapters of raw text; the caller does the
  one thing that makes the coordinate space: `text.Assemble`. **`Assemble` now lives in `internal/text`
  beside `Normalise`**, with this construction and its tests, so the rule and the normaliser are in one
  package and the spike imports it rather than keeping a copy.
- **Bounds are constants in one file**, `internal/ingest/bounds.go`, quoted from the intake: upload
  25 MiB, text 4 MiB normalised, deadline 30 s, URL fetch 5 MiB / 10 s / 3 redirects, zip 2,000 entries /
  32 MiB per entry / 128 MiB total. A *normalised* text over 4 MiB is a `413` with the number in it.
- **Chapters, in order of what the source gives:** the contents list it names (file, then anchor) when one
  exists, a recognised section heading for an unnamed file, then the spine's own headings when there is no
  contents list, then numerals when the contents is degenerate (epub); ATX level 1 and 2 headings (md); one
  chapter (text); the extractor's paragraphs (url).
- **Errors the API turns into status codes:**

| `ingest` error | API |
|---|---|
| `ErrUnsafeArchive`, `ErrBrokenBook` (empty spine, missing spine file) | `400`, "that file is not a book we can read" |
| `ErrTooLarge` (any cap) | `413`, with the number |
| `ErrUnknownType` (not zip, not md, not text) | `415` |
| `ErrDeadline` (the 30 s budget) | `504` |
| `ErrBadURL`, `ErrBlockedAddress`, `ErrBadScheme` | `400`, "that address is not one this box fetches" |
| a network failure that is not ours | `502` |

- **Proposed S2 pull requests, in order, each one green on its own:**
  1. ~~`internal/text`: move `Assemble` and its tests out of the spike.~~ **Done** (`feat/text-assemble`):
     `text.Chapter`, `text.ChapterSpan` and `text.Assemble`, with the spike importing it.
  2. `internal/ingest`: `Source`, `Doc`, the bounds, the errors, and pasted text end to end. `Ingest`
     with `Text` set only, wired to `POST /documents` behind the same `501` it answers now.
  3. epub: the guard, the package readers, the walker, the anchor-then-title split, and the fixture
     epubs from this spike as tests.
  4. md and txt: headings become chapters, fenced code and front matter dropped, no library.
  5. url: the fetch, then the extractor the Q2 comparison chooses. This is the one that changes
     `AGENTS.md`'s outbound-host sentence, so it lands with that change.

---

## 6. Q2: which extractor, measured

The question was left open on 2026-12-11: the fetch machinery is proven, but a fetched page is not prose
until something picks the prose out of it. Three candidates, ten real pages, one measurement:

| | Candidate | What it is | Modules added |
|---|---|---|---|
| **A** | `cmp/hand.go` | a hand-written `x/net/html` pass: strip chrome, score the containers, prune the winner | **none** (`x/net/html` is already required by the epub reader) |
| **B** | `github.com/ryanfowler/readability` v0.1.1 | an independent Go port of Mozilla Readability.js, tracking its 130-case test corpus | one (`x/net` only) |
| **C** | `codeberg.org/readeck/go-readability/v2` v2.1.3 | the maintained fork of `go-shiori/go-readability` that the Readeck app ships | five, including `x/text` and `cascadia` |

The harness is committed in `docs/spikes/ingest/cmp` and `docs/spikes/ingest/cmd/extractcmp`, and it is
the measurement rather than an assertion:

    cd docs/spikes/ingest && go run ./cmd/extractcmp        # ten live pages, dumps into /tmp/extractcmp
    cd docs/spikes/ingest && go test ./cmp/                 # the offline half: shape, hostile pages, decoding

### The method

- **Ten pages of different shapes, not ten sites of one shape:** Wikipedia (reference, citations, nav
  rail), MDN (docs with a sidebar), the Go blog (code), *How to Do Great Work* (a 1998 table layout with
  no semantic markup), danluu.com (minimal personal blog), the Guardian (news behind a consent wall),
  King Arthur Baking (a recipe in a React app), a Substack post (newsletter chrome), Aozora Bunko
  (Shift_JIS XHTML with furigana), and Hacker News (a thread, not an article at all).
- **Gold written off the source, not off an answer.** For each page, three passages from its own content
  (start, middle, end) and two or three strings from its chrome (navigation, consent, newsletter, related
  links, footer). The harness reports passages kept and chrome kept. The snippets are in `main.go` beside
  the URL they come from.
- **One converter for all three.** Each candidate returns a `*html.Node`, and `cmp.String` turns any node
  into paragraphs the same way. The comparison measures extraction, not text conversion, and the output
  is the shape `text.Normalise` keeps.
- **Matched with paragraph breaks flattened**, because a candidate that splits a paragraph in two places
  has still kept the words, and the product re-flattens every block through `Normalise` anyway.

### What the ten pages say

| page | bytes | source chars | extractor | chars | blocks | kept | chrome kept | ms |
|---|---:|---:|---|---:|---:|---:|---:|---:|
| wikipedia | 359768 | 56077 | hand | 48676 | 412 | 3/3 | 0/3 | 15.2 |
| | | | fowler | 50755 | 425 | 3/3 | 0/3 | 7.5 |
| | | | readeck | 50755 | 425 | 3/3 | 0/3 | 11.3 |
| mdn | 190423 | 8630 | hand | 3137 | 22 | 3/3 | 0/3 | 0.8 |
| | | | fowler | 3611 | 44 | 3/3 | 0/3 | 1.5 |
| | | | readeck | 3611 | 44 | 3/3 | 0/3 | 2.5 |
| goblog | 42252 | 10445 | hand | 8423 | 31 | 3/3 | 0/3 | 1.4 |
| | | | fowler | 8423 | 31 | 3/3 | 0/3 | 0.9 |
| | | | readeck | 8423 | 31 | 3/3 | 0/3 | 1.5 |
| pg | 79767 | 66532 | hand | 66532 | 236 | 3/3 | n/a | 7.6 |
| | | | fowler | 66503 | 292 | 3/3 | n/a | 4.2 |
| | | | readeck | 66532 | 236 | 3/3 | n/a | 6.8 |
| danluu | 47459 | 41655 | hand | 40929 | 75 | 3/3 | 0/2 | 2.2 |
| | | | fowler | 33393 | 60 | **2/3** | 0/2 | 1.5 |
| | | | readeck | 41468 | 78 | 3/3 | 0/2 | 2.5 |
| guardian | 333981 | 9039 | hand | 6749 | 17 | 3/3 | 0/3 | 1.2 |
| | | | fowler | 6308 | 13 | 3/3 | 0/3 | 1.8 |
| | | | readeck | 6308 | 13 | 3/3 | 0/3 | 1.5 |
| kingarthur | 338393 | 12601 | hand | 3632 | 19 | 3/3 | 0/3 | 2.9 |
| | | | fowler | 3675 | 21 | 3/3 | 0/3 | 4.2 |
| | | | readeck | 3733 | 27 | 3/3 | 0/3 | 8.6 |
| substack | 220372 | 8552 | hand | 6793 | 25 | 3/3 | 0/3 | 2.1 |
| | | | fowler | 8014 | 50 | 3/3 | **1/3** | 1.4 |
| | | | readeck | 7988 | 49 | 3/3 | 0/3 | 2.3 |
| aozora | 618230 | 546771 | hand | 544963 | 1220 | 3/3 | 0/2 | 19.1 |
| | | | fowler | 545728 | 1333 | 3/3 | 0/2 | 27.7 |
| | | | readeck | 545728 | 10346 | **1/3** | 0/2 | 27.0 |
| hn | 99662 | 28139 | hand | 24158 | 129 | 2/3 | 0/3 | 8.6 |
| | | | fowler | 23014 | 113 | 1/3 | 0/3 | 11.0 |
| | | | readeck | 23014 | 113 | 1/3 | 0/3 | 21.4 |

| | passages kept | missed | chrome kept | ms, ten pages |
|---|---:|---:|---:|---:|
| hand | **29 of 30** | 1 | **0** | 61.3 |
| fowler | 27 of 30 | 3 | 1 | 61.5 |
| readeck | 26 of 30 | 4 | **0** | 85.3 |

Ten pages is not a benchmark and this is not a ranking. What it is: no candidate failed a page, all three
are far under the 30 s budget (the worst is 28 ms on a 546,000-character novel), and the differences are
edge cases rather than classes of page.

### The pages that differ, and why

- **danluu: fowler drops 8,200 characters, 20% of the page**, and misses the end of the essay. The hand
  pass and readeck keep it. This is the only miss that loses real prose.
- **substack: fowler keeps the heading "Discussion about this post"** and the comment section under it. A
  newsletter's comments are not the newsletter.
- **aozora: readeck breaks furigana out of the sentence.** Every `<ruby>` becomes its own paragraph, so
  the answer is 10,346 blocks where the source has 1,220 and the prose reads `私（わたくし）` / `はその人を
  常に…` instead of in one line. The characters are all there; the sentence is cut. A Japanese book would
  be read this way.
- **mdn: the hand pass is the cleanest answer** (it drops "See full compatibility" and "Try it", which
  fowler keeps), and it is also the least complete: 22 blocks against 44, because a few real headings
  ("Attributes", "Usage notes") sit in a region it prunes.
- **hn: nobody keeps the story title**, because on Hacker News the title is an anchor in a table cell and
  the body is the comment table. The fix is `<title>` for the document title, not a better extractor, and
  it is a reason for the URL slice to take a title from metadata before it takes one from prose.
- **guardian: all three start with the image caption** ("…pictured in the 1970s. Photograph: …"). It is a
  real part of the page, but it is not the first thing anyone wants read aloud. Worth a rule: a caption
  before the first body paragraph is not the first paragraph.
- **The hand pass's own leftovers**: "For more recipes like this subscribe to our newsletter" at the end
  of the King Arthur page, a bare `[return]` at the end of danluu, and Wikipedia's "Look up in Wiktionary"
  rail at the tail. None is a gold snippet, all are visible in the dumps, and all are cheap to tune.

### The dependency, measured rather than argued

| | fowler | readeck |
|---|---|---|
| modules added | 1 (`golang.org/x/net`, already in the product's `go.mod`) | 5 (`x/net`, `x/text`, `cascadia`, `go-shiori/dom`, `gogs/chardet`, `itlightning/dateparse`) |
| packages in the build | 94 | 232 |
| binary, a program that only extracts | 5.28 MB | 8.78 MB |
| cgo | none, `CGO_ENABLED=0` builds and `go list -deps` reports no `CgoFiles` | none, same check |
| licence | Apache-2.0, with a `NOTICE` naming Mozilla Readability | MIT (cascadia BSD-3, chardet MIT, dateparse MIT, dom MIT) |
| release measured | v0.1.1, 2026-08-25 | v2.1.3, 2026-09-30 |
| imported by | 0 modules | 83 modules |
| upstream | Mozilla Readability.js, pinned at a commit, with its 130-case corpus in-tree | `go-shiori/go-readability`, itself a line-by-line port of Readability.js v0.6 |
| the risk | young: one maintainer, no downstream users yet | five modules deep, and `x/text` alone is a bigger surface than the epub reader needed |

`STANDARDS.md` §1 says a dependency has to earn its place: pure Go, maintained, and replacing something
we would otherwise get wrong. Readability is a real algorithm and a hand pass is not the same thing, so
the argument for a port is not "it is a parser" but "it has been wrong on 2,659 pages already and been
fixed". The counter-argument is measured above: on the ten pages she would actually paste, the hand pass
did not do worse, and it costs nothing.

### Hostile pages

`TestExtractorsSurviveHostilePages` runs all three against an empty body, a JSON document, a page with no
prose, a single two-megabyte word, ten thousand paragraphs, table soup, unclosed tags, a comment-only
document and a 400-deep nest. All three return. None panics, none hangs.

The bound that makes the recursive hand pass safe is in `x/net/html`, not in the pass: **the parser refuses
an open stack deeper than 512 elements** (`html: open stack of elements exceeds 512 nodes`), so no fetched
page can hand any extractor a tree deep enough to threaten a walk. The test pins that refusal, because a
recursive walk with a parser-side limit is only safe as long as the limit is there.

### One thing the fetch has to do that the fetch spike does not

King Arthur's `<meta charset="utf-8">` sits below a few long `<script>` tags, and `x/net/html`'s own
`charset.DetermineEncoding` only reads the first 1,024 bytes. Read with only that sniffer, every page from
that site arrives as windows-1252 mojibake, and every extractor then does its job on nonsense. `cmp.Decode`
takes the declaration first (including an XHTML `<?xml ... encoding="Shift_JIS"?>`, which `DetermineEncoding`
does not read at all), then trusts a body that is already valid UTF-8, then sniffs. The Aozora page is the
test for the first case and King Arthur for the second; `TestDecodeReadsTheDeclaration` pins both.

The spike's `Fetcher` returns the body and no headers. The URL slice needs the declared content type too,
or the same resolution above, and it must not skip this step: a page that arrives as mojibake looks exactly
like an extractor that failed.

### The recommendation

**The hand-written pass, for the first URL slice, with the harness kept** so that the next page that reads
wrong can be added in a minute and the decision re-measured against the ports rather than re-argued.

Two things make that a recommendation and not a verdict:

- **The bias is real.** The hand pass had ten pages of feedback during the same session in which it was
  written; neither port was tuned at all. 29 of 30 is an upper bound on what mine does with fresh pages,
  and 27 and 26 are lower bounds on what theirs do.
- **The dependency rule is hers, not the measurement's.** If a young module doing extraction is cheaper to
  carry than a few hundred lines to own, fowler is the swap-in and it does not fail the ten pages.

---

## 7. Still unanswered, in the order to ask them

1. **Q5, the last 21% of the text cap.** 45 books measured, the largest 3.2 MB against a 4 MiB ceiling,
   so the shape of the curve is known but its end is not: one synthetic book padded to exactly 4 MiB
   would close it in minutes. The other half of Q5, a deliberately *bad* book (300 files, every entry
   near a cap), is the guard's job and its tests cover the caps one at a time rather than together.
2. **Q7, OmniParser's fixtures.** Not looked for tonight. The plan wants them as goldens.
3. **Q8, the outbound-host sentence in `AGENTS.md`.** **Answered 2026-12-11:** Autumn accepted it as
   drafted, and the URL slice (#38) applies it word for word. Until that slice lands, `AGENTS.md` still
   reads as before. For the record, the sentence:
   > **Audio is never sent to a provider that is not in the config.** The only outbound hosts are the
   > voice box on the tailnet and `openrouter.ai`, both documented in the homelab service doc, plus, only
   > when she asks for it, the one URL she pasted, fetched under the SSRF bounds in `docs/API.md`.
4. **Q9, PDF.** One paragraph, still owed: pure-Go PDF text extraction is a font-metric and text-layout
   problem, not a parsing one, and nothing in the intake needs it before S3.
5. **Epub 2's NCX**, and **epub 3 fixed-layout** (a comic is a page of images; there is no text to
   narrate). Both are one-paragraph decisions for S2's design.

---

## 8. What this note does not do

- No product code changed: `internal/` and the root `go.mod` are untouched, and `make check` does not see
  this module.
- No decision is appended to `PLAN.md`. This is a spike answering a question; S2's design is where the
  decisions land, and that waits for Autumn's go-ahead.
- `AGENTS.md` is not edited, per Q8.
- The live check on *Moby-Dick* is not committed: it reads a file from `/tmp` and reports numbers. The
  committed fixtures are hand-built epubs of a few hundred bytes, per `docs/TESTING.md`.
