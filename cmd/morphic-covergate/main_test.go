// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/cover"
)

// judge writes profile to a file, runs the gate over it after flags, and
// returns the exit code and stdout. Nothing but a usage error may reach stderr.
func judge(t *testing.T, profile string, flags ...string) (int, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cover.out")
	require.NoError(t, os.WriteFile(path, []byte(profile), 0o600))
	var stdout, stderr bytes.Buffer
	code := run(slices.Concat(flags, []string{path}), &stdout, &stderr)
	assert.Empty(t, stderr.String())
	return code, stdout.String()
}

// TestRun_JudgesAProfile drives the gate over profiles a real suite rarely or
// never writes: repeated blocks, copies that disagree, and files that are empty
// or malformed. Each is a shape the merge or a refusal exists for, and is judged
// alike with -all, which only lifts the listing's bound.
func TestRun_JudgesAProfile(t *testing.T) {
	t.Parallel()
	const head = "mode: atomic\n"
	tests := []struct {
		name    string
		profile string
		want    int
		holds   []string
		lacks   []string
	}{
		{"one covered block", head + "x/a.go:1.1,2.2 1 1\n", 0,
			[]string{"Coverage gate passed: all 1 statements covered."}, nil},
		{"a repeated block counts once", head + "x/a.go:1.1,2.2 3 1\nx/a.go:1.1,2.2 3 1\n" +
			"x/a.go:1.1,2.2 3 1\nx/b.go:5.1,6.2 2 4\n", 0,
			[]string{"Coverage gate passed: all 5 statements covered."}, nil},
		{"a copy that ran covers the block", head + "x/a.go:1.1,2.2 3 0\nx/a.go:1.1,2.2 3 2\n", 0,
			[]string{"Coverage gate passed: all 3 statements covered."}, nil},
		{"copies that never ran stay uncovered", head + "x/a.go:1.1,2.2 3 0\nx/a.go:1.1,2.2 3 0\n", 1,
			[]string{"COVERAGE FAIL: x/a.go:1.1,2.2 (3 statement(s) uncovered)",
				"Coverage gate failed: 3 of 3 statements uncovered; 100% is required."}, nil},
		{"blocks of one file are told apart", head + "x/a.go:1.1,2.2 1 1\nx/a.go:3.1,4.2 1 0\n", 1,
			[]string{"COVERAGE FAIL: x/a.go:3.1,4.2 (1 statement(s) uncovered)",
				"Coverage gate failed: 1 of 2 statements uncovered; 100% is required."},
			[]string{"x/a.go:1.1,2.2"}},
		{"an empty-bodied block is not listed", head + "x/a.go:1.1,2.2 5 0\nx/b.go:9.1,9.9 0 0\n", 1,
			[]string{"COVERAGE FAIL: x/a.go:1.1,2.2 (5 statement(s) uncovered)",
				"Coverage gate failed: 5 of 5 statements uncovered; 100% is required."},
			[]string{"x/b.go", "more uncovered"}},
		{"copies disagreeing on statements are refused", head + "x/a.go:1.1,2.2 3 1\nx/a.go:1.1,2.2 4 1\n", 1,
			[]string{"COVERAGE FAIL: read profile", "inconsistent NumStmt"}, []string{"Coverage gate"}},
		{"a missing header is refused", "x/a.go:1.1,2.2 5 0\nx/b.go:1.1,2.2 5 1\n", 1,
			[]string{"COVERAGE FAIL: read profile", "bad mode line"}, []string{"Coverage gate"}},
		{"a short line is refused", head + "x/a.go:1.1,2.2 5\n", 1,
			[]string{"COVERAGE FAIL: read profile", "doesn't match expected format"}, []string{"Coverage gate"}},
		{"a header alone records nothing", head, 1,
			[]string{"COVERAGE FAIL: the profile records no statements"}, nil},
		{"an empty file records nothing", "", 1,
			[]string{"COVERAGE FAIL: the profile records no statements"}, nil},
		{"empty-bodied blocks alone record nothing", head + "x/a.go:1.1,2.2 0 0\n", 1,
			[]string{"COVERAGE FAIL: the profile records no statements"}, nil},
	}
	for _, testCase := range tests {
		for _, flags := range [][]string{nil, {"-all"}} {
			t.Run(fmt.Sprintf("%s %q", testCase.name, flags), func(t *testing.T) {
				t.Parallel()
				code, stdout := judge(t, testCase.profile, flags...)
				assert.Equal(t, testCase.want, code, stdout)
				for _, text := range testCase.holds {
					assert.Contains(t, stdout, text)
				}
				for _, text := range testCase.lacks {
					assert.NotContains(t, stdout, text)
				}
			})
		}
	}
}

// TestRun_BoundsTheListing holds the failure listing to its first maxReported
// blocks by position, then a count of the rest, and with -all to every block
// and no count. The sizes straddle the bound, where the count line starts, and
// each output is compared whole. Past ten blocks a textual order would list
// line 10 before line 2.
func TestRun_BoundsTheListing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		flags  []string
		gaps   int
		listed int // blocks the listing names
	}{
		{"below the bound", nil, maxReported - 1, maxReported - 1},
		{"at the bound", nil, maxReported, maxReported},
		{"one past the bound", nil, maxReported + 1, maxReported},
		{"well past the bound", nil, 2 * maxReported, maxReported},
		{"below the bound, all", []string{"-all"}, maxReported - 1, maxReported - 1},
		{"at the bound, all", []string{"-all"}, maxReported, maxReported},
		{"one past the bound, all", []string{"-all"}, maxReported + 1, maxReported + 1},
		{"well past the bound, all", []string{"-all"}, 2 * maxReported, 2 * maxReported},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			var profile, want strings.Builder
			profile.WriteString("mode: atomic\n")
			for line := 1; line <= testCase.gaps; line++ {
				fmt.Fprintf(&profile, "x/c.go:%d.1,%d.9 1 0\n", line, line)
				if line <= testCase.listed {
					fmt.Fprintf(&want, "COVERAGE FAIL: x/c.go:%d.1,%d.9 (1 statement(s) uncovered)\n", line, line)
				}
			}
			if over := testCase.gaps - testCase.listed; over > 0 {
				fmt.Fprintf(&want, "  ... and %d more uncovered block(s)\n", over)
			}
			fmt.Fprintf(&want, "Coverage gate failed: %d of %d statements uncovered; 100%% is required.\n", testCase.gaps, testCase.gaps)

			code, stdout := judge(t, profile.String(), testCase.flags...)

			assert.Equal(t, 1, code)
			assert.Equal(t, want.String(), stdout)
		})
	}
}

// TestTallyOf_ListsGapsInFileThenPositionOrder gives tallyOf profiles out of
// order. ParseProfiles happens to sort what it returns, so only a direct call
// shows that the listing's order is the gate's own rather than borrowed.
func TestTallyOf_ListsGapsInFileThenPositionOrder(t *testing.T) {
	t.Parallel()
	block := func(line, col int) cover.ProfileBlock {
		return cover.ProfileBlock{StartLine: line, StartCol: col, EndLine: line, EndCol: col + 1, NumStmt: 1}
	}
	profiles := []*cover.Profile{
		{FileName: "x/b.go", Blocks: []cover.ProfileBlock{block(1, 1)}},
		{FileName: "x/a.go", Blocks: []cover.ProfileBlock{block(9, 1), block(2, 5), block(2, 1)}},
	}

	got := tallyOf(profiles)

	positions := make([]string, 0, len(got.gaps))
	for _, gap := range got.gaps {
		positions = append(positions, fmt.Sprintf("%s:%d.%d", gap.file, gap.block.StartLine, gap.block.StartCol))
	}
	assert.Equal(t, []string{"x/a.go:2.1", "x/a.go:2.5", "x/a.go:9.1", "x/b.go:1.1"}, positions)
	assert.Equal(t, 4, got.total)
	assert.Equal(t, 4, got.missed)
}

func TestRun_UnreadableProfileFails(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "absent.out")
	var stdout, stderr bytes.Buffer

	assert.Equal(t, 1, run([]string{path}, &stdout, &stderr))
	assert.Contains(t, stdout.String(), "COVERAGE FAIL: read profile "+path)
	assert.Empty(t, stderr.String())
}

// TestRun_RefusesAnythingButOneProfile refuses each argument list but a
// profile after optional flags. A flag after the profile is a second argument,
// as the flag package stops at the first that is not a flag.
func TestRun_RefusesAnythingButOneProfile(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args []string
		why  string // the refusal's line before the usage, empty when there is none
	}{
		{nil, ""},
		{[]string{"a.out", "b.out"}, ""},
		{[]string{"-all"}, ""},
		{[]string{"a.out", "-all"}, ""},
		{[]string{"-all", "a.out", "b.out"}, ""},
		{[]string{"-every", "a.out"}, "morphic-covergate: flag provided but not defined: -every\n"},
		{[]string{"-all=maybe", "a.out"}, `morphic-covergate: invalid boolean value "maybe" for -all: parse error` + "\n"},
		{[]string{"-h"}, "morphic-covergate: flag: help requested\n"},
	}
	for _, testCase := range tests {
		var stdout, stderr bytes.Buffer
		assert.Equal(t, 2, run(testCase.args, &stdout, &stderr), "args %q", testCase.args)
		assert.Equal(t, testCase.why+usage+"\n", stderr.String(), "args %q", testCase.args)
		assert.Empty(t, stdout.String(), "args %q", testCase.args)
	}
}

// TestMain_ExitsWithRunsCodeInItsOwnWordsAlone drives main as a process runs
// it and reads the process's stderr whole. The flag package writes its own
// message and usage there, not to run's writer, so only this reading sees them
// beside run's refusal.
func TestMain_ExitsWithRunsCodeInItsOwnWordsAlone(t *testing.T) {
	originalArgs, originalExit, originalStderr := os.Args, osExit, os.Stderr
	t.Cleanup(func() { os.Args, osExit, os.Stderr = originalArgs, originalExit, originalStderr })
	tests := []struct {
		args []string
		why  string // the refusal's line before the usage, empty when there is none
	}{
		{nil, ""},
		{[]string{"-every", "a.out"}, "morphic-covergate: flag provided but not defined: -every\n"},
	}
	for _, testCase := range tests {
		captured, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
		require.NoError(t, err)
		t.Cleanup(func() { assert.NoError(t, captured.Close()) })

		var got int
		osExit = func(code int) { got = code }
		os.Args = append([]string{"morphic-covergate"}, testCase.args...)
		os.Stderr = captured

		main()

		written, err := os.ReadFile(captured.Name())
		require.NoError(t, err)
		assert.Equal(t, 2, got, "args %q", testCase.args)
		assert.Equal(t, testCase.why+usage+"\n", string(written), "args %q", testCase.args)
	}
}
