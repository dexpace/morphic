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

// ErrNeverAsked reports work that never asked its context, so no refusal can
// be placed in it.
var ErrNeverAsked = errors.New("the work never asked its context")

// ErrNotRefused reports a run that returned without asking its context at the
// ask it was to be refused at, so it measured no refusal.
var ErrNotRefused = errors.New("the work returned before its refusal")

// MostAllocatedAfterRefusal runs work once through a Countdown refusing
// nothing, counting its asks, then once refused at each of them, and returns
// the most heap objects one refused run allocated from its refusal until work
// returned. Collection is off for each refused run, by percentage and by memory
// limit, since one running inside it allocates for its own work and moves every
// sync.Pool's cache aside, so that the pool's next Get allocates. The count is
// the process's, a thread the runtime starts included, so a test calling it
// runs alone, and one reading the count on one processor
// (costtest.UseOneProcessor).
func MostAllocatedAfterRefusal(parent context.Context, work func(*Countdown)) (uint64, error) {
	if work == nil {
		return 0, errors.New("no work to refuse")
	}
	whole := &Countdown{Context: parent, Left: math.MaxInt}
	work(whole)
	if whole.Calls == 0 {
		return 0, ErrNeverAsked
	}

	var most uint64
	for left := range whole.Calls {
		allocated, err := allocatedAfterRefusal(parent, left, work)
		if err != nil {
			return 0, fmt.Errorf("refused from ask %d of %d: %w", left+1, whole.Calls, err)
		}
		most = max(most, allocated)
	}
	return most, nil
}

// allocatedAfterRefusal runs work once, refused from ask left+1 on with no
// collection running, and returns the heap objects it allocated from its
// refusal on. Turning collection off waits for a mark already running, but not
// for a collection a goroutine has begun to start, nor one the memory limit
// starts before it is lifted: a collection of its own waits both out, and
// none can start after it.
func allocatedAfterRefusal(parent context.Context, left int, work func(*Countdown)) (uint64, error) {
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(math.MaxInt64))
	runtime.GC()

	var refusedAt uint64
	countdown := &Countdown{Context: parent, Left: left, OnRefuse: func() { refusedAt = heapObjectsAllocated() }}
	work(countdown)
	if !countdown.Refused() {
		return 0, ErrNotRefused
	}
	return heapObjectsAllocated() - refusedAt, nil
}

// heapObjectsAllocated returns how many heap objects the process has
// allocated since it started.
func heapObjectsAllocated() uint64 {
	var memStats runtime.MemStats
	runtime.ReadMemStats(&memStats)
	return memStats.Mallocs
}
