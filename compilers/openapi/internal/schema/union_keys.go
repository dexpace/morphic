// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
)

// unionKeyOutcome is how a key an allOf conjunct writes is read where the union
// the position's conjunction chooses is what the position lowers to (GitHub #2426).
type unionKeyOutcome interface {
	unionKeyOutcome()
}

// unionKeyByRefinement leaves the key to the refinement's own reading.
type unionKeyByRefinement struct{}

// unionKeyRead marks a key the union's lowering reads.
type unionKeyRead struct{}

// unionKeyKept marks a key the union's lowering reads none of.
type unionKeyKept struct{}

func (unionKeyByRefinement) unionKeyOutcome() {}
func (unionKeyRead) unionKeyOutcome()         {}
func (unionKeyKept) unionKeyOutcome()         {}

// readUnionKeyOutcome says how key, written by the conjunct entrySchema, is
// read where position lowers to the union its conjunction chooses: as the same
// key written flat beside that union is
// (docs/compilers/openapi.md#allof-inline-residue). Beside a union leaving null
// alone a value set is read, as its closed empty Enum reads one.
func readUnionKeyOutcome(loweringContext schemactx.Context, position, entrySchema *schemaast.Schema, valueKinds kindSet, heldText keySet, key string) unionKeyOutcome {
	loweredUnion, lowersUnion := readConjunction(loweringContext, position).loweredUnion()
	if !lowersUnion {
		return unionKeyByRefinement{}
	}
	besideRest := readLoweredUnion(loweringContext, position).besideRest
	collapses := unionLoweredAlone(loweringContext, position, loweredUnion.holder) && unionCollapses(loweringContext, position, loweredUnion.holder)
	_, leavesNull := besideRest.(unionLeavesNullAlone)
	_, isAlone := besideRest.(unionAlone)
	_, isConjoined := besideRest.(unionConjoined)
	switch {
	case collapses && keyBit(key) != 0:
		return unionKeyOutcomeOf(keySetOf(keywordsBranchesRestate(loweringContext, loweredUnion.holder, entrySchema)...)|readElsewhere(entrySchema)|referenceReads(entrySchema, valueKinds, heldText), key)
	case leavesNull && (key == "enum" || key == "const"):
		return unionKeyRead{}
	case !collapses && loweredUnion.holder == position && entrySchema != position && (isAlone || isConjoined):
		return unionKeyBesideOwnUnion(loweringContext, position, entrySchema, key)
	default:
		return unionKeyByRefinement{}
	}
}

// unionKeyBesideOwnUnion says how key, written by an allOf entry of position,
// which writes the union alone or conjoined with its rest's kind, is read. The
// content vocabulary is kept, as neither the Union nor its one live branch's
// node holds an encoding of the rest, and a bound is left to each variant.
func unionKeyBesideOwnUnion(loweringContext schemactx.Context, position, entrySchema *schemaast.Schema, key string) unionKeyOutcome {
	switch {
	case slices.Contains(contentKeywords, key):
		return unionKeyKept{}
	case keyBit(key) == 0, slices.Contains(valueConstraintKeywords, key):
		return unionKeyByRefinement{}
	}
	read := keySetOf(keywordsBranchesRestate(loweringContext, position, entrySchema)...) | readElsewhere(entrySchema)
	if conjoinedKind(loweringContext, position, position) != "" {
		read |= keyBit("type")
	}
	return unionKeyOutcomeOf(read, key)
}

// unionKeyOutcomeOf is unionKeyRead where read holds key, and unionKeyKept
// where it does not.
func unionKeyOutcomeOf(read keySet, key string) unionKeyOutcome {
	if read.has(key) {
		return unionKeyRead{}
	}
	return unionKeyKept{}
}
