// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// referred is what a position reaches through the $refs among its conjuncts
// (referredOf): conjunctList, each schema such a $ref lands on and its inline
// entries, on along every $ref they write; own, the position's own inline
// conjuncts; and cut, whether the walk passed maxAdmissionReads schemas.
type referred struct {
	conjunctList, own []*statement.Schema
	cut               bool
}

// referredOf returns what position reaches through its $refs, each schema once,
// in the order the source writes the $refs, so the bounds of a $ref's target
// bind the position as an allOf entry's do
// (docs/compilers/openapi.md#constraints).
func referredOf(loweringContext lowering.Ctx, position *statement.Schema) referred {
	schemaStatement := loweringContext.Statements().Read(position)
	seen := map[*statement.Statement]bool{schemaStatement: true}
	var work []*statement.Statement
	follow := func(from *statement.Statement) {
		if next, _ := declaredOf(loweringContext, from); next != nil && !seen[next] {
			seen[next] = true
			work = append(work, next)
		}
	}
	conjuncts := func(from *statement.Statement) []*statement.Schema {
		follow(from)
		for ref := range allOfRefEntries(loweringContext, from.Schema) {
			follow(ref)
		}
		return inlineConjuncts(loweringContext, from.Schema)
	}
	out := referred{own: conjuncts(schemaStatement)}
	reads := budget.New(budget.AtMost(maxAdmissionReads))
	for len(work) > 0 && !out.cut {
		next := work[0]
		work = work[1:]
		out.cut = !reads.Spend(1)
		if !out.cut && stated(next.Schema) {
			out.conjunctList = append(out.conjunctList, conjuncts(next)...)
		}
	}
	return out
}

// constraints returns the intersection of the value bounds of the kinds takes
// that r's conjuncts write, folded order-invariantly through
// ir.ConstraintIntersection. What the reading reports or keeps is the target's
// own node's to say.
func (r referred) constraints(loweringContext lowering.Ctx, takes kindSet) ir.ConstraintIntersection {
	var out ir.ConstraintIntersection
	for _, conjunctSchema := range r.conjunctList {
		var scratch ir.Unmodeled
		written, _ := constraintsAt(loweringContext, &scratch, conjunctSchema, conjunctSchema.At.Pointer, boundsFor(conjunctTakes(takes, conjunctSchema)))
		out = out.Intersect(ir.ConstraintIntersectionOf(written))
	}
	return out
}

// textKept keeps verbatim, where it is written, each bound of homes.heldText
// (heldTextKept) that one of r's conjuncts alone writes, reported at pointer. A
// bound several write stays with the $refs kept verbatim, as one several
// entries write keeps each entry whole.
func (r referred) textKept(loweringContext lowering.Ctx, homes boundHomes, pointer jsontext.Pointer) (ir.Unmodeled, annotation.KeptReports) {
	var kept ir.Unmodeled
	var reports annotation.KeptReports
	for _, keyword := range valueConstraintKeywords {
		if !homes.heldText.has(keyword) {
			continue
		}
		conjunctSchema, alone := r.soleConjunct(keyword)
		if !alone {
			continue
		}
		there, _, _ := placedAt(loweringContext, conjunctSchema)
		if ok, keptDiags := keepSchemaKeyword(there, &kept, conjunctSchema, keyword, ir.ReasonUnimplemented, conjunctSchema.At.Pointer); ok {
			reports = append(reports, annotation.ReportsOf(annotation.EntryKey("", keyword), append(keptDiags,
				loweringContext.DiagAt(ir.SeverityInfo, diag.UnhomedConstruct, pointer,
					"%s, written by a schema a $ref of this one reaches,%s; kept verbatim under Unmodeled", keyword, homes.root.boundsNone(keyword)))...)...)
		}
	}
	return kept, reports
}

// soleConjunct returns the one conjunct of r writing keyword, and false where
// none or several do, or where a schema of the position's own conjunction
// writes it too.
func (r referred) soleConjunct(keyword string) (*statement.Schema, bool) {
	if slices.ContainsFunc(r.own, func(own *statement.Schema) bool { return hasKey(own, keyword) }) {
		return nil, false
	}
	var sole *statement.Schema
	for _, conjunctSchema := range r.conjunctList {
		if !hasKey(conjunctSchema, keyword) {
			continue
		}
		if sole != nil {
			return nil, false
		}
		sole = conjunctSchema
	}
	return sole, sole != nil
}

// walkCutReport is the info drawn at pointer where r's walk was cut, worded as
// a refinement's cut read is (outcomeKeeps.reportCutRead).
func (r referred) walkCutReport(loweringContext lowering.Ctx, pointer jsontext.Pointer) []ir.Diagnostic {
	if !r.cut {
		return nil
	}
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
		"the reading of the schemas this schema's $refs reach passed the %d schemas one reading takes in, so the "+
			"bounds of those past it are not held by the node it lowers to", maxAdmissionReads)}
}
