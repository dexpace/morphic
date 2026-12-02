// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// keySet is a set of keys of readDomain, those whose home depends on what a
// position lowered to: a build says which of them it read of the schema it was
// built from, typing it, deciding its shape by it, or finding it says nothing
// the node does not, and the finishing of its node keeps the rest.
type keySet uint32

// nodeKeywords are the keywords whose home a node's kind decides.
var nodeKeywords = []string{
	"additionalItems", "additionalProperties", "const", "discriminator", "enum", "format", "items",
	"maxItems", "minItems", "patternProperties", "prefixItems", "properties", "required", "type", "uniqueItems",
}

// readDomain lists the keys a keySet holds, each at its bit: nodeKeywords,
// then the value bounds (valueConstraintKeywords).
var readDomain = slices.Concat(nodeKeywords, valueConstraintKeywords)

// keyBit returns the bit of name, and none for a key outside readDomain.
func keyBit(name string) keySet {
	i := slices.Index(readDomain, name)
	if i < 0 {
		return 0
	}
	return 1 << i
}

// keySetOf returns the set of names.
func keySetOf(names ...string) keySet {
	var out keySet
	for _, n := range names {
		out |= keyBit(n)
	}
	return out
}

// has reports whether k holds name.
func (k keySet) has(name string) bool {
	b := keyBit(name)
	return b != 0 && k&b != 0
}

// objectKeys are what an object's build reads of the schema it is built from:
// its members, their catch-alls and which are required.
var objectKeys = keySetOf("properties", "patternProperties", "additionalProperties", "required")

// typeReadAs returns the type schema writes where a node of kind reads it:
// every type schema names is kind, as its shape says.
func typeReadAs(schema *statement.Schema, kind statement.JSONSchemaTypeName) keySet {
	types := effectiveTypes(schema)
	if len(types) == 0 || slices.ContainsFunc(types, func(jsonSchemaTypeName statement.JSONSchemaTypeName) bool { return jsonSchemaTypeName != kind }) {
		return 0
	}
	return keyBit("type")
}

// scalarTypeRead returns the type schema writes where a scalar's build reads
// it: every type schema names is one of a primitive's.
func scalarTypeRead(schema *statement.Schema) keySet {
	types := effectiveTypes(schema)
	if len(types) == 0 || slices.ContainsFunc(types, func(jsonSchemaTypeName statement.JSONSchemaTypeName) bool {
		return jsonSchemaTypeName == statement.KindObject || jsonSchemaTypeName == statement.KindArray
	}) {
		return 0
	}
	return keyBit("type")
}

// boundsRead returns the value bounds schema writes that a reader of the kinds
// held reads: those of its kinds, a count the load phase refuses, which no
// reader holds, and one the reader kept on its node, unmodeled (keptCounts,
// keepTextBounds).
func boundsRead(schema *statement.Schema, held kindSet, unmodeled ir.Unmodeled) keySet {
	var out keySet
	for _, key := range declaredConstraints(schema) {
		_, kept := unmodeled[annotation.EntryKey("", key)]
		if taken(held, key) || refusedCount(schema, key) || kept {
			out |= keyBit(key)
		}
	}
	return out
}

// nodeBoundsRead is boundsRead for the reader of a node's Constraints, cons:
// where it holds none, it read none of its kinds, as no field holds what it
// took, such as an empty pattern, and the node keeps the bound verbatim. A
// count past what a field states it read all the same (countsAttempted).
func nodeBoundsRead(schema *statement.Schema, held kindSet, cons *ir.Constraints, unmodeled ir.Unmodeled) keySet {
	attempted := countsAttempted(schema, held)
	if cons == nil {
		held = 0
	}
	return boundsRead(schema, held, unmodeled) | attempted
}

// countsAttempted returns the counts schema writes past what a field states
// (keptCount) that a reader of the kinds held keeps verbatim, or reports where
// no JSON value holds them (keptCounts), so no other keeper attempts one
// again and each is reported once (GitHub #1895).
func countsAttempted(schema *statement.Schema, held kindSet) keySet {
	var out keySet
	for _, keyword := range valueCountKeywords {
		if keptCount(schema, keyword, countOf(schema, keyword)) && taken(writerTakes(held, schema), keyword) {
			out |= keyBit(keyword)
		}
	}
	return out
}

// collectionReads returns the collection bounds schema writes that a List or a
// Tuple reads into its Constraints (collectionConstraints): uniqueItems, and a
// count a field states (keptCount).
func collectionReads(schema *statement.Schema) keySet {
	out := keyBit("uniqueItems")
	for _, key := range []string{"minItems", "maxItems"} {
		if !keptCount(schema, key, countOf(schema, key)) {
			out |= keyBit(key)
		}
	}
	return out
}

// readElsewhere returns the keys of readDomain s writes that a reader outside
// the build of the node it lowers to reads: a redaction format, the annotation
// readers'; an additionalItems beside an items that is no list, the rest of
// nothing, the unknown keywords' keeper's (PreserveUnknownKeywords); and a type
// naming null alone, which the nulls reader reads as TypeRef.Nullable
// (docs/compilers/openapi.md#null-alone).
func readElsewhere(schema *statement.Schema) keySet {
	var out keySet
	if annotation.DeclaresRedaction(schema) {
		out |= keyBit("format")
	}
	if _, listed := listedItems(schema); !listed {
		out |= keyBit("additionalItems")
	}
	if writesType(schema) && len(effectiveTypes(schema)) == 0 {
		out |= keyBit("type")
	}
	return out
}

// readBeside is readElsewhere for typeDef, the node a position lowered to: the
// type of an Enum or a Literal is its own typing's to read (valueSetReads),
// which the nulls reader leaves.
func readBeside(schema *statement.Schema, typeDef ir.TypeDef) keySet {
	read := readElsewhere(schema)
	if isKind(typeDef, ir.KindEnum) || isKind(typeDef, ir.KindLiteral) {
		read &^= keyBit("type")
	}
	return read
}

// referenceReads returns what the alias or carrier of a position schema lowered
// to a reference reads (referenceConstraintsOf, CarrierConstraintsOf), of
// homes, homesAt's for that position: the value bounds of homes.value, and the
// collection bounds schema writes itself where a reference holds them
// (referenceHoldsCollection). That asks of the position's own bounds what
// homes.collection asks of its flattened entries', so it reads homes.value, not
// homes.collection.
func referenceReads(schema *statement.Schema, homes boundHomes) keySet {
	out := homes.valueReads(schema)
	if referenceHoldsCollection(homes) {
		out |= heldCollectionReads(schema)
	}
	return out
}
