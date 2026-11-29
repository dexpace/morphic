// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// nullConjunctionRead is what one reading of a statement's conjunction found
// (readNull): every conjunct conjoined, before the policy widens anything; what
// the type, const and enum of its conjuncts but its references say together;
// how many references it holds; whether a conjunct but a reference writes a
// union, structure or `nullable: true`; whether, holding no reference, it
// writes a `nullable: true` the policy reads for the whole of it; and whether a
// reference it holds lands on another.
type nullConjunctionRead struct {
	total, typed               nullReading
	references                 int
	union, structure, nullable bool
	nullableWhole              bool
	landsOnReference           bool
}

// widens reports whether the nullable-inference policy reads the conjunction
// as admitting null whatever its conjuncts conjoin to
// (docs/compilers/openapi.md#nullable): holding exactly one reference, beside
// which a `nullable: true`, or value keywords admitting null together, state a
// null and no conjunct writes a union or structure, the position's own among
// them, it is that reference or null, whichever object writes the null;
// holding none, a `nullable: true` the schema or an entry speaking for it
// writes admits null for all of it.
func (r nullConjunctionRead) widens() bool {
	if r.references == 0 {
		return r.nullableWhole
	}
	return r.references == 1 && !r.union && !r.structure && (r.nullable || r.typed.lenient == nullAdmittedByReference)
}

// verdict is the statement's verdict: its conjuncts conjoined, the lenient
// reading widened where the policy widens it.
func (r nullConjunctionRead) verdict() nullReading {
	out := r.total
	if r.widens() {
		out.lenient = nullAdmittedByReference
	}
	return out
}

// nullSkip is a union a reading leaves out: the one schema writes under
// keyword, as a union holder's rest does, and none for the zero nullSkip.
type nullSkip struct {
	schema  *statement.Schema
	keyword string
}

// skips reports whether s leaves out the union schema writes under keyword.
func (s nullSkip) skips(schema *statement.Schema, keyword string) bool {
	return s.schema != nil && s.schema == schema && s.keyword == keyword
}

// readNull reads st's conjunction (nullConjuncts) for null over dep, the
// verdicts of the schemas it reads (nullReadsOf): each reference is what it
// lands on, each other conjunct what its own keywords say (ownNull), the union
// skip names aside. A statement stating no schema object forbids null where it
// reads as `false`, and says nothing otherwise.
func readNull(loweringContext lowering.Ctx, st *statement.Statement, skip nullSkip, dep func(*statement.Statement) nullReading) nullConjunctionRead {
	var read nullConjunctionRead
	if st.Truth != statement.Stated {
		if st.Truth.ReadsFalse() {
			read.total = nullReadingAlike(nullForbidden)
		}
		return read
	}
	conjuncts := nullConjuncts(st)
	expansion := nullExpansionOf(loweringContext, st)
	for _, conjunctValue := range conjuncts {
		if conjunctValue.Ref != nil {
			read.references++
		}
	}
	if expansion != nil {
		read.references++
		read.total = dep(expansion)
	}
	for _, conjunctValue := range conjuncts {
		read.add(loweringContext, conjunctValue, skip, dep)
	}
	if read.references == 0 {
		read.nullableWhole = nullableTrue(st.Schema) || len(nullableFoldingEntries(loweringContext, st.Schema)) > 0
	}
	return read
}

// add conjoins conjunctValue, one conjunct of the conjunction r reads, the
// union skip names left out.
func (r *nullConjunctionRead) add(loweringContext lowering.Ctx, conjunctValue statement.AllOfConjunct, skip nullSkip,
	dep func(*statement.Statement) nullReading,
) {
	switch {
	case conjunctValue.Ref != nil:
		target := nullTargetOf(loweringContext, conjunctValue.Schema)
		if target == nil {
			return
		}
		r.total = r.total.conjoin(dep(target))
		r.landsOnReference = r.landsOnReference || target.Ref != nil
	case conjunctValue.Truth.ReadsFalse():
		r.total, r.typed = r.total.conjoin(nullReadingAlike(nullForbidden)), r.typed.conjoin(nullReadingAlike(nullForbidden))
	case stated(conjunctValue.Schema):
		own := ownNull(loweringContext, conjunctValue.Schema, skip, r.references == 0, dep)
		if conjunctValue.Capped {
			for _, b := range conjunctValue.AllOf {
				own = own.conjoin(dep(loweringContext.Statements().Subschema(b)))
			}
		}
		r.total, r.typed = r.total.conjoin(own), r.typed.conjoin(typedNull(loweringContext, conjunctValue.Schema))
		r.union = r.union || writesUnionBut(conjunctValue.Schema, skip)
		r.structure = r.structure || writesStructure(conjunctValue.Schema)
		r.nullable = r.nullable || nullableTrue(conjunctValue.Schema)
	}
}

// ownNull is what schema, one object of a conjunction, says of null by its own
// keywords: its type, const and enum (typedNull), and each union it writes but
// the one skip names (branchesNull). Its `nullable: true` admits null under
// the lenient reading: for its own keywords whole where the conjunction holds
// no reference, unions included, as such a schema is read whole; and beside a
// reference for its type alone, as a union beside one conjoins.
func ownNull(loweringContext lowering.Ctx, schema *statement.Schema, skip nullSkip, noReference bool, dep func(*statement.Statement) nullReading) nullReading {
	typed := typedNull(loweringContext, schema)
	nullable := nullableTrue(schema)
	if nullable {
		typed.lenient = nullAdmittedByReference
	}
	out := typed.conjoin(ownUnionsNull(loweringContext, schema, skip, dep))
	if nullable && noReference {
		out.lenient = nullAdmittedByReference
	}
	return out
}

// ownUnionsNull is what the unions schema writes but the one skip names say of
// null, conjoined (branchesNull).
func ownUnionsNull(loweringContext lowering.Ctx, schema *statement.Schema, skip nullSkip, dep func(*statement.Statement) nullReading) nullReading {
	choice := schema.ChoiceKeywords()
	out := nullReadingAlike(nullSilent)
	for _, union := range []struct {
		keyword  string
		branches []statement.Subschema
	}{{"oneOf", choice.OneOf}, {"anyOf", choice.AnyOf}} {
		if len(union.branches) > 0 && !skip.skips(schema, union.keyword) {
			out = out.conjoin(branchesNull(loweringContext, union.branches, dep))
		}
	}
	return out
}

// writesUnionBut reports whether schema writes a union but the one skip names.
func writesUnionBut(schema *statement.Schema, skip nullSkip) bool {
	choice := schema.ChoiceKeywords()
	return len(choice.OneOf) > 0 && !skip.skips(schema, "oneOf") || len(choice.AnyOf) > 0 && !skip.skips(schema, "anyOf")
}

// writesStructure reports whether schema writes a keyword that applies to the
// members or elements of an instance, which the nullable-inference policy
// reads as a conjunct of its own beside a reference.
func writesStructure(schema *statement.Schema) bool {
	return hasAnyKey(schema, structureKeywords)
}

// structureKeywords are the keywords applying to the members or elements of an
// instance (writesStructure).
var structureKeywords = []string{"properties", "items", "prefixItems", "additionalProperties", "patternProperties"}

// branchesNull is what one union's branches say of null, read over dep, under
// each reading: forbidden where every branch forbids it; admitted and held by
// the reference where a branch the union lifts admits it (nullBranch); admitted
// and held by the variants where another branch admits it; and silent
// otherwise.
func branchesNull(loweringContext lowering.Ctx, branches []statement.Subschema, dep func(*statement.Statement) nullReading) nullReading {
	declared, lenient := branchesRead{forbid: true}, branchesRead{forbid: true}
	for _, b := range branches {
		bs := loweringContext.Statements().Subschema(b)
		verdict := dep(bs)
		lifted := inlineBranch(bs) && leavesOnlyNull(loweringContext, bs.Schema) && verdict.admits(loweringContext)
		declared.add(verdict.declared, lifted)
		lenient.add(verdict.lenient, lifted)
	}
	return nullReading{declared: declared.verdict(), lenient: lenient.verdict()}
}

// branchesRead is what a union's branches read so far say of null under one
// reading: whether every one forbids it, and whether a lifted branch, or
// another, admits it.
type branchesRead struct {
	forbid, lifted, admits bool
}

// add reads one more branch, whose verdict is verdict and which the union
// lifts where lifted.
func (r *branchesRead) add(verdict nullVerdict, lifted bool) {
	r.forbid = r.forbid && verdict == nullForbidden
	switch {
	case lifted && verdict == nullAdmittedByReference:
		r.lifted = true
	case verdict.admits():
		r.admits = true
	}
}

// verdict is the union's verdict under the reading r reads.
func (r branchesRead) verdict() nullVerdict {
	switch {
	case r.forbid:
		return nullForbidden
	case r.lifted:
		return nullAdmittedByReference
	case r.admits:
		return nullAdmittedByVariants
	default:
		return nullSilent
	}
}

// nullableFoldingEntriesKey keys what nullableFoldingEntries read of one
// schema.
type nullableFoldingEntriesKey struct {
	schema *statement.Schema
}

// nullableFoldingEntries returns the entries of s's flattened allOf, each at
// its pointer under s's, that speak for s, write `nullable: true` and write no
// properties (foldsNullable). Every use of s asks, so it is read once a run. An
// entry writing `false` widens nothing, though it speaks where the only `true`
// beside it is on a $ref entry, which no fold compares.
func nullableFoldingEntries(loweringContext lowering.Ctx, schema *statement.Schema) []allOfEntry {
	return lowering.ReadOncePerRun(loweringContext, nullableFoldingEntriesKey{schema}, func() []allOfEntry {
		if !allOfDecides(loweringContext, schema) {
			return nil
		}
		comp := allOfEntries(loweringContext, schema, "")
		var out []allOfEntry
		for i, speaks := range foldingAllOfEntries(loweringContext, schema) {
			entry := comp.entries[i]
			if speaks && nullableTrue(entry.schema.Schema) && foldsNullable(entry.schema.Schema) {
				out = append(out, entry)
			}
		}
		return out
	})
}
