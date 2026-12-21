// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#pragma once

#include <QObject>
#include <QString>

namespace ProximityLock
{

/**
 * Supplies signal strength samples for one remote device.
 * Implementations must only emit *fresh* samples (received after start()),
 * never cached values, and must report availability truthfully: anything that
 * prevents samples from arriving makes the source unavailable.
 */
class ProximitySource : public QObject
{
    Q_OBJECT
public:
    using QObject::QObject;
    ~ProximitySource() override = default;

    /// Starts (or retargets) monitoring of @p address (canonical BD_ADDR).
    virtual void start(const QString &address) = 0;
    virtual void stop() = 0;

    virtual bool isAvailable() const = 0;
    /// Human readable reason when not available, for status display and logs.
    virtual QString unavailableReason() const = 0;
    /// Display name of the monitored device, if known.
    virtual QString deviceName() const = 0;

Q_SIGNALS:
    void rssiSampled(int rssi);
    void availabilityChanged(bool available);
};

}
