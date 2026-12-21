// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#pragma once

#include <chrono>
#include <optional>

namespace ProximityLock
{

using Clock = std::chrono::steady_clock;

/**
 * One-dimensional Kalman filter for RSSI samples (random-walk model).
 *
 * BLE advertisement RSSI fluctuates by several dB between packets
 * (multipath, body shadowing, channel hopping across 37/38/39). The filter
 * smooths that noise while still following a real trend within seconds.
 * Process noise is scaled by the time between samples, so sparse samples
 * are trusted more than a burst of samples arriving close together.
 */
class RssiFilter
{
public:
    struct Parameters {
        double processNoisePerSecond = 4.0; // dB^2 per second the true RSSI may drift
        double measurementNoise = 16.0; // dB^2, ~4 dB standard deviation per packet
        std::chrono::milliseconds staleAfter{10000}; // restart from scratch after such a gap
    };

    RssiFilter();
    explicit RssiFilter(const Parameters &parameters);

    /**
     * BlueZ reports RSSI as int16 with valid values in [-127, 20] dBm
     * (Core Spec v5.4 Vol 4 Part E §7.7.65.2); 0 means "no value" in BlueZ
     * and BluezQt uses -32768. Anything outside that range is rejected.
     */
    static bool isValidRssi(int rssi);

    /// Feeds a sample. Returns false (and changes nothing) for an invalid value.
    bool addSample(int rssi, Clock::time_point when);

    void reset();

    std::optional<double> estimate() const;
    int sampleCount() const;
    std::optional<Clock::time_point> lastSampleTime() const;

private:
    Parameters m_parameters;
    double m_estimate = 0.0;
    double m_variance = 0.0;
    int m_samples = 0;
    std::optional<Clock::time_point> m_lastSample;
};

}
