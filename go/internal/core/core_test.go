// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

package core

import (
	"math"
	"testing"
	"time"
)

var t0 = time.Unix(1_700_000_000, 0)

func TestNormalizeAddress(t *testing.T) {
	ok := map[string]string{
		"aa:bb:cc:dd:ee:ff": "AA:BB:CC:DD:EE:FF",
		"01:23:45:67:89:Ab": "01:23:45:67:89:AB",
	}
	for in, want := range ok {
		if got, valid := NormalizeAddress(in); !valid || got != want {
			t.Errorf("%q: got %q,%v want %q", in, got, valid, want)
		}
	}
	bad := []string{"", "AA:BB:CC:DD:EE", "AA:BB:CC:DD:EE:FF:", "AA-BB-CC-DD-EE-FF", "GG:BB:CC:DD:EE:FF",
		"00:00:00:00:00:00", " AA:BB:CC:DD:EE:F", "AA:BB:CC:DD:EE:F\x00", "ÄA:BB:CC:DD:EE:F"}
	for _, in := range bad {
		if got, valid := NormalizeAddress(in); valid {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
	if s := DevicePathSuffix("AA:BB:CC:DD:EE:FF"); s != "dev_AA_BB_CC_DD_EE_FF" {
		t.Error(s)
	}
}

// Fixed vectors for d = 10^((P0 − RSSI) / (10 n)), identical to distanceestimatortest.cpp.
func TestEstimatorKnownValues(t *testing.T) {
	cases := []struct{ p0, n, rssi, meters float64 }{
		{-60, 2, -60, 1},
		{-60, 2, -80, 10},
		{-60, 2, -40, 0.1},
		{-59, 2.5, -74, math.Pow(10, 0.6)},
		{-50, 4, -62, math.Pow(10, 0.3)},
	}
	for _, c := range cases {
		e, err := NewEstimator(Calibration{c.p0, c.n})
		if err != nil {
			t.Fatal(err)
		}
		if d := e.DistanceForRSSI(c.rssi); math.Abs(d-c.meters) > 1e-9 {
			t.Errorf("%+v: distance %v", c, d)
		}
		if r := e.RSSIForDistance(c.meters); math.Abs(r-c.rssi) > 1e-9 {
			t.Errorf("%+v: rssi %v", c, r)
		}
	}
}

func TestEstimatorLimits(t *testing.T) {
	e, _ := NewEstimator(Calibration{-60, 2})
	if e.DistanceForRSSI(-1127) != MaximumDistance || e.DistanceForRSSI(1000) != MinimumDistance {
		t.Error("not clamped")
	}
	if e.DistanceForRSSI(math.NaN()) != MaximumDistance || e.DistanceForRSSI(math.Inf(1)) != MaximumDistance {
		t.Error("non-finite RSSI must be far (fail closed)")
	}
	for _, c := range []Calibration{{-60, 0.5}, {-60, 7}, {-60, math.NaN()}, {-128, 2}, {21, 2}, {math.Inf(1), 2}} {
		if _, err := NewEstimator(c); err == nil {
			t.Errorf("%+v accepted", c)
		}
	}
}

func TestFilterRejectsInvalid(t *testing.T) {
	for _, v := range []int{0, -32768, -128, 21, 127} {
		f := NewRSSIFilter(DefaultFilterParameters())
		if f.AddSample(v, t0) {
			t.Errorf("%d accepted", v)
		}
		if _, ok := f.Estimate(); ok {
			t.Errorf("%d produced an estimate", v)
		}
	}
}

func TestFilterSmoothsAndFollows(t *testing.T) {
	f := NewRSSIFilter(DefaultFilterParameters())
	now := t0
	for i := 0; i < 50; i++ {
		v := -78
		if i%2 == 1 {
			v = -62
		}
		f.AddSample(v, now)
		now = now.Add(200 * time.Millisecond)
	}
	if e, _ := f.Estimate(); math.Abs(e+70) >= 3 {
		t.Errorf("noise not smoothed: %v", e)
	}

	f.Reset()
	for i := 0; i < 20; i++ {
		f.AddSample(-55, now)
		now = now.Add(200 * time.Millisecond)
	}
	for i := 0; i < 25; i++ {
		f.AddSample(-80, now)
		now = now.Add(200 * time.Millisecond)
	}
	if e, _ := f.Estimate(); e >= -77 {
		t.Errorf("step not followed within 5 s: %v", e)
	}
}

func TestFilterStaleGapAndReset(t *testing.T) {
	f := NewRSSIFilter(DefaultFilterParameters())
	f.AddSample(-50, t0)
	f.AddSample(-50, t0.Add(100*time.Millisecond))
	f.AddSample(-90, t0.Add(100*time.Millisecond+11*time.Second))
	if e, _ := f.Estimate(); e != -90 || f.SampleCount() != 1 {
		t.Errorf("stale gap: %v %d", e, f.SampleCount())
	}
	f.Reset()
	if _, ok := f.Estimate(); ok {
		t.Error("reset kept estimate")
	}
}
