# Voice box

Kokoro on the Air, speaking the OpenAI audio shape, with the word timings the
model already knows. This is the first entry in Vesper's voice chain and the
only one that returns timings without deriving them.

It is a separate process on a separate machine from the app itself. The Vesper
binary stays one Go binary on the potato; this runs on whichever Mac is awake.

## Why not Kokoro-FastAPI

Kokoro-FastAPI speaks the OpenAI shape and ships `/health`, but its per-word
timings live on `POST /dev/captioned_speech`, a debug endpoint with
undocumented field names, and the container is CPU-only on arm64. Kokoro's own
duration predictor already produces per-token start and end times; this service
exposes them on a documented path and runs on Metal.

## Run

As a service on the Mac that owns it (the Air):

```bash
voicebox/deploy/install.sh            # build the deployed copy, install, start, wait for /health
voicebox/deploy/install.sh --status   # job state and /health
voicebox/deploy/install.sh --restart  # stop and start, keeping the install
voicebox/deploy/install.sh --uninstall
```

That is the normal way to run it. The installer builds a deployed copy at
`~/Vesper/voicebox` with its own venv, installs a LaunchAgent at
`~/Library/LaunchAgents/com.autumn.vesper-voicebox.plist`, and starts it at login. The log
is `~/Library/Logs/vesper-voicebox.log`. `make voicebox-install` from the repository root does
the same thing.

For development, the checkout's venv is enough and nothing is installed:

```bash
cd voicebox
uv venv --python 3.13
uv pip install -e '.[dev]'
.venv/bin/vesper-voicebox --host 127.0.0.1 --port 8880
```

Bind loopback and put it on the tailnet with `tailscale serve`; a voice box that listens on `0.0.0.0`
is a voice box that will one day be found. The Air serves it at
`https://autumns-macbook-air-2.taild95077.ts.net:8880` (tailnet only, TLS from Tailscale), which is
what `VESPER_TTS_URL` will point at.

**A second Mac.** The installer is the same and the port is the same. The mini came up on 2026-12-11 as
`https://mini.taild95077.ts.net:8880` with the same `tailscale serve` line, and `VESPER_TTS_URL` lists both,
Air first (`docs/spikes/2026-12-11-mini-voicebox.md`). One difference is worth knowing: the installer builds
its venv at `~/Vesper/voicebox/.venv`, so a checkout needs its own `uv venv --python 3.13 && uv pip install -e
'.[dev]'` before `make voicebox-test` will run there.

## Why the service is deployed to ~/Vesper, not run from the checkout

macOS protects `~/Documents`, `~/Desktop` and `~/Downloads`, and a launchd job is not a terminal. A job
started from the development checkout cannot read its own venv (`Operation not permitted:
.venv/pyvenv.cfg`) even though the identical command works when run by hand. So the installer copies
the package into a venv at `~/Vesper/voicebox` — outside the protected folders — and installs it
non-editably; an editable install would leave a `.pth` pointing back into `~/Documents`.

Two smaller things the installer does because launchd will not:

- **Warmer.** launchd gives a job `PATH=/usr/bin:/bin:/usr/sbin:/sbin`. spaCy fetches its English
  model on first use by finding a pip or a uv, and with neither on that PATH it calls `sys.exit(1)`.
  So the installer runs the box once in your shell's environment, waits for the model to load, and
  stops it. The service then starts with nothing left to fetch. (`/health` now reports `error` with
  the reason for a failure like this instead of saying `loading` forever.)
- **`ProcessType: Standard`.** `Background` is the polite choice for a server and it starved the model
  load badly enough that `/health` stopped answering. Standard loads in the same ~13 s as a terminal
  run.

`launchd` does not rotate the log. It is small (one INFO line per request), and a rotation is not worth
a dependency until it is not.

## Endpoints

| Method | Path | What it is |
|---|---|---|
| GET | `/health` | `status`, `version`, `model`, cached voice count. Never touches the model. |
| GET | `/v1/models` | OpenAI list shape |
| GET | `/v1/audio/voices` | the voices that are **cached**, not merely available |
| POST | `/v1/audio/speech` | OpenAI shape, audio bytes |
| POST | `/v1/audio/speech/timed` | same audio, base64, plus `timings` |

### `POST /v1/audio/speech`

```json
{"model": "kokoro-82m", "input": "The curb was wet.", "voice": "af_heart",
 "response_format": "mp3", "speed": 1.0}
```

Returns `audio/mpeg`. `speed` is accepted and ignored: audio is always
synthesised at 1.0x and the player scales playback (D6). `response_format` takes
`mp3` or `wav`.

### `POST /v1/audio/speech/timed`

Same request. Returns:

```json
{
  "model": "kokoro-82m", "engine": "kokoro", "voice": "af_heart",
  "format": "mp3", "sample_rate": 24000, "channels": 1, "bitrate_kbps": 128,
  "duration_s": 1.888, "speak_ms": 410,
  "text": "The curb was wet.",
  "audio": "<base64 mp3>",
  "timings": [
    {"text": "The",  "start": 0,  "end": 3,  "t_start": 0.25,  "t_end": 0.35},
    {"text": "curb", "start": 4,  "end": 8,  "t_start": 0.35,  "t_end": 0.688},
    {"text": "was",  "start": 9,  "end": 12, "t_start": 0.688, "t_end": 0.863},
    {"text": "wet",  "start": 13, "end": 16, "t_start": 0.863, "t_end": 1.387}
  ]
}
```

`start` and `end` are character offsets into the `text` field, which is the
request `input` echoed back. They are the coordinates Vesper's canonical text
model uses, so the caller never has to re-derive which word a timestamp
belongs to.

Timings are **native**: they come from the model's duration predictor, not from
a forced alignment or a syllable estimate. `derived: false` in Vesper's schema.

## The two things the chapter assembler depends on

`mp3.py` writes constant-bitrate 128 kbps mono MPEG-2 Layer III at 24 kHz, with
no Xing/Info frame. That is not a style preference:

- a Xing header indexes one file, so it becomes a lie the moment the frames are
  appended to a chapter;
- `duration_seconds` measures real frame headers instead of trusting a declared
  length, because the chapter timeline is built from the durations it actually
  got.

Segments can be concatenated frame-wise and the result stays valid audio
(D5, D10). There is a test for exactly that.

## Known limits

- One model, one lock. Requests queue. At RTF 0.2 on an idle Air, 0.36 on a busy
  one, that is cheaper than a second copy of the weights.
- A voice has to be cached before it can be used. A fetch mid-chapter would
  block a whole chapter on the network. `/v1/audio/voices` reports the cache.
- **Synthesis is not deterministic.** The same text and voice give the same
  duration and the same timings but a different waveform, run to run. Dedupe is
  fine because Vesper addresses a segment by `sha256(text + spec)` and never by
  a hash of the audio, but a re-render is a *different recording*, not the same
  one again. That is the measured reason the vault keeps everything (D9).
- `mlx-audio` is not used here: its `Kokoro-82M-8bit` port fails to load under
  0.4.1 (weight shape mismatch) and its server drops timings.

Measured on the Air (M2, 16 GB), warm, one sentence at a time:

| | |
|---|---|
| 11-word sentence, 3.6 s of audio | 0.9 to 1.0 s to synthesise, 59 KB of MP3 |
| RTF, idle box | 0.20 |
| RTF, box under load | 0.36 |
| cold start to `/health` ok | 13 s, answering `loading` throughout |
| three segments concatenated | `afinfo` 8.808 s, frame arithmetic 8.808 s |
