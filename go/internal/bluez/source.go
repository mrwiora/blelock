// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Package bluez obtains RSSI samples of one paired device from bluetoothd
// over D-Bus (org.bluez, doc/org.bluez.Adapter.rst, doc/org.bluez.Device.rst).
//
// The source owns its system-bus connection. Every signal is accepted only
// from the current unique-name owner of org.bluez (on the system bus only
// root may own that name), so another process of the user cannot inject
// RSSI values or fake device state.
package bluez

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"time"

	"github.com/godbus/dbus/v5"

	"proximitylock/internal/core"
	"proximitylock/internal/eventloop"
	"proximitylock/internal/textutil"
)

// D-Bus names used here.
const (
	Service          = "org.bluez"
	AdapterInterface = "org.bluez.Adapter1"
	DeviceInterface  = "org.bluez.Device1"
	propsInterface   = "org.freedesktop.DBus.Properties"
	objMgrInterface  = "org.freedesktop.DBus.ObjectManager"
	busName          = "org.freedesktop.DBus"
)

// Events receives the source's output on the event loop.
type Events interface {
	OnSample(rssi int)
	OnAvailability(available bool)
}

// Timing of the source. BlueZ reports RSSI only on change, so a stationary
// device can go silent; discovery is restarted after RestartAfter without a
// sample. Worst case until the next report: RestartAfter + ProbeInterval +
// one advertising interval, below the minimum signal loss timeout (5 s).
type Timing struct {
	ProbeInterval time.Duration
	RestartAfter  time.Duration
	RetryInterval time.Duration // re-check while unavailable
	CallTimeout   time.Duration
}

// DefaultTiming matches the C++ implementation.
func DefaultTiming() Timing {
	return Timing{ProbeInterval: time.Second, RestartAfter: 3 * time.Second, RetryInterval: 5 * time.Second, CallTimeout: 5 * time.Second}
}

// Source must only be used from the event loop goroutine.
type Source struct {
	conn   *dbus.Conn
	loop   *eventloop.Loop
	ev     Events
	timing Timing
	log    *slog.Logger

	owner   string // unique name of the org.bluez owner, "" if none
	active  bool
	address string

	devicePath, adapterPath dbus.ObjectPath
	deviceName              string
	adapterDiscovering      bool

	available bool
	reason    string

	discoveryRequested bool
	discoveryAdapter   dbus.ObjectPath
	discoveryGen       uint64
	evalGen            uint64
	lastSample         time.Time
	lastAttempt        time.Time

	stopProbe func()
	// Discovery calls must reach bluetoothd in order (a Stop overtaking the
	// following Start would end the new session), so one worker sends them.
	calls      chan func()
	workerDone chan struct{}
}

// New subscribes to bluetoothd signals on conn. The source takes ownership of conn.
func New(conn *dbus.Conn, loop *eventloop.Loop, ev Events, timing Timing, log *slog.Logger) (*Source, error) {
	s := &Source{conn: conn, loop: loop, ev: ev, timing: timing, log: log, reason: "Connecting to the Bluetooth service",
		calls: make(chan func(), 64), workerDone: make(chan struct{})}
	go func() {
		defer close(s.workerDone)
		for call := range s.calls {
			call()
		}
	}()
	matches := [][]dbus.MatchOption{
		{dbus.WithMatchSender(Service), dbus.WithMatchInterface(propsInterface), dbus.WithMatchMember("PropertiesChanged")},
		{dbus.WithMatchSender(Service), dbus.WithMatchInterface(objMgrInterface)},
		{dbus.WithMatchSender(busName), dbus.WithMatchInterface(busName), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, Service)},
	}
	for _, m := range matches {
		if err := conn.AddMatchSignal(m...); err != nil {
			return nil, err
		}
	}
	ch := make(chan *dbus.Signal, 128)
	conn.Signal(ch)
	go func() {
		for sig := range ch {
			loop.Post(func() { s.handleSignal(sig) })
		}
		loop.Post(func() { s.unavailable("Lost the connection to the system bus") })
	}()
	s.stopProbe = loop.Every(timing.ProbeInterval, s.probe)
	s.refreshOwner()
	return s, nil
}

// Close stops discovery and closes the connection.
func (s *Source) Close() {
	s.Stop()
	s.stopProbe()
	close(s.calls)
	<-s.workerDone
	_ = s.conn.Close()
}

// Start monitors the device with the given normalized identity address.
func (s *Source) Start(address string) {
	if s.active && address == s.address {
		return
	}
	if s.active {
		s.Stop()
	}
	s.active, s.address = true, address
	s.reevaluate()
}

// Stop ends monitoring.
func (s *Source) Stop() {
	s.active, s.address = false, ""
	s.detach()
	s.setAvailable(false, "Monitoring stopped")
}

// Available reports whether samples can arrive.
func (s *Source) Available() bool { return s.available }

// Reason explains why the source is unavailable.
func (s *Source) Reason() string {
	if s.available {
		return ""
	}
	return s.reason
}

// DeviceName is the sanitized alias of the monitored device.
func (s *Source) DeviceName() string { return s.deviceName }

func (s *Source) setAvailable(available bool, reason string) {
	changed := available != s.available || reason != s.reason
	s.available, s.reason = available, reason
	if changed {
		s.log.Info("source availability", "available", available, "reason", reason)
		s.ev.OnAvailability(available)
	}
}

func (s *Source) unavailable(reason string) {
	s.detach()
	s.setAvailable(false, reason)
}

func (s *Source) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), s.timing.CallTimeout)
}

func (s *Source) refreshOwner() {
	go func() {
		ctx, cancel := s.ctx()
		defer cancel()
		var owner string
		err := s.conn.BusObject().CallWithContext(ctx, busName+".GetNameOwner", 0, Service).Store(&owner)
		s.loop.Post(func() {
			if err != nil {
				owner = ""
			}
			s.setOwner(owner)
		})
	}()
}

func (s *Source) setOwner(owner string) {
	if owner == s.owner {
		return
	}
	s.log.Info("org.bluez owner changed", "owner", owner)
	s.owner = owner
	// Anything learned from the previous owner is void.
	s.unavailable("Bluetooth service restarted")
	s.reevaluate()
}

func (s *Source) handleSignal(sig *dbus.Signal) {
	if sig.Name == busName+".NameOwnerChanged" {
		if sig.Sender != busName || len(sig.Body) != 3 {
			return
		}
		name, ok1 := sig.Body[0].(string)
		newOwner, ok2 := sig.Body[2].(string)
		if ok1 && ok2 && name == Service {
			s.setOwner(newOwner)
		}
		return
	}
	if s.owner == "" || sig.Sender != s.owner {
		s.log.Debug("ignored signal from non-owner", "sender", sig.Sender, "member", sig.Name)
		return
	}
	switch sig.Name {
	case propsInterface + ".PropertiesChanged":
		s.onPropertiesChanged(sig)
	case objMgrInterface + ".InterfacesAdded", objMgrInterface + ".InterfacesRemoved":
		if len(sig.Body) < 1 {
			return
		}
		path, ok := sig.Body[0].(dbus.ObjectPath)
		if !ok {
			return
		}
		if s.devicePath == "" || path == s.devicePath || path == s.adapterPath {
			s.reevaluate()
		}
	}
}

func (s *Source) onPropertiesChanged(sig *dbus.Signal) {
	if len(sig.Body) != 3 {
		return
	}
	iface, ok1 := sig.Body[0].(string)
	changed, ok2 := sig.Body[1].(map[string]dbus.Variant)
	if !ok1 || !ok2 {
		return
	}
	switch {
	case sig.Path == s.devicePath && s.devicePath != "" && iface == DeviceInterface:
		if v, ok := changed["RSSI"]; ok {
			s.onRSSI(v)
		}
		for key := range changed {
			if key == "Paired" || key == "Bonded" || key == "Blocked" || key == "Adapter" || key == "Alias" {
				s.reevaluate()
				break
			}
		}
	case sig.Path == s.adapterPath && s.adapterPath != "" && iface == AdapterInterface:
		if v, ok := changed["Discovering"]; ok {
			if b, ok := v.Value().(bool); ok {
				s.adapterDiscovering = b
			}
		}
		if _, ok := changed["Powered"]; ok {
			s.reevaluate()
		}
	}
}

func (s *Source) onRSSI(v dbus.Variant) {
	// The Device1 RSSI property is int16 ("n"); anything else is malformed.
	raw, ok := v.Value().(int16)
	if !ok || !s.discoveryRequested {
		return
	}
	// Invalidation (discovery stopped) arrives as 0: not a sample.
	if !core.IsValidRSSI(int(raw)) {
		return
	}
	s.lastSample = time.Now()
	s.ev.OnSample(int(raw))
}

type managedObjects = map[dbus.ObjectPath]map[string]map[string]dbus.Variant

func (s *Source) reevaluate() {
	if !s.active {
		return
	}
	s.evalGen++
	gen := s.evalGen
	s.lastAttempt = time.Now()
	go func() {
		ctx, cancel := s.ctx()
		defer cancel()
		var objects managedObjects
		err := s.conn.Object(Service, "/").CallWithContext(ctx, objMgrInterface+".GetManagedObjects", 0).Store(&objects)
		s.loop.Post(func() {
			if gen != s.evalGen || !s.active {
				return // superseded
			}
			s.apply(objects, err)
		})
	}()
}

func boolProp(props map[string]dbus.Variant, key string) bool {
	v, ok := props[key]
	if !ok {
		return false
	}
	b, ok := v.Value().(bool)
	return ok && b
}

func stringProp(props map[string]dbus.Variant, key string) string {
	if v, ok := props[key]; ok {
		if str, ok := v.Value().(string); ok {
			return str
		}
	}
	return ""
}

func (s *Source) apply(objects managedObjects, err error) {
	if err != nil || s.owner == "" {
		s.unavailable("Bluetooth service is not running")
		return
	}
	var paths []string
	for path, ifaces := range objects {
		if dev, ok := ifaces[DeviceInterface]; ok && stringProp(dev, "Address") == s.address {
			paths = append(paths, string(path))
		}
	}
	if len(paths) == 0 {
		s.unavailable("Device is not known to the Bluetooth service")
		return
	}
	sort.Strings(paths) // deterministic with several adapters
	devicePath := dbus.ObjectPath(paths[0])
	dev := objects[devicePath][DeviceInterface]

	// Only bonded devices: with LE privacy BlueZ resolves rotating private
	// addresses to the identity address via the IRK exchanged when pairing.
	// An unpaired device would be matched purely on an address anyone can advertise.
	if !boolProp(dev, "Paired") {
		s.unavailable("Device is not paired")
		return
	}
	if boolProp(dev, "Blocked") {
		s.unavailable("Device is blocked")
		return
	}
	adapterVar, ok := dev["Adapter"]
	adapterPath, ok2 := adapterVar.Value().(dbus.ObjectPath)
	adapter, ok3 := objects[adapterPath][AdapterInterface]
	if !ok || !ok2 || !ok3 || !boolProp(adapter, "Powered") {
		s.unavailable("Bluetooth adapter is powered off")
		return
	}

	if devicePath != s.devicePath || adapterPath != s.adapterPath {
		s.detach()
		s.devicePath, s.adapterPath = devicePath, adapterPath
		s.lastSample = time.Now()
	}
	name := stringProp(dev, "Alias")
	if name == "" {
		name = stringProp(dev, "Name")
	}
	s.deviceName = textutil.ForDisplay(name)
	s.adapterDiscovering = boolProp(adapter, "Discovering")
	if !s.discoveryRequested {
		s.startDiscovery()
	}
}

func (s *Source) detach() {
	s.stopDiscovery()
	s.devicePath, s.adapterPath, s.deviceName = "", "", ""
	s.adapterDiscovering = false
}

func (s *Source) startDiscovery() {
	s.discoveryRequested = true
	s.discoveryAdapter = s.adapterPath
	s.discoveryGen++
	gen, adapter := s.discoveryGen, s.adapterPath
	s.calls <- func() {
		ctx, cancel := s.ctx()
		defer cancel()
		obj := s.conn.Object(Service, adapter)
		// A proximity (RSSI) filter makes BlueZ report every RSSI change
		// (src/adapter.c: device_set_rssi_with_delta(dev, rssi, 0)); without it
		// only changes of at least 8 dB are reported.
		filter := map[string]dbus.Variant{
			"Transport":     dbus.MakeVariant("le"),
			"DuplicateData": dbus.MakeVariant(true),
			"RSSI":          dbus.MakeVariant(int16(-127)),
		}
		err := obj.CallWithContext(ctx, AdapterInterface+".SetDiscoveryFilter", 0, filter).Err
		stage := "filter"
		if err == nil {
			stage = "start"
			err = obj.CallWithContext(ctx, AdapterInterface+".StartDiscovery", 0).Err
			// InProgress: this client already has a running discovery session.
			var dbusErr dbus.Error
			if errors.As(err, &dbusErr) && dbusErr.Name == "org.bluez.Error.InProgress" {
				err = nil
			}
		}
		s.loop.Post(func() {
			if gen != s.discoveryGen || !s.discoveryRequested {
				return
			}
			if err != nil {
				s.log.Warn("discovery failed", "stage", stage, "error", textutil.ForDisplay(err.Error()))
				s.discoveryRequested = false
				s.setAvailable(false, "Cannot start Bluetooth scanning")
				return
			}
			s.setAvailable(true, "")
		})
	}
}

func (s *Source) stopDiscovery() {
	if !s.discoveryRequested {
		return
	}
	s.discoveryRequested = false
	s.discoveryGen++
	adapter := s.discoveryAdapter
	s.discoveryAdapter = ""
	s.calls <- func() {
		ctx, cancel := s.ctx()
		defer cancel()
		// Errors (adapter gone, bluetoothd restarted) need no handling.
		_ = s.conn.Object(Service, adapter).CallWithContext(ctx, AdapterInterface+".StopDiscovery", 0).Err
	}
}

func (s *Source) probe() {
	if !s.active {
		return
	}
	now := time.Now()
	if !s.available {
		if !s.discoveryRequested && now.Sub(s.lastAttempt) >= s.timing.RetryInterval {
			s.reevaluate()
		}
		return
	}
	silent := now.Sub(s.lastSample) >= s.timing.RestartAfter
	if silent || !s.adapterDiscovering {
		// Restarting does not change availability; only a failure to restart does.
		s.log.Debug("restarting discovery", "silent", silent, "adapterDiscovering", s.adapterDiscovering)
		s.stopDiscovery()
		s.startDiscovery()
		s.lastSample = now
	}
}

// Device is a paired device as offered in the settings UI.
type Device struct {
	Address string // identity address, normalized
	Name    string // sanitised alias
}

// MaxListedDevices bounds PairedDevices.
const MaxListedDevices = 256

// PairedDevices lists bonded devices known to bluetoothd. It touches no
// source state and may be called from any goroutine.
func (s *Source) PairedDevices(ctx context.Context) ([]Device, error) {
	var objects managedObjects
	if err := s.conn.Object(Service, "/").CallWithContext(ctx, objMgrInterface+".GetManagedObjects", 0).Store(&objects); err != nil {
		return nil, err
	}
	devices := []Device{}
	for _, ifaces := range objects {
		dev, ok := ifaces[DeviceInterface]
		if !ok || !boolProp(dev, "Paired") {
			continue
		}
		addr, ok := core.NormalizeAddress(stringProp(dev, "Address"))
		if !ok {
			continue
		}
		name := stringProp(dev, "Alias")
		if name == "" {
			name = stringProp(dev, "Name")
		}
		devices = append(devices, Device{Address: addr, Name: textutil.ForDisplay(name)})
	}
	sort.Slice(devices, func(i, j int) bool {
		if devices[i].Name != devices[j].Name {
			return devices[i].Name < devices[j].Name
		}
		return devices[i].Address < devices[j].Address
	})
	if len(devices) > MaxListedDevices {
		devices = devices[:MaxListedDevices]
	}
	return devices, nil
}
