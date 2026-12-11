// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"
	"strconv"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// entriesCut decides schema, whose allOf entries a choice cannot compare. An
// entry nesting past the flattening depth cuts the read of the kinds, so the
// position is the top type keeping its allOf whole; more than
// maxRefinedConjuncts entries leave what the conjuncts say to decide (cutRead).
// A false entry leaves the decision to the composition, which keeps it.
func entriesCut(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition, one bool) refinementDecision {
	switch {
	case slices.ContainsFunc(comp.entries, func(entry allOfEntry) bool { return entry.schema.Truth.ReadsFalse() }):
		return refinementDecision{}
	case slices.ContainsFunc(comp.entries, func(entry allOfEntry) bool { return entry.capped }):
		return refinementDecision{outcome: decisionRefinesKeepingAllOfWhole,
			refinement: refinement{refChoiceReasons: make([]refChoiceReason, len(comp.entries)), admittedTogether: admitted{kinds: kindAny}, loweredAdmits: admitted{kinds: kindAny}}}
	}
	admissionReader := newAdmissionReader(loweringContext)
	admissionReader.nullable = definesNullableFor(loweringContext, schema)
	conjuncts, _ := admissionReader.conjuncts(schema, comp, one)
	return cutRead(loweringContext, schema, conjuncts, len(comp.entries), "the "+strconv.Itoa(maxRefinedConjuncts)+" conjuncts one election compares")
}

// cutRead decides schema, whose conjunct reading the bound named cut short, by
// what the conjuncts say, choosing nothing from what the bound let in
// (docs/compilers/openapi.md#allof-refinement). The kinds are read whole, and a
// conjunct writing nothing past them says nothing.
func cutRead(loweringContext lowering.Ctx, schema *statement.Schema, conjuncts []conjunct, entries int, bound string) refinementDecision {
	kinds, _ := lowersTo(loweringContext, loweringContext.Statements().Read(schema))
	whole := admitted{kinds: kinds}
	remaining := declaringPastKinds(conjuncts)
	set := soleValueSet(loweringContext, conjuncts)
	if set != nil {
		remaining = []*conjunct{set}
		admissionReader := newAdmissionReader(loweringContext)
		whole = competingSet(&admissionReader, set.schema)
	}
	fitsPrincipal := len(remaining) == 1 && (set != nil || cutPrincipalFitsKinds(loweringContext, schema, remaining[0], kinds))
	if !fitsPrincipal && (kinds&^kindNull == 0 || kinds&^kindNull == kindObject) {
		// The kinds are read whole, so these decide as within the bounds.
		composed := refinementDecision{outcome: decisionComposes}
		if kinds == 0 {
			composed.outcome = decisionComposesBottom
		}
		return composed
	}
	refinementValue := refinement{refChoiceReasons: make([]refChoiceReason, entries), admittedTogether: whole, loweredAdmits: whole}
	out := refinementDecision{outcome: decisionRefines}
	switch {
	case fitsPrincipal:
		out.principalAt, out.hasPrincipal = remaining[0].entryIndex, true
	case len(remaining) >= 1:
		refinementValue.cutBy, refinementValue.kindsNamed = bound, true
	default:
		refinementValue.kindsNamed = true
	}
	principal, hasPrincipal := out.principal()
	_, principalIsEntry := namedEntry(principal, hasPrincipal)
	for _, conjunct := range conjuncts {
		if !conjunct.writesRef() {
			continue
		}
		if hasPrincipal && conjunct.entryIndex == principal {
			out.refAt, out.readsThrough = conjunct.entryIndex, true
		} else if !principalIsEntry {
			// A principal beside the allOf chooses no entry: each $ref is kept
			// as the cut read leaves it.
			refinementValue.refChoiceReasons[conjunct.entryIndex] = refCut
		}
	}
	out.refinement = refinementValue
	return out
}

// cutPrincipalFitsKinds reports whether candidate, the sole remaining conjunct
// after a cut read, admits no kind outside kinds (and does not admit null when
// schema's conjunction forbids it): picking a wider conjunct as principal would
// drop the narrowing conjuncts beside it without reporting them.
func cutPrincipalFitsKinds(loweringContext lowering.Ctx, schema *statement.Schema, candidate *conjunct, kinds kindSet) bool {
	if candidate.entry != nil {
		principalKinds, _ := lowersTo(loweringContext, candidate.entry.schema)
		if principalKinds&^kinds != 0 {
			return false
		}
		return !nullAnswerReadingsOf(loweringContext, loweringContext.Statements().Read(schema)).forbids(loweringContext) ||
			nullAnswerReadingsOf(loweringContext, candidate.entry.schema).forbids(loweringContext)
	}
	firm, _ := ownKinds(loweringContext, schema)
	return firm&^kinds == 0
}

// declaringPastKinds returns the conjuncts writing something past their kinds,
// which a cut read cannot weigh: each $ref, and each conjunct writing a keyword
// the reading reads other than a type, a nullable, a note or an extension.
func declaringPastKinds(conjuncts []conjunct) []*conjunct {
	var out []*conjunct
	for i := range conjuncts {
		conjunct := &conjuncts[i]
		role := annotation.AllOfEntrySchema
		if conjunct.entry == nil {
			role = annotation.PositionSchema
		}
		if conjunct.writesRef() || writesPastKinds(conjunct.schema, role) {
			out = append(out, conjunct)
		}
	}
	return out
}

// writesPastKinds reports whether schema writes a keyword the reading reads
// other than its kinds and a key saying nothing; at the position, role
// PositionSchema, its allOf is the conjunction itself and not counted.
func writesPastKinds(schema *statement.Schema, role annotation.SchemaRole) bool {
	return slices.ContainsFunc(schema.Keys, func(key statement.Key) bool {
		switch {
		case keySaysNothing(schema, key), role == annotation.PositionSchema && key.Name == "allOf", key.Name == "type", key.Name == "nullable":
			return false
		default:
			return true
		}
	})
}

// soleValueSet returns the one inline conjunct stating a value set some
// reading converts, the keywords beside the allOf among them, and nil where
// none or several do.
func soleValueSet(loweringContext lowering.Ctx, conjuncts []conjunct) *conjunct {
	var set *conjunct
	for i := range conjuncts {
		conjunct := &conjuncts[i]
		if conjunct.writesRef() || !enumWritten(conjunct.schema) && conjunct.schema.Const() == nil ||
			writesUnreadValueSet(loweringContext, conjunct.schema) {
			continue
		}
		if set != nil {
			return nil
		}
		set = conjunct
	}
	return set
}

// budgetCut names the cap admissionReaderValue's read went past.
func budgetCut(admissionReaderValue *admissionReader) string {
	if admissionReaderValue.members.Exhausted() {
		return "the " + strconv.Itoa(maxAdmissionMembers) + " value-set members one reading takes in"
	}
	return "the " + strconv.Itoa(maxAdmissionReads) + " schemas one reading takes in"
}
