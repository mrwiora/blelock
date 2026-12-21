# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Build/test environment with the current Plasma / KDE Frameworks / Qt stack.
FROM archlinux:latest
RUN pacman -Syu --noconfirm --needed \
        base-devel cmake ninja extra-cmake-modules \
        qt6-base qt6-declarative qt6-tools \
        bluez-qt kconfig kcoreaddons kdbusaddons ki18n knotifications kcmutils kirigami kded \
        plasma-workspace breeze breeze-icons qqc2-desktop-style \
        dbus xorg-server-xvfb imagemagick \
    && pacman -Scc --noconfirm
