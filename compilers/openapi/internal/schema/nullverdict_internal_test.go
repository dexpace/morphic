// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"strings"
	"testing"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	"github.com/speakeasy-api/openapi/marshaller"
	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestRefNullRef_AnUnresolvedRefIsNotNullable pins the guard on the second half
// of the question. A $ref site admits null as its own keywords and its target
// jointly say; a reference no binding resolved has no target to ask, and must
// read as not-nullable rather than dereference nothing.
func TestRefNullRef_AnUnresolvedRefIsNotNullable(t *testing.T) {
	t.Parallel()
	jsonSchema := &oas3.JSONSchema[oas3.Referenceable]{}
	valErrs, err := marshaller.Unmarshal(t.Context(),
		strings.NewReader("$ref: '#/components/schemas/Missing'"), jsonSchema)
	require.NoError(t, err)
	require.Empty(t, valErrs, "the fixture parses cleanly")

	ref, diags := refNullRef(NewRawLowerer(&soa.OpenAPI{}).Ctx, "type/x", Standalone(jsonSchema), "/x")
	assert.Equal(t, ir.TypeRef{Target: "type/x"}, ref)
	assert.Empty(t, diags)
}

// TestSchemaAdmitsNull_ReadsANullAtAnyDepth pins that no depth cuts the null
// reading: a null any number of schemas down an allOf nest is read, at a depth
// a walk on a budget of 256 schemas fell silent past and well beyond it
// (docs/compilers/openapi.md#nullable), and one ending on no null is read so.
func TestSchemaAdmitsNull_ReadsANullAtAnyDepth(t *testing.T) {
	t.Parallel()
	chain := func(levels int, leaf string) *oas3.Schema {
		src := strings.Repeat("{allOf: [", levels) + leaf + strings.Repeat("]}", levels)
		jsonSchema := &oas3.JSONSchema[oas3.Referenceable]{}
		valErrs, err := marshaller.Unmarshal(t.Context(), strings.NewReader(src), jsonSchema)
		require.NoError(t, err)
		require.Empty(t, valErrs)
		return jsonSchema.GetSchema()
	}
	loweringContext := NewRawLowerer(&soa.OpenAPI{}).Ctx
	for _, levels := range []int{1, 255, 256, 257, 300} {
		assert.True(t, schemaAdmitsNull(loweringContext, StandaloneSchema(chain(levels, "{type: [string, 'null']}"))), "%d levels down", levels)
	}
	assert.False(t, schemaAdmitsNull(loweringContext, StandaloneSchema(chain(300, "{type: string}"))), "a nest ending on no null admits none")
}

// TestNulls_AnEntryWithNoSchemaSaysNothing pins the guard on an
// absent allOf entry. The parser never produces a nil entry, so nothing in the
// corpus reaches it; a conjunct that is not there constrains nothing, which is
// silence rather than a refusal — reading it as forbidding would let one
// missing entry strip a sibling's null.
func TestNulls_AnEntryWithNoSchemaSaysNothing(t *testing.T) {
	t.Parallel()
	loweringContext := NewRawLowerer(&soa.OpenAPI{}).Ctx
	assert.Equal(t, nullVerdictReadingsAlike(nullSaysNothing), nullVerdictReadingsOf(loweringContext, nil))
	assert.Equal(t, nullVerdictReadingsAlike(nullSaysNothing), nullVerdictReadingsOf(loweringContext, Standalone(openapitest.EmptyEitherSchema())),
		"an entry whose either-value holds neither schema nor bool says nothing either")
}

// TestNullAlone_IsTheWholeSchemasReading holds the reading a null branch is
// taken by to the one every Nullable site shares: over a schema whose own
// keywords leave no value but null, a type of null alone deciding over an
// enum beside it, NullAlone is what the schema's verdict gives under each
// reading and each dialect's nullable, so the union that lifts the branch and
// the branch lowered alone cannot disagree.
func TestNullAlone_IsTheWholeSchemasReading(t *testing.T) {
	t.Parallel()
	schemas := []string{
		`{type: "null"}`, `{type: ["null", "null"]}`, `{enum: [null]}`, `{const: null}`,
		`{type: string, const: null}`, `{type: [string, "null"], enum: [null]}`, `{type: string, enum: [null]}`,
		`{type: object, enum: [null], nullable: true}`, `{type: string, const: null, nullable: true}`,
		`{type: "null", nullable: false}`, `{enum: [null], const: 1}`, `{type: "null", enum: [null, a]}`, `{type: "null", enum: [a]}`,
	}
	for _, version := range []string{"3.0.3", "3.1.0"} {
		var body strings.Builder
		for i, s := range schemas {
			body.WriteString("    S" + string(rune('a'+i)) + ": " + s + "\n")
		}
		for _, policy := range []bool{false, true} {
			lowerer, _ := LoweredWith(t, openapitest.ComponentSpecVer(version, body.String()), lowering.Policy{NullableInference: lowering.NullableInference{Disabled: policy}})
			for i, src := range schemas {
				if version == "3.0.3" && src == `{type: ["null", "null"]}` {
					continue // 3.0 writes no type list, so it reads this one as left out
				}
				s := StatedIn(lowerer, componentSchema(t, lowerer, "S"+string(rune('a'+i))))
				require.True(t, leavesOnlyNull(lowerer.Ctx, s), "%s %s leaves no value but null", version, src)
				verdict := nullVerdictReadingsOf(lowerer.Ctx, lowerer.Ctx.Statements().Read(s))
				assert.Equal(t, verdict.selected(lowerer.Ctx) == nullAdmittedByReference, NullAlone(lowerer.Ctx, s), "%s %s", version, src)
			}
		}
	}
	lowererValue, _ := LoweredFor(t, openapitest.ComponentSpec("    S: {type: [string, \"null\"]}\n"))
	assert.False(t, leavesOnlyNull(lowererValue.Ctx, StatedIn(lowererValue, componentSchema(t, lowererValue, "S"))),
		"a type admitting a string leaves more than null")
}

// TestNullVerdictOf_ReadsASchemaOnce pins that a schema's verdict is read once
// a run, since every reader of a union asks of every branch, and an enum of
// nulls costs a read per member: it goes after the first read, which no
// lowering does, so only a remembered answer stays.
func TestNullVerdictOf_ReadsASchemaOnce(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec("    S: {enum: [null]}\n    U: {oneOf: [{type: string}, {type: 'null'}]}\n"))
	for _, name := range []string{"S", "U"} {
		s := StatedIn(lowerer, componentSchema(t, lowerer, name))
		schemaStatement := lowerer.Ctx.Statements().Read(s)
		first := nullVerdictReadingsOf(lowerer.Ctx, schemaStatement)
		require.Equal(t, nullVerdictReadingsAlike(nullAdmittedByReference), first, name)
		s.Values, s.Choice = nil, nil
		assert.Equal(t, first, nullVerdictReadingsOf(lowerer.Ctx, schemaStatement), "%s: the second ask reads what the first read", name)
	}
}

// TestNullVerdictOf_AUnionBesideABodyReadsItsBranches pins that a union's null
// is its branches' wherever it is written and however it lowers: beside a body
// the bindings place nowhere, which no position distributes the union at, its
// null branch admits null for the reference, and the body's type takes it away.
func TestNullVerdictOf_AUnionBesideABodyReadsItsBranches(t *testing.T) {
	t.Parallel()
	jsonSchema := &oas3.JSONSchema[oas3.Referenceable]{}
	valErrs, err := marshaller.Unmarshal(t.Context(), strings.NewReader(
		"{type: object, properties: {p: {type: string}}, oneOf: [{type: object}, {type: 'null'}]}"), jsonSchema)
	require.NoError(t, err)
	require.Empty(t, valErrs, "the fixture parses cleanly")

	loweringContext := NewRawLowerer(&soa.OpenAPI{}).Ctx
	schemaStatement := Standalone(jsonSchema)
	require.True(t, hasUnionSiblings(loweringContext, schemaStatement.Schema), "the union stands beside a body")
	verdict := nullVerdictReadingsOf(loweringContext, schemaStatement)
	branches := ownUnionsNull(loweringContext, schemaStatement.Schema, nullSkip{}, nullVerdictStore(loweringContext).settled)
	assert.Equal(t, nullVerdictReadingsAlike(nullAdmittedByReference), branches, "the null branch is the union's null")
	assert.Equal(t, nullVerdictReadingsAlike(nullForbidden), verdict, "the object type takes it away")
}
