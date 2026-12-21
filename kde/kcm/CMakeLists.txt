# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later

kcmutils_add_qml_kcm(kcm_proximitylockd SOURCES kcmproximitylockd.cpp)
target_link_libraries(kcm_proximitylockd PRIVATE KF6::CoreAddons KF6::I18n KF6::KCMUtilsQuick)
