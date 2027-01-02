// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ctxtest_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/internal/ctxtest"
)

// TestCountdown_LeftExhausted pins the schedule: Err answers nil for the
// first Left calls, the context's error from then on, and counts every call.
// Canceled turns as the first cancellation is answered, and OnCancel is called
// then, once.
func TestCountdown_LeftExhausted(t *testing.T) {
	t.Parallel()
	var told []int
	countdown := &ctxtest.Countdown{Context: t.Context(), Left: 2}
	countdown.OnCancel = func() { told = append(told, countdown.Calls) }

	const checks = 4
	got, canceled := make([]error, 0, checks), make([]bool, 0, checks)
	for range checks {
		got = append(got, countdown.Err())
		canceled = append(canceled, countdown.Canceled())
	}

	assert.Equal(t, []error{nil, nil, context.Canceled, context.Canceled}, got)
	assert.Equal(t, []bool{false, false, true, true}, canceled)
	assert.Equal(t, []int{3}, told, "told once, at the call that first canceled")
	assert.Equal(t, checks, countdown.Calls)
	assert.Zero(t, countdown.Left)
}

// TestCountdown_NilOnCancel pins that OnCancel is optional.
func TestCountdown_NilOnCancel(t *testing.T) {
	t.Parallel()
	countdown := &ctxtest.Countdown{Context: t.Context()}

	assert.ErrorIs(t, countdown.Err(), context.Canceled)
	assert.True(t, countdown.Canceled())
}
