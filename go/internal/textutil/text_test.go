// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

package textutil

import (
	"strings"
	"testing"
)

func TestForDisplay(t *testing.T) {
	cases := map[string]string{
		"Test Watch":                   "Test Watch",
		"evil\n[CHG] Device RSSI: -40": "evil[CHG] Device RSSI: -40",
		"a\u202Eb\u200Bc\x00d\x1b[31m": "abcd[31m",
		"\xff\xfeinvalid utf8":         "invalid utf8",
		strings.Repeat("x", 100):       strings.Repeat("x", 64) + "…",
		"  padded  ":                   "padded",
	}
	for in, want := range cases {
		if got := ForDisplay(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}
