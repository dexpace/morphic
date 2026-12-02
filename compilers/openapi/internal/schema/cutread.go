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

// entriesCut decides schema, whose allOf's entries comp a choice cannot
// compare: one nests past the flattening depth, which cuts the read of the
// kinds themselves, so the position is the top type keeping its allOf whole;
// or there are more than maxRefinedConjuncts, so what the conjuncts say
// decides (cutRead). An entry reading false leaves the composition, which
// keeps it (addFalseEntryPendingKeeps).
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

// cutRead decides schema, whose reading of its conjuncts the bound named
// cut short, by what they say, choosing nothing from what the bound let in
// (docs/compilers/openapi.md#allof-refinement). The kinds are read whole. A
// value set an inline conjunct alone states is chosen by its keyword, as
// beside the allOf. Else a conjunct writing nothing past its kinds says
// nothing: one left is the position, as if written alone; none or several
// left, the position is what the kinds name, keeping each one left, unless
// the kinds are an object alone or null, where they compose, or none, the
// bottom.
func cutRead(loweringContext lowering.Ctx, schema *statement.Schema, conjuncts []conjunct, entries int, bound string) refinementDecision {
	kinds, _ := lowersTo(loweringContext, loweringContext.Statements().Read(schema))
	whole := admitted{kinds: kinds}
	remaining := declaringPastKinds(conjuncts)
	if set := soleValueSet(loweringContext, conjuncts); set != nil {
		remaining = []*conjunct{set}
		admissionReader := newAdmissionReader(loweringContext)
		whole = competingSet(&admissionReader, set.schema)
	}
	if len(remaining) != 1 && (kinds&^kindNull == 0 || kinds&^kindNull == kindObject) {
		// The kinds are read whole whatever the bound cut: an object or a
		// shared null composes, and kinds sharing none are the bottom, as
		// within the bounds.
		composed := refinementDecision{outcome: decisionComposes}
		if kinds == 0 {
			composed.outcome = decisionComposesBottom
		}
		return composed
	}
	refinementValue := refinement{refChoiceReasons: make([]refChoiceReason, entries), admittedTogether: whole, loweredAdmits: whole}
	out := refinementDecision{outcome: decisionRefines}
	switch {
	case len(remaining) == 1:
		out.principalAt, out.hasPrincipal = remaining[0].entryIndex, true
	case len(remaining) > 1:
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
			// A principal the keywords beside the allOf are chooses no entry,
			// as no principal does: each $ref is kept as the cut read leaves it.
			refinementValue.refChoiceReasons[conjunct.entryIndex] = refCut
		}
	}
	out.refinement = refinementValue
	return out
}

// declaringPastKinds returns the conjuncts that write something past their
// kinds, which a cut read cannot weigh: each $ref, and each inline conjunct or
// the keywords beside the allOf writing a keyword the reading reads
// (statement.ReadBeside) other than a type, a nullable, a note or an extension.
// Those writing nothing past their kinds say nothing the kinds do not.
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
// other than its kinds and a key saying nothing (keySaysNothing). role says
// whether schema is the schema written at the position, whose allOf is the
// conjunction itself, or an allOf entry.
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
