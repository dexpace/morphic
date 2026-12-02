// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// nullFindings returns an info at each null the nullable-inference policy reads
// in where schemaStatement, written at pointer, writes it and its version does
// not, each saying why, and none while the policy is off. Beside a reference,
// each conjunct stating the null the policy widens it by is reported, at its
// `nullable` or at the object writing value keywords, and so is a `nullable:
// true` widening nothing; holding none, each `nullable: true` its version
// leaves without a null is; and so is a union branch whose null the policy
// lifts for the whole schema (settleUnionNull).
func nullFindings(loweringContext lowering.Ctx, schemaStatement *statement.Statement, pointer jsontext.Pointer) []ir.Diagnostic {
	if !loweringContext.NullableInference.Honours() || schemaStatement.Truth != statement.Stated {
		return nil
	}
	read := settledNullRead(loweringContext, schemaStatement, nullSkip{})
	store := nullVerdictStore(loweringContext)
	// A oneOf refusing the null its branches share takes it out of the
	// declared reading too (settleUnionNull).
	read.total.asDeclared = store.of[schemaStatement].asDeclared
	var out []ir.Diagnostic
	for _, conjunctValue := range nullConjuncts(schemaStatement) {
		if conjunctValue.Ref != nil || !stated(conjunctValue.Schema) {
			continue
		}
		reader := nullWhy{loweringContext: loweringContext, schemaStatement: schemaStatement, conjunct: conjunctValue, read: read, verdictOf: store.settled}
		at := pointer + conjunctValue.Rel
		if reader.keywordsFinding() {
			out = append(out, loweringContext.DiagAt(ir.SeverityInfo, diag.InferredNullable, at, "%s", reader.besideReferenceFinding()))
		}
		if code, message, ok := reader.nullableFinding(); ok {
			out = append(out, loweringContext.DiagAt(nullableSeverity(code), code, nullableAt(at), "%s", message))
		}
	}
	return append(out, liftedFinding(loweringContext, schemaStatement, read, pointer)...)
}

// liftedFinding is the info at the branch, written below pointer, whose null
// the nullable-inference policy lifts for the whole of schemaStatement
// (settleUnionNull), where schemaStatement's verdict admits null that read,
// what its conjuncts conjoin to, does not; none where it lifts none, as a union
// of value sets the body meets lifts none (filteredMembersNull).
func liftedFinding(loweringContext lowering.Ctx, schemaStatement *statement.Statement, read nullConjunctionRead, pointer jsontext.Pointer) []ir.Diagnostic {
	if nullVerdictStore(loweringContext).of[schemaStatement].underInference != nullAdmittedByReference || read.verdict().underInference == nullAdmittedByReference {
		return nil
	}
	reading := readLoweredUnion(loweringContext, schemaStatement.Schema)
	index, lifted := reading.liftedBranch()
	if reading.besideRest == unionMembersFilteredByRest || !lifted {
		return nil
	}
	loweredUnion, _ := readConjunction(loweringContext, schemaStatement.Schema).loweredUnion()
	at := loweredUnion.keyword.branchAt(pointer+loweredUnion.rel, index)
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityInfo, diag.InferredNullable, at, "%s", liftedBranchFinding)}
}

// liftedBranchFinding is the message of a null branch the nullable-inference
// policy lifts for the whole schema beside a rest keeping null out.
const liftedBranchFinding = "this branch admits null alone and the rest of the schema keeps null out, which JSON Schema " +
	"conjoins to no value, but the nullable-inference policy reads the branch as admitting null for the whole reference; a " +
	"reference whose null rests on it is marked inferred"

// nullWhy reads one conjunct of schemaStatement's conjunction for a null the
// policy reads in: read is what the conjunction says, and verdictOf the settled
// verdicts.
type nullWhy struct {
	loweringContext lowering.Ctx
	schemaStatement *statement.Statement
	conjunct        statement.AllOfConjunct
	read            nullConjunctionRead
	verdictOf       func(*statement.Statement) nullVerdictReadings
}

// own reports whether the conjunct is the keywords st's own object writes.
func (reason nullWhy) own() bool {
	return reason.conjunct.Rel == "" && reason.conjunct.Schema == reason.schemaStatement.Schema
}

// keywordsFinding reports whether the policy widens the reference st holds by
// the value keywords the conjunct writes, which admit null where what the
// reference lands on does not.
func (reason nullWhy) keywordsFinding() bool {
	return reason.read.references > 0 && reason.read.widens() && typedNull(reason.loweringContext, reason.conjunct.Schema).underInference.admits() &&
		reason.read.total.underInference != nullAdmittedByReference
}

// nullableFinding returns the code and message of a finding at the `nullable:
// true` the conjunct writes, and false for none: where the policy reads in a
// null its version leaves out, beside a reference it widens or in a
// conjunction holding none, and where, beside a reference it widens nothing
// by, it admits no null at all.
func (reason nullWhy) nullableFinding() (string, string, bool) {
	schema := reason.conjunct.Schema
	switch {
	case !nullableTrue(schema):
		return "", "", false
	case reason.read.references > 0 && !reason.read.widens():
		return diag.UnwidenedNullable, reason.unwidenedFinding(), reason.read.total.underInference != nullAdmittedByReference
	case reason.read.total.asDeclared == nullAdmittedByReference && (reason.own() || reason.read.references > 0):
		return "", "", false
	case reason.own(), ownNull(reason.loweringContext, schema, nullSkip{}, reason.verdictOf).asDeclared != nullAdmittedByReference:
		return diag.InferredNullable, nullableFinding(reason.why()), true
	default:
		return diag.InferredNullable, anotherConjunctFinding, reason.read.total.asDeclared != nullAdmittedByReference
	}
}

// nullableSeverity is the severity of a finding at a `nullable: true`: a
// warning where it widens nothing, since the null its author wrote is then on
// no reference, and an info where the policy reads it in.
func nullableSeverity(code string) ir.Severity {
	if code == diag.UnwidenedNullable {
		return ir.SeverityWarning
	}
	return ir.SeverityInfo
}

// unwidenedFinding is the message of a `nullable: true` beside a reference the
// nullable-inference policy widens nothing by: it names each conjunct keeping
// null out (nullExcluders) and the reference left without a null.
func (reason nullWhy) unwidenedFinding() string {
	excluders := nullExcluders(reason.loweringContext, reason.schemaStatement, reason.verdictOf)
	verb := "excludes"
	if len(excluders) > 1 {
		verb = "exclude"
	}
	holder := "this schema"
	if !reason.own() {
		holder = "the schema writing this allOf"
	}
	return "nullable: true makes nothing nullable here: " + strings.Join(excluders, " and ") + " " + verb +
		" null, so a reference to " + holder + " is not nullable; the nullable-inference policy widens only a $ref standing alone"
}

// nullExcluders names, by its path from schemaStatement's position, each
// conjunct of schemaStatement's conjunction that keeps null out under the
// lenient reading, as readNull conjoins them: a reference with the target it
// names, and each keyword of another conjunct that keeps null out. A
// $dynamicRef schemaStatement expands stands beside keywords saying null alone,
// which the policy widens it by, so it is none.
func nullExcluders(loweringContext lowering.Ctx, schemaStatement *statement.Statement, verdictOf func(*statement.Statement) nullVerdictReadings) []string {
	var out []string
	for _, conjunctValue := range nullConjuncts(schemaStatement) {
		path := strings.TrimPrefix(string(conjunctValue.Rel), "/")
		switch {
		case conjunctValue.Ref != nil:
			if target := nullTargetOf(loweringContext, conjunctValue.Schema); target != nil && verdictOf(target).underInference == nullForbidden {
				out = append(out, joinedPath(path, "$ref")+" ("+conjunctValue.Ref.Text+")")
			}
		case stated(conjunctValue.Schema):
			out = append(out, keywordsExcludingNull(loweringContext, conjunctValue, path, verdictOf)...)
		}
	}
	return out
}

// keywordsExcludingNull names, below path, each keyword conjunctValue writes
// that keeps null out under the lenient reading (ownNull): a type a `nullable:
// true` beside it does not widen, a const, an enum, a union none of whose
// branches admits null, and the allOf it writes past the flattening depth.
func keywordsExcludingNull(loweringContext lowering.Ctx, conjunctValue statement.AllOfConjunct, path string,
	verdictOf func(*statement.Statement) nullVerdictReadings,
) []string {
	schema := conjunctValue.Schema
	excludes := map[string]bool{
		"type":  !nullableTrue(schema) && typeNullVerdict(schema) == nullForbidden,
		"const": constNullVerdict(schema) == nullForbidden,
		"enum":  enumNullVerdict(schema) == nullForbidden,
		"allOf": conjunctValue.Capped && slices.ContainsFunc(conjunctValue.AllOf, func(entry statement.Subschema) bool {
			return verdictOf(loweringContext.Statements().Subschema(entry)).underInference == nullForbidden
		}),
	}
	for _, union := range unionKeywords {
		branches := union.branchesOf(schema)
		excludes[string(union)] = len(branches) > 0 && branchesNull(loweringContext, branches, verdictOf).underInference == nullForbidden
	}
	var out []string
	for _, keyword := range []string{"type", "const", "enum", string(oneOfKeyword), string(anyOfKeyword), "allOf"} {
		if excludes[keyword] {
			out = append(out, joinedPath(path, keyword))
		}
	}
	return out
}

// joinedPath is keyword below path, a path from a position, empty for the
// position itself.
func joinedPath(path, keyword string) string {
	if path == "" {
		return keyword
	}
	return path + "/" + keyword
}

// anotherConjunctFinding is the message of a `nullable: true` on an allOf
// entry whose own keywords admit null, read in for the whole conjunction
// another conjunct of which excludes it.
const anotherConjunctFinding = "nullable: true is read as admitting null under the nullable-inference policy, though another " +
	"conjunct of this allOf excludes null, and OpenAPI 3.0's nullable does not override it; a reference " +
	"whose null rests on it is marked inferred"

// nullableFinding is the message of a `nullable: true` the policy reads in,
// though why says its version does not.
func nullableFinding(why string) string {
	return "nullable: true is read as admitting null under the nullable-inference policy, though " + why +
		"; a reference whose null rests on it is marked inferred"
}

// besideReferenceFinding is the message of value keywords admitting null that
// the policy widens a reference by, at the object writing them.
func (reason nullWhy) besideReferenceFinding() string {
	if reason.own() && reason.schemaStatement.BesideRef != nil {
		return "the keywords beside this $ref admit null and what it lands on does not, which JSON Schema " +
			"conjoins to no null, but the nullable-inference policy reads them as admitting null for the whole " +
			"reference; a reference whose null rests on them is marked inferred"
	}
	return "these keywords admit null and what the $ref they conjoin with lands on does not, which JSON Schema " +
		"conjoins to no null, but the nullable-inference policy reads them as admitting null for the whole " +
		"reference; a reference whose null rests on them is marked inferred"
}

// why says why the declared reading leaves the conjunct's conjunction without
// null although it writes `nullable: true`, naming what it writes the null
// beside: once the conjunct writes a type the keyword adds null to, an enum, a
// const or a union beside it that excludes null, by its keyword, or an allOf
// entry or the $ref it conjoins with, never an allOf it does not write.
func (reason nullWhy) why() string {
	schema := reason.conjunct.Schema
	switch {
	case !definesNullableFor(reason.loweringContext, schema):
		return "the dialect this schema is read in defines no nullable keyword"
	case !writesType(schema):
		return "OpenAPI 3.0 applies nullable only to a type written in the same Schema Object, and this schema writes none"
	case enumNullVerdict(schema) == nullForbidden:
		return "this schema's enum lists no null, and OpenAPI 3.0's nullable does not override it"
	case constNullVerdict(schema) == nullForbidden:
		return "this schema's const is not null, and OpenAPI 3.0's nullable does not override it"
	}
	if readLoweredUnion(reason.loweringContext, reason.schemaStatement.Schema).refusesNull {
		return "null matches more than one branch of the oneOf beside it, which a oneOf refuses, and OpenAPI 3.0's " +
			"nullable does not override it"
	}
	if keyword, ok := reason.unionExcludingNull(); ok {
		return "this schema's " + string(keyword) + " admits null in none of its branches, and OpenAPI 3.0's nullable does not override it"
	}
	return reason.conjoinedWhy()
}

// unionExcludingNull returns the keyword of a union the conjunct writes none of
// whose branches admits null under the declared reading, and false where it
// writes none.
func (reason nullWhy) unionExcludingNull() (unionKeyword, bool) {
	for _, union := range unionKeywords {
		branches := union.branchesOf(reason.conjunct.Schema)
		if len(branches) > 0 && branchesNull(reason.loweringContext, branches, reason.verdictOf).asDeclared == nullForbidden {
			return union, true
		}
	}
	return "", false
}

// conjoinedWhy names the conjunct beside the `nullable: true` of the
// conjunction's own object that excludes null: the $ref it writes beside its
// keywords, or otherwise an entry of the allOf it writes. An entry's own
// keywords say why its `nullable` admits no null where they do not (why).
func (reason nullWhy) conjoinedWhy() string {
	if reason.schemaStatement.BesideRef != nil {
		return "what its $ref lands on excludes null, which the keywords beside it conjoin with"
	}
	return "an allOf entry of this schema excludes null, and OpenAPI 3.0's nullable does not override it"
}
