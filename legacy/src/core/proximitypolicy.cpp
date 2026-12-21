// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#include "proximitypolicy.h"

#include <cmath>

namespace ProximityLock
{

bool ProximityPolicy::Config::isValid() const
{
    return std::isfinite(lockDistance) && std::isfinite(hysteresis) //
        && lockDistance > 0.0 && hysteresis >= 0.0 && armDistance() > 0.0 //
        && lockDelay.count() > 0 && signalLossTimeout.count() > 0 && lockRetryInterval.count() > 0 //
        && minimumSamplesToArm >= 1;
}

double ProximityPolicy::Config::armDistance() const
{
    return lockDistance - hysteresis;
}

ProximityPolicy::ProximityPolicy() = default;

bool ProximityPolicy::setConfig(const Config &config)
{
    if (!config.isValid()) {
        return false;
    }
    m_config = config;
    return true;
}

const ProximityPolicy::Config &ProximityPolicy::config() const
{
    return m_config;
}

void ProximityPolicy::enterIdleState()
{
    m_departingSince.reset();
    m_lastLockRequest.reset();
    m_reason = LockReason::None;
    if (!m_enabled) {
        m_state = State::Disabled;
    } else if (m_sessionLocked) {
        m_state = State::Locked;
    } else {
        m_state = State::WaitingForPresence;
    }
}

void ProximityPolicy::enterLocking(LockReason reason)
{
    m_state = State::Locking;
    m_reason = reason;
    m_departingSince.reset();
    m_lastLockRequest.reset();
}

void ProximityPolicy::setEnabled(bool enabled)
{
    if (enabled == m_enabled) {
        return;
    }
    m_enabled = enabled;
    // Switching the feature off is an explicit user decision and cancels a
    // pending lock; switching it on never locks by itself.
    enterIdleState();
}

void ProximityPolicy::setSourceAvailable(bool available)
{
    m_sourceAvailable = available;
    if (!available && isArmed()) {
        enterLocking(LockReason::BluetoothUnavailable);
    }
}

void ProximityPolicy::setSessionLocked(bool locked)
{
    m_sessionLocked = locked;
    if (m_state == State::Disabled) {
        return;
    }
    if (locked) {
        // Confirms our own request, or the user locked manually.
        m_state = State::Locked;
        m_departingSince.reset();
        m_lastLockRequest.reset();
        return;
    }
    // An "unlocked" report only ends the Locked state. While Locking we keep
    // requesting: a stale "unlocked" must never cancel a pending lock.
    if (m_state == State::Locked) {
        m_lastSample.reset();
        enterIdleState();
    }
}

void ProximityPolicy::addDistance(double meters, int sampleCount, Clock::time_point now)
{
    if (!std::isfinite(meters) || meters < 0.0) {
        return;
    }
    m_lastSample = now;

    switch (m_state) {
    case State::WaitingForPresence:
        if (m_sourceAvailable && sampleCount >= m_config.minimumSamplesToArm && meters <= m_config.armDistance()) {
            m_state = State::Present;
        }
        break;
    case State::Present:
        if (meters > m_config.lockDistance) {
            m_state = State::Departing;
            m_departingSince = now;
        }
        break;
    case State::Departing:
        if (meters <= m_config.armDistance()) {
            m_state = State::Present;
            m_departingSince.reset();
        }
        break;
    case State::Disabled:
    case State::Locking:
    case State::Locked:
        break;
    }
}

ProximityPolicy::Action ProximityPolicy::evaluate(Clock::time_point now)
{
    if (isArmed()) {
        if (!m_sourceAvailable) {
            enterLocking(LockReason::BluetoothUnavailable);
        } else if (!m_lastSample || (now - *m_lastSample) >= m_config.signalLossTimeout) {
            enterLocking(LockReason::SignalLost);
        } else if (m_state == State::Departing && m_departingSince && (now - *m_departingSince) >= m_config.lockDelay) {
            enterLocking(LockReason::DeviceAway);
        }
    }

    if (m_state == State::Locking) {
        if (!m_lastLockRequest || (now - *m_lastLockRequest) >= m_config.lockRetryInterval) {
            m_lastLockRequest = now;
            return Action{true, m_reason};
        }
    }
    return {};
}

ProximityPolicy::State ProximityPolicy::state() const
{
    return m_state;
}

ProximityPolicy::LockReason ProximityPolicy::lockReason() const
{
    return m_reason;
}

bool ProximityPolicy::isArmed() const
{
    return m_state == State::Present || m_state == State::Departing;
}

const char *ProximityPolicy::stateName(State state)
{
    switch (state) {
    case State::Disabled:
        return "Disabled";
    case State::WaitingForPresence:
        return "WaitingForPresence";
    case State::Present:
        return "Present";
    case State::Departing:
        return "Departing";
    case State::Locking:
        return "Locking";
    case State::Locked:
        return "Locked";
    }
    return "Unknown";
}

const char *ProximityPolicy::reasonName(LockReason reason)
{
    switch (reason) {
    case LockReason::None:
        return "None";
    case LockReason::DeviceAway:
        return "DeviceAway";
    case LockReason::SignalLost:
        return "SignalLost";
    case LockReason::BluetoothUnavailable:
        return "BluetoothUnavailable";
    }
    return "Unknown";
}

}
