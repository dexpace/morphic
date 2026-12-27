// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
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
func typeReadAs(schema *schemaast.Schema, kind schemaast.JSONSchemaTypeName) keySet {
	types := effectiveTypes(schema)
	if len(types) == 0 || slices.ContainsFunc(types, func(jsonSchemaTypeName schemaast.JSONSchemaTypeName) bool { return jsonSchemaTypeName != kind }) {
		return 0
	}
	return keyBit("type")
}

// scalarTypeRead returns the type schema writes where a scalar's build reads
// it: every type schema names is one of a primitive's.
func scalarTypeRead(schema *schemaast.Schema) keySet {
	types := effectiveTypes(schema)
	if len(types) == 0 || slices.ContainsFunc(types, func(jsonSchemaTypeName schemaast.JSONSchemaTypeName) bool {
		return jsonSchemaTypeName == schemaast.KindObject || jsonSchemaTypeName == schemaast.KindArray
	}) {
		return 0
	}
	return keyBit("type")
}

// boundsRead returns the value bounds schema writes that a reader of the kinds
// held reads: those of its kinds, a count the load phase refuses, which no
// reader holds, and one the reader kept on its node, unmodeled (keptCounts,
// keepTextBounds).
func boundsRead(schema *schemaast.Schema, held kindSet, keptMap ir.Unmodeled) keySet {
	var out keySet
	for _, key := range declaredConstraints(schema) {
		_, kept := keptMap[unmodeled.EntryKey("", key)]
		if taken(held, key) || refusedCount(schema, key) || kept {
			out |= keyBit(key)
		}
	}
	return out
}

// nodeBoundsRead is boundsRead for a node that read value bounds of kinds held
// into its Constraints: every bound of those kinds was read (including one
// malformed and already reported by load), along with any count past int64
// (countsAttempted). Empty patterns and false boolean modifiers are excluded by
// unreadKeys via unmodeled.WritesKeywordLeftOut.
func nodeBoundsRead(schema *schemaast.Schema, held kindSet, keptMap ir.Unmodeled) keySet {
	return boundsRead(schema, held, keptMap) | countsAttempted(schema, held)
}

// countsAttempted returns the counts schema writes past what a field states
// that a reader of the kinds held keeps verbatim or reports, so no other
// keeping attempts one again and each is reported once (GitHub #1895).
func countsAttempted(schema *schemaast.Schema, held kindSet) keySet {
	var out keySet
	for _, keyword := range valueCountKeywords {
		if keptCount(schema, keyword, countOf(schema, keyword)) && taken(conjunctTakes(held, schema), keyword) {
			out |= keyBit(keyword)
		}
	}
	return out
}

// collectionReads returns the collection bounds schema writes that a List or a
// Tuple reads into its Constraints (collectionConstraints): uniqueItems, and a
// count a field states (keptCount).
func collectionReads(schema *schemaast.Schema) keySet {
	out := keyBit("uniqueItems")
	for _, key := range []string{"minItems", "maxItems"} {
		if !keptCount(schema, key, countOf(schema, key)) {
			out |= keyBit(key)
		}
	}
	return out
}

// readElsewhere returns the keys of readDomain schema writes that a reader
// outside the build of the node it lowers to reads: a redaction format, the
// annotation readers'; an additionalItems beside an items that is no list, the
// rest of nothing, kept by KeepUnknownKeywords; and a
// type naming null alone, which the nulls reader reads as TypeRef.Nullable
// (docs/compilers/openapi.md#null-alone).
func readElsewhere(schema *schemaast.Schema) keySet {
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
// type of an Enum or a Literal is its own typing's to read (valueSetReadsBeside),
// which the nulls reader leaves.
func readBeside(schema *schemaast.Schema, typeDef ir.TypeDef) keySet {
	read := readElsewhere(schema)
	if isKind(typeDef, ir.KindEnum) || isKind(typeDef, ir.KindLiteral) {
		read &^= keyBit("type")
	}
	return read
}

// referenceReads returns what the alias or carrier of a position schema lowered
// to a reference reads: the value bounds of valueKinds, the text bounds of
// heldText it keeps itself, and the collection bounds schema writes itself
// where a reference holds them.
func referenceReads(schema *schemaast.Schema, valueKinds kindSet, heldText keySet) keySet {
	out := boundsRead(schema, valueKinds, nil) | keySetOf(writtenKept(schema, heldText)...)
	if referenceHoldsCollection(valueKinds) {
		out |= heldCollectionReads(schema)
	}
	return out
}
