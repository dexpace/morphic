// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"testing"

	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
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
// one: no union passed over, none written, and no null read past a cut.
func TestConjunction_ReadersOfNoUnionReadNothing(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", `    Plain: {type: string}
`))
	plain := conjunctionSchema(t, lowerer, "Plain")
	none := conjunction{elected: -1}
	assert.Nil(t, none.passed())
	assert.Nil(t, unionsOf(nil, ""))
	assert.False(t, nullReadCut(lowerer.Ctx, plain, none))
}

// TestConjunction_ANullReadBegunInAnotherReadsNothing holds nullReadCut to
// reading nothing while another such reading is open in the run, so no
// reading of a union waits on its own.
func TestConjunction_ANullReadBegunInAnotherReadsNothing(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", `    T: {type: string}
    U: {allOf: [{$ref: '#/components/schemas/T'}], oneOf: [{type: 'null'}]}
`))
	position := conjunctionSchema(t, lowerer, "U")
	c := readConjunction(lowerer.Ctx, position)
	_, ok := c.electedUnion()
	require.True(t, ok)
	open := lowering.ReadOncePerRun(lowerer.Ctx, nullCutsOpen{}, func() *nullCutWalks { return &nullCutWalks{} })
	open.reading = true
	t.Cleanup(func() { open.reading = false })
	assert.False(t, nullReadCut(lowerer.Ctx, position, c))
}

// TestConjunction_ACutRestReadsWhatItsEntriesDeclare holds cutRest to the
// kinds a schema's own type and each inline entry's declare, an entry stating
// nothing aside, with null where what its inline keywords admit holds it.
func TestConjunction_ACutRestReadsWhatItsEntriesDeclare(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", `    S: {allOf: [true, {type: [string, integer]}], type: [string, boolean]}
`))
	position := conjunctionSchema(t, lowerer, "S")
	rest := cutRest(lowerer.Ctx, position, admitted{kinds: kindNull}, false)
	assert.Equal(t, kindOfType(statement.KindString)|kindNull, rest.kinds)
	assert.Equal(t, rest.kinds, rest.bodyKinds)
	assert.True(t, rest.bodyNull)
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

// TestConjunctsIn_ANilSchemaWritesNone pins the guards of the two readers of
// what a schema conjoins beside its own keywords: a nil schema writes no
// reference and no allOf.
func TestConjunctsIn_ANilSchemaWritesNone(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	assert.Empty(t, conjunctsIn(lowerer.Ctx, nil))
	assert.Empty(t, allOfIn(nil))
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
	assert.Empty(t, diagRefusedBranches(lowerer.Ctx, kept, "/components/schemas/Kept"))
	assert.Empty(t, diagUnionApartFromBody(lowerer.Ctx, conjunctionSchema(t, lowerer, "Composed"), "/components/schemas/Composed"))
	assert.Empty(t, keptEntryUnion(lowerer.Ctx, lowerer.Types, kept, "/components/schemas/Kept", builtPosition{}))
}
