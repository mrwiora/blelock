// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Package locker locks the session through org.freedesktop.ScreenSaver
// (kscreenlocker) and falls back to logind's Session.Lock.
//
// The lock state is accepted only from the current unique-name owner of
// org.freedesktop.ScreenSaver: any process on the session bus can emit an
// ActiveChanged signal, and a forged "locked" must not stop a pending lock.
package locker

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/godbus/dbus/v5"

	"proximitylock/internal/eventloop"
	"proximitylock/internal/textutil"
)

// D-Bus names used here.
const (
	ScreenSaverService   = "org.freedesktop.ScreenSaver"
	ScreenSaverPath      = "/ScreenSaver"
	ScreenSaverInterface = "org.freedesktop.ScreenSaver"
	LogindService        = "org.freedesktop.login1"
	logindManagerPath    = "/org/freedesktop/login1"
	logindUserSelfPath   = "/org/freedesktop/login1/user/self"
	busName              = "org.freedesktop.DBus"
)

// Events receives lock state changes on the event loop.
type Events interface {
	OnLockedChanged(locked bool)
	OnLockFailed(err string)
}

// Locker must only be used from the event loop goroutine.
type Locker struct {
	session, system *dbus.Conn
	loop            *eventloop.Loop
	ev              Events
	log             *slog.Logger

	// ConfirmationTimeout before escalating to logind.
	ConfirmationTimeout time.Duration
	CallTimeout         time.Duration

	owner         string
	locked        bool
	pending       bool
	cancelConfirm func()
	gen           uint64
}

// New subscribes to the screen locker. session and system stay owned by the caller.
func New(session, system *dbus.Conn, loop *eventloop.Loop, ev Events, log *slog.Logger) (*Locker, error) {
	l := &Locker{session: session, system: system, loop: loop, ev: ev, log: log,
		ConfirmationTimeout: 5 * time.Second, CallTimeout: 5 * time.Second}
	matches := [][]dbus.MatchOption{
		{dbus.WithMatchInterface(ScreenSaverInterface), dbus.WithMatchMember("ActiveChanged"), dbus.WithMatchObjectPath(ScreenSaverPath)},
		{dbus.WithMatchSender(busName), dbus.WithMatchInterface(busName), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(0, ScreenSaverService)},
	}
	for _, m := range matches {
		if err := session.AddMatchSignal(m...); err != nil {
			return nil, err
		}
	}
	ch := make(chan *dbus.Signal, 32)
	session.Signal(ch)
	go func() {
		for sig := range ch {
			loop.Post(func() { l.handleSignal(sig) })
		}
	}()
	l.refreshOwner()
	return l, nil
}

// Locked reports the last confirmed session lock state.
func (l *Locker) Locked() bool { return l.locked }

func (l *Locker) ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), l.CallTimeout)
}

func (l *Locker) refreshOwner() {
	go func() {
		ctx, cancel := l.ctx()
		defer cancel()
		var owner string
		if err := l.session.BusObject().CallWithContext(ctx, busName+".GetNameOwner", 0, ScreenSaverService).Store(&owner); err != nil {
			owner = ""
		}
		l.loop.Post(func() { l.setOwner(owner) })
	}()
}

func (l *Locker) setOwner(owner string) {
	if owner == l.owner {
		return
	}
	l.owner = owner
	l.log.Info("screen locker owner", "owner", owner)
	if owner != "" {
		l.queryState()
	}
}

func (l *Locker) queryState() {
	go func() {
		ctx, cancel := l.ctx()
		defer cancel()
		var active bool
		err := l.session.Object(ScreenSaverService, ScreenSaverPath).CallWithContext(ctx, ScreenSaverInterface+".GetActive", 0).Store(&active)
		if err != nil {
			l.log.Debug("GetActive failed", "error", textutil.ForDisplay(err.Error()))
			return
		}
		l.loop.Post(func() { l.setLocked(active) })
	}()
}

func (l *Locker) handleSignal(sig *dbus.Signal) {
	switch sig.Name {
	case busName + ".NameOwnerChanged":
		if sig.Sender != busName || len(sig.Body) != 3 {
			return
		}
		if name, ok := sig.Body[0].(string); ok && name == ScreenSaverService {
			if owner, ok := sig.Body[2].(string); ok {
				l.setOwner(owner)
			}
		}
	case ScreenSaverInterface + ".ActiveChanged":
		if l.owner == "" || sig.Sender != l.owner || sig.Path != ScreenSaverPath {
			l.log.Warn("ignored ActiveChanged from a process that does not own org.freedesktop.ScreenSaver", "sender", sig.Sender)
			return
		}
		if len(sig.Body) == 1 {
			if active, ok := sig.Body[0].(bool); ok {
				l.setLocked(active)
			}
		}
	}
}

func (l *Locker) setLocked(locked bool) {
	if locked {
		l.pending = false
		l.stopConfirmTimer()
	}
	if locked == l.locked {
		return
	}
	l.locked = locked
	l.log.Info("session lock state", "locked", locked)
	l.ev.OnLockedChanged(locked)
}

func (l *Locker) stopConfirmTimer() {
	if l.cancelConfirm != nil {
		l.cancelConfirm()
		l.cancelConfirm = nil
	}
	l.gen++
}

// RequestLock asks the screen locker to lock; escalates to logind when it
// fails or does not confirm in time. Success is only ever taken from
// ActiveChanged/GetActive of the screen locker; the policy repeats requests
// until then.
func (l *Locker) RequestLock() {
	if l.locked {
		return
	}
	l.pending = true
	l.stopConfirmTimer()
	gen := l.gen
	l.cancelConfirm = l.loop.After(l.ConfirmationTimeout, func() {
		if gen == l.gen && l.pending && !l.locked {
			l.lockViaLogind("screen locker did not confirm the lock")
		}
	})
	go func() {
		ctx, cancel := l.ctx()
		defer cancel()
		err := l.session.Object(ScreenSaverService, ScreenSaverPath).CallWithContext(ctx, ScreenSaverInterface+".Lock", 0).Err
		if err == nil {
			return
		}
		msg := textutil.ForDisplay(err.Error())
		l.loop.Post(func() {
			l.log.Warn("ScreenSaver.Lock failed", "error", msg)
			if gen == l.gen && l.pending && !l.locked {
				l.stopConfirmTimer()
				l.lockViaLogind(msg)
			}
		})
	}()
}

func (l *Locker) lockViaLogind(previous string) {
	l.log.Info("escalating lock request to logind", "cause", previous)
	go func() {
		ctx, cancel := l.ctx()
		defer cancel()
		path, err := l.sessionPath(ctx)
		if err == nil {
			err = l.system.Object(LogindService, path).CallWithContext(ctx, LogindService+".Session.Lock", 0).Err
		}
		if err == nil {
			return // confirmed by ActiveChanged, or the policy retries
		}
		msg := textutil.ForDisplay(err.Error())
		l.loop.Post(func() {
			l.log.Warn("logind Session.Lock failed", "error", msg)
			if !l.locked {
				l.pending = false
				l.ev.OnLockFailed(fmt.Sprintf("%s; logind: %s", previous, msg))
			}
		})
	}()
}

// sessionPath finds the graphical session to lock. A systemd user service is
// not part of the session scope, so logind's "session/auto" does not resolve
// for it. Order: XDG_SESSION_ID (validated), then the user's Display session.
func (l *Locker) sessionPath(ctx context.Context) (dbus.ObjectPath, error) {
	if id := os.Getenv("XDG_SESSION_ID"); validSessionID(id) {
		var path dbus.ObjectPath
		err := l.system.Object(LogindService, logindManagerPath).CallWithContext(ctx, LogindService+".Manager.GetSession", 0, id).Store(&path)
		if err == nil && path.IsValid() {
			return path, nil
		}
	}
	var display dbus.Variant
	err := l.system.Object(LogindService, logindUserSelfPath).CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, LogindService+".User", "Display").Store(&display)
	if err != nil {
		return "", err
	}
	// Display is (so): session id and object path; empty id = no graphical session.
	fields, ok := display.Value().([]interface{})
	if ok && len(fields) == 2 {
		id, ok1 := fields[0].(string)
		path, ok2 := fields[1].(dbus.ObjectPath)
		if ok1 && ok2 && id != "" && path.IsValid() {
			return path, nil
		}
	}
	return "", fmt.Errorf("no graphical session found")
}

func validSessionID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}
