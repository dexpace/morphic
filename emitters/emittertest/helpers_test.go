// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package emittertest_test

import (
	"flag"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// stubT is a test that records what Configure and CompareTree report to it. Its
// Fatalf returns, since neither does anything after one. A caller sets failed
// for a test that has already failed.
type stubT struct {
	fatals      []string
	errors      []string
	helperCalls int
	failed      bool
}

func (s *stubT) Helper()      { s.helperCalls++ }
func (s *stubT) Failed() bool { return s.failed }

func (s *stubT) Fatalf(format string, arguments ...any) {
	s.fatals = append(s.fatals, fmt.Sprintf(format, arguments...))
}

func (s *stubT) Errorf(format string, arguments ...any) {
	s.errors = append(s.errors, fmt.Sprintf(format, arguments...))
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
