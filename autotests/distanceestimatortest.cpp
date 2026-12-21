// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#include "distanceestimator.h"

#include <QTest>

#include <cmath>
#include <limits>

using namespace ProximityLock;

class DistanceEstimatorTest : public QObject
{
    Q_OBJECT
private Q_SLOTS:
    void referenceDistanceIsOneMeter()
    {
        const auto e = DistanceEstimator::create({-60.0, 2.0});
        QVERIFY(e);
        QCOMPARE(e->distanceForRssi(-60.0), 1.0);
    }

    // Fixed vectors for the log-distance model d = 10^((P0 - RSSI) / (10 n)).
    void knownValues_data()
    {
        QTest::addColumn<double>("p0");
        QTest::addColumn<double>("n");
        QTest::addColumn<double>("rssi");
        QTest::addColumn<double>("meters");
        QTest::newRow("n2 -20dB") << -60.0 << 2.0 << -80.0 << 10.0;
        QTest::newRow("n2 +20dB") << -60.0 << 2.0 << -40.0 << 0.1;
        QTest::newRow("n2.5 -15dB") << -59.0 << 2.5 << -74.0 << std::pow(10.0, 0.6);
        QTest::newRow("n4 -12dB") << -50.0 << 4.0 << -62.0 << std::pow(10.0, 0.3);
    }
    void knownValues()
    {
        QFETCH(double, p0);
        QFETCH(double, n);
        QFETCH(double, rssi);
        QFETCH(double, meters);
        const auto e = DistanceEstimator::create({p0, n});
        QVERIFY(e);
        QVERIFY(std::abs(e->distanceForRssi(rssi) - meters) < 1e-9);
        QVERIFY(std::abs(e->rssiForDistance(meters) - rssi) < 1e-9);
    }

    void clampsToLimits()
    {
        const auto e = DistanceEstimator::create({-60.0, 2.0});
        QCOMPARE(e->distanceForRssi(-127.0 - 1000.0), DistanceEstimator::maximumDistance);
        QCOMPARE(e->distanceForRssi(1000.0), DistanceEstimator::minimumDistance);
    }

    void nonFiniteRssiIsFar()
    {
        const auto e = DistanceEstimator::create({-60.0, 2.0});
        QCOMPARE(e->distanceForRssi(std::numeric_limits<double>::quiet_NaN()), DistanceEstimator::maximumDistance);
        QCOMPARE(e->distanceForRssi(std::numeric_limits<double>::infinity()), DistanceEstimator::maximumDistance);
    }

    void rejectsInvalidCalibration_data()
    {
        QTest::addColumn<double>("p0");
        QTest::addColumn<double>("n");
        QTest::newRow("n too small") << -60.0 << 0.5;
        QTest::newRow("n too big") << -60.0 << 7.0;
        QTest::newRow("n nan") << -60.0 << std::numeric_limits<double>::quiet_NaN();
        QTest::newRow("p0 too low") << -128.0 << 2.0;
        QTest::newRow("p0 too high") << 21.0 << 2.0;
        QTest::newRow("p0 inf") << std::numeric_limits<double>::infinity() << 2.0;
    }
    void rejectsInvalidCalibration()
    {
        QFETCH(double, p0);
        QFETCH(double, n);
        QVERIFY(!DistanceEstimator::create({p0, n}).has_value());
    }
};

QTEST_GUILESS_MAIN(DistanceEstimatorTest)
#include "distanceestimatortest.moc"
