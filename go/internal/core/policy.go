// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

package core

import (
	"math"
	"time"
)

// State of the lock policy.
type State int

// Policy states. See PLAN.md for the state diagram.
const (
	Disabled           State = iota // feature off or configuration unusable
	WaitingForPresence              // enabled, device not (yet) seen near
	Present                         // armed: device near
	Departing                       // armed: beyond lock distance, delay running
	Locking                         // lock requested, repeated until confirmed
	Locked                          // session locked, waiting for the user
)

func (s State) String() string {
	switch s {
	case Disabled:
		return "Disabled"
	case WaitingForPresence:
		return "WaitingForPresence"
	case Present:
		return "Present"
	case Departing:
		return "Departing"
	case Locking:
		return "Locking"
	case Locked:
		return "Locked"
	}
	return "Unknown"
}

// LockReason explains why a lock was requested.
type LockReason int

// Lock reasons.
const (
	ReasonNone LockReason = iota
	ReasonDeviceAway
	ReasonSignalLost
	ReasonBluetoothUnavailable
)

func (r LockReason) String() string {
	switch r {
	case ReasonNone:
		return "None"
	case ReasonDeviceAway:
		return "DeviceAway"
	case ReasonSignalLost:
		return "SignalLost"
	case ReasonBluetoothUnavailable:
		return "BluetoothUnavailable"
	}
	return "Unknown"
}

// PolicyConfig holds thresholds and timers.
type PolicyConfig struct {
	LockDistance        float64 // metres
	Hysteresis          float64 // metres; arm distance = LockDistance − Hysteresis
	LockDelay           time.Duration
	SignalLossTimeout   time.Duration
	LockRetryInterval   time.Duration
	MinimumSamplesToArm int
}

// DefaultPolicyConfig matches the defaults of proximitylock.kcfg.
func DefaultPolicyConfig() PolicyConfig {
	return PolicyConfig{
		LockDistance: 3, Hysteresis: 1,
		LockDelay: 10 * time.Second, SignalLossTimeout: 30 * time.Second,
		LockRetryInterval: 5 * time.Second, MinimumSamplesToArm: 3,
	}
}

// ArmDistance is the distance the device must come within to count as present.
func (c PolicyConfig) ArmDistance() float64 { return c.LockDistance - c.Hysteresis }

// Valid reports whether the configuration is usable.
func (c PolicyConfig) Valid() bool {
	finite := func(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
	return finite(c.LockDistance) && finite(c.Hysteresis) &&
		c.LockDistance > 0 && c.Hysteresis >= 0 && c.ArmDistance() > 0 &&
		c.LockDelay > 0 && c.SignalLossTimeout > 0 && c.LockRetryInterval > 0 &&
		c.MinimumSamplesToArm >= 1
}

// Action is the result of Evaluate.
type Action struct {
	RequestLock bool
	Reason      LockReason
}

// Policy decides when to lock. Pure state machine; not safe for concurrent use.
//
// Security properties:
//   - it can only request a lock, never unlock;
//   - once armed, every loss of information leads to a lock (fail closed);
//   - a requested lock is repeated until the session reports it is locked;
//   - it never arms on a single sample and re-arms after an unlock only when
//     the device has been seen near again (no lock loop when it is absent).
type Policy struct {
	cfg             PolicyConfig
	state           State
	reason          LockReason
	enabled         bool
	sourceAvailable bool
	sessionLocked   bool
	lastSample      *time.Time
	departingSince  *time.Time
	lastLockRequest *time.Time
}

// NewPolicy starts Disabled with the default configuration.
func NewPolicy() *Policy { return &Policy{cfg: DefaultPolicyConfig()} }

// SetConfig returns false and keeps the previous configuration if c is invalid.
func (p *Policy) SetConfig(c PolicyConfig) bool {
	if !c.Valid() {
		return false
	}
	p.cfg = c
	return true
}

// Config returns the active configuration.
func (p *Policy) Config() PolicyConfig { return p.cfg }

// State returns the current state.
func (p *Policy) State() State { return p.state }

// Reason returns the reason of the current/last lock request.
func (p *Policy) Reason() LockReason { return p.reason }

// Armed reports whether the device was seen near and monitoring is active.
func (p *Policy) Armed() bool { return p.state == Present || p.state == Departing }

func (p *Policy) enterIdle() {
	p.departingSince, p.lastLockRequest, p.reason = nil, nil, ReasonNone
	switch {
	case !p.enabled:
		p.state = Disabled
	case p.sessionLocked:
		p.state = Locked
	default:
		p.state = WaitingForPresence
	}
}

func (p *Policy) enterLocking(r LockReason) {
	p.state, p.reason = Locking, r
	p.departingSince, p.lastLockRequest = nil, nil
}

// SetEnabled: switching off is an explicit user decision and cancels a
// pending lock; switching on never locks by itself.
func (p *Policy) SetEnabled(enabled bool) {
	if enabled == p.enabled {
		return
	}
	p.enabled = enabled
	p.enterIdle()
}

// SetSourceAvailable reports whether the RSSI source works.
func (p *Policy) SetSourceAvailable(available bool) {
	p.sourceAvailable = available
	if !available && p.Armed() {
		p.enterLocking(ReasonBluetoothUnavailable)
	}
}

// SetSessionLocked reports the session lock state.
func (p *Policy) SetSessionLocked(locked bool) {
	p.sessionLocked = locked
	if p.state == Disabled {
		return
	}
	if locked {
		p.state = Locked
		p.departingSince, p.lastLockRequest = nil, nil
		return
	}
	// "Unlocked" only ends Locked. While Locking a stale "unlocked" must
	// never cancel the pending lock.
	if p.state == Locked {
		p.lastSample = nil
		p.enterIdle()
	}
}

// AddDistance feeds an estimate based on sampleCount samples.
func (p *Policy) AddDistance(meters float64, sampleCount int, now time.Time) {
	if math.IsNaN(meters) || math.IsInf(meters, 0) || meters < 0 {
		return
	}
	t := now
	p.lastSample = &t
	switch p.state {
	case WaitingForPresence:
		if p.sourceAvailable && sampleCount >= p.cfg.MinimumSamplesToArm && meters <= p.cfg.ArmDistance() {
			p.state = Present
		}
	case Present:
		if meters > p.cfg.LockDistance {
			p.state = Departing
			p.departingSince = &t
		}
	case Departing:
		if meters <= p.cfg.ArmDistance() {
			p.state = Present
			p.departingSince = nil
		}
	}
}

// Evaluate advances timers. Call periodically and after every input.
func (p *Policy) Evaluate(now time.Time) Action {
	if p.Armed() {
		switch {
		case !p.sourceAvailable:
			p.enterLocking(ReasonBluetoothUnavailable)
		case p.lastSample == nil || now.Sub(*p.lastSample) >= p.cfg.SignalLossTimeout:
			p.enterLocking(ReasonSignalLost)
		case p.state == Departing && p.departingSince != nil && now.Sub(*p.departingSince) >= p.cfg.LockDelay:
			p.enterLocking(ReasonDeviceAway)
		}
	}
	if p.state == Locking && (p.lastLockRequest == nil || now.Sub(*p.lastLockRequest) >= p.cfg.LockRetryInterval) {
		t := now
		p.lastLockRequest = &t
		return Action{RequestLock: true, Reason: p.reason}
	}
	return Action{}
}
