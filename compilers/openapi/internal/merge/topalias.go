// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/ir"
)

// topAliasAgainstKind is the verdict on td, written at sites, against a type
// whose values are instances of kind, from td's side, where td, read as tdKind,
// is an alias of the top type saying something of its values, by what td's
// source and each alias below it admit (FieldDeclarationContext.Admits):
// disjoint where one admits no instance of kind; the other narrower where each
// admits every one and a type replacing td loses nothing it says
// (replacedLosesNothing); an overlap otherwise. It reads nothing for another
// td, or one keeping an `if`, whose read shows a kind admitted at all, never
// whole.
func topAliasAgainstKind(j typeJudge, td ir.TypeDef, tdKind valueKind, sites []ir.Provenance, depth int,
	kind JSONInstanceKind,
) (relation, bool) {
	scalar, alias := td.(*ir.Scalar)
	if !alias || scalar.Base == nil || tdKind.primitive != ir.PrimitiveAny {
		return relUnrelated, false
	}
	below, read := chainsAsking(j.registry, j.sites.walk, scalar.Base.Target).admissionOf(kind).AnswerFor(scalar.Base.Target)
	if !read {
		return relUnrelated, false
	}
	own := sourceAdmission(j.sites.walk, scalar.Provenance, kind)
	switch {
	case own == AdmitsNoneOfKind || below.none:
		return relDisjoint, true
	case keepsCondition(scalar):
		// An alias below keeping one says something of its values, so a
		// type replacing it loses that (below.saysNothing).
		return relUnrelated, false
	case own == AdmitsEveryOfKind && below.admits && below.saysNothing &&
		replacedLosesNothing(scalar, depth == 0 && !hoistedAt(td, sites)):
		return secondTypeIsNarrower, true
	default:
		return relOverlap, true
	}
}

// topAliasAgainstKindNode relates at and bt, two types ending in kinds, ak and
// bk, one of them the top type (classify), as topAliasAgainstKind judges the
// alias of it against the other's kind; unrelated where it reads nothing.
func topAliasAgainstKindNode(j typeJudge, at ir.TypeDef, ak valueKind, aSites []ir.Provenance, bt ir.TypeDef, bk valueKind,
	bSites []ir.Provenance, depth int,
) relation {
	if ak.primitive == ir.PrimitiveAny {
		rel, _ := topAliasAgainstKind(j, at, ak, aSites, depth, primitiveInstance(bk.primitive))
		return rel
	}
	rel, _ := topAliasAgainstKind(j, bt, bk, bSites, depth, primitiveInstance(ak.primitive))
	return rel.flipped()
}

// keepsCondition reports whether scalar keeps an `if` verbatim: the walk reads
// one as admitting what either of its branches admits, which shows a kind
// admitted at all, never admitted whole.
func keepsCondition(scalar *ir.Scalar) bool {
	_, kept := scalar.Unmodeled[annotation.EntryKey("", "if-then-else")]
	return kept
}

// replacedLosesNothing reports whether a type replacing scalar, an alias of the
// top type whose source admits every value of that type, loses nothing it says:
// it holds nothing but its base and where it was declared, and, where carried,
// what a reference carries down to its use (aliasAddsNothingBeyondBase). What
// a node declared apart keeps verbatim, which the walk read whole, it keeps
// where it stands.
func replacedLosesNothing(scalar *ir.Scalar, carried bool) bool {
	if scalar.Anonymous {
		return aliasAddsNothingBeyondBase(scalar, carried)
	}
	bare := *scalar
	bare.Unmodeled = nil
	return aliasAddsNothingBeyondBase(&bare, carried)
}
