#!/bin/sh
# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Usage (from the repository root):
#   tools/container/build-and-test.sh            build + unit + integration tests
#   tools/container/build-and-test.sh smoke      additionally run the kded6 smoke test
#
# The source tree is mounted read-only; the build lives in a named volume.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
image=proximitylock-build

docker build -q -t "$image" "$here" >/dev/null
docker run --rm \
    -v "$root":/src:ro \
    -v proximitylock-build:/build \
    "$image" sh -c '
        set -eu
        cmake -S /src -B /build -G Ninja -DCMAKE_BUILD_TYPE=RelWithDebInfo -DCMAKE_INSTALL_PREFIX=/usr >/dev/null
        ninja -C /build
        ctest --test-dir /build --output-on-failure
        if [ "${1:-}" = smoke ]; then
            /src/autotests/integration/run-with-private-buses.sh /src/tools/container/kded-smoke.sh
        fi
    ' sh "${1:-}"
