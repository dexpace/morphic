// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// unionKeyOutcome is how a key an allOf conjunct writes is read where the union
// the position's conjunction chooses is what the position lowers to.
type unionKeyOutcome uint8

const (
	// unionKeyByRefinement leaves the key to the refinement's own reading.
	unionKeyByRefinement unionKeyOutcome = iota
	// unionKeyRead marks a key the union's lowering reads.
	unionKeyRead
	// unionKeyKept marks a key the union's lowering reads none of.
	unionKeyKept
)

// readUnionKeyOutcome says how key, written by entrySchema, a conjunct of the
// allOf position refines by, is read where the union position's conjunction
// chooses is what it lowers to, as the same key written flat beside that union
// is (docs/compilers/openapi.md#allof-inline-residue). Beside a union
// collapsing to the nullable reference to its one non-null branch, a key every
// branch says or the reference's alias or carrier, holding homes, holds is
// read; beside one leaving null alone, a value set, as its closed empty Enum
// reads one; beside one the position writes itself, as unionKeyBesideOwnUnion
// says. Any other key is the choice's to read.
func readUnionKeyOutcome(loweringContext lowering.Ctx, position, entrySchema *statement.Schema, homes boundHomes, key string) unionKeyOutcome {
	loweredUnion, lowersUnion := readConjunction(loweringContext, position).loweredUnion()
	if !lowersUnion {
		return unionKeyByRefinement
	}
	besideRest := readLoweredUnion(loweringContext, position).besideRest
	collapses := unionLoweredAlone(loweringContext, position, loweredUnion.holder) && unionCollapses(loweringContext, position, loweredUnion.holder)
	switch {
	case collapses && keyBit(key) != 0:
		return unionKeyOutcomeOf(keySetOf(keywordsBranchesRestate(loweringContext, loweredUnion.holder, entrySchema)...)|readElsewhere(entrySchema)|referenceReads(entrySchema, homes), key)
	case besideRest == unionLeavesNullAlone && (key == "enum" || key == "const"):
		return unionKeyRead
	case !collapses && loweredUnion.holder == position && entrySchema != position && (besideRest == unionAlone || besideRest == unionConjoined):
		return unionKeyBesideOwnUnion(loweringContext, position, entrySchema, key)
	default:
		return unionKeyByRefinement
	}
}

// unionKeyBesideOwnUnion says how key, written by entrySchema, an entry of the
// allOf of position, which writes the union at it alone or conjoined
// with its body's kind, is read: a key every branch says, and the conjoined
// type, read; the content vocabulary kept, as the Union, or the one live
// branch's node, holds no encoding of the body; a bound left to each variant's
// root, and any key outside what a node reads to the choice.
func unionKeyBesideOwnUnion(loweringContext lowering.Ctx, position, entrySchema *statement.Schema, key string) unionKeyOutcome {
	switch {
	case slices.Contains(contentKeywords, key):
		return unionKeyKept
	case keyBit(key) == 0, slices.Contains(valueConstraintKeywords, key):
		return unionKeyByRefinement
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
		return unionKeyRead
	}
	return unionKeyKept
}
