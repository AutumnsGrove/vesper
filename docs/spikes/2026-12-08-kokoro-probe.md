# 2026-12-08 · Kokoro on the Air, probed for real

The 2026-12-07 handoff said to answer four questions about the Air's Kokoro before writing
anything. This is the answer, with the real response bodies rather than the README's claims.

**Short version.** Timings are native and word-level, they come from the model's own duration
predictor, and the model is not deterministic between runs. Both facts change the plan in small
ways; neither breaks it.

## 1. What was actually on the Air

Nothing was running. No listener, no `brew services` entry, no container. Three disconnected
installs, none of which knew about the others:

| Install | Where | Verdict |
|---|---|---|
| `kokoro` 0.9.4 (PyTorch) + `misaki` 0.9.4 | `~/Documents/.venv` | works, and gives timings |
| `mlx-audio` 0.4.1 | same venv | `Kokoro-82M-8bit` fails to load; its server drops timings |
| `kokoro-v1.0.onnx` + `voices-v1.0.bin`, 325 MB | `~/.local/share/rig/kokoro` | unused by anything here |

The MLX failure, for the record:

```
ValueError: Expected shape (512, 3, 512) but received shape (512, 512, 3)
            for parameter predictor.F0.0.conv1.weight_v
```

Only two voices were cached: `af_heart` (American female) and `bf_lily` (British female).

## 2. Does it speak the OpenAI shape

Nothing did, until this. `mlx_audio.server` has `/v1/audio/speech` but no `/health` and no voice
list, and its `SpeechRequest` drops the timing on the floor.

`POST /v1/audio/speech` against the new voice box:

```
http=200  content-type=audio/mpeg  bytes=57984
MPEG ADTS, layer III, v2, 128 kbps, 24 kHz, Monaural
estimated duration: 3.624 sec
```

## 3. Timings: native, word-level, and where they come from

Kokoro has a duration predictor. The upstream pipeline turns its `pred_dur` output into
per-token `start_ts` / `end_ts` in seconds (`KPipeline.join_timestamps`, MAGIC_DIVISOR 80). This
is not forced alignment and not a syllable estimate, so `derived: false`.

The token stream for `The curb was wet and the bus was already pulling away.` with character
offsets added:

```
  0.250 -> 0.350   The         0   ..  3
  0.350 -> 0.688   curb        4   ..  8
  0.688 -> 0.863   was         9   .. 12
  0.863 -> 1.387   wet        13   .. 16
  1.387 -> 1.512   and        17   .. 20
  1.512 -> 1.600   the        21   .. 24
  1.600 -> 1.887   bus        25   .. 28
  1.887 -> 2.050   was        29   .. 32
  2.050 -> 2.425   already    33   .. 40
  2.425 -> 2.725   pulling    41   .. 48
  2.725 -> 3.325   away       49   .. 53
```

Monotonic, non-overlapping, 90.2% of the 3.575 s covered (the remainder is leading and trailing
silence). This is the whole reason the voice box is worth owning: **Kokoro-FastAPI exposes word
timings only on `POST /dev/captioned_speech`.** Its documented `/v1/audio/speech` gives
chunk-level timing via `return_timing` and an `X-Timing-Path` header. A `/dev` surface is not a
foundation for the product's main feature.

### Grouping rules pinned

Worth keeping, because they outlive any single implementation:

- `Don't` is one token. `well-known` is one token. Contractions and hyphenation survive.
- Punctuation is a **separate token**, and `...` is three of them. Curly quotes and em dashes are
  tokens too.
- `text + whitespace`, concatenated across tokens, reproduces the input exactly. So character
  offsets are exact rather than reconstructed, which is what lets a segment carry
  `(wordStart, wordEnd, tStart, tEnd)` in chunk coordinates as the plan asks.
- Punctuation is dropped from the timeline but still advances the offset cursor. Highlighting a
  full stop for 50 ms is noise.

## 4. Speed, honestly

RTF on the Air (M2, 16 GB), measured both in-process and over HTTP:

| Conditions | RTF |
|---|---|
| quiet box, warm | 0.20 |
| busy box (load 50, 11 GB swap) | 0.36 |
| busy box, over HTTP | 0.59 |

A 40-minute chapter is 8 minutes of synthesis when the Air is otherwise idle. The Air is *not*
always otherwise idle: it had `BTLEServer` pinning a core for 40 days, plus Ollama's embedding
server and a browser, with 11 GB of swap in use. That is a fact about the voice chain worth
keeping in view when setting the 500 ms health deadline and the circuit breaker.

## 5. The finding that was not on the list: it is not deterministic

Same text, same voice, same process, three runs:

```
run 0: pcm sha=19066a21e7585875  words=5  dur=1.9000
run 1: pcm sha=ed996e7a42b7e192  words=5  dur=1.9000
run 2: pcm sha=ce5e87b8c24e1142  words=5  dur=1.9000
```

Duration identical to four decimal places, word timings identical, waveform different. It is not
floating-point noise: `max |a - b|` is 0.138 against an RMS signal of 0.049, and forcing
`torch.set_num_threads(1)` does not help (0.080).

What this means, precisely:

- **Dedupe is unaffected.** D10 addresses a segment by `sha256(text + spec)`, never by a hash of
  the audio. Asking for the same sentence twice returns the same segment.
- **"Reproducible from text plus voice plus model" is false.** It is the stated reasoning behind
  D8 and it is why D9 had to supersede it. This is now measured rather than argued: a re-render
  is a *different recording*, not the same one again.
- **The trap in `AGENTS.md` is load-bearing.** "Never re-synthesise to fix a missing segment"
  now has evidence behind it. Pull it from R2.

## What this changed in the plan

- The voice box is a service we own, not the Kokoro-FastAPI container (D14).
- The Air's Kokoro is worth keeping: it gives word timings on a documented path and runs on
  Metal rather than CPU-in-Docker.
- The timings column for the two Macs in the voice chain moves from "advertised; verify at
  install" to "native, verified".
- D5 and D10 survive a real test: three segments concatenated frame-wise gave `afinfo` 8.808 s
  and frame arithmetic 8.808 s, exactly, with the timeline mapped into chapter coordinates.

## Still unpinned

The OpenRouter `hexgrad/kokoro-82m` response shape. It is the timing-less fallback, so X1 still
has to record what it returns, but nothing downstream depends on the answer being interesting.
