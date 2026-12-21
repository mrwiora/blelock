// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#include "bluetoothaddress.h"

#include <QTest>

using namespace ProximityLock;

class BluetoothAddressTest : public QObject
{
    Q_OBJECT
private Q_SLOTS:
    void accepts_data()
    {
        QTest::addColumn<QString>("input");
        QTest::addColumn<QString>("expected");
        QTest::newRow("upper") << QStringLiteral("AA:BB:CC:DD:EE:FF") << QStringLiteral("AA:BB:CC:DD:EE:FF");
        QTest::newRow("lower") << QStringLiteral("0a:1b:2c:3d:4e:5f") << QStringLiteral("0A:1B:2C:3D:4E:5F");
        QTest::newRow("broadcast-like") << QStringLiteral("FF:FF:FF:FF:FF:FF") << QStringLiteral("FF:FF:FF:FF:FF:FF");
    }
    void accepts()
    {
        QFETCH(QString, input);
        QFETCH(QString, expected);
        const auto result = normalizedBluetoothAddress(input);
        QVERIFY(result.has_value());
        QCOMPARE(*result, expected);
    }

    void rejects_data()
    {
        QTest::addColumn<QString>("input");
        QTest::newRow("empty") << QString();
        QTest::newRow("short") << QStringLiteral("AA:BB:CC:DD:EE:F");
        QTest::newRow("long") << QStringLiteral("AA:BB:CC:DD:EE:FF:");
        QTest::newRow("dashes") << QStringLiteral("AA-BB-CC-DD-EE-FF");
        QTest::newRow("non-hex") << QStringLiteral("AA:BB:CC:DD:EE:GG");
        QTest::newRow("any") << QStringLiteral("00:00:00:00:00:00");
        QTest::newRow("whitespace") << QStringLiteral(" AA:BB:CC:DD:EE:F");
        QTest::newRow("dbus path") << QStringLiteral("/org/bluez/hci0/d");
        QTest::newRow("fullwidth digit") << QString::fromUtf8("AA:BB:CC:DD:EE:\xEF\xBC\x91" "F");
    }
    void rejects()
    {
        QFETCH(QString, input);
        QVERIFY(!normalizedBluetoothAddress(input).has_value());
    }
};

QTEST_GUILESS_MAIN(BluetoothAddressTest)
#include "bluetoothaddresstest.moc"
