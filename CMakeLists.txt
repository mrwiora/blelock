# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later
#
# One build for everything: the Go daemon (go/, built with `go build`), the
# System Settings page and the Plasma widget (kde/).
#
#   cmake -B build -DCMAKE_INSTALL_PREFIX=/usr
#   cmake --build build
#   sudo cmake --install build
cmake_minimum_required(VERSION 3.22)
project(proximitylock VERSION 0.3.0 LANGUAGES CXX)

find_package(ECM 6.10 REQUIRED NO_MODULE)
set(CMAKE_MODULE_PATH ${ECM_MODULE_PATH})
include(KDEInstallDirs)
include(KDECMakeSettings)
include(KDECompilerSettings NO_POLICY_SCOPE)
include(FeatureSummary)

option(PROXIMITYLOCK_DEVTOOLS "Build and install proximitysim (simulator for development and tests)" OFF)
add_feature_info(PROXIMITYLOCK_DEVTOOLS PROXIMITYLOCK_DEVTOOLS "proximitysim device simulator")

find_package(Qt6 6.8 REQUIRED COMPONENTS Core Qml Quick)
find_package(KF6 6.10 REQUIRED COMPONENTS CoreAddons I18n KCMUtils)
find_program(GO_EXECUTABLE go REQUIRED)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)

add_subdirectory(go)
add_subdirectory(kde)

feature_summary(WHAT ALL FATAL_ON_MISSING_REQUIRED_PACKAGES)
