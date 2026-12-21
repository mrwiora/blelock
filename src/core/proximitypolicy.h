// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#pragma once

#include "rssifilter.h"

#include <chrono>
#include <optional>

namespace ProximityLock
{

/**
 * Decides *when* to lock. Pure state machine: inputs are events with the
 * time they happened at, output is whether a lock must be requested now.
 *
 * Security properties:
 *  - It can only ever request a lock; nothing here can unlock a session.
 *  - Once armed (device seen near), every loss of information - signal lost,
 *    Bluetooth unavailable, device unpaired - leads to a lock (fail closed).
 *  - A requested lock is repeated until the session reports it is locked.
 *  - It never arms on a single sample, and re-arms only after an unlock once
 *    the device has been seen near again (no lock loop when it is absent).
 */
class ProximityPolicy
{
public:
    enum class State {
        Disabled, ///< Feature switched off or configuration unusable.
        WaitingForPresence, ///< Enabled, but the device has not (yet) been seen near.
        Present, ///< Armed: device near.
        Departing, ///< Armed: device beyond the lock distance, lock delay running.
        Locking, ///< Lock requested, waiting for confirmation (requests are repeated).
        Locked, ///< Session is locked; waiting for the user to unlock.
    };

    enum class LockReason {
        None,
        DeviceAway,
        SignalLost,
        BluetoothUnavailable,
    };

    struct Config {
        double lockDistance = 3.0; ///< metres
        double hysteresis = 1.0; ///< metres; arm distance = lockDistance - hysteresis
        std::chrono::milliseconds lockDelay{10000};
        std::chrono::milliseconds signalLossTimeout{30000};
        std::chrono::milliseconds lockRetryInterval{5000};
        int minimumSamplesToArm = 3;

        bool isValid() const;
        double armDistance() const;
    };

    struct Action {
        bool requestLock = false;
        LockReason reason = LockReason::None;
    };

    ProximityPolicy();

    /// Returns false and keeps the previous configuration if @p config is invalid.
    bool setConfig(const Config &config);
    const Config &config() const;

    void setEnabled(bool enabled);
    void setSourceAvailable(bool available);
    void setSessionLocked(bool locked);

    /**
     * A new distance estimate derived from a fresh sample.
     * @p sampleCount is the number of samples the estimate is based on.
     */
    void addDistance(double meters, int sampleCount, Clock::time_point now);

    /// Advances timers. Call periodically and after every input.
    Action evaluate(Clock::time_point now);

    State state() const;
    LockReason lockReason() const;
    bool isArmed() const;

    static const char *stateName(State state);
    static const char *reasonName(LockReason reason);

private:
    void enterLocking(LockReason reason);
    void enterIdleState();

    Config m_config;
    State m_state = State::Disabled;
    LockReason m_reason = LockReason::None;
    bool m_enabled = false;
    bool m_sourceAvailable = false;
    bool m_sessionLocked = false;
    std::optional<Clock::time_point> m_lastSample;
    std::optional<Clock::time_point> m_departingSince;
    std::optional<Clock::time_point> m_lastLockRequest;
};

}
