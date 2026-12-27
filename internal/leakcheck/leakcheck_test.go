// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package leakcheck_test

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/internal/leakcheck"
)

// fakeProfile is a profile whose Count and WriteTo behavior are both fixed by
// the test, which is what lets evaluateExitCode's branches be driven without
// an actual leaked goroutine.
type fakeProfile struct {
	count    int
	written  string
	writeErr error
}

func (f *fakeProfile) Count() int { return f.count }

func (f *fakeProfile) WriteTo(w io.Writer, _ int) error {
	if f.writeErr != nil {
		return f.writeErr
	}
	_, err := io.WriteString(w, f.written)
	return err
}

// lookupFake returns a lookup function that hands back profile regardless of
// the name asked for.
func lookupFake(profile leakcheck.Profile) func(string) leakcheck.Profile {
	return func(string) leakcheck.Profile { return profile }
}

func TestEvaluateExitCode_NilProfileFailsLoudlyRegardlessOfCode(t *testing.T) {
	t.Parallel()
	tests := map[string]int{"a passing run": 0, "an already-failing run": 3}
	for name, code := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			got := leakcheck.EvaluateExitCode(code, lookupFake(nil), &out)
			assert.NotZero(t, got, "an absent profile must fail loudly, never report green")
			assert.Contains(t, out.String(), "not registered")
		})
	}
}

func TestEvaluateExitCode_WriteToErrorFailsLoudly(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	wantErr := errors.New("boom")
	got := leakcheck.EvaluateExitCode(0, lookupFake(&fakeProfile{writeErr: wantErr}), &out)
	assert.NotZero(t, got, "a profile that cannot be written must fail loudly")
	assert.Contains(t, out.String(), "boom")
}

func TestEvaluateExitCode_ZeroLeaksReturnsCodeUnchangedAndPrintsNothing(t *testing.T) {
	t.Parallel()
	tests := map[string]int{"a passing run": 0, "an already-failing run": 5}
	for name, code := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			got := leakcheck.EvaluateExitCode(code, lookupFake(&fakeProfile{count: 0}), &out)
			assert.Equal(t, code, got)
			assert.Empty(t, out.String(), "a clean run must print nothing")
		})
	}
}

func TestEvaluateExitCode_LeaksArePrintedAndForceNonZero(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		code int
		want int
	}{
		{name: "a passing run", code: 0, want: leakcheck.ForcedExitCode},
		{name: "an already-failing run", code: 9, want: 9},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			prof := &fakeProfile{count: 3, written: "STACKMARKER\n"}
			got := leakcheck.EvaluateExitCode(tc.code, lookupFake(prof), &out)
			assert.Equal(t, tc.want, got)
			assert.Contains(t, out.String(), "3", "the summary must name the count")
			assert.Contains(t, out.String(), "STACKMARKER", "the stacks WriteTo wrote must be printed")
		})
	}
}

func TestForcedCode_ReturnsCodeUnlessZero(t *testing.T) {
	t.Parallel()
	assert.Equal(t, leakcheck.ForcedExitCode, leakcheck.ForcedCode(0))
	assert.Equal(t, 7, leakcheck.ForcedCode(7))
}

func TestPprofLookup_RegisteredProfileIsNonNil(t *testing.T) {
	t.Parallel()
	assert.NotNil(t, leakcheck.PprofLookup(leakcheck.GoroutineLeakProfile))
}

// TestPprofLookup_UnregisteredNameIsGenuinelyNilInterface guards the typed-nil
// trap pprofLookup's doc comment describes.
func TestPprofLookup_UnregisteredNameIsGenuinelyNilInterface(t *testing.T) {
	t.Parallel()
	got := leakcheck.PprofLookup("leakcheck-test-name-nothing-registers")
	// Equal against nil compares the interface itself, not assert.Nil: testify's
	// Nil reflects through the interface and would report this as nil even if
	// pprofLookup regressed to "return pprof.Lookup(name)" — a *pprof.Profile(nil)
	// wrapped in a non-nil profile interface, which is exactly the trap this test
	// exists to catch.
	assert.Equal(t, nil, got, "an unregistered name must yield a nil interface, not a nil *pprof.Profile in one")
}
