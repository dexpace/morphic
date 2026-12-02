// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"testing"

	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// conjunctionSchema returns the schema of the component name lowerer read.
func conjunctionSchema(t *testing.T, lowerer *Lowerer, name string) *statement.Schema {
	t.Helper()
	st := lowerer.Ctx.Statements().At(reftable.DocumentPointer{Doc: reftable.Source, Pointer: jsontext.Pointer("/components/schemas/" + name)})
	require.NotNil(t, st, name)
	return st.Schema
}

// TestConjunction_ReadersOfNoUnionReadNothing holds the readers of a
// conjunction to what they say where it elects no union, or no schema writes
// one: no union passed over, and none written.
func TestConjunction_ReadersOfNoUnionReadNothing(t *testing.T) {
	t.Parallel()
	none := conjunction{elected: -1}
	assert.Nil(t, none.passed())
	assert.Nil(t, unionsOf(nil, ""))
}

// TestConjunction_ACutRestReadsWhatItsEntriesDeclare holds cutRest to the
// kinds a schema's own type and each inline entry's declare, an entry stating
// nothing aside, with null where the body admits it.
func TestConjunction_ACutRestReadsWhatItsEntriesDeclare(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", `    S: {allOf: [true, {type: [string, integer]}], type: [string, boolean]}
`))
	position := conjunctionSchema(t, lowerer, "S")
	for _, bodyAdmitsNull := range []bool{false, true} {
		rest := cutRest(lowerer.Ctx, position, bodyAdmitsNull, false)
		want := kindOfType(statement.KindString)
		if bodyAdmitsNull {
			want |= kindNull
		}
		assert.Equal(t, want, rest.kinds, bodyAdmitsNull)
		assert.Equal(t, rest.kinds, rest.bodyKinds)
		assert.Equal(t, bodyAdmitsNull, rest.bodyNull)
	}
	kind, ok := bodyKind(lowerer.Ctx, position)
	assert.True(t, ok)
	assert.Equal(t, statement.KindString, kind)
}

// TestConjunction_AUnionStandingAloneLowersAsWrittenAlone holds the lowering of
// a union beside a body to the union written alone where the conjunction
// reading says it stands alone, which lowerConjunctionUnion routes there
// first, a collapsed one standing as its reference, and deadBranches to marking no branch of a union no conjunction
// elects.
func TestConjunction_AUnionStandingAloneLowersAsWrittenAlone(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", `    Plain: {type: string}
    U: {oneOf: [{type: string}, {type: integer}]}
    N: {oneOf: [{$ref: '#/components/schemas/Plain'}, {type: 'null'}]}
`))
	position := conjunctionSchema(t, lowerer, "U")
	built, diags := lowerCoDeclaredUnion(lowerer.Ctx, lowerer.Types, 0, position, "/components/schemas/U", stand{})
	assert.Empty(t, diags)
	_, isUnion := built.node.(*ir.Union)
	assert.True(t, isUnion, "the union written alone; got %T", built.node)
	collapsed, diags := lowerCoDeclaredUnion(lowerer.Ctx, lowerer.Types, 0, conjunctionSchema(t, lowerer, "N"), "/components/schemas/N", stand{})
	assert.Empty(t, diags)
	assert.Nil(t, collapsed.node, "a union of a $ref and null is the reference to it")
	assert.Equal(t, ir.TypeID("type/openapi/components/schemas/Plain"), collapsed.id)
	assert.Equal(t, []bool{false, false}, deadBranches(lowerer.Ctx, conjunctionSchema(t, lowerer, "Plain"), position))
}

// TestConjunctsIn_ANilSchemaWritesNone pins the guard of the reader of what a
// schema conjoins beside its own keywords: a nil schema writes no reference
// and no allOf.
func TestConjunctsIn_ANilSchemaWritesNone(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	assert.Empty(t, conjunctsIn(lowerer.Ctx, nil))
}

// TestConjunction_AUnionTheConjunctionDoesNotElectIsReadAsWritten holds the
// readers asked of a union their position's conjunction does not elect, a
// principal's read at another position among them: no kind conjoins it, it
// stands as written beside its body, and which of its keywords is elected
// is read off its own branches.
func TestConjunction_AUnionTheConjunctionDoesNotElectIsReadAsWritten(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", `    U: {type: string, oneOf: [{format: uuid}, {format: email}]}
    V: {oneOf: [{required: [a]}], anyOf: [{type: object}, {type: string}]}
`))
	position, other := conjunctionSchema(t, lowerer, "U"), conjunctionSchema(t, lowerer, "V")
	assert.Equal(t, statement.JSONSchemaTypeName(""), conjoinedKind(lowerer.Ctx, position, other))
	at := standingUnionAt(lowerer.Ctx, other, "/components/schemas/V", stand{of: position})
	assert.Equal(t, other, at.holder)
	assert.Equal(t, position, at.schema, "it stands at the position read")
	assert.True(t, anyOfElected(lowerer.Ctx, position, other), "of V, only the anyOf declares shape")
}

// TestConjunction_ReportsAskedOfNoSuchUnionSayNothing holds the reports of a
// union's dead or refused branches to saying nothing where asked of a schema
// they do not describe: one electing no union, one whose branches the
// closure refuses none of, one writing an allOf, whose conjuncts report it,
// and one whose union is written on no entry.
func TestConjunction_ReportsAskedOfNoSuchUnionSayNothing(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", `    Plain: {type: string}
    Kept: {type: object, properties: {a: {type: string}}, additionalProperties: false, oneOf: [{required: [a]}]}
    Composed: {allOf: [{type: string}], oneOf: [{type: integer}]}
`))
	plain, kept := conjunctionSchema(t, lowerer, "Plain"), conjunctionSchema(t, lowerer, "Kept")
	assert.Empty(t, diagDeadBesideBody(lowerer.Ctx, plain, "/components/schemas/Plain"))
	assert.Empty(t, diagRefusedBranches(lowerer.Ctx, kept, "/components/schemas/Kept", "a node"))
	assert.Empty(t, diagUnionApartFromBody(lowerer.Ctx, conjunctionSchema(t, lowerer, "Composed"), "/components/schemas/Composed", "a node"))
	assert.Empty(t, keptEntryUnion(lowerer.Ctx, kept, "/components/schemas/Kept", builtPosition{}))
}

// TestKeptUnionsInfo_SaysWhatTheUnionIntersectsWith pins the opening of the
// info a union kept beside a schema's body draws: the structural keywords
// beside it where the schema writes one, and the rest of the schema where it
// writes none, as a oneOf and an anyOf alone do, and none where nothing is
// kept (docs/compilers/openapi.md#union-beside-structure).
func TestKeptUnionsInfo_SaysWhatTheUnionIntersectsWith(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", `    Bare: {description: d, oneOf: [{type: string}], anyOf: [{type: integer}]}
    Bodied: {type: string, oneOf: [{type: integer}]}
`))
	for name, opening := range map[string]string{
		"Bare":   "oneOf/anyOf written here intersects with the rest of the schema, and ",
		"Bodied": "oneOf/anyOf co-declared with structural keywords intersects with them, and ",
	} {
		at := jsontext.Pointer("/components/schemas/" + name)
		got := keptUnionsInfo(lowerer.Ctx, conjunctionSchema(t, lowerer, name), at, []string{"oneOf"}, "why")
		require.Len(t, got, 1, name)
		assert.Equal(t, opening+"why; union branches kept verbatim under Unmodeled", got[0].Message, name)
		assert.Empty(t, keptUnionsInfo(lowerer.Ctx, conjunctionSchema(t, lowerer, name), at, nil, "why"), name)
	}
}
