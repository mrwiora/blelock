// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#include "rssifilter.h"

#include <QTest>

#include <cmath>

using namespace ProximityLock;
using namespace std::chrono_literals;

class RssiFilterTest : public QObject
{
    Q_OBJECT
private Q_SLOTS:
    void emptyHasNoEstimate()
    {
        RssiFilter f;
        QVERIFY(!f.estimate());
        QCOMPARE(f.sampleCount(), 0);
    }

    void rejectsInvalidValues_data()
    {
        QTest::addColumn<int>("rssi");
        QTest::newRow("bluez invalid 0") << 0;
        QTest::newRow("bluezqt invalid") << -32768;
        QTest::newRow("below range") << -128;
        QTest::newRow("above range") << 21;
        QTest::newRow("hci invalid 127") << 127;
    }
    void rejectsInvalidValues()
    {
        QFETCH(int, rssi);
        RssiFilter f;
        QVERIFY(!f.addSample(rssi, Clock::time_point{}));
        QVERIFY(!f.estimate());
    }

    void firstSampleInitialises()
    {
        RssiFilter f;
        QVERIFY(f.addSample(-70, Clock::time_point{}));
        QCOMPARE(*f.estimate(), -70.0);
    }

    void smoothsNoise()
    {
        RssiFilter f;
        Clock::time_point t{};
        // Alternating ±8 dB around -70: the estimate must stay much closer than 8 dB.
        for (int i = 0; i < 50; ++i) {
            f.addSample(i % 2 ? -62 : -78, t);
            t += 200ms;
        }
        QVERIFY(std::abs(*f.estimate() + 70.0) < 3.0);
    }

    void followsStepWithinSeconds()
    {
        RssiFilter f;
        Clock::time_point t{};
        for (int i = 0; i < 20; ++i) {
            f.addSample(-55, t);
            t += 200ms;
        }
        // Walk away: signal drops by 25 dB. After 5 s at 5 Hz we must be within 3 dB.
        for (int i = 0; i < 25; ++i) {
            f.addSample(-80, t);
            t += 200ms;
        }
        QVERIFY2(*f.estimate() < -77.0, qPrintable(QString::number(*f.estimate())));
    }

    void restartsAfterStaleGap()
    {
        RssiFilter f;
        Clock::time_point t{};
        f.addSample(-50, t);
        f.addSample(-50, t + 100ms);
        f.addSample(-90, t + 100ms + 11s);
        QCOMPARE(*f.estimate(), -90.0);
        QCOMPARE(f.sampleCount(), 1);
    }

    void resetClears()
    {
        RssiFilter f;
        f.addSample(-50, Clock::time_point{});
        f.reset();
        QVERIFY(!f.estimate());
        QVERIFY(!f.lastSampleTime());
    }
};

QTEST_GUILESS_MAIN(RssiFilterTest)
#include "rssifiltertest.moc"
