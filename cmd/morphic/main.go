// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
)

// osExit is os.Exit, a package var so tests can drive main without terminating
// the test process.
var osExit = os.Exit

// main runs the CLI under a context the first stop signal cancels, and exits
// with the signals still caught: one that comes after the run has returned is
// too late to stop it, and must not end the process by its default action
// either. The deferred stop runs only when osExit returns, as a test's does.
func main() {
	ctx, stop := watchSignals(context.Background(), catchable(stopSignals()))
	defer stop()
	osExit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// run builds the command tree, executes it against args under ctx and returns
// the process exit code. It exists so tests can drive the CLI without a
// subprocess; only main calls os.Exit.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return execute(ctx, newRootCmd(), args, stdout, stderr)
}

// execute runs root against args under ctx, reports what ended the run, and
// returns its exit code. args is copied and never nil: handed a nil slice,
// cobra runs os.Args[1:] instead. They are ordered and checked before cobra
// parses anything (commandFirst, misreadDashes).
//
// A run that failed once ctx had ended was stopped, whatever the command made
// of seeing it, and fails with what ended ctx as its reason (stopped). Every
// check of ctx fails a run that finds it ended, so one that finished checked it
// last before it ended: its output is whole, and ctx changes nothing.
func execute(ctx context.Context, root *cobra.Command, args []string, stdout, stderr io.Writer) int {
	// cobra adds the help and completion commands as it executes, too late for
	// commandFirst and misreadDashes to find them.
	root.InitDefaultHelpCmd()
	root.InitDefaultCompletionCmd()
	args = append([]string{}, commandFirst(root, args)...)
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)

	err := misreadDashes(root, args)
	if err == nil {
		err = root.ExecuteContext(ctx)
	}
	if ctx.Err() != nil && !finished(err) {
		err = failure(stopped(ctx, err))
	}
	reportError(stderr, err)
	return exitCode(err)
}

// stopped returns the error of a run that failed with err once ctx had ended:
// what ended ctx, and nothing of err but where it left generate's writes, the
// one output a stop can leave part-written.
func stopped(ctx context.Context, err error) error {
	if unfinished, ok := errors.AsType[*unfinishedWritesError](err); ok {
		return fmt.Errorf("stopped: %w; %s", context.Cause(ctx), unfinished.stoppedAt())
	}
	return fmt.Errorf("stopped: %w", context.Cause(ctx))
}

// emitf writes a formatted line to w. Write errors on a human-facing stream are
// unactionable, so they are deliberately discarded.
func emitf(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}
