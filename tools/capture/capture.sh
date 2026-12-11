#!/usr/bin/env bash
# capture.sh: the U-18 capture run (route B of research/onscreen-spike.md).
# Builds the dingfycapture-tagged app into dist-capture/, launches it on
# this machine (the Mac mini, over plain ssh via mini.sh: the app captures
# its own windows in-process, so no Screen Recording or Accessibility
# grant is needed), and writes out/capture/:
#
#   statusitem.png  menu.png              the menu bar's own appearance
#   panel-{light,dark}.png                panel under the real status item
#   settings-{none,token,basic}-{light,dark}.png   whole Settings windows
#   manifest.txt                          the commit these came from
#
# The commit comes from DINGFY_CAPTURE_COMMIT when set (the Mac mini sync
# has no .git), else from git HEAD in this checkout. Each run starts the
# app with HOME in capture-home/ and --nsgo-appearance light|dark|system,
# commands it through the file DINGFY_CAPTURE_CMD names, and stops it; no
# Dingfy process is left. Afterwards the release app is rebuilt without
# tags into dist/. Usage on the Mac mini, through mini.sh:
#
#   DINGFY_WORKTREE=<worktree> <item folder>/mini.sh \
#     env DINGFY_CAPTURE_COMMIT="$(git rev-parse HEAD)" bash tools/capture/capture.sh
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
TOOLS="$ROOT/tools/capture"
OUT="$ROOT/out/capture"
RUNS="$ROOT/out/runs"
DISTCAP="$ROOT/dist-capture"
HOMEDIR="$ROOT/capture-home"
APP_PID=""
CMD=""
LOG=""

fail() {
	echo "capture.sh: $*" >&2
	exit 1
}

COMMIT="${DINGFY_CAPTURE_COMMIT:-}"
if [ -z "$COMMIT" ]; then
	COMMIT="$(git -C "$ROOT" rev-parse HEAD 2>/dev/null || true)"
fi
[ -n "$COMMIT" ] || fail "no commit: set DINGFY_CAPTURE_COMMIT=<sha> (the Mac mini sync has no .git) or run in a checkout"
command -v jq >/dev/null 2>&1 || fail "jq not found (capture.sh reads wintool JSON with it)"

# No Dingfy from this script is left running, on success or failure.
cleanup() {
	if [ -n "${APP_PID:-}" ] && kill -0 "$APP_PID" 2>/dev/null; then
		kill "$APP_PID" 2>/dev/null || true
	fi
}
trap cleanup EXIT

mkdir -p "$OUT" "$RUNS" "$HOMEDIR"

if [ ! -x "$TOOLS/wintool" ] || [ "$TOOLS/wintool.swift" -nt "$TOOLS/wintool" ]; then
	echo "compiling wintool…"
	swiftc -O -o "$TOOLS/wintool" "$TOOLS/wintool.swift"
fi

echo "building tagged capture app (GOFLAGS=-tags=dingfycapture)…"
(cd "$ROOT" && GOFLAGS=-tags=dingfycapture go tool nsgo build -target macos_arm64 -installers=false)
rm -rf "$DISTCAP"
mkdir -p "$DISTCAP"
PKG="$(ls -d "$ROOT"/dist/Dingfy-*-macos_arm64 2>/dev/null | head -n 1 || true)"
[ -n "$PKG" ] || fail "no built package under dist/"
mv "$PKG" "$DISTCAP/"
APP_BIN="$(ls "$DISTCAP"/Dingfy-*-macos_arm64/Dingfy.app/Contents/MacOS/Dingfy 2>/dev/null | head -n 1 || true)"
[ -x "$APP_BIN" ] || fail "built binary not found under dist-capture/"
echo "capture app: $APP_BIN"

# start_run <name> <auth none|token|basic> <light|dark|system>: launch the
# capture app with HOME in capture-home/ and wait until it is ready.
# Sets CMD LOG APP_PID.
start_run() {
	local dir="$RUNS/$1"
	mkdir -p "$dir"
	CMD="$dir/cmd"
	LOG="$dir/app.log"
	rm -f "$CMD" "$LOG" "$CMD.tmp"
	HOME="$HOMEDIR" DINGFY_CAPTURE_AUTH="$2" DINGFY_CAPTURE_CMD="$CMD" \
		"$APP_BIN" --nsgo-appearance="$3" >"$LOG" 2>&1 &
	APP_PID=$!
	# Ready when the app's own log says its command loop is up (start
	# created the tray before that); CGWindowList never marks the status
	# item's window onscreen, so this is the reliable signal.
	local i=0
	while [ "$i" -lt 60 ]; do
		if ! kill -0 "$APP_PID" 2>/dev/null; then
			echo "capture.sh: app died at start; log:" >&2
			cat "$LOG" >&2
			exit 1
		fi
		if grep -Fq "event=commands" "$LOG" 2>/dev/null; then
			sleep 0.5
			return 0
		fi
		sleep 0.25
		i=$((i + 1))
	done
	echo "capture.sh: app never became ready; log:" >&2
	cat "$LOG" >&2
	exit 1
}

# cmdline <line>: hand one command to the app (written atomically) and
# give its poll loop time to act.
cmdline() {
	printf '%s\n' "$*" >"$CMD.tmp"
	mv "$CMD.tmp" "$CMD"
	sleep "${WAIT:-0.8}"
}

# wait_log <fixed string>: wait until the app's stderr log holds it.
wait_log() {
	local i=0
	while [ "$i" -lt "${2:-40}" ]; do
		if grep -Fq "$1" "$LOG"; then
			return 0
		fi
		sleep 0.25
		i=$((i + 1))
	done
	echo "capture.sh: timed out waiting for log line: $1" >&2
	tail -n 20 "$LOG" >&2
	exit 1
}

# wait_win <jq select filter>: wait until an on-screen window of the app
# matches, echo its CGWindow id.
wait_win() {
	local i=0 id=""
	while [ "$i" -lt 40 ]; do
		id="$("$TOOLS/wintool" list "$APP_PID" 2>/dev/null | jq -r "$1" | head -n 1)"
		if [ -n "$id" ]; then
			echo "$id"
			return 0
		fi
		sleep 0.25
		i=$((i + 1))
	done
	echo "capture.sh: no on-screen window matching: $1" >&2
	"$TOOLS/wintool" list "$APP_PID" >&2 || true
	exit 1
}

stop_run() {
	if [ -n "${APP_PID:-}" ]; then
		kill "$APP_PID" 2>/dev/null || true
		wait "$APP_PID" 2>/dev/null || true
		APP_PID=""
	fi
	sleep 0.5
}

check_png() {
	[ -s "$1" ] || fail "missing or empty capture: $1"
}

echo "status item, menu and dump (auth none, appearance system)…"
start_run sys none system
cmdline dump
wait_log "event=dump" 40
cmdline button "$OUT/statusitem.png"
wait_log "event=button-captured" 40
check_png "$OUT/statusitem.png"
cmdline trayclick right
MID="$(wait_win 'select(.onscreen and .layer==101) | .id')"
cmdline capture "$MID" "$OUT/menu.png"
wait_log "path=$OUT/menu.png" 40
check_png "$OUT/menu.png"
cmdline key 0 escape
sleep 0.5
stop_run

for look in light dark; do
	echo "panel ($look, auth none)…"
	start_run "panel-$look" none "$look"
	# showpanel anchors the panel under the placed status item; a posted
	# tray click toggles it but NSGo bounds it by the button window's
	# off-screen frame, leaving it clamped at the screen's bottom-left.
	cmdline showpanel
	PW="$(wait_win 'select(.onscreen and .w==360) | .id')"
	cmdline capture "$PW" "$OUT/panel-$look.png"
	wait_log "path=$OUT/panel-$look.png" 40
	check_png "$OUT/panel-$look.png"
	stop_run
done

for mode in none token basic; do
	for look in light dark; do
		echo "settings (auth $mode, $look)…"
		start_run "settings-$mode-$look" "$mode" "$look"
		cmdline settings
		SID="$(wait_win 'select(.onscreen and .w==520) | .id')"
		cmdline capture "$SID" "$OUT/settings-$mode-$look.png"
		wait_log "path=$OUT/settings-$mode-$look.png" 40
		check_png "$OUT/settings-$mode-$look.png"
		stop_run
	done
done

printf 'commit %s\n' "$COMMIT" >"$OUT/manifest.txt"

echo "rebuilding release app without tags into dist/…"
(cd "$ROOT" && env -u GOFLAGS go tool nsgo build -target macos_arm64 -installers=false)

if pgrep -f "$APP_BIN" >/dev/null 2>&1; then
	pgrep -fl "$APP_BIN" >&2 || true
	fail "a capture Dingfy process is still running"
fi

echo "capture.sh: wrote $OUT"
ls -l "$OUT"
