// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"
	"strconv"

	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
)

// entriesCut decides schema, whose allOf entries a choice cannot compare. An
// entry nesting past the flattening depth cuts the read of the kinds, so the
// position is the top type keeping its allOf whole; more than
// maxRefinedConjuncts entries leave what the conjuncts say to decide (cutRead).
// A false entry beside non-object conjuncts lowers as the closed empty bottom
// model (composedBottomDecision), while one beside objects stays composed so
// object properties stay intact.
func entriesCut(loweringContext schemactx.Context, schema *schemaast.Schema, entries []allOfEntry, one bool) refinementDecision {
	switch {
	case slices.ContainsFunc(entries, func(entry allOfEntry) bool { return entry.schema.Form.IsFalseSchema() }):
		if falseEntryBottom(loweringContext, schema, entries) {
			return composedBottomDecision{}
		}
		return composedDecision{}
	case slices.ContainsFunc(entries, func(entry allOfEntry) bool { return entry.capped }):
		return refinedKeepingAllOfWholeDecision{
			refinement: refinement{refChoiceReasons: make([]refChoiceReason, len(entries)), admittedTogether: admitted{kinds: kindAny}, loweredAdmits: admitted{kinds: kindAny}},
		}
	}
	admissionReader := newAdmissionReaderFor(loweringContext, schema)
	conjuncts, _ := (conjunctChooser{reader: &admissionReader}).conjuncts(schema, entries, one)
	return cutRead(loweringContext, schema, conjuncts, len(entries), "the "+strconv.Itoa(maxRefinedConjuncts)+" conjuncts one choice compares")
}

// falseEntryBottom reports whether the non-false conjuncts of schema's allOf
// exclude objects (so the schema is not a composed object model and should
// lower through composeBottom like its $ref twin).
func falseEntryBottom(loweringContext schemactx.Context, schema *schemaast.Schema, entries []allOfEntry) bool {
	reader := newAdmissionReaderFor(loweringContext, schema)
	kinds := reader.written(schema, reader.nullable).kinds
	for _, entry := range entries {
		if entry.capped {
			return false
		}
		if entry.schema.Form.IsFalseSchema() || entry.wrapper {
			continue
		}
		if entry.schema.Ref != nil {
			kinds &= admissionOf(loweringContext, entry.schema).kinds
			continue
		}
		if stated(entry.schema.Schema) {
			kinds &= reader.written(entry.schema.Schema, reader.nullable).kinds
		}
	}
	return kinds&kindObject == 0
}

// cutRead decides schema, whose conjunct reading the bound named cut short, by
// what the conjuncts say, choosing nothing from what the bound let in
// (docs/compilers/openapi.md#allof-refinement). The kinds are read whole, and a
// conjunct writing nothing past them says nothing.
func cutRead(loweringContext schemactx.Context, schema *schemaast.Schema, conjuncts []conjunct, entries int, bound string) refinementDecision {
	kinds, _ := lowersTo(loweringContext, loweringContext.Statements().Read(schema))
	whole := admitted{kinds: kinds}
	remaining := declaringPastKinds(conjuncts)
	set := soleValueSet(loweringContext, conjuncts)
	if set != nil {
		remaining = []*conjunct{set}
		admissionReader := newAdmissionReader(loweringContext)
		whole = (conjunctChooser{reader: &admissionReader}).competingSet(set.schema)
	}
	fitsPrincipal := len(remaining) == 1 && (set != nil || cutPrincipalFitsKinds(loweringContext, schema, remaining[0], kinds))
	if !fitsPrincipal && (kinds&^kindNull == 0 || kinds&^kindNull == kindObject) {
		// The kinds are read whole, so these decide as within the bounds.
		if kinds == 0 {
			return composedBottomDecision{}
		}
		return composedDecision{}
	}
	refined := refinement{refChoiceReasons: make([]refChoiceReason, entries), admittedTogether: whole, loweredAdmits: whole}
	var out refinedDecision
	switch {
	case fitsPrincipal:
		out.principal = new(remaining[0].entryIndex)
	case len(remaining) >= 1:
		refined.cutBy, refined.kindsNamed = bound, true
	default:
		refined.kindsNamed = true
	}
	principal, hasPrincipal := decisionPrincipal(out)
	_, principalIsEntry := namedEntry(principal, hasPrincipal)
	for _, conjunct := range conjuncts {
		if !conjunct.writesRef() {
			continue
		}
		if hasPrincipal && conjunct.entryIndex == principal {
			out.ref = new(conjunct.entryIndex)
		} else if !principalIsEntry {
			// A principal beside the allOf chooses no entry: each $ref is kept
			// as the cut read leaves it.
			entryOffset, _ := conjunct.entryIndex.Entry()
			refined.refChoiceReasons[entryOffset] = refCut
		}
	}
	out.refinement = refined
	return out
}

// cutPrincipalFitsKinds reports whether candidate, the sole remaining conjunct
// after a cut read, admits no kind outside kinds (and does not admit null when
// schema's conjunction forbids it): picking a wider conjunct as principal would
// drop the narrowing conjuncts beside it without reporting them.
func cutPrincipalFitsKinds(loweringContext schemactx.Context, schema *schemaast.Schema, candidate *conjunct, kinds kindSet) bool {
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
		role := unmodeled.AllOfEntrySchema
		if conjunct.entry == nil {
			role = unmodeled.PositionSchema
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
func writesPastKinds(schema *schemaast.Schema, role unmodeled.SchemaRole) bool {
	return slices.ContainsFunc(schema.Keys, func(key schemaast.Key) bool {
		switch {
		case keySaysNothing(schema, key), role == unmodeled.PositionSchema && key.Name == "allOf", key.Name == "type", key.Name == "nullable":
			return false
		default:
			return true
		}
	})
}

// soleValueSet returns the one inline conjunct stating a value set some
// reading converts, the keywords beside the allOf among them, and nil where
// none or several do.
func soleValueSet(loweringContext schemactx.Context, conjuncts []conjunct) *conjunct {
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

// budgetCut names the cap a read went past.
func budgetCut(membersExhausted bool) string {
	if membersExhausted {
		return "the " + strconv.Itoa(maxAdmissionMembers) + " value-set members one reading takes in"
	}
	return "the " + strconv.Itoa(maxAdmissionReads) + " schemas one reading takes in"
}
