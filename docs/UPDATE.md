# Updating Vesper

How the box moves from one image to the next without a session at a shell, and why the app cannot do it
itself. Stage 2 built this; the code is `deploy/watcher/`, the installation is part of
`deploy/install.sh`, and the design decisions are D19 and D20 in `PLAN.md`.

## 1. Why the app does not update itself

The app runs in a container that is read-only, drops every capability and has no route to Docker. That is
deliberate: if it were ever tricked, it still could not change what the box runs. So it only ever writes a
note into a shared folder, and a small, reviewed script on the host does the work. This is the same
pattern Warbler and Polaris use, and it is an invariant in `AGENTS.md`: *the app never updates itself*.

The app also makes no outside calls in this path. It never asks GHCR anything; the watcher does the
lookup, and only when a signal file is waiting or someone starts the unit on purpose.

## 2. Words used here

- **Image:** the packaged copy of the app that Docker runs. A new version of Vesper is a new image.
- **GHCR:** GitHub's container registry (`ghcr.io`), where CI puts each new image.
- **Digest:** a fingerprint (`sha256:` and 64 hex characters) that names one exact image, unlike a moving
  tag. `VESPER_IMAGE` in `~/Vesper/.env` holds one.
- **Pin:** writing that digest into `.env` so compose starts those bytes, not whatever `:latest` has
  drifted to.
- **Watcher:** `deploy/watcher/update.sh`. It runs on the potato, outside every container, as a systemd
  oneshot. It is the whole of the update.
- **Signal file:** a small file in `~/Vesper/update-signal/`. The app asks by creating one; the watcher
  answers by creating `result`. Every file is written to a temporary name and renamed into place, so
  nobody ever reads half of one.
- **Rollback:** putting the previous image, and the previous database, back when the new one does not
  become healthy.

## 3. The three ways to start it

| Started by | How | Meaning |
|---|---|---|
| `vesper-update.path` | the app creates `update-signal/check` or `update-signal/requested` | do what the file says |
| Meridian, or a hand | `sudo systemctl start vesper-update.service` with no signal file | update to the newest image |
| `vesper-tick.timer` | every ten minutes | refresh the heartbeat, and act only if a signal file is waiting |

Nothing writes the signal files yet: the Settings screen and its endpoints arrive with the API in S1.
Until then the second row is the one to use, and the timer's only job is the heartbeat.

## 4. What the watcher does

```
            check                             requested
              │                                   │
              ▼                                   ▼
   resolve the tag on GHCR             refuse anything but the word "latest"
   (a digest, never a name)                          │
              │                                      ▼
              ▼                          resolve the tag on GHCR, check the shape
   write available.json                  already there? write "skipped" and stop
                                                     │
                                                     ▼
                                          snapshot the database, if there is one
                                                     │
                                                     ▼
                                          pin the digest in .env, pull, recreate
                                                     │
                                        ┌────────────┴────────────┐
                                        ▼                         ▼
                                 healthy within 120 s     unhealthy or up failed
                                        │                         │
                                        ▼                         ▼
                                 result "ok"            restore the pin and the snapshot,
                                                        recreate, result "failed"
```

Every run that starts an update writes `update-signal/result`, on every exit path. A check answers in
`available.json` instead and writes no result, and a run that found nothing to do (a tick with no signal,
or a second start while one is running) says so on stderr and writes neither. The script holds a lock, so
two runs cannot overlap; a
second start exits quietly and says so. Every outside command has a timeout, and the unit's
`TimeoutStartSec` is 1200 s, larger than their sum, so systemd cannot kill the script before it has
written its answer.

The watcher never pulls anything but `ghcr.io/autumnsgrove/vesper`, by digest, and only accepts a
reference of exactly that shape. A request file containing anything other than the word `latest` is
refused with a result saying so.

## 5. The snapshot rule

Rollback needs the database from before the update, because migrations only go forward and an older
binary may not understand a newer database. So the watcher asks the running app to snapshot itself
(`/app/vesper snapshot`, written out because `docker compose exec` ignores the image's `ENTRYPOINT`).

It skips the step in two cases, on purpose:

- **No database file.** A box that has not run a build with the data layer in it has nothing to
  snapshot. The guard is the file, not the version, which is what made the same script correct before
  and after stage 3.
- **The app is not running.** A stopped app cannot take a snapshot, and the update may be the fix. This
  matches Warbler: an unhealthy box can still be updated.

A snapshot that fails while the app *is* running with a database stops the update before anything has
changed. Half a rollback is worse than a late update. The watcher also deletes the previous run's
`data/backups/pre-update.db` before asking for a new one: the file outlives the run, so without that
deletion a snapshot command that quietly wrote nothing would pass the existence check and a rollback would
restore an older database over the live one.

`snapshot` landed with the data layer, and its first run with a database in it wrote 120.0 KiB to
`data/backups/pre-update.db`, which was then restored over `data/vesper.db` by hand and came back healthy
(`docs/INSTALL.md` §2). The guard still earns its place: a subcommand that quietly stopped writing would
fail the existence check rather than be restored over the live database. The watcher names
`data/vesper.db` in one variable at the top of the script for the schema to confirm.

## 6. The rollback drill

The gate for stage 2 is a deliberately broken image, rolled back, with a result written. It is run on the
box, by the operator, once per change to the watcher. It is not in CI: CI has no potato, and the image
registry is a published thing, not a fixture.

**Publish a broken image.** Take the digest the box is running, and override only the command, so the
binary starts, listens somewhere else, and the health check can never pass:

```bash
cat >/tmp/broken.Dockerfile <<'EOF'
FROM ghcr.io/autumnsgrove/vesper@sha256:<the digest from ~/Vesper/.env>
# CMD is appended to the image's ENTRYPOINT ["/app/vesper"], so this runs
# `/app/vesper serve -addr 127.0.0.1:8999`: up, but not on the port the health check asks.
CMD ["serve", "-addr", "127.0.0.1:8999"]
EOF
mkdir -p /tmp/empty-context
docker buildx build --platform linux/arm64 -f /tmp/broken.Dockerfile \
  -t ghcr.io/autumnsgrove/vesper:broken-test --push /tmp/empty-context
```

Write `CMD` as a continuation of the entrypoint, not as a whole command line. A `CMD` that repeats
`/app/vesper` becomes `/app/vesper /app/vesper serve …`, which exits with `unknown command` and gives a
crash loop: the drill still rolls back, but it tests the wrong failure, because a container that cannot
start is found by a different branch than one that runs and never becomes healthy.

**Point the box at it, and update.** On the potato:

```bash
cp ~/Vesper/.env ~/Vesper/.env.before-drill
echo 'VESPER_UPDATE_TAG=broken-test' >> ~/Vesper/.env
sudo systemctl start vesper-update.service
journalctl -u vesper-update.service --no-pager | tail -40
cat ~/Vesper/update-signal/result
docker compose -f ~/Vesper/docker-compose.yml ps
curl -fsS http://127.0.0.1:8900/healthz
```

**What a pass looks like.** `result` has `"status":"failed"` and a detail naming `never reported healthy`;
`VESPER_IMAGE` in `.env` is the digest it held before the drill, not the broken one; the container's
health is `healthy` again; and `/healthz` reports the version that was running before. If the detail says
`AND rollback`, the drill failed: the previous image was put back and did not become healthy either, so
read `docker compose logs` and fix the watcher before going on.

**Last drilled:** 2026-12-09, on the potato, as the gate for stage 2. It ran from
`r61.e057aeb` (`sha256:8105cdbd…`) against a broken arm64 image (`sha256:f3e04fd0…`, `:broken-test`) whose
only change was the `CMD` above. What happened, in order, from the journal (times UTC; the box's journal
prints them in local time):

| Time | What |
|---|---|
| 20:06:03 | `vesper-update.service` starts |
| 20:06:13 | the broken image is pulled (7 s) |
| 20:06:23 | the new container starts; it logs `listening addr=127.0.0.1:8999`, health `starting` |
| 20:07:36 | health flips to `unhealthy` 73 s later: a 10 s start period with its first probe counted as a failure, then two more 30 s apart, which is about 70 s, plus the watcher's 3 s poll |
| 20:07:38 | the watcher recreates the previous image |
| 20:07:45 | the previous container is healthy (7 s) and `result` is written |

End to end the failed update took 102 s, and the box was serving `r61.e057aeb` again by 20:07:45. `result`
was `failed` with *the new version started but never reported healthy (status: unhealthy)* and the broken
digest as its target; `VESPER_IMAGE` was back on `sha256:8105cdbd…`; the snapshot step was skipped
because there is no database yet, which is the guard doing its job. The `:broken-test` tag was deleted
afterwards and `.env` restored from the copy.

The first real update earlier the same day, `c4de9f0b…` to `8105cdbd6e40`, took 24 s from
`systemctl start` to `result: ok`, 10 s of it the pull.

**Clean up.**

```bash
mv ~/Vesper/.env.before-drill ~/Vesper/.env
sudo systemctl start vesper-update.service   # a no-op that writes "skipped", and clears the result
```

Delete the `broken-test` tag in the GitHub package's version list when it has served its purpose. It is
inert if left: nothing follows it unless `VESPER_UPDATE_TAG` names it, and the watcher writes results to
the host, never into the image.

## 7. Everyday use

```bash
sudo systemctl start vesper-update.service          # update to whatever :latest is now
cat ~/Vesper/update-signal/result                   # what happened to the last update run
cat ~/Vesper/update-signal/heartbeat                # the watcher is alive; refreshed every ten minutes
systemctl is-active vesper-update.path vesper-tick.timer
journalctl -u vesper-update.service --no-pager
```

A check without updating is `printf 'check' > ~/Vesper/update-signal/check`; the answer lands in
`update-signal/available.json`, and the file is removed for you.

## 8. What is not here yet, and why

- **The Settings screen and its endpoints.** No app-side surface exists in stage 2, so the signal files
  have no writer yet. When the API arrives in S1, the app writes and reads them exactly as this document
  describes, and the container gets `update-signal` mounted at that point, in the same commit that first
  reads it.
- **A busy check.** Warbler waits up to a minute for an upload before restarting. Vesper has no uploads,
  text lives in the database, and audio is disposable and addressed by its text, so an interrupted queue
  run costs a re-synthesis that is already paid for. The one real cost is a paid render at chapter
  granularity (D15), which is why the operator picks the moment. When the queue lands, the endpoint it
  exposes is what the watcher waits on, and this paragraph gets deleted.
- **A second watcher for the voice box.** The Air runs a launchd service with no image and no compose
  file; it is deployed by `voicebox/deploy/install.sh` and belongs to S4.
