// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

#pragma once

#include "distanceestimator.h"
#include "proximitypolicy.h"

#include <QString>

class ProximityLockSettings;

namespace ProximityLock
{

/// Validated runtime configuration derived from the user's settings.
struct MonitorConfig {
    bool enabled = false;
    QString deviceAddress; ///< canonical upper-case BD_ADDR
    ProximityPolicy::Config policy;
    DistanceEstimator::Calibration calibration;
};

struct ValidatedConfig {
    MonitorConfig config; ///< enabled == false whenever @ref error is set
    QString error; ///< empty when the configuration is usable
};

/**
 * Converts and validates the stored settings. The config file is writable by
 * the user (and anything running as the user), so nothing in it is trusted:
 * every value is re-checked here even though KConfigXT already clamps ranges.
 * An unusable configuration disables monitoring and reports why; it never
 * falls back to guessed values.
 */
ValidatedConfig validateSettings(const ProximityLockSettings &settings);

}
