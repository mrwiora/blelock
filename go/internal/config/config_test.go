// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

package config

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const valid = `[General]
Enabled=true
DeviceAddress=aa:bb:cc:dd:ee:ff
LockDistance=4.5
Hysteresis=1
LockDelay=12
SignalLossTimeout=20

[Calibration]
RssiAtOneMeter=-58
PathLossExponent=2.2

[SomeOtherGroup]
Whatever[$e]=$HOME
`

func load(t *testing.T, text string) Result {
	t.Helper()
	g, err := Parse(text)
	if err != nil {
		return failed(err.Error())
	}
	return Validate(g)
}

func TestValidFile(t *testing.T) {
	r := load(t, valid)
	if r.Error != "" || !r.Monitor.Enabled {
		t.Fatalf("%+v", r)
	}
	m := r.Monitor
	if m.DeviceAddress != "AA:BB:CC:DD:EE:FF" || m.Policy.LockDistance != 4.5 || m.Policy.Hysteresis != 1 ||
		m.Policy.LockDelay != 12*time.Second || m.Policy.SignalLossTimeout != 20*time.Second ||
		m.Calibration.RSSIAtOneMeter != -58 || m.Calibration.PathLossExponent != 2.2 {
		t.Fatalf("%+v", m)
	}
}

func TestDefaultsAndDisabled(t *testing.T) {
	r := load(t, "[General]\nEnabled=true\nDeviceAddress=AA:BB:CC:DD:EE:FF\n")
	if !r.Monitor.Enabled || r.Monitor.Policy.LockDistance != 3 || r.Monitor.Calibration.RSSIAtOneMeter != -60 {
		t.Fatalf("defaults: %+v", r)
	}
	for _, text := range []string{"", "[General]\nEnabled=false\nDeviceAddress=garbage\nLockDistance=999\n"} {
		if r := load(t, text); r.Monitor.Enabled || r.Error != "" {
			t.Errorf("%q: %+v", text, r)
		}
	}
}

func TestHysteresisLimitedToHalfLockDistance(t *testing.T) {
	r := load(t, "[General]\nEnabled=true\nDeviceAddress=AA:BB:CC:DD:EE:FF\nLockDistance=1\nHysteresis=10\n")
	if r.Monitor.Policy.Hysteresis != 0.5 {
		t.Fatalf("%+v", r)
	}
}

// Every rejection must leave monitoring disabled with an error.
func TestRejections(t *testing.T) {
	base := "[General]\nEnabled=true\nDeviceAddress=AA:BB:CC:DD:EE:FF\n"
	cases := map[string]string{
		"garbage address":     "[General]\nEnabled=true\nDeviceAddress=<script>\n",
		"any address":         "[General]\nEnabled=true\nDeviceAddress=00:00:00:00:00:00\n",
		"missing address":     "[General]\nEnabled=true\n",
		"bad bool":            "[General]\nEnabled=maybe\n",
		"distance low":        base + "LockDistance=0.4\n",
		"distance high":       base + "LockDistance=30.1\n",
		"distance nan":        base + "LockDistance=nan\n",
		"distance inf":        base + "LockDistance=+Inf\n",
		"hysteresis low":      base + "Hysteresis=0.01\n",
		"delay low":           base + "LockDelay=1\n",
		"delay high":          base + "LockDelay=301\n",
		"delay float":         base + "LockDelay=2.5\n",
		"timeout low":         base + "SignalLossTimeout=4\n",
		"p0 high":             base + "[Calibration]\nRssiAtOneMeter=-19\n",
		"n low":               base + "[Calibration]\nPathLossExponent=1.4\n",
		"expansion flag":      base + "LockDelay[$e]=$(echo 5)\n",
		"immutable flag":      base + "LockDelay[$i]=5\n",
		"locale":              base + "DeviceAddress[de]=AA:BB:CC:DD:EE:FF\n",
		"group flag":          "[General][$i]\nEnabled=true\n",
		"nested group":        "[General][Sub]\nEnabled=true\n",
		"duplicate key":       base + "Enabled=false\n",
		"duplicate group":     base + "[General]\nLockDelay=5\n",
		"unknown key":         base + "LockDistnace=5\n",
		"malformed line":      base + "LockDelay\n",
		"hex escape":          "[General]\nEnabled=true\nDeviceAddress=AA:BB:CC:DD:EE:F\\x46\n",
		"dangling escape":     "[General]\nEnabled=true\nDeviceAddress=AA\\\n",
		"unterminated header": "[General\nEnabled=true\n",
	}
	for name, text := range cases {
		r := load(t, text)
		if r.Monitor.Enabled || r.Error == "" {
			t.Errorf("%s: accepted %+v", name, r)
		}
	}
}

// Flags and locales are rejected as such, not only because the key is unknown.
func TestEntryFlagsRejectedExplicitly(t *testing.T) {
	for _, key := range []string{"LockDelay[$e]", "LockDelay[$i]", "DeviceAddress[de]"} {
		_, err := Parse("[General]\n" + key + "=5\n")
		if err == nil || !strings.Contains(err.Error(), "flags or locales") {
			t.Errorf("%s: %v", key, err)
		}
	}
}

func TestLoadFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)

	if r := Load(path); r.Monitor.Enabled || r.Error != "" {
		t.Fatalf("missing file: %+v", r)
	}
	if err := os.WriteFile(path, []byte(valid), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := Load(path); !r.Monitor.Enabled {
		t.Fatalf("valid file: %+v", r)
	}
	big := valid + "# " + strings.Repeat("x", MaxFileSize) + "\n"
	if err := os.WriteFile(path, []byte(big), 0o600); err != nil {
		t.Fatal(err)
	}
	if r := Load(path); r.Monitor.Enabled || r.Error == "" {
		t.Fatalf("oversized file accepted: %+v", r.Error)
	}
}

func TestPath(t *testing.T) {
	t.Setenv("CONFIGURATION_DIRECTORY", "")
	t.Setenv("XDG_CONFIG_HOME", "/cfg")
	if p, _ := Path(); p != "/cfg/proximitylockd/proximitylockrc" {
		t.Error(p)
	}
	t.Setenv("XDG_CONFIG_HOME", "relative/dir") // invalid per XDG spec → fallback
	t.Setenv("HOME", "/home/u")
	if p, _ := Path(); p != "/home/u/.config/proximitylockd/proximitylockrc" {
		t.Error(p)
	}
	t.Setenv("CONFIGURATION_DIRECTORY", "/home/u/.config/proximitylockd/")
	if p, _ := Path(); p != "/home/u/.config/proximitylockd/proximitylockrc" {
		t.Error(p)
	}
	for _, bad := range []string{"relative", "/a:/b"} {
		t.Setenv("CONFIGURATION_DIRECTORY", bad)
		if p, _ := Path(); p != "/home/u/.config/proximitylockd/proximitylockrc" {
			t.Errorf("%q: %s", bad, p)
		}
	}
}

func TestWriteReadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", FileName)
	want := Settings{Enabled: true, DeviceAddress: "AA:BB:CC:DD:EE:FF", LockDistance: 4.5, Hysteresis: 0.7,
		LockDelay: 12, SignalLossTimeout: 40, RssiAtOneMeter: -58, PathLossExponent: 2.2}
	if err := WriteSettings(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := ReadSettings(path)
	if err != nil || got != want {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode())
	}
	if r := Load(path); !r.Monitor.Enabled || r.Monitor.Policy.LockDistance != 4.5 {
		t.Fatalf("written file not loadable: %+v", r)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("temporary files left: %v", entries)
	}
}

func TestWriteRejectsInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	base := DefaultSettings()
	base.DeviceAddress = "AA:BB:CC:DD:EE:FF"
	mutations := map[string]func(*Settings){
		"enabled without device": func(s *Settings) { s.Enabled, s.DeviceAddress = true, "" },
		"lowercase address":      func(s *Settings) { s.DeviceAddress = "aa:bb:cc:dd:ee:ff" },
		"garbage address":        func(s *Settings) { s.DeviceAddress = "AA:BB:CC:DD:EE:FF\nEnabled=true" },
		"distance low":           func(s *Settings) { s.LockDistance = 0.4 },
		"distance nan":           func(s *Settings) { s.LockDistance = math.NaN() },
		"hysteresis high":        func(s *Settings) { s.Hysteresis = 11 },
		"delay low":              func(s *Settings) { s.LockDelay = 1 },
		"timeout high":           func(s *Settings) { s.SignalLossTimeout = 601 },
		"p0 high":                func(s *Settings) { s.RssiAtOneMeter = -19 },
		"n inf":                  func(s *Settings) { s.PathLossExponent = math.Inf(1) },
	}
	for name, m := range mutations {
		s := base
		m(&s)
		if err := WriteSettings(path, s); err == nil {
			t.Errorf("%s written", name)
		}
		if _, err := os.Stat(path); err == nil {
			t.Fatalf("%s: file created", name)
		}
	}
}

func TestReadSettingsDisabledKeepsValues(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	_ = os.WriteFile(path, []byte("[General]\nEnabled=false\nDeviceAddress=aa:bb:cc:dd:ee:ff\nLockDelay=20\n"), 0o600)
	s, err := ReadSettings(path)
	if err != nil || s.Enabled || s.DeviceAddress != "AA:BB:CC:DD:EE:FF" || s.LockDelay != 20 {
		t.Fatalf("%+v %v", s, err)
	}
	_ = os.WriteFile(path, []byte("[General]\nLockDelay[$e]=$(id)\n"), 0o600)
	if s, err := ReadSettings(path); err == nil || s != DefaultSettings() {
		t.Fatalf("malformed file: %+v %v", s, err)
	}
}
