// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/ir"
)

func number(s string) ir.Value      { return ir.Value{Kind: ir.ValueNumber, Number: ir.BigVal(s)} }
func stringValue(s string) ir.Value { return ir.Value{Kind: ir.ValueString, String: s} }

// TestAdmitsFormat_JudgesTimeAsAFullTime pins the boundary of the one format
// judged by name: time, RFC 3339's full-time, which carries the offset the time
// kind refuses. Any other name, a table format's among them, is held by
// nothing, and time is held only while the table pairs it with no kind.
func TestAdmitsFormat_JudgesTimeAsAFullTime(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		format       string
		v            ir.Value
		admits, held bool
	}{
		{"a Z offset", "time", stringValue("23:59:59Z"), true, true},
		{"a fraction and a numeric offset", "time", stringValue("23:59:59.5+01:00"), true, true},
		{"a lower case z", "time", stringValue("23:59:59z"), true, true},
		{"the widest offset", "time", stringValue("23:59:59-23:59"), true, true},
		{"no offset", "time", stringValue("23:59:59"), false, true},
		{"a date before it", "time", stringValue("2024-01-01T23:59:59Z"), false, true},
		{"a comma fraction", "time", stringValue("23:59:59,5Z"), false, true},
		{"an empty fraction", "time", stringValue("23:59:59.Z"), false, true},
		{"an offset hour of 24", "time", stringValue("23:59:59+24:00"), false, true},
		{"an offset minute of 60", "time", stringValue("23:59:59+05:60"), false, true},
		{"an offset with no colon", "time", stringValue("23:59:59+0500"), false, true},
		{"an hour of 24", "time", stringValue("24:00:00Z"), false, true},
		{"a leap second", "time", stringValue("23:59:60Z"), true, true},
		{"a leap second behind UTC", "time", stringValue("15:59:60-08:00"), true, true},
		{"a leap second at the wrong minute", "time", stringValue("23:58:60Z"), false, true},
		{"a second of 61", "time", stringValue("23:59:61Z"), false, true},
		{"a number", "time", number("1"), false, true},
		{"a symbol spelling one", "time", ir.Value{Kind: ir.ValueSymbol, String: "23:59:59Z"}, false, true},
		{"a table format", "date-time", stringValue("2024-01-01T23:59:59Z"), false, false},
		{"a format with no grammar here", "email", stringValue("a@b.c"), false, false},
		{"time in another case", "Time", stringValue("23:59:59Z"), false, false},
	} {
		admits, held := admitsFormat(tc.format, tc.v)
		assert.Equal(t, tc.admits, admits, "%s: %s of %v", tc.name, tc.format, tc.v)
		assert.Equal(t, tc.held, held, "%s: whether %s is held", tc.name, tc.format)
	}
	_, paired := typeformat.Lookup("string/time")
	assert.False(t, paired, "a held format the table pairs with a kind would have two judges")
}

// TestAdmitsFormat_SharesNoStringWithAKind pins what formatAgainst assumes:
// no value of a string-format kind is a time, and no time is a value of one.
// Each sample is a value of the kind or format it is listed under, so a kind
// that comes to admit a time, or a time that a kind admits, fails here, and so
// does a string-format kind ir declares with no sample listed.
func TestAdmitsFormat_SharesNoStringWithAKind(t *testing.T) {
	t.Parallel()
	times := []string{"23:59:59Z", "23:59:59.5+01:00", "15:59:60-08:00", "00:00:00z"}
	samples := map[ir.PrimitiveKind][]string{
		ir.PrimitiveDate:           {"2024-02-29"},
		ir.PrimitiveTime:           {"23:59:59", "23:59:60.5"},
		ir.PrimitiveDatetime:       {"2024-02-29T23:59:59", "2024-02-29t23:59:59.5"},
		ir.PrimitiveDatetimeOffset: {"2024-02-29T23:59:59Z", "2016-12-31T23:59:60Z"},
		ir.PrimitiveDuration:       {"P1D", "PT12H"},
		ir.PrimitiveUUID:           {"00000000-0000-0000-0000-000000000000"},
		ir.PrimitiveURL:            {"urn:t:23:59:59Z", "http://h/23:59:59Z"},
	}
	all := slices.Clone(times)
	for primitiveKind, ss := range samples {
		for _, s := range ss {
			require.True(t, ir.PrimitiveAdmits(primitiveKind, stringValue(s)), "%q is a value of %s", s, primitiveKind)
		}
		all = append(all, ss...)
	}
	for _, s := range times {
		admits, _ := admitsFormat("time", stringValue(s))
		require.True(t, admits, "%q is a time", s)
	}

	pkg, err := decls.Load("github.com/dexpace/morphic/ir")
	require.NoError(t, err)
	consts, err := pkg.StringConsts("PrimitiveKind")
	require.NoError(t, err)
	for _, declaredConst := range consts {
		primitiveKind := ir.PrimitiveKind(declaredConst.Value)
		if primitiveKind == ir.PrimitiveBytes || typeformat.Relate(primitiveKind, ir.PrimitiveString) != typeformat.ANarrower {
			continue
		}
		assert.NotEmpty(t, samples[primitiveKind], "%s refines string and has no sample", primitiveKind)
		for _, s := range all {
			inTime, _ := admitsFormat("time", stringValue(s))
			assert.False(t, inTime && ir.PrimitiveAdmits(primitiveKind, stringValue(s)), "%q is both a time and a value of %s", s, primitiveKind)
		}
	}
}

// TestDecimalOf_DeclinesWhatIsNoReadableNumber pins that a value with no number
// to read is declined rather than read as zero: a literal outside the grammar, one
// past the exponent range a BigVal holds, and a value that is no number at all.
func TestDecimalOf_DeclinesWhatIsNoReadableNumber(t *testing.T) {
	t.Parallel()
	for _, value := range []ir.Value{number("1p4"), number("1e1000000000000000000"), stringValue("1")} {
		_, ok := decimalOf(value)

		assert.False(t, ok, "%v", value)
	}

	decimal, ok := decimalOf(number("1e1000001"))
	assert.True(t, ok)
	assert.Equal(t, int64(1000001), decimal.Exponent())
}

// TestInRange_DeclinesABoundThatReadsAsNoNumber pins the second half of the
// judge: a range whose end is no number admits nothing, where reading it as zero
// would admit everything above it.
func TestInRange_DeclinesABoundThatReadsAsNoNumber(t *testing.T) {
	t.Parallel()
	assert.True(t, inRange(number("5"), "0", "10"))
	assert.False(t, inRange(number("5"), "1p4", "10"), "a low end outside the grammar")
	assert.False(t, inRange(number("5"), "0", "1p4"), "a high end outside the grammar")
	assert.False(t, inRange(number("-1"), "-5", "1p4"), "a high end that would read as zero, above this value")
}
