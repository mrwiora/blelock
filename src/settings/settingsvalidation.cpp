// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#include "settingsvalidation.h"

#include "bluetoothaddress.h"
#include "proximitylocksettings.h"

#include <algorithm>
#include <cmath>

namespace ProximityLock
{

namespace
{
// Limits mirror proximitylock.kcfg; repeated here so a hand-edited or
// corrupted file cannot push values outside what the logic was designed for.
bool inRange(double value, double min, double max)
{
    return std::isfinite(value) && value >= min && value <= max;
}
}

ValidatedConfig validateSettings(const ProximityLockSettings &settings)
{
    ValidatedConfig result;
    MonitorConfig &config = result.config;

    const auto fail = [&result](const QString &message) {
        result.config.enabled = false;
        result.error = message;
        return result;
    };

    if (!settings.enabled()) {
        return result; // disabled, nothing else matters
    }

    const auto address = normalizedBluetoothAddress(settings.deviceAddress());
    if (!address) {
        return fail(QStringLiteral("No valid Bluetooth device address configured"));
    }
    config.deviceAddress = *address;

    if (!inRange(settings.lockDistance(), 0.5, 30.0) || !inRange(settings.hysteresis(), 0.1, 10.0)) {
        return fail(QStringLiteral("Lock distance or hysteresis out of range"));
    }
    if (settings.lockDelay() < 2 || settings.lockDelay() > 300 || settings.signalLossTimeout() < 5 || settings.signalLossTimeout() > 600) {
        return fail(QStringLiteral("Lock delay or signal loss timeout out of range"));
    }
    if (settings.rssiAtOneMeter() < -100 || settings.rssiAtOneMeter() > -20 || !inRange(settings.pathLossExponent(), 1.5, 5.0)) {
        return fail(QStringLiteral("Calibration values out of range"));
    }

    config.policy.lockDistance = settings.lockDistance();
    // Keep the arm distance meaningful: at least half the lock distance.
    config.policy.hysteresis = std::min(settings.hysteresis(), settings.lockDistance() / 2.0);
    config.policy.lockDelay = std::chrono::seconds(settings.lockDelay());
    config.policy.signalLossTimeout = std::chrono::seconds(settings.signalLossTimeout());
    config.calibration.rssiAtOneMeter = settings.rssiAtOneMeter();
    config.calibration.pathLossExponent = settings.pathLossExponent();

    if (!config.policy.isValid() || !DistanceEstimator::create(config.calibration)) {
        return fail(QStringLiteral("Inconsistent configuration"));
    }

    config.enabled = true;
    return result;
}

}
