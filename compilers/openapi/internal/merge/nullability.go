// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/ir"
)

// intersectNull returns dst admitting null only where both references do, the
// rule foldNullAnswers states for a single schema. The result's null rests on
// a heuristic wherever either side's did, since the declared reading admits it
// only where both declare it, so it names every marker either side carries,
// dst's first and none twice.
func intersectNull(dst, src ir.TypeRef) ir.TypeRef {
	dst.Nullable = dst.Nullable && src.Nullable
	if !dst.Nullable {
		dst.Inferred = ""
		return dst
	}
	dst.Inferred = ir.JoinInferred(dst.Inferred, src.Inferred)
	return dst
}

// nullAdmission reports whether ref admits null, and the heuristic markers that
// admission rests on (empty when declared). It checks ref.Nullable first, then
// the top type, a null literal, or an untagged or payload-tagged union whose
// variants admit null (at least one for an inclusive union, exactly one for an
// exclusive union), within maxJudgeDepth and maxVariantReads.
func (r registryReader) nullAdmission(ref ir.TypeRef, depth int) (admits bool, inferred ir.Inferred) {
	if targetAdmits, targetInferred := r.targetNullAdmission(ref.Target, depth); targetAdmits {
		if !ref.Nullable || targetInferred == "" {
			return true, targetInferred
		}
		if ref.Inferred == "" {
			return true, ""
		}
		return true, ir.JoinInferred(ref.Inferred, targetInferred)
	}
	if ref.Nullable {
		return true, ref.Inferred
	}
	return false, ""
}

// targetNullAdmission reports whether target itself admits null without a
// nullable reference bit, and the heuristic markers that admission rests on.
func (r registryReader) targetNullAdmission(target ir.TypeID, depth int) (admits bool, inferred ir.Inferred) {
	reads := budget.New(budget.AtMost(maxVariantReads))
	return (nullWalk{registry: r, reads: &reads}).target(target, depth)
}

// nullWalk traverses union variants within one variant-read budget to decide
// whether a type admits null through its variants.
type nullWalk struct {
	registry registryReader
	reads    *budget.Budget
}

// target is targetNullAdmission bounded by depth and w.reads.
func (w nullWalk) target(target ir.TypeID, depth int) (bool, ir.Inferred) {
	if depth > maxJudgeDepth {
		return false, ""
	}
	typeDef, ok := w.registry.lookup(target)
	if !ok || ir.IsNilTypeDef(typeDef) {
		return false, ""
	}
	if w.registry.topAt(typeDef, depth) {
		return true, ""
	}
	switch node := w.registry.unaliased(typeDef).(type) {
	case *ir.Union:
		return w.union(node, depth)
	case *ir.Literal:
		return node.Value.Kind == ir.ValueNull, ""
	case *ir.Primitive, *ir.Scalar, *ir.Model, *ir.Enum, *ir.List, *ir.MapT, *ir.Tuple, *ir.External, *ir.Any:
	default:
	}
	return false, ""
}

// union reports whether union admits null through its variants. Key-tagged
// unions wrap every value in a single-key object and never admit null;
// inclusive unions admit null when any variant does, and exclusive unions when
// exactly one does.
func (w nullWalk) union(union *ir.Union, depth int) (bool, ir.Inferred) {
	if union.WireTagged && union.Discriminator == nil {
		return false, ""
	}
	admitting := 0
	var inferred ir.Inferred
	for _, variant := range union.Variants {
		if !w.reads.Spend(1) {
			return false, ""
		}
		var variantAdmits bool
		var variantInferred ir.Inferred
		if variant.Type.Nullable {
			variantAdmits, variantInferred = true, variant.Type.Inferred
		} else {
			variantAdmits, variantInferred = w.target(variant.Type.Target, depth+1)
		}
		if !variantAdmits {
			continue
		}
		admitting++
		if admitting == 1 {
			inferred = variantInferred
			continue
		}
		if union.Exclusive {
			return false, ""
		}
		if inferred == "" || variantInferred == "" {
			inferred = ""
		} else {
			inferred = ir.JoinInferred(inferred, variantInferred)
		}
	}
	return admitting > 0, inferred
}

// nullSubsumption is the holding of two positions' null admission: the one
// admitting no null the other refuses says all the other does of null.
func nullSubsumption(firstAdmitsNull, secondAdmitsNull bool) subsumption {
	return subsumption{first: !firstAdmitsNull || secondAdmitsNull, second: !secondAdmitsNull || firstAdmitsNull}
}

// byNull orders two members of one target by null admission: the one that
// admits less is narrower.
func byNull(firstAdmitsNull, secondAdmitsNull bool) relation {
	switch {
	case firstAdmitsNull == secondAdmitsNull:
		return relSame
	case firstAdmitsNull:
		return secondTypeIsNarrower
	default:
		return firstTypeIsNarrower
	}
}
