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

// TestClaimKeeping_ClaimsOnlyAKeyTheSchemaWrites pins a keeping listing keys
// its schema does not write, an exclusive flag among them, whose bound a claim
// reads off what is written: nothing is claimed of them, the keys written are.
func TestClaimKeeping_ClaimsOnlyAKeyTheSchemaWrites(t *testing.T) {
	t.Parallel()
	lowerer, schema, at := lowererDeclaringS(t)
	var claims annotation.KeptKeywordClaims
	keepingValue := keeping{keys: []string{"exclusiveMinimum", "maxLength", "readOnly"}, reason: ir.ReasonDegradedLowering,
		keep: func(*ir.Unmodeled, []string) []ir.Diagnostic { return nil }}
	assert.Empty(t, claimKeeping(lowerer.Ctx, &claims, positionSite(at), schema, keepingValue))
	assert.Equal(t, []string{"readOnly"}, claims.Keywords(), "what S does not write is no claim")
}

// TestWriterOf_NamesTheEntryWritingAKeptValue pins who writes what a principal's
// build keeps, by where it is written: the principal, an entry beside it, or
// the position.
func TestWriterOf_NamesTheEntryWritingAKeptValue(t *testing.T) {
	t.Parallel()
	lowerer, js, at := componentOf(t, "    S: {allOf: [{type: string}, {description: d}], description: e}\n", "S")
	comp := allOfEntries(lowerer.Ctx, js.Schema, at)
	principal := at + "/allOf/0"

	beside := writerOf(comp, at+"/allOf/1/description", principal)
	assert.Equal(t, annotation.WritesBeside, beside.Role)
	assert.Equal(t, at+"/allOf/1", beside.Pointer)
	lowered := writerOf(comp, principal+"/type", principal)
	assert.Equal(t, annotation.WritesLoweredFrom, lowered.Role)
	assert.Equal(t, principal, lowered.Pointer)
	assert.Equal(t, positionSite(at), writerOf(comp, at+"/description", principal))
}

// TestNamesWord_NamesNoEmptyKeyword pins that a report names no keyword spelt
// "", which every message contains, so a kept "" claims no report beside it,
// and names a keyword whole, past a longer word holding it.
func TestNamesWord_NamesNoEmptyKeyword(t *testing.T) {
	t.Parallel()
	assert.False(t, namesWord(`keyword "" has no field`, ""))
	assert.True(t, namesWord("write minimum otherwise", "minimum"))
	assert.True(t, namesWord("minimums and minimum", "minimum"))
	assert.False(t, namesWord("minimums", "minimum"))
}

// TestKeptEntrySite_ReportsWhatItKeepsApartByItsWriters pins the report a kept
// entry draws of the keywords its key holds apart: who writes them otherwise,
// at the entry.
func TestKeptEntrySite_ReportsWhatItKeepsApartByItsWriters(t *testing.T) {
	t.Parallel()
	lowerer, js, at := componentOf(t, "    S: {allOf: [{type: string}, {x-k: 1}], x-k: 2}\n", "S")
	comp := allOfEntries(lowerer.Ctx, js.Schema, at)
	entry := comp.entries[1]
	held := keptEntrySite(lowerer.Ctx, comp, keptEntry{entry: entry}, entrySiteAt(comp, entry.pointer, annotation.WritesBeside),
		func(keptEntry) ir.Diagnostic { return ir.Diagnostic{} })
	require.NotNil(t, held.ReportApart)

	diags := held.ReportApart([]string{"x-k"})
	require.Len(t, diags, 1)
	assert.Equal(t, entry.pointer, diags[0].Provenance.Pointer)
	assert.Contains(t, diags[0].Message, "the keywords beside this allOf write x-k otherwise than this inline entry")
}

// TestPreserveRefSiteKeywords_AnEntryKeepsWhatItsCarrierKeeps pins an entry a
// carrier's position keeps, writing a keyword the carrier has a keeper for
// otherwise than the position: the carrier's keeper keeps it, at the entry.
func TestPreserveRefSiteKeywords_AnEntryKeepsWhatItsCarrierKeeps(t *testing.T) {
	t.Parallel()
	lowerer, js, at := componentOf(t, "    Str: {type: string}\n"+
		"    P: {allOf: [{$ref: '#/components/schemas/Str'}, {xml: {name: a}}], xml: {name: b}}\n", "P")
	target := ir.TypeRef{Target: lowerer.Ctx.IDs().ForPointer("/components/schemas/Str")}
	var keptAt []jsontext.Pointer
	keepers := CarrierKeepers{"xml": func(_ *ir.Unmodeled, _ *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
		keptAt = append(keptAt, pointer)
		return nil
	}}
	var claims annotation.KeptKeywordClaims
	PreserveRefSiteKeywords(lowerer.Ctx, lowerer.Types, &claims, js, target, at, keepers)
	assert.Equal(t, []jsontext.Pointer{at + "/allOf/1"}, keptAt, "the entry's xml is the carrier's to keep")
}

// TestPreserveValidationOnlyKeyword_RecordsWhatItCannotKeep pins a
// validation-only keyword no JSON holds: refused, kept nowhere, and its site
// recorded as discarded, so what it names is pruned. A keeping the node's
// ledger settles is refused by the ledger first, so a direct keeper is held
// here.
func TestPreserveValidationOnlyKeyword_RecordsWhatItCannotKeep(t *testing.T) {
	t.Parallel()
	lowerer, js, at := componentOf(t, "    S: {type: string, not: {foo: .nan}}\n", "S")
	var unmodeled ir.Unmodeled
	diags := preserveValidationOnlyKeyword(lowerer.Ctx, &unmodeled, js.Schema, "not", at)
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
	assert.Equal(t, kindString, loweredTypeKinds("file"))
	assert.Equal(t, kindObject, loweredTypeKinds(statement.KindObject))
}
