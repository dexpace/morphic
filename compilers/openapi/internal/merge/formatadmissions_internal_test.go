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
		return ir.UnmodeledEntry{Reason: ir.ReasonNoIRHome, Value: ir.RawValue(value)}
	}
	for _, tc := range []struct {
		name, key, value string
		judged           ir.Value
		want             ir.Admission
	}{
		{"a string within a maxLength", "openapi:maxLength", "3", stringValue("abc"), ir.AdmitsYes},
		{"a string past it", "openapi:maxLength", "3", stringValue("abcd"), ir.AdmitsNo},
		{"code points, not bytes", "openapi:maxLength", "1", stringValue("é"), ir.AdmitsYes},
		{"a string below a minLength", "openapi:minLength", "2", stringValue("a"), ir.AdmitsNo},
		{"a number beside a length", "openapi:maxLength", "1", number("123"), ir.AdmitsYes},
		{"a length that is no count", "openapi:maxLength", `"3"`, stringValue("abcd"), ir.AdmitsUnknown},
		{"a negative length", "openapi:maxLength", "-1", stringValue("a"), ir.AdmitsUnknown},
		{"a number at a minimum", "openapi:minimum", "5", number("5"), ir.AdmitsYes},
		{"a number below it", "openapi:minimum", "5", number("4"), ir.AdmitsNo},
		{"a number above a maximum", "openapi:maximum", "5", number("6"), ir.AdmitsNo},
		{"a number at an exclusive minimum", "openapi:exclusiveMinimum", "5", number("5"), ir.AdmitsNo},
		{"a number at an exclusive maximum", "openapi:exclusiveMaximum", "5", number("5"), ir.AdmitsNo},
		{"a number on a step", "openapi:multipleOf", "3", number("9"), ir.AdmitsYes},
		{"a number off it", "openapi:multipleOf", "3", number("10"), ir.AdmitsNo},
		{"a string beside a numeric bound", "openapi:minimum", "5", stringValue("a"), ir.AdmitsYes},
		{"a bound that reads as no number", "openapi:exclusiveMinimum", "true", number("1"), ir.AdmitsUnknown},
		{"a number that reads as no number", "openapi:minimum", "5", ir.Value{Kind: ir.ValueNumber, Number: "1p4"}, ir.AdmitsUnknown},
		{"a null beside a length", "openapi:maxLength", "1", ir.Value{Kind: ir.ValueNull}, ir.AdmitsYes},
		{"a bool beside a numeric bound", "openapi:maximum", "0", ir.Value{Kind: ir.ValueBool, Bool: true}, ir.AdmitsYes},
		{"an object beside a length", "openapi:minLength", "9", ir.Value{Kind: ir.ValueObject}, ir.AdmitsYes},
		{"a list beside an item count", "openapi:minItems", "9", ir.Value{Kind: ir.ValueList}, ir.AdmitsUnknown},
		{"a fraction beside a step", "openapi:multipleOf", "0.5", number("1.5"), ir.AdmitsYes},
		{"an infinity beside a length", "openapi:maxLength", "1", ir.Value{Kind: ir.ValueInfinity}, ir.AdmitsYes},
		{"a not-a-number beside a maximum", "openapi:maximum", "1", ir.Value{Kind: ir.ValueNaN}, ir.AdmitsUnknown},
		{"bytes beside a numeric bound", "openapi:minimum", "1", ir.Value{Kind: ir.ValueBytes}, ir.AdmitsUnknown},
		{"a value of no kind ir names", "openapi:minimum", "1", ir.Value{Kind: "unnamed"}, ir.AdmitsUnknown},
		{"a number beside a text format", "openapi:format", `"uuid"`, number("1"), ir.AdmitsYes},
		{"a string beside a text format", "openapi:format", `"uuid"`, stringValue("b"), ir.AdmitsUnknown},
		{"a pattern", "openapi:pattern", `"^a"`, stringValue("b"), ir.AdmitsUnknown},
		{"a number beside a pattern", "openapi:pattern", `"^a"`, number("1"), ir.AdmitsYes},
		{"a format", "openapi:format", `"email"`, stringValue("b"), ir.AdmitsUnknown},
		{"a note", "openapi:$comment", `"x"`, stringValue("b"), ir.AdmitsYes},
		{"a use-bound keyword", "openapi:readOnly", "true", stringValue("b"), ir.AdmitsYes},
		{"a kept default", "openapi:default", `"x"`, number("1"), ir.AdmitsYes},
		{"the content vocabulary", "openapi:contentMediaType", `"text/plain"`, number("1"), ir.AdmitsYes},
		{"an extension", "openapi:x-flag", "true", number("1"), ir.AdmitsYes},
		{"a key scoped below its carrier", "openapi:maxLength/inner", "1", stringValue("abc"), ir.AdmitsNo},
		{"a key of another format", "graphql:maxLength", "1", stringValue("abc"), ir.AdmitsUnknown},
	} {
		assert.Equal(t, tc.want, sourceFormatAdmissions{}.AdmitsUnderUnmodeledEntry(tc.key, unmodeledEntry(tc.value), tc.judged), tc.name)
	}
}

// TestSourceFormatAdmissions_ReadsAHeldFormatAsItsGrammar pins the one
// encoding the fold reads: a held format by its grammar, and any other
// unknown.
func TestSourceFormatAdmissions_ReadsAHeldFormatAsItsGrammar(t *testing.T) {
	t.Parallel()
	sourceFormats := sourceFormatAdmissions{}
	assert.Equal(t, ir.AdmitsYes, sourceFormats.AdmitsUnderEncoding(&ir.Encoding{Name: "time"}, stringValue("12:00:00Z")))
	assert.Equal(t, ir.AdmitsNo, sourceFormats.AdmitsUnderEncoding(&ir.Encoding{Name: "time"}, stringValue("12:00:00")))
	assert.Equal(t, ir.AdmitsUnknown, sourceFormats.AdmitsUnderEncoding(&ir.Encoding{Name: "email"}, stringValue("a@b.c")))
}
