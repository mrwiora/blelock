#!/bin/sh
# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Runs "$@" with two fresh, private dbus-daemons acting as session and system
# bus, so tests never touch the real bluetoothd, screen locker or logind.
set -eu

start_bus() {
    # Prints "<address> <pid>"
    dbus-daemon --session --fork --print-address=1 --print-pid=1 | tr '\n' ' '
}

set -- "$@"
read -r SESSION_ADDR SESSION_PID <<EOT
$(start_bus)
EOT
read -r SYSTEM_ADDR SYSTEM_PID <<EOT
$(start_bus)
EOT
trap 'kill "$SESSION_PID" "$SYSTEM_PID" 2>/dev/null || true' EXIT INT TERM

DBUS_SESSION_BUS_ADDRESS=$SESSION_ADDR \
DBUS_SYSTEM_BUS_ADDRESS=$SYSTEM_ADDR \
PROXIMITYLOCK_PRIVATE_BUSES=1 \
    "$@"
