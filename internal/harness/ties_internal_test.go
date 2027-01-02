// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// conflictAt is a report at passedOver saying it chose what the declaration at
// each of chosen says and decided each of members, as reportsOf reads one of a
// source whose reversed sequences are seqs.
func conflictAt(seqs sequences, passedOver string, chosen []string, members ...string) report {
	irDiagnostic := diagnostic(ir.SeverityWarning, "x/conflict", passedOver, "")
	for _, at := range chosen {
		irDiagnostic.Related = append(irDiagnostic.Related, ir.Related{Role: ir.RelatedPrevailing, Provenance: ir.Provenance{Pointer: jsontext.Pointer(at)}})
	}
	for _, member := range members {
		irDiagnostic.Related = append(irDiagnostic.Related, ir.Related{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Source: ir.NoSource, Node: member}})
	}
	return reportsOf([]ir.Diagnostic{irDiagnostic}, nil, seqs)[0]
}

// atSeverity is comparedReport said at sev, as reportsOf reads a report.
func atSeverity(comparedReport report, sev ir.Severity) report {
	comparedReport.rebased.Severity = sev
	return comparedReport
}

// decisionsOf is the decisions facts state, in order.
func decisionsOf(facts []fact) []decision {
	out := make([]decision, len(facts))
	for i, statedFact := range facts {
		out[i] = statedFact.decision
	}
	return out
}

// TestFactsOf_ReadsAFactPerMemberAReportDecided pins what states a fact: a
// report naming one chosen place and the members it decided, one fact for each,
// its member and both places with a reversed sequence's index erased, and what
// the report says beside them. A report naming no chosen place, two, no member,
// or an entry of a role the reading does not know, beside a pair or alone,
// states none and stays a report.
func TestFactsOf_ReadsAFactPerMemberAReportDecided(t *testing.T) {
	t.Parallel()
	seqs := sequences{"/M/allOf": 2}
	plain := conflictAt(seqs, "/A/p", nil)
	twoChosen := conflictAt(seqs, "/A/p", []string{"/B/p", "/C/p"}, "property/M/p")
	noMember := conflictAt(seqs, "/A/p", []string{"/B/p"})
	unknown := conflictAt(seqs, "/A/p", nil)
	unknown.rebased.Related = []ir.Related{{Role: "other", Provenance: ir.Provenance{Pointer: "/B/p"}}}
	beside := conflictAt(seqs, "/A/p", []string{"/B/p"}, "property/M/p")
	beside.rebased.Related = append(beside.rebased.Related, ir.Related{Role: "other", Provenance: ir.Provenance{Pointer: "/C/p"}})
	pair := conflictAt(seqs, "/M/allOf/0/properties/p", []string{"/B/p"}, "property/M/allOf/1/p", "property/N/p")

	facts, rest := factsOf([]report{plain, twoChosen, pair, noMember, unknown, beside}, seqs)

	assert.Empty(t, cmp.Diff([]report{plain, twoChosen, noMember, unknown, beside}, rest, cmp.AllowUnexported(report{})), "unpaired reports (-want +got)")
	passedOver, chosen := placeOf(ir.Provenance{Pointer: "/M/allOf/-/properties/p"}), placeOf(ir.Provenance{Pointer: "/B/p"})
	says := sayingOf(pair.rebased, ir.Provenance{Source: ir.NoSource}, seqs)
	assert.Empty(t, cmp.Diff([]decision{
		{member: "property/M/allOf/-/p", passedOver: passedOver, chosen: chosen, says: says},
		{member: "property/N/p", passedOver: passedOver, chosen: chosen, says: says},
	}, decisionsOf(facts), cmp.AllowUnexported(decision{})), "decisions (-want +got)")
	assert.Equal(t, "/M/allOf/0/properties/p", pointerOf(facts[0].passedOverAt), "the place as written tells one entry from another")
	assert.Equal(t, pair, facts[1].report)
}

// TestSayingOf_ReadsWhatAReportSaysBesideItsPlaces pins what a tie's two
// reports must agree in: the severity, the code and the entry listing the
// member but for its node, a reversed sequence's index erased. The places it
// names are not part of it, nor which member the entry lists.
func TestSayingOf_ReadsWhatAReportSaysBesideItsPlaces(t *testing.T) {
	t.Parallel()
	seqs := sequences{"/M/allOf": 2}
	base := diagnostic(ir.SeverityWarning, "x/conflict", "/A/p", "")
	member := ir.Provenance{Source: ir.NoSource, Node: "property/M/p"}
	want := sayingOf(base, member, seqs)

	moved := diagnostic(ir.SeverityWarning, "x/conflict", "/B/p", "property/N/p")
	moved.Related = []ir.Related{{Role: ir.RelatedPrevailing, Provenance: ir.Provenance{Pointer: "/A/p"}}}
	assert.Equal(t, want, sayingOf(moved, ir.Provenance{Source: ir.NoSource, Node: "property/N/p"}, seqs), "places and the member are not read")
	assert.Equal(t, sayingOf(base, ir.Provenance{Source: ir.NoSource, Pointer: "/M/allOf/0"}, seqs),
		sayingOf(base, ir.Provenance{Source: ir.NoSource, Pointer: "/M/allOf/1"}, seqs), "an index of a reversed sequence is erased")
	for name, change := range map[string]func(*ir.Diagnostic, *ir.Provenance){
		"severity": func(diagnostic *ir.Diagnostic, _ *ir.Provenance) { diagnostic.Severity = ir.SeverityInfo },
		"code":     func(diagnostic *ir.Diagnostic, _ *ir.Provenance) { diagnostic.Code = "x/other" },
		"source":   func(_ *ir.Diagnostic, provenance *ir.Provenance) { provenance.Source = 0 },
		"pointer":  func(_ *ir.Diagnostic, provenance *ir.Provenance) { provenance.Pointer = "/M" },
		"writer":   func(_ *ir.Diagnostic, provenance *ir.Provenance) { provenance.WrittenBy = 1 },
		"position": func(_ *ir.Diagnostic, provenance *ir.Provenance) { provenance.Position = ir.Position{Line: 1} },
		"inferred": func(_ *ir.Diagnostic, provenance *ir.Provenance) { provenance.Inferred = "h" },
	} {
		diagnostic, provenance := base, member
		change(&diagnostic, &provenance)
		assert.NotEqual(t, want, sayingOf(diagnostic, provenance, seqs), name)
	}
}

// TestPlaceOf_ReadsWhatDescribesAPlace pins what a place is, which a mirrored
// report moves from one side to the other: the pointer, the source, the
// writer, whether it has a position, and the heuristics behind what it
// locates. A node is no part of it.
func TestPlaceOf_ReadsWhatDescribesAPlace(t *testing.T) {
	t.Parallel()
	base := ir.Provenance{Pointer: "/A/p"}
	assert.Equal(t, placeOf(base), placeOf(ir.Provenance{Pointer: "/A/p", Node: "property/M/p"}))
	assert.Equal(t, "/A/p", pointerOf(placeOf(base)))
	for name, other := range map[string]ir.Provenance{
		"pointer":  {Pointer: "/B/p"},
		"source":   {Pointer: "/A/p", Source: 1},
		"writer":   {Pointer: "/A/p", WrittenBy: 1},
		"position": {Pointer: "/A/p", Position: ir.Position{Line: 1}},
		"inferred": {Pointer: "/A/p", Inferred: "h"},
	} {
		assert.NotEqual(t, placeOf(base), placeOf(other), name)
	}
}

// TestTiedMembers_SwappedDecisions pins the one thing a tie is: a member one
// order says passed over a place and chose another, and the other order says
// passed over that other and chose the first.
func TestTiedMembers_SwappedDecisions(t *testing.T) {
	t.Parallel()
	seqs := sequences{"/M/allOf": 3, "/X/allOf": 2}
	facts := func(rs ...report) []fact {
		out, rest := factsOf(rs, seqs)
		require.Empty(t, rest)
		return out
	}
	for name, tc := range map[string]struct {
		written, reversed []fact
		want              []string
	}{
		"mirrored": {
			written:  facts(conflictAt(seqs, "/A/p", []string{"/B/p"}, "property/M/p", "property/N/p")),
			reversed: facts(conflictAt(seqs, "/B/p", []string{"/A/p"}, "property/N/p", "property/M/p")),
			want:     []string{"property/M/p", "property/N/p"},
		},
		"the same way round in both orders": {
			written:  facts(conflictAt(seqs, "/A/p", []string{"/B/p"}, "property/M/p")),
			reversed: facts(conflictAt(seqs, "/A/p", []string{"/B/p"}, "property/M/p")),
		},
		"mirrored for another member": {
			written:  facts(conflictAt(seqs, "/A/p", []string{"/B/p"}, "property/M/p")),
			reversed: facts(conflictAt(seqs, "/B/p", []string{"/A/p"}, "property/N/p")),
		},
		"another place chosen": {
			written:  facts(conflictAt(seqs, "/A/p", []string{"/B/p"}, "property/M/p")),
			reversed: facts(conflictAt(seqs, "/B/p", []string{"/C/p"}, "property/M/p")),
		},
		"one order alone": {
			written: facts(conflictAt(seqs, "/A/p", []string{"/B/p"}, "property/M/p")),
		},
		"a member another model brings, named by its first declaration in either order": {
			written:  facts(conflictAt(seqs, "/X/allOf/0/properties/p", []string{"/B/p"}, "property/M/p")),
			reversed: facts(conflictAt(seqs, "/B/p", []string{"/X/allOf/1/properties/p"}, "property/M/p")),
			want:     []string{"property/M/p"},
		},
		"two entries of one allOf, mirrored as written": {
			written:  facts(conflictAt(seqs, "/M/allOf/0/properties/p", []string{"/M/allOf/1/properties/p"}, "property/M/p")),
			reversed: facts(conflictAt(seqs, "/M/allOf/1/properties/p", []string{"/M/allOf/0/properties/p"}, "property/M/p")),
			want:     []string{"property/M/p"},
		},
		"two entries of one allOf, the same one passed over in both orders": {
			written:  facts(conflictAt(seqs, "/M/allOf/0/properties/p", []string{"/M/allOf/2/properties/p"}, "property/M/p")),
			reversed: facts(conflictAt(seqs, "/M/allOf/0/properties/p", []string{"/M/allOf/1/properties/p"}, "property/M/p")),
		},
		"mirrored at another severity": {
			written:  facts(conflictAt(seqs, "/A/p", []string{"/B/p"}, "property/M/p")),
			reversed: facts(atSeverity(conflictAt(seqs, "/B/p", []string{"/A/p"}, "property/M/p"), ir.SeverityInfo)),
		},
		"two entries of one allOf mirrored as written, at another severity": {
			written:  facts(conflictAt(seqs, "/M/allOf/0/properties/p", []string{"/M/allOf/1/properties/p"}, "property/M/p")),
			reversed: facts(atSeverity(conflictAt(seqs, "/M/allOf/1/properties/p", []string{"/M/allOf/0/properties/p"}, "property/M/p"), ir.SeverityInfo)),
		},
	} {
		assert.Equal(t, setOf(tc.want...), tiedMembers(tc.written, tc.reversed), name)
	}
}

// TestUnpairedFacts_PairsAnUntiedMembersFactsByWhatWasPassedOver pins what of
// the facts is a difference: a fact of a member no tie decided that the other
// order does not state, by its member and the place passed over, one to one.
// The place chosen is not compared there, a tied member's facts are none, and a
// report stating two unpaired facts is one report.
func TestUnpairedFacts_PairsAnUntiedMembersFactsByWhatWasPassedOver(t *testing.T) {
	t.Parallel()
	seqs := sequences{}
	lone := conflictAt(seqs, "/A/p", []string{"/B/p"}, "property/M/p", "property/N/p", "property/T/p")
	other := conflictAt(seqs, "/A/p", []string{"/C/p"}, "property/M/p")
	twice := conflictAt(seqs, "/A/q", []string{"/B/q"}, "property/M/q")
	written, _ := factsOf([]report{lone, twice, twice}, seqs)
	reversed, _ := factsOf([]report{other, twice}, seqs)

	left, right := unpairedFacts(written, reversed, setOf("property/T/p"))

	assert.Empty(t, cmp.Diff([]report{lone, twice}, left, cmp.AllowUnexported(report{})),
		"N's fact has no pair, T is tied, M's pairs though it chose another place, and q is said once more (-want +got)")
	assert.Empty(t, right)

	left, right = unpairedFacts(written, written, nil)
	assert.Empty(t, left)
	assert.Empty(t, right)

	info := conflictAt(seqs, "/A/q", []string{"/B/q"}, "property/M/q")
	info.rebased.Severity = ir.SeverityInfo
	restated, _ := factsOf([]report{info}, seqs)
	once, _ := factsOf([]report{twice}, seqs)
	left, right = unpairedFacts(once, restated, nil)
	assert.Empty(t, cmp.Diff([]report{twice}, left, cmp.AllowUnexported(report{})),
		"a report saying the same of a member at another severity is no pair (-want +got)")
	assert.Empty(t, cmp.Diff([]report{info}, right, cmp.AllowUnexported(report{})), "restated reports (-want +got)")
}

// TestUnpairedFacts_ComparesWhatAFactWasChosenBy pins how an untied member's
// chosen place is compared: two facts chosen by one place, or by one node a
// fold minted, pair; two chosen by places that differ do not, whatever types
// their declarations name.
func TestUnpairedFacts_ComparesWhatAFactWasChosenBy(t *testing.T) {
	t.Parallel()
	seqs := sequences{}
	chosenBy := func(chosen, by string) ([]fact, report) {
		conflictReport := conflictAt(seqs, "/B/p", []string{chosen}, "property/W/p")
		facts, _ := factsOf([]report{conflictReport}, seqs)
		facts[0].chosenBy = by
		return facts, conflictReport
	}
	atA, _ := chosenBy("/A/p", "/A/p")
	againAtA, _ := chosenBy("/A/p", "/A/p")
	atC, wrong := chosenBy("/C/p", "/C/p")
	mintedAtA, _ := chosenBy("/A/p", "type/composed/W/p")
	mintedAtC, _ := chosenBy("/C/p", "type/composed/W/p")

	left, right := unpairedFacts(atA, againAtA, nil)
	assert.Empty(t, left, "one place")
	assert.Empty(t, right)
	left, right = unpairedFacts(atA, atC, nil)
	assert.Empty(t, cmp.Diff([]report{atA[0].report}, left, cmp.AllowUnexported(report{})), "another place (-want +got)")
	assert.Empty(t, cmp.Diff([]report{wrong}, right, cmp.AllowUnexported(report{})), "other side reports (-want +got)")
	left, right = unpairedFacts(mintedAtA, mintedAtC, nil)
	assert.Empty(t, left, "one node a fold minted, chosen at two places")
	assert.Empty(t, right)
}

// TestChosenPlaces_ReadsThePlaceChosenOrTheNodeAFoldMinted pins what a fact's
// chosen place is compared by: the place itself, erased, whatever the member
// takes, and the node the member takes where the fold minted it. The facts
// handed in are left as they were.
func TestChosenPlaces_ReadsThePlaceChosenOrTheNodeAFoldMinted(t *testing.T) {
	t.Parallel()
	seqs := sequences{"/W/allOf": 3}
	facts, _ := factsOf([]report{
		conflictAt(seqs, "/B/p", []string{"/A/p"}, "property/W/p"),
		conflictAt(seqs, "/B/p", []string{"/W/allOf/2/properties/p"}, "property/W/p"),
		conflictAt(seqs, "/B/p", []string{"/A/p"}, "property/V/p"),
		conflictAt(seqs, "/B/p", []string{"/A/p"}, "property/M/p"),
		conflictAt(seqs, "/B/p", []string{"/X/p"}, "property/M/p"),
	}, seqs)
	members := map[string]foldedMember{
		"property/W/p": {resolvedType: "type/primitive/string false", overriddenTypes: map[string]string{"/A/p": "type/primitive/string true"}},
		"property/M/p": {resolvedType: "type/composed/M/p false", overriddenTypes: map[string]string{"/A/p": "type/anonymous/A/p false"}},
	}

	got := chosenPlaces(facts, members)

	assert.Equal(t, []string{placeOf(ir.Provenance{Pointer: "/A/p"}), placeOf(ir.Provenance{Pointer: "/W/allOf/-/properties/p"}),
		placeOf(ir.Provenance{Pointer: "/A/p"}), "type/composed/M/p", "type/composed/M/p"},
		[]string{got[0].chosenBy, got[1].chosenBy, got[2].chosenBy, got[3].chosenBy, got[4].chosenBy})
	assert.Empty(t, facts[0].chosenBy)
}

// TestFoldedMembers_ResolvedAndOverriddenTypes pins the reading the
// contradiction check rests on: a member its model declares over declarations
// it overrides, by its erased ID, with its type, its target as named, and each
// overridden one's by pointer; no member a model only inherits or declares
// alone, no node that is no model, and nothing of a document that did not
// compile.
func TestFoldedMembers_ResolvedAndOverriddenTypes(t *testing.T) {
	t.Parallel()
	first, _, perm := bothWays(t, fixtureSwap)

	got := foldedMembers(first, perm.written, nil)

	alphaP, betaP := "/components/schemas/alpha/properties/p", "/components/schemas/beta/properties/p"
	alphaQ, betaQ := "/components/schemas/alpha/properties/q", "/components/schemas/beta/properties/q"
	foldedP := foldedMember{resolvedType: "type/primitive/integer false", target: "type/primitive/integer",
		overriddenTypes: map[string]string{alphaP: "type/primitive/string false", betaP: "type/primitive/integer false"},
	}
	foldedQ := foldedMember{resolvedType: "type/primitive/string false", target: "type/primitive/string",
		overriddenTypes: map[string]string{alphaQ: "type/primitive/string false", betaQ: "type/primitive/string false"},
	}
	assert.Equal(t, map[string]foldedMember{
		"property/composed/components/schemas/AB/allOf/properties/p":  foldedP,
		"property/composed/components/schemas/AB2/allOf/properties/p": foldedP,
		"property/composed/components/schemas/AB/allOf/properties/q":  foldedQ,
		"property/composed/components/schemas/AB2/allOf/properties/q": foldedQ,
	}, got)
	assert.Empty(t, foldedMembers(nil, perm.written, nil))
}

// TestFoldedMembers_ReversedCompile pins that a declaration a member overrides
// is read at its place in the source as written, whichever compile holds it:
// one under a reversed allOf moves to the index it is written at.
func TestFoldedMembers_ReversedCompile(t *testing.T) {
	t.Parallel()
	member := func(id ir.PropertyID, at string, target ir.TypeID) ir.Property {
		return ir.Property{ID: id, WireName: "p", Type: ir.TypeRef{Target: target, Nullable: true},
			Provenance: ir.Provenance{Pointer: jsontext.Pointer(at)}}
	}
	doc := &ir.Document{Types: ir.TypeRegistry{
		"type/A": &ir.Model{ID: "type/A", Properties: []ir.Property{member("property/A/p", "/M/allOf/2/properties/p", "type/primitive/integer")}},
		"type/M": &ir.Model{ID: "type/M", Mixins: []ir.TypeRef{{Target: "type/A"}}, Properties: []ir.Property{member("property/M/p", "/M/p", "type/primitive/string")}},
	}}
	moved := sequences{"/M/allOf": 3}

	got := foldedMembers(doc, moved, moved)

	assert.Equal(t, map[string]foldedMember{"property/M/p": {
		resolvedType: "type/primitive/string true", target: "type/primitive/string",
		overriddenTypes: map[string]string{"/M/allOf/0/properties/p": "type/primitive/integer true"},
	}}, got)
}

// TestContradicted_FindsATiedMemberTakingWhatItsReportsSayWasPassedOver pins
// the contradiction check's one finding and each thing it needs before it
// speaks: a tied member, two declarations its flattening overrides at the
// report's two places, naming different types, the one passed over taken as
// written and the one chosen taken reversed.
func TestContradicted_FindsATiedMemberTakingWhatItsReportsSayWasPassedOver(t *testing.T) {
	t.Parallel()
	const (
		member = "property/composed/components/schemas/AB/allOf/properties/p"
		alpha  = "/components/schemas/alpha/properties/p"
		beta   = "/components/schemas/beta/properties/p"
		q      = "/components/schemas/alpha/properties/q"
	)
	first, second, perm := bothWays(t, fixtureSwap)
	swapped := func(doc *ir.Document, target ir.TypeID) *ir.Document {
		out := *doc
		out.Types = maps.Clone(doc.Types)
		model := *doc.Types[abID].(*ir.Model)
		model.Properties = slices.Clone(model.Properties)
		for i := range model.Properties {
			if model.Properties[i].WireName == "p" {
				model.Properties[i].Type.Target = target
			}
		}
		out.Types[abID] = &model
		return &out
	}
	wrongWritten, wrongReversed := swapped(first, "type/primitive/string"), swapped(second, "type/primitive/integer")
	stated := func(passedOver, chosen, of string) []fact {
		facts, _ := factsOf([]report{conflictAt(perm.written, passedOver, []string{chosen}, of)}, perm.written)
		return facts
	}
	tied := setOf(member)
	for name, tc := range map[string]struct {
		first, second *ir.Document
		stated        []fact
		tied          map[string]bool
		found         bool
	}{
		"the passed-over type in each order":   {first: wrongWritten, second: wrongReversed, stated: stated(alpha, beta, member), tied: tied, found: true},
		"the chosen type in each order":        {first: first, second: second, stated: stated(alpha, beta, member), tied: tied},
		"the passed-over type as written only": {first: wrongWritten, second: second, stated: stated(alpha, beta, member), tied: tied},
		"no tie":                               {first: wrongWritten, second: wrongReversed, stated: stated(alpha, beta, member)},
		"a member no tie decided":              {first: wrongWritten, second: wrongReversed, stated: stated(alpha, beta, member), tied: setOf("property/other")},
		"a place no declaration is at":         {first: wrongWritten, second: wrongReversed, stated: stated("/elsewhere", beta, member), tied: tied},
		"a chosen place no declaration is at": {
			first: wrongWritten, second: wrongReversed, stated: stated(alpha, "/elsewhere", member), tied: tied,
		},
		"two declarations of one type": {
			first: first, second: second, tied: setOf("property/composed/components/schemas/AB/allOf/properties/q"),
			stated: stated(q, "/components/schemas/beta/properties/q", "property/composed/components/schemas/AB/allOf/properties/q"),
		},
		"a document that did not compile": {second: wrongReversed, stated: stated(alpha, beta, member), tied: tied},
	} {
		got := contradicted(foldedMembers(tc.first, perm.written, nil), foldedMembers(tc.second, perm.moved, perm.moved), tc.stated, tc.tied)
		if !tc.found {
			assert.Empty(t, got, name)
			continue
		}
		require.Len(t, got, 1, name)
		assert.Equal(t, member+` takes in each order the type of the declaration its report says lost: "type/primitive/string false" as written, at `+
			alpha+`, and "type/primitive/integer false" reversed, at `+beta, got[0], name)
	}
}

// bothWays compiles src as the oracle does, as re-encoded and reversed, and
// returns both documents and what was reversed.
func bothWays(t *testing.T, src string) (first, second *ir.Document, perm permutation) {
	t.Helper()
	reencoded, why := reencodeMappings([]byte(src))
	require.Empty(t, why)
	reversed, perm, why := reverseSequences([]byte(src))
	require.Empty(t, why)
	first, _, err := compile(context.Background(), "spec.yaml", reencoded, defaultPasses())
	require.NoError(t, err)
	second, _, err = compile(context.Background(), "spec.yaml", reversed, defaultPasses())
	require.NoError(t, err)
	require.NotNil(t, first, "the fixture must compile as written")
	require.NotNil(t, second, "the fixture must compile reversed")
	return first, second, perm
}

// generatedRedeclarations is how many documents
// TestSequenceOrderInvariant_FindsNoDependenceInGeneratedRedeclarations
// writes, and generatedSeed the seed it writes them from.
const (
	generatedRedeclarations = 200
	generatedSeed           = 1996
)

// TestSequenceOrderInvariant_FindsNoDependenceInGeneratedRedeclarations holds
// documents several models redeclare members in (redeclarations) to no order
// dependence: the oracle passes each, the ties their conflicts report
// forgiven, among them a member naming, by the order of its entries, one of
// two nodes written alike only where a tie upstream changed what its
// declarations name (orderDependentEquivalentTypes), since a member names the
// least of them (GitHub #2099). It also holds that most documents draw a
// conflict and that some write a member alike at two nodes, so they reach both
// readings.
func TestSequenceOrderInvariant_FindsNoDependenceInGeneratedRedeclarations(t *testing.T) {
	rng := rand.New(rand.NewPCG(generatedSeed, generatedSeed))
	conflicting, alike := 0, 0
	for i := range generatedRedeclarations {
		doc, twins := redeclarations(rng, i)
		data, err := json.Marshal(doc, json.Deterministic(true))
		require.NoError(t, err)
		_, diags, err := compile(context.Background(), "spec.json", data, defaultPasses())
		require.NoError(t, err)
		if len(diagnosticsAt(diags, "openapi/conflicting-redeclaration")) > 0 {
			conflicting++
		}
		if twins {
			alike++
		}

		got := sequenceOrderInvariant(context.Background(), "spec.json", data, true)

		// A document reading the same reversed has nothing to permute.
		if got == skipped(OracleSequenceOrder, SkipNothingToPermute) {
			continue
		}
		assert.Equal(t, passed(OracleSequenceOrder), got, "document %d: %s\n%s", i, got.Detail, data)
	}
	assert.Greater(t, conflicting, generatedRedeclarations/2, "most documents must draw a conflict between declarations")
	assert.Greater(t, alike, generatedRedeclarations/10, "the documents must write members alike at two nodes")
}

// TestOrderDependentEquivalentTypes_TieCascade holds the oracle's reading of a
// member naming one of two nodes alike by order on the generated document 115,
// where M2 composes M0, whose p a tie settles as Obj written and as Alias0p
// reversed, so M2's p names Obj in one order and C1's copy of it in the other:
// forgiven as the tie's cascade. With M0's p naming Obj in both orders nothing
// upstream explains the choice, which only this reading finds; nor where
// another declaration of M2's p, one no tie decides, names something else
// reversed.
func TestOrderDependentEquivalentTypes_TieCascade(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(generatedSeed, generatedSeed))
	var src map[string]any
	for i := range 116 {
		src, _ = redeclarations(rng, i)
	}
	data, err := json.Marshal(src, json.Deterministic(true))
	require.NoError(t, err)
	const found = "a member names one of two nodes alike by sequence order:\n" +
		`property/composed/components/schemas/M2/allOf/properties/p takes "type/openapi/components/schemas/Obj false" as written ` +
		`and "type/anonymous/components/schemas/C1/properties/p false" reversed, two nodes saying the same, ` +
		"and no tie changed what its declarations name"
	model := func(doc *ir.Document, name string) *ir.Model {
		model, ok := doc.Types[ir.TypeID("type/openapi/components/schemas/"+name)].(*ir.Model)
		require.True(t, ok, name)
		require.Equal(t, "p", model.Properties[0].WireName, name)
		return model
	}
	for name, tc := range map[string]struct {
		plant  func(second *ir.Document)
		detail func(t *testing.T, detail string)
	}{
		"a tie upstream": {plant: func(*ir.Document) {}, detail: func(t *testing.T, detail string) { assert.Empty(t, detail) }},
		"no tie upstream": {
			plant: func(second *ir.Document) {
				model(second, "M0").Properties[0].Type.Target = "type/openapi/components/schemas/Obj"
			},
			detail: func(t *testing.T, detail string) { assert.Equal(t, found, detail, "nothing else is found") },
		},
		"an untied declaration too": {
			plant:  func(second *ir.Document) { model(second, "C1").Properties[0].Type.Target = "type/primitive/string" },
			detail: func(t *testing.T, detail string) { assert.Contains(t, detail, found) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			reencoded, why := reencodeMappings(data)
			require.Empty(t, why)
			reversed, perm, why := reverseSequences(data)
			require.Empty(t, why)
			first, firstDiags, err := compile(context.Background(), "spec.json", reencoded, defaultPasses())
			require.NoError(t, err)
			second, secondDiags, err := compile(context.Background(), "spec.json", reversed, defaultPasses())
			require.NoError(t, err)
			tc.plant(second)

			detail, _, skipReason := diffSequenceInvariants(first, firstDiags, second, secondDiags, perm)

			require.Empty(t, skipReason)
			tc.detail(t, detail)
		})
	}
}

// TestExplainedByTieCascade_DifferingDeclarations pins when a member's
// declarations, written and reversed, show a tie's cascade: one naming
// another type in the other order, or written in one order alone, where a
// member a tie decided or settled is declared, erased; never where none
// differs, and never where one an untied declaration gives differs too.
func TestExplainedByTieCascade_DifferingDeclarations(t *testing.T) {
	t.Parallel()
	seqs := sequences{"/M0/allOf": 2}
	members := setOf("/M0/allOf/-/properties/p")
	tied, untied := "/M0/allOf/1/properties/p", "/C1/properties/p"
	says := func(declarations ...string) foldedMember {
		member := foldedMember{overriddenTypes: map[string]string{}}
		for i := 0; i < len(declarations); i += 2 {
			member.overriddenTypes[declarations[i]] = declarations[i+1]
		}
		return member
	}
	for name, tc := range map[string]struct {
		written, reversed foldedMember
		want              bool
	}{
		"nothing differs":                   {says(tied, "obj", untied, "copy"), says(tied, "obj", untied, "copy"), false},
		"a tied declaration differs":        {says(tied, "obj", untied, "copy"), says(tied, "list", untied, "copy"), true},
		"an untied one differs too":         {says(tied, "obj", untied, "copy"), says(tied, "list", untied, "text"), false},
		"a tied one written in one order":   {says(tied, "obj", untied, "copy"), says(untied, "copy"), true},
		"an untied one written in one only": {says(tied, "obj"), says(tied, "list", untied, "copy"), false},
	} {
		assert.Equal(t, tc.want, explainedByTieCascade(tc.written, tc.reversed, members, seqs), name)
	}
}

// TestContentOf_ReadsMembersAndElementsToItsBound pins what contentOf compares
// of a node: a model's members by wire name, sorted, and a list's elements,
// each read through to maxContentDepth, past which it says "deep", so a
// model naming itself ends; any other node is its ID.
func TestContentOf_ReadsMembersAndElementsToItsBound(t *testing.T) {
	t.Parallel()
	text := ir.TypeRef{Target: "type/primitive/string"}
	doc := &ir.Document{Types: ir.TypeRegistry{
		"type/M": &ir.Model{ID: "type/M", Properties: []ir.Property{
			{WireName: "self", Type: ir.TypeRef{Target: "type/M"}}, {WireName: "x", Type: text},
		}},
		"type/L": &ir.List{ID: "type/L", ElementType: text},
	}}

	got := contentOf(doc, "type/M", 0)

	assert.Equal(t, strings.Repeat("model{self:", maxContentDepth+1)+"deep,x:deep"+
		strings.Repeat("},x:type/primitive/string", maxContentDepth)+"}", got)
	assert.Equal(t, "list<type/primitive/string>", contentOf(doc, "type/L", 0))
	assert.Equal(t, "type/primitive/string", contentOf(doc, "type/primitive/string", 0))
}

// redeclarations writes the i-th generated document, and whether it writes a
// member alike at two nodes: two to five components declaring p, some q and r
// too, each of a random kind (kindOf), some through an alias and some
// requiring a member, and two to eight models composing two to four entries
// each, one in five the entries of an earlier model reversed, so two models
// trade the declarations a tie decides between.
func redeclarations(rng *rand.Rand, i int) (map[string]any, bool) {
	schemas := map[string]any{
		"Obj":  map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "string"}}},
		"List": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	}
	inline := map[string]int{}
	components := make([]string, 2+rng.IntN(4))
	for j := range components {
		properties := map[string]any{}
		for _, member := range []string{"p", "q", "r"}[:1+rng.IntN(3)] {
			kind := kinds[rng.IntN(len(kinds))]
			inline[member+kind]++
			properties[member] = kindOf(kind)
			if rng.Float64() < 0.15 {
				schemas[fmt.Sprintf("Alias%d%s", j, member)] = properties[member]
				properties[member] = refTo(fmt.Sprintf("Alias%d%s", j, member))
				inline[member+kind]--
			}
		}
		component := map[string]any{"type": "object", "properties": properties}
		if rng.Float64() < 0.2 {
			component["required"] = []string{"p"}
		}
		components[j] = fmt.Sprintf("C%d", j)
		schemas[components[j]] = component
	}
	count := 2 + rng.IntN(7)
	models, composed := make([]string, 0, count), make([][]any, 0, count)
	for m := range count {
		entries := make([]any, 2+rng.IntN(3))
		for e := range entries {
			entries[e] = entryOf(rng, schemas, components)
		}
		switch r := rng.Float64(); {
		case len(models) > 0 && r < 0.2:
			entries = slices.Clone(composed[rng.IntN(len(composed))])
			slices.Reverse(entries)
		case len(models) > 0 && r < 0.4:
			entries[rng.IntN(len(entries))] = refTo(models[rng.IntN(len(models))])
		default:
		}
		model := map[string]any{"allOf": entries}
		if rng.Float64() < 0.1 {
			model["properties"] = map[string]any{"r": map[string]any{"type": "string"}}
		}
		if rng.Float64() < 0.15 {
			names := []string{"p", "q", "r"}
			rng.Shuffle(len(names), func(a, b int) { names[a], names[b] = names[b], names[a] })
			model["required"] = names[:2]
		}
		models, composed = append(models, fmt.Sprintf("M%d", m)), append(composed, entries)
		schemas[models[m]] = model
	}
	twins := false
	for _, kind := range []string{"object", "array"} {
		for _, member := range []string{"p", "q", "r"} {
			twins = twins || inline[member+kind] > 1
		}
	}
	return map[string]any{"openapi": "3.0.3", "info": map[string]any{"title": fmt.Sprintf("g%d", i), "version": "1"},
		"paths": map[string]any{}, "components": map[string]any{"schemas": schemas}}, twins
}

// entryOf writes one allOf entry: a component, through a $ref chain or an
// allOf chain it adds to schemas or directly, an inline schema redeclaring p,
// or a nested allOf of two components.
func entryOf(rng *rand.Rand, schemas map[string]any, components []string) map[string]any {
	c := components[rng.IntN(len(components))]
	switch r := rng.Float64(); {
	case r < 0.15:
		schemas["Via"+c] = refTo(c)
		return refTo("Via" + c)
	case r < 0.25:
		schemas["Wrap"+c] = map[string]any{"allOf": []any{refTo(c)}}
		return refTo("Wrap" + c)
	case r < 0.35:
		return map[string]any{"type": "object", "properties": map[string]any{"p": kindOf(kinds[rng.IntN(len(kinds))])}}
	case r < 0.45:
		pair := rng.Perm(len(components)) // two at least
		return map[string]any{"allOf": []any{refTo(components[pair[0]]), refTo(components[pair[1]])}}
	default:
		return refTo(c)
	}
}

// kinds are the kinds a generated declaration takes (kindOf).
var kinds = []string{"string", "integer", "boolean", "shared object", "shared array", "object", "array"}

// kindOf is a schema of kind: a primitive, the one shared node of its kind,
// or an object or an array written where it is declared, so two declarations
// of the kind say the same at two nodes.
func kindOf(kind string) map[string]any {
	switch kind {
	case "shared object":
		return refTo("Obj")
	case "shared array":
		return refTo("List")
	case "object":
		return map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "string"}}}
	case "array":
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
	default:
		return map[string]any{"type": kind}
	}
}

// refTo is a $ref to the component name.
func refTo(name string) map[string]any { return map[string]any{"$ref": "#/components/schemas/" + name} }

// TestUninheritedConflictMembers_MembersOfAnotherTie pins which tied members
// keep their docs compared: one conflicts alone decided and no other tie
// reaches. A member overriding a declaration a tie decided follows that tie
// too, and a document that did not compile removes none.
func TestUninheritedConflictMembers_MembersOfAnotherTie(t *testing.T) {
	t.Parallel()
	candidates := setOf("property/M/p", "property/Q/q")
	for name, tc := range map[string]struct {
		tied map[string]bool
		doc  *ir.Document
		want map[string]bool
	}{
		"nothing else":                    {tied: candidates, doc: settledDoc(), want: candidates},
		"one overrides a tied member":     {tied: setOf("property/AB/p", "property/M/p", "property/Q/q"), doc: settledDoc(), want: setOf("property/Q/q")},
		"a document that did not compile": {tied: setOf("property/AB/p", "property/M/p", "property/Q/q"), want: candidates},
	} {
		assert.Equal(t, tc.want, uninheritedConflictMembers(candidates, tc.tied, tc.doc, nil), name)
	}
	assert.Empty(t, uninheritedConflictMembers(nil, nil, settledDoc(), nil))
	assert.Equal(t, setOf("property/M/p", "property/Q/q"), candidates, "the members handed in are left as they were")
}

// TestDiagnosticKey_ReadsWhatElseADiagnosticConcerns pins that both order
// oracles compare a diagnostic's related entries: two findings alike but for
// a role, a place, a node, a source or a writer there are two keys, and the
// entries' order is part of it.
func TestDiagnosticKey_ReadsWhatElseADiagnosticConcerns(t *testing.T) {
	t.Parallel()
	base := func() ir.Diagnostic {
		irDiagnostic := diagnostic(ir.SeverityWarning, "x/conflict", "/A/p", "")
		irDiagnostic.Related = []ir.Related{
			{Role: ir.RelatedPrevailing, Provenance: ir.Provenance{Pointer: "/B/p"}},
			{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Source: ir.NoSource, Node: "property/M/p"}},
		}
		return irDiagnostic
	}
	same := base()
	assert.Equal(t, diagnosticKey(base()), diagnosticKey(same))
	for name, change := range map[string]func(*ir.Diagnostic){
		"no entries": func(diagnostic *ir.Diagnostic) { diagnostic.Related = nil },
		"role":       func(diagnostic *ir.Diagnostic) { diagnostic.Related[0].Role = ir.RelatedAffectedNode },
		"pointer":    func(diagnostic *ir.Diagnostic) { diagnostic.Related[0].Provenance.Pointer = "/C/p" },
		"node":       func(diagnostic *ir.Diagnostic) { diagnostic.Related[1].Provenance.Node = "property/N/p" },
		"source":     func(diagnostic *ir.Diagnostic) { diagnostic.Related[0].Provenance.Source = 1 },
		"writer":     func(diagnostic *ir.Diagnostic) { diagnostic.Related[0].Provenance.WrittenBy = 1 },
		"positioned": func(diagnostic *ir.Diagnostic) { diagnostic.Related[0].Provenance.Position = ir.Position{Line: 1} },
		"inferred":   func(diagnostic *ir.Diagnostic) { diagnostic.Related[1].Provenance.Inferred = "h" },
		"order": func(diagnostic *ir.Diagnostic) {
			diagnostic.Related[0], diagnostic.Related[1] = diagnostic.Related[1], diagnostic.Related[0]
		},
	} {
		changed := base()
		change(&changed)
		assert.NotEqual(t, diagnosticKey(base()), diagnosticKey(changed), name)
	}
}

// setOf returns the set holding names.
func setOf(names ...string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, name := range names {
		set[name] = true
	}
	return set
}
