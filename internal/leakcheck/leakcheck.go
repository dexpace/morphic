// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package leakcheck

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"runtime/pprof"
)

// goroutineLeakProfile is the name Go 1.27's runtime/pprof registers its
// leak-detecting profile under.
const goroutineLeakProfile = "goroutineleak"

// debugLevel is the WriteTo debug argument. 1 symbolizes each stack frame to a
// function name and source line, which is what lets a failure name the test
// that started the leaked goroutine; 0 would emit the binary pprof format
// instead.
const debugLevel = 1

// forcedExitCode replaces a zero exit code when the leak check itself is what
// failed: returning 0 in that case would report the run clean when it was not.
const forcedExitCode = 1

// Runner is the subset of *testing.M that Main needs. *testing.M satisfies it.
type Runner interface {
	// Run runs the test binary's tests and returns the process exit code
	// testing.M itself would return.
	Run() int
}

// Main runs runner and fails the process if doing so leaves a goroutine behind.
// A package whose tests start a goroutine calls it from a TestMain in place of
// running runner.Run() directly:
//
//	func TestMain(runner *testing.M) { leakcheck.Main(runner) }
//
// Main's body is exactly one statement so that its coverage counter is recorded
// the instant it is entered — before runner.Run() runs to completion and writes
// the coverage profile, which is otherwise a trap: anything a test binary
// executes only after runner.Run() returns is invisible to that profile, and
// the gate this repo runs treats one uncovered statement as a failure.
func Main(runner Runner) {
	os.Exit(evaluateExitCode(runner.Run(), pprofLookup, os.Stderr))
}

// profile is the subset of *pprof.Profile that evaluateExitCode reads. A small
// consumer-defined interface takes the place of *pprof.Profile itself because
// nothing outside runtime/pprof can construct one carrying a chosen sample
// count, which is what evaluateExitCode's own tests need in order to drive
// every branch without an actual leaked goroutine.
type profile interface {
	// Count reports how many stacks the profile currently holds.
	Count() int
	// WriteTo writes the profile to w. For the goroutineleak profile
	// specifically, every call first runs the leak-detecting GC cycle that
	// makes a subsequent Count accurate.
	WriteTo(w io.Writer, debug int) error
}

// pprofLookup adapts pprof.Lookup to the profile interface, returning a
// genuinely nil profile for a name nothing has registered.
//
// Returning pprof.Lookup's result directly would instead hand back a non-nil
// profile interface wrapping a nil *pprof.Profile — a classic Go trap — and
// evaluateExitCode's own nil check cannot see through that: it would go
// on to call WriteTo on a nil receiver instead of failing loudly.
func pprofLookup(name string) profile {
	p := pprof.Lookup(name)
	if p == nil {
		return nil
	}
	return p
}

// evaluateExitCode turns code, m.Run()'s own exit code, into the leak-checked
// one: unchanged when the run left no goroutine behind, non-zero otherwise,
// with a leak's stacks and a one-line summary written to w. lookup and w are
// parameters, rather than pprof.Lookup and os.Stderr read directly, so the unit
// tests can drive every branch — profile absent, a write failure, zero leaks,
// and one or more leaks — without an actual leaked goroutine.
func evaluateExitCode(code int, lookup func(string) profile, w io.Writer) int {
	leakProfile := lookup(goroutineLeakProfile)
	if leakProfile == nil {
		_, _ = fmt.Fprintf(w, "leakcheck: %q profile not registered (needs Go 1.27+); "+
			"failing because the leak check itself could not run\n", goroutineLeakProfile)
		return forcedCode(code)
	}

	// WriteTo runs the leak-detecting GC cycle as a side effect, which is what
	// makes the Count below accurate. It is buffered rather than written
	// straight to w so that a clean run — the common case — prints nothing.
	var stacks bytes.Buffer
	if err := leakProfile.WriteTo(&stacks, debugLevel); err != nil {
		_, _ = fmt.Fprintf(w, "leakcheck: writing %q profile: %v; "+
			"failing because the leak check itself could not run\n", goroutineLeakProfile, err)
		return forcedCode(code)
	}

	if n := leakProfile.Count(); n > 0 {
		_, _ = fmt.Fprintf(w, "leakcheck: %d leaked goroutine(s)\n", n)
		_, _ = w.Write(stacks.Bytes())
		return forcedCode(code)
	}
	return code
}

// forcedCode returns code unchanged when it already reports failure, and
// forcedExitCode otherwise. The leak check must never turn a real failure back
// into a pass by returning 0, and must never report a leak as one either.
func forcedCode(code int) int {
	if code != 0 {
		return code
	}
	return forcedExitCode
}
