// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"maps"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// chainReports is what the steps of a cycle's fold note (settleAcross), each
// note with the declarations of the chain it is about, and which declarations
// the chain lost something of. A later step can beat what an earlier one kept,
// so a note is said against the last fold instead (sayAgainst).
type chainReports struct {
	notes []chainNote
	// standing holds the indices, into the chain's declarations in the order
	// written, of those whose say the chain so far carries, and lost marks each
	// a step lost something of.
	standing []int
	lost     []bool
}

// chainNote is a note a step made, and the indices of the declarations it is
// about: the one the step folded in, or each the chain so far stood for.
type chainNote struct {
	note
	about []int
}

// newChainReports returns the reports of a chain over n declarations, the
// first of which it stands for before its first step.
func newChainReports(n int) chainReports {
	return chainReports{standing: []int{0}, lost: make([]bool, n)}
}

// record takes what stepFolding, the fold of what the chain stood for and of
// the declaration at next, notes, and which of them it lost something of: the
// chain then stands for those it lost nothing of.
func (reports *chainReports) record(stepFolding *folding, next int) {
	sides := [2][]int{reports.standing, {next}}
	var standing []int
	for i, about := range sides {
		for _, noteValue := range stepFolding.notes[i] {
			reports.notes = append(reports.notes, chainNote{note: noteValue, about: about})
		}
		if !stepFolding.lost[i] {
			standing = append(standing, about...)
			continue
		}
		for _, j := range about {
			reports.lost[j] = true
		}
	}
	reports.standing = standing
}

// sayAgainst says what the chain noted: each declaration of written it lost
// something of as a fold of that declaration and folded, what the last step
// folded to placed by written[winner] (finalAsKept), reports it
// (reportedAgainst), there and naming what the field keeps. A note stands as
// its step made it where it is about a declaration the chain lost nothing of,
// or one whose loss that fold does not report, its say meeting the field's.
func (reports *chainReports) sayAgainst(step Merger, folded declaration, written []declaration, winner int, field jsontext.Pointer) []ir.Diagnostic {
	against := make([][]note, len(written))
	if slices.Contains(reports.lost, true) {
		final := finalAsKept(step, folded, written, winner)
		for j, lost := range reports.lost {
			if lost {
				against[j] = reportedAgainst(step, written[j], final, field)
			}
		}
	}
	replaced := func(about []int) bool {
		return !slices.ContainsFunc(about, func(j int) bool { return len(against[j]) == 0 })
	}
	said := make([]bool, len(written))
	var diags []ir.Diagnostic
	for _, chainNoteValue := range reports.notes {
		if !replaced(chainNoteValue.about) {
			diags = appendNoteDiagnostics(diags, chainNoteValue.note)
			continue
		}
		for _, j := range chainNoteValue.about {
			if !said[j] {
				said[j] = true
				diags = appendNoteDiagnostics(diags, against[j]...)
			}
		}
	}
	return diags
}

// reportedAgainst is what a fold of declarationValue and final notes at
// declarationValue: its loss said as a flat fold says it, against what the
// field keeps. The fold registers nothing: it reads the nodes the steps staged
// through a copy of them, which alone holds what it mints
// (stagedMints.copied), and records no value sites.
func reportedAgainst(step Merger, declarationValue, final declaration, field jsontext.Pointer) []note {
	reporting := step
	reporting.staged = step.staged.copied()
	reporting.Walk = reporting.staged
	reporting.valueSites = nil
	pair := []declaration{declarationValue, final}
	folding, _ := reporting.folded(pair, field, assembledFrom(pair))
	return folding.notes[0]
}

// finalAsKept is final, the declaration the chain's last step folded to
// (foldedSoFar), placed for a report about what the field keeps as a flat fold
// places it (keptDeclaration): its type where the first declaration written
// naming the type written[winner], the declaration whose type the chain kept,
// names writes it, and each bound where the first written giving its value
// writes that. A report against it then names those (fieldPlace). Where it is
// written stays as it was, so a judgment of its type reads it alike.
func finalAsKept(step Merger, final declaration, written []declaration, winner int) declaration {
	final.valueAt = maps.Clone(final.valueAt)
	typed := slices.IndexFunc(written, func(declarationValue declaration) bool {
		return declarationValue.property.Type.Target == written[winner].property.Type.Target
	})
	final.valueAt[jointField] = fieldPlace(&step, written[typed], jointField)
	judge := typeJudge{registry: step.registry()}
	kept := allBounds(judge, &final.property)
	bounds := make([]*ir.Constraints, len(written))
	for i := range written {
		bounds[i] = allBounds(judge, &written[i].property)
	}
	for keyword := range ir.ConstraintKeywords() {
		giving := slices.IndexFunc(bounds, func(constraints *ir.Constraints) bool {
			return ir.SameKeywordValue(constraints, kept, keyword)
		})
		if !kept.SetsKeyword(keyword) || giving < 0 {
			continue
		}
		name, _, _ := keywordValue(kept, keyword)
		final.valueAt[name] = fieldPlace(&step, written[giving], name)
	}
	return final
}

// copied returns a copy of staged, which reads every node the steps staged
// and holds what it mints itself, so a fold whose nodes no step keeps, as a
// report's (reportedAgainst), leaves staged as it was.
func (staged *stagedMints) copied() *stagedMints {
	return &stagedMints{
		FieldDeclarationContext: staged.FieldDeclarationContext, nodes: maps.Clone(staged.nodes), registered: staged.registered,
		heldAsPart: maps.Clone(staged.heldAsPart), registeredAt: maps.Clone(staged.registeredAt), parts: maps.Clone(staged.parts),
	}
}
