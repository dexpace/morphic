// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package main

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

func TestCompilerSettings_SetCollectsPairs(t *testing.T) {
	t.Parallel()
	got := compilerSettings{}
	require.NoError(t, got.set("grouping=path-prefix"))
	require.NoError(t, got.set("overlay=patch.yaml"))
	// A value may carry the separator; only the first one splits the pair.
	require.NoError(t, got.set("note=a=b"))
	// An empty value is a value, not an absent setting: the compiler decides
	// whether it can use one.
	require.NoError(t, got.set("quiet="))

	assert.Equal(t, compilerSettings{
		"grouping": "path-prefix",
		"overlay":  "patch.yaml",
		"note":     "a=b",
		"quiet":    "",
	}, got)
}

func TestCompilerSettings_SetRefusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, raw, wantErr string
	}{
		{"no separator", "grouping", `invalid compiler option "grouping": expected key=value`},
		{"empty name", "=tags", `empty option name in "=tags"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := compilerSettings{}.set(tc.raw)
			require.Error(t, err)
			assert.EqualError(t, err, tc.wantErr)
		})
	}

	repeated := compilerSettings{}
	require.NoError(t, repeated.set("grouping=tags"))
	err := repeated.set("grouping=path-prefix")
	require.Error(t, err, "one of the two values would win with nothing to say which")
	assert.EqualError(t, err, `option "grouping" set more than once`)
	assert.Equal(t, "tags", repeated["grouping"], "the refused value must not land")
}

// TestRepeated_SetKeepsValuesAsTyped pins that a repeatable flag judges no
// value: a repeat and an empty one both reach the engine, which owns what they
// mean.
func TestRepeated_SetKeepsValuesAsTyped(t *testing.T) {
	t.Parallel()

	var got []string
	value := repeated(&got, "name")
	assert.Equal(t, "name", value.Type())
	assert.Empty(t, value.String(), "a flag never given has no default to show")
	for _, name := range []string{"validate", "validate", ""} {
		require.NoError(t, value.Set(name))
	}

	assert.Empty(t, cmp.Diff([]string{"validate", "validate", ""}, got))
	assert.Equal(t, "validate validate ", value.String())
}

// flagCase is one value a flag reads or refuses: refused is the text of the
// refusal, "" for a value the flag takes.
type flagCase struct {
	raw, refused string
}

// checkFlagValue sets a fresh value of the flag each of cases names, holding
// one it takes to rendering as typed, and one it refuses to its refusal and to
// leaving the flag as it was.
func checkFlagValue(t *testing.T, fresh func() flagValue, typeName string, cases []flagCase) {
	t.Helper()
	assert.Equal(t, typeName, fresh().Type())
	for _, tc := range cases {
		value := fresh()
		before := value.String()
		err := value.Set(tc.raw)
		if tc.refused == "" {
			require.NoError(t, err, "%q", tc.raw)
			assert.Equal(t, tc.raw, value.String())
			continue
		}
		require.Error(t, err, "%q", tc.raw)
		assert.Contains(t, err.Error(), tc.refused)
		assert.Equal(t, before, value.String(), "a refused %q leaves the flag as it was", tc.raw)
	}
}

// TestParseFormat_ReadsEachFormat pins the formats --diagnostics-format
// takes, as literal text, and the refusal of any other, the empty string among
// them.
func TestParseFormat_ReadsEachFormat(t *testing.T) {
	t.Parallel()
	checkFlagValue(t, func() flagValue { return parsed(new(formatText), "format", parseFormat) }, "format", []flagCase{
		{"text", ""}, {"json", ""},
		{"xml", `"xml" is no diagnostics format (known: text, json)`},
		{"", `"" is no diagnostics format`},
	})
}

// TestParseSeverity_ReadsEachSeverity pins the severities --min-severity
// takes, and the refusal of what names none, a threshold's none and the empty
// string among them.
func TestParseSeverity_ReadsEachSeverity(t *testing.T) {
	t.Parallel()
	checkFlagValue(t, func() flagValue { return parsed(new(ir.SeverityInfo), "severity", parseSeverity) }, "severity", []flagCase{
		{"error", ""}, {"warning", ""}, {"info", ""},
		{"fatal", `invalid severity "fatal" (known: error, warning, info)`},
		{"none", `invalid severity "none"`},
		{"", `invalid severity ""`},
	})
}

// TestParseCount_ReadsACount pins the counts
// --diagnostics-limit takes, zero among them, and the refusal of what
// is no count of 0 or more.
func TestParseCount_ReadsACount(t *testing.T) {
	t.Parallel()
	checkFlagValue(t, func() flagValue { return parsed(new(3), "count", parseCount) }, "count", []flagCase{
		{"0", ""}, {"1", ""}, {"250", ""},
		{"-1", `want a count of 0 or more, got "-1"`},
		{"all", `got "all"`},
		{"", `got ""`},
	})
}

// TestRun_FindingsFlagsRefuseABadValue pins a bad value of each flag as a
// misuse, exit 2, before anything is read.
func TestRun_FindingsFlagsRefuseABadValue(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"--diagnostics-format", "xml"}, {"--min-severity", "fatal"}, {"--diagnostics-limit", "-1"}} {
		t.Run(args[0], func(t *testing.T) {
			t.Parallel()
			code, stdout, stderr := runCommand(t, append([]string{"validate", specFile(t)}, args...)...)
			assert.Equal(t, exitFailure, code)
			assert.Empty(t, stdout)
			assert.Contains(t, stderr, `invalid argument "`+args[1]+`" for "`+args[0]+`"`)
		})
	}
}
