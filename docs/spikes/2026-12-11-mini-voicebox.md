# 2026-12-11 · the Mac mini, as the second voice box

Part A of the night session. The mini had to become a second box on the tailnet, get measured, and join the
chain on the potato. It did all three.

**Short version.** Install and serve are the same as the Air. The mini is about a quarter faster (RTF 0.150 to
0.155 against the Air's 0.19 to 0.20). The chain sees both boxes with no failures, and one real narration went
end to end. The one thing that did not happen is the failover drill, which is Autumn's call, not a session's.

## 1. The machine

| | |
|---|---|
| Model | Mac mini, Apple M4 |
| Memory | 32 GB |
| OS | macOS 27.2.1 (build 26B131), arm64 |
| Tailnet name | `mini.taild95077.ts.net` |
| Tailnet IP | `100.114.120.17` |
| Power | `sleep 1`, `autorestart 1` — reported, not changed (sleep policy is Autumn's decision) |
| Disk | 24 GiB free on the data volume |

Tools: `uv`, `brew`, `go`, `node`, `pnpm`, `docker`, `gh`, `git`, `python3`, `tailscale`. `python3` comes from
Miniforge. The repo's Go toolchain was not on the machine at first (`go.mod` wants 1.27.4; the Homebrew Go is
older), which also meant `staticcheck` and `golangci-lint` had to be built with 1.27.4 rather than the base Go,
or they refuse a 1.27 module.

## 2. Install

`voicebox/deploy/install.sh`, unchanged. The checkout happened to be inside `~/Documents`, which is normally
fatal for a launchd job, but the installer builds a deployed copy at `~/Vesper/voicebox` with its own venv and
installs from there, so the checkout's location does not matter. The job came up as `com.autumn.vesper-voicebox`
and `/health` answered `{"status":"ok","model":"kokoro-82m","voices":1}`.

Two things worth recording:

- **`make voicebox-test` needs a second venv.** The installer builds `~/Vesper/voicebox/.venv`; the Makefile
  target runs `voicebox/.venv/bin/python`, which only the README's development setup creates. Straight after a
  good install the target fails with `No such file or directory`, which reads as an install failure. The night
  brief now has the `uv venv --python 3.13 && uv pip install -e '.[dev]'` step before it.
- **Voices.** The mini has `af_heart` only. The Air also has `bf_lily`. `af_heart` is the requirement (D16),
  so this is a difference to note, not a problem; fetching more is a README line.

## 3. Throughput

One request at a time, idle, `POST /v1/audio/speech/timed`, `af_heart`, public-domain prose.

| Input | Audio produced | Time | RTF |
|---|---|---|---|
| 996 characters | 58.51 s | 9.09 s | 0.1554 |
| 4,099 characters | 243.53 s | 36.52 s | 0.1500 |

Every timing slices the input exactly (no empty or misaligned spans), and the last `t_end` lands within 0.5 s
of `duration_s` in both cases, which is the same check X1 used.

Against the Air's table in `PLAN.md`:

| Input | Air | Mini |
|---|---|---|
| about 1,000 characters | 0.201 | 0.155 |
| about 4,100 characters | 0.190 | 0.150 |

The mini is roughly a quarter faster. The plan's "not faster than 0.20 RTF is worth knowing, not worth a fix"
line puts both machines on the same side of the line, so there is nothing to tune.

## 4. On the tailnet, and nowhere else

```bash
tailscale serve --bg --https=8880 http://127.0.0.1:8880
```

`tailscale serve status` showed `https://mini.taild95077.ts.net:8880 (tailnet only)`, and `lsof` showed the
voice box itself listening on `127.0.0.1:8880` only. Tailscale's own listener on the tailnet IP at the same
port is expected once serve is on.

From the mini over its own name: `/health` and `/v1/audio/voices` answered. From the potato, over TLS:
`{"status":"ok","version":"0.1.0","model":"kokoro-82m","voices":1}` and the voice list.

## 5. Joining the chain

`~/Vesper/.env` on the potato was backed up to `.env.bak-20261211` (both `0600`) and one line changed:

```
VESPER_TTS_URL=https://autumns-macbook-air-2.taild95077.ts.net:8880,https://mini.taild95077.ts.net:8880
```

The Air stays first, because it is awake far more often.

**The name pin was not needed.** `docs/INSTALL.md` §3 said the potato needs a `/etc/hosts` pin because
`resolv.conf` points at AdGuard and MagicDNS is not used. On 2026-12-11 the potato has **no** `taild95077`
lines in `/etc/hosts`, and `getent hosts` still answers for both `mini` and `autumns-macbook-air-2`. AdGuard is
resolving `.ts.net` now, so the tidier fix the docs suggested has happened. The pin remains the fallback if the
rewrites ever go away; the quiet-failure warning still applies, because an unresolvable entry is skipped as
unhealthy and synthesis falls through to OpenRouter.

After `docker compose up -d` the container was healthy in seconds and `doctor` reported 4 ok, 1 warn (the warn
is the OpenRouter key, which is not in use yet). `GET /api/v1/voices` from the potato's loopback, with a
non-empty `Tailscale-User-Login`, showed two entries:

```json
{"name":"autumns-macbook-air-2.taild95077.ts.net:8880","failures":0,"open_until":null,"last_error":""},
{"name":"mini.taild95077.ts.net:8880","failures":0,"open_until":null,"last_error":""}
```

Then one real run: a three-sentence pasted document, narrated to `done` 3/3 with `attempts=1`, the timeline
served (843 bytes), a range request on the assembled audio answered `206`, and the test document deleted with
`204`. This is the first time the chain has carried a real narration with two entries in it.

## 6. What is left

- **The failover drill.** "The chain survives the mini going to sleep mid-book" was not run. Putting a real Mac
  to sleep is Autumn's call, and `internal/voice/chain_test.go` covers the breaker.
- **Sleep policy.** `pmset` was read and not changed.
- **`bf_lily` on the mini.** Not fetched; `af_heart` is the requirement.
- **If AdGuard's rewrites ever go away**, both names need a `/etc/hosts` pin again. `docs/INSTALL.md` §3 says
  how, and why a missing pin fails quietly rather than loudly.

## 7. The names, for the record

- Mini: `mini.taild95077.ts.net`, `100.114.120.17`.
- Air: `autumns-macbook-air-2.taild95077.ts.net`, `100.94.193.102`.
- Voice box on both: `https://<name>:8880`, loopback behind `tailscale serve`.
