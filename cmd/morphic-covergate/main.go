// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package main

import (
	"cmp"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"

	"golang.org/x/tools/cover"
)

// maxReported bounds the failure listing unless -all is given: a broken build
// can leave hundreds of uncovered blocks, and the first screenful is what gets
// read.
const maxReported = 25

const usage = "usage: morphic-covergate [-all] <profile>"

// osExit is os.Exit, a package var so tests can drive main without terminating
// the test process.
var osExit = os.Exit

func main() {
	osExit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run judges the profile args names after its flags and returns the process
// exit code. Every verdict goes to stdout, so a caller capturing only stdout
// still learns why the gate stopped.
func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("morphic-covergate", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	listAll := flags.Bool("all", false, "")
	if err := flags.Parse(args); err != nil {
		emitf(stderr, "morphic-covergate: %v\n%s\n", err, usage)
		return 2
	}
	if flags.NArg() != 1 {
		emitf(stderr, "%s\n", usage)
		return 2
	}
	profilePath := flags.Arg(0)
	// ParseProfiles refuses a missing "mode:" header, a malformed line and a
	// block whose copies disagree on its statement count, and merges the copies
	// of every other block, summing their counts. It sorts on a block's start
	// alone, so copies of blocks sharing a start may stay unmerged. That can
	// only fail the gate, never hide a gap, and no profile from go test has
	// been seen to hold such blocks.
	profiles, err := cover.ParseProfiles(profilePath)
	if err != nil {
		emitf(stdout, "COVERAGE FAIL: read profile %s: %v\n", profilePath, err)
		return 1
	}
	return evaluateCoverage(stdout, collectCoverage(profiles), *listAll)
}

// gap is a block no test ran.
type gap struct {
	file  string
	block cover.ProfileBlock
}

// coverageStats is what a profile says about the statements it records.
type coverageStats struct {
	total, missed int
	gaps          []gap
}

// collectCoverage counts the statements in profiles, and lists the blocks no
// test ran in file and then position order, so a failure reads the same on
// every run. A block with no statements is skipped: go emits one for an empty
// body, such as an unreached "case x:", and it cannot be uncovered.
func collectCoverage(profiles []*cover.Profile) coverageStats {
	var stats coverageStats
	for _, p := range profiles {
		for _, b := range p.Blocks {
			if b.NumStmt == 0 {
				continue
			}
			stats.total += b.NumStmt
			if b.Count == 0 {
				stats.missed += b.NumStmt
				stats.gaps = append(stats.gaps, gap{file: p.FileName, block: b})
			}
		}
	}
	slices.SortFunc(stats.gaps, func(a, b gap) int {
		return cmp.Or(cmp.Compare(a.file, b.file),
			cmp.Compare(a.block.StartLine, b.block.StartLine),
			cmp.Compare(a.block.StartCol, b.block.StartCol))
	})
	return stats
}

// evaluateCoverage writes the gate's judgement of stats and returns the exit
// code. A profile recording no statements fails: it is what a run that
// measured nothing leaves. The listing stops at maxReported blocks unless
// listAll is set.
func evaluateCoverage(w io.Writer, stats coverageStats, listAll bool) int {
	if stats.total == 0 {
		emitf(w, "COVERAGE FAIL: the profile records no statements\n")
		return 1
	}
	if stats.missed == 0 {
		emitf(w, "Coverage gate passed: all %d statements covered.\n", stats.total)
		return 0
	}
	listed := stats.gaps
	if !listAll {
		listed = listed[:min(len(listed), maxReported)]
	}
	for _, gap := range listed {
		b := gap.block
		emitf(w, "COVERAGE FAIL: %s:%d.%d,%d.%d (%d statement(s) uncovered)\n",
			gap.file, b.StartLine, b.StartCol, b.EndLine, b.EndCol, b.NumStmt)
	}
	if more := len(stats.gaps) - len(listed); more > 0 {
		emitf(w, "  ... and %d more uncovered block(s)\n", more)
	}
	emitf(w, "Coverage gate failed: %d of %d statements uncovered; 100%% is required.\n", stats.missed, stats.total)
	return 1
}

// emitf writes a formatted message to w; write errors on a human-facing stream
// are unactionable and deliberately discarded.
func emitf(w io.Writer, format string, args ...any) {
	_, _ = fmt.Fprintf(w, format, args...)
}
