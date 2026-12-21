// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#pragma once

#include "distanceestimator.h"
#include "proximitypolicy.h"
#include "rssifilter.h"
#include "settingsvalidation.h"

#include <QObject>
#include <QPointer>
#include <QTimer>

#include <optional>

namespace ProximityLock
{

class ProximitySource;
class SessionLocker;

/**
 * Glue between a ProximitySource, the decision logic and a SessionLocker.
 * Contains no Bluetooth or D-Bus specifics so it can be driven by fakes.
 */
class ProximityLockController : public QObject
{
    Q_OBJECT
public:
    ProximityLockController(ProximitySource *source, SessionLocker *locker, QObject *parent = nullptr);
    ~ProximityLockController() override;

    void applyConfig(const MonitorConfig &config);

    ProximityPolicy::State state() const;
    ProximityPolicy::LockReason lockReason() const;
    std::optional<double> filteredRssi() const;
    std::optional<double> estimatedDistance() const;
    bool sourceAvailable() const;
    QString sourceStatus() const;
    QString deviceName() const;
    QString lastLockError() const;

    void setTickInterval(std::chrono::milliseconds interval);

Q_SIGNALS:
    void statusChanged();
    void stateChanged(ProximityLock::ProximityPolicy::State state);
    void lockRequested(ProximityLock::ProximityPolicy::LockReason reason);
    void lockFailed(const QString &error);

private:
    void onSample(int rssi);
    void onSourceAvailability(bool available);
    void onSessionLocked(bool locked);
    void evaluate();
    void afterInput();

    QPointer<ProximitySource> m_source;
    QPointer<SessionLocker> m_locker;
    ProximityPolicy m_policy;
    RssiFilter m_filter;
    std::optional<DistanceEstimator> m_estimator;
    MonitorConfig m_config;
    QTimer m_tick;
    ProximityPolicy::State m_lastState = ProximityPolicy::State::Disabled;
    QString m_lastLockError;
};

}
