// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// TestUnion_AnAnyOfAloneDeclaringShapeIsElected pins a oneOf narrowing only
// what the body declares beside an anyOf of objects of their own, beside an
// allOf and on one entry of it: the anyOf is distributed, and the Union keeps
// the oneOf once as validation logic, the union passed over being a conjunct
// of the rest.
func TestUnion_AnAnyOfAloneDeclaringShapeIsElected(t *testing.T) {
	t.Parallel()
	const keywords = "oneOf: [{required: [a]}, {maxProperties: 3}], " +
		"anyOf: [{type: object, properties: {d: {type: string}}}, {type: object, properties: {e: {type: string}}}]"
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    T: {type: object, properties: {a: {type: string}}}
    Beside: {allOf: [{$ref: '#/components/schemas/T'}], `+keywords+`}
    Entry: {allOf: [{$ref: '#/components/schemas/T'}, {`+keywords+`}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"Beside", "Entry"} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, "%s distributes", name)
		assert.False(t, union.Exclusive, "%s elects its anyOf", name)
		require.Len(t, union.Variants, 2)
		require.Contains(t, union.Unmodeled, "openapi:oneOf", name)
		assert.Equal(t, ir.ReasonValidationOnly, union.Unmodeled["openapi:oneOf"].Reason, name)
		for _, variant := range union.Variants {
			assert.NotContains(t, doc.Types[variant.Type.Target].Common().Unmodeled, "openapi:oneOf", name)
		}
	}
}

// TestUnion_AnEntryHoldingBothIsReadWithoutThemWhereverListed pins an entry
// writing a oneOf of strings and integers beside an anyOf of objects, on the
// allOf, nested one or two allOfs deeper, under a wrapper writing a type of
// its own, and beside a $ref to the body: each keeps both unions, as the
// oneOf declares shape against the body read without them, where read with
// them the body admits nothing and the anyOf was elected.
func TestUnion_AnEntryHoldingBothIsReadWithoutThemWhereverListed(t *testing.T) {
	t.Parallel()
	const both = "{oneOf: [{type: string}, {type: integer}], " +
		"anyOf: [{type: object, properties: {d: {type: string}}}, {type: object, properties: {e: {type: string}}}]}"
	const ref = "{$ref: '#/components/schemas/T'}"
	doc, _ := schema.LowerSpec(t, openapitest.ComponentSpec(`    T: {type: object, properties: {a: {type: string}}}
    Entry: {allOf: [`+ref+`, `+both+`]}
    Nested: {allOf: [`+ref+`, {allOf: [`+both+`]}]}
    Deeper: {allOf: [`+ref+`, {allOf: [{allOf: [`+both+`]}]}]}
    Typed: {allOf: [`+ref+`, {type: object, allOf: [`+both+`]}]}
    BesideRef: {allOf: [{$ref: '#/components/schemas/T', `+both[1:]+`]}
`))
	for _, name := range []string{"Entry", "Nested", "Deeper", "Typed", "BesideRef"} {
		model, ok := typeByName(doc, name).(*ir.Model)
		require.True(t, ok, "%s keeps both unions on a Model", name)
		assert.Contains(t, model.Unmodeled, "openapi:oneOf", name)
		assert.Contains(t, model.Unmodeled, "openapi:anyOf", name)
	}
}

// TestUnion_EntriesOneAllOfDeeperJudgeEachOtherByNeither pins two unions on
// two entries nested one allOf deeper beside an object body, a oneOf of
// strings and an anyOf of booleans: each declares shape against the body read
// without the other, so both are kept as degraded_lowering, as on the allOf's
// own entries.
func TestUnion_EntriesOneAllOfDeeperJudgeEachOtherByNeither(t *testing.T) {
	t.Parallel()
	const unions = "{oneOf: [{type: string}]}, {anyOf: [{type: boolean}]}"
	doc, _ := schema.LowerSpec(t, openapitest.ComponentSpec(`    T: {type: object, properties: {a: {type: string}}}
    Entries: {allOf: [{$ref: '#/components/schemas/T'}, `+unions+`]}
    Deeper: {allOf: [{$ref: '#/components/schemas/T'}, {allOf: [`+unions+`]}]}
`))
	for _, name := range []string{"Entries", "Deeper"} {
		model, ok := typeByName(doc, name).(*ir.Model)
		require.True(t, ok, "%s keeps both unions on a Model", name)
		for _, key := range []string{"openapi:oneOf", "openapi:anyOf"} {
			require.Contains(t, model.Unmodeled, key, name)
			assert.Equal(t, ir.ReasonDegradedLowering, model.Unmodeled[key].Reason, "%s %s", name, key)
		}
	}
}

// TestUnion_TwoUnionsAloneLowerAsOneSchemaWritingBoth pins a oneOf of objects
// and an anyOf every one of them satisfies, with nothing beside them, on one
// schema, on one allOf entry and on two: each is the Union of the oneOf
// keeping the anyOf as degraded_lowering, the union passed over kept though
// the elected one says it, and an anyOf alone declaring shape is elected over
// a oneOf narrowing nothing it declares. Two oneOfs elect neither, and a keyword beside
// the two that no branch says is a body they distribute over.
func TestUnion_TwoUnionsAloneLowerAsOneSchemaWritingBoth(t *testing.T) {
	t.Parallel()
	const oneOf = "oneOf: [{type: object, properties: {p: {type: string}}}, {type: object, properties: {q: {type: string}}}]"
	const anyOf = "anyOf: [{type: object}]"
	doc, _ := schema.LowerSpec(t, openapitest.ComponentSpec(`    Flat: {`+oneOf+`, `+anyOf+`}
    OneEntry: {allOf: [{`+oneOf+`, `+anyOf+`}]}
    TwoEntries: {allOf: [{`+anyOf+`}, {`+oneOf+`}]}
    TwoOneOfs: {allOf: [{`+oneOf+`}, {oneOf: [{type: object, properties: {r: {type: string}}}, {required: [r]}]}]}
    Required: {allOf: [{`+oneOf+`}, {`+anyOf+`}, {required: [p]}]}
    Shapeless: {allOf: [{oneOf: [{required: [p]}, {}]}, {anyOf: [{type: object, properties: {x: {type: string}}}]}]}
`))
	for _, name := range []string{"Flat", "OneEntry", "TwoEntries"} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, "%s is the Union of its oneOf", name)
		assert.True(t, union.Exclusive, name)
		require.Contains(t, union.Unmodeled, "openapi:anyOf", name)
		assert.Equal(t, ir.ReasonDegradedLowering, union.Unmodeled["openapi:anyOf"].Reason, name)
		for _, variant := range union.Variants {
			assert.Contains(t, string(variant.Type.Target), "type/anonymous/", "%s's variant is its branch", name)
		}
	}
	shapeless, ok := typeByName(doc, "Shapeless").(*ir.Union)
	require.True(t, ok, "the anyOf declaring shape is the Union")
	assert.False(t, shapeless.Exclusive)
	require.Contains(t, shapeless.Unmodeled, "openapi:oneOf")
	assert.Equal(t, ir.ReasonValidationOnly, shapeless.Unmodeled["openapi:oneOf"].Reason)
	_, isModel := typeByName(doc, "TwoOneOfs").(*ir.Model)
	assert.True(t, isModel, "two oneOfs elect neither")
	required, ok := typeByName(doc, "Required").(*ir.Union)
	require.True(t, ok, "the oneOf distributes over the body")
	for _, variant := range required.Variants {
		assert.Contains(t, string(variant.Type.Target), "type/composed/", "the variant composes the body")
	}
}

// TestUnion_TwoUnionsAloneSharingNoValueWarnOnceWhereverWritten pins a oneOf of
// objects and an anyOf of strings with nothing beside them, on one schema and
// on two allOf entries: every branch of the oneOf shares no kind with the
// anyOf, so each lowers as what nothing else says, keeping both, and draws one
// warning at the schema that the two share no value.
func TestUnion_TwoUnionsAloneSharingNoValueWarnOnceWhereverWritten(t *testing.T) {
	t.Parallel()
	const oneOf = "oneOf: [{type: object, properties: {p: {type: string}}}, {type: object, properties: {q: {type: string}}}]"
	const anyOf = "anyOf: [{type: string}]"
	_, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    Flat: {`+oneOf+`, `+anyOf+`}
    TwoEntries: {allOf: [{`+anyOf+`}, {`+oneOf+`}]}
`))
	var warned []string
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityWarning {
			assert.Contains(t, diagnostic.Message, "share no value")
			assert.Contains(t, diagnostic.Message, ": object")
			warned = append(warned, string(diagnostic.Provenance.Pointer))
		}
	}
	assert.ElementsMatch(t, []string{"/components/schemas/Flat", "/components/schemas/TwoEntries"}, warned)
}

// TestUnion_ANullBranchIsReadAgainstTheUnionPassedOver pins the anyOf a schema
// elects over a body admitting an object or null, beside a oneOf of objects
// alone: its branch naming null is dead, the passed-over oneOf keeping null
// out of the rest, beside the allOf as on two entries; beside a body admitting
// no null its string branch is dead too.
func TestUnion_ANullBranchIsReadAgainstTheUnionPassedOver(t *testing.T) {
	t.Parallel()
	const unions = "oneOf: [{type: object}], anyOf: [{type: object, properties: {x: {type: string}}}, {$ref: '#/components/schemas/Null'}]"
	doc, _ := schema.LowerSpec(t, openapitest.ComponentSpec(`    Null: {type: 'null'}
    TN: {type: [object, 'null'], properties: {a: {type: string}}}
    T: {type: object, properties: {a: {type: string}}}
    Beside: {allOf: [{$ref: '#/components/schemas/TN'}], `+unions+`}
    Two: {allOf: [{$ref: '#/components/schemas/TN'}, {oneOf: [{type: object}]}, {anyOf: [{type: object, properties: {x: {type: string}}}, {$ref: '#/components/schemas/Null'}]}]}
    NoNull: {allOf: [{$ref: '#/components/schemas/T'}], anyOf: [{type: object, properties: {x: {type: string}}}, {type: string}]}
`))
	for _, name := range []string{"Beside", "Two", "NoNull"} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, "%s distributes", name)
		assert.Len(t, union.Variants, 1, "%s's second branch is dead", name)
		assert.Contains(t, union.Unmodeled, "openapi:anyOf/1", name)
	}
}

// TestUnion_TwoUnionsSharingNoValueBesideAScalarKeepBoth pins a oneOf of
// strings and an anyOf of booleans beside a string body, beside its keywords,
// beside an allOf of it, on one entry and on two: each is the string the body
// gives, keeping both unions, with one warning that they share no value.
func TestUnion_TwoUnionsSharingNoValueBesideAScalarKeepBoth(t *testing.T) {
	t.Parallel()
	const one, anyOf = "oneOf: [{type: string}]", "anyOf: [{type: boolean}]"
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    Flat: {type: string, `+one+`, `+anyOf+`}
    Beside: {allOf: [{type: string}], `+one+`, `+anyOf+`}
    OneEntry: {allOf: [{type: string}, {`+one+`, `+anyOf+`}]}
    TwoEntries: {allOf: [{type: string}, {`+one+`}, {`+anyOf+`}]}
    S: {type: string}
    BesideRef: {$ref: '#/components/schemas/S', `+one+`, `+anyOf+`}
`))
	for _, name := range []string{"Flat", "Beside", "OneEntry", "TwoEntries", "BesideRef"} {
		_, ok := typeByName(doc, name).(*ir.Scalar)
		assert.True(t, ok, "%s is the string its body gives", name)
		var warned []string
		for _, diagnostic := range diags {
			if diagnostic.Severity == ir.SeverityWarning && strings.HasSuffix(string(diagnostic.Provenance.Pointer), "/"+name) {
				warned = append(warned, diagnostic.Message)
			}
		}
		require.Len(t, warned, 1, name)
		assert.Contains(t, warned[0], "share no value", name)
	}
}

// TestUnion_TwoUnionEntriesBesideABodyElectByCompetingKeywords pins a oneOf
// of an object and a $ref to a string and an anyOf of that $ref alone, beside
// a string, beside the allOf and on two entries in either order: the oneOf is
// elected, both declaring shape, though the anyOf's kinds are the body's; its
// object branch shares no kind with the string, so it is dead, and the one
// live branch, its $ref, is the position's node, keeping it, with the anyOf
// kept as degraded_lowering.
func TestUnion_TwoUnionEntriesBesideABodyElectByCompetingKeywords(t *testing.T) {
	t.Parallel()
	const oneOf = "oneOf: [{type: object, properties: {x: {type: string}}}, {$ref: '#/components/schemas/Kstr'}]"
	const anyOf = "anyOf: [{$ref: '#/components/schemas/Kstr'}]"
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    Kstr: {type: string}
    Beside: {allOf: [{type: string}], `+oneOf+`, `+anyOf+`}
    TwoEntries: {allOf: [{type: string}, {`+oneOf+`}, {`+anyOf+`}]}
    AnyOfFirst: {allOf: [{type: string}, {`+anyOf+`}, {`+oneOf+`}]}
`))
	for name, oneOfAt := range map[string]string{"Beside": "", "TwoEntries": "/allOf/1", "AnyOfFirst": "/allOf/2"} {
		node, ok := typeByName(doc, name).(*ir.Scalar)
		require.True(t, ok, "%s is its one live branch's node; got %T", name, typeByName(doc, name))
		assert.Equal(t, &ir.TypeRef{Target: componentID("Kstr")}, node.Base, name)
		assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/"+name+oneOfAt+"/oneOf"),
			"%s elects the oneOf, whose object branch is dead", name)
		assert.Equal(t, ir.ReasonDegradedLowering, node.Unmodeled["openapi:oneOf"].Reason, "%s keeps its dead branch", name)
		require.Contains(t, node.Unmodeled, "openapi:anyOf", name)
		assert.Equal(t, ir.ReasonDegradedLowering, node.Unmodeled["openapi:anyOf"].Reason, name)
	}
}

// TestUnion_TwoShapelessUnionsSharingNoValueBesideTheirBodyWarn holds that a
// oneOf and an anyOf, neither declaring shape against the body written beside
// them, draw the one warning that the conjuncts share no value there, as
// beside an allOf of the body: two sharing no value with each other, and two
// sharing null alone beside a body keeping null out, a null being shared only
// where every conjunct admits it.
func TestUnion_TwoShapelessUnionsSharingNoValueBesideTheirBodyWarn(t *testing.T) {
	t.Parallel()
	_, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Flat: {type: string, oneOf: [{type: 'null'}], anyOf: [{type: string}]}
    Beside: {allOf: [{type: string}], oneOf: [{type: 'null'}], anyOf: [{type: string}]}
    Shared: {type: string, oneOf: [{type: 'null'}], anyOf: [{type: 'null'}]}
    SharedBeside: {allOf: [{type: string}], oneOf: [{type: 'null'}], anyOf: [{type: 'null'}]}
    Lists: {type: string, oneOf: [{type: [string, 'null']}, {type: [string, 'null']}], anyOf: [{type: 'null'}]}
`))
	warned := map[string][]string{}
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityWarning {
			name := string(diagnostic.Provenance.Pointer)[strings.LastIndexByte(string(diagnostic.Provenance.Pointer), '/')+1:]
			warned[name] = append(warned[name], diagnostic.Message)
		}
	}
	for _, name := range []string{"Flat", "Beside", "Shared", "SharedBeside", "Lists"} {
		require.Len(t, warned[name], 1, name)
		assert.Contains(t, warned[name][0], "share no value", name)
	}
}

// TestUnion_AnEntryElectingAUnionOfNullAloneIsNamedByItsNull holds that the
// report of conjuncts sharing no value names an entry writing a oneOf and an
// anyOf, read as its own keywords and the union it elects, by the null that
// union admits where it admits null alone, whatever the union it passes over
// admits. Beside an object, which keeps null out, the nullable-inference
// policy lifts that null onto the reference to the object's Model, which keeps
// the union passed over and warns of nothing.
func TestUnion_AnEntryElectingAUnionOfNullAloneIsNamedByItsNull(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Str: {allOf: [{type: string}, {oneOf: [{type: 'null'}], anyOf: [{type: string}]}]}
    Nest: {allOf: [{type: string}, {allOf: [{oneOf: [{type: 'null'}], anyOf: [{type: string}]}]}]}
    Obj: {allOf: [{type: object}, {oneOf: [{type: 'null'}], anyOf: [{type: 'null'}, {type: object, required: [x]}]}]}
`))
	want := map[string]string{
		"Str":  "(allOf/0: string, allOf/1: null, allOf/1/anyOf: string)",
		"Nest": "(allOf/0: string, allOf/1/allOf/0: null, allOf/1/allOf/0/anyOf: string)",
	}
	obj, ok := typeByName(doc, "Obj").(*ir.Model)
	require.True(t, ok, "Obj is its object; got %T", typeByName(doc, "Obj"))
	assert.Equal(t, ir.ReasonValidationOnly, obj.Unmodeled["openapi:anyOf"].Reason, "Obj keeps the anyOf it passes over")
	var objWarned []string
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityWarning && strings.Contains(string(diagnostic.Provenance.Pointer), "/Obj") {
			objWarned = append(objWarned, string(diagnostic.Provenance.Pointer)+": "+diagnostic.Message)
		}
	}
	assert.Empty(t, objWarned, "Obj warns of nothing: its object branch lives beside the object")
	for name, names := range want {
		var warned []string
		for _, diagnostic := range diags {
			if diagnostic.Severity == ir.SeverityWarning && strings.HasSuffix(string(diagnostic.Provenance.Pointer), "/"+name) {
				warned = append(warned, diagnostic.Message)
			}
		}
		require.Len(t, warned, 1, name)
		assert.Contains(t, warned[0], names, name)
	}
}

// TestUnion_AVariantAdmitsNullOnlyWhereTheRestDoes pins a union whose branch
// admits a string or null beside a string body, beside the allOf, on its entry
// and as the oneOf of a pair beside and on two entries: the variant is a
// string, not nullable, the body keeping null out, and nothing warns, the
// branch's string living. With no body the variant keeps its null, but where
// the anyOf passed over keeps null out, alone or on two entries.
func TestUnion_AVariantAdmitsNullOnlyWhereTheRestDoes(t *testing.T) {
	t.Parallel()
	const branches = "[{type: string, enum: [b]}, {type: [string, 'null']}]"
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    Beside: {allOf: [{type: string}], anyOf: `+branches+`}
    Entry: {allOf: [{type: string}, {anyOf: `+branches+`}]}
    PairBeside: {allOf: [{type: string}], oneOf: `+branches+`, anyOf: [{}]}
    PairTwo: {allOf: [{type: string}, {oneOf: `+branches+`}, {anyOf: [{}]}]}
    NoBody: {anyOf: `+branches+`}
    PairAlone: {oneOf: `+branches+`, anyOf: [{type: string}]}
    PairAloneTwo: {allOf: [{oneOf: `+branches+`}, {anyOf: [{type: string}]}]}
`))
	for _, diagnostic := range diags {
		assert.NotEqual(t, ir.SeverityWarning, diagnostic.Severity, diagnostic.Message)
	}
	for name, nullable := range map[string]bool{
		"Beside": false, "Entry": false, "PairBeside": false, "PairTwo": false, "NoBody": true,
		"PairAlone": false, "PairAloneTwo": false,
	} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, "%s is a Union", name)
		require.Len(t, union.Variants, 2, name)
		assert.False(t, union.Variants[0].Type.Nullable, name)
		assert.Equal(t, nullable, union.Variants[1].Type.Nullable, name)
	}
}

// TestUnion_TwoUnionsSharingNoMemberWarnOnceWhereverWritten pins a oneOf and
// an anyOf whose enums share no member, on one schema, on one allOf entry, on
// two and beside an object body they compose with: each draws one warning
// that the conjuncts share no value, naming the two by their value sets.
func TestUnion_TwoUnionsSharingNoMemberWarnOnceWhereverWritten(t *testing.T) {
	t.Parallel()
	const one, anyOf = "oneOf: [{type: string, enum: [a]}]", "anyOf: [{type: string, enum: [b]}]"
	const objOne, objAny = "oneOf: [{type: object, enum: [{a: 1}]}]", "anyOf: [{type: object, enum: [{b: 2}]}]"
	_, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    Flat: {`+one+`, `+anyOf+`}
    OneEntry: {allOf: [{`+one+`, `+anyOf+`}]}
    TwoEntries: {allOf: [{`+one+`}, {`+anyOf+`}]}
    Composed: {allOf: [{type: object}, {`+objOne+`}, {`+objAny+`}]}
`))
	for _, name := range []string{"Flat", "OneEntry", "TwoEntries", "Composed"} {
		var warned []string
		for _, diagnostic := range diags {
			if diagnostic.Severity == ir.SeverityWarning && strings.HasSuffix(string(diagnostic.Provenance.Pointer), "/"+name) {
				warned = append(warned, diagnostic.Message)
			}
		}
		require.Len(t, warned, 1, name)
		assert.Contains(t, warned[0], "share no value", name)
		assert.Contains(t, warned[0], "anyOf: 1 value", name)
		assert.Contains(t, warned[0], "oneOf: 1 value", name)
	}
}

// TestUnion_APairAdmitsNullOnlyWhereBothUnionsMay pins the reference to a
// schema writing a oneOf and an anyOf: nullable only where each union may
// admit null, beside a $ref to an object and beside an allOf of it, drawing no
// inferred-nullable info where one union keeps null out; and nullable where the
// other's branch admits anything.
func TestUnion_APairAdmitsNullOnlyWhereBothUnionsMay(t *testing.T) {
	t.Parallel()
	const unions = "oneOf: [{type: object, properties: {x: {type: string}}}], anyOf: [{type: object}, {type: 'null'}]"
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    T: {type: object, properties: {a: {type: string}}}
    Flat: {$ref: '#/components/schemas/T', `+unions+`}
    Beside: {allOf: [{$ref: '#/components/schemas/T'}], `+unions+`}
    StringOrNull: {oneOf: [{type: string}, {type: 'null'}], anyOf: [{type: string}]}
    Open: {oneOf: [{type: string}, {type: 'null'}], anyOf: [{}]}
    C: {type: object, properties: {f: {$ref: '#/components/schemas/Flat'}, b: {$ref: '#/components/schemas/Beside'}, s: {$ref: '#/components/schemas/StringOrNull'}, o: {$ref: '#/components/schemas/Open'}}}
`))
	for _, diagnostic := range diags {
		assert.NotEqual(t, "openapi/inferred-nullable", diagnostic.Code, diagnostic.Message)
	}
	model, ok := typeByName(doc, "C").(*ir.Model)
	require.True(t, ok)
	want := map[string]bool{"f": false, "b": false, "s": false, "o": true}
	for _, property := range model.Properties {
		assert.Equal(t, want[property.Name.Source], property.Type.Nullable, property.Name.Source)
	}
}

// TestUnion_TwoUnionsSharingNoMemberBesideAScalarLowerAsTheBody pins a oneOf
// and an anyOf whose enums share no member beside a string body, beside its
// keywords, beside an allOf of it, on one entry and on two: the oneOf's branch
// shares the string, so each is the oneOf's Union keeping the anyOf it passes
// over, with one warning that they share no value.
func TestUnion_TwoUnionsSharingNoMemberBesideAScalarLowerAsTheBody(t *testing.T) {
	t.Parallel()
	const one, anyOf = "oneOf: [{type: string, enum: [a]}]", "anyOf: [{type: string, enum: [b]}]"
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    Flat: {type: string, `+one+`, `+anyOf+`}
    Beside: {allOf: [{type: string}], `+one+`, `+anyOf+`}
    OneEntry: {allOf: [{type: string}, {`+one+`, `+anyOf+`}]}
    TwoEntries: {allOf: [{type: string}, {`+one+`}, {`+anyOf+`}]}
`))
	for _, name := range []string{"Flat", "Beside", "OneEntry", "TwoEntries"} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, "%s is the oneOf's Union", name)
		assert.Len(t, union.Variants, 1, name)
		assert.Contains(t, union.Unmodeled, "openapi:anyOf", name)
		var warned []string
		for _, diagnostic := range diags {
			if diagnostic.Severity == ir.SeverityWarning && strings.HasSuffix(string(diagnostic.Provenance.Pointer), "/"+name) {
				warned = append(warned, diagnostic.Message)
			}
		}
		require.Len(t, warned, 1, name)
		assert.Contains(t, warned[0], "share no value", name)
	}
}

// TestUnion_AnElectedUnionOfAPairIsReportedAsTheUnionItLowersTo pins the report
// of an anyOf kept on the second entry of an allOf whose first elects a oneOf
// of a string and null: the position is the Union of the oneOf, not collapsed,
// as one schema writing both is, and the report names that Union, never a
// nullable reference to the oneOf's one non-null branch.
func TestUnion_AnElectedUnionOfAPairIsReportedAsTheUnionItLowersTo(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    Two: {allOf: [{oneOf: [{type: string}, {type: 'null'}]}, {anyOf: [{type: string}]}]}
`))
	_, ok := typeByName(doc, "Two").(*ir.Union)
	require.True(t, ok, "the position is the Union of its oneOf")
	var reported []string
	for _, diagnostic := range diags {
		if diagnostic.Provenance.Pointer == "/components/schemas/Two/allOf/1" {
			reported = append(reported, diagnostic.Message)
		}
	}
	require.Len(t, reported, 1)
	assert.Contains(t, reported[0], "lowered to the Union of its oneOf")
	assert.NotContains(t, reported[0], "nullable reference")
}

// TestUnion_ANullBranchOfAPairIsDeadWhereTheOtherKeepsNullOut pins a branch of
// the anyOf an object or null elects that is a $ref to null alone: no variant
// where the oneOf
// passed over keeps null out, kept with the warning, an inline null branch
// beside it lifted as ever; a variant where the oneOf admits null.
func TestUnion_ANullBranchOfAPairIsDeadWhereTheOtherKeepsNullOut(t *testing.T) {
	t.Parallel()
	const objp = "{type: object, properties: {x: {type: string}}}"
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    Null: {type: 'null'}
    Dead: {type: [object, 'null'], oneOf: [{type: object}], anyOf: [`+objp+`, {$ref: '#/components/schemas/Null'}]}
    Both: {type: [object, 'null'], oneOf: [{type: object}], anyOf: [`+objp+`, {type: 'null'}, {$ref: '#/components/schemas/Null'}]}
    Open: {type: [object, 'null'], oneOf: [{type: [object, 'null']}], anyOf: [`+objp+`, {$ref: '#/components/schemas/Null'}]}
`))
	for name, variants := range map[string]int{"Dead": 1, "Both": 1, "Open": 2} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, name)
		assert.Len(t, union.Variants, variants, name)
		_, kept := union.Unmodeled["openapi:anyOf/"+map[string]string{"Dead": "1", "Both": "2", "Open": "1"}[name]]
		assert.Equal(t, variants == 1, kept, name)
	}
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/Dead"))
}

// TestUnion_ADeadNullBranchOfAPairIsReportedByTheNullKeptOut holds that the
// warning for a branch of a pair admitting nothing but a null the rest keeps
// out names it so, at the union, beside a body of strings or none, where no
// body admits objects.
func TestUnion_ADeadNullBranchOfAPairIsReportedByTheNullKeptOut(t *testing.T) {
	t.Parallel()
	const pair = "oneOf: [{type: string}], anyOf: [{type: string, minLength: 1}, {$ref: '#/components/schemas/Null'}]"
	_, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Null: {type: 'null'}
    Flat: {oneOf: [{$ref: '#/components/schemas/Null'}, {type: string}], anyOf: [{type: string, minLength: 1}]}
    Body: {type: [string, 'null'], `+pair+`}
    Beside: {allOf: [{type: [string, 'null']}], `+pair+`}
`))
	for name, want := range map[string]string{
		"Flat/oneOf":   "1 of the 2 branches of this oneOf shares no value with the rest of the schema (oneOf/0: null)",
		"Body/anyOf":   "1 of the 2 branches of this anyOf shares no value with the rest of the schema (anyOf/1: null)",
		"Beside/anyOf": "1 of the 2 branches of this anyOf shares no value with the rest of the schema (anyOf/1: null)",
	} {
		var messages []string
		for _, diagnostic := range diags {
			if diagnostic.Severity == ir.SeverityWarning && strings.HasSuffix(string(diagnostic.Provenance.Pointer), "/"+name) {
				messages = append(messages, diagnostic.Message)
			}
		}
		require.Len(t, messages, 1, name)
		assert.Contains(t, messages[0], want, name)
	}
}

// TestUnion_APairWhoseElectedVariantsAllAdmitNullAloneKeepsThem holds that
// where every variant of the union a position elects admits null alone and
// the other union keeps null out, every branch is dead: the two share no
// value, which their one warning says, and the position lowers as what
// nothing else says, keeping both, in every spelling.
func TestUnion_APairWhoseElectedVariantsAllAdmitNullAloneKeepsThem(t *testing.T) {
	t.Parallel()
	const null, other = "{$ref: '#/components/schemas/Null'}", "anyOf: [{$ref: '#/components/schemas/P'}, {type: string}]"
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Null: {type: 'null'}
    P: {type: object, properties: {x: {type: string}}}
    Flat: {oneOf: [`+null+`], `+other+`}
    WithNull: {oneOf: [{type: 'null'}, `+null+`], `+other+`}
    One: {allOf: [{oneOf: [`+null+`], `+other+`}]}
    Two: {allOf: [{oneOf: [`+null+`]}, {`+other+`}]}
`))
	warned := map[string]int{}
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityWarning {
			warned[strings.Split(string(diagnostic.Provenance.Pointer), "/")[3]]++
		}
	}
	for _, name := range []string{"Flat", "WithNull", "One", "Two"} {
		scalar, ok := typeByName(doc, name).(*ir.Scalar)
		require.True(t, ok, "%s is the top type; got %T", name, typeByName(doc, name))
		assert.NotEmpty(t, scalar.Unmodeled, "%s keeps both unions", name)
		assert.Equal(t, 1, warned[name], name)
	}
}

// TestUnion_APrincipalEntryWhoseUnionSharesNoKindWithItsTypeWarnsOnce holds
// that an allOf entry writing a type and a oneOf sharing no kind, standing for
// the position alone or beside an annotation, draws the one warning that the
// conjuncts share no value at the position, not a second at the entry.
func TestUnion_APrincipalEntryWhoseUnionSharesNoKindWithItsTypeWarnsOnce(t *testing.T) {
	t.Parallel()
	_, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Alone: {allOf: [{type: integer, oneOf: [{type: string}, {type: boolean}]}]}
    Annotated: {allOf: [{description: d}, {type: integer, oneOf: [{type: string}, {type: boolean}]}]}
`))
	warned := map[string]int{}
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityWarning {
			warned[strings.Split(string(diagnostic.Provenance.Pointer), "/")[3]]++
		}
	}
	assert.Equal(t, map[string]int{"Alone": 1, "Annotated": 1}, warned)
}

// TestUnion_APairOnTwoEntriesReadsAUnionBranchsNull pins the reference to a
// oneOf and an anyOf on two allOf entries whose oneOf's one branch is a union,
// inline or behind a $ref, admitting no null: not nullable, as on one schema,
// each union's null being its branches'.
func TestUnion_APairOnTwoEntriesReadsAUnionBranchsNull(t *testing.T) {
	t.Parallel()
	const anyOf = "{anyOf: [{type: 'null'}, {type: integer}]}"
	doc, _ := schema.LowerSpec(t, openapitest.ComponentSpec(`    U: {oneOf: [{type: string}, {type: integer}]}
    Flat: {oneOf: [{$ref: '#/components/schemas/U'}], anyOf: [{type: 'null'}, {type: integer}]}
    Ref: {allOf: [{oneOf: [{$ref: '#/components/schemas/U'}]}, `+anyOf+`]}
    Inline: {allOf: [`+anyOf+`, {oneOf: [{oneOf: [{type: string}, {type: integer}]}]}]}
    C: {type: object, properties: {f: {$ref: '#/components/schemas/Flat'}, r: {$ref: '#/components/schemas/Ref'}, i: {$ref: '#/components/schemas/Inline'}}}
`))
	model, ok := typeByName(doc, "C").(*ir.Model)
	require.True(t, ok)
	require.Len(t, model.Properties, 3)
	for _, property := range model.Properties {
		assert.False(t, property.Type.Nullable, property.Name.Source)
	}
}

// TestUnion_APairElectingAValueSetOfNullAloneWarnsWhereItSharesNoValue holds
// that a oneOf of null alone written as a value set, elected over an anyOf
// sharing no value with it, draws the one warning that the conjuncts share no
// value on one schema, on entries of an allOf and beside an allOf of an object
// body, and that two sharing the null draw none.
func TestUnion_APairElectingAValueSetOfNullAloneWarnsWhereItSharesNoValue(t *testing.T) {
	t.Parallel()
	_, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    Flat: {oneOf: [{enum: [null]}], anyOf: [{type: string}]}
    Const: {oneOf: [{const: null}], anyOf: [{type: integer}]}
    Entries: {allOf: [{oneOf: [{enum: [null]}]}, {anyOf: [{type: string}]}]}
    BesideObject: {allOf: [{type: object}], oneOf: [{const: null}], anyOf: [{type: integer}]}
    Shared: {oneOf: [{enum: [null]}], anyOf: [{type: 'null'}]}
`))
	warned := map[string][]string{}
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityWarning {
			name := string(diagnostic.Provenance.Pointer)[strings.LastIndexByte(string(diagnostic.Provenance.Pointer), '/')+1:]
			warned[name] = append(warned[name], diagnostic.Message)
		}
	}
	for _, name := range []string{"Flat", "Const", "Entries", "BesideObject"} {
		require.Len(t, warned[name], 1, name)
		assert.Contains(t, warned[name][0], "share no value", name)
	}
	assert.Empty(t, warned["Shared"])
}

// TestUnion_TwoUnionsSharingNullAloneBesideAnInlineBodyAdmittingNullAreKept
// pins a oneOf of an object or null and an anyOf of a string or null, which
// share null alone, beside an inline string or null, beside the allOf, on one
// entry and on two, and with no body: only null survives, so each is the
// closed empty Enum behind a nullable reference, keeping both unions.
func TestUnion_TwoUnionsSharingNullAloneBesideAnInlineBodyAdmittingNullAreKept(t *testing.T) {
	t.Parallel()
	const one, anyOf = "oneOf: [{type: object, properties: {x: {type: string}}}, {type: 'null'}]", "anyOf: [{type: string}, {type: 'null'}]"
	doc, _ := schema.LowerSpec(t, openapitest.ComponentSpec(`    Beside: {allOf: [{type: [string, 'null']}], `+one+`, `+anyOf+`}
    OneEntry: {allOf: [{type: [string, 'null']}, {`+one+`, `+anyOf+`}]}
    TwoEntries: {allOf: [{type: [string, 'null']}, {`+one+`}, {`+anyOf+`}]}
    NoBody: {allOf: [{`+one+`}, {`+anyOf+`}]}
`))
	for _, name := range []string{"Beside", "OneEntry", "TwoEntries", "NoBody"} {
		enum, ok := typeByName(doc, name).(*ir.Enum)
		require.True(t, ok, "%s admits null alone", name)
		assert.Empty(t, enum.Members, name)
		assert.Len(t, enum.Unmodeled, 2, "%s keeps both unions: %v", name, enum.Unmodeled)
	}
}

// TestUnion_AShapelessUnionSharingNoKindWithAScalarWarnsBesideItsKeywords pins
// a oneOf of null alone beside a string's own keywords: the string keeping the
// oneOf, with the one warning that the conjuncts share no value, as beside an
// allOf of the string; beside an object's keywords it draws none, as pinned
// where a branch restates the object's properties.
func TestUnion_AShapelessUnionSharingNoKindWithAScalarWarnsBesideItsKeywords(t *testing.T) {
	t.Parallel()
	_, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    Flat: {type: string, oneOf: [{type: 'null'}]}
    Beside: {allOf: [{type: string}], oneOf: [{type: 'null'}]}
`))
	warned := map[string]int{}
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityWarning {
			warned[strings.Split(string(diagnostic.Provenance.Pointer), "/")[3]]++
		}
	}
	assert.Equal(t, map[string]int{"Flat": 1, "Beside": 1}, warned)
}

// TestUnion_TwoUnionsApartAreNamedTheOneOfFirst pins the order the warning
// that a oneOf and an anyOf share no value names them in: the keywords beside
// the allOf before its entries, the oneOf before the anyOf, a union admitting
// nothing alone named so.
func TestUnion_TwoUnionsApartAreNamedTheOneOfFirst(t *testing.T) {
	t.Parallel()
	const a, b = "[{type: string, enum: [a]}]", "[{type: string, enum: [b]}]"
	_, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    Flat: {anyOf: `+b+`, oneOf: `+a+`}
    Mixed: {allOf: [{anyOf: `+b+`}], oneOf: `+a+`}
    Entries: {allOf: [{anyOf: `+b+`}, {oneOf: `+a+`}]}
    False: {anyOf: [{type: integer}], oneOf: [false]}
`))
	want := map[string]string{
		"Flat":    "(oneOf: 1 value, anyOf: 1 value)",
		"Mixed":   "(oneOf: 1 value, allOf/0/anyOf: 1 value)",
		"Entries": "(allOf/0/anyOf: 1 value, allOf/1/oneOf: 1 value)",
		"False":   "(oneOf: no value, anyOf: integer)",
	}
	for name, names := range want {
		var warned []string
		for _, diagnostic := range diags {
			if diagnostic.Severity == ir.SeverityWarning && strings.HasSuffix(string(diagnostic.Provenance.Pointer), "/"+name) {
				warned = append(warned, diagnostic.Message)
			}
		}
		require.Len(t, warned, 1, name)
		assert.Contains(t, warned[0], names, name)
	}
}

// TestUnion_AConstNullPairBesideARefWarnsOnceWhereverWritten pins a oneOf of
// const null and an anyOf admitting no null, beside a $ref to an object,
// beside an allOf of it, on one entry and on two: each draws the one warning
// that the conjuncts share no value.
func TestUnion_AConstNullPairBesideARefWarnsOnceWhereverWritten(t *testing.T) {
	t.Parallel()
	const one = "oneOf: [{const: null}]"
	const anyOf = "anyOf: [{type: integer}, {type: object, properties: {p: {type: string}}, required: [p]}]"
	_, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    T: {type: object, properties: {a: {type: string}}}
    Flat: {$ref: '#/components/schemas/T', `+one+`, `+anyOf+`}
    Beside: {allOf: [{$ref: '#/components/schemas/T'}], `+one+`, `+anyOf+`}
    OneEntry: {allOf: [{$ref: '#/components/schemas/T'}, {`+one+`, `+anyOf+`}]}
    TwoEntries: {allOf: [{$ref: '#/components/schemas/T'}, {`+one+`}, {`+anyOf+`}]}
`))
	warned := map[string][]string{}
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityWarning {
			name := strings.Split(string(diagnostic.Provenance.Pointer), "/")[3]
			warned[name] = append(warned[name], diagnostic.Message)
		}
	}
	for _, name := range []string{"Flat", "Beside", "OneEntry", "TwoEntries"} {
		require.Len(t, warned[name], 1, name)
		assert.Contains(t, warned[name][0], "share no value", name)
	}
}

// nullableBodySpellings writes a oneOf and an anyOf beside an object admitting
// null flat, beside an allOf of it, on one entry and on two.
func nullableBodySpellings(oneOf, anyOf string) string {
	const body = "type: [object, 'null'], properties: {a: {type: string}}"
	return `    Flat: {` + body + `, ` + oneOf + `, ` + anyOf + `}
    Beside: {allOf: [{` + body + `}], ` + oneOf + `, ` + anyOf + `}
    OneEntry: {allOf: [{` + body + `}, {` + oneOf + `, ` + anyOf + `}]}
    TwoEntries: {allOf: [{` + body + `}, {` + oneOf + `}, {` + anyOf + `}]}
`
}

// keepsBothOnItsModel asserts that each spelling nullableBodySpellings writes
// is the body's Model keeping both unions, and returns its warnings by name.
func keepsBothOnItsModel(t *testing.T, oneOf, anyOf string) map[string][]string {
	t.Helper()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(nullableBodySpellings(oneOf, anyOf)))
	warned := map[string][]string{}
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityWarning {
			name := strings.Split(string(diagnostic.Provenance.Pointer), "/")[3]
			warned[name] = append(warned[name], diagnostic.Message)
		}
	}
	for _, name := range []string{"Flat", "Beside", "OneEntry", "TwoEntries"} {
		model, ok := typeByName(doc, name).(*ir.Model)
		require.True(t, ok, "%s is the body's Model", name)
		assert.Contains(t, model.Unmodeled, "openapi:oneOf", name)
		assert.Contains(t, model.Unmodeled, "openapi:anyOf", name)
	}
	return warned
}

// TestUnion_AUnionPassedOverLeavingTheBodyNullAloneIsApartWhereverWritten
// pins an anyOf of a string or null, which leaves an object admitting null
// null alone, passed over for a oneOf of a union admitting no null: the
// position is the body keeping both, with one warning in each spelling.
func TestUnion_AUnionPassedOverLeavingTheBodyNullAloneIsApartWhereverWritten(t *testing.T) {
	t.Parallel()
	warned := keepsBothOnItsModel(t, "oneOf: [{oneOf: [{type: string}, {type: integer}]}]",
		"anyOf: [{type: string}, {type: 'null'}]")
	for _, name := range []string{"Flat", "Beside", "OneEntry", "TwoEntries"} {
		require.Len(t, warned[name], 1, name)
		assert.Contains(t, warned[name][0], "share no value", name)
	}
}

// TestUnion_APairSharingNullAloneWithANullableBodyIsNullAloneWhereverWritten
// pins a oneOf of an object or null and an anyOf of a string or null beside
// an object admitting null, all three sharing null alone: only null survives,
// so the position is the closed empty Enum behind a nullable reference keeping
// both, in each spelling, the one warning naming at the oneOf its object
// branch, which the rest leaves dead.
func TestUnion_APairSharingNullAloneWithANullableBodyIsNullAloneWhereverWritten(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(nullableBodySpellings(
		"oneOf: [{type: object, properties: {x: {type: string}}}, {type: 'null'}]", "anyOf: [{type: string}, {type: 'null'}]")))
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityWarning {
			assert.True(t, strings.HasSuffix(string(diagnostic.Provenance.Pointer), "/oneOf"), "%s: %s", diagnostic.Provenance.Pointer, diagnostic.Message)
			assert.Contains(t, diagnostic.Message, "oneOf/0: object")
		}
	}
	for _, name := range []string{"Flat", "Beside", "OneEntry", "TwoEntries"} {
		enum, ok := typeByName(doc, name).(*ir.Enum)
		require.True(t, ok, "%s admits null alone", name)
		assert.Empty(t, enum.Members, name)
		assert.Contains(t, enum.Unmodeled, "openapi:oneOf", name)
		assert.Contains(t, enum.Unmodeled, "openapi:anyOf", name)
	}
}
