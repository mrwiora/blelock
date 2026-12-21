// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

package core

import (
	"math"
	"testing"
	"time"
)

func testConfig() PolicyConfig {
	return PolicyConfig{LockDistance: 3, Hysteresis: 1, LockDelay: 10 * time.Second,
		SignalLossTimeout: 30 * time.Second, LockRetryInterval: 5 * time.Second, MinimumSamplesToArm: 3}
}

type fixture struct {
	t       *testing.T
	p       *Policy
	now     time.Time
	samples int
}

func newFixture(t *testing.T) *fixture {
	f := &fixture{t: t, p: NewPolicy(), now: t0}
	if !f.p.SetConfig(testConfig()) {
		t.Fatal("config rejected")
	}
	f.p.SetEnabled(true)
	f.p.SetSourceAvailable(true)
	return f
}

func (f *fixture) sample(m float64) { f.samples++; f.p.AddDistance(m, f.samples, f.now) }
func (f *fixture) advance(d time.Duration) Action {
	f.now = f.now.Add(d)
	return f.p.Evaluate(f.now)
}
func (f *fixture) arm() {
	f.t.Helper()
	for i := 0; i < 3; i++ {
		f.sample(1)
		f.advance(200 * time.Millisecond)
	}
	f.expect(Present)
}
func (f *fixture) expect(s State) {
	f.t.Helper()
	if f.p.State() != s {
		f.t.Fatalf("state %v, want %v", f.p.State(), s)
	}
}
func (f *fixture) mustLock(a Action, r LockReason) {
	f.t.Helper()
	if !a.RequestLock || a.Reason != r {
		f.t.Fatalf("action %+v, want lock %v", a, r)
	}
}
func (f *fixture) mustNotLock(a Action) {
	f.t.Helper()
	if a.RequestLock {
		f.t.Fatalf("unexpected lock %+v", a)
	}
}

func TestPolicyStartsDisabledAndNeverLocksDisabled(t *testing.T) {
	p := NewPolicy()
	p.SetSourceAvailable(true)
	p.AddDistance(50, 10, t0)
	p.SetSourceAvailable(false)
	if p.Evaluate(t0.Add(time.Hour)).RequestLock || p.State() != Disabled {
		t.Fatal("disabled policy locked")
	}
}

func TestPolicyRejectsInvalidConfig(t *testing.T) {
	mutations := map[string]func(*PolicyConfig){
		"zero distance":          func(c *PolicyConfig) { c.LockDistance = 0 },
		"hysteresis >= distance": func(c *PolicyConfig) { c.Hysteresis = 3 },
		"negative hysteresis":    func(c *PolicyConfig) { c.Hysteresis = -1 },
		"zero delay":             func(c *PolicyConfig) { c.LockDelay = 0 },
		"zero loss timeout":      func(c *PolicyConfig) { c.SignalLossTimeout = 0 },
		"zero samples":           func(c *PolicyConfig) { c.MinimumSamplesToArm = 0 },
		"nan distance":           func(c *PolicyConfig) { c.LockDistance = math.NaN() },
		"zero retry":             func(c *PolicyConfig) { c.LockRetryInterval = 0 },
	}
	for name, m := range mutations {
		c := testConfig()
		m(&c)
		p := NewPolicy()
		before := p.Config()
		if p.SetConfig(c) || p.Config() != before {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestPolicyWaitsForPresenceWithoutLocking(t *testing.T) {
	f := newFixture(t)
	f.expect(WaitingForPresence)
	f.sample(20)
	f.mustNotLock(f.advance(time.Hour))
	f.p.SetSourceAvailable(false)
	f.mustNotLock(f.advance(time.Hour))
	f.expect(WaitingForPresence)
}

func TestPolicyArming(t *testing.T) {
	f := newFixture(t)
	f.sample(1)
	f.sample(1)
	f.expect(WaitingForPresence)
	f.sample(1)
	f.expect(Present)

	f = newFixture(t)
	for i := 0; i < 10; i++ {
		f.sample(2.5) // between arm (2 m) and lock (3 m)
	}
	f.expect(WaitingForPresence)

	f = newFixture(t)
	f.p.SetSourceAvailable(false)
	for i := 0; i < 5; i++ {
		f.sample(1)
	}
	f.expect(WaitingForPresence)
}

func TestPolicyLocksAfterSustainedDistance(t *testing.T) {
	f := newFixture(t)
	f.arm()
	f.sample(5)
	f.expect(Departing)
	for i := 0; i < 9; i++ {
		f.mustNotLock(f.advance(time.Second))
		f.sample(5)
	}
	f.mustLock(f.advance(time.Second), ReasonDeviceAway)
	f.expect(Locking)
}

func TestPolicyBriefExcursionAndHysteresis(t *testing.T) {
	f := newFixture(t)
	f.arm()
	f.sample(5)
	f.mustNotLock(f.advance(5 * time.Second))
	f.sample(1.5)
	f.expect(Present)
	f.mustNotLock(f.advance(20 * time.Second))

	f = newFixture(t)
	f.arm()
	f.sample(5)
	f.advance(5 * time.Second)
	f.sample(2.5)
	f.expect(Departing)
	f.mustLock(f.advance(5*time.Second), ReasonDeviceAway)
}

func TestPolicyFailsClosed(t *testing.T) {
	f := newFixture(t)
	f.arm()
	f.mustNotLock(f.advance(29 * time.Second))
	f.mustLock(f.advance(time.Second), ReasonSignalLost)

	f = newFixture(t)
	f.arm()
	f.p.SetSourceAvailable(false)
	f.mustLock(f.advance(0), ReasonBluetoothUnavailable)
}

func TestPolicyRetriesUntilConfirmed(t *testing.T) {
	f := newFixture(t)
	f.arm()
	f.p.SetSourceAvailable(false)
	f.mustLock(f.advance(0), ReasonBluetoothUnavailable)
	f.mustNotLock(f.advance(4 * time.Second))
	f.mustLock(f.advance(time.Second), ReasonBluetoothUnavailable)
	f.p.SetSessionLocked(false) // stale "unlocked" must not cancel
	f.expect(Locking)
	f.mustLock(f.advance(5*time.Second), ReasonBluetoothUnavailable)
	f.p.SetSessionLocked(true)
	f.expect(Locked)
	f.mustNotLock(f.advance(time.Hour))
}

func TestPolicySamplesWhileLockingDoNotCancel(t *testing.T) {
	f := newFixture(t)
	f.arm()
	f.sample(10)
	f.mustLock(f.advance(10*time.Second), ReasonDeviceAway)
	f.sample(0.5)
	f.expect(Locking)
	f.mustLock(f.advance(5*time.Second), ReasonDeviceAway)
}

func TestPolicyUnlockRequiresPresenceAgain(t *testing.T) {
	f := newFixture(t)
	f.arm()
	f.p.SetSessionLocked(true)
	f.expect(Locked)
	f.advance(time.Hour)
	f.p.SetSessionLocked(false)
	f.expect(WaitingForPresence)
	f.mustNotLock(f.advance(time.Hour))
	f.arm()
}

func TestPolicyDisableAndEnable(t *testing.T) {
	f := newFixture(t)
	f.arm()
	f.p.SetSourceAvailable(false)
	f.mustLock(f.advance(0), ReasonBluetoothUnavailable)
	f.p.SetEnabled(false)
	f.expect(Disabled)
	f.mustNotLock(f.advance(time.Hour))

	p := NewPolicy()
	p.SetConfig(testConfig())
	p.SetSessionLocked(true)
	p.SetEnabled(true)
	if p.State() != Locked {
		t.Fatal(p.State())
	}
}

func TestPolicyIgnoresInvalidDistances(t *testing.T) {
	f := newFixture(t)
	for i := 0; i < 5; i++ {
		f.p.AddDistance(math.NaN(), 10, f.now)
		f.p.AddDistance(-1, 10, f.now)
		f.p.AddDistance(math.Inf(1), 10, f.now)
	}
	f.expect(WaitingForPresence)
	f.arm()
	f.advance(29 * time.Second)
	f.p.AddDistance(math.NaN(), 10, f.now) // not a sign of life
	f.mustLock(f.advance(time.Second), ReasonSignalLost)
}
