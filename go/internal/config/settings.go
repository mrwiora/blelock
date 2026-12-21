// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

package config

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"proximitylock/internal/core"
)

// Limit is an inclusive range.
type Limit struct{ Min, Max float64 }

// Limits are the single source of truth for value ranges (reader, writer,
// D-Bus settings interface and UI).
var Limits = map[string]Limit{
	"LockDistance":      {0.5, 30},
	"Hysteresis":        {0.1, 10},
	"LockDelay":         {2, 300},
	"SignalLossTimeout": {5, 600},
	"RssiAtOneMeter":    {-100, -20},
	"PathLossExponent":  {1.5, 5},
}

// Settings are the user-facing values of proximitylockrc.
type Settings struct {
	Enabled           bool
	DeviceAddress     string // "" or normalized "AA:BB:CC:DD:EE:FF"
	LockDistance      float64
	Hysteresis        float64
	LockDelay         int // seconds
	SignalLossTimeout int // seconds
	RssiAtOneMeter    int
	PathLossExponent  float64
}

// DefaultSettings match the schema defaults.
func DefaultSettings() Settings {
	return Settings{LockDistance: 3, Hysteresis: 1, LockDelay: 10, SignalLossTimeout: 30, RssiAtOneMeter: -60, PathLossExponent: 2.5}
}

var errEnabled = errors.New("invalid value for Enabled")

func inLimit(name string, v float64) bool {
	l := Limits[name]
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= l.Min && v <= l.Max
}

// FromGroups reads settings from a parsed file, using defaults for missing
// keys. The returned error names the first invalid group of values.
func FromGroups(groups Groups) (Settings, error) {
	s := DefaultSettings()
	get := func(group, key string) (string, bool) {
		v, ok := groups[group][key]
		return v, ok
	}
	var err error
	if s.Enabled, err = boolValue(get("General", "Enabled")); err != nil {
		return DefaultSettings(), errEnabled
	}
	if raw, ok := get("General", "DeviceAddress"); ok && raw != "" {
		addr, valid := core.NormalizeAddress(raw)
		if !valid {
			return s, errors.New("No valid Bluetooth device address configured")
		}
		s.DeviceAddress = addr
	}
	var e1, e2 error
	s.LockDistance, e1 = floatValue(get("General", "LockDistance"))(3.0, Limits["LockDistance"].Min, Limits["LockDistance"].Max)
	s.Hysteresis, e2 = floatValue(get("General", "Hysteresis"))(1.0, Limits["Hysteresis"].Min, Limits["Hysteresis"].Max)
	if e1 != nil || e2 != nil {
		return s, errors.New("Lock distance or hysteresis out of range")
	}
	s.LockDelay, e1 = intValue(get("General", "LockDelay"))(10, int(Limits["LockDelay"].Min), int(Limits["LockDelay"].Max))
	s.SignalLossTimeout, e2 = intValue(get("General", "SignalLossTimeout"))(30, int(Limits["SignalLossTimeout"].Min), int(Limits["SignalLossTimeout"].Max))
	if e1 != nil || e2 != nil {
		return s, errors.New("Lock delay or signal loss timeout out of range")
	}
	s.RssiAtOneMeter, e1 = intValue(get("Calibration", "RssiAtOneMeter"))(-60, int(Limits["RssiAtOneMeter"].Min), int(Limits["RssiAtOneMeter"].Max))
	s.PathLossExponent, e2 = floatValue(get("Calibration", "PathLossExponent"))(2.5, Limits["PathLossExponent"].Min, Limits["PathLossExponent"].Max)
	if e1 != nil || e2 != nil {
		return s, errors.New("Calibration values out of range")
	}
	return s, nil
}

// Check validates every value, whether enabled or not.
func (s Settings) Check() error {
	if s.DeviceAddress != "" {
		if addr, ok := core.NormalizeAddress(s.DeviceAddress); !ok || addr != s.DeviceAddress {
			return errors.New("DeviceAddress must be AA:BB:CC:DD:EE:FF")
		}
	} else if s.Enabled {
		return errors.New("a device must be selected to enable monitoring")
	}
	for name, v := range map[string]float64{
		"LockDistance": s.LockDistance, "Hysteresis": s.Hysteresis,
		"LockDelay": float64(s.LockDelay), "SignalLossTimeout": float64(s.SignalLossTimeout),
		"RssiAtOneMeter": float64(s.RssiAtOneMeter), "PathLossExponent": s.PathLossExponent,
	} {
		if !inLimit(name, v) {
			l := Limits[name]
			return fmt.Errorf("%s must be between %g and %g", name, l.Min, l.Max)
		}
	}
	return nil
}

// Monitor converts enabled, checked settings into the daemon configuration.
func (s Settings) Monitor() (Monitor, error) {
	if !s.Enabled {
		return Monitor{}, nil
	}
	if err := s.Check(); err != nil {
		return Monitor{}, err
	}
	policy := core.DefaultPolicyConfig()
	policy.LockDistance = s.LockDistance
	// Keep the arm distance meaningful: at least half the lock distance.
	policy.Hysteresis = math.Min(s.Hysteresis, s.LockDistance/2)
	policy.LockDelay = time.Duration(s.LockDelay) * time.Second
	policy.SignalLossTimeout = time.Duration(s.SignalLossTimeout) * time.Second
	cal := core.Calibration{RSSIAtOneMeter: float64(s.RssiAtOneMeter), PathLossExponent: s.PathLossExponent}
	if _, err := core.NewEstimator(cal); err != nil || !policy.Valid() {
		return Monitor{}, errors.New("Inconsistent configuration")
	}
	return Monitor{Enabled: true, DeviceAddress: s.DeviceAddress, Policy: policy, Calibration: cal}, nil
}

// ReadSettings returns the file's settings (defaults if missing). On a
// malformed file it returns the defaults and the error.
func ReadSettings(path string) (Settings, error) {
	data, err := readBounded(path)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultSettings(), nil
	}
	if err != nil {
		return DefaultSettings(), err
	}
	groups, err := Parse(string(data))
	if err != nil {
		return DefaultSettings(), err
	}
	s, err := FromGroups(groups)
	if err != nil {
		return DefaultSettings(), err
	}
	return s, nil
}

func formatFloat(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

// Render produces the KConfig text for checked settings.
func (s Settings) Render() string {
	var b strings.Builder
	b.WriteString("[General]\n")
	fmt.Fprintf(&b, "Enabled=%t\n", s.Enabled)
	fmt.Fprintf(&b, "DeviceAddress=%s\n", s.DeviceAddress)
	fmt.Fprintf(&b, "LockDistance=%s\n", formatFloat(s.LockDistance))
	fmt.Fprintf(&b, "Hysteresis=%s\n", formatFloat(s.Hysteresis))
	fmt.Fprintf(&b, "LockDelay=%d\n", s.LockDelay)
	fmt.Fprintf(&b, "SignalLossTimeout=%d\n", s.SignalLossTimeout)
	b.WriteString("\n[Calibration]\n")
	fmt.Fprintf(&b, "RssiAtOneMeter=%d\n", s.RssiAtOneMeter)
	fmt.Fprintf(&b, "PathLossExponent=%s\n", formatFloat(s.PathLossExponent))
	return b.String()
}

// WriteSettings checks s and replaces the file atomically (0600, fsync, rename).
func WriteSettings(path string, s Settings) error {
	if err := s.Check(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".proximitylockrc-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(s.Render()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
