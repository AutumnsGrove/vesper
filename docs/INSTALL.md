# Installing Vesper

Stage 1 is "a way in": a published image, a compose file and an installer. What runs is the same
skeleton as stage 0, now on the box, behind `tailscale serve`, with a container health check that is the
binary asking itself. The reading pane still does not exist; `PLAN.md` has the order.

Nothing here compiles. CI builds the image for `linux/amd64` and `linux/arm64` on a green `main` and
pushes it to GHCR; the potato pulls a finished digest (AGENTS.md, `docs/CI.md`).

## 1. What runs, and where

| Thing | Where |
|---|---|
| `ghcr.io/autumnsgrove/vesper` | the image, two architectures, `:latest` and `:r<count>.<sha>` |
| `~/Vesper` | the checkout the installer runs from, and where `data/` and `.env` live |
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
creates `~/Vesper/data`, writes `~/Vesper/.env` (mode `0600`, never overwritten), pulls the image,
**writes the pulled digest back into `VESPER_IMAGE`**, starts it, and waits for the container to report
healthy. `--dry-run` prints every step; `--no-start` prepares and stops.

Then make it reachable, from the potato:

```bash
tailscale serve --bg --https=8900 http://127.0.0.1:8900
```

and open it from a phone on the tailnet. `/healthz` answers `{"status":"ok","version":"r<count>.<sha>"}`
and nothing else, so the version in the response names the commit the image was built from.

Installed this way on the potato on 2026-12-09, as `r50.0969b91`, digest
`sha256:c4de9f0b…` pinned in `~/Vesper/.env`, serving
`https://lepotato.taild95077.ts.net:8900` to the tailnet only.

## 3. The voice box, from the box

This was the one path verified by hand in both directions separately and never end to end. It works,
and it was measured on the potato on 2026-12-09: a 103-character sentence came back as 89,088 bytes of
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

**The name has to resolve on the potato, and MagicDNS does not.** `resolv.conf` there points at
AdGuard on `127.0.0.1`, so `autumns-macbook-air-2.taild95077.ts.net` is a `curl: (6) Could not resolve
host` until something answers for it. The potato carries a pin in `/etc/hosts`
(`100.94.193.102 autumns-macbook-air-2.taild95077.ts.net`), which is enough because tailnet addresses are
stable and TLS still verifies against the name. The tidier fix is a `.ts.net` rewrite in AdGuard.

Until then, a new `VESPER_TTS_URL` host needs a pin for a reason worth being precise about: the failure
is **not** a loud one. The chain probes each entry with a 500 ms deadline and a circuit breaker, so an
entry that cannot be resolved is skipped as unhealthy and synthesis falls through to OpenRouter. A
missing pin therefore costs the free path and spends money quietly, which is worse than an error.

`voicebox/README.md` has the other side: the launchd job on the Air and the tailnet address it serves.
Vesper's install only points `VESPER_TTS_URL` at it (`docs/spikes/2026-12-08-kokoro-probe.md`).

## 4. The secrets file

`~/Vesper/.env`, mode `0600`, never committed, never copied into the image (`.dockerignore` excludes it,
and the image holds no secrets at all today). The names, from `PLAN.md`:

```
VESPER_OPENROUTER_KEY=
VESPER_TTS_URL=
VESPER_TTS_KEY=
VESPER_TOKEN_<CONSUMER>=
```

Nothing reads them yet: the voice chain arrives with S4 and `doctor` with stage 3, and each slice adds
the variable to `docker-compose.yml` in the same commit that first reads it, so the container holds
exactly what the binary uses. `doctor` reports each entry as `present`, `empty` or `missing` and never a
value.

## 5. Updating

Today, by hand:

```bash
cd ~/Vesper && git pull
docker compose pull && docker compose up -d
```

`VESPER_IMAGE` is pinned to a digest, so `docker compose pull` fetches that digest; to move to a newer
image, delete the `VESPER_IMAGE` line in `.env` and run `deploy/install.sh` again, which pulls
`:latest` and pins whatever it got.

**Stage 2 replaces this.** The app will write an update request file, and a host-side systemd oneshot
will do the pull, the snapshot, the recreate and the rollback, and write a `result` on every path. The
app never updates itself, and this section will be rewritten with the commands that actually worked.

## 6. When something is wrong

```bash
cd ~/Vesper
docker compose ps                    # is it up, and what does health say
docker compose logs --tail 50 vesper
docker compose exec vesper /app/vesper healthcheck   # the same probe the image's HEALTHCHECK runs
```

- **It exits immediately with "address ... is not loopback"**: something passed a non-loopback address.
  That is the invariant working, not a bug (`AGENTS.md`).
- **It restarts forever with "bind: address already in use"**: port 8900 is taken on the host. With
  host networking there is no mapping to move; find the other listener.
- **Health stays `unhealthy`**: the container is up but `/healthz` is not answering, which for this
  binary means it is not listening at all. Read the log.
- **The image will not pull**: the GHCR package is private. Make it public on GitHub (Packages,
  `vesper`, Package settings), or authenticate the box to GHCR.
