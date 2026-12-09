# Vesper

**A book that reads to you, and shows you where it is.**

Vesper turns anything you are reading into clean text, narrates it in a voice you chose, and moves a
highlight over each word as the audio plays, so you can read and listen at the same time.

It is a personal tool, not a service. One library, one reader, on a small box in the corner, reachable
over Tailscale.

**Status:** stage 3, the data layer. CI publishes the image, the box pulls it by digest, a host-side
watcher moves it to a new digest and rolls back when the new one is not healthy, and `tailscale serve` is
the way in from the tailnet. SQLite opens, migrates and snapshots itself, and `vesper doctor` reports on
the installation. The binary still serves a placeholder page and a `/healthz`; the reading pane is the
next thing built. `PLAN.md` is the source of truth for what and why.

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

```bash
make check     # everything CI requires
make build     # the frontend, embedded, into bin/vesper
make run       # 127.0.0.1:8900
```

On the box it is a container instead: `deploy/install.sh` pulls the image CI published and starts it on
`127.0.0.1:8900` behind `tailscale serve` (`docs/INSTALL.md`). After that, `sudo systemctl start
vesper-update.service` moves it to whatever CI published last, and puts the previous one back if the new
one is not healthy (`docs/UPDATE.md`).

The frontend is a SvelteKit app built with `adapter-static` and carried inside the binary, so there is
no Node at runtime and no second process. `make check` is the command to remember; `docs/BUILD.md` has
the rest.

## Layout

```
cmd/vesper/        thin entrypoint: flags, signals, the loopback refusal
internal/          the work: text (the canonical string and its spoken sidecar), serve today;
                   ingest, chunk, synth, align and store as they arrive
web/               SvelteKit, adapter-static, built into the binary
docs/              build, standards, testing, CI, install, update, spikes
scripts/           repository scripts, each with a test beside it
deploy/            the installer for the box, and the update watcher in deploy/watcher/
voicebox/          the Kokoro service for the Air, a separate program on a separate machine
Dockerfile         the image CI publishes; the box never builds one
docker-compose.yml  what runs on the potato
PLAN.md            what and why, the intake sheet, the decisions log
```

## Licence

MIT. See [LICENSE](LICENSE).
