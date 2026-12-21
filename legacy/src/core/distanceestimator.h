// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#pragma once

#include <optional>

namespace ProximityLock
{

/**
 * Log-distance path loss model:
 *
 *     RSSI(d) = RSSI(1 m) - 10 * n * log10(d)
 *  => d       = 10 ^ ((RSSI(1 m) - RSSI) / (10 * n))
 *
 * RSSI(1 m) and n depend on the device, its orientation and the room, so
 * they are user calibrated. The result is an *estimate*; the policy works
 * with thresholds and hysteresis precisely because it is noisy.
 */
class DistanceEstimator
{
public:
    struct Calibration {
        double rssiAtOneMeter = -60.0;
        double pathLossExponent = 2.5;
    };

    static constexpr double minimumDistance = 0.01;
    static constexpr double maximumDistance = 100.0;

    /// Returns std::nullopt for a calibration that cannot produce a meaningful estimate.
    static std::optional<DistanceEstimator> create(const Calibration &calibration);

    double distanceForRssi(double rssi) const;
    double rssiForDistance(double meters) const;

    const Calibration &calibration() const;

private:
    explicit DistanceEstimator(const Calibration &calibration);

    Calibration m_calibration;
};

}
