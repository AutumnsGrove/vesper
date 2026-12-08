# 2026-12-08 · X1, the read-along spike

One paragraph, real audio, a static page, no server, no database, no queue, no Svelte. The question
X1 exists to answer: **does the word under the cursor match the word you can hear?**

It does. `cd docs/spikes/x1 && go run . -out . && open index.html`.

## The two shapes, with real field names

### Our voice box, `POST /v1/audio/speech/timed`

```json
{
  "model": "kokoro-82m", "engine": "kokoro", "voice": "af_heart",
  "format": "mp3", "sample_rate": 24000, "channels": 1, "bitrate_kbps": 128,
  "duration_s": 3.624, "speak_ms": 645,
  "text": "The curb was wet and the bus was already pulling away.",
  "audio": "<base64 mp3>",
  "timings": [
    {"text": "The", "start": 0, "end": 3, "t_start": 0.25, "t_end": 0.35}
  ]
}
```

Offsets are characters into `text`, so a caller never re-derives which word a time belongs to.

### OpenRouter, `POST /api/v1/audio/speech` with `timestamp_granularities: ["word"]`

```json
{
  "audio": "<base64 mp3>",
  "media_type": "audio/mpeg",
  "words": [
    {"text": "The", "start": 0.25, "end": 0.3499999940395355}
  ]
}
```

**This corrects PLAN.md.** The table recorded `hexgrad/kokoro-82m` as `timings: none`. It returns
words, and they are byte-for-byte the same predicted durations the local box gives (0.25, 0.35,
0.6875, 0.8625, ...), because it is the same model. So the cheapest fallback is timing-capable and the
derived timeline keeps shrinking toward "piper and nothing else".

Without `timestamp_granularities` the same endpoint returns raw `audio/mpeg` bytes instead, so the
envelope is opt-in. Discovery is a separate endpoint from the main model list — `GET
/api/v1/audio/speech/models`, 46 models. The main `/api/v1/models` shows 476 models and only four with
audio output, all chat models, which is why it looks like OpenRouter has no TTS at all.

Granularity is limited: `["character"]` returns `404 No endpoints found that support
timestamp_granularities character` for kokoro, and `["sentence"]` is not a valid value (the schema
allows only `word` and `character`).

## Three differences that will bite a driver written for one shape

1. **Punctuation is glued to the word.** OpenRouter gives `"away."`; our box gives `away` and a
   separate `.` token that the timeline drops. Both cover the same span, but the driver must not
   assume either. Match on the offset range, not the string.
2. **The audio is VBR, with a Xing frame.** Measured on the same sentence:

   | Source | Frames | Bitrates seen | Bytes |
   |---|---|---|---|
   | OpenRouter | 142 | 8, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160 | 25,848 |
   | Our voice box | 151 | 128 only | 57,984 |

   OpenRouter's `file` output says "64 kbps" because that is the average. This is the finding that
   touches an invariant: **D5's frame concatenation needs constant bitrate and sample rate, and
   OpenRouter does not give it.** There is no bitrate parameter to ask for CBR. See the open decision
   below.
3. **Float32 noise in the timings.** `0.3499999940395355`. Round to milliseconds at the edge; do not
   compare timings for equality.

## Cost and latency, measured rather than assumed

`GET /api/v1/generation?id=...` reports the real charge, which `/api/v1/key` rounds away:

- a 3.6 s sentence: **$0.00005346**, so about **$0.054 per audio-hour**
- billed on `tokens_prompt` (14 tokens for that sentence), not on audio seconds, so voice and speed
  do not change the price
- `latency: 357 ms` for 3.6 s of audio, which is faster than the local Air box (645 ms)

The plan's ~$0.06 per audio-hour holds.

## What the spike proves

A 709-character paragraph from *The Wind in the Willows*, four sentences, 129 words:

```
chapter 42.912s, 686592 bytes, 129 words
synthesis 9239 ms for 42.912s (RTF 0.215, end to end, over HTTP)
```

- `afinfo` says 42.912 s; the sum of per-segment frame durations says 42.912 s. Exact.
- 129 spans, 129 timeline entries, monotonic, non-overlapping, every duration positive.
- **Every offset slices the paragraph exactly**: zero mismatches. Joining the timeline's words gives
  the paragraph minus punctuation, because punctuation is dropped from the timeline and never from
  the offsets. That is the canonical-text discipline working.

### The sentence splitter rule

The first run split inside dialogue, because `!"` followed by a space looks like a sentence end:

```
and "O blow!"  /  and also "Hang spring-cleaning!", and bolted out
```

Two jobs, and the second began mid-clause. The rule, which outlives the spike: punctuation inside a
closing quote ends a sentence **only if what follows starts one**. Lower case means carry on. That
fixed it to four sentences.

### Still not right in the spike

Sentence 2 is 46 words and 14.76 s in one job, over the plan's ~40-word ceiling. The clause-boundary
split (comma, semicolon, colon) is not implemented here; it belongs to the real chunker.

## The decision this raised

**Where OpenRouter sits, given its output is VBR.** D5 concatenates chapter MP3s by frame appending
and requires constant bitrate. The three options were:

1. **Use OpenRouter at chapter granularity.** One request per chapter, never concatenated, so the
   invariant is never asked to hold. Costs per-chapter dedupe and a re-charge on retry, and only
   matters when both Macs are asleep.
2. **Transcode on ingest** to CBR. Keeps segments uniform but puts an MP3 encoder (or ffmpeg) in the
   path that D5 deliberately kept out.
3. **Append VBR frames anyway** after stripping Xing tags. Playable in most players, wrong duration
   and broken seeking, against a documented trap in `AGENTS.md`.

**Decided: option 1 (D15).** OpenRouter renders a whole chapter, stores it whole, and is never asked to
contribute a segment. The local box stays the primary path, stays free, stays CBR, and keeps sentence
granularity and dedupe. The fallback pays in granularity because it only runs when both Macs are
offline. The default voice is pinned to `af_heart` (D16).
