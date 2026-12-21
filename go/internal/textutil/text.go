// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Package textutil makes remote-controlled strings (Bluetooth device names,
// D-Bus error messages) safe to log or display.
package textutil

import (
	"strings"
	"unicode"
)

// MaxDisplayRunes bounds displayed remote strings.
const MaxDisplayRunes = 64

// ForDisplay strips control and format characters (newlines, bidi
// overrides, zero-width characters), collapses the result to one line and
// bounds its length, so a nearby attacker cannot forge log lines or
// misleading UI text through a device name.
func ForDisplay(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if r == unicode.ReplacementChar || unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Co, unicode.Cs) {
			continue
		}
		if n == MaxDisplayRunes {
			b.WriteString("…")
			break
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}
