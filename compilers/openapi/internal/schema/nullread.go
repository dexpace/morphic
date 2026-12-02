// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// nullConjunctionRead is what one reading of a statement's conjunction found
// (readNull): every conjunct conjoined, before the policy widens anything; its
// conjuncts but its references conjoined; how many references it holds;
// whether a conjunct but a reference writes a union, structure or `nullable:
// true`; and whether a reference it holds lands on another.
type nullConjunctionRead struct {
	total, own                 nullVerdictReadings
	references                 int
	union, structure, nullable bool
	landsOnReference           bool
}

// widens reports whether the nullable-inference policy reads the conjunction
// as admitting null whatever its conjuncts conjoin to
// (docs/compilers/openapi.md#nullable): holding no reference, where any of its
// objects writes `nullable: true`; holding exactly one, where its other
// conjuncts admit null together, a `nullable: true` admitting it for the
// object writing it, and none writes a union or structure, the position's own
// among them, so it is that reference or null. Two references are no such
// reference.
func (r nullConjunctionRead) widens() bool {
	if r.references == 0 {
		return r.nullable
	}
	return r.references == 1 && !r.union && !r.structure && r.own.underInference == nullAdmittedByReference
}

// verdict is the statement's verdict: its conjuncts conjoined, the lenient
// reading widened where the policy widens it.
func (r nullConjunctionRead) verdict() nullVerdictReadings {
	out := r.total
	if r.widens() {
		out.underInference = nullAdmittedByReference
	}
	return out
}

// nullSkip is the unions a reading leaves out: the one schema writes under
// keyword, as a union holder's rest does, every union where every says, as a
// body read outside them does, and none for the zero nullSkip.
type nullSkip struct {
	schema  *statement.Schema
	keyword unionKeyword
	every   bool
}

// skips reports whether s leaves out the union schema writes under keyword.
func (s nullSkip) skips(schema *statement.Schema, keyword unionKeyword) bool {
	return s.every || s.schema != nil && s.schema == schema && s.keyword == keyword
}

// readNull reads schemaStatement's conjunction (nullConjuncts) for null over
// verdictOf, the verdicts of the schemas it reads (nullReadsOf): each reference
// is what it lands on, each other conjunct what its own keywords say (ownNull),
// the union skip names aside. A statement stating no schema object forbids null
// where it reads as `false`, and says nothing otherwise.
func readNull(loweringContext lowering.Ctx, schemaStatement *statement.Statement, skip nullSkip, verdictOf func(*statement.Statement) nullVerdictReadings) nullConjunctionRead {
	var read nullConjunctionRead
	if schemaStatement.Truth != statement.Stated {
		if schemaStatement.Truth.ReadsFalse() {
			read.total = nullVerdictReadingsAlike(nullForbidden)
		}
		return read
	}
	for _, conjunctValue := range nullConjuncts(schemaStatement) {
		if conjunctValue.Ref != nil {
			read.references++
		}
		read.add(loweringContext, conjunctValue, skip, verdictOf)
	}
	if expansion := nullExpansionOf(loweringContext, schemaStatement); expansion != nil {
		read.references++
		read.total = read.total.conjoin(verdictOf(expansion))
	}
	return read
}

// add conjoins conjunctValue, one conjunct of the conjunction r reads, the
// union skip names left out.
func (r *nullConjunctionRead) add(loweringContext lowering.Ctx, conjunctValue statement.AllOfConjunct, skip nullSkip,
	verdictOf func(*statement.Statement) nullVerdictReadings,
) {
	switch {
	case conjunctValue.Ref != nil:
		target := nullTargetOf(loweringContext, conjunctValue.Schema)
		if target == nil {
			return
		}
		r.total = r.total.conjoin(verdictOf(target))
		r.landsOnReference = r.landsOnReference || target.Ref != nil
	case conjunctValue.Truth.ReadsFalse():
		r.total, r.own = r.total.conjoin(nullVerdictReadingsAlike(nullForbidden)), r.own.conjoin(nullVerdictReadingsAlike(nullForbidden))
	case stated(conjunctValue.Schema):
		own := ownNull(loweringContext, conjunctValue.Schema, skip, verdictOf)
		if conjunctValue.Capped {
			for _, entry := range conjunctValue.AllOf {
				own = own.conjoin(verdictOf(loweringContext.Statements().Subschema(entry)))
			}
		}
		r.total, r.own = r.total.conjoin(own), r.own.conjoin(own)
		r.union = r.union || writesUnionBut(conjunctValue.Schema, skip)
		r.structure = r.structure || writesStructure(conjunctValue.Schema)
		r.nullable = r.nullable || nullableTrue(conjunctValue.Schema)
	}
}

// ownNull is what schema, one object of a conjunction, says of null by its own
// keywords: its type, const and enum (typedNull), its `nullable: true`
// admitting null for its type under the lenient reading, as OpenAPI 3.0.3
// applies it, a const or enum beside it conjoining as another object's would,
// and each union it writes but the one skip names (branchesNull).
func ownNull(loweringContext lowering.Ctx, schema *statement.Schema, skip nullSkip, verdictOf func(*statement.Statement) nullVerdictReadings) nullVerdictReadings {
	return writtenNull(loweringContext, schema).conjoin(ownUnionsNull(loweringContext, schema, skip, verdictOf))
}

// writtenNull is what schema's value keywords say of null, read from schema
// alone: its type, const and enum (typedNull), its `nullable: true` admitting
// null for its type under the lenient reading, a const or enum beside it
// conjoining as another object's would.
func writtenNull(loweringContext lowering.Ctx, schema *statement.Schema) nullVerdictReadings {
	typed := typedNull(loweringContext, schema)
	if nullableTrue(schema) {
		typed.underInference = foldNullVerdicts(nullAdmittedByReference, constNullVerdict(schema), enumNullVerdict(schema))
	}
	return typed
}

// ownUnionsNull is what the unions schema writes but the one skip names say of
// null, conjoined (branchesNull).
func ownUnionsNull(loweringContext lowering.Ctx, schema *statement.Schema, skip nullSkip, verdictOf func(*statement.Statement) nullVerdictReadings) nullVerdictReadings {
	out := nullVerdictReadingsAlike(nullSaysNothing)
	for _, union := range unionKeywords {
		if branches := union.branchesOf(schema); len(branches) > 0 && !skip.skips(schema, union) {
			out = out.conjoin(branchesNull(loweringContext, branches, verdictOf))
		}
	}
	return out
}

// writesUnionBut reports whether schema writes a union but the one skip names.
func writesUnionBut(schema *statement.Schema, skip nullSkip) bool {
	return slices.ContainsFunc(unionKeywords, func(union unionKeyword) bool {
		return len(union.branchesOf(schema)) > 0 && !skip.skips(schema, union)
	})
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

// branchesNull is what one union's branches say of null, read over verdictOf,
// under each reading: forbidden where every branch forbids it; admitted and
// held by the reference where a branch the union lifts admits it
// (nullBranch); admitted and held by the variants where another branch admits
// it; and silent otherwise. Where the union lifts a branch beside one other,
// it collapses to the reference to that one, which holds the null it admits
// (docs/compilers/openapi.md#union-null-variant), so asLowered counts it there.
func branchesNull(loweringContext lowering.Ctx, branches []statement.Subschema, verdictOf func(*statement.Statement) nullVerdictReadings) nullVerdictReadings {
	declared, lenient, asLowered := branchesRead{forbid: true}, branchesRead{forbid: true}, branchesRead{forbid: true}
	liftedCount := 0
	for _, branch := range branches {
		branchStatement := loweringContext.Statements().Subschema(branch)
		verdict := verdictOf(branchStatement)
		lifted := inlineBranch(branchStatement) && leavesOnlyNull(loweringContext, branchStatement.Schema) && verdict.admits(loweringContext)
		declared.add(verdict.asDeclared, lifted)
		lenient.add(verdict.underInference, lifted)
		asLowered.add(verdict.asLowered, lifted)
		if lifted {
			liftedCount++
		}
	}
	out := nullVerdictReadings{asDeclared: declared.verdict(), underInference: lenient.verdict(), asLowered: asLowered.verdict()}
	if liftedCount > 0 && len(branches)-liftedCount == 1 && out.asLowered == nullAdmittedByVariants {
		out.asLowered = nullAdmittedByReference
	}
	return out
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
		return nullSaysNothing
	}
}
