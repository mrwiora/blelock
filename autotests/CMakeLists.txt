# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later

include(ECMAddTests)

ecm_add_tests(
    bluetoothaddresstest.cpp
    distanceestimatortest.cpp
    proximitypolicytest.cpp
    rssifiltertest.cpp
    LINK_LIBRARIES proximitylock_core Qt6::Test
)

ecm_add_test(settingsvalidationtest.cpp
    TEST_NAME settingsvalidationtest
    LINK_LIBRARIES proximitylock_settings Qt6::Test
)

add_subdirectory(integration)
