// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ctxtest_test

import (
	"math"
	"runtime/debug"
	"runtime/metrics"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/internal/ctxtest"
)

// TestMostAllocatedAfterRefusal_ReturnsTheMostOneRefusedRunAllocated has work
// keep two objects for each ask answered and one for each refused: a run
// refused from its first ask keeps one for every ask after its refusal, the
// most of any, though a run refused later keeps more in all. The tests of the
// helper run alone, as what they read is the process's, and this one on one
// processor, as it holds the exact count.
func TestMostAllocatedAfterRefusal_ReturnsTheMostOneRefusedRunAllocated(t *testing.T) {
	costtest.UseOneProcessor(t)
	const asks = 3
	kept := make([][]byte, 0, 2*asks)
	work := func(countdown *ctxtest.Countdown) {
		kept = kept[:0]
		for range asks {
			answered := countdown.Err() == nil
			kept = append(kept, make([]byte, 64))
			if answered {
				kept = append(kept, make([]byte, 64))
			}
		}
	}

	most, err := ctxtest.MostAllocatedAfterRefusal(t.Context(), work)

	require.NoError(t, err)
	assert.Equal(t, uint64(asks), most)
}

// TestMostAllocatedAfterRefusal_TurnsCollectionOffForEachRefusedRun reads the
// collector's settings inside each run and after: off, by percentage and by
// memory limit, in a refused run only, and as they were once it returns.
func TestMostAllocatedAfterRefusal_TurnsCollectionOffForEachRefusedRun(t *testing.T) {
	const percent, limit = 123, 1 << 40
	defer debug.SetGCPercent(debug.SetGCPercent(percent))
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(limit))
	type settings struct {
		refused        bool
		percent, limit uint64
	}
	var seen []settings
	work := func(countdown *ctxtest.Countdown) {
		refused := countdown.Err() != nil
		percentNow, limitNow := collectorSettings()
		seen = append(seen, settings{refused: refused, percent: percentNow, limit: limitNow})
	}

	_, err := ctxtest.MostAllocatedAfterRefusal(t.Context(), work)

	require.NoError(t, err)
	assert.Equal(t, []settings{
		{refused: false, percent: percent, limit: limit},
		{refused: true, percent: math.MaxUint64, limit: math.MaxInt64},
	}, seen, "the runtime reports a percentage of off as the most a uint64 holds")
	percentAfter, limitAfter := collectorSettings()
	assert.Equal(t, uint64(percent), percentAfter)
	assert.Equal(t, uint64(limit), limitAfter)
}

// TestMostAllocatedAfterRefusal_RunsNoCollectionInARefusedRun has a goroutine
// allocate beside the helper under a tight memory limit, so that a collection
// is often starting as the helper turns collection off, and holds each refused
// run to no cycle completed inside it. Work allocates as it asks, to give a
// collection started there time to complete. It reads no allocation count and
// keeps the processors it finds: the goroutine must run beside the helper.
func TestMostAllocatedAfterRefusal_RunsNoCollectionInARefusedRun(t *testing.T) {
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(4 << 20))
	var churn atomic.Pointer[[]byte]
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			default:
				chunk := make([]byte, 64<<10)
				churn.Store(&chunk)
			}
		}
	}()
	defer func() { close(stop); <-stopped }()
	const asks = 256
	var kept []byte
	var completed uint64
	work := func(countdown *ctxtest.Countdown) {
		start, refused := cyclesCompleted(), false
		for range asks {
			refused = countdown.Err() != nil || refused
			kept = make([]byte, 64<<10)
		}
		if refused {
			completed = max(completed, cyclesCompleted()-start)
		}
	}

	_, err := ctxtest.MostAllocatedAfterRefusal(t.Context(), work)

	require.NoError(t, err)
	assert.Len(t, kept, 64<<10)
	assert.Zero(t, completed, "the most cycles completed inside one refused run")
}

// cyclesCompleted returns how many collection cycles the process has completed.
func cyclesCompleted() uint64 {
	samples := []metrics.Sample{{Name: "/gc/cycles/total:gc-cycles"}}
	metrics.Read(samples)
	return samples[0].Value.Uint64()
}

// collectorSettings returns the collector's percentage and memory limit as the
// runtime reports them, which reading leaves unchanged, where SetGCPercent
// would change the percentage to read it.
func collectorSettings() (percent, limit uint64) {
	samples := []metrics.Sample{{Name: "/gc/gogc:percent"}, {Name: "/gc/gomemlimit:bytes"}}
	metrics.Read(samples)
	return samples[0].Value.Uint64(), samples[1].Value.Uint64()
}

// TestMostAllocatedAfterRefusal_RefusesWorkItCannotRefuse pins the errors: no
// work, work that never asks, and a run that returns before the ask it was to
// be refused at, each measuring no refusal.
func TestMostAllocatedAfterRefusal_RefusesWorkItCannotRefuse(t *testing.T) {
	for _, tc := range []struct {
		name string
		work func(*ctxtest.Countdown)
		want error
	}{
		{"never asks", func(*ctxtest.Countdown) {}, ctxtest.ErrNeverAsked},
		{"asks only while nothing is refused", func(countdown *ctxtest.Countdown) {
			if countdown.Left == math.MaxInt {
				assert.NoError(t, countdown.Err())
			}
		}, ctxtest.ErrNotRefused},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ctxtest.MostAllocatedAfterRefusal(t.Context(), tc.work)

			require.ErrorIs(t, err, tc.want)
		})
	}

	_, err := ctxtest.MostAllocatedAfterRefusal(t.Context(), nil)
	assert.Error(t, err, "no work")
}
