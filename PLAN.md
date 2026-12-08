# Vesper

**A book that reads to you, and shows you where it is.**

Vesper turns any medium into clean text, narrates it in a voice you chose, and moves a highlight over
each word as the audio plays. You read and listen at the same time, which is the thing that makes
reading possible on a bad attention day.

**Status:** planning. No code yet. This file is the source of truth for **what** and **why**.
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
- **Data:** irreplaceable is the **text** and the **reading position**: documents, their normalised
  text, chapter boundaries, resume positions, bookmarks, notes. Regenerable is the **audio** and the
  **alignments**, because both derive from (text + voice + model) and the queue can rebuild them.
- **Backup:** its own R2 bucket, `vesper-backups` (does not exist yet). Nightly: SQLite snapshot plus
  the documents table, 30 days, restore drilled before it counts. Audio excluded on purpose.
- **Exposure:** loopback + `tailscale serve`. No exception.
- **Identity lock:** enforce `Tailscale-User-Login`. This is a reading library and personal reading
  positions; it is exactly the case the house standard says to lock down.
- **Outbound calls:** `openrouter.ai` (optional, text-to-speech), the local voice box on the tailnet
  (optional), nothing else. No telemetry, no font CDN, no analytics.
- **Secrets:** `VESPER_OPENROUTER_KEY`, `VESPER_TTS_URL`, `VESPER_TTS_KEY`. In `~/Vesper/.env`, mode
  `0600`. `doctor` reports present/empty/missing and never a value.
- **Models:** speech models only, via an OpenAI-compatible `/v1/audio/speech`. No LLM in the reading
  path. A model may be used later for cleanup hints, never as a required step.
- **Irreversible actions:** deleting a document, deleting generated audio for a document, clearing bookmarks. All
  confirmed. Nothing else in the UI destroys anything.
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

- **Mockups:** `mockups/` is the UI spec. Frames: reading (phone, iPad, laptop), the highlight
  itself at three widths, focus mode, voice picker, library, add-a-thing sheet, resume prompt.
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

**Normalisation is where the real work is**, and it is the part worth keeping from a year of
OmniParser edge cases:

- strip site chrome, nav lists, "subscribe to continue", cookie walls, related-article blocks
- strip page-number runs, running heads, footnote markers, TOC link dumps
- repair hyphenation across line breaks (`exam-\nple` → `example`)
- fold ligatures, normalise smart quotes and dashes **for the voice**, keep them **for display**
- collapse whitespace into paragraph-separated blocks, no double blanks
- drop blocks that are all reference markers or all punctuation

The rule: if it would not be read aloud by a person who knows how books work, it does not survive
normalisation.

---

## Voices

One driver interface, two implementations. Timestamp capability is **catalogue data**, not a branch.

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
| Voice box on the MacBook Air (Kokoro-FastAPI) | `kokoro` | **$0** | word (advertised; verify at install) |
| Voice box on the mini (Kokoro-FastAPI) | `kokoro` | **$0** | word (advertised; verify at install) |
| OpenRouter | `hexgrad/kokoro-82m` | ~$0.06 | none |
| OpenRouter | `bytedance-seed/seed-tts-3-0` | ~$1.14 | word |
| OpenRouter | `elevenlabs/eleven-v4` | ~$4.56 | word + character |
| potato, local | `piper` | $0 | none |

(At roughly 57,000 characters per audio-hour.)

**The chain.** An ordered list in config, tried in order, short-circuiting on the first healthy
answer:

```
1. MacBook Air voice box   (M2/16GB, Kokoro already installed, online most often)  $0
2. mini voice box          (M4/32GB, online far less often)                        $0
3. OpenRouter              (always there, costs a little)                          ~$0.06/hr
4. piper on the potato     (free, works with the internet down, worst voice)       $0
```

The two Macs are the same thing twice: a Kokoro-FastAPI on the tailnet. They are separate rows only
because they come and go on different schedules, and the Air is the one that is usually awake.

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
(ElevenLabs family), or word times directly (Kokoro-FastAPI, Seed-TTS, Fish). Group characters into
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
  (`mp3_44100_64`; frames are self-delimiting and, at a constant bitrate and sample rate, valid when
  appended). No ffmpeg in the image, no transcoding, no gapless stitching problems.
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
docs(id, title, source_kind, source_ref, text, word_count, created_at)
chapters(id, doc_id, idx, title, level, start_off, end_off)
chunks(id, doc_id, chapter_id, idx, start_off, end_off, text,
       engine, model, voice, duration_ms, audio_path, timing_json, derived, state)
positions(doc_id PK, chunk_id, word_idx, updated_at)
bookmarks(id, doc_id, chunk_id, word_idx, note, created_at)
jobs(id, doc_id, chunk_id, state, attempts, last_error, claimed_at)
```

- `text` and `timing_json` are the only things that cannot be rebuilt. Everything else is a cache or a
  derived index.
- A chunk in `state='done'` with a missing file is a cache miss, not corruption: the row is reset and
  the audio is regenerated.
- Audio lives at `~/Vesper/data/audio/<doc_id>/<chapter_idx>.mp3`, regenerable and excluded from
  backup.

---

## Slices

The house build order, with `X` in front of it on purpose: the sheet says the plumbing comes before
features, and the one thing that must not be discovered late is whether the read-along actually feels
right. So a one-day spike proves the feeling, then the plumbing lands, then the product slices.

| # | Stage | What it is | Status |
|---|---|---|---|
| X1 | Spike | Hit Kokoro-FastAPI on the mini and OpenRouter from Go, confirm the timestamp shapes, and get one paragraph highlighting against real audio in a throwaway page | not started |
| 0 | Skeleton | `cmd/vesper`, `internal/`, `web/`, embed placeholder, Makefile, lint, CI, the five docs | not started |
| 1 | A way in | compose, Dockerfile, `install.sh`, `/healthz` with two fields | not started |
| 2 | Update handshake | watcher copied from Warbler, digest pin, snapshot, rollback, `result` on every path | not started |
| 3 | Data layer | schema, migrations, `snapshot` subcommand, `doctor` | not started |
| 4 | Meridian | tile, control target, observed unit, two post-boot checks, `homelab/docs/vesper.md` | not started |
| 5 | Backups | nightly R2, prune, restore drill | not started |
| S1 | Player | paste text, pick a voice, synthesise through the chain, read along, tap a word to seek | not started |
| S2 | Ingest | txt, md, url (readability), epub — Go, with OmniParser fixtures as goldens | not started |
| S3 | Library | add, list, resume across devices, bookmarks, delete | not started |
| S4 | Voice box | Kokoro-FastAPI on the mini, catalogue editor, circuit breaker, re-narrate a chapter | not started |
| R | Release | `v1.0.0` on a green main, notes, digest | not started |
| P | Polish | runbook, papercuts, remove scratch installs | not started |

The player is S1, ahead of the house's product stage, because S1 *is* the reason for the project and
X1 de-risks it first. Everything at 0 through 5 is unchanged from the standard.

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

---

## Known unknowns

- **Kokoro-FastAPI word timestamps are advertised, not yet verified.** X1 exists mostly to check this
  and to pin the response shape. If it does not hold, the mini path uses derived timings and the plan
  does not change otherwise.
- **Free space on the potato is unmeasured.** At 64 kbps an audio-hour is about 28 MiB, so a 10-hour
  book is 280 MiB. Retention (current book plus N recent chapters) needs setting once the disk is
  measured at stage 1.
- **The Macs sleep, and one of them sleeps a lot.** Both are dependencies for the free path only, and
  the chain falls through to OpenRouter within one timeout each. The mini is online far less often
  than the MacBook Air, which is why the Air comes first in the chain. Sleep policy is not changed for
  this; documented as a known gap instead.
- **Kokoro on the MacBook Air is installed but unprobed.** Finding out which endpoint it serves, on
  which port, and whether it returns timings is the first task of the next session.
- **MP3 frame concatenation is exact only at constant bitrate and sample rate.** The chunker must pin
  `output_format` per document and refuse to mix formats within a chapter.

---

## Definition of done

- [ ] Paste text on a phone, hear it, and watch the cursor track the audio without drifting.
- [ ] Tap any word and the audio jumps to it.
- [ ] An epub and a URL both ingest to clean text with no chrome, no page numbers, no hyphen breaks.
- [ ] Put the phone down mid-sentence, open the laptop, and land on the same word.
- [ ] The voice chain survives the mini going to sleep mid-book.
- [ ] `/healthz` returns exactly `status` and `version`, in single-digit milliseconds.
- [ ] `doctor` names each check and passes on the box.
- [ ] Meridian tile green, four buttons work, audit log has a receipt.
- [ ] Nightly backup ran, and a restore into an empty directory matched counts.
