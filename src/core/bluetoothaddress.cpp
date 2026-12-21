// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#include "bluetoothaddress.h"

namespace ProximityLock
{

std::optional<QString> normalizedBluetoothAddress(const QString &input)
{
    // "XX:XX:XX:XX:XX:XX": 17 characters. Check the length before anything else.
    constexpr qsizetype addressLength = 17;
    if (input.size() != addressLength) {
        return std::nullopt;
    }

    QString result;
    result.reserve(addressLength);
    for (qsizetype i = 0; i < addressLength; ++i) {
        const QChar c = input.at(i);
        if (i % 3 == 2) {
            if (c != QLatin1Char(':')) {
                return std::nullopt;
            }
            result.append(c);
            continue;
        }
        const char16_t u = c.unicode();
        const bool hex = (u >= u'0' && u <= u'9') || (u >= u'a' && u <= u'f') || (u >= u'A' && u <= u'F');
        if (!hex) {
            return std::nullopt;
        }
        result.append(c.toUpper());
    }

    // 00:00:00:00:00:00 is BDADDR_ANY in BlueZ, never a real remote device.
    if (result == QLatin1String("00:00:00:00:00:00")) {
        return std::nullopt;
    }
    return result;
}

}
