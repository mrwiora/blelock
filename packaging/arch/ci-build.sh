#!/bin/sh
# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Builds the Arch packages in a clean archlinux container (CI or local):
#   packaging/arch/ci-build.sh VERSION OUTDIR
# VERSION must be X.Y.Z and equal project(VERSION) in CMakeLists.txt.
# Runs as root inside the container; makepkg itself runs as an unprivileged user.
set -eu

version=${1:?usage: ci-build.sh VERSION OUTDIR}
out=${2:?usage: ci-build.sh VERSION OUTDIR}
root=$(cd "$(dirname "$0")/../.." && pwd)

# Validate before using the value anywhere.
printf '%s' "$version" | grep -Eqx '[0-9]+\.[0-9]+\.[0-9]+' \
    || { echo "error: version must be X.Y.Z" >&2; exit 1; }
# The release tag must match the version declared in the source, so the
# package, the CMake project and the Plasma widget all report the same version.
project_version=$(sed -n 's/^project(proximitylock VERSION \([0-9.]*\).*/\1/p' "$root/CMakeLists.txt")
widget_version=$(sed -n 's/.*"Version": "\([0-9.]*\)".*/\1/p' "$root/kde/plasmoid/org.kde.proximitylockd/metadata.json")
if [ "$version" != "$project_version" ] || [ "$version" != "$widget_version" ]; then
    echo "::error::Release/tag version $version does not match the source (CMakeLists.txt project(VERSION) $project_version, widget metadata.json $widget_version). Set both to $version, commit, and point the tag at that commit." >&2
    exit 1
fi

# Build dependencies only (makepkg -d): the runtime dependencies (plasma-workspace, …)
# are not needed to build. dbus provides dbus-daemon for the integration tests in check().
pacman -Syu --noconfirm --needed base-devel go cmake ninja extra-cmake-modules \
    qt6-declarative kcmutils dbus >/dev/null

id builder >/dev/null 2>&1 || useradd --create-home --shell /bin/sh builder
work=$(mktemp -d)
cp -a "$root/." "$work/src"
chown -R builder: "$work"

su builder -c "
    set -eu
    cd '$work/src/packaging/arch'
    sed -i 's/^pkgver=.*/pkgver=$version/; s/^pkgrel=.*/pkgrel=1/' PKGBUILD
    ./make-source.sh
    makepkg --nodeps --noconfirm --cleanbuild
"

mkdir -p "$out"
cp "$work/src/packaging/arch/"*.pkg.tar.zst "$out/"
(cd "$out" && sha256sum -- *.pkg.tar.zst > SHA256SUMS)
ls -l "$out"
cat "$out/SHA256SUMS"
