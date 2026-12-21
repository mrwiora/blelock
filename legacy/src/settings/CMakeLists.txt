# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later

# Shared between the kded module and the KCM so both read the exact same
# schema, defaults and limits.
add_library(proximitylock_settings STATIC)
set_target_properties(proximitylock_settings PROPERTIES POSITION_INDEPENDENT_CODE ON)
kconfig_add_kcfg_files(proximitylock_settings proximitylocksettings.kcfgc GENERATE_MOC)
target_sources(proximitylock_settings PRIVATE settingsvalidation.cpp settingsvalidation.h)
target_include_directories(proximitylock_settings PUBLIC ${CMAKE_CURRENT_SOURCE_DIR} ${CMAKE_CURRENT_BINARY_DIR})
target_link_libraries(proximitylock_settings PUBLIC KF6::ConfigCore KF6::ConfigGui proximitylock_core)

install(FILES proximitylock.kcfg DESTINATION ${KDE_INSTALL_KCFGDIR})
