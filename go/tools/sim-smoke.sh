#!/bin/sh
# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Smoke test of the real binaries: proximitysim serve + proximitylockd on the
# simulated buses, driven by the CLI. Runs inside the build container
# (go/tools/test.sh smoke); expects both binaries in $BIN.
set -eu
BIN=${BIN:?}
export XDG_RUNTIME_DIR=$(mktemp -d)   # container-local, removed with the container
chmod 700 "$XDG_RUNTIME_DIR"
sim=$BIN/proximitysim

"$sim" serve >/dev/null &
SERVE=$!
trap 'kill $SERVE $DAEMON $WATCH 2>/dev/null || true' EXIT
DAEMON= WATCH=
for i in $(seq 50); do "$sim" env >/dev/null 2>&1 && break; sleep 0.1; done

"$sim" exec -- "$BIN/proximitylockd" 2>"$XDG_RUNTIME_DIR/daemon.log" &
DAEMON=$!
"$sim" watch >"$XDG_RUNTIME_DIR/watch.log" 2>&1 &
WATCH=$!

"$sim" distance 1
sleep 3
"$sim" walk 15 3
sleep 12
"$sim" status | tee "$XDG_RUNTIME_DIR/status.txt"
cat "$XDG_RUNTIME_DIR/watch.log"

grep -q 'State="Present"' "$XDG_RUNTIME_DIR/watch.log"  || { echo "FAIL: never Present"; exit 1; }
grep -q 'State="Departing"' "$XDG_RUNTIME_DIR/watch.log" || { echo "FAIL: never Departing"; exit 1; }
grep -q 'State="Locked"' "$XDG_RUNTIME_DIR/watch.log"   || { echo "FAIL: never Locked"; cat "$XDG_RUNTIME_DIR/daemon.log"; exit 1; }
grep -Eq '^Locked +true' "$XDG_RUNTIME_DIR/status.txt"  || { echo "FAIL: simulated screen not locked"; exit 1; }
echo "SIM SMOKE OK: device walked away, daemon estimated, departed and locked"
