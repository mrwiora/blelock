// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"proximitylock/internal/privatebus"
)

func TestEnvRoundTripAndTampering(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"DBUS_SESSION_BUS_ADDRESS": "unix:path=/run/a,guid=1", "DBUS_SYSTEM_BUS_ADDRESS": "unix:path=/run/b", "XDG_CONFIG_HOME": "/run/c"}
	if err := writeEnv(dir, env); err != nil {
		t.Fatal(err)
	}
	got, err := readEnv(dir)
	if err != nil || got["DBUS_SYSTEM_BUS_ADDRESS"] != "unix:path=/run/b" {
		t.Fatalf("%v %v", got, err)
	}
	if fi, _ := os.Stat(filepath.Join(dir, "env")); fi.Mode().Perm() != 0o600 {
		t.Fatalf("env file mode %v", fi.Mode())
	}
	bad := map[string]string{
		"extra key":    "DBUS_SESSION_BUS_ADDRESS='a'\nDBUS_SYSTEM_BUS_ADDRESS='b'\nXDG_CONFIG_HOME='c'\nLD_PRELOAD='x'\n",
		"unquoted":     "DBUS_SESSION_BUS_ADDRESS=a\nDBUS_SYSTEM_BUS_ADDRESS='b'\nXDG_CONFIG_HOME='c'\n",
		"quote inside": "DBUS_SESSION_BUS_ADDRESS='a'$(id)''\nDBUS_SYSTEM_BUS_ADDRESS='b'\nXDG_CONFIG_HOME='c'\n",
		"missing key":  "DBUS_SESSION_BUS_ADDRESS='a'\n",
		"oversized":    strings.Repeat("#", 5000),
	}
	for name, text := range bad {
		if err := os.WriteFile(filepath.Join(dir, "env"), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readEnv(dir); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if err := writeEnv(dir, map[string]string{"DBUS_SESSION_BUS_ADDRESS": "a'b", "DBUS_SYSTEM_BUS_ADDRESS": "b", "XDG_CONFIG_HOME": "c"}); err == nil {
		t.Error("unsafe value written")
	}
	// A symlinked env file is not followed.
	os.Remove(filepath.Join(dir, "env"))
	target := filepath.Join(t.TempDir(), "other")
	_ = os.WriteFile(target, []byte("DBUS_SESSION_BUS_ADDRESS='a'\nDBUS_SYSTEM_BUS_ADDRESS='b'\nXDG_CONFIG_HOME='c'\n"), 0o600)
	_ = os.Symlink(target, filepath.Join(dir, "env"))
	if _, err := readEnv(dir); err == nil {
		t.Error("symlinked env file accepted")
	}
}

func TestEnsurePrivateDir(t *testing.T) {
	base := t.TempDir()
	if err := ensurePrivateDir(filepath.Join(base, "ok")); err != nil {
		t.Fatal(err)
	}
	open := filepath.Join(base, "open")
	_ = os.Mkdir(open, 0o755)
	_ = os.Chmod(open, 0o755)
	if err := ensurePrivateDir(open); err == nil {
		t.Error("world-readable dir accepted")
	}
	link := filepath.Join(base, "link")
	_ = os.Symlink(filepath.Join(base, "ok"), link)
	if err := ensurePrivateDir(link); err == nil {
		t.Error("symlink accepted")
	}
}

func TestControlCallParsing(t *testing.T) {
	good := map[string][]string{"distance": {"1.5"}, "rssi": {"-70"}, "jitter": {"3"}, "walk": {"10", "20"},
		"advertise": {"off"}, "power": {"on"}, "paired": {"off"}, "remove": nil, "add": nil, "unlock": nil,
		"status": nil, "name": {"x"}, "lock-behaviour": {"fail"}}
	for cmd, args := range good {
		if _, _, err := controlCall(cmd, args); err != nil {
			t.Errorf("%s %v: %v", cmd, args, err)
		}
	}
	bad := map[string][]string{"distance": {"far"}, "rssi": {"-70000"}, "jitter": {"-1"}, "walk": {"10"},
		"advertise": {"yes"}, "remove": {"x"}, "frobnicate": nil}
	for cmd, args := range bad {
		if _, _, err := controlCall(cmd, args); err == nil {
			t.Errorf("%s %v accepted", cmd, args)
		}
	}
}

func TestServeAndControl(t *testing.T) {
	if b, err := privatebus.Start(""); err == privatebus.ErrNoDaemon {
		t.Skip("dbus-daemon not installed")
	} else if err == nil {
		b.Close()
	}
	dir := filepath.Join(t.TempDir(), "sim")
	stop := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- serve(dir, []string{"-name", "Sim\x1b[31m"}, io.Discard, stop) }()
	defer func() { close(stop); <-done }()

	for end := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if _, err := readEnv(dir); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("serve did not write env file")
		}
	}
	var out bytes.Buffer
	if err := run([]string{"-dir", dir, "distance", "2"}, &out); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"-dir", dir, "distance", "-3"}, &out); err == nil {
		t.Fatal("negative distance accepted")
	}
	out.Reset()
	if err := run([]string{"-dir", dir, "status"}, &out); err != nil {
		t.Fatal(err)
	}
	s := out.String()
	if !strings.Contains(s, "Distance               2.00") || !strings.Contains(s, "Rssi                   -66") {
		t.Fatalf("status:\n%s", s)
	}
	if strings.Contains(s, "\x1b") {
		t.Fatal("escape sequence from the device name reached the terminal")
	}
	out.Reset()
	if err := run([]string{"-dir", dir, "env"}, &out); err != nil || strings.Count(out.String(), "export ") != 3 {
		t.Fatalf("env: %v %q", err, out.String())
	}
	cfg, err := os.ReadFile(filepath.Join(dir, "config", "proximitylockd", "proximitylockrc"))
	if err != nil || !strings.Contains(string(cfg), "DeviceAddress=AA:BB:CC:DD:EE:FF") {
		t.Fatalf("sample config: %v %s", err, cfg)
	}
}
