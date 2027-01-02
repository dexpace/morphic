// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// TestCutRead_DisjointAndNarrowedChainsPastBudget pins that a $ref chain past
// maxAdmissionReads beside a contradicting type lowers as the closed bottom
// Model with unsatisfiable-schema just as within the budget, and beside a
// narrowing type keeps the wider $ref verbatim with a diagnostic.
func TestCutRead_DisjointAndNarrowedChainsPastBudget(t *testing.T) {
	t.Parallel()
	makeChain := func(hops int, leaf, sibling string) string {
		var builder strings.Builder
		for i := range hops - 1 {
			fmt.Fprintf(&builder, "    S%03d: {allOf: [{$ref: '#/components/schemas/S%03d'}]}\n", i, i+1)
		}
		fmt.Fprintf(&builder, "    S%03d: %s\n    R: {allOf: [{$ref: '#/components/schemas/S000'}, %s]}\n", hops-1, leaf, sibling)
		return builder.String()
	}
	for _, tc := range []struct {
		hops int
		leaf string
	}{
		{schema.MaxAdmissionReads / 2, "{type: string}"},
		{schema.MaxAdmissionReads/2 + 1, "{type: string}"},
		{schema.MaxAdmissionReads/2 + 1, "{type: 'null'}"},
	} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", makeChain(tc.hops, tc.leaf, "{type: integer}")))
		model, ok := typeByName(doc, "R").(*ir.Model)
		require.True(t, ok, "hops=%d leaf=%s: disjoint conjuncts must lower to closed Model, got %T", tc.hops, tc.leaf, typeByName(doc, "R"))
		assert.Equal(t, ir.AdditionalClosed, model.AdditionalPropertiesMode, "hops=%d leaf=%s", tc.hops, tc.leaf)
		assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/R"), "hops=%d leaf=%s", tc.hops, tc.leaf)
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", makeChain(schema.MaxAdmissionReads/2+1, "{type: [string, integer]}", "{type: integer}")))
	scalar, ok := typeByName(doc, "R").(*ir.Scalar)
	require.True(t, ok, "narrowed chain past budget lowers to scalar, got %T", typeByName(doc, "R"))
	require.NotNil(t, scalar.Base)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveInteger), scalar.Base.Target)
	assert.Contains(t, scalar.Unmodeled, "openapi:$ref")
	assert.True(t, openapitest.HasDiag(diags, diag.DegradedConstruct))
}

// TestNullIntersection_UnchosenUnionsSharingNullAlone pins two unchosen unions
// whose intersection is null alone: each lowers as a closed empty Enum behind
// a nullable reference, whether one branch is pure null or both carry nullable
// variants, while an exclusive oneOf with two null branches refuses null.
func TestNullIntersection_UnchosenUnionsSharingNullAlone(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.1.0", `    NullAcrossUnions:
      anyOf: [{type: [string, 'null']}, {type: integer}]
      allOf:
        - anyOf: [{type: 'null'}, {type: boolean}]
    NullBothVariants:
      anyOf: [{type: [string, 'null']}, {type: integer}]
      allOf:
        - anyOf: [{type: [boolean, 'null']}, {type: array}]
    NullChosenVariant:
      type: [string, 'null']
      anyOf: [{type: [boolean, 'null']}, {type: array}]
    TwoOneOfsNullAlone:
      oneOf: [{type: [string, 'null']}, {type: integer}]
      allOf:
        - oneOf: [{type: 'null'}, {type: boolean}]
    NullPureAnyOf:
      anyOf: [{type: 'null'}]
      allOf:
        - anyOf: [{type: 'null'}, {type: boolean}]
    OneOfNullTwice:
      oneOf: [{type: [string, 'null']}, {type: 'null'}]
      allOf:
        - oneOf: [{type: 'null'}, {type: boolean}]
    OneOfAndAnyOfNullAlone:
      oneOf: [{type: [string, 'null']}, {type: integer}]
      anyOf: [{type: [boolean, 'null']}, {type: array}]
    Holder:
      type: object
      properties:
        across: {$ref: '#/components/schemas/NullAcrossUnions'}
        both: {$ref: '#/components/schemas/NullBothVariants'}
        chosen: {$ref: '#/components/schemas/NullChosenVariant'}
        twoOne: {$ref: '#/components/schemas/TwoOneOfsNullAlone'}
        pure: {$ref: '#/components/schemas/NullPureAnyOf'}
        twice: {$ref: '#/components/schemas/OneOfNullTwice'}
        coDeclared: {$ref: '#/components/schemas/OneOfAndAnyOfNullAlone'}
`)
	doc, diags := parseFull(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	for _, row := range []struct {
		schemaName, prop string
	}{
		{"NullAcrossUnions", "across"},
		{"NullBothVariants", "both"},
		{"NullChosenVariant", "chosen"},
		{"TwoOneOfsNullAlone", "twoOne"},
		{"NullPureAnyOf", "pure"},
		{"OneOfAndAnyOfNullAlone", "coDeclared"},
	} {
		enum, ok := typeByName(doc, row.schemaName).(*ir.Enum)
		require.True(t, ok, "%s lowers to closed empty Enum; got %T", row.schemaName, typeByName(doc, row.schemaName))
		assert.True(t, enum.Closed, row.schemaName)
		assert.Empty(t, enum.Members, row.schemaName)
		assert.True(t, propertyOf(t, doc, "Holder", row.prop).Type.Nullable, "%s reference must be nullable", row.schemaName)
	}
	assert.False(t, propertyOf(t, doc, "Holder", "twice").Type.Nullable, "oneOf admitting null twice refuses null")
}

// TestValueSet_RefWithFormatHoldsFormatWithoutFalseKeep pins that a $ref to a
// typed schema paired with a sibling format and enum/const takes the format's
// primitive as ValueType without keeping format verbatim, while a member not
// fitting the format keeps format.
func TestValueSet_RefWithFormatHoldsFormatWithoutFalseKeep(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Str: {type: string}
    Int: {type: integer}
    UUIDEnum: {$ref: '#/components/schemas/Str', format: uuid, enum: ['00000000-0000-0000-0000-000000000000']}
    Int32Enum: {$ref: '#/components/schemas/Int', format: int32, enum: [1, 2]}
    UUIDConst: {$ref: '#/components/schemas/Str', format: uuid, const: '00000000-0000-0000-0000-000000000000'}
    BadUUID: {$ref: '#/components/schemas/Str', format: uuid, enum: ['not-a-uuid']}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	uuidEnum := asKind[*ir.Enum](t, typeByName(doc, "UUIDEnum"))
	assert.Equal(t, ir.PrimitiveUUID, uuidEnum.ValueType)
	assert.NotContains(t, uuidEnum.Unmodeled, "openapi:format")
	int32Enum := asKind[*ir.Enum](t, typeByName(doc, "Int32Enum"))
	assert.Equal(t, ir.PrimitiveInt32, int32Enum.ValueType)
	assert.NotContains(t, int32Enum.Unmodeled, "openapi:format")
	uuidConst := asKind[*ir.Literal](t, typeByName(doc, "UUIDConst"))
	assert.Equal(t, ir.PrimitiveUUID, uuidConst.ValueType)
	assert.NotContains(t, uuidConst.Unmodeled, "openapi:format")
	badUUID := asKind[*ir.Enum](t, typeByName(doc, "BadUUID"))
	assert.Equal(t, ir.PrimitiveString, badUUID.ValueType)
	assert.Contains(t, badUUID.Unmodeled, "openapi:format")
}

// TestTextBounds_ProvenanceResolvesInSourceDocument pins that text-bound
// provenance and diagnostic pointers on type lists and intersected numeric-text
// bounds point to the conjunct where the bound is written (or the owning schema
// when no conjunct writes the intersected value).
func TestTextBounds_ProvenanceResolvesInSourceDocument(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Beside: {allOf: [{type: [string, boolean], format: int64}], minimum: 31}
    EntryOnly: {type: [string, integer], format: date-time, allOf: [{maxLength: 20}]}
    TighterEntry: {type: [string, integer], format: date-time, maxLength: 30, allOf: [{maxLength: 20}]}
    LCMOnly: {type: string, format: decimal, allOf: [{multipleOf: 2}, {multipleOf: 3}]}
    LCMWithOwn: {type: string, format: decimal, multipleOf: 2, allOf: [{multipleOf: 3}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnmodeledConstruct, "/components/schemas/Beside/minimum"))
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnmodeledConstruct, "/components/schemas/EntryOnly/allOf/0/maxLength"))
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnmodeledConstruct, "/components/schemas/TighterEntry/allOf/0/maxLength"))
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnmodeledConstruct, "/components/schemas/LCMOnly"))
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnmodeledConstruct, "/components/schemas/LCMWithOwn/multipleOf"))
	assert.Equal(t, jsontext.Pointer("/components/schemas/LCMOnly"),
		typeByName(doc, "LCMOnly").Common().Unmodeled["openapi:multipleOf"].Provenance.Pointer)
}

// TestBoundRoot_NamesEncodedValueKindAndSurvivesLongChains pins that unhomed
// text/number bound diagnostics name the encoded IR kind (including unions of
// two kinds), and that 260-hop $ref chains, 260-branch unions, and 260-entry
// allOfs preserve the referent's boundRoot.
func TestBoundRoot_NamesEncodedValueKindAndSurvivesLongChains(t *testing.T) {
	t.Parallel()
	var builder strings.Builder
	builder.WriteString(`    KBytes: {type: string, format: byte, maxLength: 8}
    KDate: {type: string, format: date, maxLength: 10}
    KTime: {type: string, format: time-local, maxLength: 8}
    KDt: {type: string, format: date-time-local, maxLength: 19}
    KDtOff: {type: string, format: date-time, maxLength: 30}
    KDur: {type: string, format: duration, maxLength: 10}
    KURL: {type: string, format: uri, maxLength: 64}
    KUUID: {type: string, format: uuid, maxLength: 36}
    KUnix: {type: integer, format: unixtime, minimum: 0}
    KBoth: {anyOf: [{type: string, format: date-time}, {type: string, format: uuid}], maxLength: 40}
    Empty: {}
    Str: {type: string}
    R0: {type: string, format: date-time}
`)
	for i := 1; i <= 260; i++ {
		fmt.Fprintf(&builder, "    R%d: {$ref: '#/components/schemas/R%d'}\n", i, i-1)
	}
	builder.WriteString("    LongRef: {$ref: '#/components/schemas/R260', maxLength: 30}\n")
	builder.WriteString("    WideAllOf: {allOf: [{$ref: '#/components/schemas/R0'}, " +
		strings.Repeat("{$ref: '#/components/schemas/Empty'}, ", 259) + "{$ref: '#/components/schemas/Empty'}], maxLength: 30}\n")
	builder.WriteString("    WideUnion: {anyOf: [" +
		strings.Repeat("{$ref: '#/components/schemas/Str'}, ", 260) + "{$ref: '#/components/schemas/R0'}], maxLength: 30}\n")

	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", builder.String()))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, wantKind := range map[string]string{
		"KBytes": "a bytes value", "KDate": "a date value", "KTime": "a time value",
		"KDt": "a datetime value", "KDtOff": "a datetime_offset value", "KDur": "a duration value",
		"KURL": "a url value", "KUUID": "a uuid value", "KUnix": "a datetime_offset value",
		"KBoth": "a datetime_offset or uuid value",
	} {
		ptr := "/components/schemas/" + name + "/maxLength"
		if name == "KUnix" {
			ptr = "/components/schemas/KUnix/minimum"
		}
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.UnmodeledConstruct, ir.SeverityInfo, ptr), wantKind, name)
	}
	for _, name := range []string{"LongRef", "WideAllOf", "WideUnion"} {
		assert.Nil(t, irtest.ConstraintsOf(typeByName(doc, name)), "%s must not hold wire length in Constraints", name)
		assert.Equal(t, ir.ReasonUnimplemented, typeByName(doc, name).Common().Unmodeled["openapi:maxLength"].Reason, name)
	}
}

// TestCatchAll_DeepClosedHierarchyCapsDiagnosticMessages pins that deep closed
// hierarchies keep diagnostic messages bounded with exact counts up to the
// summary cap and ", and more" beyond it.
func TestCatchAll_DeepClosedHierarchyCapsDiagnosticMessages(t *testing.T) {
	t.Parallel()
	var builder strings.Builder
	builder.WriteString("    M0: {type: object, properties: {p00: {type: string}}, required: [p00], additionalProperties: false}\n")
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&builder, "    M%d: {allOf: [{$ref: '#/components/schemas/M%d'}, {type: object, properties: {p%02d: {type: string}}, required: [p%02d], additionalProperties: false}]}\n",
			i, i-1, i, i)
	}
	_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", builder.String()))
	msg8 := openapitest.DiagMessageAt(t, diags, diag.UnsatisfiableSchema, ir.SeverityWarning, "/components/schemas/M8/allOf/1/additionalProperties")
	assert.Contains(t, msg8, ", and 3 more")
	msg40 := openapitest.DiagMessageAt(t, diags, diag.UnsatisfiableSchema, ir.SeverityWarning, "/components/schemas/M40/allOf/1/additionalProperties")
	assert.Contains(t, msg40, ", and more")
}

// TestCatchAll_PatternPropertiesHonorsECMAAndBoundsCompileWork pins that
// patternProperties uses the ECMA-262 bounded pattern cache: lookaheads and
// over-budget patterns do not produce false unsatisfiable-schema warnings, and
// \uXXXX escapes match cleanly.
func TestCatchAll_PatternPropertiesHonorsECMAAndBoundsCompileWork(t *testing.T) {
	t.Parallel()
	bomb := strings.Repeat("(a?){1000}", 30)
	_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Base: {type: object, properties: {name: {type: string}, a: {type: string}}, required: [name, a]}
    Lookahead:
      allOf:
        - {$ref: '#/components/schemas/Base'}
        - type: object
          patternProperties: {'^(?!x-)': {type: string}}
          additionalProperties: false
    UnicodeEscape:
      allOf:
        - type: object
          properties: {a: {type: string}}
          required: [a]
        - type: object
          patternProperties: {'^\u0061$': {type: string}}
          additionalProperties: false
    Bomb:
      allOf:
        - {$ref: '#/components/schemas/Base'}
        - type: object
          patternProperties: {'`+bomb+`': {type: string}}
          additionalProperties: false
`))
	assert.Empty(t, openapitest.PointersOf(diags, diag.UnsatisfiableSchema))
}

// TestAdmission_CycleOrderIndependenceAndLinearRing pins that cyclic conjuncts
// settle identically regardless of declaration order and that a 200-node typed
// ring converges cleanly.
func TestAdmission_CycleOrderIndependenceAndLinearRing(t *testing.T) {
	t.Parallel()
	fwd := `    A: {allOf: [{$ref: '#/components/schemas/B'}, {format: date-time}]}
    B: {allOf: [{$ref: '#/components/schemas/A'}, {type: string}]}
`
	rev := `    B: {allOf: [{$ref: '#/components/schemas/A'}, {type: string}]}
    A: {allOf: [{$ref: '#/components/schemas/B'}, {format: date-time}]}
`
	docFwd, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", fwd))
	docRev, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", rev))
	assert.Empty(t, cmp.Diff(docFwd.Types, docRev.Types), "(-forward +reversed)")

	var ring strings.Builder
	for i := range 200 {
		extra := ""
		if i == 0 {
			extra = ", {type: object, properties: {x: {type: string}}}"
		}
		fmt.Fprintf(&ring, "    R%d: {allOf: [{$ref: '#/components/schemas/R%d'}%s]}\n", i, (i+1)%200, extra)
	}
	docRing, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", ring.String()))
	openapitest.RequireNoErrorDiags(t, diags)
	_, ok := typeByName(docRing, "R100").(*ir.Model)
	assert.True(t, ok, "typed ring settles every node to Model")
}

// TestKeepEntriesUnread_CollidingAndDuplicateEntriesAreDeterministic pins that
// colliding unread keywords across allOf entries beside a null-alone union are
// kept whole under entry keys without overwriting, and identical duplicates
// yield identical IR in either order.
func TestKeepEntriesUnread_CollidingAndDuplicateEntriesAreDeterministic(t *testing.T) {
	t.Parallel()
	docA, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Dup: {oneOf: [{type: 'null'}], allOf: [{minLength: 3}, {minLength: 3}]}
    Collide: {oneOf: [{type: 'null'}], allOf: [{minLength: 3}, {minLength: 5}]}
    BesidePos: {oneOf: [{type: 'null'}], minLength: 1, allOf: [{minLength: 3}]}
    PosSame: {oneOf: [{type: 'null'}], minLength: 3, allOf: [{minLength: 3}]}
`))
	docB, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Dup: {oneOf: [{type: 'null'}], allOf: [{minLength: 3}, {minLength: 3}]}
    Collide: {oneOf: [{type: 'null'}], allOf: [{minLength: 5}, {minLength: 3}]}
`))
	assert.Empty(t, cmp.Diff(typeByName(docA, "Dup"), typeByName(docB, "Dup")), "(-first +second)")
	assert.Equal(t, []string{"openapi:allOf/0", "openapi:allOf/1", "openapi:oneOf"}, unmodeledKeys(typeByName(docA, "Collide").Common().Unmodeled))
	assert.Equal(t, []string{"openapi:allOf/0", "openapi:allOf/1", "openapi:oneOf"}, unmodeledKeys(typeByName(docB, "Collide").Common().Unmodeled))
	assert.Equal(t, []string{"openapi:allOf/0", "openapi:minLength", "openapi:oneOf"}, unmodeledKeys(typeByName(docA, "BesidePos").Common().Unmodeled))
	assert.Equal(t, []string{"openapi:minLength", "openapi:oneOf"}, unmodeledKeys(typeByName(docA, "PosSame").Common().Unmodeled))
}

// TestWritesKeywordLeftOut_PendingKeepsAndUnreadKeysGuards pins that keywords
// equating to absence (like uniqueItems: false) neither trigger false entry
// collisions in pendingKeeps nor in keepEntriesUnread.
func TestWritesKeywordLeftOut_PendingKeepsAndUnreadKeysGuards(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Pending: {type: string, uniqueItems: false, allOf: [{uniqueItems: true}]}
    NullUnion: {oneOf: [{type: 'null'}], uniqueItems: false, allOf: [{uniqueItems: true}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Equal(t, []string{"openapi:uniqueItems"}, unmodeledKeys(typeByName(doc, "Pending").Common().Unmodeled))
	assert.Equal(t, []string{"openapi:oneOf", "openapi:uniqueItems"}, unmodeledKeys(typeByName(doc, "NullUnion").Common().Unmodeled))
}

// TestValueSetFilter_PastMaxMemberJudgmentsFallsBackCleanly pins that a union
// of value sets beside many conjuncts exceeding maxMemberJudgments falls back
// without stalling, and that pure-ref allOf rings and deep discriminator chains
// lower cleanly.
func TestValueSetFilter_PastMaxMemberJudgmentsFallsBackCleanly(t *testing.T) {
	t.Parallel()
	var builder strings.Builder
	vals := make([]string, 100)
	for i := range vals {
		vals[i] = fmt.Sprintf("v%03d", i)
	}
	conj := make([]string, 50)
	for i := range conj {
		conj[i] = fmt.Sprintf("{type: string, maxLength: %d}", 10+i)
	}
	builder.WriteString("    BigFilter: {anyOf: [{enum: [" + strings.Join(vals, ", ") + "]}], allOf: [" + strings.Join(conj, ", ") + "]}\n")
	for i := range 80 {
		fmt.Fprintf(&builder, "    Ring%d: {allOf: [{$ref: '#/components/schemas/Ring%d'}]}\n", i, (i+1)%80)
	}
	builder.WriteString("    D0: {type: object, discriminator: {propertyName: kind}, properties: {kind: {type: string}}, required: [kind]}\n")
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(&builder, "    D%d: {allOf: [{$ref: '#/components/schemas/D%d'}, {type: object, properties: {p%d: {type: string}, kind: {type: string}}}]}\n", i, i-1, i)
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", builder.String()))
	assert.True(t, openapitest.HasDiag(diags, diag.CyclicRef))
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityError {
			assert.Equal(t, diag.CyclicRef, diagnostic.Code, diagnostic.Message)
		}
	}
	assert.NotNil(t, typeByName(doc, "BigFilter"))
	assert.NotNil(t, typeByName(doc, "Ring0"))
	d0 := asKind[*ir.Model](t, typeByName(doc, "D0"))
	require.NotNil(t, d0.Discriminator)
	assert.Len(t, d0.Discriminator.Mapping, 31)
}
