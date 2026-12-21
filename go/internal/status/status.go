// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Package status exports the daemon's read-only status on the session bus as
// standard D-Bus properties, so QML (org.kde.plasma.workspace.dbus
// Properties) and busctl can bind to them without polling:
//
//	service   org.kde.proximitylockd
//	path      /org/kde/proximitylockd
//	interface org.kde.proximitylockd.Status1
//	  properties (read-only): State, LockReason, Message, Available, SourceReason,
//	    DeviceName, HasEstimate, Rssi, Distance, Enabled, LockDistance, ArmDistance,
//	    LastLockError, ConfigError
//	  ReloadConfiguration()
//
// org.freedesktop.DBus.Properties.PropertiesChanged carries only the changed
// values: immediately on a state change, otherwise at most once per second.
// Nothing here changes security-relevant state.
package status

import (
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"

	"proximitylock/internal/daemon"
	"proximitylock/internal/dbusx"
	"proximitylock/internal/eventloop"
)

// D-Bus names.
const (
	BusName   = "org.kde.proximitylockd"
	Path      = dbus.ObjectPath("/org/kde/proximitylockd")
	Interface = "org.kde.proximitylockd.Status1"

	propsInterface = "org.freedesktop.DBus.Properties"
)

// propertyTypes defines the published properties and their D-Bus types.
var propertyTypes = []struct{ name, sig string }{
	{"State", "s"}, {"LockReason", "s"}, {"Message", "s"}, {"Available", "b"},
	{"SourceReason", "s"}, {"DeviceName", "s"}, {"HasEstimate", "b"}, {"Rssi", "d"},
	{"Distance", "d"}, {"Enabled", "b"}, {"LockDistance", "d"}, {"ArmDistance", "d"},
	{"LastLockError", "s"}, {"ConfigError", "s"},
}

// Properties converts a status to property values. Rssi and Distance are 0
// while HasEstimate is false.
func Properties(st daemon.Status) map[string]dbus.Variant {
	return map[string]dbus.Variant{
		"State":         dbus.MakeVariant(st.State.String()),
		"LockReason":    dbus.MakeVariant(st.Reason.String()),
		"Message":       dbus.MakeVariant(st.Message),
		"Available":     dbus.MakeVariant(st.Available),
		"SourceReason":  dbus.MakeVariant(st.SourceReason),
		"DeviceName":    dbus.MakeVariant(st.DeviceName),
		"HasEstimate":   dbus.MakeVariant(st.HasRSSI),
		"Rssi":          dbus.MakeVariant(st.RSSI),
		"Distance":      dbus.MakeVariant(st.Distance),
		"Enabled":       dbus.MakeVariant(st.Enabled),
		"LockDistance":  dbus.MakeVariant(st.LockDistance),
		"ArmDistance":   dbus.MakeVariant(st.ArmDistance),
		"LastLockError": dbus.MakeVariant(st.LastLockError),
		"ConfigError":   dbus.MakeVariant(st.ConfigError),
	}
}

// Service must be driven from the event loop (Changed).
type Service struct {
	conn        *dbus.Conn
	loop        *eventloop.Loop
	ctrl        *daemon.Controller
	reload      func()
	MinInterval time.Duration
	lastEmit    time.Time
	pending     bool
	published   map[string]dbus.Variant
}

func (s *Service) snapshot() map[string]dbus.Variant {
	var m map[string]dbus.Variant
	s.loop.Do(func() { m = Properties(s.ctrl.Status()) })
	return m
}

type statusIface struct{ s *Service }

// ReloadConfiguration re-reads proximitylockrc.
func (i statusIface) ReloadConfiguration() *dbus.Error {
	i.s.loop.Post(i.s.reload)
	return nil
}

type propsIface struct{ s *Service }

func (p propsIface) Get(msg dbus.Message, iface, name string) (dbus.Variant, *dbus.Error) {
	if err := dbusx.ExactSignature(msg, iface, name); err != nil {
		return dbus.Variant{}, err
	}
	if iface != Interface {
		return dbus.Variant{}, dbusx.Errorf(dbusx.ErrUnknownInterface, "unknown interface %q", iface)
	}
	v, ok := p.s.snapshot()[name]
	if !ok {
		return dbus.Variant{}, dbusx.Errorf(dbusx.ErrUnknownProperty, "unknown property")
	}
	return v, nil
}

func (p propsIface) GetAll(msg dbus.Message, iface string) (map[string]dbus.Variant, *dbus.Error) {
	if err := dbusx.ExactSignature(msg, iface); err != nil {
		return nil, err
	}
	if iface != Interface {
		// Spec: an interface without properties yields an empty map.
		return map[string]dbus.Variant{}, nil
	}
	return p.s.snapshot(), nil
}

func (p propsIface) Set(msg dbus.Message, iface, name string, value dbus.Variant) *dbus.Error {
	return dbusx.Errorf(dbusx.ErrPropertyReadOnly, "all properties are read-only")
}

// Export publishes the interface on conn (which owns the service name).
func Export(conn *dbus.Conn, loop *eventloop.Loop, ctrl *daemon.Controller, reload func()) (*Service, error) {
	s := &Service{conn: conn, loop: loop, ctrl: ctrl, reload: reload, MinInterval: time.Second}
	if err := conn.Export(statusIface{s}, Path, Interface); err != nil {
		return nil, err
	}
	if err := conn.Export(propsIface{s}, Path, propsInterface); err != nil {
		return nil, err
	}
	return s, nil
}

// IntrospectInterface describes Status1 for the object's Introspectable node.
func IntrospectInterface() introspect.Interface {
	props := make([]introspect.Property, 0, len(propertyTypes))
	for _, p := range propertyTypes {
		props = append(props, introspect.Property{Name: p.name, Type: p.sig, Access: "read"})
	}
	return introspect.Interface{Name: Interface, Methods: introspect.Methods(statusIface{}), Properties: props}
}

// Changed is called on the loop after the status may have changed.
func (s *Service) Changed(stateChanged bool) {
	since := time.Since(s.lastEmit)
	if stateChanged || since >= s.MinInterval {
		s.emit()
		return
	}
	if s.pending {
		return
	}
	s.pending = true
	s.loop.After(s.MinInterval-since, func() {
		s.pending = false
		s.emit()
	})
}

func (s *Service) emit() {
	s.lastEmit = time.Now()
	current := Properties(s.ctrl.Status())
	changed := map[string]dbus.Variant{}
	for k, v := range current {
		if old, ok := s.published[k]; !ok || old.Value() != v.Value() {
			changed[k] = v
		}
	}
	s.published = current
	if len(changed) > 0 {
		_ = s.conn.Emit(Path, propsInterface+".PropertiesChanged", Interface, changed, []string{})
	}
}
