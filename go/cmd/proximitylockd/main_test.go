// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"proximitylock/internal/settingsapi"
	"proximitylock/internal/sim"
	"proximitylock/internal/status"
	"proximitylock/internal/testbus"
)

type e2e struct {
	t       *testing.T
	cfgPath string
	sim     *sim.Simulator
	ctl     dbus.BusObject // simulator control
	daemon  dbus.BusObject // /org/kde/proximitylockd
	signals chan *dbus.Signal
	current map[string]dbus.Variant // merged Status1 properties from signals
	stop    chan struct{}
	done    chan error
}

func newE2E(t *testing.T) *e2e {
	sessionBus, systemBus := testbus.Start(t), testbus.Start(t)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", sessionBus)
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", systemBus)
	t.Setenv("XDG_SESSION_ID", "")
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("CONFIGURATION_DIRECTORY", "")

	s, err := sim.Start(systemBus, sessionBus, sim.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	watcher := testbus.Connect(t, sessionBus)
	if err := watcher.AddMatchSignal(dbus.WithMatchObjectPath(status.Path), dbus.WithMatchInterface("org.freedesktop.DBus.Properties"),
		dbus.WithMatchMember("PropertiesChanged")); err != nil {
		t.Fatal(err)
	}
	e := &e2e{t: t, cfgPath: filepath.Join(cfgDir, "proximitylockd", "proximitylockrc"), sim: s,
		ctl:     testbus.Connect(t, systemBus).Object(sim.Name, sim.Path),
		daemon:  watcher.Object(status.BusName, status.Path),
		signals: make(chan *dbus.Signal, 512), current: map[string]dbus.Variant{}}
	watcher.Signal(e.signals)
	return e
}

func (e *e2e) start() {
	e.stop, e.done = make(chan struct{}), make(chan error, 1)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if os.Getenv("PROXIMITYLOCKD_TEST_LOG") == "1" {
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	go func() { e.done <- run(log, e.stop) }()
	e.t.Cleanup(e.shutdown)
	e.waitFor("daemon up", 3*time.Second, func(m map[string]dbus.Variant) bool { return m["State"].Value() != nil })
}

func (e *e2e) shutdown() {
	select {
	case <-e.stop:
		return
	default:
	}
	close(e.stop)
	select {
	case err := <-e.done:
		if err != nil {
			e.t.Error(err)
		}
	case <-time.After(5 * time.Second):
		e.t.Error("run did not return")
	}
}

func (e *e2e) control(method string, args ...interface{}) {
	e.t.Helper()
	if err := e.ctl.Call(sim.Interface+"."+method, 0, args...).Err; err != nil {
		e.t.Fatalf("%s: %v", method, err)
	}
}

func (e *e2e) simStatus() map[string]dbus.Variant {
	var st map[string]dbus.Variant
	if err := e.ctl.Call(sim.Interface+".Status", 0).Store(&st); err != nil {
		e.t.Fatal(err)
	}
	return st
}

func (e *e2e) getAll() map[string]dbus.Variant {
	var st map[string]dbus.Variant
	if err := e.daemon.Call("org.freedesktop.DBus.Properties.GetAll", 0, status.Interface).Store(&st); err != nil {
		e.t.Fatal(err)
	}
	return st
}

func (e *e2e) settings(method string, args ...interface{}) *dbus.Call {
	return e.daemon.Call(settingsapi.Interface+"."+method, 0, args...)
}

// waitFor merges PropertiesChanged signals (and an initial GetAll) until cond holds.
func (e *e2e) waitFor(what string, timeout time.Duration, cond func(map[string]dbus.Variant) bool) {
	e.t.Helper()
	if len(e.current) == 0 {
		var st map[string]dbus.Variant
		if e.daemon.Call("org.freedesktop.DBus.Properties.GetAll", 0, status.Interface).Store(&st) == nil {
			e.current = st
		}
	}
	if cond(e.current) {
		return
	}
	deadline := time.After(timeout)
	for {
		select {
		case s := <-e.signals:
			if len(s.Body) != 3 || s.Body[0] != status.Interface {
				continue
			}
			if changed, ok := s.Body[1].(map[string]dbus.Variant); ok {
				for k, v := range changed {
					e.current[k] = v
				}
			}
			if cond(e.current) {
				return
			}
		case <-deadline:
			e.t.Fatalf("timeout: %s; status %v", what, e.current)
		}
	}
}

func (e *e2e) waitState(state string, timeout time.Duration) {
	e.t.Helper()
	e.waitFor(state, timeout, func(m map[string]dbus.Variant) bool { return m["State"].Value() == state })
}

func (e *e2e) writeConfig(text string) {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Dir(e.cfgPath), 0o700); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(e.cfgPath, []byte(text), 0o600); err != nil {
		e.t.Fatal(err)
	}
}

func (e *e2e) waitNotification(summary string, timeout time.Duration) {
	e.t.Helper()
	for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		for _, n := range e.sim.NotificationLog() {
			if n.Summary == summary {
				return
			}
		}
	}
	e.t.Fatalf("no notification %q; got %+v", summary, e.sim.NotificationLog())
}

func (e *e2e) countNotifications(summary string) int {
	c := 0
	for _, n := range e.sim.NotificationLog() {
		if n.Summary == summary {
			c++
		}
	}
	return c
}

const simConfig = "[General]\nEnabled=true\nDeviceAddress=aa:bb:cc:dd:ee:ff\nLockDistance=3\nHysteresis=1\nLockDelay=2\nSignalLossTimeout=5\n" +
	"[Calibration]\nRssiAtOneMeter=-60\nPathLossExponent=2\n"

// End to end through run() with the simulator: configuration → status
// properties → simulated distance → estimate → lock; single instance;
// invalid configuration; notifications; clean shutdown.
func TestRunEndToEndWithSimulator(t *testing.T) {
	e := newE2E(t)
	e.writeConfig("[General]\nEnabled=false\n")
	e.start()
	e.waitState("Disabled", 3*time.Second)

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := run(log, make(chan struct{})); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("second instance: %v", err)
	}

	// Invalid configuration, reloaded through Status1.ReloadConfiguration.
	e.writeConfig("[General]\nEnabled=true\nDeviceAddress=AA:BB:CC:DD:EE:FF\nLockDelay[$e]=$(id)\n")
	if err := e.daemon.Call(status.Interface+".ReloadConfiguration", 0).Err; err != nil {
		t.Fatal(err)
	}
	e.waitFor("config error", 3*time.Second, func(m map[string]dbus.Variant) bool { return m["ConfigError"].Value() != "" })
	if e.simStatus()["DiscoveryClients"].Value() != uint32(0) {
		t.Fatal("invalid configuration used")
	}
	e.waitNotification("Proximity lock configuration error", 2*time.Second)

	// Simulated device at 1.5 m: the daemon must estimate ≈1.5 m and arm.
	e.writeConfig(simConfig)
	e.control("SetJitter", uint32(2))
	e.control("SetDistance", 1.5)
	_ = e.daemon.Call(status.Interface+".ReloadConfiguration", 0)
	e.waitState("Present", 5*time.Second)
	e.waitFor("estimate near 1.5 m", 5*time.Second, func(m map[string]dbus.Variant) bool {
		d, _ := m["Distance"].Value().(float64)
		return m["HasEstimate"].Value() == true && math.Abs(d-1.5) < 0.4
	})
	if st := e.getAll(); st["DeviceName"].Value() != "Simulated Watch" || st["LockDistance"].Value() != 3.0 || st["ArmDistance"].Value() != 2.0 {
		t.Fatalf("%v", st)
	}
	e.waitNotification("Proximity lock active", 2*time.Second)

	// Walk away: Departing → Locked with reason DeviceAway.
	e.control("Walk", 12.0, uint32(2))
	e.waitState("Departing", 6*time.Second)
	e.waitState("Locked", 8*time.Second)
	if e.simStatus()["Locked"].Value() != true || e.getAll()["LockReason"].Value() != "DeviceAway" {
		t.Fatal("not locked for DeviceAway")
	}
	e.waitNotification("Locking the session", 2*time.Second)

	// Unlock with the device away: no relock; coming back re-arms.
	e.control("Unlock")
	e.waitState("WaitingForPresence", 3*time.Second)
	e.control("SetDistance", 1.0)
	e.waitState("Present", 6*time.Second)

	// Adapter off while armed, screen locker silent: logind fallback.
	e.control("SetLockBehaviour", "ignore")
	e.control("SetPowered", false)
	e.waitState("Locked", 10*time.Second)
	if e.simStatus()["LogindLockCalls"].Value().(uint32) == 0 {
		t.Fatal("logind fallback not used")
	}
	for _, n := range e.sim.NotificationLog() {
		if n.DesktopFile != "proximitylockd" {
			t.Fatalf("notification without desktop-entry: %+v", n)
		}
	}
}

func TestStatusProperties(t *testing.T) {
	e := newE2E(t)
	e.start()
	st := e.getAll()
	for _, k := range []string{"State", "LockReason", "Message", "Available", "SourceReason", "DeviceName", "HasEstimate",
		"Rssi", "Distance", "Enabled", "LockDistance", "ArmDistance", "LastLockError", "ConfigError"} {
		if _, ok := st[k]; !ok {
			t.Errorf("missing property %s", k)
		}
	}
	var v dbus.Variant
	if err := e.daemon.Call("org.freedesktop.DBus.Properties.Get", 0, status.Interface, "State").Store(&v); err != nil || v.Value() != "Disabled" {
		t.Fatalf("Get State: %v %v", v, err)
	}
	negative := map[string]*dbus.Call{
		"unknown property":  e.daemon.Call("org.freedesktop.DBus.Properties.Get", 0, status.Interface, "Secret"),
		"unknown interface": e.daemon.Call("org.freedesktop.DBus.Properties.Get", 0, "org.example.X", "State"),
		"set read-only":     e.daemon.Call("org.freedesktop.DBus.Properties.Set", 0, status.Interface, "State", dbus.MakeVariant("Locked")),
		"wrong signature":   e.daemon.Call("org.freedesktop.DBus.Properties.Get", 0, status.Interface, int32(1)),
	}
	for name, c := range negative {
		if c.Err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	var xml string
	if err := e.daemon.Call("org.freedesktop.DBus.Introspectable.Introspect", 0).Store(&xml); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`property name="Distance" type="d" access="read"`, `name="SetSettings"`, `name="ListPairedDevices"`, `name="org.freedesktop.DBus.Properties"`} {
		if !strings.Contains(xml, want) {
			t.Errorf("introspection lacks %s", want)
		}
	}
}

func TestStatusSignalsAreThrottled(t *testing.T) {
	e := newE2E(t)
	e.writeConfig(simConfig)
	e.control("SetJitter", uint32(6)) // many RSSI changes per second
	e.control("SetDistance", 1.0)
	e.start()
	e.waitState("Present", 5*time.Second)
	for len(e.signals) > 0 {
		<-e.signals
	}
	time.Sleep(3 * time.Second)
	if n := len(e.signals); n < 2 || n > 4 {
		t.Fatalf("%d PropertiesChanged signals in 3 s", n)
	}
}

func TestSettingsInterface(t *testing.T) {
	e := newE2E(t)
	e.start()

	var got map[string]dbus.Variant
	if err := e.settings("GetSettings").Store(&got); err != nil || got["Enabled"].Value() != false || got["LockDelay"].Value() != int32(10) {
		t.Fatalf("defaults: %v %v", got, err)
	}
	var defaults map[string]dbus.Variant
	if err := e.settings("GetDefaults").Store(&defaults); err != nil || defaults["LockDistance"].Value() != 3.0 || defaults["DeviceAddress"].Value() != "" {
		t.Fatalf("defaults: %v %v", defaults, err)
	}
	var limits map[string]dbus.Variant
	if err := e.settings("GetLimits").Store(&limits); err != nil {
		t.Fatal(err)
	}
	if l, ok := limits["LockDistance"].Value().([]interface{}); !ok || l[0] != 0.5 || l[1] != 30.0 {
		t.Fatalf("limits: %v", limits)
	}
	var devices [][]interface{}
	if err := e.settings("ListPairedDevices").Store(&devices); err != nil || len(devices) != 1 ||
		devices[0][0] != "AA:BB:CC:DD:EE:FF" || devices[0][1] != "Simulated Watch" {
		t.Fatalf("devices: %v %v", devices, err)
	}
	if err := e.settings("UseCurrentSignalAsReference").Err; err == nil {
		t.Fatal("calibration without a signal accepted")
	}

	// Rejected updates leave the file untouched (it does not exist yet).
	bad := []map[string]dbus.Variant{
		{},
		{"LockDistance": dbus.MakeVariant(int32(3))},
		{"LockDelay": dbus.MakeVariant(2.0)},
		{"Enabled": dbus.MakeVariant("true")},
		{"Unknown": dbus.MakeVariant(true)},
		{"LockDistance": dbus.MakeVariant(31.0)},
		{"LockDistance": dbus.MakeVariant(math.NaN())},
		{"RssiAtOneMeter": dbus.MakeVariant(int32(-10))},
		{"DeviceAddress": dbus.MakeVariant("AA:BB:CC:DD:EE:FF\nEnabled=true")},
		{"Enabled": dbus.MakeVariant(true)}, // no device selected
	}
	tooMany := map[string]dbus.Variant{}
	for i := 0; i <= settingsapi.MaxKeys; i++ {
		tooMany[string(rune('a'+i))] = dbus.MakeVariant(true)
	}
	bad = append(bad, tooMany)
	for _, m := range bad {
		if err := e.settings("SetSettings", m).Err; err == nil {
			t.Errorf("accepted %v", m)
		}
	}
	if err := e.settings("SetSettings", int32(1)).Err; err == nil {
		t.Error("wrong signature accepted")
	}
	if _, err := os.Stat(e.cfgPath); err == nil {
		t.Fatal("file written by a rejected update")
	}

	// Valid update: written, normalized, applied.
	e.control("SetDistance", 1.0)
	ok := map[string]dbus.Variant{
		"Enabled": dbus.MakeVariant(true), "DeviceAddress": dbus.MakeVariant("aa:bb:cc:dd:ee:ff"),
		"LockDelay": dbus.MakeVariant(int32(2)), "SignalLossTimeout": dbus.MakeVariant(int32(5)),
		"RssiAtOneMeter": dbus.MakeVariant(int32(-55)), "PathLossExponent": dbus.MakeVariant(2.0),
	}
	if err := e.settings("SetSettings", ok).Err; err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(e.cfgPath)
	if !strings.Contains(string(data), "DeviceAddress=AA:BB:CC:DD:EE:FF") || !strings.Contains(string(data), "LockDelay=2") {
		t.Fatalf("file:\n%s", data)
	}
	e.waitState("Present", 6*time.Second)

	// Calibration from the current estimate (device at 1 m in the simulator → ≈ −60).
	var p0 int32
	if err := e.settings("UseCurrentSignalAsReference").Store(&p0); err != nil || p0 > -57 || p0 < -63 {
		t.Fatalf("calibration: %d %v", p0, err)
	}
	if err := e.settings("GetSettings").Store(&got); err != nil || got["RssiAtOneMeter"].Value() != p0 {
		t.Fatalf("calibration not stored: %v", got)
	}

	// Switching off over D-Bus is announced.
	if err := e.settings("SetSettings", map[string]dbus.Variant{"Enabled": dbus.MakeVariant(false)}).Err; err != nil {
		t.Fatal(err)
	}
	e.waitState("Disabled", 3*time.Second)
	e.waitNotification("Proximity lock switched off", 2*time.Second)

	// Unpaired devices are not offered.
	e.control("SetPaired", false)
	if err := e.settings("ListPairedDevices").Store(&devices); err != nil || len(devices) != 0 {
		t.Fatalf("unpaired device listed: %v %v", devices, err)
	}
}

func TestNotifications(t *testing.T) {
	e := newE2E(t)
	e.writeConfig(simConfig)
	e.control("SetName", "<b>Watch</b> & co")
	e.control("SetDistance", 1.0)
	e.start()
	e.waitState("Present", 6*time.Second)
	e.waitNotification("Proximity lock active", 2*time.Second)
	for _, n := range e.sim.NotificationLog() {
		if n.Summary == "Proximity lock active" {
			if !strings.Contains(n.Body, "&lt;b&gt;Watch&lt;/b&gt; &amp; co") || n.Urgency != 0 || !n.Transient {
				t.Fatalf("armed notification: %+v", n)
			}
		}
	}

	// Locking fails everywhere: retried, but "lock failed" is shown once.
	e.control("SetLockBehaviour", "fail-all")
	e.control("SetAdvertising", false)
	e.waitNotification("Could not lock the session", 10*time.Second)
	time.Sleep(3 * time.Second) // several retries
	if n := e.countNotifications("Could not lock the session"); n != 1 {
		t.Fatalf("lock-failed notifications: %d", n)
	}
	for _, n := range e.sim.NotificationLog() {
		if n.Summary == "Could not lock the session" && n.Urgency != 2 {
			t.Fatalf("lock failure not critical: %+v", n)
		}
	}
	e.control("SetLockBehaviour", "normal")
	e.waitState("Locked", 10*time.Second)
}
