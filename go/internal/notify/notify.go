// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Package notify sends desktop notifications through
// org.freedesktop.Notifications (Desktop Notifications Specification 1.2).
// The "desktop-entry" hint names packaging/proximitylockd.desktop, so Plasma
// shows the app's name and icon and lists it in its notification settings.
//
// Events: monitoring armed, locking (with reason), lock failed (once per
// episode), configuration error (once per distinct error), monitoring
// switched off. Bodies are escaped: Plasma renders a subset of HTML and the
// device name is remote controlled.
package notify

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"time"

	"github.com/godbus/dbus/v5"

	"proximitylock/internal/core"
	"proximitylock/internal/eventloop"
	"proximitylock/internal/textutil"
)

// D-Bus names and identity.
const (
	Service      = "org.freedesktop.Notifications"
	Path         = dbus.ObjectPath("/org/freedesktop/Notifications")
	Interface    = "org.freedesktop.Notifications"
	AppName      = "Proximity Lock"
	DesktopEntry = "proximitylockd"
	Icon         = "system-lock-screen"
)

// Urgency levels of the specification.
const (
	Low      byte = 0
	Normal   byte = 1
	Critical byte = 2
)

// Notifier must be used from the event loop.
type Notifier struct {
	conn *dbus.Conn
	loop *eventloop.Loop
	log  *slog.Logger

	ids             map[string]uint32 // replaces_id per event kind
	prev            core.State
	lockFailedShown bool
	lastConfigError string
}

// New creates a notifier on the session bus connection.
func New(conn *dbus.Conn, loop *eventloop.Loop, log *slog.Logger) *Notifier {
	return &Notifier{conn: conn, loop: loop, log: log, ids: map[string]uint32{}}
}

func (n *Notifier) send(kind, summary, body string, urgency byte, transient bool) {
	hints := map[string]dbus.Variant{
		"desktop-entry": dbus.MakeVariant(DesktopEntry),
		"urgency":       dbus.MakeVariant(urgency),
	}
	if transient {
		hints["transient"] = dbus.MakeVariant(true)
	}
	replaces := n.ids[kind]
	escaped := html.EscapeString(body)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var id uint32
		err := n.conn.Object(Service, Path).CallWithContext(ctx, Interface+".Notify", 0,
			AppName, replaces, Icon, summary, escaped, []string{}, hints, int32(-1)).Store(&id)
		if err != nil {
			n.log.Debug("notification not sent", "kind", kind, "error", textutil.ForDisplay(err.Error()))
			return
		}
		n.loop.Post(func() { n.ids[kind] = id })
	}()
}

func reasonText(r core.LockReason) string {
	switch r {
	case core.ReasonDeviceAway:
		return "The device moved away."
	case core.ReasonSignalLost:
		return "The device's signal was lost."
	case core.ReasonBluetoothUnavailable:
		return "Bluetooth became unavailable."
	}
	return ""
}

// StateChanged reports a policy state change.
func (n *Notifier) StateChanged(to core.State, reason core.LockReason, deviceName string) {
	from := n.prev
	n.prev = to
	switch to {
	case core.Present:
		if from == core.WaitingForPresence {
			name := deviceName
			if name == "" {
				name = "The device"
			}
			n.send("armed", "Proximity lock active",
				fmt.Sprintf("%s is near. The session locks when it moves away.", name), Low, true)
		}
	case core.Locking:
		n.send("locking", "Locking the session", reasonText(reason), Normal, true)
	case core.Locked, core.Disabled, core.WaitingForPresence:
		n.lockFailedShown = false
	}
}

// LockFailed reports that neither the screen locker nor logind locked.
func (n *Notifier) LockFailed(err string) {
	if n.lockFailedShown {
		return
	}
	n.lockFailedShown = true
	n.send("lockfailed", "Could not lock the session", err, Critical, false)
}

// ConfigError reports a rejected configuration ("" clears).
func (n *Notifier) ConfigError(err string) {
	if err != "" && err != n.lastConfigError {
		n.send("config", "Proximity lock configuration error", err+" Monitoring is off.", Normal, false)
	}
	n.lastConfigError = err
}

// Disabled reports that monitoring was switched off.
func (n *Notifier) Disabled() {
	n.send("disabled", "Proximity lock switched off",
		"The session is no longer locked when the device moves away.", Normal, false)
}
