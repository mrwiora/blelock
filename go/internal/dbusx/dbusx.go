// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Package dbusx holds helpers for exported D-Bus objects.
package dbusx

import (
	"fmt"

	"github.com/godbus/dbus/v5"
)

// Standard error names (D-Bus specification, "Message Bus Messages").
const (
	ErrInvalidArgs      = "org.freedesktop.DBus.Error.InvalidArgs"
	ErrUnknownInterface = "org.freedesktop.DBus.Error.UnknownInterface"
	ErrUnknownProperty  = "org.freedesktop.DBus.Error.UnknownProperty"
	ErrPropertyReadOnly = "org.freedesktop.DBus.Error.PropertyReadOnly"
)

// Errorf builds a D-Bus error with a formatted message.
func Errorf(name, format string, args ...interface{}) *dbus.Error {
	return dbus.NewError(name, []interface{}{fmt.Sprintf(format, args...)})
}

// ExactSignature rejects calls whose wire signature differs from the method's
// parameters. godbus converts mismatched argument types of exported methods
// with reflect.Convert, which wraps silently (int32 65476 → int16 −60,
// double → uint32 truncation), so the type must be checked before the value.
// Every exported method with arguments must call it first.
func ExactSignature(msg dbus.Message, args ...interface{}) *dbus.Error {
	got := ""
	if v, ok := msg.Headers[dbus.FieldSignature]; ok {
		if sig, ok := v.Value().(dbus.Signature); ok {
			got = sig.String()
		}
	}
	if want := dbus.SignatureOf(args...).String(); got != want {
		return Errorf(ErrInvalidArgs, "argument signature %q, expected %q", got, want)
	}
	return nil
}
