// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#pragma once

#include "proximitysource.h"

#include <BluezQt/Types>

#include <QDBusConnection>
#include <QElapsedTimer>
#include <QPointer>
#include <QTimer>

namespace BluezQt
{
class Manager;
}

namespace ProximityLock
{

/**
 * RSSI from BLE advertisements via BlueZ.
 *
 * BluezQt provides the object model (adapters, devices, property changes).
 * The discovery session itself runs on a *dedicated* system bus connection:
 * BlueZ keys discovery sessions and filters by D-Bus sender, and every other
 * kded module shares the default connection, so a module calling
 * StopDiscovery/SetDiscoveryFilter would otherwise silently break monitoring.
 * When this process exits the connection closes and BlueZ ends the session.
 *
 * Discovery filter (bluez doc/org.bluez.Adapter.rst, SetDiscoveryFilter):
 *  - Transport "le": advertisements arrive several times per second.
 *  - RSSI -127 (lowest valid value): a proximity filter makes BlueZ report
 *    *every* RSSI change instead of only changes of >= 8 dBm
 *    (src/adapter.c: device_set_rssi_with_delta(dev, rssi, 0)).
 *  - DuplicateData true: do not drop repeated advertisements.
 *
 * BlueZ only signals RSSI *changes*. A stationary device can produce the same
 * value repeatedly, so when no sample arrived for a while the discovery
 * session is restarted, which resets the cached value so the next
 * advertisement is reported again.
 */
class BluezProximitySource : public ProximitySource
{
    Q_OBJECT
public:
    explicit BluezProximitySource(QObject *parent = nullptr);
    ~BluezProximitySource() override;

    void start(const QString &address) override;
    void stop() override;
    bool isAvailable() const override;
    QString unavailableReason() const override;
    QString deviceName() const override;

private:
    void reevaluate();
    void attachDevice(const BluezQt::DevicePtr &device);
    void detachDevice();
    void setAvailable(bool available, const QString &reason);
    void startDiscovery();
    void stopDiscovery();
    void probe();
    void onRssiChanged(qint16 rssi);

    BluezQt::Manager *m_manager = nullptr;
    bool m_managerReady = false;
    QDBusConnection m_discoveryBus;
    QString m_address;
    bool m_active = false;
    BluezQt::DevicePtr m_device;
    BluezQt::AdapterPtr m_adapter;
    QString m_discoveryAdapterPath;
    bool m_discoveryRequested = false;
    bool m_available = false;
    QString m_reason;
    QTimer m_probeTimer;
    QElapsedTimer m_sinceLastSample;
};

}
