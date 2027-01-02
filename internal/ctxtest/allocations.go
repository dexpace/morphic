// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ctxtest

import (
	"context"
	"errors"
	"fmt"
	"math"
	"runtime"
	"runtime/debug"
)

// ErrContextNeverChecked reports work that never checked its context, so no
// cancellation can be placed in it.
var ErrContextNeverChecked = errors.New("the work never checked its context")

// ErrCancelNotObserved reports a run that returned without checking its context
// at the check where it was to be canceled, so it measured no cancellation.
var ErrCancelNotObserved = errors.New("the work returned before observing cancellation")

// MaxHeapAllocsAfterCancel runs work once through a Countdown canceling
// nothing, counting its checks, then once canceled at each of them, and returns
// the most heap objects one canceled run allocated from cancellation until work
// returned. Collection is off for each canceled run, by percentage and by
// memory limit, since one running inside it allocates for its own work and
// moves every sync.Pool's cache aside, so that the pool's next Get allocates.
// The count is the process's, a thread the runtime starts included, so a test
// calling it runs alone, and one reading the count on one processor
// (costtest.UseOneProcessor).
func MaxHeapAllocsAfterCancel(parent context.Context, work func(*Countdown)) (uint64, error) {
	if work == nil {
		return 0, errors.New("no work to cancel")
	}
	whole := &Countdown{Context: parent, Left: math.MaxInt}
	work(whole)
	if whole.Calls == 0 {
		return 0, ErrContextNeverChecked
	}

	var most uint64
	for left := range whole.Calls {
		allocated, err := allocatedAfterCancel(parent, left, work)
		if err != nil {
			return 0, fmt.Errorf("canceled from check %d of %d: %w", left+1, whole.Calls, err)
		}
		most = max(most, allocated)
	}
	return most, nil
}

// allocatedAfterCancel runs work once, canceled from check left+1 on with no
// collection running, and returns the heap objects it allocated from
// cancellation on. Turning collection off waits for a mark already running, but
// not for a collection a goroutine has begun to start, nor one the memory limit
// starts before it is lifted: a collection of its own waits both out, and none
// can start after it.
func allocatedAfterCancel(parent context.Context, left int, work func(*Countdown)) (uint64, error) {
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(math.MaxInt64))
	runtime.GC()

	var canceledAt uint64
	countdown := &Countdown{Context: parent, Left: left, OnCancel: func() { canceledAt = heapObjectsAllocated() }}
	work(countdown)
	if !countdown.Canceled() {
		return 0, ErrCancelNotObserved
	}
	return heapObjectsAllocated() - canceledAt, nil
}

// heapObjectsAllocated returns how many heap objects the process has
// allocated since it started.
func heapObjectsAllocated() uint64 {
	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)
	return memStats.Mallocs
}
