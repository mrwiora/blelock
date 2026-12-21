// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// End-to-end: real BluezProximitySource (BluezQt + discovery session) and real
// ScreenSaverLocker against fake bluetoothd / kscreenlocker on private buses.

#include "bluezproximitysource.h"
#include "proximitylockcontroller.h"
#include "screensaverlocker.h"

#include <QDBusConnection>
#include <QDBusConnectionInterface>
#include <QDBusInterface>
#include <QDBusReply>
#include <QProcess>
#include <QSignalSpy>
#include <QTest>

#include <memory>

using namespace ProximityLock;
using namespace std::chrono_literals;
using State = ProximityPolicy::State;
using Reason = ProximityPolicy::LockReason;

namespace
{
const QString deviceAddress = QStringLiteral("AA:BB:CC:DD:EE:FF");
// Calibration -60 dBm @ 1 m, n = 2  =>  -60 dBm = 1 m, -85 dBm ~ 17.8 m.
constexpr int nearRssi = -60;
constexpr int farRssi = -85;
}

class ControllerIntegrationTest : public QObject
{
    Q_OBJECT

    QProcess m_fake;
    std::unique_ptr<QDBusInterface> m_control;
    std::unique_ptr<BluezProximitySource> m_source;
    std::unique_ptr<ScreenSaverLocker> m_locker;
    std::unique_ptr<ProximityLockController> m_controller;

    template<typename T>
    T control(const char *method, const QVariantList &args = {})
    {
        const QDBusMessage reply = m_control->callWithArgumentList(QDBus::Block, QString::fromLatin1(method), args);
        if (reply.type() != QDBusMessage::ReplyMessage) {
            qWarning() << "control call failed" << method << reply.errorMessage();
            return T{};
        }
        if constexpr (std::is_void_v<T>) {
            return;
        } else {
            return qdbus_cast<T>(reply.arguments().value(0));
        }
    }
    void call(const char *method, const QVariantList &args = {})
    {
        const QDBusMessage reply = m_control->callWithArgumentList(QDBus::Block, QString::fromLatin1(method), args);
        QVERIFY2(reply.type() == QDBusMessage::ReplyMessage, qPrintable(reply.errorMessage()));
    }

    MonitorConfig config() const
    {
        MonitorConfig c;
        c.enabled = true;
        c.deviceAddress = deviceAddress;
        c.policy.lockDistance = 3.0;
        c.policy.hysteresis = 1.0;
        c.policy.lockDelay = 2s;
        c.policy.signalLossTimeout = 5s; // the minimum the settings allow
        c.policy.lockRetryInterval = 1s;
        c.calibration = {double(nearRssi), 2.0};
        return c;
    }

    void startController(const MonitorConfig &c)
    {
        m_source = std::make_unique<BluezProximitySource>();
        m_locker = std::make_unique<ScreenSaverLocker>(QDBusConnection::sessionBus(), QDBusConnection::systemBus());
        m_locker->setConfirmationTimeout(1s);
        m_controller = std::make_unique<ProximityLockController>(m_source.get(), m_locker.get());
        m_controller->setTickInterval(100ms);
        m_controller->applyConfig(c);
    }

    void arm()
    {
        call("SetAdvertising", {true, nearRssi, 4});
        QTRY_COMPARE_WITH_TIMEOUT(m_controller->state(), State::Present, 5000);
    }

private Q_SLOTS:
    void initTestCase()
    {
        QVERIFY2(qEnvironmentVariableIsSet("PROXIMITYLOCK_PRIVATE_BUSES"), "run via run-with-private-buses.sh");
        m_fake.setProcessChannelMode(QProcess::ForwardedChannels);
        m_fake.start(QStringLiteral(FAKESERVICES_EXECUTABLE), {});
        QVERIFY(m_fake.waitForStarted());
        QTRY_VERIFY_WITH_TIMEOUT(QDBusConnection::sessionBus().interface()->isServiceRegistered(QStringLiteral("org.kde.proximitylock.FakeServices")), 5000);
        m_control = std::make_unique<QDBusInterface>(QStringLiteral("org.kde.proximitylock.FakeServices"),
                                                     QStringLiteral("/control"),
                                                     QStringLiteral("org.kde.proximitylock.FakeServicesControl"));
        QVERIFY(m_control->isValid());
    }

    void init()
    {
        call("Reset");
    }

    void cleanup()
    {
        m_controller.reset();
        m_locker.reset();
        m_source.reset();
        // Let BlueZ-side state settle (discovery client disconnects).
        QTest::qWait(200);
    }

    void cleanupTestCase()
    {
        m_fake.terminate();
        m_fake.waitForFinished();
    }

    void discoveryUsesDedicatedConnectionAndProximityFilter()
    {
        startController(config());
        QTRY_VERIFY_WITH_TIMEOUT(m_source->isAvailable(), 5000);

        const QStringList clients = control<QStringList>("DiscoveryClients");
        QCOMPARE(clients.size(), 1);
        // Not the shared default system bus connection used by BluezQt / other kded modules.
        QVERIFY(clients.first() != QDBusConnection::systemBus().baseService());

        const QVariantMap filter = control<QVariantMap>("DiscoveryFilter", {clients.first()});
        QCOMPARE(filter.value(QStringLiteral("Transport")).toString(), QStringLiteral("le"));
        QCOMPARE(filter.value(QStringLiteral("DuplicateData")).toBool(), true);
        QCOMPARE(filter.value(QStringLiteral("RSSI")).toInt(), -127);
        QCOMPARE(filter.value(QStringLiteral("RSSI.type")).toString(), QStringLiteral("short"));

        // Destroying the source ends its discovery session.
        m_controller.reset();
        m_source.reset();
        QTRY_VERIFY_WITH_TIMEOUT(control<QStringList>("DiscoveryClients").isEmpty(), 5000);
    }

    void waitsForPresenceAndDoesNotLockWhileAbsent()
    {
        startController(config());
        QTRY_VERIFY_WITH_TIMEOUT(m_source->isAvailable(), 5000);
        QCOMPARE(m_controller->state(), State::WaitingForPresence);
        call("SetAdvertising", {true, farRssi, 4});
        QTest::qWait(7000); // longer than lock delay and signal loss timeout
        QCOMPARE(m_controller->state(), State::WaitingForPresence);
        QCOMPARE(control<int>("LockCalls"), 0);
    }

    void locksWhenDeviceMovesAway()
    {
        startController(config());
        arm();
        QSignalSpy requested(m_controller.get(), &ProximityLockController::lockRequested);
        call("SetAdvertising", {true, farRssi, 4});
        QTRY_COMPARE_WITH_TIMEOUT(m_controller->state(), State::Departing, 5000);
        QTRY_COMPARE_WITH_TIMEOUT(control<bool>("Locked"), true, 6000);
        QTRY_COMPARE_WITH_TIMEOUT(m_controller->state(), State::Locked, 2000);
        QCOMPARE(requested.size(), 1);
        QCOMPARE(requested.first().first().value<Reason>(), Reason::DeviceAway);
    }

    void unlockWithDeviceAwayDoesNotRelockThenRearms()
    {
        startController(config());
        arm();
        call("SetAdvertising", {true, farRssi, 4});
        QTRY_COMPARE_WITH_TIMEOUT(m_controller->state(), State::Locked, 10000);
        QCOMPARE(control<int>("LockCalls"), 1);

        call("Unlock");
        QTRY_COMPARE_WITH_TIMEOUT(m_controller->state(), State::WaitingForPresence, 2000);
        QTest::qWait(7000);
        QCOMPARE(control<int>("LockCalls"), 1);

        arm(); // coming back re-arms
    }

    void stationaryDeviceWithConstantRssiStaysArmed()
    {
        // BlueZ emits no PropertiesChanged for an unchanged RSSI; the source must
        // restart discovery so a still-present device is not mistaken for lost.
        startController(config());
        arm();
        call("SetAdvertising", {true, nearRssi, 0});
        const int startsBefore = control<int>("StartDiscoveryCalls");
        QTest::qWait(12000); // > 2x signal loss timeout
        QCOMPARE(m_controller->state(), State::Present);
        QCOMPARE(control<int>("LockCalls"), 0);
        QVERIFY(control<int>("StartDiscoveryCalls") > startsBefore);
    }

    void locksOnSignalLoss()
    {
        startController(config());
        arm();
        QSignalSpy requested(m_controller.get(), &ProximityLockController::lockRequested);
        call("SetAdvertising", {false, nearRssi, 0});
        QTRY_COMPARE_WITH_TIMEOUT(m_controller->state(), State::Locked, 10000);
        QCOMPARE(requested.first().first().value<Reason>(), Reason::SignalLost);
    }

    void locksWhenAdapterPoweredOff()
    {
        startController(config());
        arm();
        QSignalSpy requested(m_controller.get(), &ProximityLockController::lockRequested);
        call("SetPowered", {false});
        QTRY_COMPARE_WITH_TIMEOUT(m_controller->state(), State::Locked, 3000);
        QCOMPARE(requested.first().first().value<Reason>(), Reason::BluetoothUnavailable);
    }

    void locksWhenDeviceRemoved()
    {
        startController(config());
        arm();
        QSignalSpy requested(m_controller.get(), &ProximityLockController::lockRequested);
        call("RemoveDevice");
        QTRY_COMPARE_WITH_TIMEOUT(m_controller->state(), State::Locked, 3000);
        QCOMPARE(requested.first().first().value<Reason>(), Reason::BluetoothUnavailable);
    }

    void unpairedDeviceIsNeverUsed()
    {
        call("RemoveDevice");
        call("ReAddDevice", {false});
        startController(config());
        call("SetAdvertising", {true, nearRssi, 4});
        QTest::qWait(2000);
        QVERIFY(!m_source->isAvailable());
        QCOMPARE(m_source->unavailableReason(), QStringLiteral("Device is not paired"));
        QCOMPARE(m_controller->state(), State::WaitingForPresence);
    }

    void failedLockIsReportedAndRetried()
    {
        startController(config());
        arm();
        call("SetLockFails", {true});
        QSignalSpy failed(m_controller.get(), &ProximityLockController::lockFailed);
        call("SetAdvertising", {false, nearRssi, 0});
        // ScreenSaver refuses, logind is absent on the private bus => failure reported.
        QTRY_VERIFY_WITH_TIMEOUT(failed.size() >= 1, 10000);
        QCOMPARE(m_controller->state(), State::Locking);
        // ...and the request is repeated until it succeeds.
        QTRY_VERIFY_WITH_TIMEOUT(control<int>("LockCalls") >= 2, 5000);
        call("SetLockFails", {false});
        QTRY_COMPARE_WITH_TIMEOUT(m_controller->state(), State::Locked, 5000);
    }

    void spoofedActiveChangedIsIgnored()
    {
        startController(config());
        arm();
        // Another session-bus client (not the owner of org.freedesktop.ScreenSaver)
        // claims the screen got locked. That must not pause monitoring.
        QDBusConnection spoofer = QDBusConnection::connectToBus(QString::fromLocal8Bit(qgetenv("DBUS_SESSION_BUS_ADDRESS")), QStringLiteral("spoofer"));
        QVERIFY(spoofer.isConnected());
        QDBusMessage signal = QDBusMessage::createSignal(QStringLiteral("/ScreenSaver"), QStringLiteral("org.freedesktop.ScreenSaver"), QStringLiteral("ActiveChanged"));
        signal << true;
        QVERIFY(spoofer.send(signal));
        QTest::qWait(500);
        QVERIFY(!m_locker->isLocked());
        QCOMPARE(m_controller->state(), State::Present);
        QDBusConnection::disconnectFromBus(QStringLiteral("spoofer"));
    }

    void disablingStopsDiscovery()
    {
        startController(config());
        QTRY_VERIFY_WITH_TIMEOUT(!control<QStringList>("DiscoveryClients").isEmpty(), 5000);
        MonitorConfig off = config();
        off.enabled = false;
        m_controller->applyConfig(off);
        QCOMPARE(m_controller->state(), State::Disabled);
        QTRY_VERIFY_WITH_TIMEOUT(control<QStringList>("DiscoveryClients").isEmpty(), 5000);
    }
};

QTEST_GUILESS_MAIN(ControllerIntegrationTest)
#include "controllerintegrationtest.moc"
