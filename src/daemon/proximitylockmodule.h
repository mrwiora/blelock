// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#pragma once

#include <KConfigWatcher>
#include <KDEDModule>

#include <QTimer>

class ProximityLockSettings;

namespace ProximityLock
{
class ProximityLockController;
}

/**
 * kded6 module "proximitylock", exported at /modules/proximitylock on
 * org.kde.kded6. The D-Bus interface is read-only status plus a request to
 * re-read the configuration file; it offers no way to change settings,
 * disable monitoring or affect locking.
 */
class ProximityLockModule : public KDEDModule
{
    Q_OBJECT
    Q_CLASSINFO("D-Bus Interface", "org.kde.proximitylock")

public:
    ProximityLockModule(QObject *parent, const QList<QVariant> &args);
    ~ProximityLockModule() override;

public Q_SLOTS:
    /// One of: Disabled, WaitingForPresence, Present, Departing, Locking, Locked.
    Q_SCRIPTABLE QString state() const;
    Q_SCRIPTABLE QString lockReason() const;
    /// Smoothed RSSI in dBm, 0 when unknown.
    Q_SCRIPTABLE int filteredRssi() const;
    /// Estimated distance in metres, -1 when unknown.
    Q_SCRIPTABLE double estimatedDistance() const;
    Q_SCRIPTABLE bool bluetoothAvailable() const;
    Q_SCRIPTABLE QString deviceName() const;
    /// Empty when everything is fine; otherwise why monitoring is not active.
    Q_SCRIPTABLE QString statusMessage() const;
    Q_SCRIPTABLE void reloadConfiguration();

Q_SIGNALS:
    /// Throttled to at most one per second.
    Q_SCRIPTABLE void statusChanged();

private:
    void loadConfiguration();
    void onStateChanged();

    ProximityLockSettings *m_settings = nullptr;
    KConfigWatcher::Ptr m_configWatcher;
    ProximityLock::ProximityLockController *m_controller = nullptr;
    QString m_configError;
    QTimer m_statusThrottle;
    int m_previousState = -1;
    bool m_lockFailureNotified = false;
};
