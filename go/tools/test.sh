#!/bin/sh
# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Build, vet and test the Go daemon in a container (the host has no Go toolchain).
#   go/tools/test.sh            vet + unit + integration tests (race detector on)
#   go/tools/test.sh tidy       additionally update go.mod/go.sum (source mounted read-write)
#   go/tools/test.sh vuln       additionally run govulncheck (needs network)
#   go/tools/test.sh smoke      additionally run the real binaries against the simulator
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/.." && pwd)
image=proximitylock-go-build
mode=ro
[ "${1:-}" = tidy ] && mode=rw

pull=
[ "${1:-}" = vuln ] && pull=--pull   # newest Go patch release for the scan
docker build -q $pull -t "$image" "$here" >/dev/null
docker run --rm \
    -v "$root":/src:"$mode" \
    -v proximitylock-go-cache:/cache \
    -e GOMODCACHE=/cache/mod -e GOCACHE=/cache/build -e GOFLAGS=-buildvcs=false \
    -e HOST_IDS="$(id -u):$(id -g)" \
    -w /src "$image" sh -c '
        set -eu
        if [ "${1:-}" = tidy ]; then go mod tidy && chown "$HOST_IDS" go.mod go.sum; fi
        test -z "$(gofmt -l .)" || { gofmt -l .; echo "gofmt: files need formatting" >&2; exit 1; }
        go vet ./...
        go test -race -timeout 5m -count=1 ./...
        mkdir -p /tmp/bin
        CGO_ENABLED=0 go build -trimpath -buildmode=pie -ldflags=-s -o /tmp/bin/ ./cmd/...
        ls -l /tmp/bin
        if [ "${1:-}" = smoke ]; then BIN=/tmp/bin tools/sim-smoke.sh; fi
        if [ "${1:-}" = vuln ]; then go run golang.org/x/vuln/cmd/govulncheck@latest ./...; fi
    ' sh "${1:-}"
