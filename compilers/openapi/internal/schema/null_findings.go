// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
)

// nullFindings returns a finding at each null the nullable-inference policy
// reads in where schemaStatement, written at pointer, writes it and its version
// does not, each saying why, and at each `nullable: true` beside a reference
// that widens nothing. It returns none while the policy is off.
func nullFindings(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema, pointer jsontext.Pointer) []ir.Diagnostic {
	if !loweringContext.NullableInference.Enabled() || schemaStatement.Form != schemaast.FormObject {
		return nil
	}
	read := settledNullRead(loweringContext, schemaStatement, nullSkip{})
	store := nullAnswerMemoOf(loweringContext)
	// A oneOf refusing the null its branches share takes it out of the
	// declared reading too (settleUnionNull).
	read.total.asDeclared = store.of[schemaStatement].asDeclared
	var out []ir.Diagnostic
	for conj := range eachNullConjunct(schemaStatement) {
		if conj.Ref != nil || !stated(conj.Schema) {
			continue
		}
		reader := nullWhy{loweringContext: loweringContext, schemaStatement: schemaStatement, conjunct: conj, read: read, answerOf: store.settled}
		at := pointer + conj.Rel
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
// (settleUnionNull) where read, what its conjuncts conjoin to, admits none.
func liftedFinding(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema, read nullConjunctionRead, pointer jsontext.Pointer) []ir.Diagnostic {
	if nullAnswerMemoOf(loweringContext).of[schemaStatement].underInference != nullAdmittedByReference || read.answer().underInference == nullAdmittedByReference {
		return nil
	}
	index, lifted := readLoweredUnion(loweringContext, schemaStatement.Schema).liftedBranch()
	if !lifted {
		return nil
	}
	loweredUnion, _ := readConjunction(loweringContext, schemaStatement.Schema).loweredUnion()
	at := loweredUnion.keyword.branchAt(pointer+loweredUnion.rel, index)
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityInfo, diag.InferredNullable, at, "%s", liftedBranchFinding)}
}

// liftedBranchFinding is the message of a null branch the nullable-inference
// policy lifts for the whole schema beside a rest excluding null.
const liftedBranchFinding = "this branch admits null alone and the rest of the schema excludes null, which JSON Schema " +
	"conjoins to no value, but the nullable-inference policy reads the branch as admitting null for the whole reference; a " +
	"reference whose null rests on it is marked inferred"

// nullWhy reads one conjunct of schemaStatement's conjunction for a null the
// policy reads in: read is what the conjunction says, and answerOf the settled
// answers.
type nullWhy struct {
	schemaStatement *schemaast.NormalizedSchema
	answerOf        nullAnswerLookup
	loweringContext schemactx.Context
	conjunct        schemaast.AllOfConjunct
	read            nullConjunctionRead
}

// own reports whether the conjunct is the keywords schemaStatement's own object
// writes.
func (reason nullWhy) own() bool {
	return reason.conjunct.Rel == "" && reason.conjunct.Schema == reason.schemaStatement.Schema
}

// keywordsFinding reports whether the policy widens the reference
// schemaStatement holds by the value keywords the conjunct writes, which admit
// null where what the reference lands on does not.
func (reason nullWhy) keywordsFinding() bool {
	return reason.read.references > 0 && reason.read.widens() && typedNull(reason.loweringContext, reason.conjunct.Schema).underInference.admits() &&
		reason.read.total.underInference != nullAdmittedByReference
}

// nullableFinding returns the code and message of a finding at the `nullable:
// true` the conjunct writes, and false for none.
func (reason nullWhy) nullableFinding() (string, string, bool) {
	schema := reason.conjunct.Schema
	switch {
	case !nullableTrue(schema):
		return "", "", false
	case reason.read.references > 0 && !reason.read.widens():
		return diag.NullableNotApplied, reason.unwidenedFinding(), reason.read.total.underInference != nullAdmittedByReference
	case reason.read.total.asDeclared == nullAdmittedByReference && (reason.own() || reason.read.references > 0):
		return "", "", false
	case reason.own(), ownNull(reason.loweringContext, schema, nullSkip{}, reason.answerOf).asDeclared != nullAdmittedByReference:
		return diag.InferredNullable, nullableFinding(reason.why()), true
	default:
		return diag.InferredNullable, anotherConjunctFinding, reason.read.total.asDeclared != nullAdmittedByReference
	}
}

// nullableSeverity is the severity of a finding at a `nullable: true`: a
// warning where it widens nothing, since the null its author wrote is then on
// no reference, and an info where the policy reads it in.
func nullableSeverity(code string) ir.Severity {
	if code == diag.NullableNotApplied {
		return ir.SeverityWarning
	}
	return ir.SeverityInfo
}

// unwidenedFinding is the message of a `nullable: true` beside a reference the
// nullable-inference policy widens nothing by: it names each conjunct excluding
// null (nullExcluders), the reference left without a null, its fate, and how to
// fix it.
func (reason nullWhy) unwidenedFinding() string {
	excluders := nullExcluders(reason.loweringContext, reason.schemaStatement, reason.answerOf)
	verb := "excludes"
	if len(excluders) > 1 {
		verb = "exclude"
	}
	holder := "this schema"
	if !reason.own() {
		holder = "the schema writing this allOf"
	}
	base := "nullable: true makes nothing nullable here: " + diag.Series(excluders) + " " + verb +
		" null, so a reference to " + holder + " is not nullable; the nullable-inference policy widens only a $ref written alone"
	if !definesNullableFor(reason.loweringContext, reason.conjunct.Schema) {
		return base + "; kept verbatim under Unmodeled — write type: [..., \"null\"] or anyOf with {type: \"null\"} instead"
	}
	return base + " — make the referenced schema nullable instead"
}

// nullExcluders names, by its path from schemaStatement's position, each
// conjunct of schemaStatement's conjunction that excludes null under the
// lenient reading, as readNull conjoins them. A $dynamicRef schemaStatement
// expands sits beside keywords saying null alone, which the policy widens it
// by, so it is none.
func nullExcluders(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema, answerOf nullAnswerLookup) []string {
	var out []string
	for conj := range eachNullConjunct(schemaStatement) {
		path := strings.TrimPrefix(string(conj.Rel), "/")
		switch {
		case conj.Ref != nil:
			if target := nullTargetOf(loweringContext, conj.Schema); target != nil && answerOf(target).underInference == nullForbidden {
				out = append(out, joinedPath(path, "$ref")+" ("+conj.Ref.Text+")")
			}
		case stated(conj.Schema):
			out = append(out, keywordsExcludingNull(loweringContext, conj, path, answerOf)...)
		}
	}
	return out
}

// keywordsExcludingNull names, below path, each keyword conj writes
// that excludes null under the lenient reading (ownNull).
func keywordsExcludingNull(loweringContext schemactx.Context, conj schemaast.AllOfConjunct, path string,
	answerOf nullAnswerLookup,
) []string {
	schema := conj.Schema
	excludes := map[string]bool{
		"type":  !nullableTrue(schema) && typeNullAnswer(schema) == nullForbidden,
		"const": constNullAnswer(schema) == nullForbidden,
		"enum":  enumNullAnswer(schema) == nullForbidden,
		"allOf": conj.Capped && slices.ContainsFunc(conj.AllOf, func(entry schemaast.Subschema) bool {
			return answerOf(loweringContext.Statements().Subschema(entry)).underInference == nullForbidden
		}),
	}
	for _, union := range unionKeywords {
		branches := union.branchesOf(schema)
		excludes[string(union)] = len(branches) > 0 && branchesNull(loweringContext, branches, answerOf).underInference == nullForbidden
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
	if reason.own() && reason.schemaStatement.PositionRef != nil {
		return "the keywords beside this $ref admit null and what it lands on does not, which JSON Schema " +
			"conjoins to no null, but the nullable-inference policy reads them as admitting null for the whole " +
			"reference; a reference whose null rests on them is marked inferred"
	}
	return "these keywords admit null and what the $ref they conjoin with lands on does not, which JSON Schema " +
		"conjoins to no null, but the nullable-inference policy reads them as admitting null for the whole " +
		"reference; a reference whose null rests on them is marked inferred"
}

// why says why the declared reading leaves the conjunct's conjunction without
// null although it writes `nullable: true`, naming what excludes it.
func (reason nullWhy) why() string {
	schema := reason.conjunct.Schema
	switch {
	case !definesNullableFor(reason.loweringContext, schema):
		return "the dialect this schema is read in defines no nullable keyword"
	case !writesType(schema):
		return "OpenAPI 3.0 applies nullable only to a type written in the same Schema Object, and this schema writes none"
	case enumNullAnswer(schema) == nullForbidden:
		return "this schema's enum lists no null, and OpenAPI 3.0's nullable does not override it"
	case constNullAnswer(schema) == nullForbidden:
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
		if len(branches) > 0 && branchesNull(reason.loweringContext, branches, reason.answerOf).asDeclared == nullForbidden {
			return union, true
		}
	}
	return "", false
}

// conjoinedWhy names the conjunct beside the own object's `nullable: true`
// that excludes null: its $ref, or otherwise an entry of its allOf.
func (reason nullWhy) conjoinedWhy() string {
	if reason.schemaStatement.PositionRef != nil {
		return "what its $ref lands on excludes null, which the keywords beside it conjoin with"
	}
	return "an allOf entry of this schema excludes null, and OpenAPI 3.0's nullable does not override it"
}
