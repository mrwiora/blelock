// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Package config reads and writes proximitylockrc (KConfig INI format, keys
// of the former KConfigXT schema legacy/src/settings/proximitylock.kcfg) and
// validates it strictly. The daemon is the only writer (Settings1); the file
// may also be edited by hand.
//
// Only the subset of the KConfig format the writer produces is accepted. Entry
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

	"proximitylock/internal/core"
)

// FileName is the configuration file name.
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

// DirName is the configuration directory below $XDG_CONFIG_HOME. A
// directory of its own lets the systemd unit grant write access to exactly
// it (ConfigurationDirectory=proximitylockd) instead of all of ~/.config.
const DirName = "proximitylockd"

// Path returns the configuration file:
//  1. $CONFIGURATION_DIRECTORY/proximitylockrc (set by systemd for
//     ConfigurationDirectory=; must be a single absolute path),
//  2. $XDG_CONFIG_HOME/proximitylockd/proximitylockrc,
//  3. ~/.config/proximitylockd/proximitylockrc.
func Path() (string, error) {
	if dir := os.Getenv("CONFIGURATION_DIRECTORY"); dir != "" && filepath.IsAbs(dir) && !strings.Contains(dir, ":") {
		return filepath.Join(filepath.Clean(dir), FileName), nil
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" || !filepath.IsAbs(dir) { // XDG Base Directory spec: relative paths are invalid
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, DirName, FileName), nil
}

// Load reads and validates the file. A missing file means "disabled".
func Load(path string) Result {
	data, err := readBounded(path)
	if errors.Is(err, os.ErrNotExist) {
		return Validate(nil)
	}
	if errors.Is(err, errTooLarge) {
		return failed("Configuration file is too large")
	}
	if err != nil {
		return failed("Cannot read the configuration file")
	}
	groups, err := Parse(string(data))
	if err != nil {
		return failed(err.Error())
	}
	return Validate(groups)
}

var errTooLarge = errors.New("configuration file is too large")

// readBounded reads at most MaxFileSize bytes; larger files are an error.
func readBounded(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxFileSize {
		return nil, errTooLarge
	}
	return data, nil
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

// Validate applies schema defaults and limits (Limits). They are
// re-checked here so a hand-edited file cannot push values outside what the
// logic was designed for. A disabled configuration is not checked further.
func Validate(groups Groups) Result {
	settings, err := FromGroups(groups)
	if errors.Is(err, errEnabled) {
		return failed("Invalid value for Enabled")
	}
	if !settings.Enabled {
		return Result{}
	}
	if err != nil {
		return failed(err.Error())
	}
	m, err := settings.Monitor()
	if err != nil {
		return failed(err.Error())
	}
	return Result{Monitor: m}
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
