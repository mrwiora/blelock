// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// proximitylockd locks the Plasma session when a paired Bluetooth LE device
// moves away. It reads the same proximitylockrc as the KCM and is meant to run
// as a systemd user service (packaging/proximitylockd.service).
package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"

	"proximitylock/internal/bluez"
	"proximitylock/internal/config"
	"proximitylock/internal/core"
	"proximitylock/internal/daemon"
	"proximitylock/internal/eventloop"
	"proximitylock/internal/locker"
	"proximitylock/internal/notify"
	"proximitylock/internal/settingsapi"
	"proximitylock/internal/status"
)

// BusName makes sure only one instance runs per session.
const BusName = "org.kde.proximitylockd"

const (
	tickInterval       = 500 * time.Millisecond
	configPollInterval = 5 * time.Second
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: logLevel()}))
	if err := run(log, nil); err != nil {
		log.Error("exiting", "error", err)
		os.Exit(1)
	}
}

func logLevel() slog.Level {
	if os.Getenv("PROXIMITYLOCKD_DEBUG") == "1" {
		return slog.LevelDebug
	}
	return slog.LevelInfo
}

// run blocks until SIGTERM/SIGINT, a closed stop channel (tests) or a fatal
// bus error.
func run(log *slog.Logger, stop <-chan struct{}) error {
	cfgPath, err := config.Path()
	if err != nil {
		return err
	}

	session, err := dbus.ConnectSessionBus()
	if err != nil {
		return fmt.Errorf("session bus: %w", err)
	}
	defer session.Close()
	reply, err := session.RequestName(BusName, dbus.NameFlagDoNotQueue)
	if err != nil {
		return fmt.Errorf("request name: %w", err)
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		return errors.New("another instance is already running in this session")
	}

	// Separate system-bus connections: one owned by the Bluetooth source,
	// one for logind.
	bluezConn, err := dbus.ConnectSystemBus()
	if err != nil {
		return fmt.Errorf("system bus: %w", err)
	}
	logindConn, err := dbus.ConnectSystemBus()
	if err != nil {
		bluezConn.Close()
		return fmt.Errorf("system bus: %w", err)
	}
	defer logindConn.Close()

	loop := eventloop.New()
	ctrl := daemon.NewController(loop, log, tickInterval)
	lock, err := locker.New(session, logindConn, loop, ctrl, log)
	if err != nil {
		return err
	}
	source, err := bluez.New(bluezConn, loop, ctrl, bluez.DefaultTiming(), log)
	if err != nil {
		return err
	}
	ctrl.Attach(source, lock)

	notifier := notify.New(session, loop, log)
	var lastStat statKey
	started, wasEnabled := false, false
	// reload runs on the loop.
	reload := func(why string) {
		lastStat = statOf(cfgPath)
		res := config.Load(cfgPath)
		ctrl.SetConfigError(res.Error)
		notifier.ConfigError(res.Error)
		if res.Error != "" {
			log.Error("configuration not usable, monitoring disabled", "error", res.Error, "trigger", why)
		} else {
			log.Info("configuration loaded", "enabled", res.Monitor.Enabled, "trigger", why)
			// Switching off is always announced, so it cannot happen silently.
			if started && wasEnabled && !res.Monitor.Enabled {
				notifier.Disabled()
			}
		}
		started, wasEnabled = true, res.Monitor.Enabled
		ctrl.ApplyConfig(res.Monitor)
	}
	statusService, err := status.Export(session, loop, ctrl, func() { reload("D-Bus request") })
	if err != nil {
		return err
	}
	if err := settingsapi.Export(session, loop, cfgPath, ctrl, source, reload); err != nil {
		return err
	}
	if err := exportIntrospection(session); err != nil {
		return err
	}
	// Hooks are set before the loop runs.
	ctrl.OnStatusChanged = statusService.Changed
	ctrl.OnLockError = notifier.LockFailed
	ctrl.OnStateChanged = func(s core.State) {
		st := ctrl.Status()
		notifier.StateChanged(s, st.Reason, st.DeviceName)
	}
	loop.Post(func() { reload("start") })

	// Reload triggers besides Settings1 and Status1.ReloadConfiguration:
	// SIGHUP and a cheap stat poll for hand edits.
	loop.Every(configPollInterval, func() {
		if statOf(cfgPath) != lastStat {
			reload("file changed")
		}
	})

	osSignals := make(chan os.Signal, 4)
	signal.Notify(osSignals, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(osSignals)
	exit := make(chan error, 3)
	if stop != nil {
		go func() { <-stop; exit <- nil }()
	}
	go func() {
		for s := range osSignals {
			if s == syscall.SIGHUP {
				loop.Post(func() { reload("SIGHUP") })
				continue
			}
			exit <- nil
			return
		}
	}()
	// Losing a bus is fatal; systemd restarts the service (Restart=on-failure).
	go func() {
		select {
		case <-session.Context().Done():
			exit <- errors.New("lost the session bus")
		case <-bluezConn.Context().Done():
			exit <- errors.New("lost the system bus")
		}
	}()

	go loop.Run()
	err = <-exit
	if err != nil {
		// Fail closed: if monitoring was armed, lock before giving up.
		loop.Do(func() {
			if ctrl.Armed() {
				log.Warn("locking before exit because monitoring was armed")
				ctrl.RequestLockNow()
			}
		})
		time.Sleep(time.Second) // let the lock call go out
	}
	loop.Do(source.Close)
	loop.Stop()
	return err
}

// exportIntrospection describes everything on /org/kde/proximitylockd.
func exportIntrospection(conn *dbus.Conn) error {
	node := &introspect.Node{
		Name: string(status.Path),
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			status.IntrospectInterface(),
			settingsapi.IntrospectInterface(),
		},
	}
	return conn.Export(introspect.NewIntrospectable(node), status.Path, "org.freedesktop.DBus.Introspectable")
}

type statKey struct {
	mod  time.Time
	size int64
	ok   bool
}

func statOf(path string) statKey {
	fi, err := os.Stat(path)
	if err != nil {
		return statKey{}
	}
	return statKey{mod: fi.ModTime(), size: fi.Size(), ok: true}
}
