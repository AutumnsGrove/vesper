#!/usr/bin/env python3
"""Shootout: the same paragraph through every plausible OpenRouter voice.

Not product code. It answers four questions per model, because the answers
decide whether a model can hold a read-along at all:

  1. does it return word timings, or a silent no;
  2. what does it cost per audio-hour, measured from the charge;
  3. what encoding does it actually produce (they disagree, loudly);
  4. what does it sound like next to af_heart.

It writes a page with one audio element and one live highlight per model, so a
model without timings fails visibly instead of in a footnote.
"""

from __future__ import annotations

import base64
import json
import pathlib
import re
import sys
import time
import urllib.error
import urllib.request

OUT = pathlib.Path(__file__).parent
KEY_FILE = pathlib.Path.home() / ".config" / "vesper" / "openrouter.env"

PARAGRAPH = (
    "The Mole had been working very hard all the morning, spring-cleaning his little home. "
    "It was small wonder, then, that he suddenly flung down his brush on the floor, "
    'said "Bother!" and "O blow!", and bolted out of the house.'
)

# The field, not a top-N: every row is a real option for long-form narration and
# the spread in price is the point.
MODELS = [
    ("hexgrad/kokoro-82m", "Kokoro 82M", "the baseline, and ours is free"),
    ("bytedance-seed/seed-tts-3-0", "Seed TTS 3.0", "cheap, also claims timings"),
    ("bytedance-seed/seed-audio-1-5", "Seed Audio 1.5", "successor, newer"),
    ("elevenlabs/eleven-v3", "ElevenLabs v3", "the audiobook reference"),
    ("elevenlabs/eleven-v4", "ElevenLabs v4", "premium, priced like it"),
    ("elevenlabs/eleven-flash-v2.5", "ElevenLabs Flash 2.5", "cheap end, same family"),
    ("minimax/speech-2.8-hd", "MiniMax 2.8 HD", "built for long-form"),
    ("canopylabs/orpheus-3b-0.1-ft", "Orpheus 3B", "open weights, story-tuned"),
    ("fish-audio/s2-pro", "Fish Audio S2 Pro", "flagged as free right now"),
    ("fish-audio/s2.1-pro", "Fish Audio S2.1 Pro", "newer, same family"),
    ("deepgram/aura-2", "Deepgram Aura 2", "production voice, fast"),
    ("mistralai/voxtral-mini-tts-3-0", "Voxtral Mini TTS", "Mistral's small one"),
    ("qwen/qwen3-tts-1.7b", "Qwen3 TTS 1.7B", "small and cheap"),
    ("microsoft/mai-voice-2", "MAI Voice 2", "Microsoft's current one"),
]

# Providers that do not publish an enum need a real id. These are stable.
EXPLICIT_VOICES = {
    "elevenlabs/eleven-v3": ["21m00Tcm4TlvDq8ikWAM", "EXAVITQu4vr4xnSDxMaL"],
    "elevenlabs/eleven-v4": ["21m00Tcm4TlvDq8ikWAM", "EXAVITQu4vr4xnSDxMaL"],
    "elevenlabs/eleven-flash-v2.5": ["21m00Tcm4TlvDq8ikWAM", "EXAVITQu4vr4xnSDxMaL"],
    # Fish wants a reference id, not a name. This one is its default.
    "fish-audio/s2-pro": ["7f92f8afb8ec43bf81429cc1c9199cb1"],
    "fish-audio/s2.1-pro": ["7f92f8afb8ec43bf81429cc1c9199cb1"],
}

PREFERRED_VOICE = re.compile(
    r"^(af_heart|af_bella|bf_emma|am_michael|aura-2-thalia-en|"
    r"en[-_]US[-_].*|.*_en.*)$",
    re.IGNORECASE,
)


def token() -> str:
    for line in KEY_FILE.read_text().splitlines():
        if line.startswith("OPENROUTER_API_KEY="):
            return line.split("=", 1)[1].strip()
    sys.exit(f"no OPENROUTER_API_KEY in {KEY_FILE}")


def http(method: str, path: str, payload: dict | None, token: str):
    request = urllib.request.Request(
        "https://openrouter.ai/api/v1" + path,
        data=json.dumps(payload).encode() if payload is not None else None,
        headers={"Authorization": f"Bearer {token}", "Content-Type": "application/json"},
        method=method,
    )
    try:
        with urllib.request.urlopen(request, timeout=240) as response:
            return response.status, response.read(), dict(response.headers)
    except urllib.error.HTTPError as exc:
        return exc.code, exc.read(), dict(exc.headers or {})


def catalogue(token: str) -> dict[str, dict]:
    """Voice options and formats straight from the model record.

    The catalogue carries `voice` as an enum with every id, which is a better
    source than guessing and far better than a 400 telling us the list.
    """
    status, body, _ = http("GET", "/audio/speech/models", None, token)
    if status != 200:
        return {}
    out = {}
    for model in json.loads(body)["data"]:
        speech = next((m for m in model["output_modalities"] if m["type"] == "speech"), {})
        params = speech.get("supported_parameters") or {}
        out[model["id"]] = {
            "voices": (params.get("voice") or {}).get("values") or [],
            "formats": (params.get("response_format") or {}).get("values") or ["mp3"],
        }
    return out


def pick_voice(model: str, spec: dict, token: str) -> str | None:
    offered = spec.get("voices") or []
    if offered:
        for candidate in offered:
            if PREFERRED_VOICE.match(candidate):
                return candidate
        return offered[0]

    for candidate in EXPLICIT_VOICES.get(model, []):
        status, body, _ = http(
            "POST",
            "/audio/speech",
            {
                "model": model,
                "input": "Hello.",
                "voice": candidate,
                "response_format": (spec.get("formats") or ["mp3"])[0],
            },
            token,
        )
        if status == 200:
            return candidate
    return None


def frames_and_seconds(data: bytes) -> tuple[int, float, dict[int, int]]:
    """Parse MP3 frame headers properly.

    Providers do not agree on an encoding: Kokoro gives MPEG-2 at 24 kHz and 576
    samples per frame, ElevenLabs gives MPEG-1 at 44.1 kHz and 1152, and either
    may prefix an ID3 tag. Assuming one halves or doubles the duration.
    """
    v1 = [0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, None]
    v2 = [0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, None]
    rates = {0b11: [44100, 48000, 32000], 0b10: [22050, 24000, 16000], 0b00: [11025, 12000, 8000]}

    i = 0
    if data[:3] == b"ID3" and len(data) > 10:
        size = 0
        for byte in data[6:10]:
            size = (size << 7) | (byte & 0x7F)
        i = 10 + size

    count = 0
    seconds = 0.0
    bitrates: dict[int, int] = {}
    while i + 4 <= len(data):
        header = int.from_bytes(data[i : i + 4], "big")
        if (header & 0xFFE00000) != 0xFFE00000:
            i += 1
            continue
        version = (header >> 19) & 0b11
        layer = (header >> 17) & 0b11
        bitrate_index = (header >> 12) & 0xF
        rate_index = (header >> 10) & 0b11
        padding = (header >> 9) & 0x1
        if version == 0b01 or layer != 0b01 or bitrate_index in (0, 15) or rate_index == 0b11:
            i += 1
            continue
        bitrate = (v1 if version == 0b11 else v2)[bitrate_index]
        rate = rates[version][rate_index]
        if bitrate is None:
            i += 1
            continue
        samples = 1152 if version == 0b11 else 576
        length = (samples // 8) * bitrate * 1000 // rate + padding
        if length <= 4:
            i += 1
            continue
        count += 1
        seconds += samples / rate
        bitrates[bitrate] = bitrates.get(bitrate, 0) + 1
        i += length
    return count, seconds, bitrates


def charge(headers: dict, token: str) -> float | None:
    gen = next((v for k, v in headers.items() if k.lower() == "x-generation-id"), None)
    if not gen:
        return None
    for attempt in range(3):
        status, body, _ = http("GET", f"/generation?id={gen}", None, token)
        if status == 200:
            return json.loads(body).get("data", {}).get("usage")
        time.sleep(2 + attempt * 2)
    return None


def run(models, token: str, specs: dict[str, dict]) -> list[dict]:
    results = []
    for model, label, note in models:
        print(f"\n== {label}  ({model})")
        spec = specs.get(model, {})
        entry = {
            "model": model,
            "label": label,
            "note": note,
            "ok": False,
            "error": None,
            "words": [],
            "cost": None,
            "latency_ms": None,
            "audio_s": None,
            "kbps": None,
            "vbr": None,
            "file": None,
            "voice": None,
            "timings": "word",
        }

        voice = pick_voice(model, spec, token)
        entry["voice"] = voice
        if voice is None:
            print("   no usable voice")
            entry["error"] = "no usable voice"
            results.append(entry)
            continue

        fmt = (spec.get("formats") or ["mp3"])[0]
        payload = {
            "model": model,
            "input": PARAGRAPH,
            "voice": voice,
            "response_format": fmt,
            "timestamp_granularities": ["word"],
        }

        started = time.perf_counter()
        status, body, headers = http("POST", "/audio/speech", payload, token)
        elapsed = (time.perf_counter() - started) * 1000

        if status == 404 and b"timestamp_granularities" in body:
            print("   no word timings; retrying without them")
            entry["timings"] = "none"
            payload.pop("timestamp_granularities", None)
            started = time.perf_counter()
            status, body, headers = http("POST", "/audio/speech", payload, token)
            elapsed = (time.perf_counter() - started) * 1000

        audio = None
        if status == 200 and headers.get("Content-Type", "").startswith("application/json"):
            document = json.loads(body)
            entry["words"] = document.get("words") or []
            audio = base64.b64decode(document["audio"]) if document.get("audio") else None
            # The word list follows the base64 audio, so it is never in the
            # first few KB. Presence of words is the only honest test.
            entry["timings"] = "word" if entry["words"] else "none"
        elif status == 200:
            audio = body
            entry["timings"] = "none"

        if status != 200 or audio is None:
            detail = body[:200].decode("utf-8", "replace")
            print(f"   FAILED {status}: {detail}")
            entry["error"] = f"{status}: {detail}"
            results.append(entry)
            continue

        path = OUT / f"{model.replace('/', '_')}.{fmt}"
        path.write_bytes(audio)
        _, seconds, bitrates = frames_and_seconds(audio) if fmt == "mp3" else (0, 0.0, {})

        entry.update(
            ok=True,
            file=path.name,
            latency_ms=round(elapsed),
            audio_s=round(seconds, 3) or None,
            kbps=round(path.stat().st_size * 8 / seconds / 1000) if seconds else None,
            vbr=len(bitrates) if fmt == "mp3" else None,
        )
        entry["cost"] = charge(headers, token)

        print(
            f"   ok  {entry['audio_s']}s  {entry['latency_ms']}ms  "
            f"{len(entry['words'])} words  {entry['kbps']} kbps avg  "
            f"{entry['vbr']} bitrates  cost={entry['cost']}"
        )
        results.append(entry)
        time.sleep(0.5)
    return results


def per_hour(entry: dict) -> str:
    if entry.get("cost") is None or not entry.get("audio_s"):
        return "n/a"
    value = entry["cost"] / entry["audio_s"] * 3600
    return f"${value:,.4f}" if value < 0.01 else f"${value:,.2f}"


def render(results: list[dict]) -> str:
    cards = []
    for index, entry in enumerate(results):
        if not entry["ok"]:
            cards.append(
                f'<section class="card bad"><h2>{entry["label"]}</h2>'
                f'<p class="mono">{entry["model"]}</p>'
                f'<p class="err">{entry["error"]}</p></section>'
            )
            continue
        timed = len(entry["words"])
        timeline = json.dumps(
            [{"t": w["text"], "a": w["start"], "b": w["end"]} for w in entry["words"]]
        )
        words = " ".join(
            f'<span class="w">{w["text"]}</span>' for w in entry["words"]
        ) or PARAGRAPH
        cls = "yes" if entry["timings"] == "word" else "no"
        cards.append(
            f"""
<section class="card" data-n="{index}">
  <header><h2>{entry["label"]}</h2>
    <p class="mono">{entry["model"]} · <span class="note">{entry["note"]}</span></p></header>
  <dl>
    <div><dt>per hr</dt><dd>{per_hour(entry)}</dd></div>
    <div><dt>latency</dt><dd>{entry["latency_ms"]} ms</dd></div>
    <div><dt>audio</dt><dd>{entry["audio_s"]} s</dd></div>
    <div><dt>bitrate</dt><dd>{entry["kbps"]} kbps</dd></div>
    <div><dt>timings</dt><dd class="{cls}">{entry["timings"]}</dd></div>
    <div><dt>voice</dt><dd class="tiny">{entry["voice"]}</dd></div>
  </dl>
  <audio controls preload="none" src="{entry["file"]}"></audio>
  <p class="text">{words}</p>
  <script type="application/json" class="tl">{timeline}</script>
</section>"""
        )
    ok = sum(1 for r in results if r["ok"])
    timed = sum(1 for r in results if r["ok"] and r["timings"] == "word")
    return (
        TEMPLATE.replace("{{CARDS}}", "\n".join(cards))
        .replace("{{COUNT}}", str(len(results)))
        .replace("{{OK}}", str(ok))
        .replace("{{TIMED}}", str(timed))
    )


def main() -> None:
    key = token()
    only = sys.argv[1:]
    models = [m for m in MODELS if not only or any(o in m[0] for o in only)]
    specs = catalogue(key)
    results = run(models, key, specs)
    OUT.joinpath("index.html").write_text(render(results))
    OUT.joinpath("results.json").write_text(json.dumps(results, indent=2))
    spent = sum(r["cost"] or 0 for r in results)
    print(f"\n== {OUT/'index.html'}   spent ${spent:.5f}")


TEMPLATE = """<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>TTS shootout</title>
<style>
  :root { color-scheme: dark; }
  * { box-sizing: border-box; }
  body { margin: 0 auto; padding: 2rem 1.25rem 6rem; max-width: 54rem;
         background: #14120f; color: #f2ede4; font: 400 16px/1.6 ui-serif, Georgia, serif; }
  h1 { font-size: 1.1rem; margin: 0 0 .35rem; }
  .lede { color: #8d8477; font-size: .85rem; margin: 0 0 2rem; max-width: 44rem; }
  .lede em { color: #c9c0b2; font-style: normal; }
  .card { border: 1px solid #2c2823; border-radius: .5rem; padding: 1.1rem 1.2rem;
          margin: 0 0 1rem; background: #1a1713; }
  .card.bad { border-color: #4a2d2d; background: #1d1615; }
  h2 { font-size: 1rem; margin: 0 0 .2rem; }
  .mono { font: 500 11.5px/1.5 ui-monospace, SFMono-Regular, monospace; color: #8d8477; margin: 0; }
  .note { color: #6d655b; }
  dl { display: flex; flex-wrap: wrap; gap: .35rem 1.3rem; margin: .9rem 0; }
  dl div { display: flex; gap: .4rem; align-items: baseline; }
  dt { font: 500 9.5px/1 ui-monospace, monospace; letter-spacing: .07em;
       text-transform: uppercase; color: #6d655b; }
  dd { margin: 0; font: 500 12.5px/1 ui-monospace, monospace; }
  dd.tiny { font-size: 11px; color: #8d8477; }
  dd.yes { color: #86c98f; } dd.no { color: #cf8a8a; }
  audio { width: 100%; height: 34px; margin: 0 0 .9rem; }
  .text { margin: 0; font-size: 17px; line-height: 1.85; }
  .w { border-radius: .18em; padding: .04em 0; transition: background-color 80ms linear; }
  .w.now { background: #f2ede4; color: #14120f; }
  .err { font: 500 11.5px/1.5 ui-monospace, monospace; color: #cf8a8a; margin: .5rem 0 0;
         word-break: break-word; }
</style></head><body>
<h1>One paragraph, {{COUNT}} voices</h1>
<p class="lede">{{OK}} answered, <em>{{TIMED}}</em> with word timings. Same text, same request,
with <em>timestamp_granularities: ["word"]</em>. Press play on any card: the highlight shows
whether that model can hold a read-along, and the price per hour is measured from the charge,
not a pricing page.</p>
{{CARDS}}
<script>
let playing = null;
for (const card of document.querySelectorAll('.card[data-n]')) {
  const audio = card.querySelector('audio');
  const tl = JSON.parse(card.querySelector('.tl').textContent);
  const spans = [...card.querySelectorAll('.w')];
  if (!tl.length || tl.length !== spans.length) continue;
  let current = -1;
  function tick() {
    if (playing !== audio) return;
    const t = audio.currentTime;
    let lo = 0, hi = tl.length - 1, found = -1;
    while (lo <= hi) { const m = (lo + hi) >> 1;
      if (tl[m].a <= t) { found = m; lo = m + 1; } else hi = m - 1; }
    if (found >= 0 && t > tl[found].b) found = -1;
    if (found !== current) {
      if (current >= 0) spans[current]?.classList.remove('now');
      if (found >= 0) spans[found]?.classList.add('now');
      current = found;
    }
    requestAnimationFrame(tick);
  }
  audio.addEventListener('play', () => {
    playing = audio;
    for (const other of document.querySelectorAll('audio')) if (other !== audio) other.pause();
    requestAnimationFrame(tick);
  });
  audio.addEventListener('seeked', () => {
    current = -1; spans.forEach(s => s.classList.remove('now')); });
}
</script>
</body></html>
"""


if __name__ == "__main__":
    main()
