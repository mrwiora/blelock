# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later

# Everything except the plugin entry point, so tests can link it.
add_library(proximitylock_daemon STATIC
    bluezproximitysource.cpp bluezproximitysource.h
    proximitylockcontroller.cpp proximitylockcontroller.h
    proximitysource.h
    screensaverlocker.cpp screensaverlocker.h
    sessionlocker.h
)
set_target_properties(proximitylock_daemon PROPERTIES POSITION_INDEPENDENT_CODE ON)
target_include_directories(proximitylock_daemon PUBLIC ${CMAKE_CURRENT_SOURCE_DIR})
target_link_libraries(proximitylock_daemon PUBLIC
    proximitylock_core
    proximitylock_settings
    Qt6::DBus
    KF6::BluezQt
)

kcoreaddons_add_plugin(proximitylock SOURCES proximitylockmodule.cpp proximitylockmodule.h INSTALL_NAMESPACE "kf6/kded")
target_link_libraries(proximitylock PRIVATE
    proximitylock_daemon
    KF6::DBusAddons
    KF6::I18n
    KF6::Notifications
    KF6::CoreAddons
)

install(FILES proximitylock.notifyrc DESTINATION ${KDE_INSTALL_KNOTIFYRCDIR})
