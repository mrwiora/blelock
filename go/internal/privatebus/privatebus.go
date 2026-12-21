// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Package privatebus starts private dbus-daemons. Tests and the simulator
// use them so they never touch the real bluetoothd, screen locker or logind.
package privatebus

import (
	"bufio"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Bus is a running private dbus-daemon.
type Bus struct {
	Address string
	cmd     *exec.Cmd
}

// ErrNoDaemon means dbus-daemon is not installed.
var ErrNoDaemon = errors.New("dbus-daemon not installed")

// Start launches a bus. With socketDir != "" the socket is created there
// (unix:dir=…); otherwise the session configuration's default is used.
func Start(socketDir string) (*Bus, error) {
	path, err := exec.LookPath("dbus-daemon")
	if err != nil {
		return nil, ErrNoDaemon
	}
	args := []string{"--session", "--nofork", "--nopidfile", "--print-address=1"}
	if socketDir != "" {
		if strings.ContainsAny(socketDir, ",;=") {
			return nil, fmt.Errorf("socket directory %q not usable in a D-Bus address", socketDir)
		}
		args = append(args, "--address=unix:dir="+socketDir)
	}
	cmd := exec.Command(path, args...)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, fmt.Errorf("dbus-daemon: %w", err)
	}
	return &Bus{Address: strings.TrimSpace(line), cmd: cmd}, nil
}

// Close stops the bus.
func (b *Bus) Close() {
	_ = b.cmd.Process.Kill()
	_ = b.cmd.Wait()
}
