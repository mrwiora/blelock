// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Package config reads the same proximitylockrc the KCM writes (KConfig INI
// format, schema src/settings/proximitylock.kcfg) and validates it strictly.
//
// Only the subset of the KConfig format the KCM produces is accepted. Entry
// flags ("[$i]", "[$e]", locale suffixes), shell expansion, duplicate keys
// and unknown keys in our groups are rejected, so the daemon never acts on a
// value it interprets differently from KConfig.
package config

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"proximitylock/internal/core"
)

// FileName is the KConfig file name shared with the KCM.
const FileName = "proximitylockrc"

// MaxFileSize bounds what is read before parsing.
const MaxFileSize = 64 * 1024

// Monitor is a validated configuration ready for the daemon.
type Monitor struct {
	Enabled       bool
	DeviceAddress string // normalized, only set when Enabled
	Policy        core.PolicyConfig
	Calibration   core.Calibration
}

// Result of loading: when Error is non-empty the configuration was enabled
// but unusable, and Monitor.Enabled is false.
type Result struct {
	Monitor Monitor
	Error   string
}

// Path returns $XDG_CONFIG_HOME/proximitylockrc (default ~/.config).
func Path() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" || !filepath.IsAbs(dir) { // XDG Base Directory spec: relative paths are invalid
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, FileName), nil
}

// Load reads and validates the file. A missing file means "disabled".
func Load(path string) Result {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Validate(nil)
	}
	if err != nil {
		return failed("Cannot read the configuration file")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxFileSize+1))
	if err != nil {
		return failed("Cannot read the configuration file")
	}
	if len(data) > MaxFileSize {
		return failed("Configuration file is too large")
	}
	groups, err := Parse(string(data))
	if err != nil {
		return failed(err.Error())
	}
	return Validate(groups)
}

func failed(msg string) Result { return Result{Monitor: Monitor{}, Error: msg} }

// Groups maps group name → key → raw (unescaped) value.
type Groups map[string]map[string]string

var schema = map[string]map[string]bool{
	"General":     {"Enabled": true, "DeviceAddress": true, "LockDistance": true, "Hysteresis": true, "LockDelay": true, "SignalLossTimeout": true},
	"Calibration": {"RssiAtOneMeter": true, "PathLossExponent": true},
}

// Parse parses the KConfig subset. Groups not in the schema are skipped.
func Parse(text string) (Groups, error) {
	groups := Groups{}
	var current map[string]string
	currentName := ""
	known := false
	for n, line := range strings.Split(text, "\n") {
		lineNo := n + 1
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") {
			name, ok := strings.CutPrefix(trimmed, "[")
			name, ok2 := strings.CutSuffix(name, "]")
			if !ok || !ok2 || strings.ContainsAny(name, "[]$") {
				// Nested groups ("[A][B]") and group flags ("[G][$i]") are not used by the KCM.
				return nil, fmt.Errorf("Unsupported group header in line %d", lineNo)
			}
			_, known = schema[name]
			if known {
				if _, dup := groups[name]; dup {
					return nil, fmt.Errorf("Duplicate group %q", name)
				}
				current = map[string]string{}
				currentName = name
				groups[name] = current
			}
			continue
		}
		if !known {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("Malformed entry in line %d", lineNo)
		}
		key = strings.TrimSpace(key)
		if strings.ContainsAny(key, "[]$") {
			return nil, fmt.Errorf("Entry flags or locales are not supported (line %d)", lineNo)
		}
		if !schema[currentName][key] {
			return nil, fmt.Errorf("Unknown setting %q in line %d", key, lineNo)
		}
		if _, dup := current[key]; dup {
			return nil, fmt.Errorf("Duplicate setting %q", key)
		}
		v, err := unescape(strings.TrimSpace(value))
		if err != nil {
			return nil, fmt.Errorf("%v in line %d", err, lineNo)
		}
		current[key] = v
	}
	return groups, nil
}

// unescape handles KConfig value escapes (\s \t \n \r \\ \; \,); anything
// else, including \x hex escapes, is rejected (the KCM never needs them).
func unescape(s string) (string, error) {
	if !strings.Contains(s, `\`) {
		return s, nil
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		i++
		if i == len(s) {
			return "", errors.New("Dangling escape")
		}
		switch s[i] {
		case 's':
			b.WriteByte(' ')
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case '\\', ';', ',':
			b.WriteByte(s[i])
		default:
			return "", errors.New("Unsupported escape")
		}
	}
	return b.String(), nil
}

// Validate applies schema defaults and limits. The limits mirror
// proximitylock.kcfg and settingsvalidation.cpp; they are re-checked here so a
// hand-edited file cannot push values outside what the logic was designed for.
func Validate(groups Groups) Result {
	get := func(group, key string) (string, bool) {
		v, ok := groups[group][key]
		return v, ok
	}

	enabled, err := boolValue(get("General", "Enabled"))
	if err != nil {
		return failed("Invalid value for Enabled")
	}
	if !enabled {
		return Result{}
	}

	addrRaw, _ := get("General", "DeviceAddress")
	addr, ok := core.NormalizeAddress(addrRaw)
	if !ok {
		return failed("No valid Bluetooth device address configured")
	}

	lockDistance, e1 := floatValue(get("General", "LockDistance"))(3.0, 0.5, 30)
	hysteresis, e2 := floatValue(get("General", "Hysteresis"))(1.0, 0.1, 10)
	if e1 != nil || e2 != nil {
		return failed("Lock distance or hysteresis out of range")
	}
	lockDelay, e1 := intValue(get("General", "LockDelay"))(10, 2, 300)
	lossTimeout, e2 := intValue(get("General", "SignalLossTimeout"))(30, 5, 600)
	if e1 != nil || e2 != nil {
		return failed("Lock delay or signal loss timeout out of range")
	}
	p0, e1 := intValue(get("Calibration", "RssiAtOneMeter"))(-60, -100, -20)
	n, e2 := floatValue(get("Calibration", "PathLossExponent"))(2.5, 1.5, 5)
	if e1 != nil || e2 != nil {
		return failed("Calibration values out of range")
	}

	policy := core.DefaultPolicyConfig()
	policy.LockDistance = lockDistance
	// Keep the arm distance meaningful: at least half the lock distance.
	policy.Hysteresis = math.Min(hysteresis, lockDistance/2)
	policy.LockDelay = time.Duration(lockDelay) * time.Second
	policy.SignalLossTimeout = time.Duration(lossTimeout) * time.Second
	cal := core.Calibration{RSSIAtOneMeter: float64(p0), PathLossExponent: n}
	if _, err := core.NewEstimator(cal); err != nil || !policy.Valid() {
		return failed("Inconsistent configuration")
	}
	return Result{Monitor: Monitor{Enabled: true, DeviceAddress: addr, Policy: policy, Calibration: cal}}
}

var errRange = errors.New("out of range")

// boolValue accepts the spellings KConfig accepts (kconfiggroup.cpp).
func boolValue(v string, present bool) (bool, error) {
	if !present {
		return false, nil
	}
	switch strings.ToLower(v) {
	case "true", "on", "yes", "1":
		return true, nil
	case "false", "off", "no", "0", "":
		return false, nil
	}
	return false, errRange
}

func floatValue(v string, present bool) func(def, min, max float64) (float64, error) {
	return func(def, min, max float64) (float64, error) {
		if !present {
			return def, nil
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < min || f > max {
			return 0, errRange
		}
		return f, nil
	}
}

func intValue(v string, present bool) func(def, min, max int) (int, error) {
	return func(def, min, max int) (int, error) {
		if !present {
			return def, nil
		}
		i, err := strconv.Atoi(v)
		if err != nil || i < min || i > max {
			return 0, errRange
		}
		return i, nil
	}
}
