// SPDX-FileCopyrightText: 2026 proximitylock contributors
// SPDX-License-Identifier: GPL-2.0-or-later

package eventloop

import (
	"sync"
	"time"
)

func every(l *Loop, interval time.Duration, f func()) func() {
	t := time.NewTicker(interval)
	quit := make(chan struct{})
	var once sync.Once
	go func() {
		defer t.Stop()
		for {
			select {
			case <-t.C:
				l.Post(f)
			case <-quit:
				return
			case <-l.done:
				return
			}
		}
	}()
	return func() { once.Do(func() { close(quit) }) }
}

// After posts f once after d. The returned function cancels it.
func (l *Loop) After(d time.Duration, f func()) (cancel func()) {
	t := time.AfterFunc(d, func() { l.Post(f) })
	return func() { t.Stop() }
}
