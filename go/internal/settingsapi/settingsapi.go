// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Package settingsapi lets the KDE UI read and change the configuration
// through the daemon, which validates every value and is the only writer of
// proximitylockrc:
//
//	service   org.kde.proximitylockd
//	path      /org/kde/proximitylockd
//	interface org.kde.proximitylockd.Settings1
//	  GetSettings() → a{sv}
//	  GetDefaults() → a{sv}
//	  GetLimits() → a{s(dd)}
//	  SetSettings(a{sv})              partial update, validated, atomic write
//	  ListPairedDevices() → a(ss)     (address, sanitised name)
//	  UseCurrentSignalAsReference() → i   new RSSI@1m from the current estimate
//
// Same-user processes can already edit the file; this interface does not widen
// that boundary. Switching monitoring off is always announced by a
// notification (see internal/notify), so it cannot happen silently.
package settingsapi

import (
	"context"
	"math"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"

	"proximitylock/internal/bluez"
	"proximitylock/internal/config"
	"proximitylock/internal/core"
	"proximitylock/internal/daemon"
	"proximitylock/internal/dbusx"
	"proximitylock/internal/eventloop"
)

// D-Bus names.
const (
	Path      = dbus.ObjectPath("/org/kde/proximitylockd")
	Interface = "org.kde.proximitylockd.Settings1"
	ErrFailed = "org.kde.proximitylockd.Error.Failed"
)

// MaxKeys bounds a SetSettings call.
const MaxKeys = 16

// DeviceLister lists paired devices (bluez.Source).
type DeviceLister interface {
	PairedDevices(ctx context.Context) ([]bluez.Device, error)
}

// Service implements Settings1.
type Service struct {
	loop    *eventloop.Loop
	path    string
	ctrl    *daemon.Controller
	devices DeviceLister
	reload  func(trigger string) // on the loop
}

// Export publishes Settings1 on conn.
func Export(conn *dbus.Conn, loop *eventloop.Loop, cfgPath string, ctrl *daemon.Controller, devices DeviceLister, reload func(string)) error {
	return conn.Export(iface{&Service{loop: loop, path: cfgPath, ctrl: ctrl, devices: devices, reload: reload}}, Path, Interface)
}

// IntrospectInterface describes Settings1.
func IntrospectInterface() introspect.Interface {
	return introspect.Interface{Name: Interface, Methods: introspect.Methods(iface{})}
}

type iface struct{ s *Service }

func toMap(s config.Settings) map[string]dbus.Variant {
	return map[string]dbus.Variant{
		"Enabled":           dbus.MakeVariant(s.Enabled),
		"DeviceAddress":     dbus.MakeVariant(s.DeviceAddress),
		"LockDistance":      dbus.MakeVariant(s.LockDistance),
		"Hysteresis":        dbus.MakeVariant(s.Hysteresis),
		"LockDelay":         dbus.MakeVariant(int32(s.LockDelay)),
		"SignalLossTimeout": dbus.MakeVariant(int32(s.SignalLossTimeout)),
		"RssiAtOneMeter":    dbus.MakeVariant(int32(s.RssiAtOneMeter)),
		"PathLossExponent":  dbus.MakeVariant(s.PathLossExponent),
	}
}

// GetSettings returns the file's values (defaults if missing or malformed;
// the error is visible as Status1.ConfigError).
func (i iface) GetSettings() (map[string]dbus.Variant, *dbus.Error) {
	var s config.Settings
	i.s.loop.Do(func() { s, _ = config.ReadSettings(i.s.path) })
	return toMap(s), nil
}

// GetDefaults returns the schema defaults (for the UI's Defaults button).
func (i iface) GetDefaults() (map[string]dbus.Variant, *dbus.Error) {
	return toMap(config.DefaultSettings()), nil
}

type limit struct{ Min, Max float64 }

// GetLimits returns the allowed range of every numeric setting.
func (i iface) GetLimits() (map[string]dbus.Variant, *dbus.Error) {
	m := map[string]dbus.Variant{}
	for name, l := range config.Limits {
		m[name] = dbus.MakeVariant(limit{l.Min, l.Max})
	}
	return m, nil
}

// apply sets one key with its exact D-Bus type; anything else is rejected.
func apply(s *config.Settings, key string, v dbus.Variant) *dbus.Error {
	bad := func() *dbus.Error {
		return dbusx.Errorf(dbusx.ErrInvalidArgs, "%s: wrong type %s", key, v.Signature().String())
	}
	switch key {
	case "Enabled":
		b, ok := v.Value().(bool)
		if !ok {
			return bad()
		}
		s.Enabled = b
	case "DeviceAddress":
		str, ok := v.Value().(string)
		if !ok {
			return bad()
		}
		if str == "" {
			s.DeviceAddress = ""
			return nil
		}
		addr, valid := core.NormalizeAddress(str)
		if !valid {
			return dbusx.Errorf(dbusx.ErrInvalidArgs, "DeviceAddress must be AA:BB:CC:DD:EE:FF")
		}
		s.DeviceAddress = addr
	case "LockDistance", "Hysteresis", "PathLossExponent":
		f, ok := v.Value().(float64)
		if !ok {
			return bad()
		}
		switch key {
		case "LockDistance":
			s.LockDistance = f
		case "Hysteresis":
			s.Hysteresis = f
		default:
			s.PathLossExponent = f
		}
	case "LockDelay", "SignalLossTimeout", "RssiAtOneMeter":
		n, ok := v.Value().(int32)
		if !ok {
			return bad()
		}
		switch key {
		case "LockDelay":
			s.LockDelay = int(n)
		case "SignalLossTimeout":
			s.SignalLossTimeout = int(n)
		default:
			s.RssiAtOneMeter = int(n)
		}
	default:
		return dbusx.Errorf(dbusx.ErrInvalidArgs, "unknown setting %q", key)
	}
	return nil
}

// SetSettings merges the given keys into the current settings, validates the
// result and writes it atomically. Nothing is written on any error.
func (i iface) SetSettings(msg dbus.Message, values map[string]dbus.Variant) *dbus.Error {
	if err := dbusx.ExactSignature(msg, values); err != nil {
		return err
	}
	if len(values) == 0 || len(values) > MaxKeys {
		return dbusx.Errorf(dbusx.ErrInvalidArgs, "1..%d settings per call", MaxKeys)
	}
	var result *dbus.Error
	i.s.loop.Do(func() {
		s, _ := config.ReadSettings(i.s.path)
		for key, v := range values {
			if err := apply(&s, key, v); err != nil {
				result = err
				return
			}
		}
		if err := s.Check(); err != nil {
			result = dbusx.Errorf(dbusx.ErrInvalidArgs, "%v", err)
			return
		}
		if err := config.WriteSettings(i.s.path, s); err != nil {
			result = dbusx.Errorf(ErrFailed, "cannot write the configuration")
			return
		}
		i.s.reload("D-Bus settings")
	})
	return result
}

type device struct{ Address, Name string }

// ListPairedDevices returns (address, name) of every bonded device.
func (i iface) ListPairedDevices() ([]device, *dbus.Error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	list, err := i.s.devices.PairedDevices(ctx)
	if err != nil {
		return nil, dbusx.Errorf(ErrFailed, "Bluetooth service not available")
	}
	out := make([]device, len(list))
	for n, d := range list {
		out[n] = device{d.Address, d.Name}
	}
	return out, nil
}

// UseCurrentSignalAsReference stores the current filtered RSSI as RSSI@1m.
// The user holds the device one metre from the computer.
func (i iface) UseCurrentSignalAsReference() (int32, *dbus.Error) {
	var p0 int32
	var result *dbus.Error
	i.s.loop.Do(func() {
		st := i.s.ctrl.Status()
		if !st.HasRSSI || !st.Available {
			result = dbusx.Errorf(ErrFailed, "no current signal from the device")
			return
		}
		s, _ := config.ReadSettings(i.s.path)
		s.RssiAtOneMeter = int(math.Round(st.RSSI))
		if err := s.Check(); err != nil {
			result = dbusx.Errorf(ErrFailed, "measured signal outside the calibration range: %v", err)
			return
		}
		if err := config.WriteSettings(i.s.path, s); err != nil {
			result = dbusx.Errorf(ErrFailed, "cannot write the configuration")
			return
		}
		p0 = int32(s.RssiAtOneMeter)
		i.s.reload("calibration")
	})
	return p0, result
}
