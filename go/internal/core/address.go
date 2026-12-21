// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Package core holds the pure decision logic: address validation, RSSI
// filtering, distance estimation and the lock policy. It has no D-Bus,
// Bluetooth or desktop dependencies; time is always passed in.
package core

// NormalizeAddress accepts exactly "XX:XX:XX:XX:XX:XX" (hex, any case) and
// returns it upper-case. 00:00:00:00:00:00 (BDADDR_ANY in BlueZ) is rejected.
func NormalizeAddress(input string) (string, bool) {
	const addressLength = 17
	// Check the length before looking at the content.
	if len(input) != addressLength {
		return "", false
	}
	out := make([]byte, addressLength)
	for i := 0; i < addressLength; i++ {
		c := input[i]
		if i%3 == 2 {
			if c != ':' {
				return "", false
			}
			out[i] = c
			continue
		}
		switch {
		case c >= '0' && c <= '9', c >= 'A' && c <= 'F':
			out[i] = c
		case c >= 'a' && c <= 'f':
			out[i] = c - 'a' + 'A'
		default:
			return "", false
		}
	}
	result := string(out)
	if result == "00:00:00:00:00:00" {
		return "", false
	}
	return result, true
}

// DevicePathSuffix returns the BlueZ object path element for an address
// ("dev_AA_BB_CC_DD_EE_FF"). The address must already be normalized.
func DevicePathSuffix(normalized string) string {
	b := []byte("dev_" + normalized)
	for i := range b {
		if b[i] == ':' {
			b[i] = '_'
		}
	}
	return string(b)
}
