// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#include "distanceestimator.h"

#include <algorithm>
#include <cmath>

namespace ProximityLock
{

std::optional<DistanceEstimator> DistanceEstimator::create(const Calibration &calibration)
{
    if (!std::isfinite(calibration.rssiAtOneMeter) || !std::isfinite(calibration.pathLossExponent)) {
        return std::nullopt;
    }
    if (calibration.rssiAtOneMeter < -127.0 || calibration.rssiAtOneMeter > 20.0) {
        return std::nullopt;
    }
    if (calibration.pathLossExponent < 1.0 || calibration.pathLossExponent > 6.0) {
        return std::nullopt;
    }
    return DistanceEstimator(calibration);
}

DistanceEstimator::DistanceEstimator(const Calibration &calibration)
    : m_calibration(calibration)
{
}

double DistanceEstimator::distanceForRssi(double rssi) const
{
    if (!std::isfinite(rssi)) {
        // Unknown signal: treat as "as far away as we can tell" (fail closed).
        return maximumDistance;
    }
    const double exponent = (m_calibration.rssiAtOneMeter - rssi) / (10.0 * m_calibration.pathLossExponent);
    return std::clamp(std::pow(10.0, exponent), minimumDistance, maximumDistance);
}

double DistanceEstimator::rssiForDistance(double meters) const
{
    const double d = std::clamp(meters, minimumDistance, maximumDistance);
    return m_calibration.rssiAtOneMeter - 10.0 * m_calibration.pathLossExponent * std::log10(d);
}

const DistanceEstimator::Calibration &DistanceEstimator::calibration() const
{
    return m_calibration;
}

}
