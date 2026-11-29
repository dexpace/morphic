// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// boundHomes says which bounds the position an allOf is written at has a field
// for, so that an entry writing one folds there: the value bounds that apply to
// a value of the kinds value (keywordKinds), and the collection bounds; and
// whether the node it owns carries a number as text, which holds none of an
// entry's value bounds (keepTextBounds).
type boundHomes struct {
	value      kindSet
	collection bool
	numberText bool
}

// reads returns the bounds schema writes that a node holding what h says reads,
// schema being the position's own schema or a folded entry of it: the value
// bounds of the kinds h.value names (boundsRead), and where h.collection holds,
// the collection bounds a field states, uniqueItems only where it holds it,
// true (referenceHolds).
func (h boundHomes) reads(schema *statement.Schema) keySet {
	out := boundsRead(schema, h.value, nil)
	if h.collection {
		out |= heldCollectionReads(schema)
	}
	return out
}

// heldCollectionReads returns the collection bounds of schema a field states,
// uniqueItems only where it holds it, true (referenceHolds).
func heldCollectionReads(schema *statement.Schema) keySet {
	out := collectionReads(schema) &^ keyBit("uniqueItems")
	if referenceHolds(schema, "uniqueItems") {
		out |= keyBit("uniqueItems")
	}
	return out
}

// homesAt returns which bounds the position s is written at, lowered to target,
// holds for its voices, as the keeping of unread keywords asks of those written
// beside its allOf. A carrier or an alias holds the value bounds the types the
// position admits take (boundKinds), and collection bounds where it is a use of
// the principal, a reference (referenceReads), where those types admit an
// array. A node the position owns holds what the lowering that builds it folds
// of them (boundsHeldAt).
func homesAt(loweringContext lowering.Ctx, schema *statement.Schema, target ir.TypeRef, pointer jsontext.Pointer) boundHomes {
	if !LoweredToOwnNode(loweringContext, pointer, target) {
		refinement, refined := refinementOf(loweringContext, schema, pointer)
		takes := boundKinds(loweringContext, schema)
		return boundHomes{value: takes, collection: refined && refinement.principal != nil && takes&kindArray != 0}
	}
	return boundsHeldAt(loweringContext, schema, pointer)
}

// boundsHeldAt returns which bounds the node the position schema, written at
// pointer, owns holds for the voices of its allOf: where an inline principal
// built it, that principal's (nodeHomes), none for a $ref's or a value set's
// but an enum's, and otherwise what schema's own dispatch builds.
func boundsHeldAt(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) boundHomes {
	takes := boundKinds(loweringContext, schema)
	refinement, refined := refinementOf(loweringContext, schema, pointer)
	if refined && refinement.principal != nil {
		entry := refinement.principal
		if _, set := valueSetPrincipal(refinement); set && principalDispatch(*entry).won != "enum" || entry.schema.Ref != nil {
			return boundHomes{}
		}
		return nodeHomes(loweringContext, entry.schema.Schema, principalDispatch(*entry), takes)
	}
	dispatch, _ := dispatchAt(loweringContext, schema, pointer)
	if refined && refinement.sharesNoMember && dispatch.won == "" {
		return boundHomes{} // the closed empty Enum of $ref sets (lowerRefSets)
	}
	return nodeHomes(loweringContext, schema, dispatch, takes)
}

// nodeHomes returns which bounds the node schema lowers to by the dispatch
// dispatchValue holds, as its builder reads them of the voices, takes the kinds
// its position admits: none of a const's, an enum's value bounds of the kinds
// it lists (listedKinds), those of the types a Scalar built for each type its
// lowering names (typingOf) takes, an array's List's or Tuple's collection
// bounds, a type list's variant's among them, a oneOf's or anyOf's value bounds
// alone where the union is the node, none beside it (hasUnionSiblings), and
// none of an object's, which lowerModel builds with no voice.
func nodeHomes(loweringContext lowering.Ctx, schema *statement.Schema, dispatchValue dispatch, takes kindSet) boundHomes {
	switch dispatchValue.won {
	case "const":
		return boundHomes{}
	case "enum":
		return boundHomes{value: takes & listedKinds(loweringContext, schema)}
	default:
	}
	if declaresUnion(schema) && !hasUnionSiblings(loweringContext, schema, bottomAt(loweringContext, schema)) {
		return boundHomes{value: takes}
	}
	return typingHomes(schema, typingOf(loweringContext, schema), takes)
}

// typingHomes returns the boundHomes held by a node built for typingValue over
// schema, where the enclosing position admits takes.
func typingHomes(schema *statement.Schema, typingValue typing, takes kindSet) boundHomes {
	if typingValue.top() {
		return boundHomes{value: takes}
	}
	var homes boundHomes
	for _, st := range typingValue.types {
		typeHomes := typeHome(schema, st, typingValue.types, takes)
		homes.value |= typeHomes.value
		homes.collection = homes.collection || typeHomes.collection
		homes.numberText = homes.numberText || typeHomes.numberText
	}
	return homes
}

// typeHome returns the boundHomes for one declared or inferred type st among
// types of schema, where the enclosing position admits takes.
func typeHome(schema *statement.Schema, st statement.JSONSchemaTypeName, types []statement.JSONSchemaTypeName, takes kindSet) boundHomes {
	switch st {
	case statement.KindObject:
		return boundHomes{}
	case statement.KindArray:
		return boundHomes{collection: true}
	default:
		// A type list's variant takes the format only where no other listed
		// type pairs with it (variantFormat), as lowerTypeVariant builds it.
		if carriesText(schema, st, variantFormat(schema, st, types)) {
			return boundHomes{numberText: true}
		}
		return boundHomes{value: takes & typeKinds(st)}
	}
}
