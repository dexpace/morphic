// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// nullBranch reports whether the union branch schemaStatement is the union's
// null, lifted onto the reference to the union rather than made a variant
// (docs/compilers/openapi.md#union-null-variant): written inline and of null
// alone (NullAlone), so it would lower on its own to the Enum with no member
// behind a nullable reference that the reference's bit says. A $ref branch
// names a node the source declares, and stays the variant naming it.
func nullBranch(loweringContext lowering.Ctx, schemaStatement *statement.Statement) bool {
	return inlineBranch(schemaStatement) && NullAlone(loweringContext, schemaStatement.Schema)
}

// restNull is what body says of null by all it writes but the union of
// holder it elects at body, keyword, holder being body or an entry of its
// allOf: read at the holder from its conjuncts' verdicts, so the union holder
// passes over among it is a conjunct of that rest wherever it is written
// (docs/compilers/openapi.md#union-beside-structure).
func restNull(loweringContext lowering.Ctx, body, holder *statement.Schema) nullVerdictReadings {
	keyword := loweredKeyword(loweringContext, body, holder)
	return settledNullRead(loweringContext, loweringContext.Statements().Read(body), nullSkip{schema: holder, keyword: keyword}).verdict()
}

// bodyNull is what schema says of null outside every union its conjunction
// holds: its other conjuncts conjoined, each reference what it lands on, and
// widened where the policy widens the whole conjunction (policyWidens). No
// depth cuts it.
func bodyNull(loweringContext lowering.Ctx, schema *statement.Schema) nullVerdictReadings {
	out := settledNullRead(loweringContext, loweringContext.Statements().Read(schema), nullSkip{every: true}).total
	if policyWidens(loweringContext, schema) {
		out.underInference = nullAdmittedByReference
	}
	return out
}

// policyWidens reports whether the nullable-inference policy, on, reads
// schema's whole conjunction, its unions among it, as admitting null whatever
// they conjoin to (nullConjunctionRead.widens), so each of its unions shares
// that null.
func policyWidens(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return loweringContext.NullableInference.Honours() &&
		settledNullRead(loweringContext, loweringContext.Statements().Read(schema), nullSkip{}).widens()
}

// settledNullRead is readNull of schemaStatement over the run's settled
// verdicts, a view it only reads: schemaStatement's own verdict is settled
// first (nullVerdictReadingsOf), which settles every verdict its reading asks
// (nullReadsOf), so the reading settles nothing itself.
func settledNullRead(loweringContext lowering.Ctx, schemaStatement *statement.Statement, skip nullSkip) nullConjunctionRead {
	nullVerdictReadingsOf(loweringContext, schemaStatement)
	return readNull(loweringContext, schemaStatement, skip, nullVerdictStore(loweringContext).settled)
}

// inlineBranch reports whether schemaStatement is a schema written in place: no
// boolean, and no reference site (typed.Bindings.RefSite).
func inlineBranch(schemaStatement *statement.Statement) bool {
	return schemaStatement != nil && stated(schemaStatement.Schema) && schemaStatement.Ref == nil
}

// liftedNull is a null branch (nullBranch) of a union, where it is written,
// and the Unmodeled key that keeps it, `openapi:<combinator>/<index>`: its path
// from the schema writing the union, as an allOf entry's is.
type liftedNull struct {
	schema *statement.Schema
	at     jsontext.Pointer
	key    string
}

// liftedNulls returns the null branches of the union unionBranches elects of
// schema at position, schema written at pointer, in source order.
func liftedNulls(loweringContext lowering.Ctx, position, schema *statement.Schema, pointer jsontext.Pointer) []liftedNull {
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
func declaresOnlyTheNull(loweringContext lowering.Ctx, liftedBranch liftedNull, key string) bool {
	switch key {
	case "type", "const":
		return true
	case "enum":
		return !typeExcludesEnumMember(liftedBranch.schema)
	case "nullable":
		return loweringContext.Rules().At(loweringContext.Position(liftedBranch.at)).Defines(key) || loweringContext.NullableInference.Honours() && nullableTrue(liftedBranch.schema)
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
// pointer, that write a key beside those saying the null (declaresOnlyTheNull):
// an annotation, an extension or any other keyword, but a `null` written for
// one, which is that keyword left out (annotation.WritesKeywordLeftOut), and an
// extension no JSON holds, which the branch's reading reports dropped
// (liftedNullFindings). A branch is no variant, so nothing else keeps what it
// says.
func nullBranchKeeps(loweringContext lowering.Ctx, position, schema *statement.Schema, pointer jsontext.Pointer) []keptNullBranch {
	var out []keptNullBranch
	for _, liftedBranch := range liftedNulls(loweringContext, position, schema, pointer) {
		var written []string
		for _, key := range liftedBranch.schema.Keys {
			if !declaresOnlyTheNull(loweringContext, liftedBranch, key.Name) && !annotation.WritesKeywordLeftOut(liftedBranch.schema, key.Name) &&
				!annotation.ExtensionNoJSONHolds(liftedBranch.schema, key.Name) {
				written = append(written, key.Name)
			}
		}
		if len(written) > 0 {
			out = append(out, keptNullBranch{liftedNull: liftedBranch, written: written})
		}
	}
	return out
}

// nullBranchesKept returns each of kept whole under its key, as no_ir_home:
// nothing is degraded, the null being typed exactly, and only what else the
// branch says of that alternative has no field. One stored is reported at its
// branch, and one the keeper cannot convert is reported by it instead, each
// report paired with the branch's key. An extension no JSON holds is left out,
// the branch's own reading reporting it (liftedNullFindings) and the keeper
// one written deeper.
func nullBranchesKept(loweringContext lowering.Ctx, kept []keptNullBranch) (ir.Unmodeled, annotation.KeptReports) {
	var held ir.Unmodeled
	reports := make(annotation.KeptReports, 0, len(kept))
	for _, keptBranch := range kept {
		stored, keptDiags := preserveNullBranch(loweringContext, &held, keptBranch)
		if stored {
			keptDiags = append(keptDiags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, keptBranch.at,
				"this branch admits null alone, which the reference to this position holds, so it is no variant; "+
					"the branch (%s) is kept verbatim under Unmodeled", strings.Join(keptBranch.written, ", ")))
		}
		reports = append(reports, annotation.ReportsOf(keptBranch.key, keptDiags...)...)
	}
	return held, reports
}

// recordNullBranches keeps each of kept on unmodeled and returns the reports,
// each paired with its branch's key (nullBranchesKept).
func recordNullBranches(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, kept []keptNullBranch) annotation.KeptReports {
	held, reports := nullBranchesKept(loweringContext, kept)
	*unmodeled = annotation.MergeUnmodeled(*unmodeled, held)
	return reports
}

// preserveNullBranch keeps keptBranch whole in unmodeled under its key, but
// each extension no JSON holds, reporting one written below keptBranch's own
// keywords, which the branch's reading does not reach.
func preserveNullBranch(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, keptBranch keptNullBranch) (bool, []ir.Diagnostic) {
	reason := ir.ReasonNoIRHome
	if typeExcludesEnumMember(keptBranch.schema) {
		// The enum lists members its type excludes, which the IR holds nowhere.
		reason = ir.ReasonDegradedLowering
	}
	whole, dropped, err := annotation.RenderDroppingExtensions(keptBranch.schema.Node)
	if err != nil {
		return preserveNode(loweringContext, unmodeled, keptBranch.key, keptBranch.schema.Node, reason, keptBranch.at)
	}
	annotation.PreserveInto(unmodeled, keptBranch.key, whole, reason, loweringContext.Place().At(keptBranch.at))
	deeper := slices.DeleteFunc(dropped, func(at jsontext.Pointer) bool { return at.Parent() == "" })
	return true, annotation.DroppedExtensionDiags(loweringContext.Place().At(keptBranch.at), deeper)
}

// liftedNullFindings returns what reading each null branch of schema's union,
// written at pointer, reports at the branch, as its own lowering reports it
// where it is a variant: a null the nullable-inference policy reads in
// (nullFindings), an enum entry repeating an earlier one (enumRepeats) and
// an extension no JSON holds, dropped as the extension reader drops it, which
// the document writes whichever path takes the branch.
func liftedNullFindings(loweringContext lowering.Ctx, position, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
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
			if annotation.ExtensionNoJSONHolds(liftedBranch.schema, key.Name) {
				diags = append(diags, annotation.ExtensionDroppedDiag(loweringContext.Place().At(liftedBranch.at+ids.Ptr(key.Name))))
			}
		}
	}
	return diags
}
