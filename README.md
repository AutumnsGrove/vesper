# Vesper

**A book that reads to you, and shows you where it is.**

Vesper turns anything you are reading into clean text, narrates it in a voice you chose, and moves a
highlight over each word as the audio plays, so you can read and listen at the same time.

It is a personal tool, not a service. One library, one reader, on a small box in the corner, reachable
over Tailscale.

**Status:** planning. There is no code yet. The plan is the deliverable, and it lives in
[PLAN.md](PLAN.md).

## Why

ElevenReader did exactly this and then put the good parts behind a subscription. The mechanism is
worth keeping: seeing a word and hearing it at the same time is what holds attention on a hard reading
day. The parser, the queue and the audio should be mine, and the voice engine should be swappable, so
that no plan change can take the reading away again.

## What it will be

- Any medium in: txt, markdown, a URL, an ePub, pasted text. PDF later, deliberately.
- Clean text out: site chrome, page numbers, running heads and hyphen breaks removed before anything
  is narrated.
- A voice from a chain: a free Kokoro box on the local network, then OpenRouter when that is asleep,
  then a local fallback.
- A cursor that tracks the audio word by word, and a tap on any word seeks to it.
- Resume across a phone, an iPad and a laptop.

## Running it

Nothing to run yet. When there is, it will be one Go binary with the frontend embedded, SQLite in
`./data`, and a `docker compose up`. See [PLAN.md](PLAN.md) for the shape and the build order.

## Layout

```
cmd/vesper/        thin entrypoint
internal/          the work: ingest, chunk, synth, align, store, serve
web/               SvelteKit, adapter-static, built into the binary
docs/              standards, testing, CI, spikes
PLAN.md            what and why, the intake sheet, the decisions log
```

## Licence

MIT. See [LICENSE](LICENSE).
