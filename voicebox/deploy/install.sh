#!/usr/bin/env bash
# Install the voice box as a per-user launchd service on this Mac.
#
# Why this exists: the voice box is the one dependency in the free path that nothing supervises. Slice S4
# assumes it is always there, and a service remembered by hand is a service that is missing on the day a
# chapter is queued.
#
# Why it deploys to ~/Vesper instead of running from the checkout: macOS protects ~/Documents, ~/Desktop
# and ~/Downloads, and a launchd job is not a terminal. A service started from the development checkout
# cannot read its own venv ("Operation not permitted: .venv/pyvenv.cfg") even though it starts fine when
# the same command is run by hand. So the installer builds a deployed copy with its own venv outside those
# folders and installs the package into it non-editably; the checkout stays a checkout.
#
# A LaunchAgent (not a LaunchDaemon) is deliberate: it runs in the user's session, so it can read the
# user's model cache, and it starts at login rather than at boot, which is what "the Air is awake" means.
#
# Usage:
#   deploy/install.sh              build or update the deployed copy, install, start, wait for /health
#   deploy/install.sh --status     show the job's state and its /health
#   deploy/install.sh --restart    stop and start it, keeping the installed copy
#   deploy/install.sh --uninstall  unload it and remove the installed copy (log and deployed copy kept)
#
# Idempotent: running it twice rebuilds the copy, reinstalls the plist and restarts the job.

set -euo pipefail

LABEL="com.autumn.vesper-voicebox"
PORT="8880"
REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
DEPLOY_DIR="${VESPER_HOME:-$HOME/Vesper}/voicebox"
VENV="$DEPLOY_DIR/.venv"
ENTRY="$VENV/bin/vesper-voicebox"
TEMPLATE="$REPO/voicebox/deploy/launchd/$LABEL.plist.in"
AGENT="$HOME/Library/LaunchAgents/$LABEL.plist"
LOG="$HOME/Library/Logs/vesper-voicebox.log"
DOMAIN="gui/$(id -u)"
# How long to wait for the socket to answer. A cold start loads the model: 13 s measured on an idle Air,
# 33 s after the previous process was killed, so the budget is generous. The wait accepts /health as soon
# as it answers at all: uvicorn answers "loading" while the model loads, and that already proves the
# service is up.
HEALTH_TIMEOUT_S=120
# The warm-up runs the whole load once, and may fetch a model the first time, so it gets more room.
WARMUP_TIMEOUT_S=300

die() {
	echo "install: $*" >&2
	exit 1
}

health() {
	curl -fsS --max-time 2 "http://127.0.0.1:$PORT/health" 2>/dev/null
}

# "ok" means the model is loaded, not merely that the process answers.
ready() {
	health | grep -q '"status":"ok"'
}

job_loaded() {
	launchctl print "$DOMAIN/$LABEL" >/dev/null 2>&1
}

stop_job() {
	if job_loaded; then
		launchctl bootout "$DOMAIN/$LABEL" >/dev/null 2>&1 || true
		# bootout returns once the job is gone from the domain, but the process can take a moment to
		# release the port. Wait for it rather than racing the bootstrap.
		for _ in $(seq 1 20); do
			job_loaded || return 0
			sleep 0.25
		done
		die "the job did not stop; check launchctl print $DOMAIN/$LABEL"
	fi
}

start_job() {
	launchctl bootstrap "$DOMAIN" "$AGENT"
	launchctl enable "$DOMAIN/$LABEL" >/dev/null 2>&1 || true
}

# A voice box started by hand holds the port, and two processes cannot. Stop it only if it is provably the
# voice box: killing whatever else happens to be on 8880 would be a much worse bug than a port conflict.
stop_hand_started() {
	local pids pid command
	# Scoped to loopback on purpose. tailscaled holds its own listener on the tailnet IP at the same port
	# once `tailscale serve` is configured, and that is not a conflict: the service binds 127.0.0.1 and
	# tailscaled proxies to it. Asking about every address would turn a healthy setup into a refusal.
	pids="$(lsof -tiTCP@"127.0.0.1:$PORT" -sTCP:LISTEN 2>/dev/null || true)"
	[ -n "$pids" ] || return 0
	for pid in $pids; do
		command="$(ps -p "$pid" -o command= 2>/dev/null || true)"
		case "$command" in
		*vesper-voicebox*)
			echo "install: stopping the hand-started voice box (pid $pid)"
			kill -TERM "$pid" 2>/dev/null || true
			;;
		*)
			die "port $PORT is held by pid $pid, which is not the voice box: $command"
			;;
		esac
	done
	for _ in $(seq 1 20); do
		[ -z "$(lsof -tiTCP@"127.0.0.1:$PORT" -sTCP:LISTEN 2>/dev/null || true)" ] && return 0
		sleep 0.25
	done
	die "port $PORT is still held after asking the old process to stop"
}

# The deployed copy: a venv outside the protected folders with the package installed into it, not linked
# back to the checkout. An editable install would put a .pth pointing at ~/Documents and be refused again.
deploy() {
	command -v uv >/dev/null 2>&1 || die "uv is not installed; see docs/BUILD.md"
	[ -f "$REPO/voicebox/pyproject.toml" ] || die "no voicebox/pyproject.toml under $REPO"

	mkdir -p "$DEPLOY_DIR"
	if [ ! -x "$VENV/bin/python" ]; then
		echo "install: creating $VENV"
	fi
	# --seed because spaCy fetches its English model by shelling out to pip or uv; a bare uv venv has
	# neither and the fetch fails. --allow-existing because this must be safe to run again.
	uv venv --python 3.13 --seed --allow-existing "$VENV" >/dev/null
	echo "install: installing $REPO/voicebox into the deployed venv"
	VIRTUAL_ENV="$VENV" uv pip install --python "$VENV/bin/python" --quiet "$REPO/voicebox"

	[ -x "$ENTRY" ] || die "$ENTRY was not created by the install"
	[ -f "$TEMPLATE" ] || die "missing template at $TEMPLATE"

	mkdir -p "$(dirname "$AGENT")" "$(dirname "$LOG")"
	# | as the delimiter because the substitutions are paths.
	sed -e "s|@ENTRY@|$ENTRY|g" -e "s|@WORKDIR@|$DEPLOY_DIR|g" -e "s|@LOG@|$LOG|g" \
		"$TEMPLATE" >"$AGENT"
	plutil -lint "$AGENT" >/dev/null || die "$AGENT is not a valid plist"
}

wait_for_health() {
	for _ in $(seq 1 $((HEALTH_TIMEOUT_S * 2))); do
		if health >/dev/null; then
			return 0
		fi
		sleep 0.5
	done
	return 1
}

# A first run in the user's own environment, before the job exists.
#
# Why: the model's first load fetches whatever is missing (spaCy's English model, a voice file) and does
# it by finding a pip or a uv. launchd gives a job PATH=/usr/bin:/bin:/usr/sbin:/sbin, where neither
# exists, so the same fetch fails at login. Warm it here, where the shell's PATH is intact, and the
# service starts with nothing left to install.
warm_up() {
	echo "install: warming up once so the service has nothing to fetch at login"
	"$ENTRY" --host 127.0.0.1 --port "$PORT" >>"$LOG" 2>&1 &
	local pid=$!
	local waited=0
	while [ "$waited" -lt $((WARMUP_TIMEOUT_S * 2)) ]; do
		if ready; then
			kill -TERM "$pid" 2>/dev/null || true
			wait "$pid" 2>/dev/null || true
			return 0
		fi
		kill -0 "$pid" 2>/dev/null || break
		sleep 0.5
		waited=$((waited + 1))
	done
	kill -TERM "$pid" 2>/dev/null || true
	wait "$pid" 2>/dev/null || true
	return 1
}

install() {
	deploy
	stop_job
	stop_hand_started
	if ! warm_up; then
		echo "install: the warm-up did not reach a loaded model in ${WARMUP_TIMEOUT_S} s" >&2
		tail -n 20 "$LOG" >&2 2>/dev/null || true
		die "fix the log above, then run this again"
	fi
	start_job

	if wait_for_health; then
		echo "install: $LABEL is up"
		health
		echo
		echo "  log:      $LOG"
		echo "  status:   $0 --status"
		echo "  restart:  $0 --restart"
		return 0
	fi

	echo "install: the job loaded but /health did not answer within ${HEALTH_TIMEOUT_S} s" >&2
	echo "install: last 20 log lines" >&2
	tail -n 20 "$LOG" >&2 2>/dev/null || true
	echo "install: the job was left loaded so it can keep retrying; run $0 --uninstall to remove it" >&2
	exit 1
}

status() {
	if job_loaded; then
		echo "$LABEL: loaded"
		# POSIX bracket class, not `\s`: this runs under BSD grep on macOS, and the portable spelling is
		# one character longer and never in question.
		launchctl print "$DOMAIN/$LABEL" 2>/dev/null | grep -E "^[[:space:]]+(state|pid|last exit code)" || true
	else
		echo "$LABEL: not loaded"
	fi
	if body="$(health)"; then
		echo "/health: $body"
	else
		echo "/health: no answer on 127.0.0.1:$PORT"
	fi
}

case "${1:-install}" in
install) install ;;
--status) status ;;
--restart)
	job_loaded || die "$LABEL is not installed; run $0"
	stop_job
	start_job
	wait_for_health || die "it did not come back up; see $LOG"
	echo "restart: up"
	health
	echo
	;;
--uninstall)
	stop_job
	rm -f "$AGENT"
	echo "uninstall: removed $AGENT"
	echo "uninstall: kept $DEPLOY_DIR and $LOG"
	;;
*)
	die "unknown option ${1}; use --status, --restart or --uninstall"
	;;
esac
