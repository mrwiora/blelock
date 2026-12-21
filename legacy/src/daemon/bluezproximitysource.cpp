// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#include "bluezproximitysource.h"

#include "proximitylock_debug.h"
#include "rssifilter.h"

#include <BluezQt/Adapter>
#include <BluezQt/Device>
#include <BluezQt/InitManagerJob>
#include <BluezQt/Manager>

#include <QDBusMessage>
#include <QDBusPendingCallWatcher>
#include <QDBusPendingReply>

using namespace std::chrono_literals;

namespace ProximityLock
{

namespace
{
const QString bluezService = QStringLiteral("org.bluez");
const QString adapterInterface = QStringLiteral("org.bluez.Adapter1");
constexpr auto probeInterval = 1000ms;
// Restart discovery when no sample arrived for this long. Worst case until the
// next report: restartAfterMs + probeInterval + one advertising interval, which
// stays below the minimum signal loss timeout of 5 s.
constexpr qint64 restartAfterMs = 3000;

QString connectionName(const void *owner)
{
    return QStringLiteral("proximitylock-discovery-%1").arg(quintptr(owner), 0, 16);
}
}

BluezProximitySource::BluezProximitySource(QObject *parent)
    : ProximitySource(parent)
    , m_discoveryBus(QDBusConnection::connectToBus(QDBusConnection::SystemBus, connectionName(this)))
{
    m_reason = QStringLiteral("Connecting to the Bluetooth service");

    m_probeTimer.setInterval(probeInterval);
    connect(&m_probeTimer, &QTimer::timeout, this, &BluezProximitySource::probe);

    m_manager = new BluezQt::Manager(this);
    connect(m_manager, &BluezQt::Manager::operationalChanged, this, &BluezProximitySource::reevaluate);
    connect(m_manager, &BluezQt::Manager::bluetoothOperationalChanged, this, &BluezProximitySource::reevaluate);
    connect(m_manager, &BluezQt::Manager::deviceAdded, this, &BluezProximitySource::reevaluate);
    connect(m_manager, &BluezQt::Manager::deviceRemoved, this, &BluezProximitySource::reevaluate);
    connect(m_manager, &BluezQt::Manager::adapterRemoved, this, &BluezProximitySource::reevaluate);
    connect(m_manager, &BluezQt::Manager::adapterAdded, this, &BluezProximitySource::reevaluate);

    BluezQt::InitManagerJob *job = m_manager->init();
    connect(job, &BluezQt::InitManagerJob::result, this, [this](BluezQt::InitManagerJob *job) {
        if (job->error()) {
            qCWarning(PROXIMITYLOCK) << "Cannot initialise BluezQt:" << job->errorText();
            m_managerReady = false;
            setAvailable(false, QStringLiteral("Cannot connect to the Bluetooth service"));
            return;
        }
        m_managerReady = true;
        reevaluate();
    });
    job->start();
}

BluezProximitySource::~BluezProximitySource()
{
    stopDiscovery();
    QDBusConnection::disconnectFromBus(m_discoveryBus.name());
}

void BluezProximitySource::start(const QString &address)
{
    if (m_active && address == m_address) {
        return;
    }
    if (m_active) {
        stop();
    }
    m_address = address;
    m_active = true;
    reevaluate();
}

void BluezProximitySource::stop()
{
    m_active = false;
    m_address.clear();
    detachDevice();
    setAvailable(false, QStringLiteral("Monitoring stopped"));
}

bool BluezProximitySource::isAvailable() const
{
    return m_available;
}

QString BluezProximitySource::unavailableReason() const
{
    return m_available ? QString() : m_reason;
}

QString BluezProximitySource::deviceName() const
{
    return m_device ? m_device->name() : QString();
}

void BluezProximitySource::setAvailable(bool available, const QString &reason)
{
    const bool changed = available != m_available || reason != m_reason;
    m_available = available;
    m_reason = reason;
    if (changed) {
        qCInfo(PROXIMITYLOCK) << "Source available:" << available << reason;
        Q_EMIT availabilityChanged(available);
    }
}

void BluezProximitySource::reevaluate()
{
    if (!m_active) {
        return;
    }

    const auto unavailable = [this](const QString &reason) {
        detachDevice();
        setAvailable(false, reason);
    };

    if (!m_managerReady || !m_manager->isOperational()) {
        return unavailable(QStringLiteral("Bluetooth service is not running"));
    }
    if (!m_manager->isBluetoothOperational()) {
        return unavailable(QStringLiteral("Bluetooth is disabled"));
    }

    const BluezQt::DevicePtr device = m_manager->deviceForAddress(m_address);
    if (!device) {
        return unavailable(QStringLiteral("Device is not known to the Bluetooth service"));
    }
    // Only bonded devices: with LE privacy, BlueZ resolves the device's
    // rotating private addresses to its identity address using the IRK
    // exchanged during pairing. An unpaired device would be matched purely on
    // an address anyone can advertise.
    if (!device->isPaired()) {
        return unavailable(QStringLiteral("Device is not paired"));
    }
    if (device->isBlocked()) {
        return unavailable(QStringLiteral("Device is blocked"));
    }
    if (!device->adapter() || !device->adapter()->isPowered()) {
        return unavailable(QStringLiteral("Bluetooth adapter is powered off"));
    }

    if (device != m_device) {
        detachDevice();
        attachDevice(device);
    }
    if (!m_discoveryRequested) {
        startDiscovery();
    }
}

void BluezProximitySource::attachDevice(const BluezQt::DevicePtr &device)
{
    m_device = device;
    m_adapter = device->adapter();

    connect(m_device.data(), &BluezQt::Device::rssiChanged, this, &BluezProximitySource::onRssiChanged);
    connect(m_device.data(), &BluezQt::Device::pairedChanged, this, &BluezProximitySource::reevaluate);
    connect(m_device.data(), &BluezQt::Device::blockedChanged, this, &BluezProximitySource::reevaluate);
    connect(m_adapter.data(), &BluezQt::Adapter::poweredChanged, this, &BluezProximitySource::reevaluate);

    m_sinceLastSample.start();
    m_probeTimer.start();
}

void BluezProximitySource::detachDevice()
{
    m_probeTimer.stop();
    stopDiscovery();
    if (m_device) {
        disconnect(m_device.data(), nullptr, this, nullptr);
    }
    if (m_adapter) {
        disconnect(m_adapter.data(), nullptr, this, nullptr);
    }
    m_device.reset();
    m_adapter.reset();
}

void BluezProximitySource::startDiscovery()
{
    if (!m_adapter || !m_discoveryBus.isConnected()) {
        setAvailable(false, QStringLiteral("No connection to the system bus"));
        return;
    }
    m_discoveryRequested = true;
    m_discoveryAdapterPath = m_adapter->ubi();

    QDBusMessage filterCall = QDBusMessage::createMethodCall(bluezService, m_discoveryAdapterPath, adapterInterface, QStringLiteral("SetDiscoveryFilter"));
    const QVariantMap filter{
        {QStringLiteral("Transport"), QStringLiteral("le")},
        {QStringLiteral("DuplicateData"), true},
        {QStringLiteral("RSSI"), QVariant::fromValue<qint16>(-127)},
    };
    filterCall << filter;

    const QString adapterPath = m_discoveryAdapterPath;
    auto *filterWatcher = new QDBusPendingCallWatcher(m_discoveryBus.asyncCall(filterCall), this);
    connect(filterWatcher, &QDBusPendingCallWatcher::finished, this, [this, adapterPath](QDBusPendingCallWatcher *watcher) {
        watcher->deleteLater();
        const QDBusPendingReply<> reply = *watcher;
        if (adapterPath != m_discoveryAdapterPath || !m_discoveryRequested) {
            return; // superseded
        }
        if (reply.isError()) {
            qCWarning(PROXIMITYLOCK) << "SetDiscoveryFilter failed:" << reply.error().name() << reply.error().message();
            m_discoveryRequested = false;
            setAvailable(false, QStringLiteral("Cannot configure Bluetooth scanning"));
            return;
        }

        const QDBusMessage startCall = QDBusMessage::createMethodCall(bluezService, adapterPath, adapterInterface, QStringLiteral("StartDiscovery"));
        auto *startWatcher = new QDBusPendingCallWatcher(m_discoveryBus.asyncCall(startCall), this);
        connect(startWatcher, &QDBusPendingCallWatcher::finished, this, [this, adapterPath](QDBusPendingCallWatcher *watcher) {
            watcher->deleteLater();
            const QDBusPendingReply<> reply = *watcher;
            if (adapterPath != m_discoveryAdapterPath || !m_discoveryRequested) {
                return;
            }
            // InProgress: this client already has a running discovery session.
            if (reply.isError() && reply.error().name() != QLatin1String("org.bluez.Error.InProgress")) {
                qCWarning(PROXIMITYLOCK) << "StartDiscovery failed:" << reply.error().name() << reply.error().message();
                m_discoveryRequested = false;
                setAvailable(false, QStringLiteral("Cannot start Bluetooth scanning"));
                return;
            }
            qCDebug(PROXIMITYLOCK) << "Discovery running on" << adapterPath;
            setAvailable(true, QString());
        });
    });
}

void BluezProximitySource::stopDiscovery()
{
    if (!m_discoveryRequested) {
        return;
    }
    m_discoveryRequested = false;
    if (m_discoveryBus.isConnected() && !m_discoveryAdapterPath.isEmpty()) {
        const QDBusMessage call = QDBusMessage::createMethodCall(bluezService, m_discoveryAdapterPath, adapterInterface, QStringLiteral("StopDiscovery"));
        // Fire and forget: errors (e.g. adapter gone) need no handling, the
        // session ends with the adapter or with our connection anyway.
        m_discoveryBus.asyncCall(call);
    }
    m_discoveryAdapterPath.clear();
}

void BluezProximitySource::probe()
{
    if (!m_active || !m_device || !m_discoveryRequested) {
        return;
    }
    const bool silent = m_sinceLastSample.elapsed() >= restartAfterMs;
    const bool adapterStopped = m_adapter && !m_adapter->isDiscovering();
    if (silent || adapterStopped) {
        // Restarting does not change availability: only a failure to restart does.
        qCDebug(PROXIMITYLOCK) << "Restarting discovery; silent:" << silent << "adapter stopped:" << adapterStopped;
        stopDiscovery();
        startDiscovery();
        m_sinceLastSample.start();
    }
}

void BluezProximitySource::onRssiChanged(qint16 rssi)
{
    // Invalidation (discovery stopped) arrives as 0 / -32768: not a sample.
    if (!RssiFilter::isValidRssi(rssi)) {
        return;
    }
    m_sinceLastSample.start();
    Q_EMIT rssiSampled(rssi);
}

}
