# The API

`/api/v1` is the only surface, and the player is its first client (D11). This is the contract: what a caller
sends, what it gets, and the few places it differs from the sketch in `PLAN.md` (D25). The code is
`internal/serve/api.go`; the tests in `internal/serve/api_test.go` are the executable version.

## 1. Rules for every endpoint

- **Identity.** Everything except `/healthz` needs `Tailscale-User-Login`, which `tailscale serve` sets. Without
  it the answer is `401` and nothing else happens. There is no bearer-token door yet; it arrives with the first
  service consumer (S6).
- **JSON in, JSON out**, `Cache-Control: no-store`, errors as `{"error": "..."}`. An error says what happened
  and what to do about it, never the internals: a `500` says only that the log has the detail.
- **Strict bodies.** An unknown field is a `400`, so a typo fails loudly instead of being ignored. Bodies are
  64 KiB, except `POST /documents`, which is 8 MiB because it is the one request that is a book.
- **Offsets are UTF-8 byte offsets into the document's `text`.** That is the one coordinate space the system
  has. JavaScript indexes strings in UTF-16 code units, so a client converts once per document (encode the
  text, build a byte-to-index table) and not once per word.
- **Unknown paths under `/api/` answer in JSON**: `404`, or `405` with `Allow` for a real path and the wrong
  method.

## 2. Documents

| | |
|---|---|
| `POST /api/v1/documents` | Three shapes. **JSON** `{"text": "...", "title": "..."}`, or `{"url": ...}`, which fetches that one page and reads its prose (see below). **A file**, as the raw request body with `?name=<filename>`, which is how an epub, a markdown file or a text file arrives: the name tells the box what it was given, because browsers send `application/octet-stream` for an epub as often as the right type. `.epub` gets its chapters from the book's own contents, `.md` from its level 1 and 2 headings, and `.txt` is one chapter. `201` with the document, or `200` with the existing one if the text, once normalised, is already saved. |
| `GET /api/v1/documents` | `?limit=1..100` (50) `&cursor=`. `{"documents": [...], "next_cursor": "..." or null}`, newest first. A cursor is opaque. Each row has `id`, `title`, `source`, `word_count`, `chapters`, `chunks`, `narrated`, `duration_ms` and `progress`. `narrated` counts the chunks that need nothing more in the document's own voice (recorded, or with nothing to say), so `narrated == chunks` is a finished recording; `duration_ms` is the recorded length so far, or null before any; `progress` is as in the document, or null. |
| `GET /api/v1/documents/{id}` | The document: `id`, `title`, `word_count`, `chunks`, `chapters` (`idx`, `title`, `level`, `start`, `end`), `progress` (`chunk`, `chapter`, `word`, `updated_at`, or null), `model`, `voice` (see below) and `text`. |
| `DELETE /api/v1/documents/{id}` | Without `?confirm=1` it changes nothing and answers `409` with `would_remove` (`chunks`, `words`, `text_bytes`). With it, `204`. Recordings are never removed. |

The id is the first 16 hex characters of the SHA-256 of the normalised text, so the same text is the same
document wherever it is saved. `internal/ingest` reads the source into chapters and `text.Assemble` builds the
one string from them, so a document with chapters has one span per chapter and every offset points into that
string. A text with no letter or digit in it is `400` ("nothing to read"), one over 4 MiB once normalised is `413`.
An upload over 25 MiB is `413`, an archive that decompresses past its bounds is `413`, a file that is not a
readable book or that carries an entry name which would leave the archive is `400`, and a source this box
cannot read yet is `501`.

A **link** is fetched once, at the moment she asks for it, and becomes one chapter: a page hands us paragraphs,
not chapters, and inventing chapter boundaries would put offsets in the database that nothing can vouch for.
Its title is the page's social-card title, then its first `h1`, then `<title>`, then the address. The fetch is
bounded and guarded (`internal/ingest/fetch.go`): `http` and `https` only, no credentials in the URL, 5 MiB of
body, 10 s, three redirects, and every connection checked at dial time so it reaches nothing but a public
address. Loopback, private ranges, link-local (including the metadata endpoints), multicast and the tailnet
(`100.64.0.0/10`, `fc00::/7`) are refused, and a zoned address such as `[::1%25lo]` is refused outright. The
statuses: `400` for a link this box will not fetch or an address it will not reach, `400` for a page with no
text in it, `400` for a site that answered with an error, `413` past 5 MiB, `502` when the site did not answer,
`504` when it took longer than 10 s. The page is decoded by its own declared charset before extraction, because
a page read in the wrong encoding looks exactly like an extractor that failed.

A document's **voice** is the one its most recent narration asked for, whatever became of that job, because asking
for a voice is choosing it (D30); a document nobody has narrated has the default. `GET /documents/{id}` reports it
as `model` and `voice`, the list counts `narrated` and `duration_ms` in it, and `GET .../timeline` with no `model`
or `voice` answers in it. Naming either asks for exactly that, which is how a player looks at a voice it has only
just started.

## 3. Narration

`POST /api/v1/documents/{id}/narrate` takes `{"voice": "af_heart", "model": "kokoro-82m", "chapter": 0}`, every
field optional (no body at all means the defaults, and no `chapter` means the whole document). It answers
`202` with `{"job": {...}, "created": true}` for a new job and `200` with the existing one if the same request
is already waiting or running. A request for something already in the vault still returns a job; it finishes at
once and spends nothing.

It is `400` for a model no entry in the chain serves, a voice or model name with characters it cannot have, or
a chapter that does not exist; `404` for a document that does not.

`GET /api/v1/jobs/{id}`:

```json
{"id": "...", "document": "...", "state": "queued|running|done|failed", "model": "kokoro-82m",
 "voice": "af_heart", "chapter": null, "attempts": 1, "done": 3, "total": 3, "last_error": "",
 "created_at": "...", "finished_at": null, "retry_at": null}
```

`queued` with a `retry_at` and a `last_error` means the voice boxes could not be reached and the job will try
again then (growing waits, eight attempts). `failed` is final and `last_error` says why: a voice the box does
not have, or the eighth failed attempt. `done` and `total` count speakable sentences, and a sentence that
repeats counts once for each place it appears, so a finished job always reads `done` of `total`. A line of
asterisks has nothing to say and is not counted.

`GET /api/v1/documents/{id}/narration` says how far each chapter is recorded in the document's voice, for a
contents list: `{"model", "voice", "chapters": [{"idx", "chunks", "narrated", "duration_ms"}]}`. It is separate
from the document because it hashes every sentence, and opening a book should not pay for that. `narrated ==
chunks` is a finished chapter. `progress.chapter` is the chapter the saved sentence is in, so a client opens the
right one without knowing where each chapter's sentences begin; `PUT .../progress` answers with it too.

## 4. The timeline and the audio

`GET /api/v1/documents/{id}/timeline?chapter=0&model=&voice=`:

```json
{"chapter": {"idx": 0, "title": "...", "level": 1, "start": 0, "end": 70},
 "model": "kokoro-82m", "voice": "af_heart", "chunks": 3, "narrated": 3, "ready": true,
 "duration_ms": 2600, "audio": "/audio/assembly/<hash>", "audio_bytes": 71,
 "words": [[0, 3, 0, 200, 0, 0], [4, 8, 200, 400, 0, 1]]}
```

Each word is `[start, end, start_ms, end_ms, chunk, index]`: byte offsets into the document text, milliseconds
into the chapter audio, and the sentence number and the word's place in it, which is what `progress` takes.
Arrays rather than objects, because a long chapter has tens of thousands of words and repeated field names
would be most of the bytes.

**The timeline covers the narrated start of the chapter.** `narrated` of `chunks` sentences are ready, counting
from the first, and `audio` is exactly those; `audio` is null when none are. Audio with a hole in it would put
the highlight on the wrong word from there on, so the player starts on what exists and asks again as the job
advances. `ready` is `narrated == chunks`.

`/audio/assembly/{hash}` and `/audio/segment/{id}` serve the file with ranges (`206`, `Accept-Ranges: bytes`),
so a seek is a byte offset. The name is a content hash, so the file behind a URL never changes and the
response is `private, immutable`. The newest three files per chapter are kept, because a chapter that is
still being narrated gets a new one each time it grows.

A `503` from the timeline means a recording's file is missing from this box's disk. That is a cache miss, not
corruption, and the answer is the vault (S5), never a second synthesis.

## 5. Progress

`PUT /api/v1/documents/{id}/progress` takes `{"chunk": 2, "word": 5}`, both from 0, and answers `200` with
what was stored. It is `404` for a sentence the document does not have. The latest write wins, and the same
value comes back in `GET /documents/{id}` on any device.

## 5a. Appearance

How the reading pane looks, kept on the server so it follows her across devices (D29). A look is always all four
fields: `{"pill": "amber", "typeface": "atkinson", "text_size": 20, "line_height": 1.7}`. `pill` is one of
`amber`, `coral`, `rose`, `violet`, `sky`, `teal`, `green`, `chalk`; `typeface` one of `atkinson`, `lexend`,
`serif`; `text_size` 16 to 32 (px); `line_height` 1.3 to 2.2. Anything else is `400` with what is allowed.

| | |
|---|---|
| `GET /api/v1/appearance` | `{"appearance": {...}}`: the library's look, the default above until one is saved. |
| `PUT /api/v1/appearance` | A full look. `200` with it. |
| `GET /api/v1/documents/{id}/appearance` | `{"appearance": {...}, "own": true/false}`: what that document shows. `own` is whether it has a look of its own or follows the library's. |
| `PUT /api/v1/documents/{id}/appearance` | A full look for this document only. Answers as the `GET` does. |
| `DELETE /api/v1/documents/{id}/appearance` | The document follows the library again. Answers as the `GET` does. |

Deleting a document deletes its own look.

## 6. The catalogue

`GET /api/v1/voices`:

```json
{"models": [{"id": "kokoro-82m", "timings": "word", "cost_per_audio_hour_usd": 0,
             "default_voice": "af_heart", "voices": ["af_heart", "am_adam"],
             "entries": [{"name": "host:8880", "failures": 0, "open_until": null, "last_error": ""}]}]}
```

`voices` is what the first reachable box has cached. If none can say, `voices` is empty and `voices_error`
says why; the answer is still `200`, so a player can offer the default voice and explain the rest. `entries`
is the chain in order with each breaker's state: `open_until` set means that box is being skipped until then.

`GET /api/v1/segments/{id}` is the recording's spec, size, duration and play count.
