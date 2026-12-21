// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#include "proximitylockcontroller.h"

#include "proximitylock_debug.h"
#include "proximitysource.h"
#include "sessionlocker.h"

using namespace std::chrono_literals;

namespace ProximityLock
{

ProximityLockController::ProximityLockController(ProximitySource *source, SessionLocker *locker, QObject *parent)
    : QObject(parent)
    , m_source(source)
    , m_locker(locker)
{
    Q_ASSERT(source && locker);

    m_tick.setInterval(500ms);
    connect(&m_tick, &QTimer::timeout, this, &ProximityLockController::evaluate);

    connect(source, &ProximitySource::rssiSampled, this, &ProximityLockController::onSample);
    connect(source, &ProximitySource::availabilityChanged, this, &ProximityLockController::onSourceAvailability);
    connect(locker, &SessionLocker::lockedChanged, this, &ProximityLockController::onSessionLocked);
    connect(locker, &SessionLocker::lockFailed, this, [this](const QString &error) {
        m_lastLockError = error;
        qCCritical(PROXIMITYLOCK) << "Could not lock the session:" << error;
        Q_EMIT lockFailed(error);
        Q_EMIT statusChanged();
    });

    m_policy.setSessionLocked(locker->isLocked());
    m_policy.setSourceAvailable(source->isAvailable());
}

ProximityLockController::~ProximityLockController() = default;

void ProximityLockController::setTickInterval(std::chrono::milliseconds interval)
{
    m_tick.setInterval(interval);
}

void ProximityLockController::applyConfig(const MonitorConfig &config)
{
    m_estimator = DistanceEstimator::create(config.calibration);
    const bool usable = config.enabled && m_estimator && m_policy.setConfig(config.policy);
    const bool deviceChanged = config.deviceAddress != m_config.deviceAddress;
    m_config = config;

    if (!usable) {
        m_policy.setEnabled(false);
        m_tick.stop();
        if (m_source) {
            m_source->stop();
        }
        m_filter.reset();
        afterInput();
        return;
    }

    if (deviceChanged) {
        // Samples of a different device must not influence the new one.
        m_filter.reset();
        m_policy.setEnabled(false);
    }
    m_policy.setEnabled(true);
    m_source->start(config.deviceAddress);
    m_policy.setSourceAvailable(m_source->isAvailable());
    m_tick.start();
    afterInput();
}

void ProximityLockController::onSample(int rssi)
{
    const auto now = Clock::now();
    if (!m_estimator || !m_filter.addSample(rssi, now)) {
        return;
    }
    const double distance = m_estimator->distanceForRssi(*m_filter.estimate());
    m_policy.addDistance(distance, m_filter.sampleCount(), now);
    afterInput();
}

void ProximityLockController::onSourceAvailability(bool available)
{
    if (!available) {
        m_filter.reset();
    }
    m_policy.setSourceAvailable(available);
    afterInput();
}

void ProximityLockController::onSessionLocked(bool locked)
{
    if (!locked) {
        // Whatever was measured before the lock is stale now.
        m_filter.reset();
        m_lastLockError.clear();
    }
    m_policy.setSessionLocked(locked);
    afterInput();
}

void ProximityLockController::afterInput()
{
    evaluate();
    Q_EMIT statusChanged();
}

void ProximityLockController::evaluate()
{
    const ProximityPolicy::Action action = m_policy.evaluate(Clock::now());
    if (action.requestLock && m_locker) {
        qCInfo(PROXIMITYLOCK) << "Locking session, reason:" << ProximityPolicy::reasonName(action.reason);
        Q_EMIT lockRequested(action.reason);
        m_locker->requestLock();
    }

    const auto state = m_policy.state();
    if (state != m_lastState) {
        qCInfo(PROXIMITYLOCK) << "State" << ProximityPolicy::stateName(m_lastState) << "->" << ProximityPolicy::stateName(state);
        m_lastState = state;
        Q_EMIT stateChanged(state);
        Q_EMIT statusChanged();
    }
}

ProximityPolicy::State ProximityLockController::state() const
{
    return m_policy.state();
}

ProximityPolicy::LockReason ProximityLockController::lockReason() const
{
    return m_policy.lockReason();
}

std::optional<double> ProximityLockController::filteredRssi() const
{
    return m_filter.estimate();
}

std::optional<double> ProximityLockController::estimatedDistance() const
{
    const auto rssi = m_filter.estimate();
    if (!rssi || !m_estimator) {
        return std::nullopt;
    }
    return m_estimator->distanceForRssi(*rssi);
}

bool ProximityLockController::sourceAvailable() const
{
    return m_source && m_source->isAvailable();
}

QString ProximityLockController::sourceStatus() const
{
    return m_source ? m_source->unavailableReason() : QString();
}

QString ProximityLockController::deviceName() const
{
    return m_source ? m_source->deviceName() : QString();
}

QString ProximityLockController::lastLockError() const
{
    return m_lastLockError;
}

}
