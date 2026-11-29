// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"fmt"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// ReportOnce returns diags, a run's findings after pruning, with each member
// fold report, one listing a member it decided (ir.RelatedDecided), held to
// types, the pruned registry, and said once. A decided entry naming a member
// no model holds goes, and so does a report left deciding none, unless an
// error: pruning changes no verdict. Reports alike but for what they decided
// are one, said where the first is, saying how many models it holds at and
// listing every member by ascending ID, so no order the models settled in
// shows. Every other report stays, in order. It reuses diags' array.
func ReportOnce(diags []ir.Diagnostic, types ir.TypeRegistry) []ir.Diagnostic {
	held := heldMembers(types)
	said := map[ir.DiagnosticKey]*foldReport{}
	out := diags[:0]
	for _, diagnostic := range diags {
		if !slices.ContainsFunc(diagnostic.Related, isDecided) {
			out = append(out, diagnostic)
			continue
		}
		members := slices.DeleteFunc(decided(diagnostic), func(related ir.Related) bool { return !held[related.Provenance.Node] })
		if len(members) == 0 && diagnostic.Severity != ir.SeverityError {
			continue
		}
		bare := undecided(diagnostic)
		if report, seen := said[bare.Key()]; seen {
			report.decided = append(report.decided, members...)
			continue
		}
		said[bare.Key()] = &foldReport{at: len(out), decided: members}
		out = append(out, bare)
	}
	for _, report := range said {
		out[report.at] = report.saidOnce(out[report.at])
	}
	return out
}

// foldReport is one report of the member fold as every model drawing it says
// it: where it stands in the reports kept, and each member it decided.
type foldReport struct {
	at      int
	decided []ir.Related
}

// saidOnce is bare, a report deciding none, listing each member report
// decided once, sorted by ID, and saying how many models it holds at where
// that is more than one.
func (report *foldReport) saidOnce(bare ir.Diagnostic) ir.Diagnostic {
	slices.SortFunc(report.decided, func(a, b ir.Related) int { return strings.Compare(a.Provenance.Node, b.Provenance.Node) })
	report.decided = slices.CompactFunc(report.decided, func(a, b ir.Related) bool { return a.Provenance.Node == b.Provenance.Node })
	if models := len(report.decided); models > 1 {
		bare.Message += fmt.Sprintf("; the same holds at each of %d models composing %s", models, composedPronoun(bare))
	}
	bare.Related = append(bare.Related, report.decided...)
	return bare
}

// composedPronoun names what the models drawing bare compose that it is
// about: both declarations of a pair (ir.RelatedKept), the several a
// disjoint-visibility report names or a budget report leaves unjudged, or the
// one any other report is about.
func composedPronoun(bare ir.Diagnostic) string {
	switch {
	case slices.ContainsFunc(bare.Related, func(related ir.Related) bool { return related.Role == ir.RelatedKept }):
		return "both"
	case bare.Code == diag.DisjointVisibility || bare.Code == diag.BudgetExceeded:
		return "them"
	default:
		return "it"
	}
}

// heldMembers is the set of the members the models of types declare, by ID.
func heldMembers(types ir.TypeRegistry) map[string]bool {
	held := map[string]bool{}
	for _, td := range types {
		if model, isModel := td.(*ir.Model); isModel && model != nil {
			for _, property := range model.Properties {
				held[string(property.ID)] = true
			}
		}
	}
	return held
}

// undecided is diagnostic listing no member it decided: what every model
// drawing it says alike.
func undecided(diagnostic ir.Diagnostic) ir.Diagnostic {
	diagnostic.Related = slices.DeleteFunc(slices.Clone(diagnostic.Related), isDecided)
	return diagnostic
}

// decided is the entries of diagnostic listing a member it decided.
func decided(diagnostic ir.Diagnostic) []ir.Related {
	return slices.DeleteFunc(slices.Clone(diagnostic.Related), func(related ir.Related) bool { return !isDecided(related) })
}

// isDecided reports whether related lists a node its finding decided.
func isDecided(related ir.Related) bool { return related.Role == ir.RelatedDecided }
