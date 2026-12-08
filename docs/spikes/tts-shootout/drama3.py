#!/usr/bin/env python3
"""Does a Fish Audio model let you direct the performance, and does anything
survive the trip?

Three deliveries of the same passage through `fish-audio/drama-3`:

  A  plain text, no direction at all                       (the control)
  B  inline stage directions in square brackets            (the tag channel)
  C  clean text plus the `instructions` field              (the sidecar channel)

Two things are being measured, and the second is the one that matters for a
read-along library:

  1. does the direction change the performance, or get read out loud;
  2. do the word timings still line up with the text we actually hold, after
     anything was stripped from it.

Cost is read from the account's total usage either side of the batch, because
`/api/v1/generation` does not reliably index TTS generations.
"""

from __future__ import annotations

import base64
import json
import pathlib
import sys
import time
import urllib.error
import urllib.request

OUT = pathlib.Path(__file__).parent
KEY_FILE = pathlib.Path.home() / ".config" / "vesper" / "openrouter.env"

PLAIN = (
    "The Mole had been working very hard all the morning, spring-cleaning his little home. "
    'It was small wonder, then, that he suddenly flung down his brush on the floor, said '
    '"Bother!" and bolted out of the house.'
)

TAGGED = (
    "The Mole had been working very hard all the morning, spring-cleaning his little home. "
    '[emphasis]It was small wonder, then, that he suddenly flung down his brush on the floor, '
    '[whispering]said "Bother!" [shouting]and bolted out of the house.'
)

INSTRUCTIONS = (
    "Narrate as a warm but slightly weary storyteller. Dry humour, unhurried. "
    "Give the quoted word a small lift, as if he is genuinely scandalised."
)


def key() -> str:
    for line in KEY_FILE.read_text().splitlines():
        if line.startswith("OPENROUTER_API_KEY="):
            return line.split("=", 1)[1].strip()
    sys.exit("no key")


def http(method: str, path: str, payload, token: str):
    request = urllib.request.Request(
        "https://openrouter.ai/api/v1" + path,
        data=json.dumps(payload).encode() if payload is not None else None,
        headers={"Authorization": f"Bearer {token}", "Content-Type": "application/json"},
        method=method,
    )
    try:
        with urllib.request.urlopen(request, timeout=240) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as exc:
        return exc.code, exc.read()


def usage(token: str) -> float:
    status, body = http("GET", "/credits", None, token)
    if status != 200:
        return 0.0
    return json.loads(body)["data"].get("total_usage") or 0.0


def frames(data: bytes) -> float:
    v1 = [0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, None]
    v2 = [0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, None]
    rates = {0b11: [44100, 48000, 32000], 0b10: [22050, 24000, 16000], 0b00: [11025, 12000, 8000]}
    i, total = 0, 0.0
    if data[:3] == b"ID3" and len(data) > 10:
        size = 0
        for byte in data[6:10]:
            size = (size << 7) | (byte & 0x7F)
        i = 10 + size
    while i + 4 <= len(data):
        header = int.from_bytes(data[i : i + 4], "big")
        if (header & 0xFFE00000) != 0xFFE00000:
            i += 1
            continue
        version, layer = (header >> 19) & 3, (header >> 17) & 3
        bi, ri, pad = (header >> 12) & 0xF, (header >> 10) & 3, (header >> 9) & 1
        if version == 1 or layer != 1 or bi in (0, 15) or ri == 3:
            i += 1
            continue
        bitrate = (v1 if version == 3 else v2)[bi]
        if bitrate is None:
            i += 1
            continue
        rate = rates[version][ri]
        samples = 1152 if version == 3 else 576
        length = (samples // 8) * bitrate * 1000 // rate + pad
        if length <= 4:
            i += 1
            continue
        total += samples / rate
        i += length
    return total


CASES = [
    ("a-plain", "A · plain", PLAIN, None),
    ("b-tagged", "B · inline tags", TAGGED, None),
    ("c-instructions", "C · instructions", PLAIN, INSTRUCTIONS),
]


def main() -> None:
    token = key()
    model = "fish-audio/drama-3"
    voice = "7f92f8afb8ec43bf81429cc1c9199cb1"

    before = usage(token)
    results = []
    for slug, label, text, instructions in CASES:
        payload = {
            "model": model,
            "input": text,
            "voice": voice,
            "response_format": "mp3",
            "timestamp_granularities": ["word"],
        }
        if instructions:
            payload["instructions"] = instructions

        started = time.perf_counter()
        status, body = http("POST", "/audio/speech", payload, token)
        elapsed = round((time.perf_counter() - started) * 1000)

        if status != 200:
            print(f"{label}: FAILED {status} {body[:200]}")
            continue

        document = json.loads(body)
        audio = base64.b64decode(document["audio"])
        path = OUT / f"drama3-{slug}.mp3"
        path.write_bytes(audio)
        seconds = frames(audio)

        words = document.get("words") or []
        spoken = " ".join(w["text"] for w in words)
        entry = {
            "label": label,
            "file": path.name,
            "text": text,
            "instructions": instructions,
            "seconds": round(seconds, 3),
            "latency_ms": elapsed,
            "words": words,
            "spoken": spoken,
            "kbps": round(path.stat().st_size * 8 / seconds / 1000) if seconds else None,
        }
        results.append(entry)

        # The question the library actually cares about: after the provider did
        # whatever it did with the tags, does its word list still describe the
        # text we are holding?
        covers = spoken.strip() == text.strip()
        print(f"\n{label}: {entry['seconds']}s  {elapsed}ms  {len(words)} words")
        print(f"   timings describe our text exactly: {covers}")
        if not covers:
            missing = [w for w in text.split() if w not in spoken]
            extra = [w for w in spoken.split() if w not in text]
            print(f"   words in our text that timings omit: {len(missing)} {missing[:8]}")
            print(f"   words in timings we do not have   : {len(extra)} {extra[:8]}")

    after = usage(token)
    spent = after - before
    OUT.joinpath("drama3.json").write_text(json.dumps(results, indent=2))
    OUT.joinpath("drama3.html").write_text(render(results, spent))
    print(f"\nspent ${spent:.6f} across {len(results)} clips")
    print(f"== {OUT/'drama3.html'}")


def render(results: list[dict], spent: float) -> str:
    cards = []
    for entry in results:
        words = entry["words"]
        timeline = json.dumps([{"t": w["text"], "a": w["start"], "b": w["end"]} for w in words])
        spans = " ".join(f'<span class="w">{w["text"]}</span>' for w in words) or entry["text"]
        hour = (spent / max(sum(r["seconds"] for r in results), 0.001)) * 3600
        cards.append(
            f"""
<section class="card" data-n="{entry['file']}">
  <header><h2>{entry['label']}</h2>
    <p class="mono">{entry['seconds']}s · {entry['latency_ms']} ms · {entry['kbps']} kbps ·
    {len(words)} words timed</p></header>
  <audio controls preload="none" src="{entry['file']}"></audio>
  <p class="text">{spans}</p>
  <script type="application/json" class="tl">{timeline}</script>
</section>"""
        )
    return (
        TEMPLATE.replace("{{CARDS}}", "\n".join(cards))
        .replace("{{SPENT}}", f"{spent:.6f}")
        .replace("{{HOUR}}", f"{hour:,.2f}")
    )


TEMPLATE = """<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>drama-3 · directing the performance</title>
<style>
  :root { color-scheme: dark; }
  body { margin: 0 auto; padding: 2rem 1.25rem 6rem; max-width: 52rem;
         background: #14120f; color: #f2ede4; font: 400 16px/1.6 ui-serif, Georgia, serif; }
  h1 { font-size: 1.1rem; margin: 0 0 .35rem; }
  .lede { color: #8d8477; font-size: .85rem; margin: 0 0 2rem; max-width: 42rem; }
  .lede em { color: #c9c0b2; font-style: normal; }
  .card { border: 1px solid #2c2823; border-radius: .5rem; padding: 1.1rem 1.2rem;
          margin: 0 0 1rem; background: #1a1713; }
  h2 { font-size: 1rem; margin: 0 0 .2rem; }
  .mono { font: 500 11px/1.5 ui-monospace, monospace; color: #8d8477; margin: 0; }
  audio { width: 100%; height: 34px; margin: .8rem 0; }
  .text { margin: 0; font-size: 17px; line-height: 1.85; }
  .w { border-radius: .18em; padding: .04em 0; transition: background-color 80ms linear; }
  .w.now { background: #f2ede4; color: #14120f; }
</style></head><body>
<h1>drama-3: can you direct the performance?</h1>
<p class="lede">Three takes: plain, inline bracket tags, and the <em>instructions</em> field.
If a tag is spoken aloud you will hear it. Spent <em>${{SPENT}}</em> on this batch, about
<em>${{HOUR}}</em> per audio-hour.</p>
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
