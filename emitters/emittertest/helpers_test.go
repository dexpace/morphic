// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emittertest_test

import (
	"flag"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// abort is what recordingT.Fatalf panics with, so a test can tell the abort
// of a failed test from a fault in the helper under test.
type abort struct{}

// recordingT records what a helper reports. Fatalf aborts the helper by
// panicking with abort, which runOn recovers, so the code after the call does
// not run, as under *testing.T. Both failures mark it failed, and failed can be
// set before the call.
type recordingT struct {
	fatalf      []string
	errorf      []string
	helperCalls int
	failed      bool
}

func (r *recordingT) Helper()      { r.helperCalls++ }
func (r *recordingT) Failed() bool { return r.failed }

func (r *recordingT) Fatalf(format string, args ...any) {
	r.fatalf = append(r.fatalf, fmt.Sprintf(format, args...))
	r.failed = true
	panic(abort{})
}

func (r *recordingT) Errorf(format string, args ...any) {
	r.errorf = append(r.errorf, fmt.Sprintf(format, args...))
	r.failed = true
}

// runOn calls helper and reports whether it aborted through recordingT.Fatalf.
func runOn(helper func()) (aborted bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			if _, isAbort := recovered.(abort); !isAbort {
				panic(recovered)
			}
			aborted = true
		}
	}()
	helper()
	return false
}

// setUpdate sets -update, which irtest declares, to on until the test ends.
// A test calling it is not parallel, since the flag is shared.
func setUpdate(t *testing.T, on bool) {
	t.Helper()
	update := flag.Lookup("update")
	require.NotNil(t, update, "irtest declares -update")
	was := update.Value.String()
	require.NoError(t, update.Value.Set(fmt.Sprint(on)))
	t.Cleanup(func() { require.NoError(t, update.Value.Set(was)) })
}
