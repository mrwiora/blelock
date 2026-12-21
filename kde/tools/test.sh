#!/bin/sh
# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Build everything from the top-level CMakeLists.txt in the Plasma container,
# install it, check the install layout, then test the KDE integration against
# the installed daemon and simulator.
#   kde/tools/test.sh      screenshots go to kde/.screenshots/ (gitignored)
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
shots="$root/kde/.screenshots"
mkdir -p "$shots"

docker build -q -t proximitylock-kde "$here" >/dev/null
docker run --rm -v "$root":/src:ro -v proximitylock-go-cache:/cache -v "$shots":/shots \
    -e GOMODCACHE=/cache/mod -e GOCACHE=/cache/build -e GOFLAGS=-buildvcs=false \
    -e HOST_IDS="$(id -u):$(id -g)" proximitylock-kde sh /src/kde/tools/in-container.sh
