// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// nullBranch reports whether the union branch schemaStatement is the union's
// null, lifted onto the reference to the union rather than made a variant
// (docs/compilers/openapi.md#union-null-variant): written inline and of null
// alone (NullAlone), so it would lower on its own to the Enum with no member
// behind a nullable reference that the reference's bit says. A $ref branch
// names a node the source declares, and stays the variant naming it.
func nullBranch(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) bool {
	return inlineBranch(schemaStatement) && NullAlone(loweringContext, schemaStatement.Schema)
}

// restNull is what rest says of null by all it writes but the union of holder
// it chooses, holder being rest or an entry of its allOf, so the union passed
// over is a conjunct of that rest wherever it is written
// (docs/compilers/openapi.md#union-beside-structure).
func restNull(loweringContext schemactx.Context, rest, holder *schemaast.Schema) nullAnswerReadings {
	keyword := loweredKeyword(loweringContext, rest, holder)
	return settledNullRead(loweringContext, loweringContext.Statements().Read(rest), nullSkip{schema: holder, keyword: keyword}).answer()
}

// restNullWithoutUnions is what schema says of null outside every union its
// conjunction holds, widened where the policy widens the whole conjunction. No
// depth cuts it.
func restNullWithoutUnions(loweringContext schemactx.Context, schema *schemaast.Schema) nullAnswerReadings {
	out := settledNullRead(loweringContext, loweringContext.Statements().Read(schema), nullSkip{every: true}).total
	if policyWidens(loweringContext, schema) {
		out.underInference = nullAdmittedByReference
	}
	return out
}

// policyWidens reports whether the nullable-inference policy reads schema's
// whole conjunction, its unions among it, as admitting null, so each of its
// unions shares that null.
func policyWidens(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	return loweringContext.NullableInference.Enabled() &&
		settledNullRead(loweringContext, loweringContext.Statements().Read(schema), nullSkip{}).widens()
}

// settledNullRead is readNull of schemaStatement over the run's settled
// answers: settling schemaStatement's own answer first settles every answer
// its reading asks, so the reading settles nothing itself.
func settledNullRead(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema, skip nullSkip) nullConjunctionRead {
	nullAnswerReadingsOf(loweringContext, schemaStatement)
	return readNull(loweringContext, schemaStatement, skip, nullAnswerMemoOf(loweringContext).settled)
}

// inlineBranch reports whether schemaStatement is a schema written in place: no
// boolean, and no reference site (refmodel.Bindings.RefSite).
func inlineBranch(schemaStatement *schemaast.NormalizedSchema) bool {
	return schemaStatement != nil && stated(schemaStatement.Schema) && schemaStatement.Ref == nil
}

// liftedNull is a null branch (nullBranch) of a union, where it is written,
// and the Unmodeled key that keeps it, `openapi:<combinator>/<index>`: its path
// from the schema writing the union, as an allOf entry's is.
type liftedNull struct {
	schema *schemaast.Schema
	at     jsontext.Pointer
	key    string
}

// liftedNulls returns the null branches of the union loweredKeyword chooses of
// schema at position, schema written at pointer, in source order.
func liftedNulls(loweringContext schemactx.Context, position, schema *schemaast.Schema, pointer jsontext.Pointer) []liftedNull {
	key := loweredKeyword(loweringContext, position, schema)
	branches := key.branchesOf(schema)
	var out []liftedNull
	for i, branch := range branches {
		schemaStatement := loweringContext.Statements().Subschema(branch)
		if !nullBranch(loweringContext, schemaStatement) {
			continue
		}
		out = append(out, liftedNull{schema: schemaStatement.Schema, at: key.branchAt(pointer, i), key: "openapi:" + key.branchPath(i)})
	}
	return out
}

// declaresOnlyTheNull reports whether key, written on the null branch
// liftedBranch, says only the null the reference to its union holds: a type, an
// enum or a const, and a nullable where it is read, by the dialect defining it
// or by the nullable-inference policy (docs/compilers/openapi.md#nullable). A
// nullable neither reads is a keyword its dialect does not define, kept as one
// is.
func declaresOnlyTheNull(loweringContext schemactx.Context, liftedBranch liftedNull, key string) bool {
	switch key {
	case "type", "const":
		return true
	case "enum":
		return !typeExcludesEnumMember(liftedBranch.schema)
	case "nullable":
		return loweringContext.Rules().RulesAt(loweringContext.DocPointer(liftedBranch.at)).Defines(key) || loweringContext.NullableInference.Enabled() && nullableTrue(liftedBranch.schema)
	default:
		return false
	}
}

// keptNullBranch is a null branch that writes more than its null, with the
// keys that do.
type keptNullBranch struct {
	liftedNull
	written []string
}

// nullBranchKeeps returns the null branches of schema's union, written at
// pointer, that write a key beside those saying the null, a keyword written
// `null` and an extension no JSON holds aside. A branch is no variant, so
// nothing else keeps what it says.
func nullBranchKeeps(loweringContext schemactx.Context, position, schema *schemaast.Schema, pointer jsontext.Pointer) []keptNullBranch {
	var out []keptNullBranch
	for _, liftedBranch := range liftedNulls(loweringContext, position, schema, pointer) {
		var written []string
		for _, key := range liftedBranch.schema.Keys {
			_, dropped := unmodeled.ExtensionDropCause(liftedBranch.schema, key.Name)
			if !declaresOnlyTheNull(loweringContext, liftedBranch, key.Name) && !unmodeled.WritesKeywordLeftOut(liftedBranch.schema, key.Name) && !dropped {
				written = append(written, key.Name)
			}
		}
		if len(written) > 0 {
			out = append(out, keptNullBranch{liftedNull: liftedBranch, written: written})
		}
	}
	return out
}

// nullBranchesKept returns each of kept whole under its key, as unimplemented:
// the null is typed exactly, and only what else the branch says has no field.
// Each report is paired with the branch's key.
func nullBranchesKept(loweringContext schemactx.Context, kept []keptNullBranch) (ir.Unmodeled, unmodeled.KeptReports) {
	var held ir.Unmodeled
	reports := make(unmodeled.KeptReports, 0, len(kept))
	for _, keptBranch := range kept {
		stored, keptDiags := keepNullBranch(loweringContext, &held, keptBranch)
		if stored {
			keptDiags = append(keptDiags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, keptBranch.at,
				"this branch admits null alone, which the reference to this position holds, so it is no variant; "+
					"the branch (%s) is kept verbatim under Unmodeled", strings.Join(keptBranch.written, ", ")))
		}
		reports = append(reports, unmodeled.ReportsOf(keptBranch.key, keptDiags...)...)
	}
	return held, reports
}

// recordNullBranches keeps each of kept on unmodeled and returns the reports,
// each paired with its branch's key (nullBranchesKept).
func recordNullBranches(loweringContext schemactx.Context, keptMap *ir.Unmodeled, kept []keptNullBranch) unmodeled.KeptReports {
	held, reports := nullBranchesKept(loweringContext, kept)
	*keptMap = unmodeled.MergeUnmodeled(*keptMap, held)
	return reports
}

// keepNullBranch keeps keptBranch whole in unmodeled under its key, but
// each extension no JSON holds, reporting one written below keptBranch's own
// keywords, which the branch's reading does not reach.
func keepNullBranch(loweringContext schemactx.Context, keptMap *ir.Unmodeled, keptBranch keptNullBranch) (bool, []ir.Diagnostic) {
	reason := ir.ReasonUnimplemented
	if typeExcludesEnumMember(keptBranch.schema) {
		// The enum lists members its type excludes, which the IR holds nowhere.
		reason = ir.ReasonDegradedLowering
	}
	whole, dropped, err := unmodeled.RenderDroppingExtensions(keptBranch.schema.Node)
	if err != nil {
		return keepNode(loweringContext, keptMap, keptBranch.key, keptBranch.schema.Node, reason, keptBranch.at)
	}
	unmodeled.KeepInto(keptMap, keptBranch.key, whole, reason, loweringContext.Place().At(keptBranch.at))
	deeper := slices.DeleteFunc(dropped, func(drop unmodeled.DroppedExtension) bool { return drop.Pointer.Parent() == "" })
	return true, unmodeled.DroppedExtensionDiags(loweringContext.Place().At(keptBranch.at), deeper)
}

// liftedNullFindings returns what reading each null branch of schema's union,
// written at pointer, reports at the branch, as its own lowering would as a
// variant: the document writes them whichever path takes the branch.
func liftedNullFindings(loweringContext schemactx.Context, position, schema *schemaast.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	lifted := liftedNulls(loweringContext, position, schema, pointer)
	diags := make([]ir.Diagnostic, 0, len(lifted))
	for _, liftedBranch := range lifted {
		diags = append(diags, nullFindings(loweringContext, loweringContext.Statements().Read(liftedBranch.schema), liftedBranch.at)...)
		entries := readEnum(liftedBranch.schema.Enum(), liftedBranch.at)
		diags = append(diags, enumRepeats(loweringContext, liftedBranch.schema, entries)...)
		if typeExcludesEnumMember(liftedBranch.schema) {
			diags = append(diags, excludedEnumMembers(loweringContext, entries)...)
		}
		for _, key := range liftedBranch.schema.Keys {
			if cause, dropped := unmodeled.ExtensionDropCause(liftedBranch.schema, key.Name); dropped {
				diags = append(diags, unmodeled.ExtensionDroppedDiag(loweringContext.Place().At(jsonpointer.Append(liftedBranch.at, key.Name)), cause))
			}
		}
	}
	return diags
}
