// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"cmp"
	"encoding/json/jsontext"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/ir"
)

// fieldSpan returns the narrowest schema holding every declaration of a field,
// and the key the nodes a fold of them mints sit under:
// <schema>/allOf/properties/<name>, which no schema is written at, since an
// allOf holds entries by index. Both are functions of the set of declarations,
// so no order of them moves a minted node. A model and a wrapper it flattens
// folding different sets hold them in different schemas, so they key apart.
func fieldSpan(decls []declaration) (schema, key jsontext.Pointer) {
	schema = schemaOf(decls[0].property.Provenance.Pointer)
	for _, declaration := range decls[1:] {
		for held := declaration.property.Provenance.Pointer; !schema.Contains(held); {
			schema = schemaOf(schema)
		}
	}
	return schema, schema + ids.Ptr("allOf", "properties", decls[0].property.WireName)
}

// schemaOf returns the schema a property or an allOf entry at pointer is
// written in, two tokens above either.
func schemaOf(pointer jsontext.Pointer) jsontext.Pointer { return pointer.Parent().Parent() }

// identityDeclaration returns the declaration of decls whose identity the
// field keeps: the one whose pointer, its allOf indices erased
// (withoutAllOfIndices), is shortest, then least so erased, then least as
// written, then of the least document, so no order of the declarations moves
// the field's ID.
func identityDeclaration(decls []declaration) declaration {
	best := decls[0]
	for _, candidate := range decls[1:] {
		if compareIdentity(candidate.property.Provenance, best.property.Provenance) < 0 {
			best = candidate
		}
	}
	return best
}

// compareIdentity orders two declarations' provenances as identityDeclaration
// reads them.
func compareIdentity(a, b ir.Provenance) int {
	erasedA, erasedB := withoutAllOfIndices(a.Pointer), withoutAllOfIndices(b.Pointer)
	return cmp.Or(cmp.Compare(len(erasedA), len(erasedB)), strings.Compare(erasedA, erasedB),
		strings.Compare(string(a.Pointer), string(b.Pointer)), cmp.Compare(a.Source, b.Source))
}

// withoutAllOfIndices returns pointer with the index after each allOf token
// dropped, so a declaration's place among the entries does not count.
func withoutAllOfIndices(pointer jsontext.Pointer) string {
	var erased strings.Builder
	afterAllOf := false
	for token := range pointer.Tokens() {
		if _, err := strconv.Atoi(token); afterAllOf && err == nil {
			afterAllOf = false
			continue
		}
		afterAllOf = token == "allOf"
		erased.WriteString(string(ids.Ptr(token)))
	}
	return erased.String()
}

// identify gives merged the identity of the declaration identityDeclaration
// chooses, or one of its own, named and placed at key, where a node sits
// between that declaration and schema, which holds every declaration
// (fieldSpan): a model holding it without the others would otherwise share it,
// as a $ref to an allOf entry makes one. That is a minted identity, so it takes
// a namespace of its own (docs/ir/identity.md#the-id-grammar), placed by the
// declarations it is assembled from.
func (g *Merger) identify(merged *ir.Property, decls []declaration, schema, key jsontext.Pointer) {
	chosenIdentity, inferred := identityDeclaration(decls).property, merged.Provenance.Inferred
	merged.ID, merged.Provenance = chosenIdentity.ID, chosenIdentity.Provenance
	if g.carriedApart(chosenIdentity.Provenance, schema) {
		merged.ID, merged.Provenance = g.IDs.ComposedProperty(key), g.Doc.At(key, declarationPointers(decls)...)
	}
	merged.Provenance.Inferred = inferred
}

// declarationPointers returns where each of decls is written.
func declarationPointers(decls []declaration) []jsontext.Pointer {
	out := make([]jsontext.Pointer, len(decls))
	for i, declaration := range decls {
		out[i] = declaration.property.Provenance.Pointer
	}
	return out
}

// carriedApart reports whether a node sits at a schema inside whole that holds
// the declaration at first, in first's document. Such a node's field holds
// fewer declarations than one of whole's, so the two are different fields.
func (g *Merger) carriedApart(first ir.Provenance, whole jsontext.Pointer) bool {
	for schema := schemaOf(first.Pointer); len(schema) > len(whole); schema = schemaOf(schema) {
		if g.Walk.Interned(ir.Provenance{Source: first.Source, Pointer: schema}) {
			return true
		}
	}
	return false
}
