// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestSourceFormatAdmissions_ReadsAKeptEntryByItsKeyword pins how the fold
// reads a keyword kept verbatim with no IR home: a value of no kind the
// keyword applies to admitted, a length by a string's code points and a
// numeric bound by a number; a pattern or a format unknown; a note, a
// use-bound keyword, a kept default, the content vocabulary and an extension
// asserting nothing; and a bound that reads as no count or number, a key of
// no keyword, or a value no JSON instance spells, unknown.
func TestSourceFormatAdmissions_ReadsAKeptEntryByItsKeyword(t *testing.T) {
	t.Parallel()
	unmodeledEntry := func(value string) ir.UnmodeledEntry {
		return ir.UnmodeledEntry{Reason: ir.ReasonUnimplemented, Value: ir.RawValue(value)}
	}
	for _, tc := range []struct {
		name, key, value string
		judged           ir.Value
		want             ir.MatchResult
	}{
		{"a string within a maxLength", "openapi:maxLength", "3", stringValue("abc"), ir.MatchValid},
		{"a string past it", "openapi:maxLength", "3", stringValue("abcd"), ir.MatchInvalid},
		{"code points, not bytes", "openapi:maxLength", "1", stringValue("é"), ir.MatchValid},
		{"a string below a minLength", "openapi:minLength", "2", stringValue("a"), ir.MatchInvalid},
		{"a number beside a length", "openapi:maxLength", "1", number("123"), ir.MatchValid},
		{"a length that is no count", "openapi:maxLength", `"3"`, stringValue("abcd"), ir.MatchUnknown},
		{"a negative length", "openapi:maxLength", "-1", stringValue("a"), ir.MatchUnknown},
		{"a number at a minimum", "openapi:minimum", "5", number("5"), ir.MatchValid},
		{"a number below it", "openapi:minimum", "5", number("4"), ir.MatchInvalid},
		{"a number above a maximum", "openapi:maximum", "5", number("6"), ir.MatchInvalid},
		{"a number at an exclusive minimum", "openapi:exclusiveMinimum", "5", number("5"), ir.MatchInvalid},
		{"a number at an exclusive maximum", "openapi:exclusiveMaximum", "5", number("5"), ir.MatchInvalid},
		{"a number on a step", "openapi:multipleOf", "3", number("9"), ir.MatchValid},
		{"a number off it", "openapi:multipleOf", "3", number("10"), ir.MatchInvalid},
		{"a string beside a numeric bound", "openapi:minimum", "5", stringValue("a"), ir.MatchValid},
		{"a bound that reads as no number", "openapi:exclusiveMinimum", "true", number("1"), ir.MatchUnknown},
		{"a number that reads as no number", "openapi:minimum", "5", ir.Value{Kind: ir.ValueNumber, Number: "1p4"}, ir.MatchUnknown},
		{"a null beside a length", "openapi:maxLength", "1", ir.Value{Kind: ir.ValueNull}, ir.MatchValid},
		{"a bool beside a numeric bound", "openapi:maximum", "0", ir.Value{Kind: ir.ValueBool, Bool: true}, ir.MatchValid},
		{"an object beside a length", "openapi:minLength", "9", ir.Value{Kind: ir.ValueObject}, ir.MatchValid},
		{"a list beside an item count", "openapi:minItems", "9", ir.Value{Kind: ir.ValueList}, ir.MatchUnknown},
		{"a fraction beside a step", "openapi:multipleOf", "0.5", number("1.5"), ir.MatchValid},
		{"an infinity beside a length", "openapi:maxLength", "1", ir.Value{Kind: ir.ValueInfinity}, ir.MatchValid},
		{"a not-a-number beside a maximum", "openapi:maximum", "1", ir.Value{Kind: ir.ValueNaN}, ir.MatchUnknown},
		{"bytes beside a numeric bound", "openapi:minimum", "1", ir.Value{Kind: ir.ValueBytes}, ir.MatchUnknown},
		{"a value of no kind ir names", "openapi:minimum", "1", ir.Value{Kind: "unnamed"}, ir.MatchUnknown},
		{"a number beside a text format", "openapi:format", `"uuid"`, number("1"), ir.MatchValid},
		{"a string beside a text format", "openapi:format", `"uuid"`, stringValue("b"), ir.MatchUnknown},
		{"a pattern", "openapi:pattern", `"^a"`, stringValue("b"), ir.MatchUnknown},
		{"a number beside a pattern", "openapi:pattern", `"^a"`, number("1"), ir.MatchValid},
		{"a format", "openapi:format", `"email"`, stringValue("b"), ir.MatchUnknown},
		{"a note", "openapi:$comment", `"x"`, stringValue("b"), ir.MatchValid},
		{"a use-bound keyword", "openapi:readOnly", "true", stringValue("b"), ir.MatchValid},
		{"a kept default", "openapi:default", `"x"`, number("1"), ir.MatchValid},
		{"the content vocabulary", "openapi:contentMediaType", `"text/plain"`, number("1"), ir.MatchValid},
		{"an extension", "openapi:x-flag", "true", number("1"), ir.MatchValid},
		{"a key scoped below its carrier", "openapi:maxLength/inner", "1", stringValue("abc"), ir.MatchInvalid},
		{"a key of another format", "graphql:maxLength", "1", stringValue("abc"), ir.MatchUnknown},
	} {
		assert.Equal(t, tc.want, sourceFormatAdmissions{}.CheckUnmodeled(tc.key, unmodeledEntry(tc.value), tc.judged), tc.name)
	}
}

// TestSourceFormatAdmissions_ReadsAHeldFormatAsItsGrammar pins the one
// encoding the fold reads: a held format by its grammar, and any other
// unknown.
func TestSourceFormatAdmissions_ReadsAHeldFormatAsItsGrammar(t *testing.T) {
	t.Parallel()
	sourceFormats := sourceFormatAdmissions{}
	assert.Equal(t, ir.MatchValid, sourceFormats.CheckEncoding(&ir.Encoding{Name: "time"}, stringValue("12:00:00Z")))
	assert.Equal(t, ir.MatchInvalid, sourceFormats.CheckEncoding(&ir.Encoding{Name: "time"}, stringValue("12:00:00")))
	assert.Equal(t, ir.MatchUnknown, sourceFormats.CheckEncoding(&ir.Encoding{Name: "email"}, stringValue("a@b.c")))
}
