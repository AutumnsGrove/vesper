# Backing Vesper up

The library is the irreplaceable part of this project, and it lives in one SQLite file plus a tree of audio
segments. Stage 5 is the job that gets both off the box every night, the retention that keeps the bucket
from growing forever, and the restore drill that makes the rest of it worth having.

The code is `deploy/backup/`, the installation is a step in `deploy/install.sh`, and the decisions behind
it are D22 in `PLAN.md`.

## 1. What is backed up, and what is not

| Thing | Where it lives | Backed up | Why |
|---|---|---|---|
| The text, chapters, positions, bookmarks | `data/vesper.db` | **yes**, a `VACUUM INTO` snapshot per day | Nothing can rebuild it |
| Audio segments | `data/audio/<xx>/<hash>.mp3` | **yes**, one-way to `<remote>/audio/` | A segment cost money or Mac-minutes to render |
| Assemblies (chapter MP3s) | `data/assemblies/` | no | A byte concatenation of segments, rebuilt in milliseconds |
| `data/backups/nightly.db` | the box | no | It is the upload's own staging file |
| `data/backups/pre-update.db` | the box | no | The update watcher's rollback copy, replaced on every update |

Audio is a **vault**: it is kept indefinitely and never pruned, locally or remotely. The database keeps
**30 daily snapshots** and drops the rest, which is what `PLAN.md` means by "30 days of document versions".

## 2. The bucket, the token and rclone

One bucket, `vesper-backups`, and one R2 token that can reach nothing else. This is the house rule for a
new project (`homelab/docs/project-start.md` §8.5): its own bucket and its own scoped token, not a prefix
inside someone else's.

Both were created with Cloudflare's own CLI, `cf` (1.0), on 2026-12-09:

```bash
cf auth login                                   # device flow; the OAuth token expires in about an hour
cf r2 buckets create --name vesper-backups      # jurisdiction default, location ENAM

# The permission group the docs never list, and the one thing cf answers in one command:
cf accounts tokens permission-groups list | jq -r '.[] | select(.name|test("R2 Storage Bucket Item")) | "\(.id)\t\(.name)"'
# 2efd5506f9c8494dacb1fa10a3e7d5b6  Workers R2 Storage Bucket Item Write

cf accounts tokens create --body '{
  "name": "vesper-backups",
  "policies": [{
    "effect": "allow",
    "resources": {"com.cloudflare.edge.r2.bucket.<ACCOUNT_ID>_default_vesper-backups": "*"},
    "permission_groups": [{"id": "2efd5506f9c8494dacb1fa10a3e7d5b6",
                           "name": "Workers R2 Storage Bucket Item Write"}]
  }]
}'
```

The response is the **only** time the token's `value` is visible. R2's S3 compatibility derives the two
rclone needs from it (`https://developers.cloudflare.com/r2/api/tokens/`):

- **Access Key ID** = the token's `id`
- **Secret Access Key** = `sha256(value)`, hex

The token is account-owned and has no expiry. Revoking it breaks the nightly job and nothing else; mint a
replacement the same way and replace the two lines below.

**Where the keys live:** the deploy user's rclone config, `~/.config/rclone/rclone.conf`, mode `0600`,
never in this repository, a log or a `.env` file. The app itself does not touch R2 yet; when it does (cold
segment fetch, S5) it gets its own read-only view of the same bucket, not these keys.

```ini
[r2vesper]
type = s3
provider = Cloudflare
access_key_id = <token id>
secret_access_key = <sha256 of the token value>
endpoint = https://<account id>.r2.cloudflarestorage.com
acl = private
no_check_bucket = true
```

**The token is scoped to the bucket, so `rclone lsf r2vesper:` answers 403.** That is not a fault: that
call lists *buckets*, which needs an account-wide permission the token deliberately does not have. Every
path starts with the bucket: `r2vesper:vesper-backups/db/…`.

Prove it in one command, which writes, lists and deletes a probe object:

```bash
echo probe > /tmp/p.txt
rclone copyto /tmp/p.txt r2vesper:vesper-backups/probe.txt && rclone lsf r2vesper:vesper-backups
rclone deletefile r2vesper:vesper-backups/probe.txt
```

## 3. The job

`vesper-backup.timer` fires at **03:50** every night (after Sepia's 03:30 and Pixelsort's 03:40), with
`Persistent=true`, so a box that was off takes the backup when it comes back rather than skipping a night.
`vesper-backup.service` runs `deploy/backup/backup.sh` as the deploy user, not root.

The script, in order:

1. `docker compose exec -T vesper /app/vesper snapshot -data /data -out backups/nightly.db` — a consistent
   copy taken while the app runs, through the app's own subcommand. The `-out` is not decoration: the
   watcher reads *"`data/backups/pre-update.db` exists"* as proof that its own snapshot command ran, and a
   backup that wrote into that name would satisfy the check with the wrong file.
2. `rclone copyto` it to `<remote>/db/vesper-<YYYY-MM-DD>.db`. One object per day, named by date, so
   retention is a sort.
3. `rclone copy data/audio <remote>/audio` — **copy, never sync.** The local tree is an LRU working set and
   R2 is the vault; `rclone sync` would delete from the bucket every segment the box had evicted, which is
   the one mistake here that re-running cannot undo. There is a test whose whole purpose is to keep that
   line from being "simplified".
4. Retention: keep the newest 30 snapshots in `db/`, delete the oldest. Audio is never deleted.

It prints one summary line and exits non-zero on any failure, so `systemctl --failed` is the alarm:

```bash
sudo systemctl start vesper-backup.service
journalctl -u vesper-backup.service -n 3
systemctl list-timers vesper-backup.timer
rclone lsf r2vesper:vesper-backups/db/
```

`deploy/install.sh` writes `VESPER_BACKUP_REMOTE=r2vesper:vesper-backups` into `~/Vesper/.env` when the line is
missing and leaves an existing one alone, so changing the target is an edit to that line, not a code change.
The script falls back to the same value when the line is absent. `VESPER_BACKUP_KEEP` overrides the 30.

## 4. Restoring

The database is the only thing that needs a procedure. Audio needs none: a missing segment is a cache miss
(the app pulls it from R2 when it needs it), so a restore is "put the database back and start".

```bash
cd ~/Vesper
sudo systemctl stop vesper-backup.timer            # keep a restore from racing a backup
rclone copyto r2vesper:vesper-backups/db/vesper-2026-12-09.db /tmp/vesper.db  # copyto renames; copy does not
rclone copyto r2vesper:vesper-backups/audio data/audio                       # only if you want the working set warm
docker compose stop vesper
cp data/vesper.db data/vesper.db.before-restore    # keep the broken one until the new one is proven
cp /tmp/vesper.db data/vesper.db
rm -f data/vesper.db-wal data/vesper.db-shm        # a snapshot is a whole database; a leftover WAL is another one's tail
docker compose start vesper
docker compose exec vesper /app/vesper doctor      # schema, quick_check, journal mode, disk
sudo systemctl start vesper-backup.timer
```

The snapshot has to be named `vesper.db` before `doctor` looks at it: the subcommand reads the data
directory, not a file. And `doctor` does a write test in that directory, so a restore directory mounted
`read-only` reports `data` as failed and skips the database and disk checks. Neither is a fault in the
backup; both cost a minute the first time.

That is the same sequence the update watcher's rollback performs (`deploy/watcher/update.sh`,
`rollback_container`), which is why the snapshot has to be a whole database rather than a copy of the file
plus its sidecars.

## 5. The drill, and when it ran

A backup nobody restored is a hope. The drill: pull the newest snapshot from R2 into an empty directory,
open it with the app's own `doctor`, and confirm the schema version, `quick_check` and the journal mode
match the live database. The audio half is exercised by the probe in §2 and, once segments exist, by
pulling one back and comparing its bytes.

**Last drilled:** 2026-12-09, on the potato, `r77.90bceea`, with an empty library. `sudo systemctl start
vesper-backup.service` printed `backup ok: vesper-2026-12-09.db (120K), 0 audio segment(s) at the remote, 0
old snapshot(s) removed, remote r2vesper:vesper-backups` in about three seconds, and
`rclone lsf r2vesper:vesper-backups/db/` showed one object, 122,880 bytes.

That object was pulled back with `rclone copy` into an empty directory, renamed `vesper.db`, and opened by
the image's own `doctor`. Before the app had touched it, `doctor` reported **schema 1 of 1, `quick_check
ok`**, and warned that the journal mode was `delete` rather than `wal` — correct, because the pragmas are
set when the server opens a database, not when a file is copied. Opening it with `vesper snapshot` and
re-running `doctor` gave **schema 1 of 1, wal, `quick_check ok`, mode `0600`**: the restored file is a
working database, which is the thing the drill is for.

The audio half is still owed: there were no segments to pull back, so the drill proves the path and the
database, not the vault. Re-run it after the first document exists, and again whenever the schema gains a
migration, the bucket or token is replaced, or the script changes a file name.
