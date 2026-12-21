// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#include "kcmproximitylock.h"

#include "bluetoothaddress.h"
#include "proximitylockdata.h"
#include "proximitylocksettings.h"

#include <BluezQt/Device>
#include <BluezQt/InitManagerJob>
#include <BluezQt/Manager>

#include <KPluginFactory>

#include <QDBusConnection>
#include <QDBusMessage>
#include <QDBusPendingCallWatcher>
#include <QDBusPendingReply>
#include <QDBusVariant>

#include <algorithm>
#include <cmath>

K_PLUGIN_FACTORY_WITH_JSON(KCMProximityLockFactory, "kcm_proximitylock.json", registerPlugin<KCMProximityLock>(); registerPlugin<ProximityLockData>();)

namespace
{
const QString kdedService = QStringLiteral("org.kde.kded6");
const QString kdedPath = QStringLiteral("/kded");
const QString kdedInterface = QStringLiteral("org.kde.kded6");
const QString modulePath = QStringLiteral("/modules/proximitylock");
const QString moduleInterface = QStringLiteral("org.kde.proximitylock");
const QString moduleName = QStringLiteral("proximitylock");

// Device names are chosen by the remote device; status texts come over D-Bus.
// QML labels default to AutoText and would render markup, so strip what could
// start markup or break layout, and bound the length (BT names are <= 248 bytes).
QString plainTextForDisplay(const QString &text, qsizetype maxLength)
{
    QString result;
    result.reserve(std::min(text.size(), maxLength));
    for (const QChar c : text) {
        if (result.size() >= maxLength) {
            break;
        }
        if (c == QLatin1Char('<')) {
            result.append(QChar(0x2039));
        } else if (c == QLatin1Char('>')) {
            result.append(QChar(0x203A));
        } else if (c == QLatin1Char('&')) {
            result.append(QChar(0xFF06));
        } else if (c.category() == QChar::Other_Control || c.category() == QChar::Other_Format) {
            continue;
        } else {
            result.append(c);
        }
    }
    return result;
}
}

KCMProximityLock::KCMProximityLock(QObject *parent, const KPluginMetaData &metaData)
    : KQuickManagedConfigModule(parent, metaData)
    , m_data(new ProximityLockData(this))
{
    setButtons(Apply | Default | Help);

    m_manager = new BluezQt::Manager(this);
    connect(m_manager, &BluezQt::Manager::deviceAdded, this, &KCMProximityLock::rebuildDevices);
    connect(m_manager, &BluezQt::Manager::deviceRemoved, this, &KCMProximityLock::rebuildDevices);
    connect(m_manager, &BluezQt::Manager::deviceChanged, this, &KCMProximityLock::rebuildDevices);
    connect(m_manager, &BluezQt::Manager::bluetoothOperationalChanged, this, &KCMProximityLock::rebuildDevices);
    BluezQt::InitManagerJob *job = m_manager->init();
    connect(job, &BluezQt::InitManagerJob::result, this, &KCMProximityLock::rebuildDevices);
    job->start();

    QDBusConnection::sessionBus().connect(kdedService, modulePath, moduleInterface, QStringLiteral("statusChanged"), this, SLOT(refreshStatus()));
    refreshStatus();
}

ProximityLockSettings *KCMProximityLock::settings() const
{
    return m_data->settings();
}

void KCMProximityLock::rebuildDevices()
{
    QVariantList devices;
    if (m_manager->isOperational()) {
        auto all = m_manager->devices();
        std::sort(all.begin(), all.end(), [](const BluezQt::DevicePtr &a, const BluezQt::DevicePtr &b) {
            return a->name().localeAwareCompare(b->name()) < 0;
        });
        for (const BluezQt::DevicePtr &device : std::as_const(all)) {
            // Only bonded devices can be monitored securely (see BluezProximitySource).
            if (!device->isPaired()) {
                continue;
            }
            const auto address = ProximityLock::normalizedBluetoothAddress(device->address());
            if (!address) {
                continue;
            }
            devices.append(QVariantMap{
                {QStringLiteral("name"), plainTextForDisplay(device->name(), 248)},
                {QStringLiteral("address"), *address},
                {QStringLiteral("icon"), plainTextForDisplay(device->icon(), 64)},
            });
        }
    }
    if (devices != m_devices) {
        m_devices = devices;
        Q_EMIT devicesChanged();
    }
}

QVariantList KCMProximityLock::devices() const
{
    return m_devices;
}

bool KCMProximityLock::bluetoothOperational() const
{
    return m_manager->isBluetoothOperational();
}

void KCMProximityLock::readProperty(const QString &method, std::function<void(const QVariant &)> apply)
{
    const QDBusMessage call = QDBusMessage::createMethodCall(kdedService, modulePath, moduleInterface, method);
    auto *watcher = new QDBusPendingCallWatcher(QDBusConnection::sessionBus().asyncCall(call, 2000), this);
    connect(watcher, &QDBusPendingCallWatcher::finished, this, [this, apply](QDBusPendingCallWatcher *watcher) {
        watcher->deleteLater();
        const QDBusMessage reply = watcher->reply();
        const bool ok = reply.type() == QDBusMessage::ReplyMessage && reply.arguments().size() == 1;
        m_daemonReachable = ok;
        if (ok) {
            apply(reply.arguments().constFirst());
        }
        Q_EMIT monitorStatusChanged();
    });
}

void KCMProximityLock::refreshStatus()
{
    // The daemon's answers are only displayed; they never feed back into settings
    // without an explicit user action, and are type/range checked first.
    readProperty(QStringLiteral("state"), [this](const QVariant &v) {
        m_monitorState = plainTextForDisplay(v.toString(), 64);
    });
    readProperty(QStringLiteral("statusMessage"), [this](const QVariant &v) {
        m_statusMessage = plainTextForDisplay(v.toString(), 512);
    });
    readProperty(QStringLiteral("filteredRssi"), [this](const QVariant &v) {
        bool ok = false;
        const int rssi = v.toInt(&ok);
        m_rssi = (ok && rssi >= -127 && rssi <= 20) ? rssi : 0;
    });
    readProperty(QStringLiteral("estimatedDistance"), [this](const QVariant &v) {
        bool ok = false;
        const double d = v.toDouble(&ok);
        m_distance = (ok && std::isfinite(d) && d >= 0.0) ? d : -1.0;
    });
}

QString KCMProximityLock::monitorState() const
{
    return m_monitorState;
}

QString KCMProximityLock::statusMessage() const
{
    return m_statusMessage;
}

int KCMProximityLock::rssi() const
{
    return m_rssi;
}

double KCMProximityLock::distance() const
{
    return m_distance;
}

bool KCMProximityLock::daemonReachable() const
{
    return m_daemonReachable;
}

void KCMProximityLock::useCurrentSignalAsReference()
{
    if (m_rssi == 0) {
        return;
    }
    settings()->setRssiAtOneMeter(std::clamp(m_rssi, -100, -20));
}

void KCMProximityLock::save()
{
    KQuickManagedConfigModule::save();

    // Make sure the module runs (e.g. right after installation) and picks up
    // the new configuration even if file change notification is unavailable.
    QDBusMessage load = QDBusMessage::createMethodCall(kdedService, kdedPath, kdedInterface, QStringLiteral("loadModule"));
    load << moduleName;
    QDBusConnection::sessionBus().asyncCall(load);
    const QDBusMessage reload = QDBusMessage::createMethodCall(kdedService, modulePath, moduleInterface, QStringLiteral("reloadConfiguration"));
    QDBusConnection::sessionBus().asyncCall(reload);
}

#include "kcmproximitylock.moc"
