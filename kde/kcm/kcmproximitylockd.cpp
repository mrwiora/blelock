// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Boilerplate only: System Settings can load a KCM's QML solely through a
// compiled KQuickConfigModule plugin. The page (ui/main.qml) talks to
// proximitylockd over D-Bus; the daemon validates and writes everything.
// This class only forwards the Apply/Reset/Defaults buttons to QML.

#include <KPluginFactory>
#include <KQuickConfigModule>

class KcmProximityLockd : public KQuickConfigModule
{
    Q_OBJECT
public:
    KcmProximityLockd(QObject *parent, const KPluginMetaData &data)
        : KQuickConfigModule(parent, data)
    {
        setButtons(Apply | Default);
    }

    void load() override
    {
        KQuickConfigModule::load();
        Q_EMIT loadRequested();
    }
    void save() override
    {
        KQuickConfigModule::save();
        Q_EMIT saveRequested();
    }
    void defaults() override
    {
        KQuickConfigModule::defaults();
        Q_EMIT defaultsRequested();
    }

Q_SIGNALS:
    void loadRequested();
    void saveRequested();
    void defaultsRequested();
};

K_PLUGIN_CLASS_WITH_JSON(KcmProximityLockd, "kcm_proximitylockd.json")

#include "kcmproximitylockd.moc"
