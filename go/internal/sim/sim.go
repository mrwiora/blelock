// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Package sim simulates a Bluetooth LE device moving around, for driving the
// real daemon (Go or kded6) without hardware. It hosts fake bluetoothd,
// kscreenlocker and logind on private buses and a control interface:
//
//	service   org.kde.proximitylock.Simulator   (on the simulated system bus)
//	path      /org/kde/proximitylock/Simulator
//	interface org.kde.proximitylock.Simulator1
//
// Distances are turned into RSSI with the same log-distance model the daemon
// uses, with the simulator's own calibration, so a daemon calibrated alike
// estimates the set distance back.
package sim

import (
	"fmt"
	"math"
	"sort"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"

	"proximitylock/internal/core"
	"proximitylock/internal/dbusx"
	"proximitylock/internal/fakes"
)

// D-Bus names of the control interface.
const (
	Name      = "org.kde.proximitylock.Simulator"
	Path      = dbus.ObjectPath("/org/kde/proximitylock/Simulator")
	Interface = "org.kde.proximitylock.Simulator1"
	errorName = "org.kde.proximitylock.Simulator.Error.InvalidArgs"
)

// Input limits.
const (
	MaxJitter      = 20  // dB
	MaxNameBytes   = 248 // Bluetooth Core Spec Vol 3 Part C §3.2.2: device name ≤ 248 octets
	MaxWalkSeconds = 3600
	walkStep       = 200 * time.Millisecond
)

// Options configure a simulator.
type Options struct {
	DeviceAddress string // normalized; default fakes.DeviceAddress
	DeviceName    string // default "Simulated Watch"
	Calibration   core.Calibration
	Jitter        int // initial jitter in dB
}

// DefaultOptions: P0 −60 dBm, n 2 (free space), 4 dB jitter.
func DefaultOptions() Options {
	return Options{DeviceAddress: fakes.DeviceAddress, DeviceName: "Simulated Watch",
		Calibration: core.Calibration{RSSIAtOneMeter: -60, PathLossExponent: 2}, Jitter: 4}
}

// Simulator owns the fakes and the control interface.
type Simulator struct {
	mu          sync.Mutex
	est         core.Estimator
	bluez       *fakes.Bluez
	ss          *fakes.ScreenSaver
	logind      *fakes.Logind
	notes       *fakes.Notifications
	conns       []*dbus.Conn
	distance    float64
	rssi        int16
	jitter      int
	advertising bool
	walkStop    chan struct{}
	lockMode    string
}

// Start connects to the two (private!) buses and claims the fake services
// and the control name. Callers must never pass the real buses.
func Start(systemAddr, sessionAddr string, opts Options) (*Simulator, error) {
	est, err := core.NewEstimator(opts.Calibration)
	if err != nil {
		return nil, err
	}
	addr, ok := core.NormalizeAddress(opts.DeviceAddress)
	if !ok {
		return nil, fmt.Errorf("invalid device address %q", opts.DeviceAddress)
	}
	if err := validName(opts.DeviceName); err != nil {
		return nil, err
	}
	if opts.Jitter < 0 || opts.Jitter > MaxJitter {
		return nil, fmt.Errorf("jitter must be 0..%d dB", MaxJitter)
	}
	s := &Simulator{est: est, jitter: opts.Jitter, lockMode: "normal"}
	s.distance = 1
	s.rssi = s.rssiFor(1) // before the control interface is published
	connect := func(addr string) (*dbus.Conn, error) {
		c, err := dbus.Connect(addr)
		if err == nil {
			s.conns = append(s.conns, c)
		}
		return c, err
	}
	fail := func(err error) (*Simulator, error) { s.Close(); return nil, err }

	c, err := connect(systemAddr)
	if err != nil {
		return fail(err)
	}
	if s.bluez, err = fakes.NewBluezDevice(c, addr, opts.DeviceName); err != nil {
		return fail(err)
	}
	if c, err = connect(sessionAddr); err != nil {
		return fail(err)
	}
	if s.ss, err = fakes.NewScreenSaver(c); err != nil {
		return fail(err)
	}
	if c, err = connect(sessionAddr); err != nil {
		return fail(err)
	}
	if s.notes, err = fakes.NewNotifications(c); err != nil {
		return fail(err)
	}
	if c, err = connect(systemAddr); err != nil {
		return fail(err)
	}
	if s.logind, err = fakes.NewLogind(c, s.ss); err != nil {
		return fail(err)
	}
	if c, err = connect(systemAddr); err != nil {
		return fail(err)
	}
	if err := exportControl(c, s); err != nil {
		return fail(err)
	}
	return s, nil
}

func exportControl(c *dbus.Conn, s *Simulator) error {
	if err := c.Export(control{s}, Path, Interface); err != nil {
		return err
	}
	node := &introspect.Node{Name: string(Path), Interfaces: []introspect.Interface{
		introspect.IntrospectData,
		{Name: Interface, Methods: introspect.Methods(control{})},
	}}
	if err := c.Export(introspect.NewIntrospectable(node), Path, "org.freedesktop.DBus.Introspectable"); err != nil {
		return err
	}
	reply, err := c.RequestName(Name, dbus.NameFlagDoNotQueue)
	if err != nil {
		return err
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		return fmt.Errorf("%s already taken", Name)
	}
	return nil
}

// Close stops walks and the fakes and closes all connections.
func (s *Simulator) Close() {
	s.mu.Lock()
	s.stopWalkLocked()
	s.mu.Unlock()
	if s.bluez != nil {
		s.bluez.Close()
	}
	for _, c := range s.conns {
		_ = c.Close()
	}
}

func (s *Simulator) rssiFor(meters float64) int16 {
	r := math.Round(s.est.RSSIForDistance(meters))
	// Keep a valid BlueZ value: [-127, 20] and never 0 ("no value").
	r = math.Max(-127, math.Min(r, 20))
	if r == 0 {
		r = -1
	}
	return int16(r)
}

func (s *Simulator) applyLocked() {
	s.bluez.SetAdvertising(s.advertising, s.rssi, s.jitter)
}

func (s *Simulator) stopWalkLocked() {
	if s.walkStop != nil {
		close(s.walkStop)
		s.walkStop = nil
	}
}

func (s *Simulator) setDistanceLocked(m float64) {
	s.distance, s.rssi, s.advertising = m, s.rssiFor(m), true
	s.applyLocked()
}

func invalid(format string, args ...interface{}) *dbus.Error {
	return dbus.NewError(errorName, []interface{}{fmt.Sprintf(format, args...)})
}

func validDistance(m float64) *dbus.Error {
	if math.IsNaN(m) || math.IsInf(m, 0) || m < core.MinimumDistance || m > core.MaximumDistance {
		return invalid("distance must be %g..%g m", core.MinimumDistance, core.MaximumDistance)
	}
	return nil
}

func validName(name string) error {
	if !utf8.ValidString(name) || len(name) == 0 || len(name) > MaxNameBytes {
		return fmt.Errorf("name must be valid UTF-8, 1..%d bytes", MaxNameBytes)
	}
	return nil
}

// control is the exported D-Bus object; every method validates its input.
// Control characters in names are allowed on purpose: they test sanitising.
type control struct{ s *Simulator }

// SetDistance places the advertising device at m metres.
func (c control) SetDistance(msg dbus.Message, m float64) *dbus.Error {
	if err := dbusx.ExactSignature(msg, m); err != nil {
		return err
	}
	if err := validDistance(m); err != nil {
		return err
	}
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	c.s.stopWalkLocked()
	c.s.setDistanceLocked(m)
	return nil
}

// SetRssi sets the advertised RSSI directly (dBm, [-127, 20], not 0).
func (c control) SetRssi(msg dbus.Message, rssi int16) *dbus.Error {
	if err := dbusx.ExactSignature(msg, rssi); err != nil {
		return err
	}
	if !core.IsValidRSSI(int(rssi)) {
		return invalid("rssi must be -127..20 dBm and not 0")
	}
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	c.s.stopWalkLocked()
	c.s.rssi, c.s.distance, c.s.advertising = rssi, c.s.est.DistanceForRSSI(float64(rssi)), true
	c.s.applyLocked()
	return nil
}

// SetJitter sets the packet-to-packet RSSI variation in dB.
func (c control) SetJitter(msg dbus.Message, db uint32) *dbus.Error {
	if err := dbusx.ExactSignature(msg, db); err != nil {
		return err
	}
	if db > MaxJitter {
		return invalid("jitter must be 0..%d dB", MaxJitter)
	}
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	c.s.jitter = int(db)
	c.s.applyLocked()
	return nil
}

// Walk moves the device linearly from its current distance to `to` metres.
func (c control) Walk(msg dbus.Message, to float64, seconds uint32) *dbus.Error {
	if err := dbusx.ExactSignature(msg, to, seconds); err != nil {
		return err
	}
	if err := validDistance(to); err != nil {
		return err
	}
	if seconds < 1 || seconds > MaxWalkSeconds {
		return invalid("seconds must be 1..%d", MaxWalkSeconds)
	}
	s := c.s
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopWalkLocked()
	stop := make(chan struct{})
	s.walkStop = stop
	from, start, total := s.distance, time.Now(), time.Duration(seconds)*time.Second
	go func() {
		t := time.NewTicker(walkStep)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-t.C:
				f := math.Min(1, float64(now.Sub(start))/float64(total))
				s.mu.Lock()
				if s.walkStop != stop {
					s.mu.Unlock()
					return
				}
				s.setDistanceLocked(from + (to-from)*f)
				if f >= 1 {
					s.walkStop = nil
					s.mu.Unlock()
					return
				}
				s.mu.Unlock()
			}
		}
	}()
	return nil
}

// SetAdvertising starts or stops the device's advertisements (out of range / back).
func (c control) SetAdvertising(msg dbus.Message, on bool) *dbus.Error {
	if err := dbusx.ExactSignature(msg, on); err != nil {
		return err
	}
	c.s.mu.Lock()
	defer c.s.mu.Unlock()
	c.s.stopWalkLocked()
	c.s.advertising = on
	c.s.applyLocked()
	return nil
}

// SetPowered switches the simulated adapter.
func (c control) SetPowered(msg dbus.Message, on bool) *dbus.Error {
	if err := dbusx.ExactSignature(msg, on); err != nil {
		return err
	}
	c.s.bluez.SetPowered(on)
	return nil
}

// SetPaired removes the device and adds it again, paired or not.
func (c control) SetPaired(msg dbus.Message, paired bool) *dbus.Error {
	if err := dbusx.ExactSignature(msg, paired); err != nil {
		return err
	}
	c.s.bluez.RemoveDevice()
	c.s.bluez.AddDevice(paired)
	return nil
}

// RemoveDevice simulates removing the device in the Bluetooth settings.
func (c control) RemoveDevice() *dbus.Error {
	c.s.bluez.RemoveDevice()
	return nil
}

// AddDevice adds the (paired) device again.
func (c control) AddDevice() *dbus.Error {
	c.s.bluez.AddDevice(true)
	return nil
}

// SetName changes the device alias (remote controlled in reality).
func (c control) SetName(msg dbus.Message, name string) *dbus.Error {
	if err := dbusx.ExactSignature(msg, name); err != nil {
		return err
	}
	if err := validName(name); err != nil {
		return invalid("%v", err)
	}
	c.s.bluez.SetName(name)
	return nil
}

// Unlock simulates the user unlocking the screen.
func (c control) Unlock() *dbus.Error {
	c.s.ss.Unlock()
	return nil
}

// SetLockBehaviour: normal | ignore (screen locker never confirms → logind
// fallback) | fail (screen locker refuses) | fail-all (logind refuses too).
func (c control) SetLockBehaviour(msg dbus.Message, mode string) *dbus.Error {
	if err := dbusx.ExactSignature(msg, mode); err != nil {
		return err
	}
	var ssFail, ssIgnore, logindFail bool
	switch mode {
	case "normal":
	case "ignore":
		ssIgnore = true
	case "fail":
		ssFail = true
	case "fail-all":
		ssFail, logindFail = true, true
	default:
		return invalid("mode must be normal, ignore, fail or fail-all")
	}
	c.s.mu.Lock()
	c.s.lockMode = mode
	c.s.mu.Unlock()
	c.s.ss.SetFailLock(ssFail)
	c.s.ss.SetIgnoreLock(ssIgnore)
	c.s.logind.SetFail(logindFail)
	return nil
}

// Status returns the simulated world.
func (c control) Status() (map[string]dbus.Variant, *dbus.Error) {
	s := c.s
	s.mu.Lock()
	distance, walking, mode := s.distance, s.walkStop != nil, s.lockMode
	s.mu.Unlock()
	b := s.bluez.State()
	return map[string]dbus.Variant{
		"Address":              dbus.MakeVariant(b.Address),
		"Name":                 dbus.MakeVariant(b.Name),
		"Distance":             dbus.MakeVariant(distance),
		"Rssi":                 dbus.MakeVariant(b.AdvertisedRSSI),
		"Jitter":               dbus.MakeVariant(uint32(b.Jitter)),
		"Advertising":          dbus.MakeVariant(b.Advertising),
		"Walking":              dbus.MakeVariant(walking),
		"Powered":              dbus.MakeVariant(b.Powered),
		"DevicePresent":        dbus.MakeVariant(b.Device),
		"Paired":               dbus.MakeVariant(b.Paired),
		"DiscoveryClients":     dbus.MakeVariant(uint32(b.DiscoveryClients)),
		"Locked":               dbus.MakeVariant(s.ss.Active()),
		"LockBehaviour":        dbus.MakeVariant(mode),
		"ScreenSaverLockCalls": dbus.MakeVariant(uint32(s.ss.LockCalls())),
		"LogindLockCalls":      dbus.MakeVariant(uint32(s.logind.LockCalls())),
	}, nil
}

type notification struct {
	Summary, Body string
	Urgency       byte
}

// Notifications returns the desktop notifications the daemon sent (newest last).
func (c control) Notifications() ([]notification, *dbus.Error) {
	list := c.s.notes.List()
	out := make([]notification, len(list))
	for i, n := range list {
		out[i] = notification{n.Summary, n.Body, n.Urgency}
	}
	return out, nil
}

// NotificationLog gives tests direct access.
func (s *Simulator) NotificationLog() []fakes.Notification { return s.notes.List() }

// SortedKeys is a helper for printing a{sv} maps deterministically.
func SortedKeys(m map[string]dbus.Variant) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
