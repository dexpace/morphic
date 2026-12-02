// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestAllOf_ASplitEntrysReferenceIsNamedWhateverIsBesideIt pins the name of
// the reference an entry writes beside other keys in the report of value sets
// sharing no member: its path and `$ref`, where the keys beside it hold an
// allOf whose entry the statement lists between the two, as where they hold
// none (docs/compilers/openapi.md#allof-disjoint-conjuncts).
func TestAllOf_ASplitEntrysReferenceIsNamedWhateverIsBesideIt(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct{ entries, names string }{
		"the keywords beside it follow": {"{$ref: '#/components/schemas/A', enum: [b]}, {enum: [c]}",
			`allOf/0: enum ["b"], allOf/0/$ref: enum ["a"], allOf/1: enum ["c"]`},
		"an allOf beside it lies between": {"{$ref: '#/components/schemas/A', enum: [b], allOf: [{enum: [c]}]}",
			`allOf/0: enum ["b"], allOf/0/$ref: enum ["a"], allOf/0/allOf/0: enum ["c"]`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    A: {enum: [a]}\n    S: {allOf: ["+testCase.entries+"]}\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			warnings := disjointReports(diags)
			require.Len(t, warnings, 1, "%+v", diags)
			assert.Equal(t, jsontext.Pointer("/components/schemas/S"), warnings[0].Provenance.Pointer)
			assert.Contains(t, warnings[0].Message, "("+testCase.names+")")
		})
	}
}

// TestAllOf_ValueSetsSharingNoMemberWarnOnce holds the report of an allOf
// whose conjuncts share no value to the election's: value sets sharing no
// member, a format excluding a member, and an enum beside the allOf each draw
// one warning naming every set by its members, no entry reporting a set.
// Sets of one value type sharing no member are the closed empty Enum of that
// type, keeping every set under its own key, the elected one included. Two bare
// consts are typed number, as {enum: [1, 2]} is: one reader decides a value
// set's type whichever keyword writes it.
func TestAllOf_ValueSetsSharingNoMemberWarnOnce(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		schema, names string
		valueType     ir.PrimitiveKind
		kept          []string
	}{
		"two enums": {"{allOf: [{enum: [a, b]}, {enum: [c, d]}]}", `allOf/0: enum ["a", "b"], allOf/1: enum ["c", "d"]`,
			ir.PrimitiveString, []string{"openapi:allOf/0", "openapi:allOf/1"}},
		"two consts": {"{allOf: [{const: 1}, {const: 2}]}", "allOf/0: const 1, allOf/1: const 2",
			ir.PrimitiveNumber, []string{"openapi:allOf/0", "openapi:allOf/1"}},
		"three enums": {"{allOf: [{enum: [a]}, {enum: [b]}, {enum: [c]}]}", `allOf/0: enum ["a"], allOf/1: enum ["b"], allOf/2: enum ["c"]`,
			ir.PrimitiveString, []string{"openapi:allOf/0", "openapi:allOf/1", "openapi:allOf/2"}},
		"an enum and a const": {"{allOf: [{enum: [b]}, {const: a}]}", `allOf/0: enum ["b"], allOf/1: const "a"`,
			ir.PrimitiveString, []string{"openapi:enum", "openapi:const"}},
		"an enum beside": {"{enum: [a, b], allOf: [{enum: [c, d]}]}", `enum: ["a", "b"], allOf/0: enum ["c", "d"]`,
			ir.PrimitiveString, []string{"openapi:enum", "openapi:allOf/0"}},
		"two typed sets": {"{allOf: [{type: string, enum: [a]}, {type: string, enum: [b]}]}",
			`allOf/0: enum ["a"], allOf/1: enum ["b"]`, ir.PrimitiveString, []string{"openapi:allOf/0", "openapi:allOf/1"}},
		"a type beside": {"{type: string, allOf: [{enum: [a]}, {enum: [b]}]}",
			`type: string, allOf/0: enum ["a"], allOf/1: enum ["b"]`, ir.PrimitiveString, []string{"openapi:allOf/0", "openapi:allOf/1"}},
		"a format beside": {"{allOf: [{format: uuid}, {enum: [a]}, {enum: [b]}]}",
			`allOf/0: format uuid, allOf/1: enum ["a"], allOf/2: enum ["b"]`, ir.PrimitiveString,
			[]string{"openapi:allOf/1", "openapi:allOf/2"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+testCase.schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			warnings := disjointReports(diags)
			require.Len(t, warnings, 1, "%+v", diags)
			assert.Equal(t, jsontext.Pointer("/components/schemas/S"), warnings[0].Provenance.Pointer)
			assert.Contains(t, warnings[0].Message, "("+testCase.names+")")
			assert.Len(t, warningsAt(diags), 1, "no other warning: %+v", diags)
			infos := 0
			if name == "a format beside" {
				infos = 1 // the format, which no set is
			}
			assert.Len(t, slices.DeleteFunc(slices.Clone(diags), func(diagnostic ir.Diagnostic) bool { return diagnostic.Severity != ir.SeverityInfo }), infos,
				"no entry reports a set: %+v", diags)
			enum, ok := typeByName(doc, "S").(*ir.Enum)
			require.True(t, ok, "the closed empty enum: got %T", typeByName(doc, "S"))
			assert.Empty(t, enum.Members)
			assert.True(t, enum.Closed)
			assert.Equal(t, testCase.valueType, enum.ValueType)
			for _, key := range testCase.kept {
				assert.Contains(t, enum.Unmodeled, key, "every value set is kept under its own key")
			}
		})
	}
	for name, testCase := range map[string]struct {
		schema, names, shape string
		kind                 ir.TypeKind
	}{
		"a format excluding the member": {"{allOf: [{type: number, format: int32}, {type: number, enum: [1.5]}]}",
			"allOf/0: integer of format int32, allOf/1: enum [1.5]", "its enum", ir.KindEnum},
	} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+testCase.schema+"\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		warnings := disjointReports(diags)
		require.Len(t, warnings, 1, "%s: %+v", name, diags)
		assert.Contains(t, warnings[0].Message, "("+testCase.names+")", name)
		assert.Contains(t, warnings[0].Message, "; lowered as "+testCase.shape+" — ", name)
		assert.Equal(t, testCase.kind, typeByName(doc, "S").Kind(), name)
	}
}

// TestAllOf_ValueSetsSharingAValueDrawNoWarning holds the reading to what it
// says: sets sharing a member, a null among them, share a value, so nothing
// warns, and a set within the other is elected as before.
func TestAllOf_ValueSetsSharingAValueDrawNoWarning(t *testing.T) {
	t.Parallel()
	for name, schema := range map[string]string{
		"a shared member": "{allOf: [{enum: [a, b]}, {enum: [b, c]}]}",
		"a shared null":   "{allOf: [{enum: [a, null]}, {enum: [b, null]}]}",
		"a set within":    "{allOf: [{enum: [a]}, {enum: [a, b]}]}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+schema+"\n"))
			assert.Empty(t, disjointReports(diags), "%+v", diags)
		})
	}
}

// TestAllOf_ValueSetsSharingNoMemberReportAlikeInEitherOrder holds the report
// of value sets sharing no member to name each by where it is written, in
// pointer order, whichever order the sets are written in, and to lower alike.
func TestAllOf_ValueSetsSharingNoMemberReportAlikeInEitherOrder(t *testing.T) {
	t.Parallel()
	one, oneDiags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {allOf: [{enum: [a, b]}, {enum: [c]}]}\n"))
	two, twoDiags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {allOf: [{enum: [c]}, {enum: [a, b]}]}\n"))
	require.Len(t, disjointReports(oneDiags), 1)
	require.Len(t, disjointReports(twoDiags), 1)
	assert.Contains(t, disjointReports(oneDiags)[0].Message, `(allOf/0: enum ["a", "b"], allOf/1: enum ["c"])`)
	assert.Contains(t, disjointReports(twoDiags)[0].Message, `(allOf/0: enum ["c"], allOf/1: enum ["a", "b"])`)
	assert.Equal(t, typeByName(one, "S").Kind(), typeByName(two, "S").Kind())
}

// TestAllOf_AValueSetIsNamedByWhatWritesIt pins how a report of conjuncts
// sharing no value names a value set: an enum by its first five members and
// a count of the rest, a list or an object by its brackets, a set no one
// schema writes, as an allOf holds one, by its size, and a union one of whose
// branches writes none so too; a dead branch writing a set is named by it
// (docs/compilers/openapi.md#allof-disjoint-conjuncts).
func TestAllOf_AValueSetIsNamedByWhatWritesIt(t *testing.T) {
	t.Parallel()
	const held = "    E: {allOf: [{enum: [a, b]}, {type: string}]}\n"
	for name, testCase := range map[string]struct{ schema, at, names string }{
		"a long enum": {"{allOf: [{enum: [a, b, c, d, e, f, g]}, {enum: [z]}]}", "",
			`allOf/0: enum ["a", "b", "c", "d", "e", … 2 more], allOf/1: enum ["z"]`},
		"lists and objects":    {"{allOf: [{enum: [[1], {a: 1}]}, {enum: [z]}]}", "", `allOf/0: enum [[…], {…}], allOf/1: enum ["z"]`},
		"a set an allOf holds": {"{allOf: [{$ref: '#/components/schemas/E'}, {enum: [c]}]}", "", `allOf/0: a value set of size 2, allOf/1: enum ["c"]`},
		"a pair of unions": {"{oneOf: [{enum: [d]}, {$ref: '#/components/schemas/E'}], anyOf: [{enum: [c]}]}", "",
			`oneOf: a value set of size 3, anyOf: one of ["c"]`},
		"a dead branch": {"{type: string, oneOf: [{enum: [1, 2]}, {format: uuid}, {format: date}]}", "/oneOf", "oneOf/0: enum [1, 2]"},
	} {
		_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", held+"    S: "+testCase.schema+"\n"))
		got := openapitest.DiagMessageAt(t, diags, diag.UnsatisfiableSchema, ir.SeverityWarning, "/components/schemas/S"+testCase.at)
		assert.Contains(t, got, "("+testCase.names+")", name)
	}
}

// TestAllOf_ConjunctsAreNamedInTheOrderTheirEntriesAreWritten pins the order
// a report of conjuncts sharing no value names them in: each entry by where
// its path is written, an index by its number, so a oneOf at entry 9 comes
// before an anyOf at entry 10.
func TestAllOf_ConjunctsAreNamedInTheOrderTheirEntriesAreWritten(t *testing.T) {
	t.Parallel()
	entries := slices.Repeat([]string{"{}"}, 9)
	entries = append(entries, "{oneOf: [{enum: [a]}, {enum: [b]}]}", "{anyOf: [{enum: [c]}, {enum: [d]}]}")
	_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {allOf: ["+strings.Join(entries, ", ")+"]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	warnings := disjointReports(diags)
	require.Len(t, warnings, 1, "%+v", diags)
	assert.Contains(t, warnings[0].Message, `(allOf/9/oneOf: one of ["a", "b"], allOf/10/anyOf: one of ["c", "d"])`)
}

// warningsAt returns the warnings among diags.
func warningsAt(diags []ir.Diagnostic) []ir.Diagnostic {
	var out []ir.Diagnostic
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityWarning {
			out = append(out, diagnostic)
		}
	}
	return out
}

// TestAllOf_ARefAmongValueSetsSharingNoMemberIsKept holds value sets sharing
// no member, one of them a $ref's target, on entries or beside the $ref: the
// position is the closed empty Enum of their value type, keeping every set
// verbatim under its own key, the $ref and the one written beside it among
// them, with one warning.
func TestAllOf_ARefAmongValueSetsSharingNoMemberIsKept(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    E: {enum: [a, b]}\n"+
		"    S: {allOf: [{$ref: '#/components/schemas/E'}, {enum: [c]}, {enum: [d]}]}\n"+
		"    TwoEnums: {allOf: [{enum: [a, b]}, {enum: [c]}]}\n"+
		"    Pos: {$ref: '#/components/schemas/E', enum: [other]}\n"))
	for name, kept := range map[string][]string{
		"S":        {"openapi:$ref", "openapi:allOf/1", "openapi:allOf/2"},
		"TwoEnums": {"openapi:allOf/0", "openapi:allOf/1"},
		"Pos":      {"openapi:$ref", "openapi:enum"},
	} {
		enum, ok := typeByName(doc, name).(*ir.Enum)
		require.True(t, ok, "%s: got %T", name, typeByName(doc, name))
		assert.Empty(t, enum.Members, name)
		assert.True(t, enum.Closed, name)
		assert.Equal(t, ir.PrimitiveString, enum.ValueType, name)
		assert.Subset(t, unmodeledKeys(enum.Unmodeled), kept, "%s keeps every value set", name)
		assert.Len(t, diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/"+name), 1, name)
	}
	assert.JSONEq(t, `["other"]`, string(typeByName(doc, "Pos").Common().Unmodeled["openapi:enum"].Value), "Pos keeps its own set")
}

// TestAllOf_AnEntryKeptWholeNamesTheSetItWrites holds two entries kept whole
// for an extension they write otherwise, each beside a value set the two share
// no member of: each report names every keyword its entry holds, the set the
// reading elected among them, in either order of the entries.
func TestAllOf_AnEntryKeptWholeNamesTheSetItWrites(t *testing.T) {
	t.Parallel()
	const first, second = "{enum: [a], x-k: 1}", "{enum: [b], x-k: 2}"
	_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    Written: {allOf: ["+first+", "+second+"]}\n    Reversed: {allOf: ["+second+", "+first+"]}\n"))
	for _, name := range []string{"Written", "Reversed"} {
		for _, at := range []string{"/allOf/0", "/allOf/1"} {
			pointer := "/components/schemas/" + name + at
			assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, pointer), "the entry (enum, x-k) is kept", pointer)
		}
	}
}

// TestAllOf_AnEnumAConstElsewherePassesOverIsKeptAsFlat holds an enum the
// const a position lowers as passes over, written on another conjunct than the
// const: in either order of the entries, and with either beside the allOf, the
// position is the const's Literal keeping the enum verbatim under its own key,
// with the one report at the position the flat twin draws
// (docs/compilers/openapi.md#competing-keywords).
func TestAllOf_AnEnumAConstElsewherePassesOverIsKeptAsFlat(t *testing.T) {
	t.Parallel()
	spellings := map[string]string{
		"Flat":        "{enum: [a, b], const: b}",
		"Entries":     "{allOf: [{enum: [a, b]}, {const: b}]}",
		"Reversed":    "{allOf: [{const: b}, {enum: [a, b]}]}",
		"EnumBeside":  "{enum: [a, b], allOf: [{const: b}]}",
		"ConstBeside": "{const: b, allOf: [{enum: [a, b]}]}",
	}
	var lines strings.Builder
	for name, schema := range spellings {
		lines.WriteString("    " + name + ": " + schema + "\n")
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", lines.String()))
	openapitest.RequireNoErrorDiags(t, diags)
	for name := range spellings {
		at := "/components/schemas/" + name
		literal, ok := typeByName(doc, name).(*ir.Literal)
		require.True(t, ok, "%s: the const: got %T", name, typeByName(doc, name))
		assert.Equal(t, []string{"openapi:enum"}, unmodeledKeys(literal.Unmodeled), name)
		assert.JSONEq(t, `["a","b"]`, string(literal.Unmodeled["openapi:enum"].Value), name)
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at),
			"this position declares enum beside its const", name)
		assert.Len(t, diagsUnder(diags, at), 1, "%s: the one report: %+v", name, diags)
	}
}
