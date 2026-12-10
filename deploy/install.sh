#!/usr/bin/env bash
# Install or update Vesper on the potato.
#
# Run it from a checkout of this repository, as the user who will own the install (not root; it uses sudo
# for one thing, installing the host's systemd units, and nothing else):
#
#   git clone https://github.com/AutumnsGrove/vesper ~/Vesper
#   ~/Vesper/deploy/install.sh
#
# The box never compiles. The image is built by CI and pulled here, and its digest is written into
# ~/Vesper/.env so the next start is the same bytes rather than whatever :latest has drifted to.
#
#   deploy/install.sh --dry-run    print every step without doing any of it
#   deploy/install.sh --no-start   prepare .env, the folders and the watcher, do not start the container
#
# Safe to re-run. An existing .env is never overwritten: VESPER_IMAGE and VESPER_BACKUP_REMOTE are the lines
# this script owns, and each is written only when it is missing (the image line also only when the operator has
# not pinned something themselves).
set -euo pipefail

INSTALL_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENV_FILE="$INSTALL_DIR/.env"
COMPOSE_FILE="$INSTALL_DIR/docker-compose.yml"
IMAGE_DEFAULT="ghcr.io/autumnsgrove/vesper:latest"
PORT=8900
DRY=0
START=1
# How long to wait for the container to report healthy. Cold start is a few hundred milliseconds of Go;
# the budget is for a first image pull finishing its layers and the health check's start period.
HEALTH_TIMEOUT_S=90

while [ $# -gt 0 ]; do
	case "$1" in
	--dry-run) DRY=1; shift ;;
	--no-start) START=0; shift ;;
	-h | --help) sed -n '2,/^[^#]/p' "$0" | sed '$d'; exit 0 ;;
	*) echo "unknown option: $1" >&2; exit 2 ;;
	esac
done

say() { echo "==> $*"; }
run() {
	if [ "$DRY" -eq 1 ]; then
		echo "  would run: $*"
	else
		"$@"
	fi
}
die() {
	echo "install: $*" >&2
	exit 1
}
# append_env adds a line to .env, putting a newline in first when the file's last line has none of its own. A
# plain >> would glue the two lines together and silently break whatever was already there, which for a
# hand-edited .env is the operator's own key and for VESPER_IMAGE is the digest the next start depends on.
append_env() { # file line
	if [ -s "$1" ] && [ -n "$(tail -c 1 "$1")" ]; then
		printf '\n' >>"$1"
	fi
	printf '%s\n' "$2" >>"$1"
}

# ---- preconditions -----------------------------------------------------

if [ "$(id -u)" -eq 0 ]; then
	die "run this as your normal user, not root. It is the user that owns ~/Vesper and ./data."
fi
[ -f "$COMPOSE_FILE" ] || die "no docker-compose.yml at $COMPOSE_FILE; run this from a checkout"
command -v docker >/dev/null || die "docker is not installed"
docker compose version >/dev/null 2>&1 || die "the docker compose plugin is not installed"
# The group check matters on the potato, where Docker is installed from packages and a missing group
# membership is a confusing "permission denied" on every command. On a Mac there is no docker group at
# all (Docker Desktop owns the socket), so the check is skipped rather than failing the dry run.
if getent group docker >/dev/null 2>&1; then
	id -nG | tr ' ' '\n' | grep -qx docker ||
		die "$(id -un) is not in the docker group. Add it (sudo usermod -aG docker $(id -un)), then log out and back in."
fi

# ---- the port ----------------------------------------------------------
# The container shares the host's network (docker-compose.yml), so this port has to be free on the
# host, not merely unpublished. Something already holding it is a clear message now and a bind error
# from a container that then restarts forever. A re-run is the exception: Vesper itself holds the port,
# which is why the running container is checked first rather than the port alone.
RUNNING="$(cd "$INSTALL_DIR" && docker compose ps -q vesper 2>/dev/null || true)"
port_holder() {
	if command -v ss >/dev/null 2>&1; then
		ss -ltn "sport = :$PORT" 2>/dev/null | grep -q ":$PORT"
	elif command -v lsof >/dev/null 2>&1; then
		lsof -tiTCP@"127.0.0.1:$PORT" -sTCP:LISTEN >/dev/null 2>&1
	else
		return 1
	fi
}
if [ -z "$RUNNING" ] && port_holder; then
	die "port $PORT is already in use on this box; Vesper needs it free (PLAN.md, intake)"
fi

# ---- folders -----------------------------------------------------------

say "Folders"
run mkdir -p "$INSTALL_DIR/data" "$INSTALL_DIR/update-signal"

# ---- settings ----------------------------------------------------------
# UID and GID are the only thing written on a first run: the container runs as this user so the files it
# writes in ./data belong to whoever owns the checkout.
say "Settings ($ENV_FILE)"
if [ -f "$ENV_FILE" ]; then
	echo "  .env exists, leaving it alone"
else
	if [ "$DRY" -eq 1 ]; then
		echo "  would write $ENV_FILE with VESPER_UID=$(id -u), VESPER_GID=$(id -g)"
	else
		{
			echo "VESPER_UID=$(id -u)"
			echo "VESPER_GID=$(id -g)"
			echo "# VESPER_IMAGE is written by this script once the image is pulled, and rewritten by the"
			echo "# update watcher to the digest it moved to (docs/UPDATE.md). Unset, compose falls back to"
			echo "# :latest."
			echo "# The secrets live in this file too, mode 0600, and are never committed (docs/INSTALL.md §3)."
		} >"$ENV_FILE"
		chmod 600 "$ENV_FILE"
		echo "  wrote .env"
	fi
fi

# The nightly backup's target, written where an operator will look for it. backup.sh falls back to this same
# default when the line is missing, so the two agree; an existing line, including an override, is left exactly
# as it is. Appended rather than templated because a box that installed before this line existed already has a
# .env this script will not rewrite (docs/BACKUP.md §3).
BACKUP_REMOTE_DEFAULT="r2vesper:vesper-backups"
if [ "$DRY" -eq 1 ]; then
	if [ -f "$ENV_FILE" ] && grep -q '^VESPER_BACKUP_REMOTE=' "$ENV_FILE"; then
		echo "  .env already says where the backup goes"
	else
		echo "  would add VESPER_BACKUP_REMOTE=$BACKUP_REMOTE_DEFAULT to .env"
	fi
elif [ -f "$ENV_FILE" ] && ! grep -q '^VESPER_BACKUP_REMOTE=' "$ENV_FILE"; then
	append_env "$ENV_FILE" "VESPER_BACKUP_REMOTE=$BACKUP_REMOTE_DEFAULT"
	echo "  added VESPER_BACKUP_REMOTE=$BACKUP_REMOTE_DEFAULT"
fi

# ---- the image ---------------------------------------------------------
# Pin what was actually pulled. The first start of a fresh install is then the same bytes on every box,
# and the update watcher has one line to rewrite rather than a policy to invent.
say "Image"
# Empty means unpinned: compose falls back to :latest and this script writes the digest it pulled. A
# value here is either this script's own digest or an operator's deliberate pin, and neither is touched.
OWN_IMAGE=""
if [ -f "$ENV_FILE" ]; then
	OWN_IMAGE="$(sed -n 's/^VESPER_IMAGE=//p' "$ENV_FILE" | tail -n 1)"
fi
IMAGE="${OWN_IMAGE:-$IMAGE_DEFAULT}"
if [ "$DRY" -eq 1 ]; then
	echo "  would pull $IMAGE and pin its digest in .env"
else
	docker pull "$IMAGE" || die "could not pull $IMAGE. If it is the GHCR package, it may be private: make it public on GitHub (Packages, vesper, Package settings)."
	digest="$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$IMAGE" 2>/dev/null | grep -m 1 '@sha256:' || true)"
	if [ -n "$digest" ] && [ -z "$OWN_IMAGE" ]; then
		append_env "$ENV_FILE" "VESPER_IMAGE=$digest"
		echo "  pinned $digest"
	else
		echo "  using $IMAGE"
	fi
fi

# ---- the update handshake ----------------------------------------------
# The watcher is the host side of the update handshake (docs/UPDATE.md): the app asks by writing a file,
# and this script resolves the newest digest, snapshots, pulls, recreates, polls health and rolls back,
# writing a result on every path. Installing it here is what makes an update routine instead of a session
# at a shell. The units are templates: @INSTALL_DIR@ and @USER@ are filled in below.
say "Update watcher (systemd units)"
WATCHER_UNITS="vesper-update.path vesper-update.service vesper-tick.service vesper-tick.timer"
if [ "$DRY" -eq 1 ]; then
	echo "  would install $WATCHER_UNITS for $(id -un), then enable vesper-update.path and vesper-tick.timer"
elif ! command -v systemctl >/dev/null 2>&1; then
	echo "  no systemd here (a Mac, or a container): skipping; the watcher is a box thing"
else
	command -v flock >/dev/null || die "flock (util-linux) is required by the update watcher"
	units_dir="$(mktemp -d)"
	trap 'rm -rf "$units_dir"' EXIT
	for unit in $WATCHER_UNITS; do
		sed -e "s|@INSTALL_DIR@|$INSTALL_DIR|g" -e "s|@USER@|$(id -un)|g" \
			"$INSTALL_DIR/deploy/watcher/$unit" >"$units_dir/$unit"
		if command -v systemd-analyze >/dev/null 2>&1; then
			# Only report problems with this unit, not with everything else on the machine.
			systemd-analyze verify "$units_dir/$unit" 2>&1 | grep -F "$unit" || true
		fi
		sudo install -m 644 "$units_dir/$unit" "/etc/systemd/system/$unit"
	done
	chmod +x "$INSTALL_DIR/deploy/watcher/update.sh"
	sudo systemctl daemon-reload
	sudo systemctl enable --now vesper-update.path vesper-tick.timer
fi

# ---- the nightly backup ------------------------------------------------
# The backup is a host job, not a container one: the image is distroless with no rclone and no shell, and
# the credentials belong in the deploy user's rclone config rather than in the image (docs/BACKUP.md).
# Installing the units here means a re-install is the whole update story for them too.
say "Nightly backup (systemd units)"
BACKUP_UNITS="vesper-backup.service vesper-backup.timer"
if [ "$DRY" -eq 1 ]; then
	echo "  would install $BACKUP_UNITS for $(id -un), then enable vesper-backup.timer"
elif ! command -v systemctl >/dev/null 2>&1; then
	echo "  no systemd here (a Mac, or a container): skipping; the backup is a box thing"
else
	if command -v rclone >/dev/null 2>&1; then
		if ! rclone listremotes 2>/dev/null | grep -qx 'r2vesper:'; then
			echo "  warning: rclone has no r2vesper remote; the job will fail until docs/BACKUP.md §2 is done"
		fi
	else
		echo "  warning: rclone is not installed on this host; the nightly job will fail until it is"
	fi
	for unit in $BACKUP_UNITS; do
		sed -e "s|@INSTALL_DIR@|$INSTALL_DIR|g" -e "s|@USER@|$(id -un)|g" \
			"$INSTALL_DIR/deploy/backup/$unit" >"$units_dir/$unit"
		if command -v systemd-analyze >/dev/null 2>&1; then
			systemd-analyze verify "$units_dir/$unit" 2>&1 | grep -F "$unit" || true
		fi
		sudo install -m 644 "$units_dir/$unit" "/etc/systemd/system/$unit"
	done
	chmod +x "$INSTALL_DIR/deploy/backup/backup.sh"
	sudo systemctl daemon-reload
	sudo systemctl enable --now vesper-backup.timer
fi

# ---- start -------------------------------------------------------------

if [ "$START" -eq 1 ]; then
	say "Starting Vesper"
	if [ "$DRY" -eq 1 ]; then
		echo "  would run: docker compose up -d (in $INSTALL_DIR)"
	else
		(cd "$INSTALL_DIR" && docker compose up -d) || die "docker compose up failed; the log above names why"
	fi
fi

# ---- checks ------------------------------------------------------------
# Health is read from Docker's own view of the container, so this also proves the image's HEALTHCHECK
# works. The probe is the binary asking itself (there is no curl in a distroless image, and none on the
# host needed).
if [ "$START" -eq 1 ]; then
	say "Checks"
	if [ "$DRY" -eq 1 ]; then
		echo "  would wait for the container to report healthy, then print /healthz"
	else
		id="$(cd "$INSTALL_DIR" && docker compose ps -q vesper)"
		state=""
		for _ in $(seq 1 $((HEALTH_TIMEOUT_S / 2))); do
			state="$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}none{{end}}' "$id" 2>/dev/null || true)"
			[ "$state" = "healthy" ] && break
			[ "$state" = "unhealthy" ] && break
			sleep 2
		done
		printf '  %-34s%s\n' "container health:" "$state"
		if command -v systemctl >/dev/null 2>&1; then
			printf '  %-34s%s\n' "update watcher:" "$(systemctl is-active vesper-update.path vesper-tick.timer 2>/dev/null | tr '\n' ' ' || true)"
		fi
		if [ "$state" != "healthy" ]; then
			(cd "$INSTALL_DIR" && docker compose logs --tail 20 vesper) >&2 || true
			die "the container did not report healthy within ${HEALTH_TIMEOUT_S} s"
		fi
		if command -v curl >/dev/null 2>&1; then
			printf '  %-34s' "/healthz:"
			curl -fsS --max-time 5 "http://127.0.0.1:$PORT/healthz" || die "/healthz did not answer on 127.0.0.1:$PORT"
			echo
		fi
	fi
fi

cat <<NEXT

Next steps
  1. Make it reachable from the tailnet, from the potato:
       tailscale serve --bg --https=$PORT http://127.0.0.1:$PORT
     Then open it from the phone and check it answers.
  2. Check the voice box can be reached from here (the path stage 1 exists to prove):
       curl -fsS "\$(sed -n 's/^VESPER_TTS_URL=//p' $ENV_FILE)/health"
     and, once it answers, one real request:
       curl -fsS -o /tmp/vesper-probe.mp3 "\$VESPER_TTS_URL/v1/audio/speech" \\
         -H 'Content-Type: application/json' \\
         -d '{"model":"kokoro-82m","voice":"af_heart","input":"Vesper is awake."}'
  3. Update it from now on without a shell session, once CI has published a newer image:
       sudo systemctl start vesper-update.service
     and read what happened in $INSTALL_DIR/update-signal/result (docs/UPDATE.md).
  4. Fill in the secrets in $ENV_FILE (mode 0600) as the slices that read them arrive.
  5. The nightly backup runs at 03:50 and needs rclone's r2vesper remote (docs/BACKUP.md §2). Run it once
     by hand to prove it before trusting the timer:
       sudo systemctl start vesper-backup.service && journalctl -u vesper-backup.service -n 3
NEXT
