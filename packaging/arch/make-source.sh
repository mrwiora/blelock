#!/bin/sh
# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Creates the source tarball for the PKGBUILD from the working tree (also
# uncommitted changes) and pins its SHA-256 in the PKGBUILD.
#   packaging/arch/make-source.sh
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
ver=$(sed -n 's/^pkgver=//p' "$here/PKGBUILD")
name=proximitylock-$ver
tar -C "$root" --transform "s,^,$name/," \
    --exclude='kde/.screenshots' --exclude='build*' --exclude='.git' \
    -czf "$here/$name.tar.gz" CMakeLists.txt LICENSES README.md SECURITY.md go kde
sum=$(sha256sum "$here/$name.tar.gz" | cut -d' ' -f1)
sed -i "s/^sha256sums=.*/sha256sums=('$sum')/" "$here/PKGBUILD"
echo "$here/$name.tar.gz $sum"
