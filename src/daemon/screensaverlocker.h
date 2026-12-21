// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#pragma once

#include "sessionlocker.h"

#include <QDBusConnection>
#include <QTimer>

class QDBusServiceWatcher;

namespace ProximityLock
{

/**
 * Locks via Plasma's screen locker (kscreenlocker, exported by ksmserver as
 * org.freedesktop.ScreenSaver on the session bus) and tracks its state via
 * the ActiveChanged signal.
 *
 * If the screen locker rejects the request or does not confirm within
 * @ref confirmationTimeout, the request escalates to systemd-logind
 * (org.freedesktop.login1.Session.Lock on session "auto", system bus).
 * logind forwards it as a Lock signal to the session's screen locker; it also
 * reaches the session if kscreenlocker's D-Bus service is impersonated or
 * hung, because the system bus name org.freedesktop.login1 can only be owned
 * by root.
 *
 * Lock state is only accepted from the current owner of
 * org.freedesktop.ScreenSaver (QtDBus matches the sender's unique name).
 */
class ScreenSaverLocker : public SessionLocker
{
    Q_OBJECT
public:
    explicit ScreenSaverLocker(QDBusConnection sessionBus, QDBusConnection systemBus, QObject *parent = nullptr);

    void requestLock() override;
    bool isLocked() const override;

    void setConfirmationTimeout(std::chrono::milliseconds timeout);

private Q_SLOTS:
    void onActiveChanged(bool active);

private:
    void queryState();
    void setLocked(bool locked);
    void lockViaLogind(const QString &previousError);

    QDBusConnection m_sessionBus;
    QDBusConnection m_systemBus;
    QDBusServiceWatcher *m_watcher = nullptr;
    QTimer m_confirmationTimer;
    bool m_locked = false;
    bool m_requestPending = false;
};

}
