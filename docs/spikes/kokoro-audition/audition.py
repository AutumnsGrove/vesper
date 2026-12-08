#!/usr/bin/env python3
"""Kokoro, hard: every plausible narrator, and the text that breaks a voice.

Two pages, because they answer two different questions:

  voices.html        the same paragraph in each voice worth hearing, so one can
                     be picked by ear rather than by a grade table.
  stress.html        the sentences that expose a G2P: numbers, money, years,
                     abbreviations, initials, quotes inside quotes, and a
                     dash. Kokoro reads phonemes, not words, so what it does
                     with "1984" and "Dr." is a decision, not a detail.

It talks to the local voice box over HTTP so the audio it plays is the audio the
product will actually store.
"""

from __future__ import annotations

import base64
import json
import pathlib
import sys
import urllib.error
import urllib.request

OUT = pathlib.Path(__file__).parent
BOX = "http://127.0.0.1:8880"

PARAGRAPH = (
    "The Mole had been working very hard all the morning, spring-cleaning his little home. "
    "It was small wonder, then, that he suddenly flung down his brush on the floor, "
    'said "Bother!" and bolted out of the house.'
)

# The voices worth a listen: the graded favourites, a male or two, and one
# British, so the contrast is audible rather than academic.
VOICES = [
    ("af_heart", "af_heart · the default, grade A"),
    ("af_bella", "af_bella · grade A-"),
    ("af_nicole", "af_nicole · soft, often used for narration"),
    ("af_sarah", "af_sarah · steady"),
    ("af_sky", "af_sky · brighter"),
    ("am_michael", "am_michael · male, warm"),
    ("am_onyx", "am_onyx · male, deep"),
    ("am_fenrir", "am_fenrir · male, gravel"),
    ("bf_emma", "bf_emma · British female"),
    ("bm_george", "bm_george · British male"),
]

STRESS = [
    ("numbers", "He paid 4,250 dollars on the 3rd of March, in 1984."),
    ("money", "It cost £12.99, or about $16.40, which was not nothing in 1972."),
    ("abbrev", "Dr. Smith met Mr. Oakes at 5 p.m., not 5 a.m., on St. Swithin's Day."),
    ("initials", "The U.S.A. and the U.K. disagreed, as did J. R. R. Tolkien."),
    ("quotes", 'She said, "He said, \'Don\'t,\' and left." Then she left too.'),
    ("dash", "It was — as ever — too late, and the last bus had gone."),
    ("ellipsis", "He waited... and waited... and then, finally, nothing."),
    ("long", (
        "What follows is a deliberately long sentence, of the kind that fills the middle of a "
        "novel, in which a great many subordinate clauses, each with its own qualification, "
        "arrive in succession, so that the reader may lose the thread, and the narrator, who "
        "has only one breath to spend, must decide where to pause and where merely to continue."
    )),
]


def request(path: str, payload: dict) -> dict:
    req = urllib.request.Request(
        BOX + path,
        data=json.dumps(payload).encode(),
        headers={"Content-Type": "application/json"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(req, timeout=300) as response:
            return json.loads(response.read())
    except urllib.error.HTTPError as exc:
        return {"error": exc.read().decode("utf-8", "replace")[:200]}


def available() -> list[str]:
    with urllib.request.urlopen(BOX + "/v1/audio/voices", timeout=10) as response:
        return [v["id"] for v in json.loads(response.read())["voices"]]


def main() -> None:
    have = available()
    print(f"cached voices: {len(have)} {have}")

    wanted = [v for v, _ in VOICES if v in have]
    missing = [(v, label) for v, label in VOICES if v not in have]
    if missing:
        print("\nnot cached, skipping (warm them first):")
        for voice, label in missing:
            print(f"   {voice}  ({label})")

    rows = []
    for voice in wanted:
        result = request("/v1/audio/speech/timed", {"input": PARAGRAPH, "voice": voice})
        if "error" in result:
            print(f"{voice}: {result['error']}")
            continue
        audio = base64.b64decode(result["audio"])
        path = OUT / f"voice-{voice}.mp3"
        path.write_bytes(audio)
        rows.append(
            {
                "voice": voice,
                "label": dict(VOICES)[voice],
                "file": path.name,
                "seconds": result["duration_s"],
                "words": result["timings"],
                "text": PARAGRAPH,
            }
        )
        print(f"{voice:12s} {result['duration_s']:6.3f}s  {result['speak_ms']:5d}ms  {len(result['timings'])} words")

    OUT.joinpath("voices.json").write_text(json.dumps(rows, indent=2))
    OUT.joinpath("voices.html").write_text(render_voices(rows))
    print(f"== {OUT/'voices.html'}")

    stress_rows = []
    for slug, text in STRESS:
        result = request("/v1/audio/speech/timed", {"input": text, "voice": "af_heart"})
        if "error" in result:
            print(f"{slug}: {result['error']}")
            continue
        audio = base64.b64decode(result["audio"])
        path = OUT / f"stress-{slug}.mp3"
        path.write_bytes(audio)
        spoken = " ".join(w["text"] for w in result["timings"])
        stress_rows.append(
            {
                "slug": slug,
                "text": text,
                "file": path.name,
                "seconds": result["duration_s"],
                "speak_ms": result["speak_ms"],
                "words": result["timings"],
                "spoken": spoken,
                "dropped": [
                    w for w in text.replace("—", " ").split() if w not in spoken.split()
                ],
            }
        )
        print(f"{slug:10s} {result['duration_s']:6.3f}s  {len(result['timings']):3d} words")
        if stress_rows[-1]["dropped"]:
            print(f"   not in the timeline: {stress_rows[-1]['dropped']}")

    OUT.joinpath("stress.json").write_text(json.dumps(stress_rows, indent=2))
    OUT.joinpath("stress.html").write_text(render_stress(stress_rows))
    print(f"== {OUT/'stress.html'}")


def cards(rows, key_title, key_file, extra) -> str:
    out = []
    for row in rows:
        timeline = json.dumps(
            [{"t": w["text"], "a": w["t_start"], "b": w["t_end"]} for w in row["words"]]
        )
        spans = " ".join(f'<span class="w">{w["text"]}</span>' for w in row["words"])
        out.append(
            f"""
<section class="card" data-n="{row[key_file]}">
  <header><h2>{row[key_title]}</h2><p class="mono">{extra(row)}</p></header>
  <audio controls preload="none" src="{row[key_file]}"></audio>
  <p class="text">{spans}</p>
  <script type="application/json" class="tl">{timeline}</script>
</section>"""
        )
    return "\n".join(out)


def render_voices(rows) -> str:
    body = cards(
        rows,
        "label",
        "file",
        lambda r: f"{r['voice']} · {r['seconds']}s · {len(r['words'])} words",
    )
    return TEMPLATE.replace("{{TITLE}}", "Kokoro voices").replace(
        "{{LEDE}}",
        "The same paragraph in each voice worth hearing, served by the voice box on the Air. "
        "Pick by ear; the grade table only says which voice was trained hardest.",
    ).replace("{{CARDS}}", body)


def render_stress(rows) -> str:
    body = cards(
        rows,
        "slug",
        "file",
        lambda r: f"{r['slug']} · {r['seconds']}s · {r['speak_ms']}ms",
    )
    return TEMPLATE.replace("{{TITLE}}", "Kokoro, on the text that breaks a voice").replace(
        "{{LEDE}}",
        "Numbers, money, years, abbreviations, nested quotes, dashes, ellipses, and one very "
        "long sentence. Kokoro speaks phonemes, so whatever it decides here is what the reader "
        "will hear for every book.",
    ).replace("{{CARDS}}", body)


TEMPLATE = """<!doctype html>
<html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{TITLE}}</title>
<style>
  :root { color-scheme: dark; }
  body { margin: 0 auto; padding: 2rem 1.25rem 6rem; max-width: 52rem;
         background: #14120f; color: #f2ede4; font: 400 16px/1.6 ui-serif, Georgia, serif; }
  h1 { font-size: 1.1rem; margin: 0 0 .35rem; }
  .lede { color: #8d8477; font-size: .85rem; margin: 0 0 2rem; max-width: 42rem; }
  .card { border: 1px solid #2c2823; border-radius: .5rem; padding: 1.1rem 1.2rem;
          margin: 0 0 1rem; background: #1a1713; }
  h2 { font-size: 1rem; margin: 0 0 .2rem; }
  .mono { font: 500 11px/1.5 ui-monospace, monospace; color: #8d8477; margin: 0; }
  audio { width: 100%; height: 34px; margin: .8rem 0; }
  .text { margin: 0; font-size: 17px; line-height: 1.85; }
  .w { border-radius: .18em; padding: .04em 0; transition: background-color 80ms linear; }
  .w.now { background: #f2ede4; color: #14120f; }
</style></head><body>
<h1>{{TITLE}}</h1><p class="lede">{{LEDE}}</p>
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
