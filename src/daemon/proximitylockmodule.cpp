// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#include "proximitylockmodule.h"

#include "bluezproximitysource.h"
#include "proximitylock_debug.h"
#include "proximitylockcontroller.h"
#include "proximitylocksettings.h"
#include "screensaverlocker.h"
#include "settingsvalidation.h"

#include <KLocalizedString>
#include <KNotification>
#include <KPluginFactory>

#include <QDBusConnection>

using namespace ProximityLock;
using namespace std::chrono_literals;

K_PLUGIN_CLASS_WITH_JSON(ProximityLockModule, "proximitylock.json")

namespace
{
const QString notifyComponent = QStringLiteral("proximitylock");

// The notification body may contain markup (freedesktop notification spec).
// Device names come from the remote device and are escaped before use.
QString escaped(const QString &text)
{
    return text.toHtmlEscaped();
}

void notify(const QString &event, const QString &text, KNotification::Urgency urgency = KNotification::NormalUrgency)
{
    auto *notification = new KNotification(event, KNotification::CloseOnTimeout);
    notification->setComponentName(notifyComponent);
    notification->setText(text);
    notification->setUrgency(urgency);
    notification->sendEvent();
}
}

ProximityLockModule::ProximityLockModule(QObject *parent, const QList<QVariant> &)
    : KDEDModule(parent)
{
    m_settings = new ProximityLockSettings(this);

    auto *source = new BluezProximitySource(this);
    auto *locker = new ScreenSaverLocker(QDBusConnection::sessionBus(), QDBusConnection::systemBus(), this);
    m_controller = new ProximityLockController(source, locker, this);

    m_statusThrottle.setSingleShot(true);
    m_statusThrottle.setInterval(1s);
    connect(&m_statusThrottle, &QTimer::timeout, this, &ProximityLockModule::statusChanged);
    connect(m_controller, &ProximityLockController::statusChanged, this, [this] {
        if (!m_statusThrottle.isActive()) {
            m_statusThrottle.start();
        }
    });
    connect(m_controller, &ProximityLockController::stateChanged, this, &ProximityLockModule::onStateChanged);
    connect(m_controller, &ProximityLockController::lockFailed, this, [this](const QString &error) {
        // Requests are retried every few seconds; tell the user once per episode.
        if (m_lockFailureNotified) {
            return;
        }
        m_lockFailureNotified = true;
        notify(QStringLiteral("lockFailed"), i18n("The session could not be locked: %1", escaped(error)), KNotification::CriticalUrgency);
    });

    m_configWatcher = KConfigWatcher::create(m_settings->sharedConfig());
    connect(m_configWatcher.data(), &KConfigWatcher::configChanged, this, &ProximityLockModule::reloadConfiguration);

    loadConfiguration();
}

ProximityLockModule::~ProximityLockModule() = default;

void ProximityLockModule::reloadConfiguration()
{
    m_settings->sharedConfig()->reparseConfiguration();
    m_settings->load();
    loadConfiguration();
}

void ProximityLockModule::loadConfiguration()
{
    const ValidatedConfig validated = validateSettings(*m_settings);
    if (!validated.error.isEmpty() && validated.error != m_configError) {
        qCWarning(PROXIMITYLOCK) << "Proximity lock disabled:" << validated.error;
        notify(QStringLiteral("configurationError"), i18n("Bluetooth proximity lock is inactive: %1", escaped(validated.error)));
    }
    m_configError = validated.error;
    m_controller->applyConfig(validated.config);
}

void ProximityLockModule::onStateChanged()
{
    const auto state = m_controller->state();
    const int previous = m_previousState;
    m_previousState = int(state);
    if (state != ProximityPolicy::State::Locking) {
        m_lockFailureNotified = false;
    }

    switch (state) {
    case ProximityPolicy::State::Present:
        if (previous == int(ProximityPolicy::State::WaitingForPresence)) {
            notify(QStringLiteral("armed"), i18n("Proximity lock is active for %1.", escaped(m_controller->deviceName())), KNotification::LowUrgency);
        }
        break;
    case ProximityPolicy::State::Locking:
        switch (m_controller->lockReason()) {
        case ProximityPolicy::LockReason::DeviceAway:
            notify(QStringLiteral("locking"), i18n("%1 moved away. Locking the session.", escaped(m_controller->deviceName())));
            break;
        case ProximityPolicy::LockReason::SignalLost:
            notify(QStringLiteral("locking"), i18n("Lost the signal of %1. Locking the session.", escaped(m_controller->deviceName())));
            break;
        case ProximityPolicy::LockReason::BluetoothUnavailable:
            notify(QStringLiteral("locking"), i18n("Bluetooth became unavailable. Locking the session."));
            break;
        case ProximityPolicy::LockReason::None:
            break;
        }
        break;
    default:
        break;
    }
}

QString ProximityLockModule::state() const
{
    return QString::fromLatin1(ProximityPolicy::stateName(m_controller->state()));
}

QString ProximityLockModule::lockReason() const
{
    return QString::fromLatin1(ProximityPolicy::reasonName(m_controller->lockReason()));
}

int ProximityLockModule::filteredRssi() const
{
    const auto rssi = m_controller->filteredRssi();
    return rssi ? qRound(*rssi) : 0;
}

double ProximityLockModule::estimatedDistance() const
{
    return m_controller->estimatedDistance().value_or(-1.0);
}

bool ProximityLockModule::bluetoothAvailable() const
{
    return m_controller->sourceAvailable();
}

QString ProximityLockModule::deviceName() const
{
    return m_controller->deviceName();
}

QString ProximityLockModule::statusMessage() const
{
    if (!m_configError.isEmpty()) {
        return m_configError;
    }
    if (!m_controller->lastLockError().isEmpty()) {
        return m_controller->lastLockError();
    }
    if (m_controller->state() != ProximityPolicy::State::Disabled && !m_controller->sourceAvailable()) {
        return m_controller->sourceStatus();
    }
    return {};
}

#include "proximitylockmodule.moc"
