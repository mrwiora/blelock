# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later

kcmutils_add_qml_kcm(kcm_proximitylock SOURCES kcmproximitylock.cpp kcmproximitylock.h)
kcmutils_generate_module_data(kcm_proximitylock
    MODULE_DATA_HEADER proximitylockdata.h
    MODULE_DATA_CLASS_NAME ProximityLockData
    SETTINGS_HEADERS proximitylocksettings.h
    SETTINGS_CLASSES ProximityLockSettings
)
target_link_libraries(kcm_proximitylock PRIVATE
    proximitylock_settings
    Qt6::DBus
    Qt6::Qml
    KF6::BluezQt
    KF6::CoreAddons
    KF6::I18n
    KF6::KCMUtilsQuick
)
