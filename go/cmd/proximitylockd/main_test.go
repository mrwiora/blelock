// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"proximitylock/internal/fakes"
	"proximitylock/internal/testbus"
)

// End to end through run(): configuration file → KConfig change notification
// → arm → lock; single instance; invalid configuration; clean shutdown.
func TestRunEndToEnd(t *testing.T) {
	sessionBus, systemBus := testbus.Start(t), testbus.Start(t)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", sessionBus)
	t.Setenv("DBUS_SYSTEM_BUS_ADDRESS", systemBus)
	t.Setenv("XDG_SESSION_ID", "")
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	cfgPath := filepath.Join(cfgDir, "proximitylockrc")

	bz, err := fakes.NewBluez(testbus.Connect(t, systemBus))
	if err != nil {
		t.Fatal(err)
	}
	defer bz.Close()
	ss, err := fakes.NewScreenSaver(testbus.Connect(t, sessionBus))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fakes.NewLogind(testbus.Connect(t, systemBus), ss); err != nil {
		t.Fatal(err)
	}
	notifier := testbus.Connect(t, sessionBus)
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(cfgPath, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		// What KConfig sends when the KCM saves with the Notify flag.
		if err := notifier.Emit("/kconfig/proximitylockrc", "org.kde.kconfig.notify.ConfigChanged",
			map[string][][]byte{"General": {[]byte("Enabled")}}); err != nil {
			t.Fatal(err)
		}
	}
	waitFor := func(what string, timeout time.Duration, cond func() bool) {
		t.Helper()
		for end := time.Now().Add(timeout); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if cond() {
				return
			}
		}
		t.Fatalf("timeout: %s", what)
	}

	write("[General]\nEnabled=false\n")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- run(log, stop) }()

	bz.SetAdvertising(true, -60, 4)
	time.Sleep(time.Second)
	if len(bz.DiscoveryClients()) != 0 {
		t.Fatal("discovery while disabled")
	}

	// A second instance must refuse to start.
	if err := run(log, make(chan struct{})); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Fatalf("second instance: %v", err)
	}

	// Invalid configuration: stays disabled.
	write("[General]\nEnabled=true\nDeviceAddress=AA:BB:CC:DD:EE:FF\nLockDelay[$e]=$(id)\n")
	time.Sleep(time.Second)
	if len(bz.DiscoveryClients()) != 0 {
		t.Fatal("invalid configuration was used")
	}

	write("[General]\nEnabled=true\nDeviceAddress=aa:bb:cc:dd:ee:ff\nLockDistance=3\nHysteresis=1\nLockDelay=2\nSignalLossTimeout=5\n" +
		"[Calibration]\nRssiAtOneMeter=-60\nPathLossExponent=2\n")
	waitFor("discovery started", 3*time.Second, func() bool { return len(bz.DiscoveryClients()) == 1 })
	time.Sleep(1500 * time.Millisecond) // let it arm on near samples
	if ss.LockCalls() != 0 {
		t.Fatal("locked while the device is near")
	}
	bz.SetAdvertising(true, -80, 4)
	waitFor("session locked", 8*time.Second, ss.Active)

	close(stop)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not return")
	}
	waitFor("discovery stopped on exit", 3*time.Second, func() bool { return len(bz.DiscoveryClients()) == 0 })
}
