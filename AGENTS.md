# AGENTS.md

Hard constraints for anyone working in this repo, human or agent. `PLAN.md` is the source of truth for
**what** and **why**; this file is the short list of things that must not be violated. If the two
disagree, `PLAN.md` wins and this file gets corrected in the same commit.

## Read order

1. `PLAN.md`: the intake sheet, the canonical text model, the voice chain, the decisions log D1–D18
2. This file
3. `homelab/docs/project-start.md` in the homelab repo, for the house shape
4. `docs/BUILD.md` (the tree and the toolchain), then `docs/STANDARDS.md`, `docs/TESTING.md`,
   `docs/CI.md`, `docs/INSTALL.md` and `docs/UPDATE.md`

## The invariants

- **One Go binary.** SvelteKit built with `adapter-static` and embedded via `go:embed`. No Node at
  runtime, no reverse proxy, no second process.
- **`CGO_ENABLED=0`.** SQLite is `modernc.org/sqlite`, never `mattn/go-sqlite3`.
- **Loopback only.** `127.0.0.1:8900`, behind `tailscale serve`. Never `0.0.0.0`. In the container that
  means `network_mode: host`, not a published port: a mapping would make the process bind `0.0.0.0`
  inside the container.
- **`Tailscale-User-Login` is required** on everything except `/healthz`. This is a private reading
  library.
- **`/healthz` returns exactly two fields**, `status` and `version`, and never waits on a database, a
  synthesis job or a lock.
- **One normalised text string per document.** Every position in the system is an offset into it.
  There is no second coordinate space, anywhere.
- **Timestamps are catalogue data, not code paths.** A model gets a row with `word`, `char` or `none`.
  Never branch on a model name.
- **Audio is always synthesised at 1.0×.** Speed is `playbackRate` in the player, never a re-synthesis.
- **Audio is disposable, text is not.** Anything in `data/audio/` may be deleted and rebuilt.
- **The box never compiles.** CI publishes a multi-arch image; the box pulls a digest.
- **The app never updates itself.** It writes a request file; a host-side systemd oneshot does the
  pull, the snapshot, the recreate and the rollback.
- **No secrets in the repo, a log, a fixture or a test.** Not even synthetic ones that look real.
- **No third-party font, icon or script at runtime.** Bundled or absent.
- **Audio is never sent to a provider that is not in the config.** The only outbound hosts are the
  voice box on the tailnet and `openrouter.ai`, both documented in the homelab service doc, plus, only
  when she asks for it, the one URL she pasted, fetched under the SSRF bounds in `docs/API.md`.

## UI copy

No em dashes, no emojis. Second person, present tense, plain words. The reading pane is the product;
every other screen is in service of it.

`mockups/` is the UI spec (`PLAN.md` D26). Build the player to match it, keep every control at least
44 px, and change the mockup in the same pull request as any deviation from it. The UI never names a
machine, and the highlight pill color is a setting, never a constant.

## Git

- Conventional Commits, lowercase type, present tense, imperative, under 50 characters, no full stop.
- Small commits, one logical change each, tests in the same commit, docs in the same commit as the code
  that made them true.
- Commit as `Autumn Brown <autumn@grove.place>`.
- Branch from `main`, one pull request per piece. Never rewrite published history, never `--no-verify`.
- Never commit build output, `web/build/` contents, secrets or the real `.env`.

## Commands

```bash
make check          # everything CI requires: fmt, vet, lint, test -race, nocgo, scripts, web check
make check-fast     # the pre-commit subset: fmt, vet, the Go tests
make build          # the binary with the frontend embedded, into bin/vesper
make run            # run from source on 127.0.0.1:8900
make web            # the frontend alone, into web/build
make docker         # the image for this machine, into vesper:local
make clean          # remove build output, keeping web/build/.gitkeep
```

`make docker` builds the image for the machine you are on. CI publishes the multi-arch one, and the box
pulls it by digest (`docs/BUILD.md` §6, `docs/INSTALL.md`).

## Traps already paid for

- A tab in Docker's log output made `result` invalid JSON once. Strip control characters before
  writing JSON in the update watcher.
- `web/build/.gitkeep` must stay committed so `go:embed` compiles before the first web build, and the
  built output must never be committed. CI checks both halves of that. `adapter-static` empties the
  directory, so the build script touches the placeholder back and `make clean` recreates it.
- `http.FileServer` answers a directory with no `index.html` with a listing, and redirects
  `/index.html` to `./`. Both bit the fallback handler once: serving a listing of the embed looks like a
  working page, and asking the file server for the index by name is a redirect loop. The fallback
  refuses to serve anything without a built index, and asks for the root rather than the file.
- One SQLite writer. A second concurrent writer under WAL is how "database is locked" becomes a
  support ticket.
- MP3 frame concatenation is only valid at a constant bitrate and sample rate. Pin `output_format`
  per document and refuse to mix formats inside a chapter.
- A missing segment file is a cache miss, not corruption. Pull it from R2 and carry on; never
  re-synthesise to "fix" it, because that spends money to recover something already paid for.
- Do not run a real paid model in a test. Fakes for plumbing, the real thing only in an operator run.
- Node 25 stopped shipping `corepack`, so `corepack enable` in a Node image fails with
  `corepack: not found`. The image installs `pnpm` by the pinned version instead.
- `COPY . .` in an image build copies everything a `.gitignore` keeps out, `.env` included. The
  `.dockerignore` is the only thing standing between a secrets file and a registry layer.
- macOS refuses a launchd job access to `~/Documents`, `~/Desktop` and `~/Downloads`. A service run
  from a checkout there cannot read its own venv, even though the same command works by hand. Deploy
  outside those folders; `voicebox/deploy/install.sh` is the worked example.
- launchd gives a job `PATH=/usr/bin:/bin:/usr/sbin:/sbin`. Anything that fetches a model at runtime by
  looking for pip or uv will not find one, and spaCy responds to that by calling `sys.exit(1)`; a
  loader catching only `Exception` then leaves `/health` saying "loading" forever. Warm the model in
  the installer, and catch `BaseException` on a load thread whose only job is to report.
