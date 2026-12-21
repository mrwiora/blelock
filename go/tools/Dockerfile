# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Go toolchain + dbus-daemon for the integration tests.
FROM golang:1.26-trixie
RUN apt-get -qq update \
    && DEBIAN_FRONTEND=noninteractive apt-get -qq install -y --no-install-recommends dbus-daemon >/dev/null \
    && rm -rf /var/lib/apt/lists/*
