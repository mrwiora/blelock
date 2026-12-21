#!/bin/sh
# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Installs the build into the (throw-away) container, starts the fake services
# and a real kded6 on private buses and checks that the module loads, picks up
# configuration changes and locks when the device moves away.
# Must run inside the container via run-with-private-buses.sh.
set -eu
[ -n "${PROXIMITYLOCK_PRIVATE_BUSES:-}" ] || { echo "run via run-with-private-buses.sh" >&2; exit 2; }
[ -f /.dockerenv ] || { echo "refusing to install outside the container" >&2; exit 2; }

cmake --install /build >/dev/null
export QT_QPA_PLATFORM=offscreen XDG_RUNTIME_DIR=/tmp/runtime
mkdir -p "$XDG_RUNTIME_DIR" && chmod 700 "$XDG_RUNTIME_DIR"

/build/bin/proximitylock_fakeservices & fake=$!
sleep 1
kded6 >/tmp/kded.log 2>&1 & kded=$!
trap 'kill $kded $fake 2>/dev/null || true' EXIT
sleep 3

q() { qdbus6 org.kde.kded6 /modules/proximitylock "org.kde.proximitylock.$1"; }
fail() { echo "SMOKE FAIL: $*" >&2; cat /tmp/kded.log >&2; exit 1; }

qdbus6 org.kde.kded6 /kded org.kde.kded6.loadedModules | grep -qx proximitylock || fail "module not loaded"
[ "$(q state)" = Disabled ] || fail "expected Disabled, got $(q state)"

kwriteconfig6 --file proximitylockrc --group General --key Enabled --type bool --notify true
kwriteconfig6 --file proximitylockrc --group General --key DeviceAddress --notify AA:BB:CC:DD:EE:FF
sleep 2
qdbus6 org.kde.proximitylock.FakeServices /control SetAdvertising true -60 4 >/dev/null
sleep 3
[ "$(q state)" = Present ] || fail "expected Present, got $(q state) / $(q statusMessage)"

qdbus6 org.kde.proximitylock.FakeServices /control SetAdvertising true -85 4 >/dev/null
sleep 15
[ "$(q state)" = Locked ] || fail "expected Locked, got $(q state)"
[ "$(qdbus6 org.kde.proximitylock.FakeServices /control Locked)" = true ] || fail "screen locker not locked"
echo "SMOKE OK: module loaded, configured via KConfigWatcher, armed, locked (reason $(q lockReason))"
