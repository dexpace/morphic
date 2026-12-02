// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"github.com/dexpace/morphic/ir"
)

// topAliasAgainstKind is the answer on td, written at sites, against a type
// whose values are instances of kind, from td's side, where td, read as tdKind,
// is an alias of the top type saying something of its values, by what td's
// source and each alias below it admit (FieldDeclarationContext.Admits):
// the other narrower where each admits every instance of kind and a type
// replacing td loses nothing it says (replacedLosesNothing), and otherwise as
// instanceRelation reads them, the other type holding every instance of kind
// where otherWhole. It reads nothing for another td.
func topAliasAgainstKind(j typeJudge, typeDef ir.TypeDef, tdKind valueKind, sites []ir.Provenance, depth int,
	kind JSONInstanceKind, otherWhole bool,
) (relation, bool) {
	scalar, alias := typeDef.(*ir.Scalar)
	if !alias || scalar.Base == nil || tdKind.primitive != ir.PrimitiveAny {
		return relUnrelated, false
	}
	below, read := j.registryReader.chainAnswerMemos(j.sites.walk).admissionOf(kind).AnswerFor(scalar.Base.Target)
	if !read {
		return relUnrelated, false
	}
	own, exact := sourceAdmission(j.sites.walk, scalar.Provenance, kind)
	saysNothing := below.saysNothing && replacedLosesNothing(scalar, depth == 0 && !hoistedAt(typeDef, sites))
	return instanceRelation(own, exact, below, saysNothing, otherWhole), true
}

// topAliasAgainstKindNode relates at and bt, two types ending in kinds, ak and
// bk, one of them the top type (classify), as topAliasAgainstKind judges the
// alias of it against the other's kind; unrelated where it reads nothing.
func topAliasAgainstKindNode(j typeJudge, at ir.TypeDef, ak valueKind, aSites []ir.Provenance, bt ir.TypeDef, bk valueKind,
	bSites []ir.Provenance, depth int,
) relation {
	if ak.primitive == ir.PrimitiveAny {
		rel, _ := topAliasAgainstKind(j, at, ak, aSites, depth, primitiveInstance(bk.primitive), coversItsInstanceKind(bt))
		return rel
	}
	rel, _ := topAliasAgainstKind(j, bt, bk, bSites, depth, primitiveInstance(ak.primitive), coversItsInstanceKind(at))
	return rel.flipped()
}

// replacedLosesNothing reports whether a type replacing scalar, an alias of the
// top type whose source admits every value of that type, loses nothing it says:
// it holds nothing but its base and where it was declared, and, where carried,
// what a reference carries down to its use (aliasAddsNothingBeyondItsUse). What
// a node declared apart keeps verbatim, which the walk read whole, it keeps
// where it sits.
func replacedLosesNothing(scalar *ir.Scalar, carried bool) bool {
	if !scalar.Anonymous {
		bare := *scalar
		bare.Unmodeled = nil
		scalar = &bare
	}
	return aliasAddsNothingBeyondBase(scalar) || carried && aliasAddsNothingBeyondItsUse(scalar)
}
