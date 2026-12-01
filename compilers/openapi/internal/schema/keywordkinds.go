// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
)

// keywordAppliesTo returns the kinds keyword, written with value, constrains,
// as the applies-to table reads them (typeformat.InstanceKindsKeywordAppliesTo):
// the numeric bounds a number, the string bounds and the content vocabulary a
// string, the property counts an object (JSON Schema Validation 2020-12 §6.2,
// §6.3, §6.5 and §8, which the earlier drafts group alike). An instance of
// another kind satisfies such a keyword (JSON Schema Core 2020-12 §7.6.1), so
// it says nothing of a value only other kinds can be.
func keywordAppliesTo(keyword string, value jsontext.Value) kindSet {
	return kindsOfInstances(typeformat.InstanceKindsKeywordAppliesTo(keyword, value))
}

// instanceKindSets maps each JSON instance kind to its kindSet.
var instanceKindSets = []struct {
	instance typeformat.JSONInstanceKinds
	kinds    kindSet
}{
	{typeformat.InstanceInteger, kindInteger}, {typeformat.InstanceNumber, kindFraction}, {typeformat.InstanceText, kindString},
	{typeformat.InstanceArray, kindArray}, {typeformat.InstanceObject, kindObject}, {typeformat.InstanceBool, kindBoolean},
	{typeformat.InstanceNull, kindNull},
}

// kindsOfInstances is the kindSet of instances, the one conversion between
// the two.
func kindsOfInstances(instances typeformat.JSONInstanceKinds) kindSet {
	var out kindSet
	for _, pair := range instanceKindSets {
		if instances&pair.instance != 0 {
			out |= pair.kinds
		}
	}
	return out
}

// boundKinds returns the kinds a reader of the bounds schema writes takes:
// those its home lowers to (docs/compilers/openapi.md#constraints), as the run
// reads its statement once (admissionOf), its value sets, a type beside a $ref
// and what a read of any size takes in among them. A read cut by a cycle of
// conjunct edges or a $ref landing on no schema leaves schema's own type to
// decide, which takes every bound where it writes none. Where schema writes no
// bound, nothing asks which kinds take one, and its own type is returned.
func boundKinds(loweringContext lowering.Ctx, schema *statement.Schema) kindSet {
	own := declaredInstanceTypes(schema)
	if !stated(schema) || !writesBound(loweringContext, schema) {
		return own
	}
	return admissionOf(loweringContext, loweringContext.Statements().Read(schema)).kinds
}

// writesBound reports whether s, or an inline entry of its flattened allOf,
// writes a value or collection bound: where none does, no reader asks its types.
// A bound beside an entry's own $ref is that entry's.
func writesBound(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	if declaresBound(schema) {
		return true
	}
	for _, allOfConjunct := range loweringContext.Statements().Read(schema).Entries {
		if stated(allOfConjunct.Schema) && allOfConjunct.Ref == nil && declaresBound(allOfConjunct.Schema) {
			return true
		}
	}
	return false
}

// declaresBound reports whether schema writes a value bound or a collection
// bound.
func declaresBound(schema *statement.Schema) bool {
	return declaresValueConstraints(schema) || hasAnyKey(schema, collectionBoundKeywords)
}

// writerTakes returns the kinds whose value bounds a reader of the kinds takes
// reads of w, a position's schema or an allOf entry folding there: those w's
// own types admit too, as an entry declaring a type bounds no value of another
// kind. A reader's kinds are those its position admits (boundKinds), within
// what the position's own schema declares, so that schema leaves them as they
// are.
func writerTakes(takes kindSet, schema *statement.Schema) kindSet {
	return takes & declaredInstanceTypes(schema)
}

// taken reports whether a reader of values of the kinds takes reads keyword,
// a value bound or the content vocabulary: whether keyword applies to a value
// of one of them (keywordAppliesTo).
func taken(takes kindSet, keyword string) bool {
	return takes&keywordAppliesTo(keyword, nil) != 0
}

// boundsFor returns the groups of value bounds annotation.Constraints reads for
// a reader of the kinds takes: each group whose keywords apply to one of them
// (keywordAppliesTo), the numeric bounds for a number, the string bounds for a
// string and the property counts for an object.
func boundsFor(takes kindSet) annotation.Bounds {
	var b annotation.Bounds
	for _, group := range []struct {
		keyword string
		bounds  annotation.Bounds
	}{{"minimum", annotation.NumberBounds}, {"minLength", annotation.StringBounds}, {"minProperties", annotation.ObjectBounds}} {
		if takes&keywordAppliesTo(group.keyword, nil) != 0 {
			b |= group.bounds
		}
	}
	return b
}
