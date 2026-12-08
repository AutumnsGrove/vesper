#!/usr/bin/env python3
"""Which bracket vocabulary does drama-3 actually obey, if any.

Guessing `[emphasis]` and getting silence is not evidence that the model cannot
be directed; it is evidence that the guess was wrong. So: the same sentence with
a few plausible syntaxes, each measured against a plain control.

For each variant it reports whether the audio changed at all (byte hash), whether
the duration moved, and whether any tag leaked into the word list, which is the
thing that would silently break the read-along.
"""

from __future__ import annotations

import base64
import hashlib
import json
import pathlib
import sys
import time
import urllib.error
import urllib.request

OUT = pathlib.Path(__file__).parent
KEY_FILE = pathlib.Path.home() / ".config" / "vesper" / "openrouter.env"
MODEL = "fish-audio/drama-3"
VOICE = "7f92f8afb8ec43bf81429cc1c9199cb1"

BASE = "He read the letter twice. Then he read it again."

VARIANTS = [
    ("control", BASE),
    ("square-tag", "He read the letter twice. [laughing] Then he read it again."),
    ("paren-tag", "He read the letter twice. (laughing) Then he read it again."),
    ("angle-tag", "He read the letter twice. <laughing> Then he read it again."),
    ("colon-tag", "He read the letter twice. laughing: Then he read it again."),
    ("emph-tag", "He read the letter twice. [emphasis]Then he read it again."),
    ("whisper-tag", "He read the letter twice. [whispering]Then he read it again."),
]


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
    return json.loads(body)["data"].get("total_usage") or 0.0 if status == 200 else 0.0


def duration(data: bytes) -> float:
    v1 = [0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, None]
    v2 = [0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, None]
    rates = {3: [44100, 48000, 32000], 2: [22050, 24000, 16000], 0: [11025, 12000, 8000]}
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


def main() -> None:
    token = key()
    before = usage(token)
    rows = []

    for slug, text in VARIANTS:
        payload = {
            "model": MODEL,
            "input": text,
            "voice": VOICE,
            "response_format": "mp3",
            "timestamp_granularities": ["word"],
        }
        started = time.perf_counter()
        status, body = http("POST", "/audio/speech", payload, token)
        elapsed = round((time.perf_counter() - started) * 1000)
        if status != 200:
            print(f"{slug:12s} FAILED {status} {body[:120]}")
            continue

        document = json.loads(body)
        audio = base64.b64decode(document["audio"])
        path = OUT / f"tag-{slug}.mp3"
        path.write_bytes(audio)
        words = [w["text"] for w in document.get("words") or []]

        leaked = [w for w in words if any(c in w for c in "[]()<>")]
        rows.append(
            {
                "slug": slug,
                "text": text,
                "file": path.name,
                "hash": hashlib.md5(audio).hexdigest()[:10],
                "seconds": round(duration(audio), 3),
                "latency_ms": elapsed,
                "words": len(words),
                "leaked": leaked,
                "words_json": document.get("words") or [],
            }
        )
        print(
            f"{slug:12s} {rows[-1]['seconds']:6.3f}s  {len(words):2d} words  "
            f"{elapsed:5d}ms  leaked={leaked}  {rows[-1]['hash']}"
        )
        time.sleep(0.4)

    spent = usage(token) - before
    control = next((r for r in rows if r["slug"] == "control"), None)
    print(f"\ncontrol {control['seconds']}s {control['hash']}")
    for row in rows:
        if row["slug"] == "control":
            continue
        delta = row["seconds"] - control["seconds"]
        changed = row["hash"] != control["hash"]
        print(f"  {row['slug']:12s} audio changed={changed}  duration delta={delta:+.3f}s")

    total_seconds = sum(r["seconds"] for r in rows) or 0.001
    print(f"\nspent ${spent:.6f} for {total_seconds:.1f}s -> ${spent / total_seconds * 3600:,.2f}/hr")

    OUT.joinpath("tags.json").write_text(json.dumps(rows, indent=2))
    OUT.joinpath("tags.html").write_text(render(rows, spent, total_seconds))


def render(rows: list[dict], spent: float, total: float) -> str:
    cards = []
    for row in rows:
        timeline = json.dumps(
            [{"t": w["text"], "a": w["start"], "b": w["end"]} for w in row["words_json"]]
        )
        spans = " ".join(f'<span class="w">{w["text"]}</span>' for w in row["words_json"])
        cards.append(
            f"""
<section class="card" data-n="{row['file']}">
  <header><h2>{row['slug']}</h2>
    <p class="mono">{row['seconds']}s · {row['words']} words · {row['hash']}</p></header>
  <p class="src">{row['text']}</p>
  <audio controls preload="none" src="{row['file']}"></audio>
  <p class="text">{spans}</p>
  <script type="application/json" class="tl">{timeline}</script>
</section>"""
        )
    return (
        TEMPLATE.replace("{{CARDS}}", "\n".join(cards))
        .replace("{{SPENT}}", f"{spent:.6f}")
        .replace("{{HOUR}}", f"{spent / total * 3600:,.2f}")
    )


TEMPLATE = """<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>drama-3 tag vocabulary</title>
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
  .src { font: 500 12px/1.6 ui-monospace, monospace; color: #b3a897;
         background: #14120f; border-radius: .3rem; padding: .5rem .6rem; margin: .7rem 0; }
  audio { width: 100%; height: 34px; margin: 0 0 .9rem; }
  .text { margin: 0; font-size: 17px; line-height: 1.85; }
  .w { border-radius: .18em; padding: .04em 0; transition: background-color 80ms linear; }
  .w.now { background: #f2ede4; color: #14120f; }
</style></head><body>
<h1>drama-3 · which tag vocabulary obeys</h1>
<p class="lede">Same sentence, different bracket syntaxes, audio hash and duration against the
control. Spent <em>${{SPENT}}</em> here, about <em>${{HOUR}}</em> per audio-hour.</p>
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
