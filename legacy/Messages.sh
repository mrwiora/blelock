#!/bin/sh
# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later
# Translation extraction, run by KDE's scripty ($EXTRACT_QML_STRINGS etc. are provided there).
$XGETTEXT $(find src -name '*.cpp' -o -name '*.qml') -o "$podir/proximitylock.pot"
