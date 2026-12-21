// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

package fakes

import (
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// ScreenSaver is a fake kscreenlocker (org.freedesktop.ScreenSaver).
type ScreenSaver struct {
	mu        sync.Mutex
	conn      *dbus.Conn
	active    bool
	lockCalls int
	failLock  bool
	ignore    bool
}

// NewScreenSaver claims org.freedesktop.ScreenSaver on conn.
func NewScreenSaver(conn *dbus.Conn) (*ScreenSaver, error) {
	s := &ScreenSaver{conn: conn}
	if err := conn.Export(screenSaverIface{s}, "/ScreenSaver", "org.freedesktop.ScreenSaver"); err != nil {
		return nil, err
	}
	if _, err := conn.RequestName("org.freedesktop.ScreenSaver", dbus.NameFlagDoNotQueue); err != nil {
		return nil, err
	}
	return s, nil
}

type screenSaverIface struct{ s *ScreenSaver }

func (i screenSaverIface) Lock() *dbus.Error {
	s := i.s
	s.mu.Lock()
	s.lockCalls++
	fail, ignore := s.failLock, s.ignore
	s.mu.Unlock()
	if fail {
		return dbus.NewError("org.freedesktop.DBus.Error.Failed", []interface{}{"lock refused"})
	}
	if !ignore {
		time.AfterFunc(50*time.Millisecond, func() { s.setActive(true) })
	}
	return nil
}

func (i screenSaverIface) GetActive() (bool, *dbus.Error) {
	i.s.mu.Lock()
	defer i.s.mu.Unlock()
	return i.s.active, nil
}

func (s *ScreenSaver) setActive(on bool) {
	s.mu.Lock()
	changed := s.active != on
	s.active = on
	s.mu.Unlock()
	if changed {
		_ = s.conn.Emit("/ScreenSaver", "org.freedesktop.ScreenSaver.ActiveChanged", on)
	}
}

// Unlock simulates the user unlocking.
func (s *ScreenSaver) Unlock() { s.setActive(false) }

// LockByLogind simulates kscreenlocker reacting to logind's Lock signal.
func (s *ScreenSaver) LockByLogind() { s.setActive(true) }

// SetFailLock makes Lock return an error.
func (s *ScreenSaver) SetFailLock(on bool) { s.mu.Lock(); s.failLock = on; s.mu.Unlock() }

// SetIgnoreLock makes Lock succeed without ever locking.
func (s *ScreenSaver) SetIgnoreLock(on bool) { s.mu.Lock(); s.ignore = on; s.mu.Unlock() }

// LockCalls counts Lock calls.
func (s *ScreenSaver) LockCalls() int { s.mu.Lock(); defer s.mu.Unlock(); return s.lockCalls }

// Active reports the lock state.
func (s *ScreenSaver) Active() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.active }

// Logind is a fake logind with one graphical session "c1".
type Logind struct {
	mu        sync.Mutex
	ss        *ScreenSaver
	lockCalls int
	fail      bool
}

// SessionPath of the fake graphical session.
const SessionPath = dbus.ObjectPath("/org/freedesktop/login1/session/c1")

// NewLogind claims org.freedesktop.login1 on conn (the "system" test bus).
func NewLogind(conn *dbus.Conn, ss *ScreenSaver) (*Logind, error) {
	l := &Logind{ss: ss}
	if err := conn.Export(userProps{}, "/org/freedesktop/login1/user/self", "org.freedesktop.DBus.Properties"); err != nil {
		return nil, err
	}
	if err := conn.Export(sessionIface{l}, SessionPath, "org.freedesktop.login1.Session"); err != nil {
		return nil, err
	}
	if _, err := conn.RequestName("org.freedesktop.login1", dbus.NameFlagDoNotQueue); err != nil {
		return nil, err
	}
	return l, nil
}

type userProps struct{}

func (userProps) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	if iface != "org.freedesktop.login1.User" || name != "Display" {
		return dbus.Variant{}, dbus.NewError("org.freedesktop.DBus.Error.UnknownProperty", []interface{}{name})
	}
	return dbus.MakeVariant(struct {
		ID   string
		Path dbus.ObjectPath
	}{"c1", SessionPath}), nil
}

type sessionIface struct{ l *Logind }

func (i sessionIface) Lock() *dbus.Error {
	l := i.l
	l.mu.Lock()
	l.lockCalls++
	fail := l.fail
	l.mu.Unlock()
	if fail {
		return dbus.NewError("org.freedesktop.DBus.Error.AccessDenied", []interface{}{"denied"})
	}
	time.AfterFunc(50*time.Millisecond, l.ss.LockByLogind)
	return nil
}

// SetFail makes Session.Lock fail.
func (l *Logind) SetFail(on bool) { l.mu.Lock(); l.fail = on; l.mu.Unlock() }

// LockCalls counts Session.Lock calls.
func (l *Logind) LockCalls() int { l.mu.Lock(); defer l.mu.Unlock(); return l.lockCalls }
