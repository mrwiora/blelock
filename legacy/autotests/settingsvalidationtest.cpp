// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#include "proximitylocksettings.h"
#include "settingsvalidation.h"

#include <KConfigGroup>
#include <KSharedConfig>

#include <QStandardPaths>
#include <QTest>

using namespace ProximityLock;

class SettingsValidationTest : public QObject
{
    Q_OBJECT

    // Write raw values like a hand-edited file would, then load through KConfigXT.
    static ValidatedConfig validateRaw(const QMap<QString, QString> &general, const QMap<QString, QString> &calibration = {})
    {
        auto config = KSharedConfig::openConfig(QStringLiteral("proximitylockrc"));
        config->deleteGroup(QStringLiteral("General"));
        config->deleteGroup(QStringLiteral("Calibration"));
        KConfigGroup g = config->group(QStringLiteral("General"));
        for (auto it = general.cbegin(); it != general.cend(); ++it) {
            g.writeEntry(it.key(), it.value());
        }
        KConfigGroup c = config->group(QStringLiteral("Calibration"));
        for (auto it = calibration.cbegin(); it != calibration.cend(); ++it) {
            c.writeEntry(it.key(), it.value());
        }
        config->sync();
        ProximityLockSettings settings;
        settings.load();
        return validateSettings(settings);
    }

private Q_SLOTS:
    void initTestCase()
    {
        QStandardPaths::setTestModeEnabled(true);
    }

    void disabledIsNotAnError()
    {
        const auto r = validateRaw({});
        QVERIFY(!r.config.enabled);
        QVERIFY(r.error.isEmpty());
    }

    void validConfiguration()
    {
        const auto r = validateRaw({{QStringLiteral("Enabled"), QStringLiteral("true")}, {QStringLiteral("DeviceAddress"), QStringLiteral("aa:bb:cc:dd:ee:ff")}});
        QVERIFY2(r.error.isEmpty(), qPrintable(r.error));
        QVERIFY(r.config.enabled);
        QCOMPARE(r.config.deviceAddress, QStringLiteral("AA:BB:CC:DD:EE:FF"));
        QCOMPARE(r.config.policy.lockDistance, 3.0);
        QCOMPARE(r.config.policy.lockDelay, std::chrono::milliseconds(10000));
        QCOMPARE(r.config.calibration.rssiAtOneMeter, -60.0);
    }

    void enabledWithoutDeviceFailsClosed()
    {
        const auto r = validateRaw({{QStringLiteral("Enabled"), QStringLiteral("true")}});
        QVERIFY(!r.config.enabled);
        QVERIFY(!r.error.isEmpty());
    }

    void enabledWithGarbageAddressFailsClosed()
    {
        const auto r = validateRaw({{QStringLiteral("Enabled"), QStringLiteral("true")}, {QStringLiteral("DeviceAddress"), QStringLiteral("$(rm -rf ~)")}});
        QVERIFY(!r.config.enabled);
        QVERIFY(!r.error.isEmpty());
    }

    void outOfRangeValuesAreClampedByKConfigXT()
    {
        const auto r = validateRaw({{QStringLiteral("Enabled"), QStringLiteral("true")},
                                    {QStringLiteral("DeviceAddress"), QStringLiteral("AA:BB:CC:DD:EE:FF")},
                                    {QStringLiteral("LockDistance"), QStringLiteral("10000")},
                                    {QStringLiteral("LockDelay"), QStringLiteral("-5")}},
                                   {{QStringLiteral("PathLossExponent"), QStringLiteral("nan")}});
        QVERIFY2(r.error.isEmpty(), qPrintable(r.error));
        QCOMPARE(r.config.policy.lockDistance, 30.0);
        QCOMPARE(r.config.policy.lockDelay, std::chrono::milliseconds(2000));
        QVERIFY(r.config.calibration.pathLossExponent >= 1.5 && r.config.calibration.pathLossExponent <= 5.0);
    }

    void hysteresisIsLimitedToHalfTheDistance()
    {
        const auto r = validateRaw({{QStringLiteral("Enabled"), QStringLiteral("true")},
                                    {QStringLiteral("DeviceAddress"), QStringLiteral("AA:BB:CC:DD:EE:FF")},
                                    {QStringLiteral("LockDistance"), QStringLiteral("1.0")},
                                    {QStringLiteral("Hysteresis"), QStringLiteral("5.0")}});
        QVERIFY(r.config.enabled);
        QCOMPARE(r.config.policy.armDistance(), 0.5);
    }
};

QTEST_GUILESS_MAIN(SettingsValidationTest)
#include "settingsvalidationtest.moc"
