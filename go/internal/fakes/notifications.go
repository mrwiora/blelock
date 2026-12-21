// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

package fakes

import (
	"sync"

	"github.com/godbus/dbus/v5"
)

// Notification is one received Notify call.
type Notification struct {
	ID          uint32
	AppName     string
	ReplacesID  uint32
	Summary     string
	Body        string
	Urgency     byte
	Transient   bool
	DesktopFile string
}

// Notifications is a fake org.freedesktop.Notifications server.
type Notifications struct {
	mu     sync.Mutex
	nextID uint32
	list   []Notification
}

// MaxStoredNotifications bounds the history.
const MaxStoredNotifications = 100

// NewNotifications claims org.freedesktop.Notifications on conn.
func NewNotifications(conn *dbus.Conn) (*Notifications, error) {
	n := &Notifications{nextID: 1}
	if err := conn.Export(notificationsIface{n}, "/org/freedesktop/Notifications", "org.freedesktop.Notifications"); err != nil {
		return nil, err
	}
	if _, err := conn.RequestName("org.freedesktop.Notifications", dbus.NameFlagDoNotQueue); err != nil {
		return nil, err
	}
	return n, nil
}

type notificationsIface struct{ n *Notifications }

func (i notificationsIface) Notify(appName string, replacesID uint32, icon, summary, body string,
	actions []string, hints map[string]dbus.Variant, timeout int32) (uint32, *dbus.Error) {
	n := i.n
	n.mu.Lock()
	defer n.mu.Unlock()
	id := replacesID
	if id == 0 {
		id = n.nextID
		n.nextID++
	}
	rec := Notification{ID: id, AppName: appName, ReplacesID: replacesID, Summary: summary, Body: body}
	if v, ok := hints["urgency"].Value().(byte); ok {
		rec.Urgency = v
	}
	if v, ok := hints["transient"].Value().(bool); ok {
		rec.Transient = v
	}
	if v, ok := hints["desktop-entry"].Value().(string); ok {
		rec.DesktopFile = v
	}
	n.list = append(n.list, rec)
	if len(n.list) > MaxStoredNotifications {
		n.list = n.list[len(n.list)-MaxStoredNotifications:]
	}
	return id, nil
}

func (i notificationsIface) GetCapabilities() ([]string, *dbus.Error) {
	return []string{"body", "body-markup"}, nil
}

func (i notificationsIface) GetServerInformation() (string, string, string, string, *dbus.Error) {
	return "fake", "proximitylock", "1", "1.2", nil
}

// List returns all received notifications.
func (n *Notifications) List() []Notification {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]Notification(nil), n.list...)
}
