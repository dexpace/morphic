// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"github.com/dexpace/morphic/ir"
)

// topAliasAgainstKind relates typeDef, written at sites and read as kindInfo,
// to a type whose values are instances of kind, where typeDef is an alias of
// the top type: by what its source and each alias below it admit
// (instanceRelation), otherWhole saying the other type holds every instance of
// kind. It reads nothing for another typeDef.
func topAliasAgainstKind(judge siteJudge, typeDef ir.TypeDef, kindInfo valueKind, sites []ir.Provenance, depth int,
	kind JSONInstanceKind, otherWhole bool,
) (relation, bool) {
	scalar, alias := typeDef.(*ir.Scalar)
	if !alias || scalar.Base == nil || kindInfo.primitive != ir.PrimitiveAny {
		return relUnrelated, false
	}
	below, read := judge.answerMemos.admissionOf(kind).ValueFor(scalar.Base.Target)
	if !read {
		return relUnrelated, false
	}
	own, exact := sourceAdmission(judge.sites.walk, scalar.Provenance, kind)
	saysNothing := below.saysNothing && replacedLosesNothing(scalar, depth == 0 && !hoistedAt(typeDef, sites))
	return instanceRelation(own, exact, below, saysNothing, otherWhole), true
}

// topAliasAgainstKindNode relates firstType and secondType, two types ending in
// kinds firstKind and secondKind, one of them the top type (classify), as
// topAliasAgainstKind judges the alias of it against the other's kind;
// unrelated where it reads nothing.
func topAliasAgainstKindNode(judge siteJudge, firstType ir.TypeDef, firstKind valueKind, firstSites []ir.Provenance,
	secondType ir.TypeDef, secondKind valueKind, secondSites []ir.Provenance, depth int,
) relation {
	if firstKind.primitive == ir.PrimitiveAny {
		rel, _ := topAliasAgainstKind(judge, firstType, firstKind, firstSites, depth,
			primitiveInstance(secondKind.primitive), coversItsInstanceKind(secondType))
		return rel
	}
	rel, _ := topAliasAgainstKind(judge, secondType, secondKind, secondSites, depth,
		primitiveInstance(firstKind.primitive), coversItsInstanceKind(firstType))
	return rel.flipped()
}

// replacedLosesNothing reports whether a type replacing scalar, an alias of the
// top type whose source admits every value of that type, loses nothing it
// says. What a node declared apart keeps verbatim, which the walk read whole,
// it keeps where it sits.
func replacedLosesNothing(scalar *ir.Scalar, carried bool) bool {
	if !scalar.Anonymous {
		bare := *scalar
		bare.Unmodeled = nil
		scalar = &bare
	}
	return aliasAddsNothingBeyondBase(scalar) || carried && aliasAddsNothingBeyondItsUse(scalar)
}
