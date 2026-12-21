// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

// Package eventloop runs all state changes on one goroutine. D-Bus signal
// readers, timers and asynchronous calls post closures here instead of
// touching shared state, so components need no locks.
package eventloop

import (
	"sync"
	"time"
)

// Loop is a single-goroutine executor.
type Loop struct {
	ch   chan func()
	done chan struct{}
	once sync.Once
}

// New creates a loop; call Run to execute it.
func New() *Loop {
	return &Loop{ch: make(chan func(), 256), done: make(chan struct{})}
}

// Post queues f. It never blocks after Stop. Must not be called from inside
// the loop with a full queue (components call their own methods directly).
func (l *Loop) Post(f func()) {
	select {
	case l.ch <- f:
	case <-l.done:
	}
}

// Do runs f on the loop and waits for it (for tests and shutdown).
func (l *Loop) Do(f func()) {
	wait := make(chan struct{})
	l.Post(func() { f(); close(wait) })
	select {
	case <-wait:
	case <-l.done:
	}
}

// Run executes posted functions until Stop.
func (l *Loop) Run() {
	for {
		select {
		case f := <-l.ch:
			f()
		case <-l.done:
			return
		}
	}
}

// Stop ends Run; pending functions are dropped.
func (l *Loop) Stop() { l.once.Do(func() { close(l.done) }) }

// Done is closed when the loop stops.
func (l *Loop) Done() <-chan struct{} { return l.done }

// Every posts f every interval until the loop stops or the returned stop
// function is called.
func (l *Loop) Every(interval time.Duration, f func()) (stop func()) {
	return every(l, interval, f)
}
