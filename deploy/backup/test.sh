#!/usr/bin/env bash
#
# Tests for backup.sh. They run the real script against fake `docker` and `rclone` commands placed first
# on the PATH, so every path can be exercised without a real container, a real bucket or a network.
#
#   bash deploy/backup/test.sh
#
# The assertions that matter most are the ones about *what is not run*: the audio vault is copied with
# `rclone copy` and never `rclone sync`, because sync would delete from R2 every segment the box has
# evicted, and the snapshot is written to backups/nightly.db rather than the pre-update name a rollback
# depends on.
set -uo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SCRIPT_SRC="$HERE/backup.sh"

PASS=0
FAIL=0
REAL_PATH="$PATH"

ok() { PASS=$((PASS + 1)); echo "  ok   $1"; }
bad() { FAIL=$((FAIL + 1)); echo "  FAIL $1"; [ -n "${2:-}" ] && echo "       $2"; }
check() { # <description> <command...>
	local desc="$1"
	shift
	if "$@"; then ok "$desc"; else bad "$desc"; fi
}
contains() { grep -q -- "$2" "$1" 2>/dev/null; }
not_contains() { ! grep -q -- "$2" "$1" 2>/dev/null; }

# ---------------------------------------------------------------------------
# sandbox

setup() {
	SB="$(mktemp -d)"
	INST="$SB/install"
	mkdir -p "$INST/deploy/backup" "$INST/data" "$SB/bin" "$SB/state"
	cp "$SCRIPT_SRC" "$INST/deploy/backup/backup.sh"
	chmod +x "$INST/deploy/backup/backup.sh"
	: >"$INST/.env"
	: >"$SB/calls.log"
	: >"$SB/remote-db.txt"
	export SB INST
	export FAKE_SNAPSHOT_FAIL=0 FAKE_SNAPSHOT_NOOP=0 FAKE_UPLOAD_FAIL=0 FAKE_AUDIO_FAIL=0 FAKE_LSF_FAIL=0
	export FAKE_REMOTE_LIST="" FAKE_HAVE_AUDIO=0

	cat >"$SB/bin/timeout" <<'T'
#!/usr/bin/env bash
shift
exec "$@"
T
	cat >"$SB/bin/docker" <<'T'
#!/usr/bin/env bash
echo "docker $*" >>"$SB/calls.log"
case "$*" in
"compose exec -T vesper /app/vesper snapshot -data /data -out backups/nightly.db")
	[ "$FAKE_SNAPSHOT_FAIL" = "1" ] && { echo "database is locked"; exit 1; }
	[ "$FAKE_SNAPSHOT_NOOP" = "1" ] && exit 0
	mkdir -p "$INST/data/backups"
	printf 'SNAP' >"$INST/data/backups/nightly.db"
	exit 0 ;;
esac
exit 0
T
	cat >"$SB/bin/rclone" <<'T'
#!/usr/bin/env bash
echo "rclone $*" >>"$SB/calls.log"
case "$1" in
copyto)
	[ "$FAKE_UPLOAD_FAIL" = "1" ] && { echo "403 AccessDenied"; exit 1; }
	echo "$3" >>"$SB/state/uploaded.txt"
	exit 0 ;;
copy)
	[ "$FAKE_AUDIO_FAIL" = "1" ] && { echo "connection reset"; exit 1; }
	exit 0 ;;
lsf)
	[ "$FAKE_LSF_FAIL" = "1" ] && { echo "403 AccessDenied"; exit 1; }
	printf '%s\n' "$FAKE_REMOTE_LIST"
	exit 0 ;;
deletefile)
	echo "$2" >>"$SB/state/deleted.txt"
	exit 0 ;;
esac
exit 0
T
	chmod +x "$SB/bin/"*
	export PATH="$SB/bin:$REAL_PATH"
}

teardown() {
	export PATH="$REAL_PATH"
	rm -rf "$SB"
}

run_backup() {
	(cd "$INST" && "$INST/deploy/backup/backup.sh") >"$SB/out.log" 2>&1
	RC=$?
}

today="$(date -u +%Y-%m-%d)"

# ---------------------------------------------------------------------------
echo "a night with a database and no audio yet"
setup
run_backup
check "exits 0" test "$RC" -eq 0
check "snapshot goes through the container's own subcommand" contains "$SB/calls.log" "compose exec -T vesper /app/vesper snapshot -data /data -out backups/nightly.db"
check "snapshot does not write the watcher's name" not_contains "$SB/calls.log" "pre-update.db"
check "uploads today's name to the default remote" contains "$SB/state/uploaded.txt" "r2vesper:vesper-backups/db/vesper-$today.db"
check "no audio copy when there is no audio directory" not_contains "$SB/calls.log" "rclone copy "
check "summary line names the file and the remote" contains "$SB/out.log" "backup ok: vesper-$today.db"
check "summary names the remote" contains "$SB/out.log" "r2vesper:vesper-backups"
teardown

echo "the audio vault is copied, never synced"
setup
mkdir -p "$INST/data/audio/ab"
printf 'mp3' >"$INST/data/audio/ab/abcdef.mp3"
printf 'mp3' >"$INST/data/audio/ab/123456.mp3"
run_backup
check "exits 0" test "$RC" -eq 0
check "copies data/audio to the remote" contains "$SB/calls.log" "rclone copy --stats-one-line $INST/data/audio r2vesper:vesper-backups/audio"
check "never syncs (sync would delete evicted segments from the vault)" not_contains "$SB/calls.log" "rclone sync"
check "counts the segments it copied" contains "$SB/out.log" "2 audio segment(s)"
teardown

echo "a failed snapshot uploads nothing"
setup
export FAKE_SNAPSHOT_FAIL=1
run_backup
check "exits non-zero" test "$RC" -ne 0
check "the container's own message is passed through" contains "$SB/out.log" "database is locked"
check "nothing was uploaded" test ! -e "$SB/state/uploaded.txt"
check "says nothing was uploaded" contains "$SB/out.log" "nothing was uploaded"
teardown

echo "a snapshot command that wrote nothing is refused"
setup
export FAKE_SNAPSHOT_NOOP=1
run_backup
check "exits non-zero" test "$RC" -ne 0
check "nothing was uploaded" test ! -e "$SB/state/uploaded.txt"
check "names the missing file" contains "$SB/out.log" "empty or missing"
teardown

echo "a failed upload fails the run"
setup
export FAKE_UPLOAD_FAIL=1
run_backup
check "exits non-zero" test "$RC" -ne 0
check "the rclone error is passed through" contains "$SB/out.log" "403 AccessDenied"
check "no summary claiming success" not_contains "$SB/out.log" "backup ok:"
teardown

echo "a failed audio copy fails the run rather than being swallowed"
setup
mkdir -p "$INST/data/audio/ab"
printf 'mp3' >"$INST/data/audio/ab/abcdef.mp3"
export FAKE_AUDIO_FAIL=1
run_backup
check "exits non-zero" test "$RC" -ne 0
check "no summary claiming success" not_contains "$SB/out.log" "backup ok:"
teardown

echo "a failed listing fails the run instead of quietly skipping retention"
setup
export FAKE_REMOTE_LIST="vesper-2026-12-08.db
vesper-2026-12-09.db"
export FAKE_LSF_FAIL=1
run_backup
check "exits non-zero" test "$RC" -ne 0
check "says retention did not run" contains "$SB/out.log" "retention did not run"
check "the rclone error is passed through" contains "$SB/out.log" "403 AccessDenied"
check "no summary claiming success" not_contains "$SB/out.log" "backup ok:"
teardown

echo "last night's snapshot is not uploaded as tonight's"
setup
run_backup
check "the first night exits 0" test "$RC" -eq 0
check "the first night uploaded" test -e "$SB/state/uploaded.txt"
# The file from the successful run above is still in place, which is exactly the state a box is in on its
# second night. A snapshot command that now exits 0 without writing must not let it through.
export FAKE_SNAPSHOT_NOOP=1
: >"$SB/state/uploaded.txt"
run_backup
check "the second night exits non-zero" test "$RC" -ne 0
check "the stale file is refused, not uploaded" test ! -s "$SB/state/uploaded.txt"
check "names the missing file" contains "$SB/out.log" "empty or missing"
teardown

echo "retention keeps the newest N and deletes the oldest first"
setup
export VESPER_BACKUP_KEEP=3
export FAKE_REMOTE_LIST="vesper-2026-12-01.db
vesper-2026-12-02.db
vesper-2026-12-03.db
vesper-2026-12-04.db
vesper-2026-12-05.db"
run_backup
check "exits 0" test "$RC" -eq 0
check "deletes the two oldest" test "$(wc -l <"$SB/state/deleted.txt" 2>/dev/null | tr -d ' ')" = "2"
check "the oldest is one of them" contains "$SB/state/deleted.txt" "vesper-2026-12-01.db"
check "the newest is kept" not_contains "$SB/state/deleted.txt" "vesper-2026-12-05.db"
check "summary counts the removals" contains "$SB/out.log" "2 old snapshot(s) removed"
teardown

echo "retention is a no-op when there are fewer snapshots than the cap"
setup
export VESPER_BACKUP_KEEP=30
export FAKE_REMOTE_LIST="vesper-2026-12-08.db
vesper-2026-12-09.db"
run_backup
check "exits 0" test "$RC" -eq 0
check "nothing deleted" test ! -e "$SB/state/deleted.txt"
check "summary says zero removed" contains "$SB/out.log" "0 old snapshot(s) removed"
teardown

echo "the remote comes from .env when it is set there"
setup
printf 'VESPER_BACKUP_REMOTE=r2vesper:some-other-bucket/\n' >"$INST/.env"
run_backup
check "exits 0" test "$RC" -eq 0
check "uses the .env remote, without the trailing slash" contains "$SB/state/uploaded.txt" "r2vesper:some-other-bucket/db/vesper-$today.db"
teardown

echo "a host with no rclone says so instead of half-running"
setup
# Move the fake aside rather than trimming PATH: the script also needs find, du and date from the real
# PATH, and a missing rclone is the only thing this test is about.
mv "$SB/bin/rclone" "$SB/bin/rclone.off"
run_backup
check "exits 2 (a setup problem, not a backup failure)" test "$RC" -eq 2
check "names rclone" contains "$SB/out.log" "rclone is not installed"
teardown

# ---------------------------------------------------------------------------
echo
echo "$PASS passed, $FAIL failed"
[ "$FAIL" -eq 0 ]
