# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later
#
# Builds the Go programs with the Go toolchain and installs the daemon with
# its systemd user unit, preset, D-Bus activation file and notification
# identity. Built from the top-level CMakeLists.txt.

set(GO_OUT ${CMAKE_CURRENT_BINARY_DIR}/bin)
set(GO_PROGRAMS proximitylockd)
if(PROXIMITYLOCK_DEVTOOLS)
    list(APPEND GO_PROGRAMS proximitysim)
endif()

# Go caches its own build; the target always runs and is a no-op when nothing
# changed. CGO is not needed (pure Go, godbus) and stays off. GOFLAGS from the
# environment (e.g. -mod=readonly from a package build) are honoured.
foreach(program ${GO_PROGRAMS})
    add_custom_target(${program}_go ALL
        COMMAND ${CMAKE_COMMAND} -E env CGO_ENABLED=0
                ${GO_EXECUTABLE} build -trimpath -buildmode=pie
                -o ${GO_OUT}/${program} ./cmd/${program}
        WORKING_DIRECTORY ${CMAKE_CURRENT_SOURCE_DIR}
        BYPRODUCTS ${GO_OUT}/${program}
        COMMENT "Building ${program} (Go)"
        USES_TERMINAL VERBATIM)
endforeach()

# The daemon is started by systemd / D-Bus activation, not by users.
set(PROXIMITYLOCKD_BINARY ${KDE_INSTALL_FULL_LIBEXECDIR}/proximitylockd)
install(PROGRAMS ${GO_OUT}/proximitylockd DESTINATION ${KDE_INSTALL_LIBEXECDIR})

configure_file(packaging/proximitylockd.service.in ${CMAKE_CURRENT_BINARY_DIR}/proximitylockd.service @ONLY)
install(FILES ${CMAKE_CURRENT_BINARY_DIR}/proximitylockd.service DESTINATION ${KDE_INSTALL_SYSTEMDUSERUNITDIR})

# Enabled for every user by default (the daemon idles until a device is chosen).
cmake_path(GET KDE_INSTALL_SYSTEMDUSERUNITDIR PARENT_PATH SYSTEMD_DIR)
install(FILES packaging/80-proximitylockd.preset DESTINATION ${SYSTEMD_DIR}/user-preset)

# Opening the settings page or widget starts the daemon through systemd.
install(FILES packaging/org.kde.proximitylockd.service DESTINATION ${KDE_INSTALL_DBUSSERVICEDIR})

# Identity for desktop notifications.
install(FILES packaging/proximitylockd.desktop DESTINATION ${KDE_INSTALL_APPDIR})

if(PROXIMITYLOCK_DEVTOOLS)
    install(PROGRAMS ${GO_OUT}/proximitysim DESTINATION ${KDE_INSTALL_BINDIR} COMPONENT devtools)
endif()

if(BUILD_TESTING)
    add_test(NAME go-tests COMMAND ${GO_EXECUTABLE} test -count=1 ./... WORKING_DIRECTORY ${CMAKE_CURRENT_SOURCE_DIR})
endif()
