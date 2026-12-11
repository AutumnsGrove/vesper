# Vesper

**A book that reads to you, and shows you where it is.**

Vesper turns any medium into clean text, narrates it in a voice you chose, and moves a highlight over
each word as the audio plays. You read and listen at the same time, which is the thing that makes
reading possible on a bad attention day.

**Status:** stage 1, a way in, is built: CI publishes a multi-arch image, the box pulls it by digest and
serves it behind `tailscale serve`. S1, the player, is the work in hand: paste text, narrate through two
voice boxes, and read along with the highlight is all live on the box, and the layouts for the iPad and
the laptop are next. S2, ingest, has not started. The plan is still the source of truth for **what** and
**why**.
**Repo:** [github.com/AutumnsGrove/vesper](https://github.com/AutumnsGrove/vesper), public, MIT
**Port:** 8900, reserved 2026-12-07. Loopback only; `tailscale serve` is the only way in.
**Box doc:** [homelab/docs/vesper.md](https://github.com/AutumnsGrove/homelab/blob/main/docs/vesper.md)

---

## Why this exists

ElevenReader was, for a while, the best reading tool I had ever used. It took an article, a PDF or an
ePub, stripped it to clean text, read it aloud in a voice that did not sound like a machine, and
highlighted each word as it went. That combination — seeing the words and hearing them at the same
time — is not a convenience. With ADHD it is the difference between a book being readable and not. My
eyes can track the highlight, my ears carry the rhythm, and the two together hold attention that
neither holds alone.

Then the walls went up. Features moved behind a plan, hours got counted, and the thing that had felt
like a reading companion became a meter.

This is not a clone of that app, and it is not a subscription being dodged. It is the specific
mechanism that worked, rebuilt so it cannot be taken away: the parser is mine, the queue is mine, the
audio is on my own disk, and the voice engine can be a $6 container on a Mac next to me or a paid API
when I want a better voice for one chapter.

## Intake

Copied from `homelab/docs/project-start.md` §4, every line answered.

- **Name:** Vesper. *Vesper* is evening, and the evening office that is read aloud.
- **One sentence:** For Autumn, it turns anything she is reading into clean text, narrates it, and
  highlights each word in sync so she can read and listen at once.
- **Homelab doc:** `homelab/docs/vesper.md`
- **Port:** 8900 (verified unallocated in the port map 2026-12-07; **still to be verified free on the
  box at install** — ochre took 8898 and Polaris holds 8899)
- **Backend:** Go. One static binary, `CGO_ENABLED=0`, the SvelteKit build embedded with `go:embed`.
- **Frontend:** SvelteKit, Svelte 5 runes, `adapter-static`, TypeScript strict. Phone first, and it
  has to be genuinely good on iPad and laptop too. Same pane, three widths.
- **Data:** the **text**, the **reading position** and the **audio** are all irreplaceable now. Text,
  chapter boundaries, resume positions, bookmarks and notes, plus every rendered segment of audio in
  the vault. Nothing that cost money or a slow Mac-minutes to produce is ever treated as scratch.
- **Backup:** its own R2 bucket, `vesper-backups` (does not exist yet). Nightly: SQLite snapshot, the
  document text, and **every segment of audio**, because the vault is the point. 30 days of document
  versions, audio kept indefinitely, restore drilled before it counts.
- **Exposure:** loopback + `tailscale serve`. No exception.
- **Identity lock:** enforce `Tailscale-User-Login` for the player. Service consumers use a bearer
  token instead, one per consumer, so Harbor can ask for audio without pretending to be a browser.
- **Outbound calls:** `openrouter.ai` (optional, text-to-speech), the local voice box on the tailnet
  (optional), R2 for the vault, nothing else. No telemetry, no font CDN, no analytics.
- **Secrets:** `VESPER_OPENROUTER_KEY`, `VESPER_TTS_URL`, `VESPER_TTS_KEY`, `VESPER_TOKEN_<CONSUMER>`,
  the R2 credentials. In `~/Vesper/.env`, mode `0600`. `doctor` reports present/empty/missing and
  never a value.
- **Models:** speech models only, via an OpenAI-compatible `/v1/audio/speech`. No LLM in the reading
  path, and no agent runtime in it either: see D12.
- **Irreversible actions:** deleting a document, purging a segment from the vault, clearing bookmarks.
  All confirmed, all reported with a byte count first. Nothing else in the UI destroys anything.
- **Limits (the first table of bounds):**

  | Bound | Value | Why |
  |---|---|---|
  | Upload size | 25 MiB | a large ePub, not a video |
  | Document text | 4 MiB normalised | about 700k words, beyond any single book |
  | Synthesis chunk | 900 characters | inside every provider's request limit with room |
  | Chapter audio | 4 hours | an absurd chapter is a bug, not a book |
  | Synthesis deadline | 90 s per chunk | long enough for a slow voice box, short enough to fail |
  | Concurrent jobs | 2 | a phone reading while the laptop queues |
  | Ingest deadline | 30 s per document | a URL that takes longer is being fought |
  | URL fetch | 5 MiB, 10 s, 3 redirects | SSRF-bounded |
  | API request body | 64 KiB | text is submitted by reference or as a document, not inline forever |
  | API page size | 100 documents | no unbounded list |
  | Local audio cache | 8 GiB, LRU by last played | the vault is R2, the disk is a working set |
  | Cold fetch | 20 s per chapter from R2 | a box on a slow connection, but bounded |

- **Mockups:** `mockups/` is the UI spec, and the player UI is built to match it (D26). Frames: reading
  (phone, iPad, laptop), the highlight itself at three widths, focus mode, voice picker, appearance,
  library (phone, laptop), add-a-thing sheet, resume prompt.
- **Meridian:** every day section. Vital: **build stamp**. Actions: start, stop, restart, update.
- **Post-boot check:** `check_docker_health` + `check_http http://localhost:8900/healthz`.
- **Cloudflare Worker:** no.
- **Licence:** MIT.

---

## What it is not

- Not a multi-user service. One person, one library, no accounts, no sharing.
- Not an audiobook store or a catalogue. No catalogue, no recommendations, no discovery.
- Not a reader that reflows PDFs faithfully. It extracts the prose and drops the layout, because the
  layout is not what gets narrated.
- Not dependent on one vendor. If a provider vanishes, the next one is a catalogue row.
- Not a model playground. No prompt box in the reading path.

---

## The shape

One process on the potato. It parses, chunks, queues, stores and serves. Synthesis happens either
inside that process (local `piper`), or over the network (a voice box on the tailnet, or an API).

```
                 ┌──────────────────────────────────────────┐
  epub ──────►   │  ingest      →  Doc{text, chapters}      │
  url  ──────►   │  normalise   →  one canonical string     │
  md   ──────►   │  chunk       →  sentence-sized units     │
  paste ─────►   └──────────────────┬───────────────────────┘
                                    │  insert jobs
                 ┌──────────────────▼───────────────────────┐
                 │  synth queue (2 in flight, resumable)    │
                 │   voice chain: local → api → fallback    │
                 └──────────────────┬───────────────────────┘
                                    │  audio + timings
                 ┌──────────────────▼───────────────────────┐
                 │  assemble: chapter MP3 (frame concat)    │
                 │            + timeline sidecar            │
                 └──────────────────┬───────────────────────┘
                                    │
                 ┌──────────────────▼───────────────────────┐
                 │  SQLite: docs, chunks, timelines,        │
                 │          positions, bookmarks            │
                 └──────────────────┬───────────────────────┘
                                    │  HTTP + audio range
                 ┌──────────────────▼───────────────────────┐
                 │  SvelteKit player                        │
                 │   audio.currentTime → binary search      │
                 │   → the word span under the cursor       │
                 └──────────────────────────────────────────┘
```

---

## The canonical text model

This is the one decision everything else hangs off, and it comes from OmniParser: **there is exactly
one normalised text string per document, and every position in the whole system is an offset into
it.**

```go
type Doc struct {
    Title    string
    Text     string     // normalised, the single source of truth
    Chapters []Chapter
}

type Chapter struct {
    Title string
    Level int      // 1 = chapter, 2 = section
    Start int      // byte offset into Doc.Text, inclusive
    End   int      // byte offset, exclusive
}
```

Chapter ranges index `Text`. Chunks index `Text`. Alignments index chunk text. Resume positions are a
chunk id plus a word index, which resolves back to `Text`. Bookmarks are the same. There is no second
representation and no coordinate conversion anywhere in the codebase.

**Normalisation is where the real work is**, and it is two layers, because only one of them can see
structure:

- **ingest**, which holds the document: strip site chrome, nav lists, "subscribe to continue", cookie
  walls and related-article blocks; strip page-number runs, running heads, footnote markers and TOC link
  dumps; drop blocks that are all reference markers or all punctuation.
- **`internal/text`**, which holds only a string: line endings, every kind of space, hyphenation across
  a line break (`exam-\nple` → `example`) and one blank line per paragraph in `Normalise`; then the
  spoken sidecar in `Speak`, where quotation marks, dashes, ellipses, ligatures and the measured
  abbreviations are handled.

Display keeps what the voice drops. Smart quotes, dashes and ligatures stay in the canonical string,
because that is what gets shown; `Speak` derives what the engine hears and maps every byte back. The rule
is unchanged: if it would not be read aloud by a person who knows how books work, it does not survive
normalisation.

---

## Voices

One driver interface, two implementations. Timestamp capability is **catalogue data**, not a branch.

The default voice is `af_heart`, the only voice the model grades **A**, and the one X1 was rendered and
judged in by ear (D16). A voice is part of a segment's spec, so a change of voice renders new segments
rather than replacing old ones.

**Measured throughput**, on the Air, one request at a time, all offsets exact at every size:

| Input | Audio produced | Time | RTF |
|---|---|---|---|
| 1,000 characters | 54 s | 11 s | 0.201 |
| 4,100 characters | 3 min 46 s | 43 s | 0.190 |
| 8,200 characters | 7 min 30 s | 89 s | 0.196 |
| 16,400 characters | 15 min 0 s | 3 min 23 s | 0.225 |

That is about 0.29 s of audio per word, so a 100k-word novel is roughly eight hours of audio and about
**1.6 hours of synthesis**. Rendering is cheap but not free, which is exactly why D9 keeps the audio and
D10 refuses to re-render a whole chapter for one word.

```go
type Driver interface {
    Name() string
    Speak(ctx context.Context, req Request) (Result, error)
}

type Result struct {
    Audio   []byte     // mp3
    Timing  *Timing    // nil when the provider does not give one
    Engine  string     // recorded per chunk, see below
    Model   string
    Voice   string
}
```

| Driver | What it talks to | Cost | Timings |
|---|---|---|---|
| `openai-speech` | any OpenAI-compatible `/v1/audio/speech` | whatever that endpoint charges | from catalogue |
| `piper` | a local exec on the potato | $0 | none, derived |

The `openai-speech` driver pointed at different base URLs is three different voice boxes:

| Target | Model | Per audio-hour | Timings |
|---|---|---|---|
| Voice box on the MacBook Air (ours) | `kokoro-82m` | **$0** | word, native |
| Voice box on the mini (ours) | `kokoro-82m` | **$0** | word, native |
| OpenRouter | `hexgrad/kokoro-82m` | ~$0.054 | word |
| OpenRouter | `bytedance-seed/seed-tts-3-0` | ~$1.14 | word |
| OpenRouter | `elevenlabs/eleven-v4` | ~$4.56 | word + character |
| potato, local | `piper` | $0 | none |

(At roughly 57,000 characters per audio-hour. The OpenRouter figure is measured, not estimated: a
3.6 s sentence billed $0.00005346 on `tokens_prompt`, so the price follows characters rather than
audio seconds. OpenRouter needs `timestamp_granularities: ["word"]` on the request or it returns
bare audio and no timings. Its output is VBR, which D5 cannot concatenate; see the known unknowns.)

**The chain.** An ordered list in config, tried in order, short-circuiting on the first healthy
answer:

```
1. MacBook Air voice box   (M2/16GB, Kokoro already installed, online most often)  $0
2. mini voice box          (M4/32GB, online far less often)                        $0
3. OpenRouter              (always there, costs a little)                          ~$0.06/hr
4. piper on the potato     (free, works with the internet down, worst voice)       $0
```

The two Macs are the same thing twice: Vesper's voice box on the tailnet (D14). They are separate rows
only because they come and go on different schedules, and the Air is the one that is usually awake. The
Air runs it as a launchd LaunchAgent at login and serves it tailnet-only at
`https://autumns-macbook-air-2.taild95077.ts.net:8880`, so the one dependency in the free path that
nothing supervised now starts itself (`voicebox/README.md`).

Each entry gets a health probe with a 500 ms deadline and a **circuit breaker**: three consecutive
failures skips that entry for five minutes, so a sleeping laptop costs one timeout, not one per
chunk. Every result records `engine`, `model` and `voice` on the chunk, because a book whose chapters
came from different engines is a real state and the UI should be able to say so out loud.

**Speed is never bought twice.** Audio is always synthesised at 1.0× and the player uses
`playbackRate`. Changing speed mid-chapter is free and instant, and the highlight timeline is scaled
by dividing `currentTime` by the rate.

---

## Aligning words to audio

Two paths, one output shape: a list of `(wordStart, wordEnd, tStart, tEnd)` in chunk text offsets.

**Native.** The provider returns `characters[]` with per-character start and end times
(ElevenLabs family), or word times directly (Kokoro, Seed-TTS, Fish). Group characters into
words on whitespace and punctuation. Nothing to invent.

**Derived.** The provider returns audio only. We synthesise the timeline instead:

1. Chunk at **sentence** granularity, not chapter granularity — that is the whole trick. Each job is
   a 3 to 8 second sentence, so its total duration is known exactly.
2. Split sentences over ~40 words at clause boundaries (comma, semicolon, colon) so no job is long.
3. Distribute the measured duration across words weighted by syllable count, plus a per-comma pause
   allowance.
4. Store the derived timeline with `derived: true`.

A 15% per-word error inside a five-second sentence is under a tenth of a second, which the eye cannot
see. Chapter-level proportional distribution would drift and is not used.

**This is deliberately the fallback, not the foundation.** Both of the engines that will actually be
used return native timings. The derived path exists so a timing-less model (Gemini TTS, an OpenAI
voice, a future local model) does not silently break read-along.

---

## Playback

- Audio is **one MP3 per chapter**, assembled by concatenating MP3 frames directly
  (`mp3_44100_128` preferred, CBR, frames are self-delimiting and valid when appended at a constant
  bitrate and sample rate). No ffmpeg in the image, no transcoding, no gapless stitching problems.
  The assembled chapter file is a **cache**, not an artefact: it is rebuilt from segments in
  milliseconds by pure byte concatenation, so it can be evicted and remade without cost.
- Ranges are served with `http.ServeContent` so seeking in a 40-minute chapter is instant.
- The timeline sidecar is fetched once per chapter and binary-searched on `currentTime`. Highlighting
  is a class toggle on a `<span data-w>`; no layout moves, so no reflow and no jank.
- Only the chapters within a window of the playhead are rendered. A 400k-word document never puts
  half a million spans in the DOM.
- Space is answered by the `<audio>` element, not by a custom Web Audio graph. It works with a locked
  phone screen, with headphones, with CarPlay, and with the OS media keys, all of which a raw Web Audio
  pipeline breaks.

---

## The player, at three widths

The highlight is the product. Everything else is in service of it.

| State | What it looks like |
|---|---|
| Already read | soft tint behind the words |
| Current sentence | a slightly brighter band |
| **Current word** | a solid pill, the only high-contrast thing on screen |
| Not yet read | full-contrast text, untinted |

At every width: **tap a word to seek to it**, focus mode dims everything but the current sentence,
font size and line height are adjustable, and the current line stays roughly 60% down the viewport so
your eye returns to the same place.

| Width | Layout |
|---|---|
| Phone (~390) | one column, large text, transport pinned in the thumb zone |
| iPad (~1024, either orientation) | wider measure, floating transport, the best place to actually read along |
| Laptop (≥1280) | table of contents rail, reading pane, transport and voice on the right, keyboard shortcuts |

Accessibility is part of done, not a pass at the end: 44 px targets, visible focus rings, reduced
motion respected (the auto-scroll becomes a jump), state never carried by colour alone, axe clean on
every state.

---

## Data

SQLite, `modernc.org/sqlite`, WAL, one writer, file mode `0600`, append-only positional migrations.

```sql
docs(id, title, source_kind, source_ref, text, text_hash, word_count, created_at)
chapters(id, doc_id, idx, title, level, start_off, end_off)
chunks(id, doc_id, chapter_id, idx, start_off, end_off, text, seg_id)
segments(id, text, text_hash, spec_json, audio_path, bytes, duration_ms,
         sample_rate, bitrate, timing_json, timing_kind, created_at,
         last_played_at, play_count)
assemblies(chapter_id, spec_set_hash, path, bytes, built_at)
positions(doc_id PK, chunk_id, word_idx, updated_at)
bookmarks(id, doc_id, chunk_id, word_idx, note, created_at)
jobs(id, doc_id, chunk_id, state, attempts, last_error, claimed_at)
```

- `segments.id` is `sha256(text + spec_json)` — content addressed. The same sentence, in the same
  voice, in two different books, is one row and one file.
- `chunks.seg_id` is null until that sentence has been narrated, which is exactly what the queue
  fills in.
- `assemblies` is a **derived cache** of the concatenated chapter MP3, keyed by the ordered set of
  segment ids. Cheap to lose, cheap to rebuild.
- Audio blobs live at `~/Vesper/data/audio/<hash[0:2]>/<hash>.mp3`. Hashed directories, no
  per-document folders, so a segment shared by two documents is not duplicated.

---

## The vault

Every segment of audio that has ever cost money or Mac-minutes is kept. This is the direct answer to a
soft rule that had it backwards (D8 said audio was disposable; D9 supersedes it): if a chapter came out
well, the thing worth keeping is not the text, it is the recording.

**What is kept, forever, without exception:** every `segments` row, its audio, and its timing. Nothing
is deleted automatically. There is no retention window on audio.

**What is disposable:** `assemblies`. A chapter MP3 is a byte concatenation of its segments and can be
rebuilt in tens of milliseconds, so it is a cache with an LRU cap, not a thing to protect.

**Where it lives.** R2 is the vault; the potato is a working set. That inversion is what keeps the
vault unbounded without the box's disk becoming the limit.

```
                 ┌────────────────────────────────────┐
  synthesis ───► │  segment (content addressed)       │
                 ├──────────────┬─────────────────────┤
                 ▼              ▼                     ▼
        local data/audio/   nightly rclone      assemblies/
        LRU working set     → R2 vault          LRU cache
        (8 GiB cap)         (authoritative)     (rebuildable)
```

- Nightly, and after every completed document, `rclone` syncs `data/audio/` to the bucket. Because
  paths are hashes, the sync is naturally incremental and deduplicating: an unchanged segment is a
  no-op, and an interrupted upload resumes.
- A segment missing locally is a **cache miss, not corruption**. The chapter request pulls it from R2
  (bounded at 20 s), writes it, and plays. The UI shows a spinner on a cold chapter and nothing on a
  warm one.
- Local eviction is by `last_played_at`, and never evicts the document currently open.

**What that costs.** At 128 kbps an audio-hour is about 57 MiB. R2 is $0.015 per GB-month with no egress fees.

| Vault size | Storage | Per month |
|---|---|---|
| 10 hours (one book) | 570 MiB | $0.01 |
| 50 hours | 2.8 GiB | $0.04 |
| 200 hours (about 20 books) | 11 GiB | $0.17 |

Keeping everything is genuinely cheap. That is why the answer is "keep everything" rather than a
retention policy.

**Restore.** A document needs its row, its text and its segment ids; the audio follows from those. The
drill: wipe `data/`, restore the SQLite snapshot, pull the segments back from R2, and confirm every
chapter assembles and every timeline still lines up. No re-synthesis, so no spend.

**Deleting.** Deleting a document is confirmed and removes the document, its chapters and its jobs.
Segment purge is a separate, explicit, confirmed action that first reports how many bytes it would
free and how many documents reference them. A segment referenced by another document is never
silently orphaned.

---

## The API, and the services it feeds

Vesper is a narration service that happens to ship a player. The player is the **first client of the
public API**, not a special case with a private path behind it: the SvelteKit app calls the same
`/api/v1/...` endpoints any other service would call. That is the whole reason the API can be trusted
with a stranger's consumer later (D11).

Harbor already does the hard part of this problem — it saves a link and extracts its text for search.
Readwise Reader sells exactly this combination (saved reading, narrated with a word cursor) at about
$20 a month. Here, Harbor already has the library and Vesper already has the player, and they are on
the same box.

```
POST   /api/v1/documents                 {text, title?} (a link arrives with S2)  → 201 new / 200 existing
GET    /api/v1/documents                 ?limit&cursor
GET    /api/v1/documents/{id}            doc, text, chapters, progress
DELETE /api/v1/documents/{id}            ?confirm=1 (without it: 409 and what would go)   keeps segments
POST   /api/v1/documents/{id}/narrate    {voice?, model?, chapter?}  → one job, 202 new / 200 already running
GET    /api/v1/documents/{id}/timeline   ?chapter&model&voice        words with start and end times, audio URL
PUT    /api/v1/documents/{id}/progress   {chunk, word}               resume sync
GET    /api/v1/jobs/{id}                 state, attempts, last_error, done of total
GET    /api/v1/voices                    the catalogue: models, capability, cost per hour, voices, entry health
GET    /api/v1/segments/{id}             spec, bytes, duration, play count
GET    /audio/assembly/{hash}            range-capable mp3, a chapter (or its narrated start)
GET    /audio/segment/{id}               range-capable mp3, one sentence
GET    /healthz                          status and version only
```

**Two doors, both explicit.**

| Caller | Credential | Why |
|---|---|---|
| The player, in a browser | `Tailscale-User-Login`, required | same identity lock as every other service here |
| Another service on the box | `Authorization: Bearer <token>` | Harbor should not have to forge a browser header |

Tokens are per consumer (`VESPER_TOKEN_HARBOR`), stored as a hash, revocable in one command, and
logged as the consumer name rather than the token. Loopback and tailnet only; `/healthz` stays exempt
from both doors so probes still work.

**Idempotency is the feature that makes this usable by a link saver.** `POST /documents` with text
that normalises to an existing `text_hash` returns the existing document with `200` rather than
creating a second one, and `narrate` with a spec that is already in the vault returns the existing
segments without spending anything. Saving the same article twice costs nothing and creates nothing.

**Consumers, in order.** Harbor is next, and the surface it uses is deliberately undecided: the
options are an API call plus its own small player, an iframe onto a Vesper `/embed/{id}` route that
hands it the full read-along player for one line of markup, or a link out. Polaris after that, and
whatever it wants is likely "narrate this search result", which is the same three endpoints. Until
then, nothing is wired and the player is the only consumer, which is the cheapest way to have a
contract that is actually exercised (D11).

---

## Slices

The house build order, with `X` in front of it on purpose: the sheet says the plumbing comes before
features, and the one thing that must not be discovered late is whether the read-along actually feels
right. So a one-day spike proves the feeling, then the plumbing lands, then the product slices.

| # | Stage | What it is | Status |
|---|---|---|---|
| X1 | Spike | Hit the Air's voice box and OpenRouter from Go, confirm the timestamp shapes, and get one paragraph highlighting against real audio in a throwaway page | done |
| 0 | Skeleton | `cmd/vesper`, `internal/`, `web/`, embed placeholder, Makefile, lint, CI, the five docs | done |
| 1 | A way in | compose, Dockerfile, `install.sh`, `/healthz` with two fields | done |
| 2 | Update handshake | watcher copied from Warbler, digest pin, snapshot, rollback, `result` on every update run | done |
| 3 | Data layer | schema, migrations, `snapshot` subcommand, `doctor` | done |
| 4 | Meridian | tile, control target, observed unit, two post-boot checks, `homelab/docs/vesper.md` | done |
| 5 | Backups | nightly R2, prune, restore drill | done |
| S1 | Player | paste text, pick a voice, synthesise through the chain, read along, tap a word to seek | backend done (`docs/API.md`); reading pane, transport, resume, add-text, the library list, the voice picker, appearance, chapters and focus mode done; next is the wide reader for the iPad and the laptop, then the library on a laptop with delete, bookmarks, the mini player and the settings screen |
| S2 | Ingest | txt, md, url, epub — Go, with OmniParser fixtures as goldens | txt, md and epub done; url lands as a hand-written `x/net/html` pass after measuring it against two readability ports (D34, `docs/spikes/2026-12-11-ingest-feasibility.md` §6); OmniParser's fixtures are still to collect |
| S3 | Library | add, list, resume across devices, bookmarks, delete | not started |
| S4 | Voice box | The voice box (built, `voicebox/`) deployed to the Air and the mini, catalogue editor, circuit breaker, re-narrate a chapter | both boxes deployed and in the chain (`VESPER_TTS_URL=<Air>,<mini>`); measurement and the wiring are in `docs/spikes/2026-12-11-mini-voicebox.md`; the catalogue editor, re-narrate a chapter and the failover drill are left |
| S5 | The vault | content-addressed segments, R2 as authority, cold fetch, nightly sync, restore drill, per-chapter rendition history | not started |
| S6 | A consumer | Harbor gets audio through the same v1 API. Surface deliberately undecided | not started |
| R | Release | `v1.0.0` on a green main, notes, digest | not started |
| P | Polish | runbook, papercuts, remove scratch installs | not started |

The player is S1, ahead of the house's product stage, because S1 *is* the reason for the project and
X1 de-risks it first. S1 builds against the `/api/v1` endpoints rather than beside them, which is what
makes D11 true from the first commit instead of from the first external consumer. The vault (S5) lands
before any consumer is wired (S6), because a service that hands out audio it might lose is worse than
no service at all.

Everything at 0 through 5 is unchanged from the standard.

---

## Decisions

Appended, never edited.

**D1 — OpenRouter as the speech provider, not ElevenLabs direct.** Settled 2026-12-07. ElevenLabs
direct is ~$10 per audio-hour at Pro. The identical model through OpenRouter is $4.56, and Kokoro
through OpenRouter is $0.06. It also means one key and one base URL for every model, and the same
client works against a free local server. Autumn does not want an ElevenLabs account at all.

**D2 — One OpenAI-compatible driver, not a driver per vendor.** Settled 2026-12-07. OpenRouter,
Kokoro-FastAPI, `openedai-speech`, and OpenAI itself all speak `/v1/audio/speech`. A vendor gets a
catalogue row; it does not get a code path.

**D3 — Timestamp capability is data, not logic.** Settled 2026-12-07. A model's timings come from a
catalogue table (`word` / `char` / `none`). The pipeline branches on the capability, never on a model
name.

**D4 — Chunk at sentence granularity.** Settled 2026-12-07. It is what makes derived timings accurate
enough to be invisible, it bounds the cost of a retry, and it gives resume granularity for free.

**D5 — Chapter MP3 by frame concatenation, no ffmpeg.** Settled 2026-12-07. The image stays
distroless and small, and single-file playback is gapless with instant seeking.

**D6 — Speed via `playbackRate`, never a re-synthesis.** Settled 2026-12-07. Changing speed must not
cost money or a queue wait.

**D7 — Derived timings are the fallback.** Settled 2026-12-07. Both real engines give native timings;
the derived path exists so a timing-less model does not break the product.

**D8 — Audio is not backed up.** Settled 2026-12-07. It is reproducible from text plus voice plus
model, and it is the largest thing on the box. Text, positions and bookmarks are backed up nightly.

**D9 — Audio is a vault. Supersedes D8.** Settled 2026-12-08. D8 reasoned from "the audio is the
biggest thing on the box", which was true and was the wrong thing to optimise. A rendition that came
out well is the expensive part: it cost credits or Mac-minutes, and it is the thing worth going back
to. Rendering is not free and is not guaranteed to be repeatable, so the recording is treated as
irreplaceable and backed up nightly alongside the text. Storage at 128 kbps is about $0.04 a month for
fifty hours, which is not a reason to throw away a good recording. Nothing is deleted automatically.

**D10 — Segments are the vault unit; chapter MP3s are a derived cache.** Settled 2026-12-08. A segment
is one sentence's audio, content-addressed by `sha256(text + spec)`. That gives three things at once:
deduplication across documents, a re-render that only re-synthesises the sentences that actually
changed, and a chapter file that can be thrown away and rebuilt by byte concatenation in milliseconds.
Storing per-chapter recordings instead would make a one-word fix cost a whole chapter.

**D11 — The REST API is the only surface, and the player is its first client.** Settled 2026-12-08.
The SvelteKit app consumes the same `/api/v1` endpoints an external consumer would, so the contract is
exercised on a phone every day rather than being a guess that only gets tested when Harbor arrives. No
private internal path, no second implementation.

**D12 — No agent runtime in the narration path.** Settled 2026-12-08. Nova is a good harness and
Sepia correctly embeds it for a conversational turn, but narration is the opposite shape of problem:
the steps are known, fixed and cheap, and nothing needs deciding. An agent loop would add
nondeterminism (which breaks content-addressed dedupe), planning tokens (which would cost more than
the audio), and round-trip latency between every sentence. Where an agent genuinely fits is **cleanup
assist**: a page the normaliser cannot crack, or an ePub with no chapter structure, where a bounded
model pass runs once per document and its result is stored as the document text. Optional, cached,
never in the reading path, and not in v1.

**D13 — Prefer 128 kbps CBR, and record what was actually produced.** Settled 2026-12-08. The vault is
permanent, so the audio has to hold up on decent headphones. Ask the engine for `mp3_44100_128`, but
store the real sample rate, bitrate and channel count rather than assuming, because a local Kokoro box
may not offer a choice. Formats are never mixed inside one chapter (D5 depends on it).

**D14 — The voice box is a service we own, not the Kokoro-FastAPI container.** Settled 2026-12-08,
from the probe in `docs/spikes/2026-12-08-kokoro-probe.md`. Kokoro's own duration predictor emits
per-token start and end times, which is the product's main feature, and Kokoro-FastAPI only exposes
those words on `POST /dev/captioned_speech`, a debug endpoint with undocumented fields. Its documented
surface gives chunk-level timing, and the container is CPU-only on arm64 while the Air's Metal path
runs at RTF 0.20. So `voicebox/` is a small FastAPI service over the `kokoro` package: the OpenAI shape
on `/v1/audio/speech` for any client, and the same audio plus native word timings on
`/v1/audio/speech/timed` for us. It stays a separate process on a separate machine, so the potato is
still one Go binary. The cost is that we maintain it. The benefit is that the timings are ours, on a
documented path, instead of on a `/dev` endpoint. `openai-speech` still sees it as one base URL, which
is what keeps D2 true.

**D15 — OpenRouter renders at chapter granularity, never per segment.** Settled 2026-12-08, from X1.
OpenRouter's kokoro does return word timings, but its MP3 is VBR with a Xing frame: 142 frames across
13 bitrates from 8 to 160 kbps on the sentence measured, against our box's 151 frames at a single 128.
There is no bitrate parameter, so a segment from that path cannot be appended frame-wise, and D5 is
what makes chapter assembly cheap. Rather than add an encoder back into the pipeline or write frames
that only mostly work, the fallback asks for a whole chapter in one request and stores it whole. D5 is
never asked to hold on that path. The price is that a chapter rendered through OpenRouter has no
per-sentence segments, so a one-word fix re-renders the chapter, and a retry re-charges it. That is
acceptable because this path only happens when both Macs are asleep, it returns native word timings
anyway, and it costs about $0.054 per audio-hour. Everything the local box renders stays
sentence-granular and deduplicated.

Two ceilings on that path, both measured: Kokoro through OpenRouter has a context of roughly 4.1k
tokens, about three thousand words, so a long chapter does not fit in one request; and the response is
VBR, so two parts of one chapter cannot be appended either. A chapter that overflows therefore has to
be stored as shipped parts the player walks through, not as one file. The local box has no such limit:
it splits internally, and a 1,224-word chapter came back with every offset exact and a timeline ending
0.3 s before the audio did, at RTF 0.198.

**D16 — The default voice is `af_heart`.** Settled 2026-12-08. It is the only voice Kokoro grades **A**
(`af_bella` is A−, and the model has no A+), it was already cached on the Air, and it is the voice the
X1 paragraph was rendered in and judged good by ear. The voice is part of a segment's spec, so changing
it later renders new segments rather than replacing old ones; pinning it now avoids a vault split
between two voices nothing distinguishes.

**D17 — Kokoro narrates everything; OpenRouter is a fallback and nothing else.** Settled 2026-12-08,
from the shootout in `docs/spikes/2026-12-08-voice-shootout.md`. Thirteen other models were rendered
through OpenRouter and only six returned word timings at all: Kokoro, the three ElevenLabs, and two
Fish. The other eight (Seed, MiniMax, Orpheus, Deepgram, Voxtral, Qwen3-TTS, MAI Voice) fail the
request outright with `404 No endpoints found that support timestamp_granularities word`, which
rules them out before price is even mentioned. Of the six that qualify, Kokoro is $0.054 an
audio-hour against Fish's $0.55 to $1.42 and ElevenLabs' far more, it runs on hardware we own with
no router in the path, and it won by ear against drama-3. So the catalogue keeps one row per Mac
that matters, and OpenRouter stays for the case where both Macs are asleep. This is not a limit on
the driver: the interface still takes any OpenAI-shaped provider, and a better model later becomes
a catalogue row. It is a statement about what v1 actually uses.

**D18 — Direction is a sidecar, never text.** Settled 2026-12-08. An optional pass may add delivery
direction so narration is not uniform, and drama-3 showed both channels working: its `instructions`
field changes the performance without touching the text, and inline `[laughing]` / `[whispering]`
are performed and stripped from the word list. Parentheses, angle brackets and `laughing:` are read
aloud instead, and `[emphasis]` did nothing audible. The rule that follows: the canonical text is
never edited to carry direction, because a tag changes both `sha256(text + spec)` and every
character offset in the document. Direction lives beside the text as a per-sentence annotation that
a capable driver may use and an incapable one may ignore, exactly like the timings capability. Not
built, and not in v1.

**D19 — The container shares the host's network, and the install pins a digest.** Settled 2026-12-09,
with stage 1. The process refuses to bind anything but loopback, and that refusal is in code rather than
in an install document, so a published port is not available: mapping one would mean the process binding
`0.0.0.0` inside the container, which is the exact shape of the accident the check exists to prevent. The
compose file therefore runs with `network_mode: host`, the listener stays on the host's loopback, and
`tailscale serve` is still the only way in. The image is distroless, so there is no shell and no `curl` to
probe with: the health check is `vesper healthcheck`, a subcommand that asks `/healthz` and exits
non-zero when nothing answers, which also means the check cannot drift from the endpoint. And the
installer pins what it actually pulled, writing the digest into `VESPER_IMAGE` in `.env`, so a first
start is reproducible and stage 2's watcher has one line to rewrite rather than a policy to invent. CI
builds for both architectures and the box still never compiles.

**D20 — The watcher is Warbler's, with the snapshot guarded and the busy wait dropped.** Settled
2026-12-09, with stage 2. The script is a copy rather than a fresh design because the risky part of an
update is the order of the steps, and that order has already been drilled once on this box. Three things
change. The snapshot only happens when there is a database file to snapshot, because stage 2 lands before
the data layer exists: the guard is the file, not the version of the binary, so the same script is
correct on both sides of stage 3 and a snapshot that fails while both are present still stops the update
before anything has changed. The busy wait is gone: Warbler waits for an upload, and Vesper has no
uploads, keeps its text in the database, and addresses audio by its text (D10), so an interrupted queue
run costs a re-synthesis that is already paid for. The one real cost of a badly timed restart is a
chapter rendered through a paid provider (D15), so the operator chooses the moment until the queue gives
the watcher something to wait on. And the app-side half of the handshake is deliberately not built here:
the watcher installs, runs, rolls back and writes its result, while the Settings screen and the endpoints
that write `check` and `requested` arrive with the API in S1, the same slice that first has a request to
make. Nothing about the app's inability to touch Docker changes in between.

**D21 — Migrations run at start, and `doctor` only ever reports.** Settled 2026-12-09, with stage 3. The schema
is applied when the server opens the database, before the listener, so no request is answered against half a
schema and an update that brings migrations has applied them by the time the health check answers. `doctor` is
the opposite kind of thing: it opens the database read-only, never migrates, never repairs and makes no network
calls, so inspecting an installation cannot be the act that changes it, and a report can be pasted into an
issue without carrying a key. The consequence is that a database whose version is ahead of the build is a
failure in `doctor` with the remedy in the detail ("start the current image"), rather than a silent
migration. That case is reachable on purpose: the update watcher can put an older image back beside a newer
database, which is why it takes the snapshot first and restores it before the older binary starts. The voice
box probe stays out of `doctor` and belongs to the voice chain in S4, where the code that needs it lives.

**D22 — The backup is a host job, it copies the vault and never syncs it, and the bucket is the project's
own.** Settled 2026-12-09, with stage 5. Three choices, each cheap to overturn.

*On the host, not in the app.* The image is distroless: no rclone, no shell, and no business holding
credentials that can write to the vault. So the job is a systemd timer beside the update watcher, running
the same two things a person would by hand: the app's own `snapshot` subcommand, then rclone. The app gains
nothing, which also means a compromised app cannot reach the bucket at all.

*Copy, never sync.* The local audio tree is an LRU working set and R2 is the authority (the vault section),
so `rclone sync` would delete from the bucket every segment the box had evicted. `copy` is the only verb
that is safe in that direction, and `deploy/backup/test.sh` fails if the word `sync` appears.

*Its own bucket, its own token.* `vesper-backups`, and an R2 token scoped to that one bucket, per the
house rule that a project does not share a prefix. The consequence worth knowing: `rclone lsf r2vesper:`
lists buckets and therefore answers 403, because listing buckets needs an account-wide permission the token
does not have. Every path names the bucket. The keys live in the deploy user's rclone config rather than
`~/Vesper/.env`, because the container does not read them; when S5 needs the app to fetch a cold segment,
that is a second, read-only credential with its own line, not this one.

*Thirty daily snapshots, and no retention on audio.* The text changes and the audio does not: keeping every
version of a database that is mostly rows for documents already in the vault buys nothing, while deleting a
rendition cannot be undone by re-running anything. So `db/` keeps 30 and `audio/` keeps everything.

**D23 — A job is one narrate request, and a sentence is a segment, never a job.** Settled 2026-12-09, with
S1. The first schema had `jobs.chunk_id`, which reads as one job per sentence, and `chunks.seg_id`, which
reads as one recording per sentence. Both are wrong for what the rest of the plan needs. A job per sentence
turns a novel into twenty thousand rows the queue has to claim one at a time, and the intake's "two
concurrent jobs" would then mean two sentences. So a job is a document (or one chapter) in one voice
(`jobs.spec_json`, migration 0002), the two workers each take one, and the sentences inside it are skipped
when their segment already exists. That is also what makes a restart cheap: the process dies, the job is
put back in the queue at the next start, and every sentence already in the vault costs nothing the second
time, because a segment is addressed by its content (D10) and no counter has to survive the crash.
`chunks.seg_id` stays in the schema and stays null. A chunk narrated in two voices has two segments and the
column holds one, and since the id is `sha256(text + spec)` the join is computed rather than stored. Two
jobs over the same sentence share one synthesis call in flight, so overlapping requests cannot pay twice.
Mine, with the reasoning, and cheap to overturn: nothing outside the store and `internal/narrate` knows.

**D24 — The chain in S1 is voice boxes only, and the breaker is the plan's numbers.** Settled 2026-12-09.
The chain is the ordered list with the 500 ms probe and the three-failures, five-minutes breaker, and it is
built in S1 because the gate runs against the Air and the mini sleeping. What is not in it is OpenRouter and
piper: D15 says OpenRouter renders whole chapters and cannot be appended per sentence, which is a different
shape of entry (a chapter that arrives in parts) and belongs with S4's catalogue, and piper has no timings
and needs the derived path (D7). The chain takes any `Driver`, so both are an entry later and not a change
here. The config is one variable: `VESPER_TTS_URL`, the voice box addresses in the order they are tried,
separated by commas. A request one box refuses (an unknown voice, an empty input) stops the chain instead of
moving on, because the next entry may cost money and would refuse it too; a request the whole chain cannot
answer retries with a growing wait, up to eight attempts, and then fails with its last reason.

**D25 — What the API does that the plan's sketch did not.** Settled 2026-12-09. Four deliberate departures,
all recorded in `docs/API.md`. *Offsets are UTF-8 byte offsets* into the document text, as the whole system
has always had them, and the player converts to UTF-16 indexes once per document; a second offset space on
the server to spare the client that one pass would be the coordinate conversion AGENTS.md rules out.
*Narrate returns one job*, not a list of job ids, which follows from D23. *The timeline covers the narrated
start of a chapter*: audio with a hole in it would put the highlight on the wrong word from there on, so the
chapter file is built from the leading run of sentences that exist, and the player can begin before the rest
are rendered; each new length is a new content-addressed file and the newest three per chapter are kept.
*A pasted document may be 8 MiB*, not the 64 KiB the intake gave every request, because it is the one request
that is a book; every other body keeps 64 KiB. Not built, on purpose: the bearer-token door (S6, when
Harbor is the first caller who needs it), and the app side of the update handshake that D20 put in this
slice, which is its own pull request.

**D26 — The mockups are the UI spec, and the player is built to match them.** Settled 2026-12-10, from the
mockups in `mockups/`. The frames in the intake were drawn before any code, so the player UI in S1 and the
screens after it align to them, and a deviation changes the mockup in the same pull request as the code,
so the two never drift apart. What the mockups decide, beyond the layout in the player section above:
*dark only*, with no light theme, which is a separate piece of work if it is ever wanted; *type* is
Atkinson Hyperlegible for reading and titles, Lexend for the interface and Asimovian as an occasional accent
(the wordmark and a few screen titles), and the mockups load them from Google Fonts only because a canvas
cannot do otherwise, so the app bundles them (no third-party font at runtime, per `AGENTS.md`) and checks
each licence when it does; *the pill color is a setting*, one of eight (Amber, Coral, Rose, Violet, Sky,
Teal, Green, Chalk), chosen once or per document, Amber by default, with the same dark text on every one so
contrast never depends on the choice, which makes it a stored preference and not a theme; *an Appearance
screen* holds that choice with the typeface, text size and line spacing; *every control is at least 44 px*,
sliders and the seek bar included, with state never carried by color alone; and *the UI never names a
machine*, so the voice picker says "Voice box" and "Second voice box" and the catalogue, not the UI, knows
which Mac is which. Not drawn yet, and so not covered by this decision: Settings and the update handshake
(D20), bookmarks, and the cold-fetch spinner for a chapter coming back from the vault.

---

## Known unknowns

- **Kokoro's timings are native and verified.** The Air's model emits per-token `start_ts` / `end_ts`
  from its own duration predictor, so the Mac paths are `word` and `derived: false`. See
  `docs/spikes/2026-12-08-kokoro-probe.md`. Kokoro-FastAPI, if it is ever used, only exposes those
  words on a `/dev` endpoint, which is why the box is ours (D14).
- **Kokoro is not deterministic, so a re-render is a different recording.** Same text and voice give
  the same duration and the same timings but a different waveform. Dedupe is unaffected, because D10
  addresses a segment by `sha256(text + spec)` and never by a hash of the audio. It does mean "the
  audio is reproducible from the text" is false, which is the measured reason D9 holds.
- **Free space on the potato is measured as of 2026-12-09.** 233 GB on the eMMC, 189 GB free, so the
  8 GiB working set is about four percent of what is available and the cap stands as written. The vault
  makes this less urgent than it was, because the disk is a working set rather than the whole library.
- **Cold-fetch latency from R2 is unmeasured.** A chapter is about 4 MiB at 128 kbps, which should be a
  couple of seconds from R2, but it happens on the potato's connection and is in the playback path for
  a chapter nobody has opened in a while.
- **Whether the Kokoro boxes can produce 128 kbps at all.** The Air's box writes constant-bitrate
  128 kbps mono MPEG-2 Layer III at the model's native 24 kHz, with no Xing frame, so a 44.1 kHz
  `mp3_44100_128` is not what actually comes out. D13 says record what was actually produced, and the
  answer is 24 kHz. That is a quality ceiling rather than a blocker.
- **Harbor's surface is deliberately undecided.** API only, an `/embed/{id}` iframe, or a link out. The
  REST surface is designed so all three stay possible.
- **The Macs sleep, and one of them sleeps a lot, and the awake one is busy.** Both are dependencies
  for the free path only, and the chain falls through to OpenRouter within one timeout each. The mini
  is online far less often than the MacBook Air, which is why the Air comes first in the chain. The
  Air is not a quiet box either: at probe time it had a runaway Bluetooth daemon on one core and 11 GB
  of swap in use, which moved Kokoro from RTF 0.20 to 0.36. Sleep policy is not changed for this;
  documented as a known gap instead.
- **The Air's Kokoro is ours now.** Probed 2026-12-08; see `docs/spikes/2026-12-08-kokoro-probe.md`
  and D14. It has been a launchd service served over the tailnet since 2026-12-08, so "the Macs sleep"
  is now the only way it is ever missing.
- **Some text cannot be spoken as written, and the list is shorter than it looked.** Measured against
  the engine's own g2p (docs/spikes/2026-12-08-g2p-stress.md): money and numbers already read correctly
  (`£12.99` is "twelve pounds and ninety nine pence", `1972` is "nineteen seventy-two"), so they are not
  expanded. What does fail is quotation marks passed through as glyphs, ellipses read as dots rather than
  a pause, and a measured set of abbreviations that are unknown or say the wrong word (`St.`, `Nov.`,
  `Co.`, `Gen.`). `internal/text` builds the sidecar the note asked for: the canonical text stays the
  only coordinate space, the spoken text is derived beside it, and a piece table maps every byte back.
  Unknown *names* still produce the unknown token and need a lexicon or a fallback, which is not v1.
- **MP3 frame concatenation is exact only at constant bitrate and sample rate.** The chunker must pin
  `output_format` per document and refuse to mix formats within a chapter.

---

## Definition of done

- [ ] Paste text on a phone, hear it, and watch the cursor track the audio without drifting.
- [ ] Tap any word and the audio jumps to it.
- [ ] An epub and a URL both ingest to clean text with no chrome, no page numbers, no hyphen breaks.
- [ ] Put the phone down mid-sentence, open the laptop, and land on the same word.
- [ ] The voice chain survives the mini going to sleep mid-book.
- [ ] A chapter is deleted from the local disk, requested again, and rebuilt from the vault without a
      single synthesis call.
- [ ] The same sentence narrated twice, in two documents, is one segment on disk and one row.
- [ ] A restore drill pulled a whole document back from R2 and every timeline still lined up.
- [ ] Harbor, or a shell script standing in for Harbor, narrated a saved link through the public API
      with a bearer token and nothing else.
- [ ] `/healthz` returns exactly `status` and `version`, in single-digit milliseconds.
- [ ] `doctor` names each check and passes on the box.
- [ ] Meridian tile green, four buttons work, audit log has a receipt.
- [ ] Nightly backup ran, and a restore into an empty directory matched counts.

**D27 — The first player build, and four calls Autumn made.** Settled 2026-12-10. The player is built in
pieces, each its own pull request: the reading pane and transport first (paste, narrate, read along, tap a
word, resume), then the library, then the voice and appearance screens. Autumn's answers to the questions the
mockups raised: *fonts are bundled* (Atkinson Hyperlegible, Lexend and Asimovian from `@fontsource`, all
SIL OFL 1.1, Latin subsets, self-hosted by Vite with inlining switched off so the CSP's `font-src 'self'`
holds), and `docs/STANDARDS.md` section 5 is corrected to say so; *pill color, typeface and size are server
settings*, not `localStorage`, so they follow her across devices, which makes them a new table and endpoints
and is the next piece after the library, not part of the reading pane; *the Add sheet shows all three tabs*,
with link and file marked as arriving soon until S2; *the library list gets `chunks` and `progress` and a
`duration_ms`*, the last null until a chapter has been narrated, because a duration cannot be known before
the audio exists. Two build facts worth keeping: SvelteKit 3 has no `$lib`, so the frontend imports
`#lib/...` through `package.json` `imports` and writes the file extension; and the word lookups in
`web/src/lib/timeline.ts` are plain TypeScript that Node runs directly, so the frontend tests need no
framework (`pnpm run test`, in `make web-check`).

**D28 — What the library's words mean.** Settled 2026-12-10, by the build, where D27 left it open. The list
reports `source`, `chunks`, `narrated` and `duration_ms` for the default voice (D16), and `library.ts` defines
the shelf's words from them. *Narrated* is every chunk done: recorded, or with nothing to say. *Reading* is a
saved position that is not in the last chunk, and *Finished* is one that is. *Pasted* is `source = paste`.
*Links* is left off the pills until S2 gives a document that source. A document narrated only in another voice
reads as not narrated until the voice picker lands. Continue is the unfinished document read most recently.
The mini player and the bottom navigation wait for the voice and settings slices: they need a player that
outlives the route and screens that do not exist yet.

**D29 — Appearance is global rows plus an optional per-document override.** Settled 2026-12-10, taking the
handoff's recommendation for the question D27 left. A `settings` table (key and JSON) holds the library's look,
and `doc_appearance` holds a document's own, which is what the board's "Only for this document" switch means:
a row means it has its own look, no row means it follows the library. A look is always all four values (pill,
typeface, text size, line spacing), validated by `internal/appearance`, so a stored row is never half a thought
and the server can refuse a value the board does not offer. The server resolves override-else-global so every
device agrees. A stored value that no longer validates falls back to the default rather than stopping the
reader from drawing. The color names are the server's; the oklch values behind them are the frontend's.

**D30 — A document is read in the voice it was last narrated in.** Settled 2026-12-10, in the build of the
voice picker. There is no voice setting to store: choosing a voice *is* asking for a narration in it (D11, D16),
so the job row already records the choice, on the server, for every device. `docSpec` reads the document's most
recent job for its model and voice, whatever state it ended in, and falls back to Heart. The document, the
list's `narrated` and `duration_ms`, and a timeline that names no voice all follow it. This settles D28's open
caveat: the list no longer measures against Heart when a book was read in another voice. A new voice renders
new audio from where she is and leaves the old recordings alone (D10), so going back is free.

**D31 — Chapters: one timeline each, narrated as asked, and the next one follows.** Settled 2026-12-10. The
player shows one chapter at a time, because a chapter is one timeline and one audio file (D5), and the layout
draws only that chapter's span of the text. Listen narrates the chapter on screen, not the book, because a book
is hours of synthesis nobody asked for; the contents sheet's "Narrate the rest in Heart" is the explicit way to
ask for it. When a chapter finishes and the next exists, the player opens it and narrates it first if it has
nothing, so a long listen is not interrupted by a tap. A saved position names its chapter, so a book reopens
where she was. How far each chapter is recorded is its own endpoint, not part of the document, because it hashes
every sentence. The contents are a sheet for now; the laptop board's permanent rail waits for the wide layouts.
Pastes still have one chapter (D-ingest, S2), so the tests build a two-chapter document the way ingest will.

**D32 — Deleting waits for S3, on purpose.** Settled 2026-12-10, on noticing the shelf has no way to remove a
document. The API has had the endpoint since S1: `DELETE /api/v1/documents/{id}` answers `409` with
`would_remove` (chunks, words, text bytes) and only acts with `?confirm=1`, and it never removes recordings,
because text is owned and audio is a cache (D10, S5). What is missing is the screen: the shelf has no delete
affordance, which is a gap in S1's library rather than an accident. It lands with S3's library work, next to
bookmarks and the rest of what a shelf does to a document, so the confirmation it needs is designed once, with
the mockup, rather than improvised here.

**D34 — A pasted link is read by a hand-written pass, not a readability dependency.** Settled 2026-12-11, after
measuring three extractors on ten real pages of different shapes (`docs/spikes/2026-12-11-ingest-feasibility.md`
§6): the hand pass kept 29 of 30 gold passages and no chrome, `ryanfowler/readability` 27 and one, the readeck
fork of `go-shiori/go-readability` 26 and none, and all three were within 30 ms of each other. `STANDARDS.md` §1
says a dependency has to earn its place, and none of them did: the hand pass is `internal/ingest/url.go`, it
uses `x/net/html`, which the epub reader already needs, and it adds no module. The measurement's own bias is on
the record — the hand pass had ten pages of feedback in the session that wrote it and neither port was tuned —
so the harness (`docs/spikes/ingest/cmd/extractcmp`) is kept, and the next page that reads wrong is added there
rather than argued about. Reopen this if the hand pass starts missing pages we care about; the swap-in is one
module and a `ReadURL` that returns the same chapters.

**D33 — Focus mode is per tab, not a saved look.** Settled 2026-12-11, in the build of U1. Focus dims every
sentence but the current one and keeps the pill on the current word. It is a view, not a look: it lives in
`sessionStorage`, so it lasts for the tab and is gone when the tab closes, and it is never a server setting. A
saved preference would follow the reader to every device, and a phone would open dimmed because the laptop was
left in focus. `F` toggles it, `Esc` and the visible "Leave focus" control leave it.
