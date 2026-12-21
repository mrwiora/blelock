// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

package core

import "time"

// FilterParameters tune the RSSI Kalman filter.
type FilterParameters struct {
	ProcessNoisePerSecond float64       // dB² per second the true RSSI may drift
	MeasurementNoise      float64       // dB², ~4 dB standard deviation per packet
	StaleAfter            time.Duration // restart from scratch after such a gap
}

// DefaultFilterParameters matches the C++ implementation.
func DefaultFilterParameters() FilterParameters {
	return FilterParameters{ProcessNoisePerSecond: 4.0, MeasurementNoise: 16.0, StaleAfter: 10 * time.Second}
}

// RSSIFilter is a one-dimensional Kalman filter (random-walk model) for
// advertisement RSSI. Process noise scales with the time between samples.
type RSSIFilter struct {
	p        FilterParameters
	estimate float64
	variance float64
	samples  int
	last     time.Time
}

// NewRSSIFilter clamps nonsensical parameters to safe minimums.
func NewRSSIFilter(p FilterParameters) *RSSIFilter {
	if p.ProcessNoisePerSecond < 0 {
		p.ProcessNoisePerSecond = 0
	}
	if p.MeasurementNoise < 0.01 {
		p.MeasurementNoise = 0.01
	}
	return &RSSIFilter{p: p}
}

// IsValidRSSI: BlueZ reports RSSI as int16, valid values are [-127, 20] dBm
// (Core Spec v5.4 Vol 4 Part E §7.7.65.2); 0 means "no value" in BlueZ.
func IsValidRSSI(rssi int) bool {
	return rssi >= -127 && rssi <= 20 && rssi != 0
}

// AddSample feeds a sample; returns false and changes nothing for an invalid value.
func (f *RSSIFilter) AddSample(rssi int, when time.Time) bool {
	if !IsValidRSSI(rssi) {
		return false
	}
	stale := f.samples > 0 && when.Sub(f.last) > f.p.StaleAfter
	if f.samples == 0 || stale {
		f.estimate = float64(rssi)
		f.variance = f.p.MeasurementNoise
		f.samples = 1
		f.last = when
		return true
	}
	dt := when.Sub(f.last).Seconds()
	if dt < 0 {
		dt = 0
	}
	predicted := f.variance + f.p.ProcessNoisePerSecond*dt
	gain := predicted / (predicted + f.p.MeasurementNoise)
	f.estimate += gain * (float64(rssi) - f.estimate)
	f.variance = (1 - gain) * predicted
	f.samples++
	if when.After(f.last) {
		f.last = when
	}
	return true
}

// Reset forgets all samples.
func (f *RSSIFilter) Reset() {
	f.estimate, f.variance, f.samples, f.last = 0, 0, 0, time.Time{}
}

// Estimate returns the filtered RSSI, or false when there is no sample.
func (f *RSSIFilter) Estimate() (float64, bool) {
	if f.samples == 0 {
		return 0, false
	}
	return f.estimate, true
}

// SampleCount is the number of samples the estimate is based on.
func (f *RSSIFilter) SampleCount() int { return f.samples }
