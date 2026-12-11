// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package costtest_test

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/costtest"
)

// recordingT stubs testingT so tests can observe Helper, Errorf and FailNow
// calls without aborting the enclosing test.
type recordingT struct {
	helperCalls int
	errors      []string
	aborted     bool
}

func (r *recordingT) Helper() { r.helperCalls++ }

func (r *recordingT) Errorf(format string, args ...any) {
	r.errors = append(r.errors, fmt.Sprintf(format, args...))
}

func (r *recordingT) FailNow() {
	r.aborted = true
	runtime.Goexit()
}

// runMarginalGrowth executes assertMarginalGrowth in its own goroutine so
// FailNow's runtime.Goexit unwinds only that goroutine.
func runMarginalGrowth(sizes, counts [3]int, what string) *recordingT {
	recorder := &recordingT{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		costtest.AssertMarginalGrowthOn(recorder, sizes, counts, what)
	}()
	<-done
	return recorder
}

// TestAssertMarginalGrowth_AdmitsLinearGrowth exercises the exported entry
// point directly on linear counts with a fixed overhead.
func TestAssertMarginalGrowth_AdmitsLinearGrowth(t *testing.T) {
	t.Parallel()
	costtest.AssertMarginalGrowth(t, [3]int{100, 200, 400}, [3]int{120, 220, 420}, "the lookups")
}

// TestAssertMarginalGrowth_ChecksBothPreconditionAndRatio pins every branch:
// linear growth and the exact 2.5x ceiling pass; a flat or shrinking first step
// aborts at the require precondition; a step exceeding 2.5x records an error
// without aborting.
func TestAssertMarginalGrowth_ChecksBothPreconditionAndRatio(t *testing.T) {
	t.Parallel()
	sizes := [3]int{100, 200, 400}
	for _, tc := range []struct {
		name        string
		counts      [3]int
		wantErrors  int
		wantAborted bool
	}{
		{"linear growth with fixed overhead", [3]int{150, 250, 450}, 0, false},
		{"exact 2.5x marginal growth ceiling", [3]int{10, 20, 45}, 0, false},
		{"flat first step aborts precondition", [3]int{50, 50, 50}, 1, true},
		{"shrinking first step aborts precondition", [3]int{60, 50, 70}, 1, true},
		{"just over 2.5x fails assertion", [3]int{10, 20, 46}, 1, false},
		{"quadratic growth fails assertion", [3]int{100, 400, 1600}, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			recorder := runMarginalGrowth(sizes, tc.counts, "the lookups")
			assert.Positive(t, recorder.helperCalls)
			assert.Equal(t, tc.wantAborted, recorder.aborted)
			require.Len(t, recorder.errors, tc.wantErrors)
			if tc.wantErrors > 0 {
				assert.Contains(t, recorder.errors[0], "the lookups")
			}
		})
	}
}
