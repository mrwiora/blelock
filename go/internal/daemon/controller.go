// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Package daemon wires the RSSI source, the core policy and the session
// locker together. All methods run on the event loop.
package daemon

import (
	"log/slog"
	"time"

	"proximitylock/internal/config"
	"proximitylock/internal/core"
	"proximitylock/internal/eventloop"
)

// Source provides RSSI samples of one device.
type Source interface {
	Start(address string)
	Stop()
	Available() bool
	Reason() string
	DeviceName() string
}

// Locker locks the session.
type Locker interface {
	RequestLock()
	Locked() bool
}

// Status is a snapshot for logging, tests and (later) the D-Bus status interface.
type Status struct {
	State         core.State
	Reason        core.LockReason
	RSSI          float64
	HasRSSI       bool
	Distance      float64
	Available     bool
	SourceReason  string
	DeviceName    string
	LastLockError string
}

// Controller connects source, policy and locker.
type Controller struct {
	loop   *eventloop.Loop
	log    *slog.Logger
	source Source
	locker Locker

	policy    *core.Policy
	filter    *core.RSSIFilter
	estimator *core.Estimator
	cfg       config.Monitor
	lastState core.State
	lockError string

	tickInterval time.Duration
	stopTick     func()

	// Hooks for observers (tests); called on the loop.
	OnStateChanged  func(core.State)
	OnLockRequested func(core.LockReason)
}

// NewController creates a disabled controller; call Attach before ApplyConfig.
func NewController(loop *eventloop.Loop, log *slog.Logger, tick time.Duration) *Controller {
	return &Controller{loop: loop, log: log, policy: core.NewPolicy(),
		filter: core.NewRSSIFilter(core.DefaultFilterParameters()), tickInterval: tick}
}

// Attach sets source and locker (they need the controller as event sink first).
func (c *Controller) Attach(source Source, locker Locker) {
	c.source, c.locker = source, locker
	c.policy.SetSessionLocked(locker.Locked())
	c.policy.SetSourceAvailable(source.Available())
}

// ApplyConfig switches monitoring on, off or to another device.
func (c *Controller) ApplyConfig(cfg config.Monitor) {
	var estimator *core.Estimator
	if e, err := core.NewEstimator(cfg.Calibration); err == nil {
		estimator = &e
	}
	usable := cfg.Enabled && estimator != nil && c.policy.SetConfig(cfg.Policy)
	deviceChanged := cfg.DeviceAddress != c.cfg.DeviceAddress
	c.cfg = cfg
	c.estimator = estimator

	if !usable {
		c.policy.SetEnabled(false)
		c.setTicking(false)
		c.source.Stop()
		c.filter.Reset()
		c.afterInput()
		return
	}
	if deviceChanged {
		// Samples of a different device must not influence the new one.
		c.filter.Reset()
		c.policy.SetEnabled(false)
	}
	c.policy.SetEnabled(true)
	c.source.Start(cfg.DeviceAddress)
	c.policy.SetSourceAvailable(c.source.Available())
	c.setTicking(true)
	c.afterInput()
}

func (c *Controller) setTicking(on bool) {
	if on && c.stopTick == nil {
		c.stopTick = c.loop.Every(c.tickInterval, c.evaluate)
	} else if !on && c.stopTick != nil {
		c.stopTick()
		c.stopTick = nil
	}
}

// OnSample implements bluez.Events.
func (c *Controller) OnSample(rssi int) {
	now := time.Now()
	if c.estimator == nil || !c.filter.AddSample(rssi, now) {
		return
	}
	estimate, _ := c.filter.Estimate()
	c.policy.AddDistance(c.estimator.DistanceForRSSI(estimate), c.filter.SampleCount(), now)
	c.afterInput()
}

// OnAvailability implements bluez.Events.
func (c *Controller) OnAvailability(available bool) {
	if !available {
		c.filter.Reset()
	}
	c.policy.SetSourceAvailable(available)
	c.afterInput()
}

// OnLockedChanged implements locker.Events.
func (c *Controller) OnLockedChanged(locked bool) {
	if !locked {
		// Whatever was measured before the lock is stale now.
		c.filter.Reset()
		c.lockError = ""
	}
	c.policy.SetSessionLocked(locked)
	c.afterInput()
}

// OnLockFailed implements locker.Events.
func (c *Controller) OnLockFailed(err string) {
	c.lockError = err
	c.log.Error("could not lock the session", "error", err)
}

// Armed reports whether a lock would follow a loss of signal.
func (c *Controller) Armed() bool { return c.policy.Armed() }

// RequestLockNow is used on fatal errors while armed (fail closed).
func (c *Controller) RequestLockNow() {
	if c.locker != nil {
		c.locker.RequestLock()
	}
}

func (c *Controller) afterInput() { c.evaluate() }

func (c *Controller) evaluate() {
	action := c.policy.Evaluate(time.Now())
	if action.RequestLock && c.locker != nil {
		c.log.Info("locking session", "reason", action.Reason.String())
		if c.OnLockRequested != nil {
			c.OnLockRequested(action.Reason)
		}
		c.locker.RequestLock()
	}
	if state := c.policy.State(); state != c.lastState {
		c.log.Info("state", "from", c.lastState.String(), "to", state.String())
		c.lastState = state
		if c.OnStateChanged != nil {
			c.OnStateChanged(state)
		}
	}
}

// Status returns a snapshot.
func (c *Controller) Status() Status {
	s := Status{State: c.policy.State(), Reason: c.policy.Reason(), LastLockError: c.lockError}
	if c.source != nil {
		s.Available, s.SourceReason, s.DeviceName = c.source.Available(), c.source.Reason(), c.source.DeviceName()
	}
	if rssi, ok := c.filter.Estimate(); ok && c.estimator != nil {
		s.RSSI, s.HasRSSI, s.Distance = rssi, true, c.estimator.DistanceForRSSI(rssi)
	}
	return s
}
