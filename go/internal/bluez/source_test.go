// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

package bluez

import (
	"io"
	"log/slog"
	"testing"

	"github.com/godbus/dbus/v5"
)

type recorder struct{ samples []int }

func (r *recorder) OnSample(rssi int)   { r.samples = append(r.samples, rssi) }
func (r *recorder) OnAvailability(bool) {}

const (
	owner      = ":1.5"
	devicePath = dbus.ObjectPath("/org/bluez/hci0/dev_AA_BB_CC_DD_EE_FF")
)

func armedSource() (*Source, *recorder) {
	r := &recorder{}
	return &Source{ev: r, log: slog.New(slog.NewTextHandler(io.Discard, nil)), owner: owner,
		active: true, devicePath: devicePath, adapterPath: "/org/bluez/hci0", discoveryRequested: true,
		calls: make(chan func(), 16)}, r
}

func rssiSignal(sender string, path dbus.ObjectPath, iface string, value interface{}) *dbus.Signal {
	return &dbus.Signal{Sender: sender, Path: path, Name: propsInterface + ".PropertiesChanged",
		Body: []interface{}{iface, map[string]dbus.Variant{"RSSI": dbus.MakeVariant(value)}, []string{}}}
}

// The in-process sender check is a second layer behind the bus match rule
// (sender='org.bluez'); it is exercised here directly.
func TestSignalsAcceptedOnlyFromOwnerWithValidValues(t *testing.T) {
	s, r := armedSource()
	s.handleSignal(rssiSignal(owner, devicePath, DeviceInterface, int16(-60)))
	if len(r.samples) != 1 || r.samples[0] != -60 {
		t.Fatalf("valid sample not taken: %v", r.samples)
	}

	rejected := map[string]*dbus.Signal{
		"other sender":       rssiSignal(":1.9", devicePath, DeviceInterface, int16(-60)),
		"empty sender":       rssiSignal("", devicePath, DeviceInterface, int16(-60)),
		"other device":       rssiSignal(owner, "/org/bluez/hci0/dev_11_22_33_44_55_66", DeviceInterface, int16(-60)),
		"other interface":    rssiSignal(owner, devicePath, "org.bluez.Battery1", int16(-60)),
		"wrong type int32":   rssiSignal(owner, devicePath, DeviceInterface, int32(-60)),
		"wrong type string":  rssiSignal(owner, devicePath, DeviceInterface, "-60"),
		"invalidated":        rssiSignal(owner, devicePath, DeviceInterface, int16(0)),
		"below range":        rssiSignal(owner, devicePath, DeviceInterface, int16(-128)),
		"above range":        rssiSignal(owner, devicePath, DeviceInterface, int16(21)),
		"bluezqt invalid":    rssiSignal(owner, devicePath, DeviceInterface, int16(-32768)),
		"truncated body":     {Sender: owner, Path: devicePath, Name: propsInterface + ".PropertiesChanged", Body: []interface{}{DeviceInterface}},
		"malformed body map": {Sender: owner, Path: devicePath, Name: propsInterface + ".PropertiesChanged", Body: []interface{}{DeviceInterface, "x", []string{}}},
	}
	for name, sig := range rejected {
		s.handleSignal(sig)
		if len(r.samples) != 1 {
			t.Fatalf("%s: accepted, samples %v", name, r.samples)
		}
	}

	// Not discovering (e.g. between Stop and Start): no samples either.
	s.discoveryRequested = false
	s.handleSignal(rssiSignal(owner, devicePath, DeviceInterface, int16(-61)))
	if len(r.samples) != 1 {
		t.Fatal("sample accepted without a discovery session")
	}
}

func TestOwnerChangeOnlyFromBusDaemon(t *testing.T) {
	s, _ := armedSource()
	s.active = false // no reevaluation goroutines in this unit test
	forged := &dbus.Signal{Sender: ":1.9", Name: busName + ".NameOwnerChanged", Body: []interface{}{Service, owner, ":1.9"}}
	s.handleSignal(forged)
	if s.owner != owner {
		t.Fatalf("owner taken from a forged NameOwnerChanged: %q", s.owner)
	}
	real := &dbus.Signal{Sender: busName, Name: busName + ".NameOwnerChanged", Body: []interface{}{Service, owner, ":1.7"}}
	s.handleSignal(real)
	if s.owner != ":1.7" || s.devicePath != "" || s.discoveryRequested || len(s.calls) != 1 {
		t.Fatalf("owner change not applied or old state kept: %q %q", s.owner, s.devicePath)
	}
}
