// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// sequenceOrderInvariant compiles a source twice, once as re-encoded and once
// with its allOf and required sequences reversed (reverseSequences), and
// reports what the reversal changed beyond which element of a reversed
// sequence a pointer names (diffSequenceInvariants). It skips as
// orderInvariant does, and a source whose compile reads another file. Of a
// sequence of three it tries one other order, and it compiles at the default
// options alone.
func sequenceOrderInvariant(ctx context.Context, spec string, data []byte, compiled bool) OracleResult {
	reencoded, why := reencodeMappings(data)
	if why != "" {
		return skipped(OracleSequenceOrder, why)
	}
	reversed, perm, why := reverseSequences(data)
	if why != "" {
		return skipped(OracleSequenceOrder, why)
	}
	if bytes.Equal(reversed, reencoded) {
		return skipped(OracleSequenceOrder, SkipNothingToPermute)
	}
	return comparePermuted(ctx, OracleSequenceOrder, spec, reencoded, reversed, compiled,
		func(first *ir.Document, firstDiags []ir.Diagnostic, second *ir.Document, secondDiags []ir.Diagnostic) OracleResult {
			detail, ok, why := diffSequenceInvariants(first, firstDiags, second, secondDiags, perm)
			if why != "" {
				return skipped(OracleSequenceOrder, why)
			}
			return OracleSequenceOrder.resultOf(detail, ok)
		})
}

// diffSequenceInvariants compares what reversing the sequences of perm must
// leave untouched: the diagnostics, the document and the flattened shapes, in
// their sources' coordinates. A tie is a member two reports alike but for their
// places decide between two declarations, the other way round in each order
// (tiedMembers); a report the reversal moves ties nothing (excludeTiedReports).
// Of a node a tie names, or one a tied member's fold mints (rewriter.minted),
// only what a property's fold settles from every declaration alike is compared
// (rewriter.foldedOf, rewriter.metadataOf). It skips as compareForms does, and
// several files.
func diffSequenceInvariants(first *ir.Document, firstDiags []ir.Diagnostic, second *ir.Document, secondDiags []ir.Diagnostic, perm permutation) (string, bool, SkipReason) {
	if first != nil && len(first.Sources) > 1 {
		return "", false, SkipReadsAnotherFile
	}
	stated, a := factsOf(reportsOf(firstDiags, nil, perm.written), perm.written)
	restated, b := factsOf(reportsOf(secondDiags, perm.moved, perm.written), perm.written)
	tied := tiedMembers(stated, restated)
	left, right := difference(a, b)
	exemptions := expandTieClosure(expandTieClosure(tieExemptions{nodes: tied}, first, perm.written), second, perm.moved)
	exemptions = prunedByTie(exemptions, first, second, perm)
	conflicted := conflictOnlyMembers(tied, stated, restated)
	exemptions.conflictOnly = uninheritedConflictMembers(uninheritedConflictMembers(conflicted, exemptions.nodes, first, perm.written), exemptions.nodes, second, perm.moved)
	left, right = excludeTiedReports(left, exemptions, perm.written), excludeTiedReports(right, exemptions, perm.written)
	refused := oneRefusal(first, second)
	var forms []string
	if refused == "" && first != nil {
		var why SkipReason
		left, right, forms, why = compareForms(first, second, perm, exemptions, left, right)
		if why != "" {
			return "", false, why
		}
	}
	written, reversed := foldedMembers(first, perm.written, nil), foldedMembers(second, perm.moved, perm.moved)
	onlyStated, onlyRestated := unpairedFacts(chosenPlaces(stated, written), chosenPlaces(restated, reversed), exemptions.nodes)
	var findings []string
	if unpaired := renderUnpaired(append(left, onlyStated...), append(right, onlyRestated...)); unpaired != "" {
		findings = append(findings, "diagnostics depend on sequence order (-as-written +reversed):\n"+unpaired)
	}
	if refused != "" {
		findings = append(findings, refused)
	}
	findings = append(findings, forms...)
	if wrong := contradicted(written, reversed, stated, tied); len(wrong) > 0 {
		findings = append(findings, "a tie's reports name the declaration the member takes as the one that lost:\n"+strings.Join(wrong, "\n"))
	}
	if alike := orderDependentEquivalentTypes(first, second, written, reversed, tied, exemptions.members, perm.written); len(alike) > 0 {
		findings = append(findings, "a member names one of two nodes alike by sequence order:\n"+strings.Join(alike, "\n"))
	}
	return strings.Join(findings, "\n"), len(findings) == 0, ""
}

// compareForms compares two documents' canonical forms under exemptions
// (canonicalForm), each in its own source's coordinates, line by line, and
// their flattened shapes, and pairs what left and right, the reports only one
// order makes, say of one node by what the forms read (sameNodes). It skips
// where either form nests past its bound or meets a cycle of digests.
func compareForms(first, second *ir.Document, perm permutation, exemptions tieExemptions, left, right []report) ([]report, []report, []string, SkipReason) {
	a, err := canonicalForm(first, perm.written, exemptions)
	if why := formSkipReason(err); why != "" {
		return nil, nil, nil, why
	}
	if err != nil {
		return left, right, []string{"encode as written: " + err.Error()}, ""
	}
	b, err := canonicalForm(second, perm.moved, exemptions)
	if why := formSkipReason(err); why != "" {
		return nil, nil, nil, why
	}
	if err != nil {
		return left, right, []string{"encode permuted: " + err.Error()}, ""
	}
	left, right = sameNodes(left, right, a.identify, b.identify)
	var findings []string
	if !slices.Equal(a.document, b.document) {
		findings = append(findings, "document depends on sequence order (-as-written +reversed):\n"+lineDifference(a.document, b.document))
	}
	if !slices.Equal(a.shape, b.shape) {
		findings = append(findings, "flattened shape depends on sequence order (-as-written +reversed):\n"+lineDifference(a.shape, b.shape))
	}
	return left, right, findings, ""
}

// sameNodes returns left and right without each pair saying one thing of one
// node: a node whose ID the reversal moves only by which element of a reversed
// sequence it names, as a fold mints one at the declaration written later in
// either order, is one where each form tells it alike by what it holds
// (rewriter.identify), as a reference to it is. first and second identify a
// node in the coordinates of the compile its report came from.
func sameNodes(left, right []report, first, second func(string) (string, bool)) ([]report, []report) {
	rightKeys := make([]string, len(right))
	unmatched := map[string]int{}
	for i, comparedReport := range right {
		key := nodeKey(comparedReport, second)
		rightKeys[i] = key
		if key != "" {
			unmatched[key]++
		}
	}
	paired := map[string]int{}
	var keptLeft []report
	for _, comparedReport := range left {
		key := nodeKey(comparedReport, first)
		if key != "" && unmatched[key] > 0 {
			unmatched[key]--
			paired[key]++
			continue
		}
		keptLeft = append(keptLeft, comparedReport)
	}
	keptRight := make([]report, 0, len(right))
	for i, comparedReport := range right {
		if key := rightKeys[i]; key != "" && paired[key] > 0 {
			paired[key]--
			continue
		}
		keptRight = append(keptRight, comparedReport)
	}
	return keptLeft, keptRight
}

// nodeKey is comparedReport's key with the node it is about (memberOf) as
// identify writes it, where it names it or lists it as decided, and no pointer,
// its own or that of the model declaring a member it decided, or empty, pairing
// with nothing, where comparedReport is about no node or identify cannot tell
// the node by what it holds.
func nodeKey(comparedReport report, identify func(string) (string, bool)) string {
	member := memberOf(comparedReport.raw)
	if member == "" {
		return ""
	}
	node, ok := identify(member)
	if !ok {
		return ""
	}
	diagnostic := comparedReport.raw
	diagnostic.Provenance.Pointer = ""
	if diagnostic.Provenance.Node != "" {
		diagnostic.Provenance.Node = node
		return diagnosticKey(diagnostic)
	}
	diagnostic.Related = slices.Clone(diagnostic.Related)
	for i, related := range diagnostic.Related {
		if isDecided(related) {
			diagnostic.Related[i].Provenance.Node, diagnostic.Related[i].Provenance.Pointer = node, ""
		}
	}
	return diagnosticKey(diagnostic)
}

// formSkipReason is the skip reason a canonical form's error names, if any.
func formSkipReason(err error) SkipReason {
	switch {
	case errors.Is(err, errTooDeep):
		return SkipTooDeep
	case errors.Is(err, errCycle):
		return SkipReferenceCycle
	default:
		return ""
	}
}

// report is one diagnostic as the comparison reads it, in the coordinates of
// the source as written: as diagnosticKey renders it, each member it decided
// erased (decidedErased), its pointer, and the node it is about (memberOf);
// rebased, the diagnostic in those coordinates, what else it concerns too; and
// raw, the diagnostic in its own compile's coordinates.
type report struct {
	key, pointer, node string
	rebased, raw       ir.Diagnostic
}

// tieExemptions is what ties decided: the erased node of each member a report
// states a tie decided (tiedMembers), which is not compared wherever it sits,
// the erased pointer of each tied member (expandTieClosure), at or beneath
// which only what its fold mints is left out (rewriter.minted), the models
// holding a member a tie decided, whose reports follow it, and the tied members
// conflicts alone decided (conflictOnlyMembers, uninheritedConflictMembers),
// whose metadata stays compared.
type tieExemptions struct{ nodes, members, holders, conflictOnly []string }

// reportsOf reads diags, each as every member it is about draws it
// (byMember), rebasing each pointer and node from the coordinates of from,
// when given, to those of the source as written, where written lists the
// reversed sequences.
func reportsOf(diags []ir.Diagnostic, from, written sequences) []report {
	out := make([]report, 0, len(diags))
	for _, diagnostic := range diags {
		for _, split := range byMember(diagnostic) {
			out = append(out, reportOf(split, from, written))
		}
	}
	return out
}

// byMember is diagnostic as each member it is about draws it: a member fold's
// report about one declaration, naming no node and no chosen place, is a report
// per member it decided (ir.RelatedAffectedNode), listing that member alone, since
// each model composing the declaration drew it of its own member and the run
// said them once. Any other diagnostic is itself.
func byMember(diagnostic ir.Diagnostic) []ir.Diagnostic {
	others := slices.DeleteFunc(slices.Clone(diagnostic.Related), isDecided)
	if diagnostic.Provenance.Node != "" || slices.ContainsFunc(others, isChosen) || len(diagnostic.Related)-len(others) < 2 {
		return []ir.Diagnostic{diagnostic}
	}
	var out []ir.Diagnostic
	for _, member := range diagnostic.Related {
		if isDecided(member) {
			memberDiagnostic := diagnostic
			memberDiagnostic.Related = append(slices.Clone(others), member)
			out = append(out, memberDiagnostic)
		}
	}
	return out
}

// memberOf is the node diagnostic, a report byMember gave, is about: the one
// its place names (ir.Provenance's Node), or else, where it names no chosen
// place, the member it lists as decided, or none.
func memberOf(diagnostic ir.Diagnostic) string {
	if diagnostic.Provenance.Node != "" || slices.ContainsFunc(diagnostic.Related, isChosen) {
		return diagnostic.Provenance.Node
	}
	if i := slices.IndexFunc(diagnostic.Related, isDecided); i >= 0 {
		return diagnostic.Related[i].Provenance.Node
	}
	return ""
}

// isChosen reports whether related names a place a report chose
// (ir.RelatedPrevailing).
func isChosen(related ir.Related) bool { return related.Role == ir.RelatedPrevailing }

// isDecided reports whether related names a node a report decided
// (ir.RelatedAffectedNode).
func isDecided(related ir.Related) bool { return related.Role == ir.RelatedAffectedNode }

// reportOf is diagnostic as the comparison reads it (report), rebased from the
// coordinates of from, when given, where written lists the reversed sequences.
func reportOf(diagnostic ir.Diagnostic, from, written sequences) report {
	raw := diagnostic
	diagnostic.Provenance.Pointer = jsontext.Pointer(rebase(string(diagnostic.Provenance.Pointer), from))
	diagnostic.Provenance.Node = rebase(diagnostic.Provenance.Node, from)
	diagnostic.Related = slices.Clone(diagnostic.Related)
	for i := range diagnostic.Related {
		provenance := &diagnostic.Related[i].Provenance
		provenance.Pointer, provenance.Node = jsontext.Pointer(rebase(string(provenance.Pointer), from)), rebase(provenance.Node, from)
	}
	return report{key: diagnosticKey(decidedErased(diagnostic, written)), pointer: string(diagnostic.Provenance.Pointer),
		node: rebase(memberOf(raw), from), rebased: diagnostic, raw: raw}
}

// decidedErased is diagnostic with each member it lists as decided
// (ir.RelatedAffectedNode) named with every index of a reversed sequence, written,
// erased. A member a model brings is named by its first declaration, which the
// reversal moves to another entry of that model's allOf (GitHub #1931), so
// only the erased node names it in both orders.
func decidedErased(diagnostic ir.Diagnostic, written sequences) ir.Diagnostic {
	diagnostic.Related = slices.Clone(diagnostic.Related)
	for i, related := range diagnostic.Related {
		if isDecided(related) {
			diagnostic.Related[i].Provenance.Node = erase(related.Provenance.Node, written)
		}
	}
	return diagnostic
}

// excludeTiedReports returns the reports of rs no tie decided: one about a tied
// node (memberOf) or a model holding one, or sitting at or beneath a tied
// member's pointer, says what a tie decided, in the one order it decided it, a
// report the reversal moves among them.
func excludeTiedReports(rs []report, exemptions tieExemptions, written sequences) []report {
	return slices.DeleteFunc(rs, func(comparedReport report) bool {
		node := erase(comparedReport.node, written)
		_, tied := slices.BinarySearch(exemptions.nodes, node)
		_, holds := slices.BinarySearch(exemptions.holders, node)
		at := erase(comparedReport.pointer, written)
		return comparedReport.node != "" && (tied || holds) || atSite(exemptions.members, at)
	})
}

// atSite reports whether erased, an erased pointer, is at or beneath one of
// sites.
func atSite(sites []string, erased string) bool {
	return slices.ContainsFunc(sites, func(site string) bool {
		return erased == site || strings.HasPrefix(erased, site) && strings.HasPrefix(erased[len(site):], "/")
	})
}

// renderUnpaired renders left and right, the reports only one order makes, a
// quoted key per line, '-' as written and '+' reversed, each side sorted, and
// empty when there are none.
func renderUnpaired(left, right []report) string {
	lines := make([]string, 0, len(left)+len(right))
	for _, comparedReport := range left {
		lines = append(lines, "-"+strconv.Quote(comparedReport.key))
	}
	reversed := make([]string, 0, len(right))
	for _, comparedReport := range right {
		reversed = append(reversed, "+"+strconv.Quote(comparedReport.key))
	}
	slices.Sort(reversed)
	return strings.Join(append(lines, reversed...), "\n")
}

// expandTieClosure returns exemptions with every member doc settles from
// a tied one: one declared at a tied member's pointer or minted beneath it,
// and a model's own member whose flattening overrides a tied declaration
// (ir.FlatProperty.Overridden), which reads what that tie decided, to a
// fixpoint (expandTieClosureStep). Each tied member's pointer joins
// exemptions.members. IDs are erased in seqs, doc's coordinates; a nil doc, as
// a refused compile leaves, adds none.
func expandTieClosure(exemptions tieExemptions, doc *ir.Document, seqs sequences) tieExemptions {
	if len(exemptions.nodes)+len(exemptions.members) == 0 || doc == nil {
		return exemptions
	}
	tied := map[string]bool{}
	for _, n := range exemptions.nodes {
		tied[n] = true
	}
	models := slices.Sorted(maps.Keys(doc.Types))
	sites, holders := map[string]bool{}, map[string]bool{}
	for range len(models) + 1 {
		if !expandTieClosureStep(doc, models, seqs, exemptions, tied, sites, holders) {
			break
		}
	}
	if len(tied) == 0 {
		return exemptions
	}
	exemptions.nodes = slices.Sorted(maps.Keys(tied))
	exemptions.members = slices.Compact(slices.Sorted(slices.Values(slices.Concat(exemptions.members, slices.Collect(maps.Keys(sites))))))
	exemptions.holders = slices.Compact(slices.Sorted(slices.Values(slices.Concat(exemptions.holders, slices.Collect(maps.Keys(holders))))))
	return exemptions
}

// expandTieClosureStep adds to tied each own member of models declared at a tied
// member's pointer (exemptions.members) or overriding a tied declaration, and
// each union whose inferred discriminator reads a tied member (inferenceTied),
// records each tied member's pointer in sites and its model in holders, and
// reports whether the closure grew. A member declared beneath a tied member's
// pointer is written there in either order, so it is not tied unless the tied
// member's fold minted it (minted).
func expandTieClosureStep(doc *ir.Document, models []ir.TypeID, seqs sequences, exemptions tieExemptions, tied, sites, holders map[string]bool) bool {
	grew := false
	members := slices.Concat(exemptions.members, slices.Collect(maps.Keys(sites)))
	isTied := func(propertyDecl ir.PropertyDecl) bool {
		at := erase(string(propertyDecl.Property.Provenance.Pointer), seqs)
		_, atMember := slices.BinarySearch(exemptions.members, at)
		return tied[erase(string(propertyDecl.Property.ID), seqs)] || atMember ||
			minted(members, string(propertyDecl.Property.ID), at)
	}
	for _, id := range models {
		if union, isUnion := doc.Types[id].(*ir.Union); isUnion && !tied[erase(string(id), seqs)] && inferenceTied(doc, union, isTied) {
			tied[erase(string(id), seqs)], grew = true, true
		}
		if _, isModel := doc.Types[id].(*ir.Model); !isModel {
			continue
		}
		for _, flatProperty := range ir.FlattenedProperties(doc.Types, id).Properties {
			own := erase(string(flatProperty.Property.ID), seqs)
			if flatProperty.Owner == id && !tied[own] && (isTied(flatProperty.PropertyDecl) || slices.ContainsFunc(flatProperty.Overridden, isTied)) {
				tied[own], grew = true, true
			}
			if at := erase(string(flatProperty.Property.Provenance.Pointer), seqs); flatProperty.Owner == id && tied[own] {
				grew = grew || !sites[at]
				sites[at] = true
				holders[erase(string(id), seqs)] = true
			}
		}
	}
	return grew
}

// inferenceTied reports whether union's discriminator was inferred from a
// member a tie decided: the inference reads each variant's member the
// discriminator names, so what it finds follows the tie.
func inferenceTied(doc *ir.Document, union *ir.Union, isTied func(ir.PropertyDecl) bool) bool {
	discriminator := union.Discriminator
	if discriminator == nil || !discriminator.IsInferred {
		return false
	}
	for _, variant := range union.Variants {
		for _, flatProperty := range ir.FlattenedProperties(doc.Types, variant.Type.Target).Properties {
			if flatProperty.Property.WireName == discriminator.PropertyName && isTied(flatProperty.PropertyDecl) {
				return true
			}
		}
	}
	return false
}

// prunedByTie returns exemptions with each anonymous type node present in only
// one of first and second that is reachable from a tied property in the
// document holding it: when a tie trades which declaration is chosen, seeded
// pruning removes the passed-over declaration's unreferenced anonymous node
// and its unreachable descendants, so those nodes exist only in the order
// where that declaration was chosen. Nodes present at the same rebased ID in
// both documents, and any node not reachable from a tied property, stay
// compared.
func prunedByTie(exemptions tieExemptions, first, second *ir.Document, perm permutation) tieExemptions {
	if first == nil || second == nil || len(exemptions.nodes) == 0 {
		return exemptions
	}
	firstIDs := rebasedTypeIDs(first, nil)
	secondIDs := rebasedTypeIDs(second, perm.moved)
	extra := appendPruned(nil, first, nil, perm.written, secondIDs, exemptions.nodes)
	extra = appendPruned(extra, second, perm.moved, perm.moved, firstIDs, exemptions.nodes)
	if len(extra) == 0 {
		return exemptions
	}
	exemptions.nodes = slices.Compact(slices.Sorted(slices.Values(slices.Concat(exemptions.nodes, extra))))
	return exemptions
}

// rebasedTypeIDs returns the set of doc's type IDs rebased from from into the
// source-as-written coordinates.
func rebasedTypeIDs(doc *ir.Document, from sequences) map[string]bool {
	out := make(map[string]bool, len(doc.Types))
	for id := range doc.Types {
		out[rebase(string(id), from)] = true
	}
	return out
}

// appendPruned appends the erased ID of each anonymous type in doc absent from
// other (by rebased ID) that is reachable through anonymous nodes from a tied
// property (one whose erased ID is in tiedNodes).
func appendPruned(dst []string, doc *ir.Document, rebaseFrom, eraseSeqs sequences, other map[string]bool, tiedNodes []string) []string {
	seen := map[ir.TypeID]bool{}
	var stack []ir.TypeID
	push := func(id ir.TypeID) {
		if !seen[id] {
			seen[id] = true
			stack = append(stack, id)
		}
	}
	for _, td := range doc.Types {
		model, ok := td.(*ir.Model)
		if !ok {
			continue
		}
		for i := range model.Properties {
			prop := &model.Properties[i]
			if _, isTied := slices.BinarySearch(tiedNodes, erase(string(prop.ID), eraseSeqs)); isTied {
				push(prop.Type.Target)
			}
		}
	}
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		td, ok := doc.Types[id]
		if !ok || !td.Common().Anonymous {
			continue
		}
		if !other[rebase(string(id), rebaseFrom)] {
			dst = append(dst, erase(string(id), eraseSeqs))
		}
		for next := range ir.TypeEdges(td) {
			push(next)
		}
	}
	return dst
}

// difference returns the reports of a that b does not hold and those of b that
// a does not, as multisets of their keys, each sorted by key. A key holds no
// message, which alone says what a fold report's declarations disagree over, so
// two reports of one place, chosen place and member, one over a type and one
// over a bound, are one here (GitHub #2340).
func difference(a, b []report) (onlyA, onlyB []report) {
	return without(a, b), without(b, a)
}

// without returns the reports of a left once each report of b takes one of a
// of the same key, sorted by key.
func without(a, b []report) []report {
	taken := make(map[string]int, len(b))
	for _, comparedReport := range b {
		taken[comparedReport.key]++
	}
	var out []report
	for _, comparedReport := range a {
		if taken[comparedReport.key] > 0 {
			taken[comparedReport.key]--
			continue
		}
		out = append(out, comparedReport)
	}
	slices.SortFunc(out, func(leftReport, rightReport report) int { return strings.Compare(leftReport.key, rightReport.key) })
	return out
}
