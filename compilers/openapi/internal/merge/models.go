// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"reflect"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/ir"
)

// maxModelPairs bounds the pairs of models one judgment compares member by
// member (models). A $ref to a sibling position adds width at no cost in
// document size, so nested models compared without it could cost their width to
// the power of the depth. Stopping early only leaves two models unrelated,
// which compose, and that loses nothing.
const maxModelPairs = 64

// modelPairs is a fresh budget for the model pairs one judgment compares.
func modelPairs() *budget.Counter {
	pairBudget := budget.New(budget.AtMost(maxModelPairs))
	return &pairBudget
}

// models relates two models alike in everything but where they and the nodes
// they name were declared, as the copy rule relates identical nodes, where
// every type one names relates to the other's as the same type or as that rule
// relates the two models. Any other pair is unrelated here, as is one past the
// judgment's budget.
func (judge typeComparator) models(firstRef ir.TypeRef, firstModel *ir.Model, secondRef ir.TypeRef, secondModel *ir.Model, depth int) relation {
	if judge.modelPairs == nil || !judge.modelPairs.Spend(1) {
		return relUnrelated
	}
	firstSkeleton, firstOK := modelSkeleton(firstModel)
	secondSkeleton, secondOK := modelSkeleton(secondModel)
	if !firstOK || !secondOK || firstSkeleton.hasTag != secondSkeleton.hasTag || firstSkeleton.tag != secondSkeleton.tag ||
		len(firstSkeleton.refs) != len(secondSkeleton.refs) || !reflect.DeepEqual(firstSkeleton.model, secondSkeleton.model) {
		return relUnrelated
	}
	if (membersKeepReference(firstModel) || membersKeepReference(secondModel)) &&
		!judge.sites.walk.DeclarationsEquivalent(firstModel.Provenance, secondModel.Provenance) {
		return relUnrelated
	}
	outer := judge.sites.copies(judge.registryReader, firstRef, firstModel, secondRef, secondModel, depth)
	holds := func(rel relation) bool { return rel == relSame || rel == outer && outer != relUndecided }
	for i := range firstSkeleton.refs {
		if !holds(judge.relateAt(firstSkeleton.refs[i], secondSkeleton.refs[i], depth+1)) {
			return relUnrelated
		}
	}
	if !sameSet(judge, firstSkeleton.mixins, secondSkeleton.mixins, holds, judge.modelPairs, depth) {
		return relUnrelated
	}
	return outer
}

// sameSet reports whether each of firstRefs pairs with a distinct one of
// secondRefs, of one null admission, the two related as holds accepts: a
// model's Mixins compose it whatever order they are listed in, so two models
// composing one set of parts are alike (GitHub #2123). Exact target matches are
// paired in O(n) first, and any remaining structural pairs spend from
// pairBudget so reversed lists cannot drive quadratic work.
func sameSet(judge typeComparator, firstRefs, secondRefs []ir.TypeRef, holds func(relation) bool,
	pairBudget *budget.Counter, depth int,
) bool {
	if len(firstRefs) != len(secondRefs) {
		return false
	}
	if len(firstRefs) == 0 {
		return true
	}
	firstNull := make([]bool, len(firstRefs))
	secondNull := make([]bool, len(secondRefs))
	buckets := make(map[ir.TypeID][]int, len(secondRefs))
	for index, secondRef := range secondRefs {
		secondNull[index], _ = judge.nullAdmission(secondRef, depth+1)
		buckets[secondRef.Target] = append(buckets[secondRef.Target], index)
	}
	paired := make([]bool, len(secondRefs))
	var unmatched []int
	for index, firstRef := range firstRefs {
		firstNull[index], _ = judge.nullAdmission(firstRef, depth+1)
		if !matchExactTarget(buckets, paired, secondNull, firstRef.Target, firstNull[index]) {
			unmatched = append(unmatched, index)
		}
	}
	for _, firstIndex := range unmatched {
		matched, ok := findStructuralMatch(judge, firstRefs[firstIndex], firstNull[firstIndex], secondRefs, secondNull, paired, holds, pairBudget, depth)
		if !ok {
			return false
		}
		paired[matched] = true
	}
	return true
}

// findStructuralMatch finds an unpaired element of secondRefs matching
// firstRef (same null admission and relation satisfying holds), spending one
// pairBudget unit per structural check. It returns false when none matches or
// pairBudget runs out.
func findStructuralMatch(judge typeComparator, firstRef ir.TypeRef, firstAdmitsNull bool,
	secondRefs []ir.TypeRef, secondNull, paired []bool, holds func(relation) bool,
	pairBudget *budget.Counter, depth int,
) (int, bool) {
	for candidate, secondRef := range secondRefs {
		if paired[candidate] || firstAdmitsNull != secondNull[candidate] {
			continue
		}
		if pairBudget == nil || !pairBudget.Spend(1) {
			return 0, false
		}
		if holds(judge.relateAt(firstRef, secondRef, depth+1)) {
			return candidate, true
		}
	}
	return 0, false
}

// matchExactTarget pairs target with an unpaired entry in buckets[target] whose
// null admission equals admitsNull, marking it paired.
func matchExactTarget(buckets map[ir.TypeID][]int, paired, secondNull []bool, target ir.TypeID, admitsNull bool) bool {
	for _, candidate := range buckets[target] {
		if !paired[candidate] && secondNull[candidate] == admitsNull {
			paired[candidate] = true
			return true
		}
	}
	return false
}

// skeleton is a model with what names where it and its members were declared
// cleared, as siteless clears a node's: its own site, each property's ID and
// provenance and those of what it keeps under Unmodeled. Each type it names is
// set apart in refs, in order, with only its target cleared in model, but its
// Mixins, set apart in mixins and cleared in model, which compose it as a set;
// and the discriminator's property is read as its position, tag, with hasTag
// reporting whether it has one.
type skeleton struct {
	model  ir.Model
	refs   []ir.TypeRef
	mixins []ir.TypeRef
	tag    int
	hasTag bool
}

// modelSkeleton returns model's skeleton, and false where its discriminator
// names no property of model.
func modelSkeleton(model *ir.Model) (skeleton, bool) {
	result := skeleton{model: *model}
	extractTarget := func(typeRef ir.TypeRef) ir.TypeRef {
		result.refs = append(result.refs, typeRef)
		typeRef.Target = ""
		return typeRef
	}
	result.model.TypeCommon = siteless(model.TypeCommon)
	result.model.Properties = make([]ir.Property, len(model.Properties))
	for i, property := range model.Properties {
		property.ID, property.Provenance, property.Unmodeled = "", ir.Provenance{}, sitelessUnmodeled(property.Unmodeled)
		property.Type = extractTarget(property.Type)
		result.model.Properties[i] = property
	}
	if model.Base != nil {
		result.model.Base = new(extractTarget(*model.Base))
	}
	result.model.Implements = extractTargets(model.Implements, extractTarget)
	result.mixins, result.model.Mixins = model.Mixins, nil
	if model.AdditionalProperties != nil {
		result.model.AdditionalProperties = additionalSkeleton(*model.AdditionalProperties, extractTarget)
	}
	if discriminator := model.Discriminator; discriminator != nil && discriminator.Property != "" {
		tagIndex := slices.IndexFunc(model.Properties, func(property ir.Property) bool { return property.ID == discriminator.Property })
		if tagIndex < 0 {
			return skeleton{}, false
		}
		result.tag, result.hasTag = tagIndex, true
		own := *discriminator
		own.Property = ""
		result.model.Discriminator = &own
	}
	return result, true
}

// extractTargets applies extractTarget to each of refs, in order, into a new
// slice.
func extractTargets(refs []ir.TypeRef, extractTarget func(ir.TypeRef) ir.TypeRef) []ir.TypeRef {
	if refs == nil {
		return nil
	}
	out := make([]ir.TypeRef, len(refs))
	for i, typeRef := range refs {
		out[i] = extractTarget(typeRef)
	}
	return out
}

// additionalSkeleton is modelSkeleton's reading of a catch-all: each type it
// names, value, key and each pattern's value in that order, taken by
// extractTarget.
func additionalSkeleton(additional ir.AdditionalProperties, extractTarget func(ir.TypeRef) ir.TypeRef) *ir.AdditionalProperties {
	if additional.Value != nil {
		additional.Value = new(extractTarget(*additional.Value))
	}
	if additional.Key != nil {
		additional.Key = new(extractTarget(*additional.Key))
	}
	patterns := slices.Clone(additional.Patterns)
	for i := range patterns {
		patterns[i].Value = extractTarget(patterns[i].Value)
	}
	additional.Patterns = patterns
	return &additional
}

// sitelessUnmodeled copies unmodeled with each entry's provenance cleared, as
// siteless clears a node's.
func sitelessUnmodeled(unmodeled ir.Unmodeled) ir.Unmodeled {
	return siteless(ir.TypeCommon{Unmodeled: unmodeled}).Unmodeled
}

// membersKeepReference reports whether a property of model keeps a reference
// under Unmodeled (keepsReference), which says the same only where what it
// lands on admits alike (FieldDeclarationContext.DeclarationsEquivalent).
func membersKeepReference(model *ir.Model) bool {
	return slices.ContainsFunc(model.Properties, func(property ir.Property) bool {
		return keepsReference(&ir.Scalar{Unmodeled: property.Unmodeled})
	})
}
