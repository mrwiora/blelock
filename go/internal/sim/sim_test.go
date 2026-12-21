// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

package sim

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"

	"proximitylock/internal/core"
	"proximitylock/internal/testbus"
)

func start(t *testing.T) (*Simulator, *dbus.Conn) {
	t.Helper()
	system, session := testbus.Start(t), testbus.Start(t)
	s, err := Start(system, session, DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, testbus.Connect(t, system)
}

func call(conn *dbus.Conn, method string, args ...interface{}) error {
	return conn.Object(Name, Path).Call(Interface+"."+method, 0, args...).Err
}

func TestDistanceBecomesModelRSSI(t *testing.T) {
	s, conn := start(t)
	if err := call(conn, "SetDistance", 2.0); err != nil {
		t.Fatal(err)
	}
	// −60 − 10·2·log10(2) = −66.02 → −66
	if st := s.bluez.State(); !st.Advertising || st.AdvertisedRSSI != -66 {
		t.Fatalf("%+v", st)
	}
	if err := call(conn, "SetRssi", int16(-80)); err != nil {
		t.Fatal(err)
	}
	var st map[string]dbus.Variant
	if err := conn.Object(Name, Path).Call(Interface+".Status", 0).Store(&st); err != nil {
		t.Fatal(err)
	}
	if d := st["Distance"].Value().(float64); math.Abs(d-10) > 1e-9 {
		t.Fatalf("distance for -80 dBm: %v", d)
	}
	for _, k := range []string{"Address", "Rssi", "Advertising", "Powered", "Paired", "Locked", "LockBehaviour", "DiscoveryClients"} {
		if _, ok := st[k]; !ok {
			t.Errorf("status lacks %s", k)
		}
	}
}

func TestWalk(t *testing.T) {
	s, conn := start(t)
	if err := call(conn, "SetDistance", 1.0); err != nil {
		t.Fatal(err)
	}
	if err := call(conn, "Walk", 10.0, uint32(1)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if r := s.bluez.State().AdvertisedRSSI; r >= -60 || r <= -80 {
		t.Fatalf("not walking: %d", r)
	}
	time.Sleep(1200 * time.Millisecond)
	if r := s.bluez.State().AdvertisedRSSI; r != -80 {
		t.Fatalf("walk did not end at 10 m: %d", r)
	}
	// A new command cancels a running walk.
	_ = call(conn, "Walk", 1.0, uint32(5))
	_ = call(conn, "SetDistance", 50.0)
	time.Sleep(500 * time.Millisecond)
	if r := s.bluez.State().AdvertisedRSSI; r != s.rssiFor(50) {
		t.Fatalf("walk not cancelled: %d", r)
	}
}

func TestInvalidInputRejected(t *testing.T) {
	_, conn := start(t)
	cases := []struct {
		method string
		args   []interface{}
	}{
		{"SetDistance", []interface{}{math.NaN()}},
		{"SetDistance", []interface{}{math.Inf(1)}},
		{"SetDistance", []interface{}{0.0}},
		{"SetDistance", []interface{}{-1.0}},
		{"SetDistance", []interface{}{core.MaximumDistance + 1}},
		{"SetDistance", []interface{}{"1"}},
		{"SetRssi", []interface{}{int16(0)}},
		{"SetRssi", []interface{}{int16(-128)}},
		{"SetRssi", []interface{}{int16(21)}},
		{"SetRssi", []interface{}{int32(-60)}},
		{"SetRssi", []interface{}{int32(65476)}}, // would wrap to −60 without the signature check
		{"SetJitter", []interface{}{uint32(MaxJitter + 1)}},
		{"SetJitter", []interface{}{int32(3)}},
		{"Walk", []interface{}{5.0, 5.0}},
		{"SetAdvertising", []interface{}{uint32(1)}},
		{"Walk", []interface{}{5.0, uint32(0)}},
		{"Walk", []interface{}{5.0, uint32(MaxWalkSeconds + 1)}},
		{"Walk", []interface{}{math.NaN(), uint32(5)}},
		{"SetName", []interface{}{""}},
		{"SetName", []interface{}{strings.Repeat("x", MaxNameBytes+1)}},
		{"SetName", []interface{}{"\xff\xfe"}},
		{"SetLockBehaviour", []interface{}{"sometimes"}},
	}
	for _, c := range cases {
		if err := call(conn, c.method, c.args...); err == nil {
			t.Errorf("%s%v accepted", c.method, c.args)
		}
	}
	// Hostile but valid names are allowed on purpose (they test sanitising).
	if err := call(conn, "SetName", "evil\n\x1b[2J"); err != nil {
		t.Error(err)
	}
}

func TestStartRejectsBadOptions(t *testing.T) {
	system, session := testbus.Start(t), testbus.Start(t)
	mutate := []func(*Options){
		func(o *Options) { o.DeviceAddress = "nope" },
		func(o *Options) { o.DeviceAddress = "00:00:00:00:00:00" },
		func(o *Options) { o.DeviceName = "" },
		func(o *Options) { o.Calibration.PathLossExponent = 0 },
		func(o *Options) { o.Jitter = MaxJitter + 1 },
	}
	for i, m := range mutate {
		o := DefaultOptions()
		m(&o)
		if s, err := Start(system, session, o); err == nil {
			s.Close()
			t.Errorf("case %d accepted", i)
		}
	}
}

func TestLockBehaviour(t *testing.T) {
	s, conn := start(t)
	session := s.conns[1]
	if err := call(conn, "SetLockBehaviour", "fail"); err != nil {
		t.Fatal(err)
	}
	if err := session.Object("org.freedesktop.ScreenSaver", "/ScreenSaver").Call("org.freedesktop.ScreenSaver.Lock", 0).Err; err == nil {
		t.Fatal("lock should fail")
	}
	_ = call(conn, "SetLockBehaviour", "normal")
	if err := session.Object("org.freedesktop.ScreenSaver", "/ScreenSaver").Call("org.freedesktop.ScreenSaver.Lock", 0).Err; err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if !s.ss.Active() {
		t.Fatal("not locked")
	}
	_ = call(conn, "Unlock")
	if s.ss.Active() {
		t.Fatal("not unlocked")
	}
}
