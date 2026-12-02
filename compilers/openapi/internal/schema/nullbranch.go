// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// nullBranch reports whether the union branch js is the union's null, lifted
// onto the reference to the union rather than made a variant
// (docs/compilers/openapi.md#union-null-variant): written inline and of null
// alone (NullAlone), so it would lower on its own to the Enum with no member
// behind a nullable reference that the reference's bit says. A $ref branch
// names a node the source declares, and stays the variant naming it.
func nullBranch(loweringContext lowering.Ctx, js *statement.Statement) bool {
	return inlineBranch(js) && NullAlone(loweringContext, js.Schema)
}

// restNull is what body says of null by all it writes but the union of
// holder it elects at body, keyword, holder being body or an entry of its
// allOf: read at the holder from its conjuncts' verdicts, so the union holder
// passes over among it is a conjunct of that rest wherever it is written
// (docs/compilers/openapi.md#union-beside-structure).
func restNull(loweringContext lowering.Ctx, body, holder *statement.Schema) nullReading {
	st := loweringContext.Statements().Read(body)
	nullVerdictOf(loweringContext, st)
	_, keyword, _ := unionBranches(loweringContext, body, holder)
	return readNull(loweringContext, st, nullSkip{schema: holder, keyword: keyword}, nullVerdictStore(loweringContext).settled).verdict()
}

// bodyNull is what schema says of null outside every union its conjunction
// holds: its other conjuncts conjoined, each reference what it lands on, and
// widened where the policy widens the whole conjunction, which a union in it
// stops (nullConjunctionRead.widens). No depth cuts it.
func bodyNull(loweringContext lowering.Ctx, schema *statement.Schema) nullReading {
	st := loweringContext.Statements().Read(schema)
	nullVerdictOf(loweringContext, st)
	settled := nullVerdictStore(loweringContext).settled
	out := readNull(loweringContext, st, nullSkip{every: true}, settled).total
	if readNull(loweringContext, st, nullSkip{}, settled).widens() {
		out.lenient = nullAdmittedByReference
	}
	return out
}

// policyWidens reports whether the nullable-inference policy, on, reads
// schema's whole conjunction, its unions among it, as admitting null whatever
// they conjoin to (nullConjunctionRead.widens), so each of its unions shares
// that null.
func policyWidens(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	if !loweringContext.NullableInference.Honours() {
		return false
	}
	st := loweringContext.Statements().Read(schema)
	nullVerdictOf(loweringContext, st)
	return readNull(loweringContext, st, nullSkip{}, nullVerdictStore(loweringContext).settled).widens()
}

// unionNull is what the unions schema writes say of null, their branches each
// read for their verdict, conjoined.
func unionNull(loweringContext lowering.Ctx, schema *statement.Schema) nullReading {
	nullVerdictOf(loweringContext, loweringContext.Statements().Read(schema))
	return ownUnionsNull(loweringContext, schema, nullSkip{}, nullVerdictStore(loweringContext).settled)
}

// inlineBranch reports whether js is a schema written in place: no boolean,
// and no reference site (typed.Bindings.RefSite).
func inlineBranch(js *statement.Statement) bool {
	return js != nil && stated(js.Schema) && js.Ref == nil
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
	branches, key, _ := unionBranches(loweringContext, position, schema)
	var out []liftedNull
	for i, b := range branches {
		st := loweringContext.Statements().Subschema(b)
		if !nullBranch(loweringContext, st) {
			continue
		}
		index := strconv.Itoa(i)
		out = append(out, liftedNull{schema: st.Schema, at: pointer + ids.Ptr(key, index), key: "openapi:" + key + "/" + index})
	}
	return out
}

// saysTheNull reports whether key, written on the null branch b, says only
// the null the reference to its union holds: a type, an enum or a const, and a
// nullable where it is read, by the dialect defining it or by the
// nullable-inference policy (docs/compilers/openapi.md#nullable). A nullable
// neither reads is a keyword its dialect does not define, kept as one is.
func saysTheNull(loweringContext lowering.Ctx, b liftedNull, key string) bool {
	switch key {
	case "type", "const":
		return true
	case "enum":
		return !typeExcludesEnumMember(b.schema)
	case "nullable":
		return loweringContext.Rules().At(loweringContext.Position(b.at)).Defines(key) || loweringContext.NullableInference.Honours() && nullableTrue(b.schema)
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
// pointer, that write a key beside those saying the null (saysTheNull): an
// annotation, an extension or any other keyword, but a `null` written for one,
// which is that keyword left out (annotation.WritesKeywordLeftOut), and an
// extension no JSON holds, which the branch's reading reports dropped
// (liftedNullFindings). A branch is no variant, so nothing else keeps what it
// says.
func nullBranchKeeps(loweringContext lowering.Ctx, position, schema *statement.Schema, pointer jsontext.Pointer) []keptNullBranch {
	var out []keptNullBranch
	for _, b := range liftedNulls(loweringContext, position, schema, pointer) {
		var written []string
		for _, key := range b.schema.Keys {
			if !saysTheNull(loweringContext, b, key.Name) && !annotation.WritesKeywordLeftOut(b.schema, key.Name) &&
				!annotation.ExtensionNoJSONHolds(b.schema, key.Name) {
				written = append(written, key.Name)
			}
		}
		if len(written) > 0 {
			out = append(out, keptNullBranch{liftedNull: b, written: written})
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
	for _, b := range kept {
		stored, keptDiags := preserveNullBranch(loweringContext, &held, b)
		if stored {
			keptDiags = append(keptDiags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, b.at,
				"this branch admits null alone, which the reference to this position holds, so it is no variant; "+
					"the branch (%s) is kept verbatim under Unmodeled", strings.Join(b.written, ", ")))
		}
		reports = append(reports, annotation.ReportsOf(b.key, keptDiags...)...)
	}
	return held, reports
}

// recordNullBranches keeps each of kept on unmodeled, the Unmodeled of a node
// whose builder keeps them itself, and returns the reports (nullBranchesKept).
func recordNullBranches(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, kept []keptNullBranch) []ir.Diagnostic {
	held, reports := nullBranchesKept(loweringContext, kept)
	*unmodeled = annotation.MergeUnmodeled(*unmodeled, held)
	return reports.Diagnostics()
}

// preserveNullBranch keeps b whole in unmodeled under its key, but each
// extension no JSON holds, reporting one written below b's own keywords, which
// the branch's reading does not reach.
func preserveNullBranch(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, b keptNullBranch) (bool, []ir.Diagnostic) {
	reason := ir.ReasonNoIRHome
	if typeExcludesEnumMember(b.schema) {
		// The enum lists members its type excludes, which the IR holds nowhere.
		reason = ir.ReasonDegradedLowering
	}
	whole, dropped, err := annotation.RenderDroppingExtensions(b.schema.Node)
	if err != nil {
		return preserveNode(loweringContext, unmodeled, b.key, b.schema.Node, reason, b.at)
	}
	annotation.PreserveInto(unmodeled, b.key, whole, reason, loweringContext.Place().At(b.at))
	deeper := slices.DeleteFunc(dropped, func(at jsontext.Pointer) bool { return at.Parent() == "" })
	return true, annotation.DroppedExtensionDiags(loweringContext.Place().At(b.at), deeper)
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
	for _, b := range lifted {
		diags = append(diags, nullFindings(loweringContext, loweringContext.Statements().Read(b.schema), siteAt(b.at))...)
		entries := readEnum(b.schema.Enum(), b.at)
		diags = append(diags, enumRepeats(loweringContext, b.schema, entries)...)
		if typeExcludesEnumMember(b.schema) {
			diags = append(diags, excludedEnumMembers(loweringContext, entries)...)
		}
		for _, key := range b.schema.Keys {
			if annotation.ExtensionNoJSONHolds(b.schema, key.Name) {
				diags = append(diags, annotation.ExtensionDroppedDiag(loweringContext.Place().At(b.at+ids.Ptr(key.Name))))
			}
		}
	}
	return diags
}
