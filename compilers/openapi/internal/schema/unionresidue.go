// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// unionResidue is how a key an allOf conjunct writes is read where the union
// the position's conjunction elects is what the position lowers to.
type unionResidue uint8

const (
	// unionResidueByRefinement leaves the key to the refinement's own reading.
	unionResidueByRefinement unionResidue = iota
	// unionResidueRead marks a key the union's lowering reads.
	unionResidueRead
	// unionResidueKept marks a key the union's lowering reads none of.
	unionResidueKept
)

// readUnionResidue says how key, written by entrySchema, a conjunct of the
// allOf position refines by, is read where the union position's conjunction
// elects is what it lowers to, as the same key written flat beside that union
// is (docs/compilers/openapi.md#allof-inline-residue). Beside a union
// collapsing to the nullable reference to its one non-null branch, a key every
// branch says or the reference's alias or carrier, holding homes, holds is
// read; beside one leaving null alone, a value set, as its closed empty Enum
// reads one; beside one the position writes itself, as residueBesideOwnUnion
// says. Any other key is the election's to read.
func readUnionResidue(loweringContext lowering.Ctx, position, entrySchema *statement.Schema, homes boundHomes, key string) unionResidue {
	loweredUnion, lowersUnion := readConjunction(loweringContext, position).loweredUnion()
	if !lowersUnion {
		return unionResidueByRefinement
	}
	besideRest := readLoweredUnion(loweringContext, position).besideRest
	collapses := unionLoweredAlone(loweringContext, position, loweredUnion.holder) && unionCollapses(loweringContext, position, loweredUnion.holder)
	switch {
	case collapses && keyBit(key) != 0:
		return residueOf(keySetOf(keywordsBranchesRestate(loweringContext, loweredUnion.holder, entrySchema)...)|readElsewhere(entrySchema)|referenceReads(entrySchema, homes), key)
	case besideRest == unionLeavesNullAlone && (key == "enum" || key == "const"):
		return unionResidueRead
	case !collapses && loweredUnion.holder == position && entrySchema != position && (besideRest == unionAlone || besideRest == unionConjoined):
		return residueBesideOwnUnion(loweringContext, position, entrySchema, key)
	default:
		return unionResidueByRefinement
	}
}

// residueBesideOwnUnion says how key, written by entrySchema, an entry of the
// allOf of position, which writes the union standing at it alone or conjoined
// with its body's kind, is read: a key every branch says, and the conjoined
// type, read; the content vocabulary kept, as the Union, or the one live
// branch's node, holds no encoding of the body; a bound left to each variant's
// root, and any key outside what a node reads to the election.
func residueBesideOwnUnion(loweringContext lowering.Ctx, position, entrySchema *statement.Schema, key string) unionResidue {
	switch {
	case slices.Contains(contentKeywords, key):
		return unionResidueKept
	case keyBit(key) == 0, slices.Contains(valueConstraintKeywords, key):
		return unionResidueByRefinement
	}
	read := keySetOf(keywordsBranchesRestate(loweringContext, position, entrySchema)...) | readElsewhere(entrySchema)
	if conjoinedKind(loweringContext, position, position) != "" {
		read |= keyBit("type")
	}
	return residueOf(read, key)
}

// residueOf is unionResidueRead where read holds key, and unionResidueKept
// where it does not.
func residueOf(read keySet, key string) unionResidue {
	if read.has(key) {
		return unionResidueRead
	}
	return unionResidueKept
}
