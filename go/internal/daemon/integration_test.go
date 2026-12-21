// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Integration tests: the real source, locker and controller against fake
// bluetoothd / kscreenlocker / logind on private dbus-daemons. Scenarios
// mirror autotests/integration/controllerintegrationtest.cpp, plus Go-only
// negative cases (spoofed RSSI, hostile device names, logind fallback).
package daemon_test

import (
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"proximitylock/internal/bluez"
	"proximitylock/internal/config"
	"proximitylock/internal/core"
	"proximitylock/internal/daemon"
	"proximitylock/internal/eventloop"
	"proximitylock/internal/fakes"
	"proximitylock/internal/locker"
	"proximitylock/internal/testbus"
)

const (
	nearRSSI = -60 // 1 m with the test calibration
	farRSSI  = -80 // 10 m
)

type harness struct {
	t          *testing.T
	sessionBus string
	systemBus  string
	bluez      *fakes.Bluez
	ss         *fakes.ScreenSaver
	logind     *fakes.Logind
	loop       *eventloop.Loop
	ctrl       *daemon.Controller
	bluezConn  *dbus.Conn
	logindConn *dbus.Conn
	reasons    chan core.LockReason
}

func testMonitor() config.Monitor {
	return config.Monitor{
		Enabled:       true,
		DeviceAddress: fakes.DeviceAddress,
		Policy: core.PolicyConfig{LockDistance: 3, Hysteresis: 1, LockDelay: time.Second,
			SignalLossTimeout: 2 * time.Second, LockRetryInterval: time.Second, MinimumSamplesToArm: 3},
		Calibration: core.Calibration{RSSIAtOneMeter: -60, PathLossExponent: 2},
	}
}

func newHarness(t *testing.T) *harness {
	t.Setenv("XDG_SESSION_ID", "")
	h := &harness{t: t, sessionBus: testbus.Start(t), systemBus: testbus.Start(t), reasons: make(chan core.LockReason, 64)}
	var err error
	if h.bluez, err = fakes.NewBluez(testbus.Connect(t, h.systemBus)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.bluez.Close)
	if h.ss, err = fakes.NewScreenSaver(testbus.Connect(t, h.sessionBus)); err != nil {
		t.Fatal(err)
	}
	if h.logind, err = fakes.NewLogind(testbus.Connect(t, h.systemBus), h.ss); err != nil {
		t.Fatal(err)
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if os.Getenv("PROXIMITYLOCKD_TEST_LOG") == "1" {
		log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	h.loop = eventloop.New()
	go h.loop.Run()
	t.Cleanup(h.loop.Stop)

	h.ctrl = daemon.NewController(h.loop, log, 100*time.Millisecond)
	h.logindConn = testbus.Connect(t, h.systemBus)
	lk, err := locker.New(testbus.Connect(t, h.sessionBus), h.logindConn, h.loop, h.ctrl, log)
	if err != nil {
		t.Fatal(err)
	}
	lk.ConfirmationTimeout = 500 * time.Millisecond
	h.bluezConn = testbus.Connect(t, h.systemBus)
	timing := bluez.Timing{ProbeInterval: 200 * time.Millisecond, RestartAfter: 600 * time.Millisecond,
		RetryInterval: 500 * time.Millisecond, CallTimeout: 2 * time.Second}
	src, err := bluez.New(h.bluezConn, h.loop, h.ctrl, timing, log)
	if err != nil {
		t.Fatal(err)
	}
	h.loop.Do(func() {
		h.ctrl.Attach(src, lk)
		h.ctrl.OnLockRequested = func(r core.LockReason) {
			select {
			case h.reasons <- r:
			default:
			}
		}
	})
	return h
}

func (h *harness) apply(m config.Monitor) { h.loop.Do(func() { h.ctrl.ApplyConfig(m) }) }

func (h *harness) status() (s daemon.Status) {
	h.loop.Do(func() { s = h.ctrl.Status() })
	return s
}

func (h *harness) waitFor(what string, timeout time.Duration, cond func(daemon.Status) bool) {
	h.t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond(h.status()) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	h.t.Fatalf("timeout waiting for %s; status %+v", what, h.status())
}

func (h *harness) waitState(s core.State, timeout time.Duration) {
	h.t.Helper()
	h.waitFor(s.String(), timeout, func(st daemon.Status) bool { return st.State == s })
}

// stays asserts cond holds for the whole duration.
func (h *harness) stays(what string, d time.Duration, cond func(daemon.Status) bool) {
	h.t.Helper()
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if st := h.status(); !cond(st) {
			h.t.Fatalf("%s violated: %+v", what, st)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (h *harness) arm() {
	h.t.Helper()
	h.apply(testMonitor())
	h.bluez.SetAdvertising(true, nearRSSI, 4)
	h.waitState(core.Present, 5*time.Second)
}

func (h *harness) expectLockReason(want core.LockReason) {
	h.t.Helper()
	select {
	case got := <-h.reasons:
		if got != want {
			h.t.Fatalf("lock reason %v, want %v", got, want)
		}
	case <-time.After(5 * time.Second):
		h.t.Fatalf("no lock requested; status %+v", h.status())
	}
}

func TestDiscoveryUsesDedicatedConnectionAndProximityFilter(t *testing.T) {
	h := newHarness(t)
	h.arm()
	clients := h.bluez.DiscoveryClients()
	own := h.bluezConn.Names()[0]
	if len(clients) != 1 || clients[0] != own {
		t.Fatalf("discovery clients %v, want only %s", clients, own)
	}
	f := h.bluez.Filter(own)
	if f["Transport"].Value() != "le" || f["DuplicateData"].Value() != true || f["RSSI"].Value() != int16(-127) {
		t.Fatalf("filter %v", f)
	}
	if st := h.status(); st.DeviceName != "Test Watch" || !st.Available {
		t.Fatalf("%+v", st)
	}
}

func TestWaitsForPresenceAndDoesNotLockWhileAbsent(t *testing.T) {
	h := newHarness(t)
	h.apply(testMonitor())
	h.waitFor("source available", 3*time.Second, func(s daemon.Status) bool { return s.Available })
	h.stays("no lock while absent", 3*time.Second, func(s daemon.Status) bool { return s.State == core.WaitingForPresence })
	if h.ss.LockCalls() != 0 {
		t.Fatal("locked although the device was never present")
	}
	// Far away from the start: still no lock (no lock loop at login).
	h.bluez.SetAdvertising(true, farRSSI, 4)
	h.stays("no lock while far", 2*time.Second, func(s daemon.Status) bool { return s.State == core.WaitingForPresence })
}

func TestLocksWhenDeviceMovesAway(t *testing.T) {
	h := newHarness(t)
	h.arm()
	h.bluez.SetAdvertising(true, farRSSI, 4)
	h.expectLockReason(core.ReasonDeviceAway)
	h.waitState(core.Locked, 3*time.Second)
	if !h.ss.Active() || h.logind.LockCalls() != 0 {
		t.Fatalf("active %v logind %d", h.ss.Active(), h.logind.LockCalls())
	}
}

func TestUnlockWithDeviceAwayDoesNotRelockThenRearms(t *testing.T) {
	h := newHarness(t)
	h.arm()
	h.bluez.SetAdvertising(true, farRSSI, 4)
	h.waitState(core.Locked, 5*time.Second)
	calls := h.ss.LockCalls()
	h.ss.Unlock()
	h.waitState(core.WaitingForPresence, 2*time.Second)
	h.stays("no relock while away", 3*time.Second, func(s daemon.Status) bool { return s.State == core.WaitingForPresence })
	if h.ss.LockCalls() != calls {
		t.Fatal("relocked after unlock while the device is away")
	}
	h.bluez.SetAdvertising(true, nearRSSI, 4)
	h.waitState(core.Present, 5*time.Second)
}

func TestStationaryDeviceWithConstantRSSIStaysArmed(t *testing.T) {
	h := newHarness(t)
	h.apply(testMonitor())
	// BlueZ reports only changes: a constant RSSI goes silent after the first report.
	h.bluez.SetAdvertising(true, nearRSSI, 0)
	h.waitState(core.Present, 8*time.Second)
	h.stays("armed while stationary", 5*time.Second, func(s daemon.Status) bool { return s.State == core.Present })
	if h.bluez.StartDiscoveryCalls() < 3 {
		t.Fatalf("discovery not restarted: %d", h.bluez.StartDiscoveryCalls())
	}
}

func TestLocksOnSignalLoss(t *testing.T) {
	h := newHarness(t)
	h.arm()
	h.bluez.SetAdvertising(false, 0, 0)
	h.expectLockReason(core.ReasonSignalLost)
	h.waitState(core.Locked, 3*time.Second)
}

func TestLocksWhenAdapterPoweredOff(t *testing.T) {
	h := newHarness(t)
	h.arm()
	h.bluez.SetPowered(false)
	h.expectLockReason(core.ReasonBluetoothUnavailable)
	h.waitState(core.Locked, 3*time.Second)
}

func TestLocksWhenDeviceRemoved(t *testing.T) {
	h := newHarness(t)
	h.arm()
	h.bluez.RemoveDevice()
	h.expectLockReason(core.ReasonBluetoothUnavailable)
	h.waitState(core.Locked, 3*time.Second)
}

func TestUnpairedDeviceIsNeverUsed(t *testing.T) {
	h := newHarness(t)
	h.bluez.RemoveDevice()
	h.bluez.AddDevice(false)
	h.apply(testMonitor())
	h.bluez.SetAdvertising(true, nearRSSI, 4)
	h.waitFor("not paired", 3*time.Second, func(s daemon.Status) bool { return s.SourceReason == "Device is not paired" })
	h.stays("never armed", 2*time.Second, func(s daemon.Status) bool { return s.State == core.WaitingForPresence && !s.Available })
	if c := h.bluez.DiscoveryClients(); len(c) != 0 {
		t.Fatalf("discovery running for an unpaired device: %v", c)
	}
}

func TestFailedLockIsReportedAndRetried(t *testing.T) {
	h := newHarness(t)
	h.arm()
	h.ss.SetFailLock(true)
	h.logind.SetFail(true)
	h.bluez.SetAdvertising(false, 0, 0)
	h.waitFor("lock error", 5*time.Second, func(s daemon.Status) bool { return s.LastLockError != "" && s.State == core.Locking })
	before := h.ss.LockCalls()
	time.Sleep(2500 * time.Millisecond)
	if h.ss.LockCalls() < before+2 {
		t.Fatalf("lock not retried: %d → %d", before, h.ss.LockCalls())
	}
	h.ss.SetFailLock(false)
	h.logind.SetFail(false)
	h.waitState(core.Locked, 3*time.Second)
}

func TestLogindFallbackWhenScreenLockerDoesNotConfirm(t *testing.T) {
	h := newHarness(t)
	h.arm()
	h.ss.SetIgnoreLock(true)
	h.bluez.SetAdvertising(true, farRSSI, 4)
	h.waitState(core.Locked, 6*time.Second)
	if h.logind.LockCalls() == 0 {
		t.Fatal("logind fallback not used")
	}
}

func TestSpoofedActiveChangedIsIgnored(t *testing.T) {
	h := newHarness(t)
	h.arm()
	attacker := testbus.Connect(t, h.sessionBus)
	// A forged "locked" must neither disarm monitoring...
	if err := attacker.Emit("/ScreenSaver", "org.freedesktop.ScreenSaver.ActiveChanged", true); err != nil {
		t.Fatal(err)
	}
	h.stays("not fooled while present", time.Second, func(s daemon.Status) bool { return s.State == core.Present })
	// ...nor cancel a pending lock.
	h.ss.SetIgnoreLock(true)
	h.logind.SetFail(true)
	h.bluez.SetAdvertising(false, 0, 0)
	h.waitState(core.Locking, 5*time.Second)
	if err := attacker.Emit("/ScreenSaver", "org.freedesktop.ScreenSaver.ActiveChanged", true); err != nil {
		t.Fatal(err)
	}
	before := h.ss.LockCalls()
	h.stays("still locking", 2500*time.Millisecond, func(s daemon.Status) bool { return s.State == core.Locking })
	if h.ss.LockCalls() <= before {
		t.Fatal("lock requests stopped after a spoofed ActiveChanged")
	}
}

func TestSpoofedRSSIIsIgnored(t *testing.T) {
	h := newHarness(t)
	h.arm()
	h.bluez.SetAdvertising(false, 0, 0) // owner walks away with the device
	attacker := testbus.Connect(t, h.systemBus)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		// Another process keeps claiming "device near" on the device path.
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
			}
			v := int16(nearRSSI + i%3)
			_ = attacker.Emit(fakes.DevicePath, "org.freedesktop.DBus.Properties.PropertiesChanged",
				"org.bluez.Device1", map[string]dbus.Variant{"RSSI": dbus.MakeVariant(v)}, []string{})
		}
	}()
	h.expectLockReason(core.ReasonSignalLost)
	h.waitState(core.Locked, 3*time.Second)
}

func TestHostileDeviceNameIsSanitized(t *testing.T) {
	h := newHarness(t)
	h.arm()
	h.bluez.SetName("evil\nlevel=ERROR msg=\"forged\"\u202E" + strings.Repeat("x", 200))
	h.waitFor("sanitized name", 3*time.Second, func(s daemon.Status) bool {
		return strings.HasPrefix(s.DeviceName, "evil") && !strings.ContainsAny(s.DeviceName, "\n\u202E") &&
			len([]rune(s.DeviceName)) <= 65
	})
}

func TestDisablingStopsDiscovery(t *testing.T) {
	h := newHarness(t)
	h.arm()
	h.apply(config.Monitor{})
	h.waitState(core.Disabled, time.Second)
	h.waitFor("discovery stopped", 3*time.Second, func(daemon.Status) bool { return len(h.bluez.DiscoveryClients()) == 0 })
	h.bluez.SetAdvertising(false, 0, 0)
	h.stays("disabled never locks", 3*time.Second, func(s daemon.Status) bool { return s.State == core.Disabled })
	if h.ss.LockCalls() != 0 {
		t.Fatal("locked while disabled")
	}
}
