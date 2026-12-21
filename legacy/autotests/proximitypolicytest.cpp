// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#include "proximitypolicy.h"

#include <QTest>

#include <limits>

using namespace ProximityLock;
using namespace std::chrono_literals;
using State = ProximityPolicy::State;
using Reason = ProximityPolicy::LockReason;

namespace
{
ProximityPolicy::Config testConfig()
{
    ProximityPolicy::Config c;
    c.lockDistance = 3.0;
    c.hysteresis = 1.0; // arm at <= 2 m
    c.lockDelay = 10s;
    c.signalLossTimeout = 30s;
    c.lockRetryInterval = 5s;
    c.minimumSamplesToArm = 3;
    return c;
}

struct Fixture {
    ProximityPolicy policy;
    Clock::time_point now{};
    int samples = 0;

    Fixture()
    {
        QVERIFY(policy.setConfig(testConfig()));
        policy.setEnabled(true);
        policy.setSourceAvailable(true);
    }
    void sample(double meters)
    {
        policy.addDistance(meters, ++samples, now);
    }
    ProximityPolicy::Action advance(std::chrono::milliseconds dt)
    {
        now += dt;
        return policy.evaluate(now);
    }
    void arm()
    {
        for (int i = 0; i < 3; ++i) {
            sample(1.0);
            advance(200ms);
        }
        QCOMPARE(policy.state(), State::Present);
    }
};
}

class ProximityPolicyTest : public QObject
{
    Q_OBJECT
private Q_SLOTS:
    void startsDisabled()
    {
        ProximityPolicy p;
        QCOMPARE(p.state(), State::Disabled);
        QVERIFY(!p.evaluate(Clock::time_point{} + 1h).requestLock);
    }

    void disabledNeverLocks()
    {
        ProximityPolicy p;
        p.setSourceAvailable(true);
        p.addDistance(50.0, 10, Clock::time_point{});
        p.setSourceAvailable(false);
        QVERIFY(!p.evaluate(Clock::time_point{} + 1h).requestLock);
        QCOMPARE(p.state(), State::Disabled);
    }

    void rejectsInvalidConfig_data()
    {
        QTest::addColumn<int>("which");
        QTest::newRow("zero distance") << 0;
        QTest::newRow("hysteresis >= distance") << 1;
        QTest::newRow("negative hysteresis") << 2;
        QTest::newRow("zero delay") << 3;
        QTest::newRow("zero loss timeout") << 4;
        QTest::newRow("zero samples") << 5;
        QTest::newRow("nan distance") << 6;
        QTest::newRow("zero retry") << 7;
    }
    void rejectsInvalidConfig()
    {
        QFETCH(int, which);
        auto c = testConfig();
        switch (which) {
        case 0: c.lockDistance = 0; break;
        case 1: c.hysteresis = 3.0; break;
        case 2: c.hysteresis = -1.0; break;
        case 3: c.lockDelay = 0ms; break;
        case 4: c.signalLossTimeout = 0ms; break;
        case 5: c.minimumSamplesToArm = 0; break;
        case 6: c.lockDistance = std::numeric_limits<double>::quiet_NaN(); break;
        case 7: c.lockRetryInterval = 0ms; break;
        }
        ProximityPolicy p;
        const auto before = p.config().lockDistance;
        QVERIFY(!p.setConfig(c));
        QCOMPARE(p.config().lockDistance, before);
    }

    void waitsForPresenceWithoutLocking()
    {
        Fixture f;
        QCOMPARE(f.policy.state(), State::WaitingForPresence);
        // Device far away / absent from the start: never lock (no lock loop at login).
        f.sample(20.0);
        QVERIFY(!f.advance(1h).requestLock);
        f.policy.setSourceAvailable(false);
        QVERIFY(!f.advance(1h).requestLock);
        QCOMPARE(f.policy.state(), State::WaitingForPresence);
    }

    void needsMinimumSamplesToArm()
    {
        Fixture f;
        f.sample(1.0);
        f.sample(1.0);
        QCOMPARE(f.policy.state(), State::WaitingForPresence);
        f.sample(1.0);
        QCOMPARE(f.policy.state(), State::Present);
    }

    void doesNotArmBetweenThresholds()
    {
        Fixture f;
        for (int i = 0; i < 10; ++i) {
            f.sample(2.5); // between arm (2 m) and lock (3 m)
        }
        QCOMPARE(f.policy.state(), State::WaitingForPresence);
    }

    void doesNotArmWhileSourceUnavailable()
    {
        Fixture f;
        f.policy.setSourceAvailable(false);
        for (int i = 0; i < 5; ++i) {
            f.sample(1.0);
        }
        QCOMPARE(f.policy.state(), State::WaitingForPresence);
    }

    void locksAfterSustainedDistance()
    {
        Fixture f;
        f.arm();
        f.sample(5.0);
        QCOMPARE(f.policy.state(), State::Departing);
        for (int i = 0; i < 9; ++i) {
            QVERIFY(!f.advance(1s).requestLock);
            f.sample(5.0);
        }
        const auto action = f.advance(1s);
        QVERIFY(action.requestLock);
        QCOMPARE(action.reason, Reason::DeviceAway);
        QCOMPARE(f.policy.state(), State::Locking);
    }

    void briefExcursionDoesNotLock()
    {
        Fixture f;
        f.arm();
        f.sample(5.0);
        QVERIFY(!f.advance(5s).requestLock);
        f.sample(1.5); // back within arm distance
        QCOMPARE(f.policy.state(), State::Present);
        QVERIFY(!f.advance(20s).requestLock);
    }

    void hysteresisKeepsDeparting()
    {
        Fixture f;
        f.arm();
        f.sample(5.0);
        f.advance(5s);
        f.sample(2.5); // closer than lock distance but not within arm distance
        QCOMPARE(f.policy.state(), State::Departing);
        QVERIFY(f.advance(5s).requestLock);
    }

    void locksOnSignalLoss()
    {
        Fixture f;
        f.arm();
        QVERIFY(!f.advance(29s).requestLock);
        const auto action = f.advance(1s);
        QVERIFY(action.requestLock);
        QCOMPARE(action.reason, Reason::SignalLost);
    }

    void locksWhenBluetoothBecomesUnavailable()
    {
        Fixture f;
        f.arm();
        f.policy.setSourceAvailable(false);
        const auto action = f.advance(0ms);
        QVERIFY(action.requestLock);
        QCOMPARE(action.reason, Reason::BluetoothUnavailable);
    }

    void retriesUntilConfirmed()
    {
        Fixture f;
        f.arm();
        f.policy.setSourceAvailable(false);
        QVERIFY(f.advance(0ms).requestLock);
        QVERIFY(!f.advance(4s).requestLock);
        QVERIFY(f.advance(1s).requestLock);
        // A stale "unlocked" report must not cancel the pending lock.
        f.policy.setSessionLocked(false);
        QCOMPARE(f.policy.state(), State::Locking);
        QVERIFY(f.advance(5s).requestLock);
        f.policy.setSessionLocked(true);
        QCOMPARE(f.policy.state(), State::Locked);
        QVERIFY(!f.advance(1h).requestLock);
    }

    void samplesWhileLockingDoNotCancel()
    {
        Fixture f;
        f.arm();
        f.sample(10.0);
        QVERIFY(f.advance(10s).requestLock);
        f.sample(0.5); // device returns before the lock is confirmed
        QCOMPARE(f.policy.state(), State::Locking);
        QVERIFY(f.advance(5s).requestLock);
    }

    void unlockRequiresPresenceAgain()
    {
        Fixture f;
        f.arm();
        f.policy.setSessionLocked(true); // e.g. user locked manually
        QCOMPARE(f.policy.state(), State::Locked);
        f.advance(1h);
        f.policy.setSessionLocked(false);
        QCOMPARE(f.policy.state(), State::WaitingForPresence);
        // Device not around after unlock: no immediate re-lock.
        QVERIFY(!f.advance(1h).requestLock);
        f.arm();
    }

    void disablingCancelsPendingLock()
    {
        Fixture f;
        f.arm();
        f.policy.setSourceAvailable(false);
        QVERIFY(f.advance(0ms).requestLock);
        f.policy.setEnabled(false);
        QCOMPARE(f.policy.state(), State::Disabled);
        QVERIFY(!f.advance(1h).requestLock);
    }

    void enablingWhileLockedStaysLocked()
    {
        ProximityPolicy p;
        QVERIFY(p.setConfig(testConfig()));
        p.setSessionLocked(true);
        p.setEnabled(true);
        QCOMPARE(p.state(), State::Locked);
    }

    void ignoresInvalidDistances()
    {
        Fixture f;
        for (int i = 0; i < 5; ++i) {
            f.policy.addDistance(std::numeric_limits<double>::quiet_NaN(), 10, f.now);
            f.policy.addDistance(-1.0, 10, f.now);
        }
        QCOMPARE(f.policy.state(), State::WaitingForPresence);
        // Invalid input does not count as a sign of life once armed either.
        f.arm();
        f.advance(29s);
        f.policy.addDistance(std::numeric_limits<double>::quiet_NaN(), 10, f.now);
        QVERIFY(f.advance(1s).requestLock);
    }
};

QTEST_GUILESS_MAIN(ProximityPolicyTest)
#include "proximitypolicytest.moc"
