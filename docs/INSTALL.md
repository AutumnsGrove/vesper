# Installing Vesper

Stage 1 was "a way in": a published image, a compose file and an installer. Stage 2 added the update
watcher, so the box moves to a new image without a shell session. What runs is still the skeleton on the
box, behind `tailscale serve`, with a container health check that is the binary asking itself. The reading
pane does not exist yet; `PLAN.md` has the order.

Nothing here compiles. CI builds the image for `linux/amd64` and `linux/arm64` on a green `main` and
pushes it to GHCR; the potato pulls a finished digest (AGENTS.md, `docs/CI.md`).

## 1. What runs, and where

| Thing | Where |
|---|---|
| `ghcr.io/autumnsgrove/vesper` | the image, two architectures, `:latest` and `:r<count>.<sha>` |
| `~/Vesper` | the checkout the installer runs from, and where `data/`, `update-signal/` and `.env` live |
| `~/Vesper/data/vesper.db` | the library: SQLite, WAL, mode `0600`, mounted at `/data` in the container |
| `vesper-update.path`, `vesper-tick.timer` | the host's update watcher, outside every container (`docs/UPDATE.md`) |
| `127.0.0.1:8900` | the only listener, on the host's loopback |
| `tailscale serve` | the only way in from the tailnet |

The process binds loopback and refuses any other address at startup (`cmd/vesper`, `checkLoopback`). The
container therefore joins the host's network (`network_mode: host` in `docker-compose.yml`) rather than
publishing a port: a published port would mean the process binding `0.0.0.0` inside the container, which
is exactly what the invariant forbids. The listener is loopback either way, and nothing on the LAN can
reach it.

## 2. First install on the box

As the user who will own the install, not root:

```bash
git clone https://github.com/AutumnsGrove/vesper ~/Vesper
~/Vesper/deploy/install.sh
```

`deploy/install.sh` checks docker, the compose plugin and the `docker` group, checks port 8900 is free,
creates `~/Vesper/data` and `~/Vesper/update-signal`, writes `~/Vesper/.env` (mode `0600`, never
overwritten, though a missing `VESPER_BACKUP_REMOTE` line is appended), pulls the image, **writes the
pulled digest back into `VESPER_IMAGE`**, installs and enables the watcher's systemd units, starts the
container, and waits for it to report healthy. `--dry-run` prints every step; `--no-start` prepares and
stops. The units are the only thing it needs sudo for.

Then make it reachable, from the potato:

```bash
tailscale serve --bg --https=8900 http://127.0.0.1:8900
```

and open it from a phone on the tailnet. `/healthz` answers `{"status":"ok","version":"r<count>.<sha>"}`
and nothing else, so the version in the response names the commit the image was built from.

Installed this way on the potato on 2026-12-09, as `r50.0969b91`, digest
`sha256:c4de9f0b…` pinned in `~/Vesper/.env`, serving
`https://lepotato.taild95077.ts.net:8900` to the tailnet only. The watcher was installed later the same
day by re-running `deploy/install.sh`, and the first real `systemctl start vesper-update.service` after
that moved the box from `r50.0969b91` to `r61.e057aeb` (`sha256:8105cdbd…`) with `result: ok` 24 s after
`systemctl start`, 10 s of it the pull, which is what the handshake looks like when nothing is wrong.
`docs/UPDATE.md` §6 has the rollback drill that ran straight afterwards.

Stage 3 was the first update that created anything: the watcher moved the box from `r61.e057aeb` to
`r74.2a5b5ce` (`sha256:9798e60c…`), the server migrated `~/Vesper/data/vesper.db` to schema 1 on open,
and `doctor` named all five checks as `ok`. The snapshot path that a rollback depends on was then
checked by hand, once, on the box: `vesper snapshot` wrote `data/backups/pre-update.db` (120.0 KiB), the
container was stopped, the file copied over `data/vesper.db`, the container started, and it came back
healthy with `doctor` still green. That is the only exercise this path has had with a database in it;
the drill in `docs/UPDATE.md` §6 was run before a database existed, so it skipped the step.

## 3. The voice box, from the box

This was verified by hand in both directions separately before it was ever one path. On 2026-12-11 the whole
chain carried a real narration with two boxes in it (`docs/spikes/2026-12-11-mini-voicebox.md`). It was
measured on the potato on 2026-12-09: a 103-character sentence came back as 89,088 bytes of
MPEG-2 Layer III, exactly 232 frames at 384 bytes, which at 24 kHz mono and 128 kbps is **5.568 s of
audio** synthesised in **1.6 s** inside a **1.9 s round trip** (RTF about 0.29).
`/v1/audio/speech/timed`, same sentence, returned `duration_s` 5.568 and `speak_ms` 1597 with 17 word
timings that slice the input exactly. (An earlier probe of a four-word sentence is what produced
1.896 s and 387 ms; those numbers belong to that sentence, not this one.)
From the potato, with `VESPER_TTS_URL` in `~/Vesper/.env`:

```bash
set -a && . ~/Vesper/.env && set +a
curl -fsS "$VESPER_TTS_URL/health"
curl -fsS -o /tmp/vesper-probe.mp3 "$VESPER_TTS_URL/v1/audio/speech" \
  -H 'Content-Type: application/json' \
  -d '{"model":"kokoro-82m","voice":"af_heart","input":"Vesper is awake."}'
ls -l /tmp/vesper-probe.mp3    # tens of KB of MP3, not an HTML error page
```

**The name has to resolve on the potato, and MagicDNS is not what does it.** `resolv.conf` there points at
AdGuard on `127.0.0.1`. As of 2026-12-11 AdGuard answers for `.ts.net` itself: the potato has no `taild95077`
lines in `/etc/hosts`, and `getent hosts` still resolves both boxes. If that ever stops, the fallback is a pin,
which is enough because tailnet addresses are stable and TLS still verifies against the name:

```
100.94.193.102 autumns-macbook-air-2.taild95077.ts.net
100.114.120.17 mini.taild95077.ts.net
```

A missing pin is worth being precise about, because the failure is **not** a loud one. The chain probes each
entry with a 500 ms deadline and a circuit breaker, so an entry that cannot be resolved is skipped as
unhealthy and synthesis falls through to OpenRouter. A missing pin therefore costs the free path and spends
money quietly, which is worse than an error.

`voicebox/README.md` has the other side: the launchd job each Mac runs and the tailnet address it serves.

**Two boxes.** The mini is the second box (2026-12-11, `docs/spikes/2026-12-11-mini-voicebox.md`), and
`VESPER_TTS_URL` takes a comma-separated list in order. The Air stays first because it is awake far more
often:

```
VESPER_TTS_URL=https://autumns-macbook-air-2.taild95077.ts.net:8880,https://mini.taild95077.ts.net:8880
```

`GET /api/v1/voices` shows one entry per box with its `failures` and `last_error`, which is how you tell
whether the second one is actually being tried. An entry that is unreachable is skipped without an error.

## 4. The secrets file

`~/Vesper/.env`, mode `0600`, never committed, never copied into the image (`.dockerignore` excludes it,
and the image holds no secrets at all today). The names, from `PLAN.md`:

```
VESPER_OPENROUTER_KEY=
VESPER_TTS_URL=
VESPER_TTS_KEY=
VESPER_TOKEN_<CONSUMER>=
```

Each slice adds a variable to `docker-compose.yml` in the same commit that first reads it, so the
container holds exactly what the binary uses. Today that is `VESPER_TTS_URL` and `VESPER_TTS_KEY`:

- `VESPER_TTS_URL` is the voice boxes in the order they are tried, one address or several separated by
  commas, for example `https://autumns-macbook-air-2.taild95077.ts.net:8880,https://mini.taild95077.ts.net:8880`.
  The first that is awake answers; a box that fails three times in a row is skipped for five minutes.
- `VESPER_TTS_KEY` is optional, sent as a bearer token to every box if it is set.

`doctor` reports each entry as `present`, `empty` or `missing`, and never a value. A missing
`VESPER_TTS_URL` is a warning (the library opens and reads, but nothing can be narrated); a variable that
nothing reads yet says `missing (not used yet)`, which is not a failure; and a blank line says `empty` and
is a warning, because someone wrote the name and left it empty.

## 5. Updating

From the box, without touching anything by hand:

```bash
sudo systemctl start vesper-update.service
cat ~/Vesper/update-signal/result
```

The watcher resolves `:latest` on GHCR, pins the digest it found in `.env`, pulls, recreates the
container, waits up to 120 s for it to report healthy, and writes a result on every path an update can
take. If the new image
never becomes healthy, the previous digest and the database snapshot go back and the result says what
happened. Signal files, the snapshot rule, the rollback drill and the journal commands are in
`docs/UPDATE.md`.

Two things still done by hand:

- **Rolling back deliberately** is the same unit with `VESPER_UPDATE_TAG` set to another tag in the same
  repository; the drill in `docs/UPDATE.md` §6 is the worked example.
- **A first start with no watcher**, on a machine without systemd, is the old sequence: `git pull`,
  `docker compose pull && docker compose up -d`.

`VESPER_IMAGE` is pinned to a digest, so `docker compose pull` fetches that digest; to move to a newer
image by hand, delete the `VESPER_IMAGE` line in `.env` and run `deploy/install.sh` again, which pulls
`:latest` and pins whatever it got.

## 6. When something is wrong

```bash
cd ~/Vesper
docker compose ps                    # is it up, and what does health say
docker compose logs --tail 50 vesper
docker compose exec vesper /app/vesper healthcheck   # the same probe the image's HEALTHCHECK runs
docker compose exec vesper /app/vesper doctor        # data, database, disk and config, by name
```

`doctor` is the first thing to run when something is wrong that is not obviously the network: it opens the
database read-only, checks it with SQLite's own `quick_check`, reports the schema version, the disk floor and
which secrets are present by name, and exits non-zero when a check failed. It never repairs anything and never
prints a secret value, so its output is safe to paste into an issue.

- **It exits immediately with "address ... is not loopback"**: something passed a non-loopback address.
  That is the invariant working, not a bug (`AGENTS.md`).
- **It restarts forever with "bind: address already in use"**: port 8900 is taken on the host. With
  host networking there is no mapping to move; find the other listener.
- **Health stays `unhealthy`**: the container is up but `/healthz` is not answering, which for this
  binary means it is not listening at all. Read the log.
- **The image will not pull**: the GHCR package is private. Make it public on GitHub (Packages,
  `vesper`, Package settings), or authenticate the box to GHCR.
- **An update did nothing**: read `~/Vesper/update-signal/result` first. `"skipped"` means the box was
  already on that digest. A `failed` detail names the step, and `journalctl -u vesper-update.service` has
  the full log of it. `docs/UPDATE.md` §4 has the path by path behaviour.
- **The watcher is not installed**: `systemctl is-active vesper-update.path`. If it is `inactive` or the
  unit is missing, run `deploy/install.sh` again on the box; that step is idempotent.
- **`doctor` says the database is at a different schema version**: the box is older than the database. That
  happens after an update that brought migrations and was then rolled back, and it is why the watcher takes a
  snapshot before pulling; start the current image, which migrates forward once.
- **`doctor` names a file that is not `vesper.db`**: `VESPER_DATA_DIR` and the `./data` mount have drifted
  apart. The container sets it to `/data` in `docker-compose.yml`; a checkout defaults to `./data`.
