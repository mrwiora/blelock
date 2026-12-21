# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later
#
# KDE integration for proximitylockd: presentation only. All logic,
# validation and config writes stay in the Go daemon (../go).
# Built from the top-level CMakeLists.txt.

add_definitions(-DTRANSLATION_DOMAIN=\"kcm_proximitylockd\")

add_subdirectory(kcm)

# Plasma widget: a pure QML package, installed as data.
install(DIRECTORY plasmoid/org.kde.proximitylockd DESTINATION ${KDE_INSTALL_DATADIR}/plasma/plasmoids)
