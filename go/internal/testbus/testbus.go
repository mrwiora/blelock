// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Package testbus wraps privatebus for tests.
package testbus

import (
	"errors"
	"testing"

	"github.com/godbus/dbus/v5"

	"proximitylock/internal/privatebus"
)

// Start launches a private bus for the test and returns its address. Skips
// the test when dbus-daemon is not installed.
func Start(t testing.TB) string {
	t.Helper()
	bus, err := privatebus.Start("")
	if errors.Is(err, privatebus.ErrNoDaemon) {
		t.Skip("dbus-daemon not installed; run go/tools/test.sh")
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(bus.Close)
	return bus.Address
}

// Connect opens a new connection to addr, closed at test cleanup.
func Connect(t testing.TB, addr string) *dbus.Conn {
	t.Helper()
	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}
