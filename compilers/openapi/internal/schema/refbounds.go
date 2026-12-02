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
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// referred is what a position reaches through the $refs among its conjuncts
// that a flat reading of its own schema and inline entries leaves out
// (referredOf): writers, each schema such a $ref lands on, the inline entries
// of its allOf, and on along every $ref they write; own, the position's schema
// and inline entries; and cut, whether the walk passed maxAdmissionReads
// schemas, past which it read none.
type referred struct {
	writers, own []*statement.Schema
	cut          bool
}

// referredOf returns what position reaches through its $refs (referred), read
// from the source in the order it writes the $refs, each schema once, so the
// bounds of a $ref's target bind the position as an allOf entry's do
// (docs/compilers/openapi.md#constraints). A $ref landing on no schema adds
// nothing.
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
		inline := []*statement.Schema{from.Schema}
		follow(from)
		for _, entry := range from.Entries {
			if entry.Ref != nil {
				follow(loweringContext.Statements().Read(entry.Schema))
			} else if stated(entry.Schema) {
				inline = append(inline, entry.Schema)
			}
		}
		return inline
	}
	out := referred{own: conjuncts(schemaStatement)}
	reads := budget.New(budget.AtMost(maxAdmissionReads))
	for len(work) > 0 && !out.cut {
		next := work[0]
		work = work[1:]
		out.cut = !reads.Spend(1)
		if !out.cut && stated(next.Schema) {
			out.writers = append(out.writers, conjuncts(next)...)
		}
	}
	return out
}

// constraints returns the value bounds of the kinds takes names that r's
// writers write, each read as an allOf entry's are, for the kinds its own
// types take too (writerTakes), and met as theirs meet (merge.Constraints).
// What the reading reports or keeps is the target's own node's to say.
func (r referred) constraints(loweringContext lowering.Ctx, takes kindSet) *ir.Constraints {
	var out *ir.Constraints
	for _, writer := range r.writers {
		var scratch ir.Unmodeled
		written, _ := constraintsAt(loweringContext, &scratch, writer, writer.At.Pointer, boundsFor(writerTakes(takes, writer)))
		out = merge.Constraints(out, written)
	}
	return out
}

// textKept keeps verbatim each bound of homes.heldText, text of another kind
// the node holding the position's bounds keeps (heldTextKept), that one of
// r's writers alone writes and none of the position's own does, under
// openapi:<keyword> with no_ir_home where it is written, reported at pointer,
// the position. A bound several write stays with the $refs kept verbatim, as
// one several entries write keeps each entry whole.
func (r referred) textKept(loweringContext lowering.Ctx, homes boundHomes, pointer jsontext.Pointer) (ir.Unmodeled, annotation.KeptReports) {
	var kept ir.Unmodeled
	var reports annotation.KeptReports
	for _, keyword := range valueConstraintKeywords {
		if !homes.heldText.has(keyword) {
			continue
		}
		writer, alone := r.soleWriter(keyword)
		if !alone {
			continue
		}
		there, _, _ := placedAt(loweringContext, writer)
		if ok, keptDiags := preserveSchemaKeyword(there, &kept, writer, keyword, ir.ReasonNoIRHome, writer.At.Pointer); ok {
			reports = append(reports, annotation.ReportsOf(annotation.EntryKey("", keyword), append(keptDiags,
				loweringContext.DiagAt(ir.SeverityInfo, diag.UnhomedConstruct, pointer,
					"%s, written by a schema a $ref of this one reaches,%s; kept verbatim under Unmodeled", keyword, homes.root.boundsNone(keyword)))...)...)
		}
	}
	return kept, reports
}

// soleWriter returns the one writer of r writing keyword, and false where
// none or several do, or where a schema of the position's own conjunction
// writes it too.
func (r referred) soleWriter(keyword string) (*statement.Schema, bool) {
	if slices.ContainsFunc(r.own, func(own *statement.Schema) bool { return hasKey(own, keyword) }) {
		return nil, false
	}
	var sole *statement.Schema
	for _, writer := range r.writers {
		if !hasKey(writer, keyword) {
			continue
		}
		if sole != nil {
			return nil, false
		}
		sole = writer
	}
	return sole, sole != nil
}

// walkCutReport is the info drawn at pointer, the position, where r's walk
// passed maxAdmissionReads schemas, so the bounds of those past it do not reach
// the node, worded as a refinement's reading cut there is (reportCutRead);
// nothing where it did not.
func (r referred) walkCutReport(loweringContext lowering.Ctx, pointer jsontext.Pointer) []ir.Diagnostic {
	if !r.cut {
		return nil
	}
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
		"the reading of the schemas this schema's $refs reach passed the %d schemas one reading takes in, so the "+
			"bounds of those past it are not held by the node it lowers to", maxAdmissionReads)}
}
