// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

package core

import (
	"errors"
	"math"
)

// Distance limits of the estimate, in metres.
const (
	MinimumDistance = 0.01
	MaximumDistance = 100.0
)

// Calibration of the log-distance path loss model.
type Calibration struct {
	RSSIAtOneMeter   float64
	PathLossExponent float64
}

// Estimator implements RSSI(d) = RSSI(1 m) − 10·n·log10(d).
type Estimator struct{ c Calibration }

// ErrInvalidCalibration is returned for calibrations that cannot give a meaningful estimate.
var ErrInvalidCalibration = errors.New("invalid calibration")

// NewEstimator validates the calibration: P0 ∈ [-127, 20] dBm, n ∈ [1, 6].
func NewEstimator(c Calibration) (Estimator, error) {
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	if !finite(c.RSSIAtOneMeter) || !finite(c.PathLossExponent) ||
		c.RSSIAtOneMeter < -127 || c.RSSIAtOneMeter > 20 ||
		c.PathLossExponent < 1 || c.PathLossExponent > 6 {
		return Estimator{}, ErrInvalidCalibration
	}
	return Estimator{c: c}, nil
}

// DistanceForRSSI returns the estimated distance, clamped to the limits.
// A non-finite RSSI counts as "as far away as we can tell" (fail closed).
func (e Estimator) DistanceForRSSI(rssi float64) float64 {
	if math.IsNaN(rssi) || math.IsInf(rssi, 0) {
		return MaximumDistance
	}
	d := math.Pow(10, (e.c.RSSIAtOneMeter-rssi)/(10*e.c.PathLossExponent))
	return math.Min(math.Max(d, MinimumDistance), MaximumDistance)
}

// RSSIForDistance is the inverse model (used for calibration and tests).
func (e Estimator) RSSIForDistance(meters float64) float64 {
	d := math.Min(math.Max(meters, MinimumDistance), MaximumDistance)
	return e.c.RSSIAtOneMeter - 10*e.c.PathLossExponent*math.Log10(d)
}
