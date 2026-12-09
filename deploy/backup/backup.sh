#!/usr/bin/env bash
# Nightly backup (PLAN.md, stage 5): a consistent snapshot of the library to R2, plus a one-way copy of
# the audio vault. Text is the irreplaceable part and audio is the thing that cost money or Mac-minutes,
# so both leave the box every night.
#
#   bash deploy/backup/backup.sh
#
# What it does, in order:
#
#   1. `vesper snapshot -out backups/nightly.db` inside the container. `VACUUM INTO` under a rename, so a
#      backup taken while the app runs is a whole database, not a half-written copy. The file name is
#      deliberately *not* the watcher's `pre-update.db`: the watcher reads "that file exists" as proof
#      that its own snapshot command ran, and a backup must never satisfy that check.
#   2. `rclone copyto` that snapshot to `<remote>/db/vesper-<date>.db`. One object per day, named by date,
#      so the retention step below is a sort rather than a query.
#   3. `rclone copy` of `data/audio/` to `<remote>/audio/`. **Copy, never sync.** The local audio tree is
#      an LRU working set and R2 is the vault (PLAN.md, "The vault"): `rclone sync` would delete every
#      segment the box had evicted, which is the one mistake that cannot be undone by re-running this.
#   4. Retention: keep the newest `KEEP` snapshots on the remote, delete the rest. Audio is never pruned.
#
# Exits non-zero on any failure and prints one summary line, because a backup nobody looked at is a
# backup nobody has. The units and the restore drill are in docs/BACKUP.md.
set -euo pipefail

DIR="${VESPER_DIR:-$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)}"
DATA="${VESPER_DATA_DIR:-$DIR/data}"
KEEP="${VESPER_BACKUP_KEEP:-30}"
SERVICE="${VESPER_SERVICE:-vesper}"

# The remote comes from .env (one line, no secret in it: the credentials live in rclone's own config,
# docs/BACKUP.md §2). The default is the bucket this project owns.
REMOTE="${VESPER_BACKUP_REMOTE:-}"
if [ -z "$REMOTE" ] && [ -f "$DIR/.env" ]; then
	REMOTE="$(sed -n 's/^VESPER_BACKUP_REMOTE=//p' "$DIR/.env" | tail -n 1)"
fi
REMOTE="${REMOTE:-r2vesper:vesper-backups}"
REMOTE="${REMOTE%/}"

cd "$DIR"

command -v rclone >/dev/null || {
	echo "backup: rclone is not installed on this host; the container has no rclone and no shell (docs/BACKUP.md)" >&2
	exit 2
}

# The snapshot goes through the container's own subcommand. `docker compose exec` ignores the image's
# ENTRYPOINT, so the path is spelled out (docs/BUILD.md §8).
#
# Delete last night's file first. The file outlives the run, so without this a snapshot command that exits 0
# and writes nothing leaves yesterday's database in place, the check below passes, and tonight's object is
# yesterday's data under today's name. The update watcher deletes `pre-update.db` for the same reason.
mkdir -p "$DATA/backups"
rm -f "$DATA/backups/nightly.db"
snapshot_log="$(mktemp)"
trap 'rm -f "$snapshot_log"' EXIT
if ! timeout 120 docker compose exec -T "$SERVICE" /app/vesper snapshot -data /data -out backups/nightly.db \
	>"$snapshot_log" 2>&1; then
	cat "$snapshot_log" >&2
	echo "backup: the snapshot command failed, nothing was uploaded" >&2
	exit 1
fi
[ -s "$DATA/backups/nightly.db" ] || {
	echo "backup: the snapshot command reported success but $DATA/backups/nightly.db is empty or missing" >&2
	exit 1
}

stamp="$(date -u +%Y-%m-%d)"
name="vesper-$stamp.db"
timeout 300 rclone copyto "$DATA/backups/nightly.db" "$REMOTE/db/$name"

# The vault. `copy` adds and updates; it never deletes from the destination. The local tree may be
# smaller than the remote on any given night, and that is the design, not a problem to fix.
segments=0
if [ -d "$DATA/audio" ]; then
	timeout 1800 rclone copy --stats-one-line "$DATA/audio" "$REMOTE/audio"
	segments="$(find "$DATA/audio" -type f -name '*.mp3' 2>/dev/null | wc -l | tr -d ' ')"
fi

# Retention: the names sort by date, so the oldest are the ones at the front.
#
# The listing's exit status is captured explicitly. Fed to `mapfile` through a process substitution, a
# failed `rclone lsf` would vanish and retention would quietly do nothing while the run reported a clean
# night, which is how a bucket grows forever with nothing in `systemctl --failed`.
removed=0
if ! listing="$(timeout 60 rclone lsf "$REMOTE/db" | sort)"; then
	echo "backup: could not list $REMOTE/db, so retention did not run: $listing" >&2
	exit 1
fi
snapshots=()
if [ -n "$listing" ]; then
	mapfile -t snapshots <<<"$listing"
fi
excess=$((${#snapshots[@]} - KEEP))
if [ "$excess" -gt 0 ]; then
	for old in "${snapshots[@]:0:$excess}"; do
		timeout 60 rclone deletefile "$REMOTE/db/$old"
		removed=$((removed + 1))
	done
fi

echo "backup ok: $name ($(du -h "$DATA/backups/nightly.db" | cut -f1)), $segments audio segment(s) at the remote, $removed old snapshot(s) removed, remote $REMOTE"
