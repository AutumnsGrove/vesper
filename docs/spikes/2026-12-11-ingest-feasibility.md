# 2026-12-11 · F1-lite, can S2 ingest be pure Go?

This is F1 (§6.1 of `docs/handoffs/2026-12-11-night-session.md`) cut to its three load-bearing questions,
with one hour's budget: **Q1** an epub read with the standard library into clean text and a real chapter
list, **Q3** chapter offsets that survive normalisation, **Q4** the zip and SSRF bounds. Written on
2026-12-11 against `main` at `968768b`, on the Mac mini, branch `spike/ingest`.

The code is throwaway and lives in `docs/spikes/ingest/`, its own module, nothing of it imported by
`internal/` and nothing of it in the product's `go.mod`. The measurements are the committed tests:

    cd docs/spikes/ingest && go test -v ./...

28 tests, 2,100 lines of Go across six files, no network and no fixture files: every epub is built in the
test from string literals and every URL test uses `httptest`.

---

## 0. The verdict

| Part | Answer | The condition |
|---|---|---|
| **Epub** (Q1) | **Go**, with one new dependency | `golang.org/x/net/html` for the content documents; the package documents (container, OPF, NCX) need nothing beyond `archive/zip` and `encoding/xml`. Chapters come from the contents anchors, preferring the id the contents page quotes when a boundary carries two, and folding our split files back into the chapter they belong to. Four real books agree. |
| **Chapter offsets** (Q3) | **Go**, no condition | Normalise each chapter, join with a blank line, count at the join, never re-normalise the joined string. Proved against the real `internal/text.Normalise`, not a copy. |
| **Hostile input** (Q4) | **Go**, no condition | A guarded reader for the zip and a dial-time check for the URL. Both are small and both have a test per case. |
| **URL extraction** (Q2) | **Not asked tonight** | The fetch *machinery* is proven; which extractor is worth its weight is not. |
| **speed on more books** (Q5) | **Measured once** | One real book, 1.25 MB of text, 41 ms all in. Three orders of magnitude inside the 30 s deadline, but it is one book. |
| **md/txt** (Q6) | **Not started** | It is the cheapest of the six and the least risky; it should still be answered before S2 is green-lit. |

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
6. Chapters split at the anchors the contents page names, a file the contents never names folded into the
   chapter before it, and paragraphs joined with one blank line (the shape `text.Normalise` keeps).

### The one measurement that decides the dependency

XHTML is not XML. It carries named entities, and `encoding/xml` refuses them:

    TestXMLEntityIsWhyNotEncodingXML
      encoding/xml: invalid character entity &nbsp; (no semicolon)

So the content documents need a tokenizer and `x/net/html` is the standard library's in all but address.
The package documents stay on `encoding/xml`, which is exactly what they are for.

### Four real books, and the four things they taught

*Moby-Dick* was the first live check. Three more came from Autumn's own library (a trade paperback, a
memoir and a self-published book), which is where the structure stopped being one book's opinion. All four
are **live checks, not committed**: the committed fixtures are hand-built epubs of a few hundred bytes.

| Book | zip | spine | text | chapters | read + offsets | spans slice |
|---|---|---|---|---|---|---|
| A System for Writing (Doto) | 5.0 MB | 22 | 250,752 B | **23** | 11 ms | 23/23 |
| A World of My Own (Knox-Johnston) | 8.5 MB | 23 | 528,526 B | **30** | 15 ms | 30/30 |
| Anxious People (Backman) | 2.8 MB | 85 | 551,448 B | **80** | 19 ms | 80/80 |
| Moby-Dick (Gutenberg) | 0.7 MB | 13 | 1,252,214 B | **147** | 36 ms | 147/147 |

Every span on every book slices back to exactly its normalised chapter, which is the one claim Q3 has to
make. The largest text is a third of the 4 MiB cap and the largest upload is a third of the 25 MiB cap.
The slowest book is 36 ms against a 30 s deadline.

The four things the books changed, each now pinned by a test:

**1. The NCX is not optional.** All four books carry one, and *A System for Writing* has no nav document at
all. Reading only the epub 3 nav left it with 21 chapters called "Chapter 1" to "Chapter 21", its contents
page unread. Reading the NCX gave its 13 real entries, 9 of which fired (`TestNCXSuppliesChapters`,
`TestNavWinsOverNCX`). An epub 2 book is not a rare bird; it was one book in four.

**2. One chapter boundary carries two ids, and the contents page names the second.** Gutenberg's epubmaker
writes:

```html
<p><a id="link2HCH0009"><!-- H2 anchor --></a></p>
<div style="height: 4em;"><br/><br/><br/><br/></div>
<h2 id="pgepubid00013">CHAPTER 9. The Sermon.</h2>
```

The contents page points at `pgepubid00013`. A walker that keeps the first id on the boundary keeps
`link2HCH0009`, which no contents entry names, and the match silently finds nothing: *Moby-Dick* came out
as 19 chapters instead of 147, with blocks of ten stuck together. All 145 anchors *are* in the body; they
are just not the first id at their boundary. Preferring the id the contents page quotes
(`TestAnchorBeatsTheFirstIDAtABoundary`) fixed it, and that one rule is all it took.

**3. A file the contents page never names, with no heading, is a split of the chapter before it.** Calibre
cuts books into `text/part0000_split_013.html`, gives every piece the same garbage `<title>`, and gives
the pieces no headings. Giving each one a chapter turned a 13-chapter book into 30 chapters called
"Chapter 1" to "Chapter 30". Folding such a file into the chapter before it (`TestSplitFilesContinue
TheChapterBefore`) gave 23 chapters, 7 of them folds.

**4. The publisher's `<title>` is often the only name a front-matter file has.** *Anxious People* names
its files "Cover", "Title Page", "Dedication" in `<title>` and nowhere else. Using it as the last resort
before "Chapter N" is right most of the time, so it is used with three refusals: the book's own title, a
filename with an underscore or a slash in it, and anything containing `.htm`, which is what Calibre leaves
behind. `sensibleTitle` is that rule.

Two more things worth writing down:

- **A contents page can be wrong in the source**, and the reader should repeat it rather than fix it.
  *A World of My Own*'s nav literally says `eCopyright` for the copyright page. The extractor reproduces
  it, which is correct: fixing another publisher's typo silently is how a reader stops trusting the app.
- **A trade book is normally one file per chapter.** *Anxious People* has 81 contents entries, none of them
  with an anchor, across 85 spine files, and 80 chapters is the right answer. So "chapters == spine items"
  is not the smell it looks like; what matters is whether the *anchors* matched when the contents page had
  any. That is what `Stats` records.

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
  (`charset.go`). The table is 32 characters and a hand-rolled loop, because `x/text` is a second module
  for one page of code.

---

## 2. Q3: the offsets survive normalisation

The construction is four lines in `chapter.go` and it is the whole answer:

```go
for each chapter:  n := Normalise(chapter.Text)     // final length, before any offset is counted
                   start := len(doc); doc += "\n\n" + n; span = {start, len(doc)}
```

**The join is a blank line, and that is load-bearing.** `Normalise` merges a line ending in a hyphen with
the line after it. Joined with a single newline and normalised *again*, the last word of one chapter would
absorb the first word of the next and every offset after it would move. A blank line is a paragraph
boundary to `Normalise`, so no later pass can glue two chapters together.

`TestHyphenAtChapterBoundaryIsNotMerged` pins that, and pins the corollary, which belongs on the record
before S2 starts:

> **The canonical text of a book is not `Normalise(the raw chapters joined)`.** It is the normalised
> chapters joined. Normalising the join is a different string with different offsets. `Assemble` is the
> only way to build it, and nobody may "simplify" it later.

What the tests prove, against the real `internal/text.Normalise` through a `replace`:

| Test | What it pins |
|---|---|
| `TestAssembleSlicesExactly` | every span slices back to exactly its normalised chapter, including a `exam-\nple` hyphen join and curly quotes; spans are separated by exactly one blank line |
| `TestHyphenAtChapterBoundaryIsNotMerged` | a chapter ending `inter-` and the next starting `national` stay two chapters, and the joined-raw alternative is refused |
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

| Bound | Value | Test |
|---|---|---|
| scheme | `http`, `https` only | `TestRefusedRequests` |
| credentials in the URL | refused, because they end up in a log and a referrer | `TestRefusedRequests` |
| body | 5 MiB, read through a limit reader | `TestBodyCap` |
| deadline | 10 s, on the context and the client | `TestDeadline` |
| redirects | 3, then `ErrTooManyRedirects` | `TestRedirectCap` |
| every hop | dials again, and therefore checks again | `TestDialCheckedPerHop` |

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
  one thing that makes the coordinate space: `text.Assemble` over `text.Normalise`. `Assemble` moves into
  `internal/text` beside `Normalise`, with the construction from this spike and its four tests, so the
  rule and the normaliser live in one package.
- **Bounds are constants in one file**, `internal/ingest/bounds.go`, quoted from the intake: upload
  25 MiB, text 4 MiB normalised, deadline 30 s, URL fetch 5 MiB / 10 s / 3 redirects, zip 2,000 entries /
  32 MiB per entry / 128 MiB total. A *normalised* text over 4 MiB is a `413` with the number in it.
- **Chapters, in order of what the source gives:** nav anchors then heading text (epub), the NCX when
  there is no nav, ATX level 1 and 2 headings (md), one chapter (text), the extractor's paragraphs (url).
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
  1. `internal/text`: move `Assemble` and its tests out of the spike. No behaviour change.
  2. `internal/ingest`: `Source`, `Doc`, the bounds, the errors, and pasted text end to end. `Ingest`
     with `Text` set only, wired to `POST /documents` behind the same `501` it answers now.
  3. epub: the guard, the package readers, the walker, the anchor-then-title split, and the fixture
     epubs from this spike as tests.
  4. md and txt: headings become chapters, fenced code and front matter dropped, no library.
  5. url: the fetch, then the extractor the Q2 comparison chooses. This is the one that changes
     `AGENTS.md`'s outbound-host sentence, so it lands with that change.

---

## 6. Still unanswered, in the order to ask them

1. **Q2, the URL extractor comparison.** Ten real articles of different shapes, at least two candidates
   or one against a hand-rolled `x/net/html` pass. This is the largest remaining unknown and the one with
   the most third-party risk, because every Go readability port is a fork of a fork. Ask it before S2 is
   green-lit, not during.
2. **Q6, markdown and plain text.** Which structure becomes chapters, what is dropped. An hour.
3. **Q5, speed on more books.** One book measured at 43 ms, which is not a distribution. A second
   oversized case: a Gutenberg book at the 4 MiB text cap, and one *bad* book, an epub with 300 files.
4. **Q7, OmniParser's fixtures.** Not looked for tonight. The plan wants them as goldens.
5. **Q8, the outbound-host sentence in `AGENTS.md`.** It currently says the only outbound hosts are the
   voice box and `openrouter.ai`, and a URL fetch contradicts it. `AGENTS.md` was **not** edited. The
   sentence to accept:
   > **Audio is never sent to a provider that is not in the config.** The only outbound hosts are the
   > voice box on the tailnet and `openrouter.ai`, both documented in the homelab service doc, plus, only
   > when she asks for it, the one URL she pasted, fetched under the SSRF bounds in `docs/API.md`.
6. **Q9, PDF.** One paragraph, still owed: pure-Go PDF text extraction is a font-metric and text-layout
   problem, not a parsing one, and nothing in the intake needs it before S3.
7. **Epub 2's NCX**, and **epub 3 fixed-layout** (a comic is a page of images; there is no text to
   narrate). Both are one-paragraph decisions for S2's design.

---

## 7. What this note does not do

- No product code changed: `internal/` and the root `go.mod` are untouched, and `make check` does not see
  this module.
- No decision is appended to `PLAN.md`. This is a spike answering a question; S2's design is where the
  decisions land, and that waits for Autumn's go-ahead.
- `AGENTS.md` is not edited, per Q8.
- The live check on *Moby-Dick* is not committed: it reads a file from `/tmp` and reports numbers. The
  committed fixtures are hand-built epubs of a few hundred bytes, per `docs/TESTING.md`.
