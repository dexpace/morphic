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

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestRefNullRef_AnUnresolvedRefIsNotNullable pins the guard on the second half
// of the question. A $ref site admits null as its own keywords and its target
// jointly say; a reference no binding resolved has no target to ask, and must
// read as not-nullable rather than dereference nothing.
func TestRefNullRef_AnUnresolvedRefIsNotNullable(t *testing.T) {
	t.Parallel()
	js := &oas3.JSONSchema[oas3.Referenceable]{}
	valErrs, err := marshaller.Unmarshal(t.Context(),
		strings.NewReader("$ref: '#/components/schemas/Missing'"), js)
	require.NoError(t, err)
	require.Empty(t, valErrs, "the fixture parses cleanly")

	ref, diags := refNullRef(NewRawLowerer(&soa.OpenAPI{}).Ctx, "type/x", Standalone(js), siteAt("/x"))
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
		js := &oas3.JSONSchema[oas3.Referenceable]{}
		valErrs, err := marshaller.Unmarshal(t.Context(), strings.NewReader(src), js)
		require.NoError(t, err)
		require.Empty(t, valErrs)
		return js.GetSchema()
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
	nullsValue := newNulls(NewRawLowerer(&soa.OpenAPI{}).Ctx)
	assert.Equal(t, nullReadingAlikeUnderBothPolicies(nullUnconstrained), nullsValue.conjunct(nil, nullSite{}))
	assert.Equal(t, nullReadingAlikeUnderBothPolicies(nullUnconstrained), nullsValue.conjunct(Standalone(openapitest.EmptyEitherSchema()), nullSite{}),
		"an entry whose either-value holds neither schema nor bool says nothing either")
}

// TestNullAloneReading_IsTheWholeSchemasReading holds the reading a null branch
// is taken by to the one every Nullable site shares: over a schema whose own
// keywords leave no value but null, it is what reading the whole schema gives,
// under each reading and each dialect's nullable, so the union that lifts the
// branch and the branch lowered alone cannot disagree.
func TestNullAloneReading_IsTheWholeSchemasReading(t *testing.T) {
	t.Parallel()
	schemas := []string{
		`{type: "null"}`, `{type: ["null", "null"]}`, `{enum: [null]}`, `{const: null}`,
		`{type: string, const: null}`, `{type: [string, "null"], enum: [null]}`, `{type: string, enum: [null]}`,
		`{type: object, enum: [null], nullable: true}`, `{type: string, const: null, nullable: true}`,
		`{type: "null", nullable: false}`, `{enum: [null], const: 1}`,
	}
	for _, version := range []string{"3.0.3", "3.1.0"} {
		var body strings.Builder
		for i, s := range schemas {
			body.WriteString("    S" + string(rune('a'+i)) + ": " + s + "\n")
		}
		lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer(version, body.String()))
		for i, src := range schemas {
			if version == "3.0.3" && src == `{type: ["null", "null"]}` {
				continue // 3.0 writes no type list, so it reads this one as left out
			}
			s := componentSchema(t, lowerer, "S"+string(rune('a'+i)))
			got, ok := nullAloneReading(lowerer.Ctx, StatedIn(lowerer, s))
			require.True(t, ok, "%s %s leaves no value but null", version, src)
			nulls := newNulls(lowerer.Ctx)
			assert.Equal(t, nulls.schema(StatedIn(lowerer, s), nullSite{}), got, "%s %s", version, src)
		}
	}
	lowererValue, _ := LoweredFor(t, openapitest.ComponentSpec("    S: {type: [string, \"null\"]}\n"))
	_, ok := nullAloneReading(lowererValue.Ctx, StatedIn(lowererValue, componentSchema(t, lowererValue, "S")))
	assert.False(t, ok, "a type admitting a string leaves more than null")
}

// TestNullAloneReading_ReadsASchemaOnce pins that a schema's reading as a
// branch of null alone is read once a run, since each reader of a union asks of
// every branch, and an enum of nulls costs a read per member: it goes after the
// first read, which no lowering does, so only a remembered answer stays.
func TestNullAloneReading_ReadsASchemaOnce(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpec("    S: {enum: [null]}\n"))
	s := componentSchema(t, lowerer, "S")
	first, ok := nullAloneReading(lowerer.Ctx, StatedIn(lowerer, s))
	require.True(t, ok)
	StatedIn(lowerer, s).Values.Enum = nil
	again, ok := nullAloneReading(lowerer.Ctx, StatedIn(lowerer, s))
	assert.True(t, ok, "the second ask reads what the first read")
	assert.Equal(t, first, again)
}

// TestUnionNullReading_AnUnplacedUnionBesideABodyDistributesNothing pins the
// guard on where a union beside a body is distributed: a schema the bindings
// place nowhere has no position to lower its union at, so it distributes
// nothing and its null branch says nothing of the reference, as beside a body
// that keeps the union whole.
func TestUnionNullReading_AnUnplacedUnionBesideABodyDistributesNothing(t *testing.T) {
	t.Parallel()
	js := &oas3.JSONSchema[oas3.Referenceable]{}
	valErrs, err := marshaller.Unmarshal(t.Context(), strings.NewReader(
		"{type: object, properties: {p: {type: string}}, oneOf: [{type: object}, {type: 'null'}]}"), js)
	require.NoError(t, err)
	require.Empty(t, valErrs, "the fixture parses cleanly")

	loweringContext := NewRawLowerer(&soa.OpenAPI{}).Ctx
	schema := Standalone(js).Schema
	require.True(t, hasUnionSiblings(loweringContext, schema, false), "the union stands beside a body")
	assert.False(t, distributesUnion(loweringContext, schema, false))
	assert.Equal(t, nullReadingAlikeUnderBothPolicies(nullUnconstrained), unionNullReading(loweringContext, schema))
}
