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

// maxNamedModels bounds the model places named in a single ReportOnce message
// so a conflict inherited by many models stays readable; every decided member
// remains listed in diagnostic.Related.
const maxNamedModels = 3

// ReportOnce returns diags, a run's findings after pruning, with each member
// fold report, one listing a member it decided (ir.RelatedAffectedNode), held to
// types, the pruned registry, and said once. A decided entry naming a member
// no model holds goes, and so does a report left deciding none, unless an
// error. Reports alike but for what they decided are one, where the first is,
// naming up to maxNamedModels models holding the field and listing every member
// by ascending ID, so no order the models settled in shows. It reuses diags'
// array.
func ReportOnce(diags []ir.Diagnostic, types ir.TypeRegistry, sources []ir.SourceInfo) []ir.Diagnostic {
	var held map[string]string
	said := map[ir.DiagnosticKey]*foldReport{}
	out := diags[:0]
	for _, diagnostic := range diags {
		if !slices.ContainsFunc(diagnostic.Related, isDecided) {
			out = append(out, diagnostic)
			continue
		}
		if held == nil {
			held = heldMembers(types)
		}
		members := slices.DeleteFunc(decided(diagnostic), func(related ir.Related) bool {
			_, isHeld := held[related.Provenance.Node]
			return !isHeld
		})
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
		out[report.at] = report.withMembersListed(out[report.at], held, sources)
	}
	return out
}

// foldReport is one report of the member fold as every model drawing it says
// it: where it sits in the reports kept, and each member it decided.
type foldReport struct {
	decided []ir.Related
	at      int
}

// withMembersListed is bare, a report deciding none, listing each member report
// decided once, sorted by ID, and naming the field as "field %q of" each model
// holding one. A fold report opens with the field, which the models follow;
// one that does not, as an error keeping a declaration verbatim, follows them.
func (report *foldReport) withMembersListed(bare ir.Diagnostic, held map[string]string, sources []ir.SourceInfo) ir.Diagnostic {
	slices.SortFunc(report.decided, func(a, b ir.Related) int { return strings.Compare(a.Provenance.Node, b.Provenance.Node) })
	report.decided = slices.CompactFunc(report.decided, func(a, b ir.Related) bool { return a.Provenance.Node == b.Provenance.Node })
	if len(report.decided) > 0 {
		subject := fmt.Sprintf("field %q", held[report.decided[0].Provenance.Node])
		rest, opens := strings.CutPrefix(bare.Message, subject)
		if !opens {
			rest = ": " + bare.Message
		}
		bare.Message = subject + " of " + modelsNamed(report.decided, bare.Provenance.Source, sources) + rest
	}
	bare.Related = append(bare.Related, report.decided...)
	return bare
}

// modelsNamed names the model each of resolved says declares its member, by
// its place, as a report written in the document in names it. Each is named
// once, in written order, capped at maxNamedModels with an "and N more" tail
// so no order the models settled in shows and wide hierarchies stay legible.
func modelsNamed(resolved []ir.Related, in int, sources []ir.SourceInfo) string {
	places := make([]ir.Provenance, len(resolved))
	for i, related := range resolved {
		places[i] = ir.Provenance{Source: related.Provenance.Source, Pointer: related.Provenance.Pointer}
	}
	slices.SortFunc(places, compareSourceOrder)
	places = slices.Compact(places)
	shown := min(len(places), maxNamedModels)
	names := make([]string, shown)
	for i := range shown {
		names[i] = placeName(sources, places[i], in)
	}
	if extra := len(places) - shown; extra > 0 {
		return fmt.Sprintf("%s and %d more", strings.Join(names, ", "), extra)
	}
	return diag.Series(names)
}

// heldMembers is the wire name of each member the models of types declare,
// by ID.
func heldMembers(types ir.TypeRegistry) map[string]string {
	held := map[string]string{}
	for _, typeDef := range types {
		if model, isModel := typeDef.(*ir.Model); isModel && model != nil {
			for _, property := range model.Properties {
				held[string(property.ID)] = property.WireName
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
func isDecided(related ir.Related) bool { return related.Role == ir.RelatedAffectedNode }
