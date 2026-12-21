// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#include "rssifilter.h"

#include <algorithm>

namespace ProximityLock
{

RssiFilter::RssiFilter()
    : RssiFilter(Parameters{})
{
}

RssiFilter::RssiFilter(const Parameters &parameters)
    : m_parameters(parameters)
{
    m_parameters.processNoisePerSecond = std::max(m_parameters.processNoisePerSecond, 0.0);
    m_parameters.measurementNoise = std::max(m_parameters.measurementNoise, 0.01);
}

bool RssiFilter::isValidRssi(int rssi)
{
    return rssi >= -127 && rssi <= 20 && rssi != 0;
}

bool RssiFilter::addSample(int rssi, Clock::time_point when)
{
    if (!isValidRssi(rssi)) {
        return false;
    }

    const bool stale = m_lastSample && (when - *m_lastSample) > m_parameters.staleAfter;
    if (m_samples == 0 || stale) {
        m_estimate = rssi;
        m_variance = m_parameters.measurementNoise;
        m_samples = 1;
        m_lastSample = when;
        return true;
    }

    // Samples may arrive out of order relative to our clock only by
    // a negligible amount; never let dt go negative.
    const double dtSeconds = std::max(0.0, std::chrono::duration<double>(when - *m_lastSample).count());

    // Predict.
    const double predictedVariance = m_variance + m_parameters.processNoisePerSecond * dtSeconds;
    // Update.
    const double gain = predictedVariance / (predictedVariance + m_parameters.measurementNoise);
    m_estimate += gain * (rssi - m_estimate);
    m_variance = (1.0 - gain) * predictedVariance;

    ++m_samples;
    m_lastSample = std::max(when, *m_lastSample);
    return true;
}

void RssiFilter::reset()
{
    m_estimate = 0.0;
    m_variance = 0.0;
    m_samples = 0;
    m_lastSample.reset();
}

std::optional<double> RssiFilter::estimate() const
{
    if (m_samples == 0) {
        return std::nullopt;
    }
    return m_estimate;
}

int RssiFilter::sampleCount() const
{
    return m_samples;
}

std::optional<Clock::time_point> RssiFilter::lastSampleTime() const
{
    return m_lastSample;
}

}
