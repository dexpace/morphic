// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ctxtest

import (
	"context"
	"sync"
)

// Countdown is a context whose Err answers nil for its first Left calls and
// context.Canceled from then on, counting every call in Calls. It puts a
// cancel at a chosen check of the context, deterministically, where a timer
// would race the work. It embeds the context it decorates for the rest, Done
// among it, so only work that checks Err sees the cancel. It is used by pointer.
type Countdown struct {
	context.Context
	// OnCancel, when set, is called once, as Err first answers
	// context.Canceled, so a test can note what the work had done by then. It
	// runs under the context's lock, so it must not check the context.
	OnCancel func()

	mu          sync.Mutex
	Left, Calls int
	canceled    bool
}

// Err implements context.Context.
func (c *Countdown) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Calls++
	if c.Left > 0 {
		c.Left--
		return nil
	}
	if !c.canceled && c.OnCancel != nil {
		c.OnCancel()
	}
	c.canceled = true
	return context.Canceled
}

// Canceled reports whether Err has answered context.Canceled yet. It is safe
// to call while the work is still checking.
func (c *Countdown) Canceled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.canceled
}
