// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#include "screensaverlocker.h"

#include "proximitylock_debug.h"

#include <QDBusMessage>
#include <QDBusPendingCallWatcher>
#include <QDBusPendingReply>
#include <QDBusServiceWatcher>

using namespace std::chrono_literals;

namespace ProximityLock
{

namespace
{
const QString screenSaverService = QStringLiteral("org.freedesktop.ScreenSaver");
const QString screenSaverPath = QStringLiteral("/ScreenSaver");
const QString screenSaverInterface = QStringLiteral("org.freedesktop.ScreenSaver");

const QString logindService = QStringLiteral("org.freedesktop.login1");
const QString logindAutoSessionPath = QStringLiteral("/org/freedesktop/login1/session/auto");
const QString logindSessionInterface = QStringLiteral("org.freedesktop.login1.Session");
}

ScreenSaverLocker::ScreenSaverLocker(QDBusConnection sessionBus, QDBusConnection systemBus, QObject *parent)
    : SessionLocker(parent)
    , m_sessionBus(sessionBus)
    , m_systemBus(systemBus)
{
    m_confirmationTimer.setSingleShot(true);
    m_confirmationTimer.setInterval(5s);
    connect(&m_confirmationTimer, &QTimer::timeout, this, [this] {
        if (m_requestPending && !m_locked) {
            lockViaLogind(QStringLiteral("screen locker did not confirm the lock"));
        }
    });

    m_sessionBus.connect(screenSaverService, screenSaverPath, screenSaverInterface, QStringLiteral("ActiveChanged"), this, SLOT(onActiveChanged(bool)));

    m_watcher = new QDBusServiceWatcher(screenSaverService, m_sessionBus, QDBusServiceWatcher::WatchForRegistration, this);
    connect(m_watcher, &QDBusServiceWatcher::serviceRegistered, this, &ScreenSaverLocker::queryState);

    queryState();
}

void ScreenSaverLocker::setConfirmationTimeout(std::chrono::milliseconds timeout)
{
    m_confirmationTimer.setInterval(timeout);
}

bool ScreenSaverLocker::isLocked() const
{
    return m_locked;
}

void ScreenSaverLocker::queryState()
{
    const QDBusMessage call = QDBusMessage::createMethodCall(screenSaverService, screenSaverPath, screenSaverInterface, QStringLiteral("GetActive"));
    auto *watcher = new QDBusPendingCallWatcher(m_sessionBus.asyncCall(call), this);
    connect(watcher, &QDBusPendingCallWatcher::finished, this, [this](QDBusPendingCallWatcher *watcher) {
        watcher->deleteLater();
        const QDBusPendingReply<bool> reply = *watcher;
        if (reply.isError()) {
            qCDebug(PROXIMITYLOCK) << "GetActive failed:" << reply.error().message();
            return;
        }
        setLocked(reply.value());
    });
}

void ScreenSaverLocker::onActiveChanged(bool active)
{
    setLocked(active);
}

void ScreenSaverLocker::setLocked(bool locked)
{
    if (locked) {
        m_requestPending = false;
        m_confirmationTimer.stop();
    }
    if (locked == m_locked) {
        return;
    }
    m_locked = locked;
    qCInfo(PROXIMITYLOCK) << "Session lock state:" << locked;
    Q_EMIT lockedChanged(locked);
}

void ScreenSaverLocker::requestLock()
{
    if (m_locked) {
        return;
    }
    m_requestPending = true;
    m_confirmationTimer.start();

    const QDBusMessage call = QDBusMessage::createMethodCall(screenSaverService, screenSaverPath, screenSaverInterface, QStringLiteral("Lock"));
    auto *watcher = new QDBusPendingCallWatcher(m_sessionBus.asyncCall(call), this);
    connect(watcher, &QDBusPendingCallWatcher::finished, this, [this](QDBusPendingCallWatcher *watcher) {
        watcher->deleteLater();
        const QDBusPendingReply<> reply = *watcher;
        if (reply.isError()) {
            qCWarning(PROXIMITYLOCK) << "ScreenSaver.Lock failed:" << reply.error().name() << reply.error().message();
            if (m_requestPending && !m_locked) {
                m_confirmationTimer.stop();
                lockViaLogind(reply.error().message());
            }
        }
    });
}

void ScreenSaverLocker::lockViaLogind(const QString &previousError)
{
    qCInfo(PROXIMITYLOCK) << "Escalating lock request to logind:" << previousError;
    const QDBusMessage call = QDBusMessage::createMethodCall(logindService, logindAutoSessionPath, logindSessionInterface, QStringLiteral("Lock"));
    auto *watcher = new QDBusPendingCallWatcher(m_systemBus.asyncCall(call), this);
    connect(watcher, &QDBusPendingCallWatcher::finished, this, [this, previousError](QDBusPendingCallWatcher *watcher) {
        watcher->deleteLater();
        const QDBusPendingReply<> reply = *watcher;
        if (reply.isError()) {
            qCWarning(PROXIMITYLOCK) << "logind Session.Lock failed:" << reply.error().name() << reply.error().message();
            if (!m_locked) {
                m_requestPending = false;
                Q_EMIT lockFailed(QStringLiteral("%1; logind: %2").arg(previousError, reply.error().message()));
            }
        }
        // Success is confirmed by ActiveChanged from the screen locker; if it
        // never arrives the policy repeats the request.
    });
}

}
