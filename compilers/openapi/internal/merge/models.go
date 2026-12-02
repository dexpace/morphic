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
func modelPairs() *budget.Budget {
	pairBudget := budget.New(budget.AtMost(maxModelPairs))
	return &pairBudget
}

// models relates two models alike in everything but where they and the nodes
// they name were declared (modelSkeleton), as the copy rule relates identical
// nodes (sameNodes): where every type one names relates to the other's as the
// same type, or as that rule relates the two models, the one it picks loses
// nothing of the other, two declared apart included. Any other pair is
// unrelated here, as is one past the judgment's budget.
func (j typeJudge) models(a ir.TypeRef, am *ir.Model, b ir.TypeRef, bm *ir.Model, depth int) relation {
	if j.modelPairs == nil || !j.modelPairs.Spend(1) {
		return relUnrelated
	}
	as, aok := modelSkeleton(am)
	bs, bok := modelSkeleton(bm)
	if !aok || !bok || as.tag != bs.tag || len(as.refs) != len(bs.refs) || !reflect.DeepEqual(as.model, bs.model) {
		return relUnrelated
	}
	if (membersKeepReference(am) || membersKeepReference(bm)) && !j.sites.walk.DeclarationsAdmitAlike(am.Provenance, bm.Provenance) {
		return relUnrelated
	}
	outer := j.sites.copies(a, am, b, bm)
	holds := func(rel relation) bool { return rel == relSame || rel == outer && outer != relUndecided }
	for i := range as.refs {
		if !holds(j.relateAt(as.refs[i], bs.refs[i], depth+1)) {
			return relUnrelated
		}
	}
	if !sameSet(j, as.mixins, bs.mixins, holds, depth) {
		return relUnrelated
	}
	return outer
}

// sameSet reports whether each of as pairs with a distinct one of bs, of one
// null admission, the two related as holds accepts: a model's Mixins compose
// it whatever order they are listed in, so two models composing one set of
// parts are alike (GitHub #2123). The pairing is greedy, which finds one where
// holds reads copies of copies alike.
func sameSet(j typeJudge, as, bs []ir.TypeRef, holds func(relation) bool, depth int) bool {
	if len(as) != len(bs) {
		return false
	}
	paired := make([]bool, len(bs))
	for _, a := range as {
		k := -1
		for candidate, b := range bs {
			if !paired[candidate] && a.Nullable == b.Nullable && holds(j.relateAt(a, b, depth+1)) {
				k = candidate
				break
			}
		}
		if k < 0 {
			return false
		}
		paired[k] = true
	}
	return true
}

// skeleton is a model with what names where it and its members were declared
// cleared, as siteless clears a node's: its own site, each property's ID and
// provenance and those of what it keeps under Unmodeled. Each type it names is
// set apart in refs, in order, with only its target cleared in model, but its
// Mixins, set apart in mixins and cleared in model, which compose it as a set;
// and the discriminator's property is read as its position, tag, or -1 where
// it has none.
type skeleton struct {
	model  ir.Model
	refs   []ir.TypeRef
	mixins []ir.TypeRef
	tag    int
}

// modelSkeleton returns model's skeleton, and false where its discriminator
// names no property of model.
func modelSkeleton(model *ir.Model) (skeleton, bool) {
	sk := skeleton{model: *model, tag: -1}
	extractTarget := func(typeRef ir.TypeRef) ir.TypeRef {
		sk.refs = append(sk.refs, typeRef)
		typeRef.Target = ""
		return typeRef
	}
	sk.model.TypeCommon = siteless(model.TypeCommon)
	sk.model.Properties = make([]ir.Property, len(model.Properties))
	for i, property := range model.Properties {
		property.ID, property.Provenance, property.Unmodeled = "", ir.Provenance{}, sitelessUnmodeled(property.Unmodeled)
		property.Type = extractTarget(property.Type)
		sk.model.Properties[i] = property
	}
	if model.Base != nil {
		sk.model.Base = new(extractTarget(*model.Base))
	}
	sk.model.Implements = extractTargets(model.Implements, extractTarget)
	sk.mixins, sk.model.Mixins = model.Mixins, nil
	if model.AdditionalProperties != nil {
		sk.model.AdditionalProperties = additionalSkeleton(*model.AdditionalProperties, extractTarget)
	}
	if discriminator := model.Discriminator; discriminator != nil && discriminator.Property != "" {
		sk.tag = slices.IndexFunc(model.Properties, func(property ir.Property) bool { return property.ID == discriminator.Property })
		if sk.tag < 0 {
			return skeleton{}, false
		}
		own := *discriminator
		own.Property = ""
		sk.model.Discriminator = &own
	}
	return sk, true
}

// extractTargets applies take to each of refs, in order, into a new slice.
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
// names, value, key and each pattern's value in that order, taken by take.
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

// sitelessUnmodeled copies um with each entry's provenance cleared, as siteless
// clears a node's.
func sitelessUnmodeled(um ir.Unmodeled) ir.Unmodeled {
	return siteless(ir.TypeCommon{Unmodeled: um}).Unmodeled
}

// membersKeepReference reports whether a property of model keeps a reference
// under Unmodeled (keepsReference), which says the same only where what it
// lands on admits alike (FieldDeclarationContext.DeclarationsAdmitAlike).
func membersKeepReference(model *ir.Model) bool {
	return slices.ContainsFunc(model.Properties, func(property ir.Property) bool {
		return keepsReference(&ir.Scalar{Unmodeled: property.Unmodeled})
	})
}
