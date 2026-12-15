// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package rfc3339

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestIsOffset_ReadsTheGrammar pins the offset grammar on its own terms. A
// text reaches it only through Parses, whose time.Parse also refuses a
// non-digit offset, so no test of Parses fails when isOffset reads a byte that
// is no digit as a number.
func TestIsOffset_ReadsTheGrammar(t *testing.T) {
	t.Parallel()
	for offset, want := range map[string]bool{
		"Z": true, "z": true, "+00:00": true, "-23:59": true,
		"+24:00": false, "+05:60": false,
		"+0a:30": false, "+a0:30": false, "+05:3a": false, "+05:a0": false,
		"*05:30": false, "+05-30": false, "+0530": false, "05:30": false, "": false,
	} {
		assert.Equal(t, want, isOffset(offset), "%q", offset)
	}
}

// TestClockShape_ReadsTheGrammar pins clockShape on its own terms, separate
// from time.Parse: the hh:mm:ss separators and digits, a dot requiring at
// least one fractional digit, and the presence or absence of an offset.
func TestClockShape_ReadsTheGrammar(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		text   string
		offset bool
		want   bool
	}{
		{"plain clock without offset", "12:00:00", false, true},
		{"clock with fraction without offset", "12:00:00.5", false, true},
		{"clock with long fraction without offset", "12:00:00.123456789", false, true},
		{"trailing dot with no fraction digits", "12:00:00.", false, false},
		{"comma fraction without offset", "12:00:00,5", false, false},
		{"unexpected Z offset", "12:00:00Z", false, false},
		{"unexpected numeric offset", "12:00:00+00:00", false, false},
		{"too short", "12:00:0", false, false},
		{"missing first colon", "12-00:00", false, false},
		{"missing second colon", "12:00-00", false, false},
		{"non-digit in hour", "1a:00:00", false, false},
		{"non-digit in minute", "12:a0:00", false, false},
		{"non-digit in second", "12:00:0a", false, false},
		{"trailing letter after fraction", "12:00:00.5a", false, false},
		{"clock with Z offset", "12:00:00Z", true, true},
		{"clock with lower case z offset", "12:00:00z", true, true},
		{"clock with numeric offset", "12:00:00+00:00", true, true},
		{"clock with fraction and Z offset", "12:00:00.5Z", true, true},
		{"clock with fraction and numeric offset", "12:00:00.5+00:00", true, true},
		{"dot without digits when offset required", "12:00:00.", true, false},
		{"dot without digits before Z offset", "12:00:00.Z", true, false},
		{"dot without digits before numeric offset", "12:00:00.+00:00", true, false},
		{"missing offset when required", "12:00:00", true, false},
		{"invalid offset hour", "12:00:00+24:00", true, false},
		{"comma fraction with offset", "12:00:00,5Z", true, false},
	} {
		assert.Equal(t, tc.want, clockShape(tc.text, tc.offset), "%s: %q (offset=%v)", tc.name, tc.text, tc.offset)
	}
}
