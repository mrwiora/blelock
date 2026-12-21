// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#pragma once

#include <QObject>
#include <QString>

namespace ProximityLock
{

/// Locks the graphical session and reports its lock state. Never unlocks.
class SessionLocker : public QObject
{
    Q_OBJECT
public:
    using QObject::QObject;
    ~SessionLocker() override = default;

    /// Asynchronous; the outcome is reported via lockedChanged() or lockFailed().
    virtual void requestLock() = 0;
    virtual bool isLocked() const = 0;

Q_SIGNALS:
    void lockedChanged(bool locked);
    void lockFailed(const QString &error);
};

}
