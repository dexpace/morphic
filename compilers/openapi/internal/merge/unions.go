// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// maxVariantReads bounds the union variants one judgment relates a type to
// (unionArms), which a union nested in a variant multiplies by its own. Stopping
// early only leaves a type unrelated to a union, which the two then compose,
// and that loses nothing.
const maxVariantReads = 64

// unionArms relates a type to an untagged union, each read through aliases, by
// the union's variants: the type is within the union where it is within one
// variant and nothing on the way bounds the union's values of its kinds
// (boundsBeside), and a closed union within the type where every variant is and
// the union's variants do not admit null that the type refuses. Any other pair
// is unrelated here. A variant is judged against the site its union was
// declared at, so swapping first and second flips the answer and changes
// nothing else.
func unionArms(judge typeComparator, firstRef ir.TypeRef, firstType ir.TypeDef, secondRef ir.TypeRef, secondType ir.TypeDef, depth int) relation {
	firstUnion, firstIsUnion := judge.unaliased(firstType).(*ir.Union)
	secondUnion, secondIsUnion := judge.unaliased(secondType).(*ir.Union)
	if firstIsUnion && secondIsUnion {
		return unionsAlike(judge, firstRef, firstUnion, secondRef, secondUnion, depth)
	}
	if firstIsUnion == secondIsUnion {
		return relUnrelated
	}
	if secondIsUnion {
		against := func(typeRef ir.TypeRef) relation { return judge.relateAt(firstRef, typeRef, depth+1) }
		otherNull, _ := judge.nullAdmission(firstRef, depth)
		return byVariants(judge, against, secondUnion, !boundsBeside(judge.registryReader, secondType, judge.typeKinds(firstRef, firstType)), otherNull, depth)
	}
	against := func(typeRef ir.TypeRef) relation { return judge.relateAt(typeRef, secondRef, depth+1).flipped() }
	otherNull, _ := judge.nullAdmission(secondRef, depth)
	return byVariants(judge, against, firstUnion, !boundsBeside(judge.registryReader, firstType, judge.typeKinds(secondRef, secondType)), otherNull, depth).flipped()
}

// unionsAlike relates two untagged unions of one exclusiveness and closedness
// whose variants pair off as the same type (sameSet), so the two admit the
// same values but for the bounds each holds beside them, which decide with
// what else each says (GitHub #2041). Any other pair is unrelated here.
func unionsAlike(judge typeComparator, firstRef ir.TypeRef, firstUnion *ir.Union, secondRef ir.TypeRef, secondUnion *ir.Union, depth int) relation {
	if tagged(firstUnion) || tagged(secondUnion) || firstUnion.Exclusive != secondUnion.Exclusive || firstUnion.Closed != secondUnion.Closed ||
		judge.variants == nil || !judge.variants.Spend(len(firstUnion.Variants)) {
		return relUnrelated
	}
	same := func(rel relation) bool { return rel == relSame }
	if !sameSet(judge, variantTypes(firstUnion), variantTypes(secondUnion), same, judge.variants, depth) {
		return relUnrelated
	}
	rel := relationOfValues(boundsSubsumption(firstUnion.Constraints, secondUnion.Constraints),
		detailOf(judge.sites.walk, extras{Common: firstUnion.TypeCommon, Kinds: typeformat.EveryInstanceKind},
			extras{Common: secondUnion.TypeCommon, Kinds: typeformat.EveryInstanceKind}))
	if rel == relSame {
		return judge.sites.alikeInValues(judge.registryReader, firstRef, firstUnion, secondRef, secondUnion, depth)
	}
	return rel
}

// variantTypes lists the type of each of union's variants, in order.
func variantTypes(union *ir.Union) []ir.TypeRef {
	out := make([]ir.TypeRef, len(union.Variants))
	for i, variant := range union.Variants {
		out[i] = variant.Type
	}
	return out
}

// boundsBeside reports whether typeDef, a union read through aliases, or an
// alias on the way holds a bound of its own applying to kinds. Such a bound
// bounds the values of its kind whichever variant holds them
// (docs/ir/unions.md#bounds-beside-a-union), so a type of those kinds within
// one variant is not shown to be within typeDef.
func boundsBeside(registry registryReader, typeDef ir.TypeDef, kinds typeformat.JSONInstanceKinds) bool {
	if union, ok := registry.unaliased(typeDef).(*ir.Union); ok && boundKinds(union.Constraints)&kinds != 0 {
		return true
	}
	scalar, alias := typeDef.(*ir.Scalar)
	if !alias || scalar.Base == nil {
		return false
	}
	bounded, _ := registry.aliasMemos.kindsBoundBeside.ValueFor(scalar.Base.Target)
	return (boundKinds(scalar.Constraints)|bounded)&kinds != 0
}

// byVariants relates a type to union, an untagged union, where against is the
// type judged against one of union's variants: narrower where it is within
// union, which holds says it may be, broader where union is within it, and
// unrelated otherwise.
func byVariants(judge typeComparator, against func(typeRef ir.TypeRef) relation, union *ir.Union, holds, otherAdmitsNull bool, depth int) relation {
	switch {
	case holds && withinUnion(judge, against, union):
		return relFirstNarrower
	case unionWithin(judge, against, union, otherAdmitsNull, depth):
		return relSecondNarrower
	default:
		return relUnrelated
	}
}

// tagged reports whether union is tagged, so its variants' values say nothing
// of its own: a key-tagged union's wrap a variant's, and a discriminator routes
// by a tag a variant's values need not agree with.
func tagged(union *ir.Union) bool { return union.WireTagged || union.Discriminator != nil }

// unionWithin reports whether every value of union, an untagged union, is a
// value of the type against judges: union is closed and has a variant, each is
// within that type, and if union admits null through its variants then the
// other type also admits null (because choosing union cannot clear a variant's
// nullability). An open union admits a variant it does not list, which nothing
// holds within the type. A read past the judgment's budget is no proof.
func unionWithin(judge typeComparator, against func(typeRef ir.TypeRef) relation, union *ir.Union, otherAdmitsNull bool, depth int) bool {
	if tagged(union) || !union.Closed || len(union.Variants) == 0 {
		return false
	}
	if !otherAdmitsNull {
		if unionAdmitsNull, _ := judge.targetNullAdmission(union.ID, depth); unionAdmitsNull {
			return false
		}
	}
	for _, variant := range union.Variants {
		if judge.variants == nil || !judge.variants.Spend(1) {
			return false
		}
		if rel := against(variant.Type); rel != relSame && rel != relSecondNarrower {
			return false
		}
	}
	return true
}

// withinUnion reports whether every value of the type against judges is a value
// of union, an untagged union: the type is within a variant of an inclusive
// one, which admits what any variant does, or within exactly one variant of an
// exclusive one and disjoint from every other, as one admits no value two
// variants share. A read past the judgment's budget is no proof.
func withinUnion(judge typeComparator, against func(typeRef ir.TypeRef) relation, union *ir.Union) bool {
	if tagged(union) {
		return false
	}
	within := 0
	for _, variant := range union.Variants {
		if judge.variants == nil || !judge.variants.Spend(1) {
			return false
		}
		switch rel := against(variant.Type); {
		case rel == relSame || rel == relFirstNarrower:
			if !union.Exclusive {
				return true
			}
			within++
		case union.Exclusive && rel != relDisjoint:
			return false
		}
	}
	return within == 1
}
