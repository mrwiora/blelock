#!/bin/sh
# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Runs inside the KDE container (kde/tools/test.sh): build and install the
# KCM and widget, start proximitysim + proximitylockd on private buses, run
# the QML tests, take screenshots and fail on QML errors.
set -eu
SHOTS=/shots
# Same configuration as packaging/arch/PKGBUILD.
cmake -S /src -B /build -G Ninja -DCMAKE_INSTALL_PREFIX=/usr -DKDE_INSTALL_LIBEXECDIR=lib \
    -DCMAKE_BUILD_TYPE=RelWithDebInfo -DBUILD_TESTING=OFF -DPROXIMITYLOCK_DEVTOOLS=ON >/dev/null
ninja -C /build
ninja -C /build install > "$(mktemp)"

echo "== install layout"
for f in /usr/lib/proximitylockd /usr/bin/proximitysim \
         /usr/lib/systemd/user/proximitylockd.service /usr/lib/systemd/user-preset/80-proximitylockd.preset \
         /usr/share/dbus-1/services/org.kde.proximitylockd.service /usr/share/applications/proximitylockd.desktop \
         /usr/lib/qt6/plugins/plasma/kcms/systemsettings/kcm_proximitylockd.so \
         /usr/share/plasma/plasmoids/org.kde.proximitylockd/metadata.json; do
    [ -e "$f" ] || { echo "FAIL: missing $f"; exit 1; }
done
grep -qx 'ExecStart=/usr/lib/proximitylockd' /usr/lib/systemd/user/proximitylockd.service \
    || { echo "FAIL: ExecStart not substituted"; exit 1; }
grep -q '^SystemdService=proximitylockd.service$' /usr/share/dbus-1/services/org.kde.proximitylockd.service \
    || { echo "FAIL: D-Bus activation file"; exit 1; }
systemd-analyze --user verify /usr/lib/systemd/user/proximitylockd.service 2>&1 | grep -v 'Failed to\|not executable' || true
echo "install layout OK"
BIN_DAEMON=/usr/lib/proximitylockd

cmp /src/kde/kcm/ui/DaemonClient.qml /src/kde/plasmoid/org.kde.proximitylockd/contents/ui/DaemonClient.qml \
    || { echo "FAIL: DaemonClient.qml copies differ"; exit 1; }

export XDG_RUNTIME_DIR=$(mktemp -d)
chmod 700 "$XDG_RUNTIME_DIR"
LOGS=$XDG_RUNTIME_DIR
sim=/usr/bin/proximitysim
"$sim" serve -name "Simulated Watch" >/dev/null &
SERVE=$!
PIDS="$SERVE"
trap 'kill $PIDS 2>/dev/null || true' EXIT
for i in $(seq 50); do "$sim" env >/dev/null 2>&1 && break; sleep 0.1; done
"$sim" exec -- "$BIN_DAEMON" 2>"$LOGS/daemon.log" &
PIDS="$PIDS $!"
"$sim" jitter 2
"$sim" distance 1

echo "== QML tests (DaemonClient against the real daemon)"
QT_QPA_PLATFORM=offscreen "$sim" exec -- /usr/lib/qt6/bin/qmltestrunner -input /src/kde/autotests

echo "== screenshots"
# Restore a usable configuration for the visual check.
"$sim" exec -- sh -c 'busctl --user >/dev/null 2>&1; true'
cat > "$XDG_RUNTIME_DIR/proximitysim/config/proximitylockd/proximitylockrc" <<CFG
[General]
Enabled=true
DeviceAddress=AA:BB:CC:DD:EE:FF
LockDistance=3
Hysteresis=1
LockDelay=10
SignalLossTimeout=30

[Calibration]
RssiAtOneMeter=-60
PathLossExponent=2
CFG
"$sim" distance 1.6
Xvfb :99 -screen 0 1280x1000x24 >/dev/null 2>&1 &
PIDS="$PIDS $!"
export DISPLAY=:99
sleep 7   # config poll (5 s) + arming

"$sim" exec -- kcmshell6 kcm_proximitylockd >"$LOGS/kcm.log" 2>&1 &
K=$!; PIDS="$PIDS $K"
sleep 8
import -window root "$SHOTS/kcm.png"
kill $K 2>/dev/null || true

"$sim" exec -- plasmawindowed org.kde.proximitylockd >"$LOGS/applet.log" 2>&1 &
A=$!; PIDS="$PIDS $A"
sleep 8
import -window root "$SHOTS/plasmoid.png"
kill $A 2>/dev/null || true

status=0
for f in kcm applet; do
    if grep -E "\.qml:[0-9]+|ReferenceError|TypeError|Cannot assign|is not a type|module .* is not installed" "$LOGS/$f.log"; then
        echo "FAIL: QML problems in $f"; status=1
    fi
done
chown "$HOST_IDS" "$SHOTS"/*.png
[ $status -eq 0 ] && echo "KDE OK: built, QML tests passed, KCM and widget load without QML errors"
exit $status
