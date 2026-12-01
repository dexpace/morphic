// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// TestBoundRoot_ANumericBoundBesideANumberAsTextIsKeptWhereNoNumberTakesIt pins
// a numeric bound beside a reference to a number carried as text: the alias
// keeps it verbatim with the length beside it, as the referent written flat
// does, while a union holding a number carried as a JSON number beside such
// a branch holds it, that number taking it, and keeps only the length.
func TestBoundRoot_ANumericBoundBesideANumberAsTextIsKeptWhereNoNumberTakesIt(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", ""+
		"    N: {type: string, format: int64}\n"+
		"    ByRef: {$ref: '#/components/schemas/N', minimum: 5, maxLength: 9}\n"+
		"    Either: {anyOf: [{$ref: '#/components/schemas/N'}, {type: integer}], minimum: 5, maxLength: 9}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	byRef, ok := typeByName(doc, "ByRef").(*ir.Scalar)
	require.True(t, ok)
	assert.Nil(t, byRef.Constraints)
	for _, key := range []string{"openapi:minimum", "openapi:maxLength"} {
		assert.Equal(t, ir.ReasonNoIRHome, byRef.Unmodeled[key].Reason, key)
	}
	either, ok := typeByName(doc, "Either").(*ir.Union)
	require.True(t, ok)
	require.NotNil(t, either.Constraints)
	assert.Equal(t, new(ir.BigVal("5")), either.Constraints.Min, "the integer takes the minimum")
	assert.Nil(t, either.Constraints.MaxLength)
	assert.Equal(t, ir.ReasonNoIRHome, either.Unmodeled["openapi:maxLength"].Reason, "no branch's text is a string's")
	assert.NotContains(t, either.Unmodeled, "openapi:minimum")
}

// TestBoundRoot_APrincipalWritingABoundOtherwiseKeepsItUnderItsEntry pins an
// enum or a union principal whose members are text of another kind writing a
// length the position beside its allOf writes too: the position's takes the
// plain key, the principal's, written otherwise, its entry key, and written
// alike the two are one writing, kept once.
func TestBoundRoot_APrincipalWritingABoundOtherwiseKeepsItUnderItsEntry(t *testing.T) {
	t.Parallel()
	const uuid = "['123e4567-e89b-12d3-a456-426614174000']"
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", ""+
		"    Apart: {allOf: [{type: string, format: uuid, enum: "+uuid+", maxLength: 36}], maxLength: 40}\n"+
		"    Alike: {allOf: [{type: string, format: uuid, enum: "+uuid+", maxLength: 36}], maxLength: 36}\n"+
		"    Union: {allOf: [{anyOf: [{type: string, format: date-time}, {type: integer}], maxLength: 5}], maxLength: 9}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	kept := func(name string) map[string]string {
		out := map[string]string{}
		for key, entry := range typeByName(doc, name).Common().Unmodeled {
			out[key] = string(entry.Value) + " " + string(entry.Reason)
		}
		return out
	}
	assert.Equal(t, map[string]string{"openapi:maxLength": "40 no_ir_home", "openapi:allOf/0/maxLength": "36 no_ir_home"}, kept("Apart"))
	assert.Equal(t, map[string]string{"openapi:maxLength": "36 no_ir_home"}, kept("Alike"))
	assert.Equal(t, map[string]string{"openapi:maxLength": "9 no_ir_home", "openapi:allOf/0/maxLength": "5 no_ir_home"}, kept("Union"))
}

// secondsSchemas write a numeric bound beside an instant written as its
// seconds, on an integer or a number: on the Scalar the format hoists, beside
// a reference to one, on an allOf entry beside it and beside an allOf over
// it, on a type list's integer variant, beside a union one branch of which
// is such seconds, and at a property and a carrier over a reference; and,
// for a control, beside a width carried as a JSON number.
var secondsSchemas = []string{
	"T: {type: integer, format: unixtime}",
	"Own: {type: integer, format: unixtime, minimum: 0, maximum: 9}",
	"Fraction: {type: number, format: unixtime, multipleOf: 0.5}",
	"Ref: {$ref: '#/components/schemas/T', minimum: 1}",
	"Voice: {allOf: [{type: integer, format: unixtime}, {minimum: 2}]}",
	"Beside: {allOf: [{type: integer, format: unixtime}], minimum: 3}",
	"List: {type: [integer, string], format: unixtime, minimum: 4}",
	"Either: {anyOf: [{$ref: '#/components/schemas/T'}, {type: integer}], minimum: 5}",
	"Width: {type: integer, format: int64, minimum: 6}",
	"Holder: {type: object, properties: {own: {type: integer, format: unixtime, minimum: 7}, " +
		"viaRef: {$ref: '#/components/schemas/T', maximum: 8}}}",
}

// TestBoundRoot_ANumericBoundBesideAnInstantsSecondsIsKept pins that a
// numeric bound binds only a number that is the value: beside an instant
// written as its seconds, on an integer or a number, at every holder, it
// reaches no Constraints and is kept verbatim with no IR home and one info at
// it, while a width carried as a JSON number holds it. It holds in both
// declaration orders, a referent built before its use or after
// (docs/compilers/openapi.md#numeric-formats).
func TestBoundRoot_ANumericBoundBesideAnInstantsSecondsIsKept(t *testing.T) {
	t.Parallel()
	reversed := slices.Clone(secondsSchemas)
	slices.Reverse(reversed)
	for order, schemas := range map[string][]string{"declared": secondsSchemas, "reversed": reversed} {
		t.Run(order, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec("    "+strings.Join(schemas, "\n    ")+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			nodes := map[string]ir.TypeDef{
				"Own": typeByName(doc, "Own"), "Fraction": typeByName(doc, "Fraction"), "Ref": typeByName(doc, "Ref"),
				"Voice": typeByName(doc, "Voice"), "Beside": typeByName(doc, "Beside"), "Either": typeByName(doc, "Either"),
				"List": doc.Types["type/anonymous/components/schemas/List/type/0"],
				"own":  doc.Types["type/anonymous/components/schemas/Holder/properties/own"],
			}
			for name, kept := range map[string][]string{
				"Own": {"openapi:maximum", "openapi:minimum"}, "Fraction": {"openapi:multipleOf"}, "Ref": {"openapi:minimum"},
				"Voice": {"openapi:minimum"}, "Beside": {"openapi:minimum"}, "Either": {"openapi:minimum"},
				"List": {"openapi:minimum"}, "own": {"openapi:minimum"},
			} {
				require.NotNil(t, nodes[name], name)
				assert.Nil(t, boundsHeldBy(nodes[name]), "%s holds no bound of the seconds", name)
				assert.Equal(t, kept, keptWithNoHome(nodes[name].Common().Unmodeled), name)
			}
			viaRef := propertyOf(t, doc, "Holder", "viaRef")
			assert.Nil(t, viaRef.Constraints)
			assert.Equal(t, []string{"openapi:maximum"}, keptWithNoHome(viaRef.Unmodeled))
			assert.Equal(t, 10, openapitest.CountDiagsAt(diags, diag.UnhomedConstruct, ir.SeverityInfo), "one info at each bound kept")
			width := asKind[*ir.Scalar](t, typeByName(doc, "Width"))
			require.NotNil(t, width.Constraints, "a width carried as a JSON number holds it")
			assert.Equal(t, new(ir.BigVal("6")), width.Constraints.Min)
		})
	}
}

// TestBoundRoot_AnEnumsRootIsItsValueType pins that what an enum's members are
// is its ValueType, not the format beside them: an Enum of strings, its
// members no instant, holds a length and draws no report for it; one an allOf
// entry's format alone types as instants keeps one, its own or a voice's,
// once; one of integers holds a minimum written beside unixtime, and one of
// strings beside a number's text format keeps a minimum as of another kind. A
// union of literals holds what each Literal's ValueType takes, and a
// reference to an Enum of strings holds a length too, in both orders.
func TestBoundRoot_AnEnumsRootIsItsValueType(t *testing.T) {
	t.Parallel()
	schemas := []string{
		"Listed: {type: string, format: date-time, enum: [abc, de], maxLength: 3}",
		"Typed: {enum: ['2020-01-01T00:00:00Z'], allOf: [{format: date-time}], maxLength: 30}",
		"Voiced: {allOf: [{enum: ['2020-01-01T00:00:00Z']}, {format: date-time}, {maxLength: 30}]}",
		"Seconds: {type: integer, format: unixtime, enum: [1, 2], minimum: 0}",
		"Text: {type: string, format: int64, enum: ['1'], maxLength: 4, minimum: 0}",
		"Mixed: {type: [string, integer], format: date-time, enum: ['2020-01-01T00:00:00Z', 1], maxLength: 30, minimum: 0}",
		"Instant: {type: string, format: date-time, enum: ['2020-01-01T00:00:00Z', {a: 1}], maxLength: 30}",
		"ByRef: {$ref: '#/components/schemas/Listed', maxLength: 2}",
		"Holder: {type: object, properties: {viaRef: {$ref: '#/components/schemas/Listed', maxLength: 4}}}",
	}
	reversed := slices.Clone(schemas)
	slices.Reverse(reversed)
	for order, written := range map[string][]string{"declared": schemas, "reversed": reversed} {
		t.Run(order, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec("    "+strings.Join(written, "\n    ")+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			for name, held := range map[string][]string{
				"Listed": {"maxLength"}, "Seconds": {"min"}, "Text": {"maxLength"}, "Mixed": {"maxLength", "min"}, "ByRef": {"maxLength"},
			} {
				assert.Equal(t, held, heldFields(boundsHeldBy(typeByName(doc, name))), name)
				assert.Empty(t, keptWithNoHome(typeByName(doc, name).Common().Unmodeled), name)
			}
			assert.Equal(t, ir.PrimitiveString, asKind[*ir.Enum](t, typeByName(doc, "Listed")).ValueType)
			assert.Equal(t, ir.ReasonDegradedLowering, typeByName(doc, "Text").Common().Unmodeled["openapi:minimum"].Reason,
				"a numeric bound applies to no string")
			for _, name := range []string{"Typed", "Voiced", "Instant"} {
				assert.Nil(t, boundsHeldBy(typeByName(doc, name)), name)
				assert.Equal(t, []string{"openapi:maxLength"}, keptWithNoHome(typeByName(doc, name).Common().Unmodeled), name)
			}
			assert.Equal(t, ir.PrimitiveDatetimeOffset, asKind[*ir.Enum](t, typeByName(doc, "Typed")).ValueType)
			viaRef := propertyOf(t, doc, "Holder", "viaRef")
			assert.Equal(t, []string{"maxLength"}, heldFields(viaRef.Constraints))
			assert.Equal(t, 3, openapitest.CountDiagsAt(diags, diag.UnhomedConstruct, ir.SeverityInfo), "one info at each length kept")
		})
	}
}

// TestBoundRoot_AReferencedValueSetIsReadByItsNodesType pins a bound beside a
// reference to a value set read by the node the set lowers to: a const
// written beside an instant's format, its value no instant, is a Literal of
// a string, and an enum past the budget the top type, so each alias holds a
// length; one whose member converts to no value reads as no set.
func TestBoundRoot_AReferencedValueSetIsReadByItsNodesType(t *testing.T) {
	t.Parallel()
	lowerer, _ := schema.LoweredFor(t, openapitest.ComponentSpec(""+
		"    C: {type: string, format: date-time, const: abc}\n"+
		"    E: {type: string, format: date-time, enum: ['2020-01-01T00:00:00Z', '2021-01-01T00:00:00Z']}\n"+
		"    I: {type: string, format: date-time, enum: [.inf]}\n"+
		"    ByC: {$ref: '#/components/schemas/C', maxLength: 3}\n"+
		"    ByE: {$ref: '#/components/schemas/E', maxLength: 3}\n"+
		"    ByI: {$ref: '#/components/schemas/I', maxLength: 3}\n"))
	lowerer.Ctx.Limits = lowering.Limits{MaxEnumMembers: budget.AtMost(1)}
	diags := schema.LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas())
	doc := lowerer.Document(t)
	for _, name := range []string{"ByC", "ByE"} {
		assert.Equal(t, []string{"maxLength"}, heldFields(boundsHeldBy(typeByName(doc, name))), name)
	}
	assert.Equal(t, []string{"openapi:maxLength"}, keptWithNoHome(typeByName(doc, "ByI").Common().Unmodeled),
		"a member no value reads is no set: the format's instant decides")
	assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.UnhomedConstruct, ir.SeverityInfo))
}

// boundsHeldBy returns the Constraints td holds, nil for a kind holding none.
func boundsHeldBy(td ir.TypeDef) *ir.Constraints {
	switch node := td.(type) {
	case *ir.Scalar:
		return node.Constraints
	case *ir.Enum:
		return node.Constraints
	case *ir.Union:
		return node.Constraints
	default:
		return nil
	}
}

// heldFields returns the value bounds constraints holds, by their JSON names,
// sorted.
func heldFields(constraints *ir.Constraints) []string {
	if constraints == nil {
		return nil
	}
	var out []string
	for name, set := range map[string]bool{
		"min": constraints.Min != nil, "max": constraints.Max != nil, "exclusiveMin": constraints.ExclusiveMin != nil,
		"exclusiveMax": constraints.ExclusiveMax != nil, "multipleOf": constraints.MultipleOf != nil,
		"minLength": constraints.MinLength != nil, "maxLength": constraints.MaxLength != nil, "pattern": constraints.Pattern != "",
	} {
		if set {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// keptWithNoHome returns the keys unmodeled keeps with no IR home, sorted.
func keptWithNoHome(unmodeled ir.Unmodeled) []string {
	var out []string
	for key, entry := range unmodeled {
		if entry.Reason == ir.ReasonNoIRHome {
			out = append(out, key)
		}
	}
	slices.Sort(out)
	return out
}
