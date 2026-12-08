# 2026-12-08 · the voice shootout

Fourteen TTS models through OpenRouter, one paragraph each, plus a tag probe
against Fish's drama-3. The question was not "which is best", it was **which of
these could ever hold a read-along**, and the answer turned out to be very few.

Judged partly by ear, which is the part the numbers cannot do.

## Word timings: 6 of 14

Every one of the 46 TTS models advertises `timestamp_granularities` in the
catalogue. Asking for `["word"]` is a different matter:

| Model | Word timings | Latency | Encoding |
|---|---|---|---|
| Kokoro 82M | **yes**, 40 words | 2028 ms | 53 kbps, **VBR** (12 bitrates) |
| ElevenLabs v3 | **yes** | 4308 ms | 128 kbps, CBR, MPEG-1 44.1 kHz |
| ElevenLabs v4 | **yes** | 4945 ms | 128 kbps, CBR |
| ElevenLabs Flash 2.5 | **yes** | 766 ms | 128 kbps, CBR |
| Fish Audio S2 Pro | **yes** | 4759 ms | 128 kbps, CBR |
| Fish Audio S2.1 Pro | **yes** | 3954 ms | 128 kbps, CBR |
| Seed TTS 3.0 | no | 3232 ms | 64 kbps |
| Seed Audio 1.5 | no | 16162 ms | 137 kbps |
| MiniMax Speech 2.8 HD | no | 3119 ms | 128 kbps |
| Orpheus 3B | no | 11916 ms | **32 kbps** |
| Deepgram Aura 2 | no | 6394 ms | 48 kbps |
| Voxtral Mini TTS | no | 3641 ms | 46 kbps, VBR |
| Qwen3 TTS 1.7B | no | 1531 ms | 52 kbps, VBR |
| MAI Voice 2 | no | 1544 ms | 160 kbps |

The "no" rows fail with `404 No endpoints found that support
timestamp_granularities word`, not with an empty list. That is the useful shape:
it fails loudly at the request, rather than quietly producing a chapter with no
highlight.

**For Vesper this ends the comparison.** A model without word timings cannot be
the narrator, full stop. That leaves Kokoro, ElevenLabs and Fish, and two of
those three are a rounding error away from being excluded on price.

## Cost, measured rather than read off a page

`/api/v1/generation` does not reliably index TTS generations, so the honest
measurement is the account's `total_usage` either side of a batch:

| | per audio-hour |
|---|---|
| Kokoro, on OpenRouter | **$0.054** |
| Fish drama-3 | $0.55 – $1.42 (two runs, different text lengths) |
| ElevenLabs | not re-measured: excluded as the priciest by a wide margin |
| Kokoro, on the Air | **$0** |

## By ear

Autumn, on drama-3 against af_heart: **"sounds OK but I think the Kokoro one
sounded better."** That is the whole quality argument in one line, and it is the
one that counts, because the price argument already pointed the same way and
Kokoro also runs on hardware we own with no router in the path.

## Directing the performance

The idea worth planning for: an optional pass that adds stage directions to the
text so the narration is not uniform. drama-3 was the test subject.

**`instructions` works.** Clean text plus a delivery description came out at
14.97 s against the plain 16.46 s, with no tags in the text at all. This is the
channel that costs nothing in text integrity, because it never touches the text.

**Inline tags work, but only in square brackets.** Against a control of 3.396 s:

| Syntax | Result |
|---|---|
| `[laughing]`, `[whispering]` | performed. Tags stripped from the word list, so offsets survive. |
| `[emphasis]` | no audible change, despite changing the bytes (+0.94 s) |
| `(laughing)` | **read aloud**, appearing as an eleventh word in the timings |
| `<laughing>` | read aloud |
| `laughing:` | read aloud |

So the vocabulary is square brackets, and the safe tag set is smaller than the
syntax suggests. Anything else becomes narration.

### The trap for the canonical text model

Vesper addresses a segment by `sha256(text + spec)` and every position in the
document is a character offset into one normalised string. A tag inserted into
that text changes both. Even when the provider strips the tag from its word
list, the stored text and the spoken text have quietly diverged.

So emphasis belongs in a **sidecar annotation layer**: the canonical text is
never edited, and the direction for sentence *n* is a row that a driver which
supports `instructions` can use and a driver which does not can ignore. That is
the same shape as the timings capability: data in the catalogue, never a branch
on a model name.

## What this settles

- Kokoro is the narrator, on site, for everything. It is free, it is the only
  model that is ours, its timings are native, and it won by ear.
- OpenRouter is a fallback for when both Macs are asleep, at about $0.054 an
  audio-hour, still with word timings, still VBR (D15).
- ElevenLabs, Seed, MiniMax, Orpheus, Deepgram, Voxtral, Qwen3-TTS and MAI Voice
  2 are **out**, and most of them are out on timings alone before price is
  mentioned.
- The emphasis pass is planned, not built, and it is a sidecar.

## Loose ends

- Fish's 2.x Pro models were reported as free at the time of testing. Not
  re-measured here, and moot once timings and quality both point at Kokoro.
- There is no Fish 3.0 or 3.1 on OpenRouter. The rows are `s1`, `s2-pro`,
  `s2.1-pro` and `drama-3`.
- `shootout.py` reads voices from the catalogue enum where a provider offers
  one, and needs a real id otherwise. Fish wants a reference id, not a name.
