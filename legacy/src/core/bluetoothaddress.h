// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#pragma once

#include <QString>

#include <optional>

namespace ProximityLock
{

/**
 * Normalises a Bluetooth device address (BD_ADDR, Core Spec v5.4 Vol 2 Part B §1.2)
 * given as six colon separated hex octets. Returns the upper-case canonical form
 * or std::nullopt when the input is not exactly such an address. The value is
 * matched against BlueZ's Device1.Address, which always uses this form.
 */
std::optional<QString> normalizedBluetoothAddress(const QString &input);

}
