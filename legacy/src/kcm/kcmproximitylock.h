// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#pragma once

#include <KQuickManagedConfigModule>

#include <QVariantList>

#include <functional>

#include "proximitylocksettings.h"
class ProximityLockData;
class QDBusPendingCallWatcher;

namespace BluezQt
{
class Manager;
}

class KCMProximityLock : public KQuickManagedConfigModule
{
    Q_OBJECT
    Q_PROPERTY(ProximityLockSettings *settings READ settings CONSTANT)
    Q_PROPERTY(QVariantList devices READ devices NOTIFY devicesChanged)
    Q_PROPERTY(bool bluetoothOperational READ bluetoothOperational NOTIFY devicesChanged)
    Q_PROPERTY(bool daemonReachable READ daemonReachable NOTIFY monitorStatusChanged)
    Q_PROPERTY(QString monitorState READ monitorState NOTIFY monitorStatusChanged)
    Q_PROPERTY(QString statusMessage READ statusMessage NOTIFY monitorStatusChanged)
    Q_PROPERTY(int rssi READ rssi NOTIFY monitorStatusChanged)
    Q_PROPERTY(double distance READ distance NOTIFY monitorStatusChanged)

public:
    KCMProximityLock(QObject *parent, const KPluginMetaData &metaData);

    ProximityLockSettings *settings() const;
    QVariantList devices() const;
    bool bluetoothOperational() const;
    bool daemonReachable() const;
    QString monitorState() const;
    QString statusMessage() const;
    int rssi() const;
    double distance() const;

    /// Stores the current smoothed RSSI as the 1 m reference (device must be held at 1 m).
    Q_INVOKABLE void useCurrentSignalAsReference();

    void save() override;

Q_SIGNALS:
    void devicesChanged();
    void monitorStatusChanged();

private Q_SLOTS:
    void refreshStatus();

private:
    void rebuildDevices();
    void readProperty(const QString &method, std::function<void(const QVariant &)> apply);

    ProximityLockData *m_data = nullptr;
    BluezQt::Manager *m_manager = nullptr;
    QVariantList m_devices;
    bool m_daemonReachable = false;
    QString m_monitorState;
    QString m_statusMessage;
    int m_rssi = 0;
    double m_distance = -1.0;
};
