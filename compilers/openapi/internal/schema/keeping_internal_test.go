// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// componentOf returns the fixture over a document declaring components, the
// statement of the component schema named name, and its pointer.
func componentOf(t *testing.T, components, name string) (*Lowerer, *statement.Statement, jsontext.Pointer) {
	t.Helper()
	lowerer, diags := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", components))
	openapitest.RequireNoErrorDiags(t, diags)
	decl, ok := lowerer.Doc.Components.Schemas.Get(name)
	require.True(t, ok, name)
	return lowerer, lowerer.Ctx.Statements().Of(decl), jsontext.Pointer("/components/schemas/" + name)
}

// TestAddPendingKeeping_AddsOnlyAKeyTheSchemaWrites pins a keeping listing keys
// its schema does not write, an exclusive flag among them, whose bound a
// pending keep reads off what is written: nothing is added for them, the keys
// written are.
func TestAddPendingKeeping_AddsOnlyAKeyTheSchemaWrites(t *testing.T) {
	t.Parallel()
	lowerer, schema, at := lowererDeclaringS(t)
	var pendingKeeps annotation.PendingKeeps
	keepingValue := keeping{keys: []string{"exclusiveMinimum", "maxLength", "readOnly"}, reason: ir.ReasonDegradedLowering,
		keep: func(*ir.Unmodeled, []string) []ir.Diagnostic { return nil }}
	addPendingKeeping(lowerer.Ctx, &pendingKeeps, positionSite(at), schema, keepingValue)
	assert.Equal(t, []string{"readOnly"}, pendingKeeps.Keywords(), "what S does not write is no pending keep")
}

// TestConjunctSiteAt_NamesTheEntryWritingAKeptValue pins who writes what a
// principal's build keeps, by where it is written: the principal, an entry
// beside it, or the position.
func TestConjunctSiteAt_NamesTheEntryWritingAKeptValue(t *testing.T) {
	t.Parallel()
	lowerer, schemaStatement, at := componentOf(t, "    S: {allOf: [{type: string}, {description: d}], description: e}\n", "S")
	comp := allOfEntries(lowerer.Ctx, schemaStatement.Schema, at)
	principal := at + "/allOf/0"

	beside := conjunctSiteAt(comp.pointer, comp.entries, at+"/allOf/1/description", principal)
	assert.Equal(t, annotation.WritesBeside, beside.Role)
	assert.Equal(t, at+"/allOf/1", beside.Pointer)
	lowered := conjunctSiteAt(comp.pointer, comp.entries, principal+"/type", principal)
	assert.Equal(t, annotation.WritesLoweredFrom, lowered.Role)
	assert.Equal(t, principal, lowered.Pointer)
	assert.Equal(t, positionSite(at), conjunctSiteAt(comp.pointer, comp.entries, at+"/description", principal))
}

// TestKeptAllOfEntrySite_ReportsWhatItKeepsApartByItsConjuncts pins the report a kept
// entry draws of the keywords its key holds apart: who writes them otherwise,
// at the entry.
func TestKeptAllOfEntrySite_ReportsWhatItKeepsApartByItsConjuncts(t *testing.T) {
	t.Parallel()
	lowerer, schemaStatement, at := componentOf(t, "    S: {allOf: [{type: string}, {x-k: 1}], x-k: 2}\n", "S")
	comp := allOfEntries(lowerer.Ctx, schemaStatement.Schema, at)
	entry := comp.entries[1]
	held := keptEntrySite(lowerer.Ctx, comp.pointer, comp.subject(), keptEntry{entry: entry}, entrySiteAt(comp, entry.pointer, annotation.WritesBeside),
		func(keptEntry) ir.Diagnostic { return ir.Diagnostic{} })
	require.NotZero(t, held.ApartReport)

	diags := runTrackersOf(lowerer.Ctx).settlementHandlers.apartReports[held.ApartReport-1]([]string{"x-k"})
	require.Len(t, diags, 1)
	assert.Equal(t, entry.pointer, diags[0].Provenance.Pointer)
	assert.Contains(t, diags[0].Message, "the keywords beside this allOf write x-k otherwise than this inline entry")
}

type testCarrierXMLKeeper struct {
	keptAt *[]jsontext.Pointer
}

var _ CarrierKeywordKeeper = testCarrierXMLKeeper{}

func (keeper testCarrierXMLKeeper) KeepCarrierKeyword(keyword string, _ *ir.Unmodeled, _ *statement.Schema, pointer jsontext.Pointer) ([]ir.Diagnostic, bool) {
	if keyword != "xml" {
		return nil, false
	}
	*keeper.keptAt = append(*keeper.keptAt, pointer)
	return nil, true
}

// TestKeepRefSiteKeywords_AnEntryKeepsWhatItsCarrierKeeps pins an entry a
// carrier's position keeps, writing a keyword the carrier has a keeper for
// otherwise than the position: the carrier's keeper keeps it, at the entry.
func TestKeepRefSiteKeywords_AnEntryKeepsWhatItsCarrierKeeps(t *testing.T) {
	t.Parallel()
	lowerer, schemaStatement, at := componentOf(t, "    Str: {type: string}\n"+
		"    P: {allOf: [{$ref: '#/components/schemas/Str'}, {xml: {name: a}}], xml: {name: b}}\n", "P")
	target := ir.TypeRef{Target: lowerer.Ctx.IDs().ForPointer("/components/schemas/Str")}
	var keptAt []jsontext.Pointer
	var pendingKeeps annotation.PendingKeeps
	KeepRefSiteKeywords(lowerer.Ctx, lowerer.Types, &pendingKeeps, schemaStatement, target, at, testCarrierXMLKeeper{keptAt: &keptAt})
	assert.Equal(t, []jsontext.Pointer{at + "/allOf/1"}, keptAt, "the entry's xml is the carrier's to keep")
}

// TestKeepValidationOnlyKeyword_RecordsWhatItCannotKeep pins a
// validation-only keyword no JSON holds: refused, kept nowhere, and its site
// recorded as discarded, so what it names is pruned. A keeping the node's
// pending keeps settle is refused by the pending keeps first, so a direct
// keeper is held here.
func TestKeepValidationOnlyKeyword_RecordsWhatItCannotKeep(t *testing.T) {
	t.Parallel()
	lowerer, schemaStatement, at := componentOf(t, "    S: {type: string, not: {foo: .nan}}\n", "S")
	var unmodeled ir.Unmodeled
	diags := keepValidationOnlyKeyword(lowerer.Ctx, &unmodeled, schemaStatement.Schema, "not", at)
	require.Len(t, diags, 1)
	assert.Equal(t, at+"/not", diags[0].Provenance.Pointer)
	assert.Empty(t, unmodeled)
	assert.Equal(t, []ir.Provenance{{Pointer: at + "/not"}}, DiscardedSites(lowerer.Ctx))
}

// TestLoweredTypeKinds_ReadsAWordAsItsScalarLowers pins the kinds a type word
// admits to what a schema writing it alone lowers to: a word no dialect
// defines admits the string its scalar is over (baseForType).
func TestLoweredTypeKinds_ReadsAWordAsItsScalarLowers(t *testing.T) {
	t.Parallel()
	assert.Equal(t, ir.PrimitiveString, baseForType("file"))
	assert.Equal(t, kindString, kindsOfTypeNameOrString("file"))
	assert.Equal(t, kindObject, kindsOfTypeNameOrString(statement.KindObject))
}
