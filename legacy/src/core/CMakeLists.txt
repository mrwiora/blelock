# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later

# Pure decision logic: no D-Bus, no Bluetooth, no KDE dependencies.
# Everything time-dependent takes the time as a parameter so it is testable.
add_library(proximitylock_core STATIC
    bluetoothaddress.cpp bluetoothaddress.h
    distanceestimator.cpp distanceestimator.h
    proximitypolicy.cpp proximitypolicy.h
    rssifilter.cpp rssifilter.h
    ${PROXIMITYLOCK_LOG_SRCS}
)
set_target_properties(proximitylock_core PROPERTIES POSITION_INDEPENDENT_CODE ON)
target_include_directories(proximitylock_core PUBLIC ${CMAKE_CURRENT_SOURCE_DIR} ${CMAKE_CURRENT_BINARY_DIR}/..)
target_link_libraries(proximitylock_core PUBLIC Qt6::Core)
