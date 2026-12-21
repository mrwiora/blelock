# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later

ecm_qt_declare_logging_category(PROXIMITYLOCK_LOG_SRCS
    HEADER proximitylock_debug.h
    IDENTIFIER PROXIMITYLOCK
    CATEGORY_NAME org.kde.proximitylock
    DESCRIPTION "Bluetooth proximity lock"
    DEFAULT_SEVERITY Info
    EXPORT PROXIMITYLOCK
)

add_subdirectory(core)
add_subdirectory(settings)
add_subdirectory(daemon)
add_subdirectory(kcm)

ecm_qt_install_logging_categories(
    EXPORT PROXIMITYLOCK
    FILE proximitylock.categories
    DESTINATION ${KDE_INSTALL_LOGGINGCATEGORIESDIR}
)
