// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Package fakes provides test doubles for bluetoothd, kscreenlocker and
// logind. Only for private test buses (internal/testbus).
//
// BlueZ behaviour reproduced (bluez src/adapter.c, src/device.c):
//   - RSSI PropertiesChanged only when the value changes, and only while some
//     client runs discovery; with an RSSI/pathloss filter every change is
//     reported, otherwise only changes of at least 8 dB;
//   - when the last discovery client stops, RSSI is invalidated (0);
//   - discovery sessions and filters are tracked per D-Bus sender;
//   - a second StartDiscovery of the same sender fails with InProgress.
package fakes

import (
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// Paths and the device address used by the fake.
const (
	AdapterPath   = dbus.ObjectPath("/org/bluez/hci0")
	DevicePath    = dbus.ObjectPath("/org/bluez/hci0/dev_AA_BB_CC_DD_EE_FF")
	DeviceAddress = "AA:BB:CC:DD:EE:FF"
)

type props = map[string]dbus.Variant
type managed = map[dbus.ObjectPath]map[string]props

// Bluez is a fake bluetoothd.
type Bluez struct {
	mu          sync.Mutex
	conn        *dbus.Conn
	powered     bool
	discovering bool
	device      bool
	paired      bool
	name        string
	rssi        int16 // current property value, 0 = invalid
	clients     map[string]bool
	filters     map[string]props
	startCalls  int
	advertise   bool
	advRSSI     int16
	advJitter   int
	advIndex    int
	stop        chan struct{}
}

// NewBluez claims org.bluez on conn and starts advertising simulation.
func NewBluez(conn *dbus.Conn) (*Bluez, error) {
	b := &Bluez{conn: conn, powered: true, device: true, paired: true, name: "Test Watch",
		clients: map[string]bool{}, filters: map[string]props{}, stop: make(chan struct{})}
	if err := conn.Export(objectManager{b}, "/", "org.freedesktop.DBus.ObjectManager"); err != nil {
		return nil, err
	}
	if err := conn.Export(adapter{b}, AdapterPath, "org.bluez.Adapter1"); err != nil {
		return nil, err
	}
	if _, err := conn.RequestName("org.bluez", dbus.NameFlagDoNotQueue); err != nil {
		return nil, err
	}
	go b.advertiseLoop()
	return b, nil
}

// Close stops the advertising simulation.
func (b *Bluez) Close() { close(b.stop) }

func (b *Bluez) deviceProps() map[string]props {
	p := props{
		"Address":     dbus.MakeVariant(DeviceAddress),
		"AddressType": dbus.MakeVariant("public"),
		"Name":        dbus.MakeVariant(b.name),
		"Alias":       dbus.MakeVariant(b.name),
		"Paired":      dbus.MakeVariant(b.paired),
		"Bonded":      dbus.MakeVariant(b.paired),
		"Trusted":     dbus.MakeVariant(false),
		"Blocked":     dbus.MakeVariant(false),
		"Connected":   dbus.MakeVariant(false),
		"Adapter":     dbus.MakeVariant(AdapterPath),
	}
	if b.rssi != 0 {
		p["RSSI"] = dbus.MakeVariant(b.rssi)
	}
	return map[string]props{"org.bluez.Device1": p}
}

type objectManager struct{ b *Bluez }

func (o objectManager) GetManagedObjects() (managed, *dbus.Error) {
	b := o.b
	b.mu.Lock()
	defer b.mu.Unlock()
	m := managed{
		"/org/bluez": {"org.bluez.AgentManager1": {}},
		AdapterPath: {"org.bluez.Adapter1": props{
			"Address":     dbus.MakeVariant("00:11:22:33:44:55"),
			"Powered":     dbus.MakeVariant(b.powered),
			"Discovering": dbus.MakeVariant(b.discovering),
		}},
	}
	if b.device {
		m[DevicePath] = b.deviceProps()
	}
	return m, nil
}

type adapter struct{ b *Bluez }

func bluezError(name, msg string) *dbus.Error {
	return dbus.NewError("org.bluez.Error."+name, []interface{}{msg})
}

func (a adapter) SetDiscoveryFilter(sender dbus.Sender, filter props) *dbus.Error {
	for key, v := range filter {
		switch key {
		case "RSSI":
			if _, ok := v.Value().(int16); !ok {
				return bluezError("InvalidArguments", "RSSI must be int16")
			}
		case "Transport":
			if s, ok := v.Value().(string); !ok || (s != "le" && s != "bredr" && s != "auto") {
				return bluezError("InvalidArguments", "Transport")
			}
		case "DuplicateData":
			if _, ok := v.Value().(bool); !ok {
				return bluezError("InvalidArguments", "DuplicateData")
			}
		default:
			return bluezError("InvalidArguments", "unsupported key")
		}
	}
	a.b.mu.Lock()
	a.b.filters[string(sender)] = filter
	a.b.mu.Unlock()
	return nil
}

func (a adapter) StartDiscovery(sender dbus.Sender) *dbus.Error {
	b := a.b
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.powered {
		return bluezError("NotReady", "Resource Not Ready")
	}
	if b.clients[string(sender)] {
		return bluezError("InProgress", "Operation already in progress")
	}
	b.clients[string(sender)] = true
	b.startCalls++
	b.setDiscoveringLocked(true)
	return nil
}

func (a adapter) StopDiscovery(sender dbus.Sender) *dbus.Error {
	b := a.b
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.clients[string(sender)] {
		return bluezError("Failed", "No discovery started")
	}
	delete(b.clients, string(sender))
	delete(b.filters, string(sender))
	if len(b.clients) == 0 {
		b.setDiscoveringLocked(false)
		b.setRSSILocked(0)
	}
	return nil
}

func (b *Bluez) emitProps(path dbus.ObjectPath, iface string, changed props) {
	_ = b.conn.Emit(path, "org.freedesktop.DBus.Properties.PropertiesChanged", iface, changed, []string{})
}

func (b *Bluez) setDiscoveringLocked(on bool) {
	if b.discovering != on {
		b.discovering = on
		b.emitProps(AdapterPath, "org.bluez.Adapter1", props{"Discovering": dbus.MakeVariant(on)})
	}
}

func (b *Bluez) setRSSILocked(v int16) {
	if !b.device || v == b.rssi {
		return
	}
	if v != 0 && b.rssi != 0 && !b.proximityFilterLocked() {
		d := int(v) - int(b.rssi)
		if d < 8 && d > -8 {
			return
		}
	}
	b.rssi = v
	b.emitProps(DevicePath, "org.bluez.Device1", props{"RSSI": dbus.MakeVariant(v)})
}

func (b *Bluez) proximityFilterLocked() bool {
	for _, f := range b.filters {
		if _, ok := f["RSSI"]; ok {
			return true
		}
	}
	return false
}

func (b *Bluez) advertiseLoop() {
	pattern := []int{0, 1, -1, 2, -2, 1, -1, 0}
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-b.stop:
			return
		case <-t.C:
		}
		b.mu.Lock()
		if b.advertise && b.powered && b.device && len(b.clients) > 0 {
			offset := pattern[b.advIndex%len(pattern)] * b.advJitter / 2
			b.advIndex++
			b.setRSSILocked(b.advRSSI + int16(offset))
		}
		b.mu.Unlock()
	}
}

// SetAdvertising starts/stops the device's advertisements at rssi ± jitter dB.
func (b *Bluez) SetAdvertising(on bool, rssi int16, jitter int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.advertise, b.advRSSI, b.advJitter = on, rssi, jitter
}

// SetPowered switches the adapter; powering off ends all discovery sessions.
func (b *Bluez) SetPowered(on bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.powered = on
	if !on {
		b.clients = map[string]bool{}
		b.filters = map[string]props{}
		b.setDiscoveringLocked(false)
		b.setRSSILocked(0)
	}
	b.emitProps(AdapterPath, "org.bluez.Adapter1", props{"Powered": dbus.MakeVariant(on)})
}

// RemoveDevice simulates unpairing/removal.
func (b *Bluez) RemoveDevice() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.device, b.rssi = false, 0
	_ = b.conn.Emit("/", "org.freedesktop.DBus.ObjectManager.InterfacesRemoved", DevicePath, []string{"org.bluez.Device1"})
}

// AddDevice (re-)adds the device.
func (b *Bluez) AddDevice(paired bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.device, b.paired, b.rssi = true, paired, 0
	_ = b.conn.Emit("/", "org.freedesktop.DBus.ObjectManager.InterfacesAdded", DevicePath, b.deviceProps())
}

// SetName changes the device alias (remote controlled in reality).
func (b *Bluez) SetName(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.name = name
	b.emitProps(DevicePath, "org.bluez.Device1", props{"Alias": dbus.MakeVariant(name)})
}

// DiscoveryClients returns the unique names with a running discovery session.
func (b *Bluez) DiscoveryClients() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for c := range b.clients {
		out = append(out, c)
	}
	return out
}

// Filter returns the discovery filter set by sender.
func (b *Bluez) Filter(sender string) map[string]dbus.Variant {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.filters[sender]
}

// StartDiscoveryCalls counts successful StartDiscovery calls.
func (b *Bluez) StartDiscoveryCalls() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.startCalls
}
