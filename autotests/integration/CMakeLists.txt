# SPDX-FileCopyrightText: 2026 proximitylock contributors
# SPDX-License-Identifier: GPL-2.0-or-later

find_program(DBUS_DAEMON_EXECUTABLE dbus-daemon)
if(NOT DBUS_DAEMON_EXECUTABLE)
    message(WARNING "dbus-daemon not found, integration tests disabled")
    return()
endif()

add_executable(proximitylock_fakeservices fakeservices.cpp)
target_link_libraries(proximitylock_fakeservices PRIVATE Qt6::DBus)

add_executable(controllerintegrationtest controllerintegrationtest.cpp)
target_link_libraries(controllerintegrationtest PRIVATE proximitylock_daemon Qt6::Test)
target_compile_definitions(controllerintegrationtest PRIVATE
    FAKESERVICES_EXECUTABLE="$<TARGET_FILE:proximitylock_fakeservices>")
add_dependencies(controllerintegrationtest proximitylock_fakeservices)

add_test(NAME controllerintegrationtest
    COMMAND ${CMAKE_CURRENT_SOURCE_DIR}/run-with-private-buses.sh $<TARGET_FILE:controllerintegrationtest>)
set_tests_properties(controllerintegrationtest PROPERTIES TIMEOUT 300)
