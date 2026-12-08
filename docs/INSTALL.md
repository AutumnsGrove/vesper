# Installing Vesper

**Nothing installs yet.** Stage 0 is the skeleton: a binary that serves a placeholder page and a
`/healthz` that tells the truth. Stages 1 and 2 add the container, the installer, the update handshake and
the box-side service. This file says what runs today, and the shape the install takes so the later stages
have something to hold to.

## 1. What runs today

On any machine with Go 1.27.4:

```bash
make build
./bin/vesper            # 127.0.0.1:8900
./bin/vesper version    # the build stamp, r<count>.<hash>
```

`make run` does the same from source. The server refuses any address that is not loopback, so there is no
flag to expose it by accident. `/healthz` returns `{"status":"ok","version":"…"}` and nothing else.

The frontend is embedded only if it was built first: `make build` runs `make web` for you. A plain
`go build` embeds whatever is in `web/build`, which on a fresh clone is the placeholder alone, and the
server then answers with a 404 that says to run `make web`.

## 2. The shape it will take

- **One binary on the potato**, `CGO_ENABLED=0`, the frontend inside it, SQLite in `/data`.
- **Loopback only**, `127.0.0.1:8900`, with `tailscale serve` as the only way in. Port 8900 was reserved
  on 2026-12-07 and is still to be verified free on the box at install time; ochre took 8898 and Polaris
  holds 8899.
- **A container image published by CI**, multi-arch, pulled by digest. The box never compiles.
- **The app never updates itself.** It writes a request file; a host-side systemd oneshot does the pull,
  the snapshot, the recreate and the rollback, and writes a `result` on every path.
- **Meridian** holds a tile with start, stop, restart and update, an observed unit, and two post-boot
  checks: the Docker health check and `check_http http://localhost:8900/healthz`.
- **The voice box is not installed by this repository.** It is a separate Python service on the Air and
  the mini, with its own installer (`voicebox/deploy/install.sh`) and its own `launchd` job. The Air
  runs it at login and serves it on the tailnet at
  `https://autumns-macbook-air-2.taild95077.ts.net:8880`; `voicebox/README.md` has the detail. Vesper's
  own install only points `VESPER_TTS_URL` at it.

## 3. The secrets file

When the environment file exists it lives at `~/Vesper/.env`, mode `0600`, and holds:

```
VESPER_OPENROUTER_KEY=
VESPER_TTS_URL=
VESPER_TTS_KEY=
VESPER_TOKEN_<CONSUMER>=
```

It is never committed, never logged, and never copied into the container image. `doctor` (stage 3)
reports each entry as `present`, `empty` or `missing`, and never a value. The R2 credentials for
`vesper-backups` arrive with the vault slice and belong in the same file.

## 4. The box, when there is something to install

1. Confirm 8900 is free on the box.
2. Pull the published image by digest.
3. Start it with the data volume and the environment file.
4. `tailscale serve --https=8900 http://127.0.0.1:8900`, and check the port is not already served.
5. `curl http://localhost:8900/healthz` from the box, then from a phone on the tailnet.
6. Record the tile and the service in `homelab/docs/vesper.md`.

Until step 1 exists as a real thing, this file is a commitment about shape, not instructions. It will be
rewritten with the commands that actually worked, the way every install document here eventually is.
