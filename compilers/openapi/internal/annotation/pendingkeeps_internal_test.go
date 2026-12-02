// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ynode"
	"github.com/dexpace/morphic/ir"
)

// fixturePositionPointer is the schema whose node each pending keeps here settles.
const fixturePositionPointer jsontext.Pointer = "/components/schemas/Pet"

// fixturePlace is the provenance of what is written at pointer.
func fixturePlace(pointer jsontext.Pointer) ir.Provenance {
	return ir.Provenance{Pointer: pointer}
}

// fixturePositionSite is the site of the conjunct writing the schema at the
// position.
func fixturePositionSite() ConjunctSite {
	return ConjunctSite{Pointer: fixturePositionPointer, Role: WritesAtPosition, Order: BesideAllOf}
}

// fixtureEntrySite is the site of the conjunct writing the allOf entry at path
// below the position, related to it as role says, order its index as flattened.
func fixtureEntrySite(path string, role ConjunctRole, order int) ConjunctSite {
	return ConjunctSite{
		Pointer: fixturePositionPointer + jsontext.Pointer("/"+path), EntryKey: "openapi:" + path, Role: role, Order: ConjunctIndex(order),
	}
}

// fixtureWrapperSite is a wrapper at allOf/0 the position lowers from.
func fixtureWrapperSite() ConjunctSite { return fixtureEntrySite("allOf/0", WritesLoweredFrom, 0) }

// fixtureNestedPrincipalSite is the principal flattened out of the wrapper's
// allOf, which the position lowers from too.
func fixtureNestedPrincipalSite() ConjunctSite {
	return fixtureEntrySite("allOf/0/allOf/0", WritesLoweredFrom, 1)
}

// fixtureKeywordPointer is where site writes keyword.
func fixtureKeywordPointer(site ConjunctSite, keyword string) jsontext.Pointer {
	return site.Pointer + "/" + jsontext.Pointer(keyword)
}

// fixturePendingKeep is site keeping value, as JSON, of keyword under the keyword's
// own key, located at the keyword and reported by fixturePendingKeepReport.
func fixturePendingKeep(site ConjunctSite, keyword, value string) PendingKeep {
	return PendingKeep{
		Key: "openapi:" + keyword, Keyword: keyword, Value: jsontext.Value(value), Reason: ir.ReasonDegradedLowering,
		Report:     []ir.Diagnostic{fixturePendingKeepReport(site, keyword)},
		Provenance: fixturePlace(fixtureKeywordPointer(site, keyword)), WrittenBy: site,
	}
}

// fixtureRead is fixturePendingKeep read into the node rather than kept.
func fixtureRead(site ConjunctSite, keyword, value string) PendingKeep {
	pendingKeep := fixturePendingKeep(site, keyword, value)
	pendingKeep.Source = ConsumedIntoNode{}
	return pendingKeep
}

// fixturePendingKeepReport is the report the chosen part of keyword at site
// draws.
func fixturePendingKeepReport(site ConjunctSite, keyword string) ir.Diagnostic {
	return diag.Newf(ir.SeverityInfo, diag.DegradedConstruct, fixturePlace(fixtureKeywordPointer(site, keyword)), "%s kept", keyword)
}

// fixtureJSON is text as JSON, nil for "", which no JSON holds.
func fixtureJSON(text string) jsontext.Value {
	if text == "" {
		return nil
	}
	return jsontext.Value(text)
}

// fixtureEntry records the entry site writes, whole as JSON, "" where no JSON
// holds it, drawing fixtureWholeReport and fixtureApartReport.
func fixtureEntry(site ConjunctSite, whole string) KeptAllOfEntry {
	return KeptAllOfEntry{
		Site: site, Whole: fixtureJSON(whole), Provenance: fixturePlace(site.Pointer),
		ReportWhole: func(held []string, reason ir.UnmodeledReason) []ir.Diagnostic {
			return []ir.Diagnostic{fixtureWholeReport(site, held, reason)}
		},
		ReportApart: func(apart []string) []ir.Diagnostic {
			return []ir.Diagnostic{fixtureApartReport(site, apart)}
		},
	}
}

// fixtureWholeReport is the report of site's entry kept whole as reason,
// naming held.
func fixtureWholeReport(site ConjunctSite, held []string, reason ir.UnmodeledReason) ir.Diagnostic {
	return diag.Newf(ir.SeverityInfo, diag.DegradedConstruct, fixturePlace(site.Pointer), "kept whole as %s, naming %q", reason, held)
}

// fixtureApartReport is the report of what site's entry keeps apart, naming
// apart.
func fixtureApartReport(site ConjunctSite, apart []string) ir.Diagnostic {
	return diag.Newf(ir.SeverityInfo, diag.DegradedConstruct, fixturePlace(site.Pointer), "kept apart, naming %q", apart)
}

// fixtureKeeping keeps each keyword it is handed under the keyword's own key
// at the position, as values writes it, nothing where values writes none, and
// reports them in one fixtureKeepingReport.
func fixtureKeeping(values map[string]string) *KeptKeywordKeeping {
	return &KeptKeywordKeeping{Keep: func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
		for _, key := range keys {
			KeepInto(unmodeled, "openapi:"+key, fixtureJSON(values[key]), ir.ReasonOutOfScope, fixturePlace(fixturePositionPointer))
		}
		return []ir.Diagnostic{fixtureKeepingReport(keys)}
	}}
}

// fixtureKeepingReport is the one report of a fixtureKeeping handed keys.
func fixtureKeepingReport(keys []string) ir.Diagnostic {
	return diag.Newf(ir.SeverityInfo, diag.UnknownSchemaKeyword, fixturePlace(fixturePositionPointer), "kept together: %q", keys)
}

// fixtureKeptByKeeping is what a fixtureKeeping writes of value.
func fixtureKeptByKeeping(value string) ir.UnmodeledEntry {
	return ir.UnmodeledEntry{Reason: ir.ReasonOutOfScope, Value: jsontext.Value(value), Provenance: fixturePlace(fixturePositionPointer)}
}

// fixtureKeptPlain is pending keep kept under its own key, as pending.
func fixtureKeptPlain(pendingKeep PendingKeep) ir.UnmodeledEntry {
	return ir.UnmodeledEntry{Reason: pendingKeep.Reason, Value: pendingKeep.Value, Provenance: pendingKeep.Provenance}
}

// fixtureKeptAt is value, as JSON, kept under entry's key as reason, located at
// the entry.
func fixtureKeptAt(entry KeptAllOfEntry, value string, reason ir.UnmodeledReason) ir.UnmodeledEntry {
	return ir.UnmodeledEntry{Reason: reason, Value: jsontext.Value(value), Provenance: entry.Provenance}
}

// fixtureKeptWhole is entry kept whole under its key as reason.
func fixtureKeptWhole(entry KeptAllOfEntry, reason ir.UnmodeledReason) ir.UnmodeledEntry {
	return fixtureKeptAt(entry, string(entry.Whole), reason)
}

// fixtureReportedAtPosition is reports drawn at the position, as the node draws
// the report of a value only order tells its conjuncts of apart.
func fixtureReportedAtPosition(reports ...ir.Diagnostic) []ir.Diagnostic {
	out := slices.Clone(reports)
	for i := range out {
		out[i].Provenance = fixturePlace(fixturePositionPointer)
	}
	return out
}

// fixturePendingKeeps is a pending keeps recording entries, then pending keeps, in the order given.
func fixturePendingKeeps(entries []KeptAllOfEntry, pendingKeeps ...PendingKeep) *PendingKeeps {
	var keepSettlement PendingKeeps
	for _, entry := range entries {
		keepSettlement.AddEntry(entry)
	}
	for _, pendingKeep := range pendingKeeps {
		keepSettlement.Add(pendingKeep)
	}
	return &keepSettlement
}

// fixtureReversed is values in reverse, a copy.
func fixtureReversed[T any](values []T) []T {
	out := slices.Clone(values)
	slices.Reverse(out)
	return out
}

// fixtureSettleRow is a pending keeps's entries and pending keeps and what the rule says it
// settles as: the Unmodeled entries and the reports, in the order drawn.
type fixtureSettleRow struct {
	entries      []KeptAllOfEntry
	pendingKeeps []PendingKeep
	want         ir.Unmodeled
	reports      []ir.Diagnostic
}

// runPendingKeepSettleRows settles each of rows in a subtest of its own.
func runPendingKeepSettleRows(t *testing.T, rows map[string]fixtureSettleRow) {
	t.Helper()
	for name, row := range rows {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assertPendingKeepsSettle(t, fixturePendingKeeps(row.entries, row.pendingKeeps...), row.want, row.reports)
		})
	}
}

// assertPendingKeepsSettle settles pending keeps at the position and holds what it keeps
// to want and what it reports to reports, an empty collection matching an
// absent one.
func assertPendingKeepsSettle(t *testing.T, keepSettlement *PendingKeeps, want ir.Unmodeled, reports []ir.Diagnostic) {
	t.Helper()
	gotUnmodeled, gotReports := keepSettlement.Settle(fixturePlace(fixturePositionPointer))
	assert.Empty(t, cmp.Diff(want, gotUnmodeled, cmpopts.EquateEmpty()), "the Unmodeled settled (-want +got)")
	assert.Empty(t, cmp.Diff(reports, gotReports, cmpopts.EquateEmpty()), "the reports drawn (-want +got)")
}

// TestAdd_APendingKeepThatKeepsNothingIsRefused pins Add's refusal: a pending keep with
// neither a value nor a node to render one from keeps nothing, nor does one
// under no key, and either leaves the pending keeps empty, as does any pending keep added
// once the pending keeps has settled, while a pending keep holding a value or a node under
// a key is recorded.
func TestAdd_APendingKeepThatKeepsNothingIsRefused(t *testing.T) {
	t.Parallel()
	written := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "A"}
	for name, tc := range map[string]struct {
		pendingKeep PendingKeep
		keywords    []string
		settled     bool
	}{
		// A pending keep holding nothing to keep is refused.
		"no value and no node": {pendingKeep: PendingKeep{Key: "openapi:title", Keyword: "title"}},
		// A pending keep with nowhere to be kept is refused.
		"no key": {pendingKeep: PendingKeep{Keyword: "title", Value: jsontext.Value(`"A"`)}},
		// A node is the value it renders to.
		"a node and no value": {
			pendingKeep: PendingKeep{Key: "openapi:title", Keyword: "title", Written: written}, keywords: []string{"title"},
		},
		// A value under a key is recorded.
		"a value under a key": {
			pendingKeep: PendingKeep{Key: "openapi:title", Keyword: "title", Value: jsontext.Value(`"A"`)},
			keywords:    []string{"title"},
		},
		// A pending keep settles once, so one that has settled records nothing.
		"a value under a key, the pending keep settled": {
			pendingKeep: PendingKeep{Key: "openapi:title", Keyword: "title", Value: jsontext.Value(`"A"`)}, settled: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var keepSettlement PendingKeeps
			if tc.settled {
				keepSettlement.Settle(fixturePlace(fixturePositionPointer))
			}
			keepSettlement.Add(tc.pendingKeep)
			assert.Equal(t, len(tc.keywords) == 0, keepSettlement.Empty())
			assert.Equal(t, tc.keywords, keepSettlement.Keywords())
		})
	}
}

// TestAdd_APendingKeepNamingNoSourceIsAReadersKeep pins Add's reading of a pending keep
// naming no Source: the node settles it as it settles the same pending keep naming
// KeptByReader, beside an entry writing the keyword otherwise.
func TestAdd_APendingKeepNamingNoSourceIsAReadersKeep(t *testing.T) {
	t.Parallel()
	position, beside := fixturePositionSite(), fixtureEntrySite("allOf/1", WritesBeside, 1)
	settled := func(source KeptKeywordSource) (ir.Unmodeled, []ir.Diagnostic) {
		own, besides := fixturePendingKeep(position, "minimum", "1"), fixturePendingKeep(beside, "minimum", "2")
		own.Source, besides.Source = source, source
		return fixturePendingKeeps([]KeptAllOfEntry{fixtureEntry(beside, `{"minimum":2}`)}, own, besides).Settle(fixturePlace(fixturePositionPointer))
	}
	wantUnmodeled, wantReports := settled(KeptByReader{})
	require.NotEmpty(t, wantUnmodeled, "the readers' keeps keep something")
	gotUnmodeled, gotReports := settled(nil)
	assert.Empty(t, cmp.Diff(wantUnmodeled, gotUnmodeled), "the Unmodeled settled (-KeptByReader +none)")
	assert.Empty(t, cmp.Diff(wantReports, gotReports), "the reports drawn (-KeptByReader +none)")
}

// TestAddEntry_SettledPendingKeepsRecordNoEntry pins AddEntry's refusal: a
// pending keeps settles once, so an entry recorded after it settled, alone or
// through AddAll, leaves it empty.
func TestAddEntry_SettledPendingKeepsRecordNoEntry(t *testing.T) {
	t.Parallel()
	entry := fixtureEntry(fixtureEntrySite("allOf/0", WritesBeside, 0), `{}`)
	var keepSettlement PendingKeeps
	keepSettlement.Settle(fixturePlace(fixturePositionPointer))
	keepSettlement.AddEntry(entry)
	assert.True(t, keepSettlement.Empty(), "an entry recorded alone")
	keepSettlement.AddAll(*fixturePendingKeeps([]KeptAllOfEntry{entry}))
	assert.True(t, keepSettlement.Empty(), "an entry recorded through AddAll")
}

// TestEmpty_AnEntryAloneMakesThePendingKeepsHoldSomething pins Empty: the zero
// pendingKeeps holds nothing, and one recording an entry and no pending keep holds
// something.
func TestEmpty_AnEntryAloneMakesThePendingKeepsHoldSomething(t *testing.T) {
	t.Parallel()
	var keepSettlement PendingKeeps
	assert.True(t, keepSettlement.Empty(), "the zero value")
	keepSettlement.AddEntry(fixtureEntry(fixtureEntrySite("allOf/0", WritesBeside, 0), `{}`))
	assert.False(t, keepSettlement.Empty(), "an entry recorded")
}

// TestSettle_NoPendingKeepSettlesNothing pins the settlement of a pending keeps
// holding nothing: no Unmodeled entry and no report.
func TestSettle_NoPendingKeepSettlesNothing(t *testing.T) {
	t.Parallel()
	var keepSettlement PendingKeeps
	unmodeled, reports := keepSettlement.Settle(fixturePlace(fixturePositionPointer))
	assert.Empty(t, unmodeled)
	assert.Empty(t, reports)
}

// TestKeywords_EachKeptKeywordOnceInTheOrderFirstAdded pins Keywords: each
// keyword a conjunct keeps, once, in the order first added, and none a conjunct
// only reads into the node.
func TestKeywords_EachKeptKeywordOnceInTheOrderFirstAdded(t *testing.T) {
	t.Parallel()
	position, beside := fixturePositionSite(), fixtureEntrySite("allOf/0", WritesBeside, 0)
	keepSettlement := fixturePendingKeeps(nil,
		fixtureRead(position, "description", `"D"`),
		fixturePendingKeep(position, "minimum", "1"),
		fixturePendingKeep(beside, "title", `"A"`),
		fixturePendingKeep(beside, "minimum", "2"),
		fixtureRead(beside, "title", `"B"`))
	assert.Equal(t, []string{"minimum", "title"}, keepSettlement.Keywords())
}

// TestAddAll_TheOthersPendingKeepsFollowAndItsEntriesWriteToTheNode pins
// AddAll: the other pending keeps's pending keeps follow those held already, and its
// entries write to the node, one kept whole holding what its pending keep keeps.
func TestAddAll_TheOthersPendingKeepsFollowAndItsEntriesWriteToTheNode(t *testing.T) {
	t.Parallel()
	position, beside := fixturePositionSite(), fixtureEntrySite("allOf/0", WritesBeside, 0)
	title := fixturePendingKeep(position, "title", `"A"`)
	keepSettlement := fixturePendingKeeps(nil, title)
	whole := fixtureEntry(beside, `{"minimum":2}`)
	whole.KeptWhole = true
	keepSettlement.AddAll(*fixturePendingKeeps([]KeptAllOfEntry{whole}, fixturePendingKeep(beside, "minimum", "2")))
	assert.Equal(t, []string{"title", "minimum"}, keepSettlement.Keywords())
	assertPendingKeepsSettle(t, keepSettlement, ir.Unmodeled{
		"openapi:title": fixtureKeptPlain(title), "openapi:allOf/0": fixtureKeptWhole(whole, ir.ReasonDegradedLowering),
	}, []ir.Diagnostic{title.Report[0], fixtureWholeReport(beside, []string{"minimum"}, ir.ReasonDegradedLowering)})
}

// TestSettle_ThePositionAloneKeepsEachPendingKeepAsAdded pins the settlement of
// one conjunct: each pending keep kept under its key as pending, and a keeping
// called once, at its first pending keep, with each keyword it keeps once, its
// reports drawn where that pending keep's would be, in the order pending.
func TestSettle_ThePositionAloneKeepsEachPendingKeepAsAdded(t *testing.T) {
	t.Parallel()
	position := fixturePositionSite()
	keeping := fixtureKeeping(map[string]string{"minimum": "1", "maximum": "9"})
	title, description := fixturePendingKeep(position, "title", `"A"`), fixturePendingKeep(position, "description", `"D"`)
	minimum, maximum := fixturePendingKeep(position, "minimum", "1"), fixturePendingKeep(position, "maximum", "9")
	minimum.KeptBy, maximum.KeptBy = keeping, keeping
	// The keeping's second pending keep of maximum hands the keyword over once.
	keepSettlement := fixturePendingKeeps(nil, title, minimum, maximum, maximum, description)
	assertPendingKeepsSettle(t, keepSettlement, ir.Unmodeled{
		"openapi:title":       fixtureKeptPlain(title),
		"openapi:minimum":     fixtureKeptByKeeping("1"),
		"openapi:maximum":     fixtureKeptByKeeping("9"),
		"openapi:description": fixtureKeptPlain(description),
	}, []ir.Diagnostic{title.Report[0], fixtureKeepingReport([]string{"minimum", "maximum"}), description.Report[0]})
}

// TestSettle_ADroppedReportIsDrawnNowhereAndLeftInItsPendingKeep pins DropReports on
// the position's own pending keeps: the reports it drops, a pending keep's and a keeping's,
// are drawn nowhere, what is kept stays, and the pending keep's own report list is
// left as it was.
func TestSettle_ADroppedReportIsDrawnNowhereAndLeftInItsPendingKeep(t *testing.T) {
	t.Parallel()
	position := fixturePositionSite()
	dropped := diag.Newf(ir.SeverityInfo, diag.UnknownSchemaKeyword, fixturePlace(fixturePositionPointer), "dropped")
	title := fixturePendingKeep(position, "title", `"A"`)
	title.Report = []ir.Diagnostic{fixturePendingKeepReport(position, "title"), dropped}
	held := title.Report
	minimum := fixturePendingKeep(position, "minimum", "1")
	minimum.KeptBy = fixtureKeeping(map[string]string{"minimum": "1"})
	keepSettlement := fixturePendingKeeps(nil, title, minimum)
	keepSettlement.DropReports(func(report ir.Diagnostic) bool { return report.Code == diag.UnknownSchemaKeyword })
	assertPendingKeepsSettle(t, keepSettlement, ir.Unmodeled{
		"openapi:title": fixtureKeptPlain(title), "openapi:minimum": fixtureKeptByKeeping("1"),
	}, []ir.Diagnostic{fixturePendingKeepReport(position, "title")})
	assert.Equal(t, []ir.Diagnostic{fixturePendingKeepReport(position, "title"), dropped}, held, "the pending keep's own reports")
}

// TestSettle_ReportsAddedPendingKeepsDropAreDrawnNowhere pins DropReports on a
// pending keeps added into the node's (AddAll): every report its conjuncts
// would draw, an entry's kept whole or apart and a pending keep's reported
// where kept, is drawn nowhere, while what they keep stays and the position's
// own reports remain.
func TestSettle_ReportsAddedPendingKeepsDropAreDrawnNowhere(t *testing.T) {
	t.Parallel()
	position := fixturePositionSite()
	principal, beside := fixtureEntrySite("allOf/0", WritesLoweredFrom, 0), fixtureEntrySite("allOf/1", WritesBeside, 1)
	whole := fixtureEntry(beside, `{"title":"B","unevaluatedProperties":false}`)
	whole.KeptWhole = true
	apart := fixtureEntry(principal, `{"minimum":3,"type":"string"}`)
	besideTitle := fixturePendingKeep(beside, "title", `"B"`)
	besideTitle.Source = KeptByBuild{}
	joined := fixturePendingKeeps([]KeptAllOfEntry{apart, whole}, fixturePendingKeep(principal, "minimum", "3"), besideTitle)
	joined.DropReports(func(ir.Diagnostic) bool { return true })
	ownTitle, ownMinimum := fixturePendingKeep(position, "title", `"A"`), fixturePendingKeep(position, "minimum", "1")
	keepSettlement := fixturePendingKeeps(nil, ownTitle, ownMinimum)
	keepSettlement.AddAll(*joined)
	assertPendingKeepsSettle(t, keepSettlement, ir.Unmodeled{
		"openapi:title":   fixtureKeptPlain(ownTitle),
		"openapi:minimum": fixtureKeptPlain(ownMinimum),
		"openapi:allOf/0": fixtureKeptAt(apart, `{"minimum":3}`, ir.ReasonDegradedLowering),
		"openapi:allOf/1": fixtureKeptWhole(whole, ir.ReasonDegradedLowering),
	}, []ir.Diagnostic{ownTitle.Report[0], ownMinimum.Report[0]})
}

// fixtureNestedEntries records a wrapper at allOf/0 writing wrapperMinimum and
// the principal flattened out of its allOf writing principalMinimum.
func fixtureNestedEntries(wrapperMinimum, principalMinimum string) []KeptAllOfEntry {
	principal := fmt.Sprintf(`{"minimum":%s,"type":"string"}`, principalMinimum)
	return []KeptAllOfEntry{
		fixtureEntry(fixtureWrapperSite(), fmt.Sprintf(`{"allOf":[%s],"minimum":%s}`, principal, wrapperMinimum)),
		fixtureEntry(fixtureNestedPrincipalSite(), principal),
	}
}

// TestSettle_ANestedPrincipalKeepsEachLevelOnce pins the rule's nested
// examples: each level is held against the levels around it, the outermost
// first, so the outermost conjunct's value is kept under the plain key, one
// otherwise under the level's entry key, and a level writing a value as one
// around it does is that one part, reported once.
func TestSettle_ANestedPrincipalKeepsEachLevelOnce(t *testing.T) {
	t.Parallel()
	position, wrapper, principal := fixturePositionSite(), fixtureWrapperSite(), fixtureNestedPrincipalSite()
	positionOne, positionTwo := fixturePendingKeep(position, "minimum", "1"), fixturePendingKeep(position, "minimum", "2")
	wrapperTwo, wrapperThree := fixturePendingKeep(wrapper, "minimum", "2"), fixturePendingKeep(wrapper, "minimum", "3")
	principalTwo, principalThree := fixturePendingKeep(principal, "minimum", "2"), fixturePendingKeep(principal, "minimum", "3")
	twoThree, threeTwo := fixtureNestedEntries("2", "3"), fixtureNestedEntries("3", "2")
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// {allOf: [{allOf: [{type: string, minimum: 3}], minimum: 2}], minimum: 1}
		"every level otherwise": {
			entries: twoThree, pendingKeeps: []PendingKeep{positionOne, wrapperTwo, principalThree},
			want: ir.Unmodeled{
				"openapi:minimum":         fixtureKeptPlain(positionOne),
				"openapi:allOf/0":         fixtureKeptAt(twoThree[0], `{"minimum":2}`, ir.ReasonDegradedLowering),
				"openapi:allOf/0/allOf/0": fixtureKeptAt(twoThree[1], `{"minimum":3}`, ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{
				positionOne.Report[0], fixtureApartReport(wrapper, []string{"minimum"}), fixtureApartReport(principal, []string{"minimum"}),
			},
		},
		// The same with no minimum beside the outer allOf, the principal claiming first.
		"no value beside the allOf": {
			entries: twoThree, pendingKeeps: []PendingKeep{principalThree, wrapperTwo},
			want: ir.Unmodeled{
				"openapi:minimum":         fixtureKeptPlain(wrapperTwo),
				"openapi:allOf/0/allOf/0": fixtureKeptAt(twoThree[1], `{"minimum":3}`, ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{fixtureApartReport(principal, []string{"minimum"}), wrapperTwo.Report[0]},
		},
		// {allOf: [{allOf: [{type: string, minimum: 2}], minimum: 3}], minimum: 2}
		"the principal alike with the position": {
			entries: threeTwo, pendingKeeps: []PendingKeep{positionTwo, wrapperThree, principalTwo},
			want: ir.Unmodeled{
				"openapi:minimum": fixtureKeptPlain(positionTwo),
				"openapi:allOf/0": fixtureKeptAt(threeTwo[0], `{"minimum":3}`, ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{positionTwo.Report[0], fixtureApartReport(wrapper, []string{"minimum"})},
		},
	})
}

// TestSettle_EntriesNoneAroundAnotherKeepOneValueOnceAtThePosition pins a value
// entries none of which surrounds another write alike, member order aside, with
// nothing beside the allOf writing it: kept once, at the position's pointer, as
// the entry whose JSON renders first writes it, in either order of the entries.
func TestSettle_EntriesNoneAroundAnotherKeepOneValueOnceAtThePosition(t *testing.T) {
	t.Parallel()
	first, second := fixtureEntrySite("allOf/0", WritesBeside, 0), fixtureEntrySite("allOf/1", WritesBeside, 1)
	third := fixtureEntrySite("allOf/2", WritesBeside, 2)
	entries := []KeptAllOfEntry{
		fixtureEntry(first, `{"x-meta":{"b":2,"a":1},"title":"z"}`),
		fixtureEntry(second, `{"description":"y","x-meta":{"a":1,"b":2}}`),
		fixtureEntry(third, `{"x-meta":{"b":2,"a":1},"title":"m"}`),
	}
	pendingKeeps := []PendingKeep{
		fixturePendingKeep(first, "x-meta", `{"b":2,"a":1}`),
		fixturePendingKeep(second, "x-meta", `{"a":1,"b":2}`),
		fixturePendingKeep(third, "x-meta", `{"b":2,"a":1}`),
	}
	kept := fixtureKeptPlain(pendingKeeps[1])
	kept.Provenance = fixturePlace(fixturePositionPointer)
	want := ir.Unmodeled{"openapi:x-meta": kept}
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// The entries in the order written.
		"in order": {entries: entries, pendingKeeps: pendingKeeps, want: want, reports: pendingKeeps[1].Report},
		// The same entries recorded and claiming in reverse.
		"in reverse": {entries: fixtureReversed(entries), pendingKeeps: fixtureReversed(pendingKeeps), want: want, reports: pendingKeeps[1].Report},
	})
}

// TestSettle_AUseBindingKeywordWrittenAlikeIsKeptAtTheNearestEntry pins the
// keywords that bind a use, default, readOnly, writeOnly and xml: written alike
// by entries none of which surrounds another, each is kept at the nearest entry
// writing it, as it pending keeps it, where a keyword binding no use is the
// position's. Order alone tells the two entries apart, so the one report is
// drawn at the position.
func TestSettle_AUseBindingKeywordWrittenAlikeIsKeptAtTheNearestEntry(t *testing.T) {
	t.Parallel()
	nearest, farther := fixtureEntrySite("allOf/0", WritesBeside, 0), fixtureEntrySite("allOf/1", WritesBeside, 1)
	for keyword, atPosition := range map[string]bool{
		"default": false, "readOnly": false, "writeOnly": false, "xml": false, "title": true,
	} {
		t.Run(keyword, func(t *testing.T) {
			t.Parallel()
			whole := `{"` + keyword + `":true}`
			kept := fixturePendingKeep(nearest, keyword, "true")
			want := fixtureKeptPlain(kept)
			if atPosition {
				want.Provenance = fixturePlace(fixturePositionPointer)
			}
			keepSettlement := fixturePendingKeeps([]KeptAllOfEntry{fixtureEntry(farther, whole), fixtureEntry(nearest, whole)},
				fixturePendingKeep(farther, keyword, "true"), kept)
			assertPendingKeepsSettle(t, keepSettlement, ir.Unmodeled{"openapi:" + keyword: want}, fixtureReportedAtPosition(kept.Report...))
		})
	}
}

// TestSettle_EntriesWrittenAlikeReportTheirOneValueAtThePosition pins a value
// entries written alike keep, none surrounding another: whichever keeps it is
// told from the other by order alone, so the one report is drawn at the
// position, in either order, by the keeping's own wording for that place where
// it has one, and as drawn otherwise.
func TestSettle_EntriesWrittenAlikeReportTheirOneValueAtThePosition(t *testing.T) {
	t.Parallel()
	first, second := fixtureEntrySite("allOf/0", WritesBeside, 0), fixtureEntrySite("allOf/1", WritesBeside, 1)
	entries := []KeptAllOfEntry{fixtureEntry(first, `{"minimum":1}`), fixtureEntry(second, `{"minimum":1}`)}
	beside := diag.Newf(ir.SeverityInfo, diag.DegradedConstruct, fixturePlace(first.Pointer), "kept as written beside the allOf")
	worded := fixtureKeeping(map[string]string{"minimum": "1"})
	worded.KeepAtPosition = func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
		worded.Keep(unmodeled, keys)
		return []ir.Diagnostic{beside}
	}
	unworded := fixtureKeeping(map[string]string{"minimum": "1"})
	keptBy := func(site ConjunctSite, keeping *KeptKeywordKeeping) PendingKeep {
		pendingKeep := fixturePendingKeep(site, "minimum", "1")
		pendingKeep.Report, pendingKeep.KeptBy = nil, keeping
		return pendingKeep
	}
	kept := fixtureKeptByKeeping("1")
	kept.Provenance = fixturePlace(fixturePositionPointer)
	want := ir.Unmodeled{"openapi:minimum": kept}
	selfReporting := []PendingKeep{fixturePendingKeep(first, "minimum", "1"), fixturePendingKeep(second, "minimum", "1")}
	plain := fixtureKeptPlain(selfReporting[0])
	plain.Provenance = fixturePlace(fixturePositionPointer)
	rows := map[string]fixtureSettleRow{}
	for order, reverse := range map[string]bool{"in order": false, "in reverse": true} {
		arrange := func(pendingKeeps ...PendingKeep) []PendingKeep {
			if reverse {
				return fixtureReversed(pendingKeeps)
			}
			return pendingKeeps
		}
		rows[order+", each pending keep reports itself"] = fixtureSettleRow{entries: entries, pendingKeeps: arrange(selfReporting...),
			want: ir.Unmodeled{"openapi:minimum": plain}, reports: fixtureReportedAtPosition(selfReporting[0].Report...)}
		rows[order+", worded for the position"] = fixtureSettleRow{entries: entries, pendingKeeps: arrange(keptBy(first, worded), keptBy(second, worded)),
			want: want, reports: fixtureReportedAtPosition(beside)}
		rows[order+", worded alike there"] = fixtureSettleRow{entries: entries, pendingKeeps: arrange(keptBy(first, unworded), keptBy(second, unworded)),
			want: want, reports: fixtureReportedAtPosition(fixtureKeepingReport([]string{"minimum"}))}
	}
	runPendingKeepSettleRows(t, rows)
}

// TestSettle_AValueThePositionWritesAlikeIsKeptAsThePositionKeepsIt pins
// values compared by rendering: one an entry writes as the position does,
// member order aside, is the position's, kept as it keeps it, while a number
// spelled two ways is two values, the entry's kept whole for writing it
// otherwise.
func TestSettle_AValueThePositionWritesAlikeIsKeptAsThePositionKeepsIt(t *testing.T) {
	t.Parallel()
	position, beside := fixturePositionSite(), fixtureEntrySite("allOf/1", WritesBeside, 1)
	entry := func(value string) KeptAllOfEntry {
		return fixtureEntry(beside, `{"example":`+value+`,"type":"object"}`)
	}
	text, object, number := fixturePendingKeep(position, "example", `"A"`), fixturePendingKeep(position, "example", `{"a":1,"b":2}`),
		fixturePendingKeep(position, "example", "1")
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// One value spelled alike.
		"one spelling": {
			entries: []KeptAllOfEntry{entry(`"A"`)}, pendingKeeps: []PendingKeep{text, fixturePendingKeep(beside, "example", `"A"`)},
			want: ir.Unmodeled{"openapi:example": fixtureKeptPlain(text)}, reports: text.Report,
		},
		// Two parts alike but for the order of their members.
		"members in another order": {
			entries: []KeptAllOfEntry{entry(`{"b":2,"a":1}`)}, pendingKeeps: []PendingKeep{object, fixturePendingKeep(beside, "example", `{"b":2,"a":1}`)},
			want: ir.Unmodeled{"openapi:example": fixtureKeptPlain(object)}, reports: object.Report,
		},
		// 1 and 1.0 are two values.
		"a number spelled two ways": {
			entries: []KeptAllOfEntry{entry("1.0")}, pendingKeeps: []PendingKeep{number, fixturePendingKeep(beside, "example", "1.0")},
			want: ir.Unmodeled{
				"openapi:example": fixtureKeptPlain(number), "openapi:allOf/1": fixtureKeptWhole(entry("1.0"), ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{number.Report[0], fixtureWholeReport(beside, []string{"example"}, ir.ReasonDegradedLowering)},
		},
	})
}

// TestSettle_AValueEveryConjunctReadsIsWrittenNowhere pins a value read into the
// node and kept by no conjunct: it is written nowhere and reported by none,
// whether the position reads it or entries none of which surrounds another read
// it alike.
func TestSettle_AValueEveryConjunctReadsIsWrittenNowhere(t *testing.T) {
	t.Parallel()
	position := fixturePositionSite()
	first, second := fixtureEntrySite("allOf/0", WritesBeside, 0), fixtureEntrySite("allOf/1", WritesBeside, 1)
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// The position alone reads it.
		"read by the position": {pendingKeeps: []PendingKeep{fixtureRead(position, "title", `"A"`)}},
		// Two entries read it alike.
		"read alike by two entries": {
			entries:      []KeptAllOfEntry{fixtureEntry(first, `{"title":"A"}`), fixtureEntry(second, `{"title":"A"}`)},
			pendingKeeps: []PendingKeep{fixtureRead(first, "title", `"A"`), fixtureRead(second, "title", `"A"`)},
		},
	})
}

// TestSettle_AValueReadIntoTheNodePartsAnotherConjunctsOtherwise pins a value
// the position reads: it holds its key's one value, so the principal's value
// written otherwise is kept apart under the principal's entry key, and the
// position's is written nowhere.
func TestSettle_AValueReadIntoTheNodePartsAnotherConjunctsOtherwise(t *testing.T) {
	t.Parallel()
	position, principal := fixturePositionSite(), fixtureEntrySite("allOf/0", WritesLoweredFrom, 0)
	entry := fixtureEntry(principal, `{"minimum":3,"type":"string"}`)
	keepSettlement := fixturePendingKeeps([]KeptAllOfEntry{entry}, fixtureRead(position, "minimum", "1"), fixturePendingKeep(principal, "minimum", "3"))
	assertPendingKeepsSettle(t, keepSettlement, ir.Unmodeled{
		"openapi:allOf/0": fixtureKeptAt(entry, `{"minimum":3}`, ir.ReasonDegradedLowering),
	}, []ir.Diagnostic{fixtureApartReport(principal, []string{"minimum"})})
}

// TestSettle_AValueAReaderWritesAlikeIsKeptWhereTheReaderIs pins a value
// one conjunct reads and one inside it keeps alike: it is kept by the one
// keeping it, under the key the reader's place gives, the plain key at the
// position and the reader's entry key at a wrapper.
func TestSettle_AValueAReaderWritesAlikeIsKeptWhereTheReaderIs(t *testing.T) {
	t.Parallel()
	position, wrapper, nested := fixturePositionSite(), fixtureWrapperSite(), fixtureNestedPrincipalSite()
	principal := fixtureEntrySite("allOf/0", WritesLoweredFrom, 0)
	kept, own := fixturePendingKeep(principal, "minimum", "3"), fixturePendingKeep(position, "example", `{"a":0}`)
	wrapperEntry := fixtureEntry(wrapper, `{"allOf":[{"example":{"a":1,"b":2}}],"example":{"a":1,"b":2}}`)
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// The position reads what the principal keeps alike.
		"the position reading": {
			entries:      []KeptAllOfEntry{fixtureEntry(principal, `{"minimum":3,"type":"string"}`)},
			pendingKeeps: []PendingKeep{fixtureRead(position, "minimum", "3"), kept},
			want:         ir.Unmodeled{"openapi:minimum": fixtureKeptPlain(kept)}, reports: kept.Report,
		},
		// A wrapper reads what the principal inside it keeps alike, the position otherwise.
		"a wrapper reading": {
			entries: []KeptAllOfEntry{wrapperEntry, fixtureEntry(nested, `{"example":{"a":1,"b":2}}`)},
			pendingKeeps: []PendingKeep{
				own, fixtureRead(wrapper, "example", `{"a":1,"b":2}`), fixturePendingKeep(nested, "example", `{"a":1,"b":2}`),
			},
			want: ir.Unmodeled{
				"openapi:example": fixtureKeptPlain(own),
				"openapi:allOf/0": fixtureKeptAt(wrapperEntry, `{"example":{"a":1,"b":2}}`, ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{own.Report[0], fixtureApartReport(wrapper, []string{"example"})},
		},
	})
}

// TestSettle_AValueKeptApartIsSpelledAsTheEntryHoldingItWritesIt pins the
// object an entry key holds apart: each keyword as the entry holding it is
// written, where its JSON writes the keyword, else as pending, for the entry's
// own pending keep and for one it holds for a conjunct inside it.
func TestSettle_AValueKeptApartIsSpelledAsTheEntryHoldingItWritesIt(t *testing.T) {
	t.Parallel()
	position, principal := fixturePositionSite(), fixtureEntrySite("allOf/0", WritesLoweredFrom, 0)
	wrapper, nested := fixtureWrapperSite(), fixtureNestedPrincipalSite()
	own := fixturePendingKeep(position, "example", `{"a":0}`)
	spelled, unwritten := fixtureEntry(principal, `{"example":{"b":2,"a":1},"type":"string"}`), fixtureEntry(principal, `{"type":"string"}`)
	wrapperEntry := fixtureEntry(wrapper, `{"allOf":[{"example":{"a":1,"b":2}}],"example":{"b":2,"a":1}}`)
	selfReporting := fixturePendingKeep(principal, "example", `{"a":1,"b":2}`)
	ownReports := []ir.Diagnostic{own.Report[0], fixtureApartReport(principal, []string{"example"})}
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// The entry's JSON spells the keyword's members in another order.
		"the entry writing it": {
			entries: []KeptAllOfEntry{spelled}, pendingKeeps: []PendingKeep{own, selfReporting},
			want: ir.Unmodeled{
				"openapi:example": fixtureKeptPlain(own),
				"openapi:allOf/0": fixtureKeptAt(spelled, `{"example":{"b":2,"a":1}}`, ir.ReasonDegradedLowering),
			},
			reports: ownReports,
		},
		// The entry's JSON writes no such keyword.
		"the entry writing it not": {
			entries: []KeptAllOfEntry{unwritten}, pendingKeeps: []PendingKeep{own, selfReporting},
			want: ir.Unmodeled{
				"openapi:example": fixtureKeptPlain(own),
				"openapi:allOf/0": fixtureKeptAt(unwritten, `{"example":{"a":1,"b":2}}`, ir.ReasonDegradedLowering),
			},
			reports: ownReports,
		},
		// A wrapper reading the keyword holds what the principal inside it keeps alike.
		"a wrapper holding it for the principal": {
			entries: []KeptAllOfEntry{wrapperEntry, fixtureEntry(nested, `{"example":{"a":1,"b":2}}`)},
			pendingKeeps: []PendingKeep{
				own, fixtureRead(wrapper, "example", `{"b":2,"a":1}`), fixturePendingKeep(nested, "example", `{"a":1,"b":2}`),
			},
			want: ir.Unmodeled{
				"openapi:example": fixtureKeptPlain(own),
				"openapi:allOf/0": fixtureKeptAt(wrapperEntry, `{"example":{"b":2,"a":1}}`, ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{own.Report[0], fixtureApartReport(wrapper, []string{"example"})},
		},
	})
}

// TestSettle_AnEntryBesideWritingAKeywordOtherwiseIsKeptWhole pins an entry
// nothing lowers from that keeps a keyword another conjunct writes otherwise,
// the position kept or read: it is kept whole under its key, reported by its
// entry's report, the position's value in place; one only a kept value parts is
// kept whole against the position's kept value.
func TestSettle_AnEntryBesideWritingAKeywordOtherwiseIsKeptWhole(t *testing.T) {
	t.Parallel()
	position, beside := fixturePositionSite(), fixtureEntrySite("allOf/1", WritesBeside, 1)
	entry := fixtureEntry(beside, `{"minimum":2,"properties":{"id":{}}}`)
	againstKept := entry
	againstKept.AgainstKept = true
	kept, read, besides := fixturePendingKeep(position, "minimum", "1"), fixtureRead(position, "minimum", "1"), fixturePendingKeep(beside, "minimum", "2")
	whole := fixtureKeptWhole(entry, ir.ReasonDegradedLowering)
	wholeReport := fixtureWholeReport(beside, []string{"minimum"}, ir.ReasonDegradedLowering)
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// The position keeps its value.
		"a value kept otherwise": {
			entries: []KeptAllOfEntry{entry}, pendingKeeps: []PendingKeep{kept, besides},
			want:    ir.Unmodeled{"openapi:minimum": fixtureKeptPlain(kept), "openapi:allOf/1": whole},
			reports: []ir.Diagnostic{kept.Report[0], wholeReport},
		},
		// The position reads its value into the node.
		"a value read otherwise": {
			entries: []KeptAllOfEntry{entry}, pendingKeeps: []PendingKeep{read, besides},
			want: ir.Unmodeled{"openapi:allOf/1": whole}, reports: []ir.Diagnostic{wholeReport},
		},
		// An entry measured only against what is kept, the position keeping its value.
		"against kept, a value kept otherwise": {
			entries: []KeptAllOfEntry{againstKept}, pendingKeeps: []PendingKeep{kept, besides},
			want:    ir.Unmodeled{"openapi:minimum": fixtureKeptPlain(kept), "openapi:allOf/1": whole},
			reports: []ir.Diagnostic{kept.Report[0], wholeReport},
		},
	})
}

// TestSettle_AnEntryBesideNotKeptWholeHoldsWhatItKeepsApart pins the entries
// nothing lowers from that a value otherwise does not keep whole, each held
// keyword by keyword under its entry key: one measured only against what is
// kept, beside a value read; one no JSON holds, even kept whole for a cause;
// and one whose fold writes it.
func TestSettle_AnEntryBesideNotKeptWholeHoldsWhatItKeepsApart(t *testing.T) {
	t.Parallel()
	position, beside := fixturePositionSite(), fixtureEntrySite("allOf/1", WritesBeside, 1)
	entry, unheld := fixtureEntry(beside, `{"minimum":2,"properties":{"id":{}}}`), fixtureEntry(beside, "")
	againstKept, causeUnheld := entry, unheld
	againstKept.AgainstKept, causeUnheld.KeptWhole = true, true
	kept, besides := fixturePendingKeep(position, "minimum", "1"), fixturePendingKeep(beside, "minimum", "2")
	folded := besides
	folded.Source = KeptByFold{}
	apart := []ir.Diagnostic{kept.Report[0], fixtureApartReport(beside, []string{"minimum"})}
	keptAndApart := func(entry KeptAllOfEntry) ir.Unmodeled {
		return ir.Unmodeled{
			"openapi:minimum": fixtureKeptPlain(kept), "openapi:allOf/1": fixtureKeptAt(entry, `{"minimum":2}`, ir.ReasonDegradedLowering),
		}
	}
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// Measured only against what is kept, beside a value the position reads.
		"against kept, a value read otherwise": {
			entries: []KeptAllOfEntry{againstKept}, pendingKeeps: []PendingKeep{fixtureRead(position, "minimum", "1"), besides},
			want:    ir.Unmodeled{"openapi:allOf/1": fixtureKeptAt(entry, `{"minimum":2}`, ir.ReasonDegradedLowering)},
			reports: apart[1:],
		},
		// No JSON holds the entry whole.
		"no JSON holding the entry": {
			entries: []KeptAllOfEntry{unheld}, pendingKeeps: []PendingKeep{kept, besides}, want: keptAndApart(unheld), reports: apart,
		},
		// Kept whole for a cause, but no JSON holds it.
		"kept whole for a cause no JSON holds": {
			entries: []KeptAllOfEntry{causeUnheld}, pendingKeeps: []PendingKeep{kept, besides}, want: keptAndApart(causeUnheld), reports: apart,
		},
		// A folding entry writes what every conjunct agrees on.
		"a folding entry": {
			entries: []KeptAllOfEntry{entry}, pendingKeeps: []PendingKeep{kept, folded}, want: keptAndApart(entry), reports: apart,
		},
	})
}

// TestSettle_EntriesNoneAroundAnotherWritingOneValueOtherwiseKeepItEachUnderItsKey
// pins two entries nothing lowers from and no JSON holds, writing one value
// otherwise than the position: each keeps it under its own entry key with its
// report, as Settle says of each conjunct but the outermost.
func TestSettle_EntriesNoneAroundAnotherWritingOneValueOtherwiseKeepItEachUnderItsKey(t *testing.T) {
	t.Parallel()
	position := fixturePositionSite()
	first, second := fixtureEntrySite("allOf/1", WritesBeside, 1), fixtureEntrySite("allOf/2", WritesBeside, 2)
	firstEntry, secondEntry := fixtureEntry(first, ""), fixtureEntry(second, "")
	kept := fixturePendingKeep(position, "minimum", "1")
	keepSettlement := fixturePendingKeeps([]KeptAllOfEntry{firstEntry, secondEntry}, kept, fixturePendingKeep(first, "minimum", "2"), fixturePendingKeep(second, "minimum", "2"))
	assertPendingKeepsSettle(t, keepSettlement, ir.Unmodeled{
		"openapi:minimum": fixtureKeptPlain(kept),
		"openapi:allOf/1": fixtureKeptAt(firstEntry, `{"minimum":2}`, ir.ReasonDegradedLowering),
		"openapi:allOf/2": fixtureKeptAt(secondEntry, `{"minimum":2}`, ir.ReasonDegradedLowering),
	}, []ir.Diagnostic{
		kept.Report[0], fixtureApartReport(first, []string{"minimum"}), fixtureApartReport(second, []string{"minimum"}),
	})
}

// TestSettle_AnEntryKeptWholeForACauseWritesNoKeywordForAnother pins an entry
// kept whole for a cause read before lowering: it holds what it writes, and
// another entry's value of the same keyword, alike or otherwise, is that
// entry's, kept at its keyword as it pending keeps it.
func TestSettle_AnEntryKeptWholeForACauseWritesNoKeywordForAnother(t *testing.T) {
	t.Parallel()
	cause, other := fixtureEntrySite("allOf/0", WritesBeside, 0), fixtureEntrySite("allOf/1", WritesBeside, 1)
	whole := fixtureEntry(cause, `{"title":"A","unevaluatedProperties":false}`)
	whole.KeptWhole = true
	causes := fixturePendingKeep(cause, "title", `"A"`)
	alike, otherwise := fixturePendingKeep(other, "title", `"A"`), fixturePendingKeep(other, "title", `"B"`)
	wholeReport := fixtureWholeReport(cause, []string{"title"}, ir.ReasonDegradedLowering)
	keptWhole := fixtureKeptWhole(whole, ir.ReasonDegradedLowering)
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// The other entry writes it alike.
		"another entry writing it alike": {
			entries: []KeptAllOfEntry{whole, fixtureEntry(other, `{"title":"A"}`)}, pendingKeeps: []PendingKeep{causes, alike},
			want:    ir.Unmodeled{"openapi:allOf/0": keptWhole, "openapi:title": fixtureKeptPlain(alike)},
			reports: []ir.Diagnostic{wholeReport, alike.Report[0]},
		},
		// The other entry writes it otherwise.
		"another entry writing it otherwise": {
			entries: []KeptAllOfEntry{whole, fixtureEntry(other, `{"title":"B"}`)}, pendingKeeps: []PendingKeep{causes, otherwise},
			want:    ir.Unmodeled{"openapi:allOf/0": keptWhole, "openapi:title": fixtureKeptPlain(otherwise)},
			reports: []ir.Diagnostic{wholeReport, otherwise.Report[0]},
		},
	})
}

// TestSettle_APromotedKeyAnEntryKeptWholeWritesIsKeptBesideIt pins a key the
// promotion policy reads, kept at every conjunct: an entry kept whole that
// alone writes it keeps it beside the whole entry too, reasoned apart from it,
// while one another conjunct writes is that conjunct's, the whole entry holding
// its own.
func TestSettle_APromotedKeyAnEntryKeptWholeWritesIsKeptBesideIt(t *testing.T) {
	t.Parallel()
	position, beside := fixturePositionSite(), fixtureEntrySite("allOf/0", WritesBeside, 0)
	whole := fixtureEntry(beside, `{"unevaluatedProperties":false,"x-promoted":"a"}`)
	whole.KeptWhole = true
	unevaluated := fixturePendingKeep(beside, "unevaluatedProperties", "false")
	unevaluated.Reason = ir.ReasonValidationOnly
	promoted, positions := fixturePendingKeep(beside, "x-promoted", `"a"`), fixturePendingKeep(position, "x-promoted", `"b"`)
	promoted.Reason, positions.Reason = ir.ReasonVendorExtension, ir.ReasonVendorExtension
	promoted.KeptAtEveryConjunctSite, positions.KeptAtEveryConjunctSite = true, true
	keptWhole := fixtureKeptWhole(whole, ir.ReasonValidationOnly)
	wholeReport := fixtureWholeReport(beside, []string{"unevaluatedProperties"}, ir.ReasonValidationOnly)
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// The entry alone writes the key.
		"written by the entry alone": {
			entries: []KeptAllOfEntry{whole}, pendingKeeps: []PendingKeep{unevaluated, promoted},
			want:    ir.Unmodeled{"openapi:allOf/0": keptWhole, "openapi:x-promoted": fixtureKeptPlain(promoted)},
			reports: []ir.Diagnostic{wholeReport, promoted.Report[0]},
		},
		// The position writes the key otherwise.
		"written by the position too": {
			entries: []KeptAllOfEntry{whole}, pendingKeeps: []PendingKeep{positions, unevaluated, promoted},
			want:    ir.Unmodeled{"openapi:allOf/0": keptWhole, "openapi:x-promoted": fixtureKeptPlain(positions)},
			reports: []ir.Diagnostic{positions.Report[0], wholeReport},
		},
	})
}

// TestSettle_APrincipalKeptWholeHoldsTheOnePartOfWhatItWrites pins a
// principal kept whole: what the position writes alike is that one part, kept
// inside the whole entry alone, but a promoted key; what the position writes
// otherwise, or the principal does not write, stays the position's.
func TestSettle_APrincipalKeptWholeHoldsTheOnePartOfWhatItWrites(t *testing.T) {
	t.Parallel()
	position, principal := fixturePositionSite(), fixtureEntrySite("allOf/0", WritesLoweredFrom, 0)
	whole := fixtureEntry(principal, `{"title":"A","type":"string","unevaluatedItems":false}`)
	whole.KeptWhole = true
	keptWhole := fixtureKeptWhole(whole, ir.ReasonDegradedLowering)
	wholeReport := fixtureWholeReport(principal, []string{"title"}, ir.ReasonDegradedLowering)
	principals := fixturePendingKeep(principal, "title", `"A"`)
	alike, otherwise := fixturePendingKeep(position, "title", `"A"`), fixturePendingKeep(position, "title", `"B"`)
	promoted, description := alike, fixturePendingKeep(position, "description", `"D"`)
	promoted.KeptAtEveryConjunctSite = true
	besideWhole := func(pendingKeep PendingKeep) fixtureSettleRow {
		return fixtureSettleRow{
			entries: []KeptAllOfEntry{whole}, pendingKeeps: []PendingKeep{pendingKeep, principals},
			want:    ir.Unmodeled{pendingKeep.Key: fixtureKeptPlain(pendingKeep), "openapi:allOf/0": keptWhole},
			reports: []ir.Diagnostic{pendingKeep.Report[0], wholeReport},
		}
	}
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// The position writes the title alike.
		"written alike": {
			entries: []KeptAllOfEntry{whole}, pendingKeeps: []PendingKeep{alike, principals},
			want: ir.Unmodeled{"openapi:allOf/0": keptWhole}, reports: []ir.Diagnostic{wholeReport},
		},
		// The position reads the title alike.
		"read alike": {
			entries: []KeptAllOfEntry{whole}, pendingKeeps: []PendingKeep{fixtureRead(position, "title", `"A"`), principals},
			want: ir.Unmodeled{"openapi:allOf/0": keptWhole}, reports: []ir.Diagnostic{wholeReport},
		},
		// The position writes the title otherwise.
		"written otherwise": besideWhole(otherwise),
		// The position writes alike a title the promotion policy reads.
		"a promoted key written alike": besideWhole(promoted),
		// The position writes a keyword the principal does not.
		"a keyword the principal writes not": besideWhole(description),
	})
}

// TestSettle_AConjunctInsideAnEntryKeptWholeWritesNothingOfItsOwn pins a
// principal inside a wrapper kept whole: what it keeps is kept inside the
// wrapper alone, named by the wrapper's report only as the wrapper writes it,
// and the principal draws no report but the one it gives where kept.
func TestSettle_AConjunctInsideAnEntryKeptWholeWritesNothingOfItsOwn(t *testing.T) {
	t.Parallel()
	wrapper, nested := fixtureWrapperSite(), fixtureNestedPrincipalSite()
	principal := `{"contentMediaType":"text/plain","minimum":3,"type":"string"}`
	wrapperEntry := fixtureEntry(wrapper, `{"allOf":[`+principal+`],"x-w":1}`)
	wrapperEntry.KeptWhole = true
	extension := fixturePendingKeep(wrapper, "x-w", "1")
	extension.Reason = ir.ReasonVendorExtension
	content := fixturePendingKeep(nested, "contentMediaType", `"text/plain"`)
	content.Source = KeptByBuild{}
	keepSettlement := fixturePendingKeeps([]KeptAllOfEntry{wrapperEntry, fixtureEntry(nested, principal)},
		extension, fixturePendingKeep(nested, "minimum", "3"), content)
	assertPendingKeepsSettle(t, keepSettlement, ir.Unmodeled{
		"openapi:allOf/0": fixtureKeptWhole(wrapperEntry, ir.ReasonVendorExtension),
	}, []ir.Diagnostic{fixtureWholeReport(wrapper, []string{"x-w"}, ir.ReasonVendorExtension), content.Report[0]})
}

// TestSettle_AnEntryKeptWholeTakesTheReasonItsKeywordsShare pins the reason of
// an entry kept whole: the one its kept keywords share, else
// degraded_lowering, what its fold keeps typed as any entry's is and so
// reading no reason, and its report naming every keyword it holds.
func TestSettle_AnEntryKeptWholeTakesTheReasonItsKeywordsShare(t *testing.T) {
	t.Parallel()
	beside := fixtureEntrySite("allOf/1", WritesBeside, 1)
	entry := fixtureEntry(beside, `{"contentMediaType":"text/plain","if":{},"unevaluatedProperties":false,"x-a":1}`)
	entry.KeptWhole = true
	withReason := func(keyword, value string, reason ir.UnmodeledReason) PendingKeep {
		pendingKeep := fixturePendingKeep(beside, keyword, value)
		pendingKeep.Reason = reason
		return pendingKeep
	}
	unevaluated, conditional := withReason("unevaluatedProperties", "false", ir.ReasonValidationOnly), withReason("if", "{}", ir.ReasonValidationOnly)
	content, folded := withReason("contentMediaType", `"text/plain"`, ir.ReasonNoIRHome), withReason("x-a", "1", ir.ReasonVendorExtension)
	folded.Source = KeptByFold{}
	row := func(reason ir.UnmodeledReason, held []string, pendingKeeps ...PendingKeep) fixtureSettleRow {
		return fixtureSettleRow{
			entries: []KeptAllOfEntry{entry}, pendingKeeps: pendingKeeps, want: ir.Unmodeled{"openapi:allOf/1": fixtureKeptWhole(entry, reason)},
			reports: []ir.Diagnostic{fixtureWholeReport(beside, held, reason)},
		}
	}
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// Two keywords of one reason, named in the order the entry writes them.
		"one reason shared": row(ir.ReasonValidationOnly, []string{"if", "unevaluatedProperties"}, unevaluated, conditional),
		// Two keywords of two reasons.
		"two reasons": row(ir.ReasonDegradedLowering, []string{"contentMediaType", "unevaluatedProperties"}, unevaluated, content),
		// A keyword the entry's fold keeps beside one of a reason.
		"a folded keyword beside": row(ir.ReasonValidationOnly, []string{"unevaluatedProperties", "x-a"}, unevaluated, folded),
		// Only a keyword the entry's fold keeps.
		"only a folded keyword": row(ir.ReasonDegradedLowering, []string{"x-a"}, folded),
		// No keyword pending at all.
		"no keyword": row(ir.ReasonDegradedLowering, nil),
	})
}

// TestSettle_AKeywordReportedWhereKeptIsNamedByItsOwnReport pins a pending keep
// whose chosen part reports it wherever it is kept: its report is drawn there,
// after the entry's, which names it neither kept whole nor kept apart, while
// its reason counts as any kept keyword's.
func TestSettle_AKeywordReportedWhereKeptIsNamedByItsOwnReport(t *testing.T) {
	t.Parallel()
	position := fixturePositionSite()
	beside, principal := fixtureEntrySite("allOf/1", WritesBeside, 1), fixtureEntrySite("allOf/0", WritesLoweredFrom, 0)
	whole := fixtureEntry(beside, `{"contentMediaType":"text/plain","unevaluatedProperties":false}`)
	whole.KeptWhole = true
	apart := fixtureEntry(principal, `{"contentMediaType":"text/plain","type":"string","x-a":1}`)
	unevaluated := fixturePendingKeep(beside, "unevaluatedProperties", "false")
	unevaluated.Reason = ir.ReasonValidationOnly
	wholeContent, apartContent := fixturePendingKeep(beside, "contentMediaType", `"text/plain"`), fixturePendingKeep(principal, "contentMediaType", `"text/plain"`)
	wholeContent.Source, apartContent.Source = KeptByBuild{}, KeptByBuild{}
	ownContent, ownExtension := fixturePendingKeep(position, "contentMediaType", `"text/html"`), fixturePendingKeep(position, "x-a", "2")
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// Kept inside an entry kept whole.
		"kept whole": {
			entries: []KeptAllOfEntry{whole}, pendingKeeps: []PendingKeep{unevaluated, wholeContent},
			want: ir.Unmodeled{"openapi:allOf/1": fixtureKeptWhole(whole, ir.ReasonDegradedLowering)},
			reports: []ir.Diagnostic{
				fixtureWholeReport(beside, []string{"unevaluatedProperties"}, ir.ReasonDegradedLowering), wholeContent.Report[0],
			},
		},
		// Kept apart under the principal's entry key.
		"kept apart": {
			entries:      []KeptAllOfEntry{apart},
			pendingKeeps: []PendingKeep{ownContent, ownExtension, apartContent, fixturePendingKeep(principal, "x-a", "1")},
			want: ir.Unmodeled{
				"openapi:contentMediaType": fixtureKeptPlain(ownContent), "openapi:x-a": fixtureKeptPlain(ownExtension),
				"openapi:allOf/0": fixtureKeptAt(apart, `{"contentMediaType":"text/plain","x-a":1}`, ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{
				ownContent.Report[0], ownExtension.Report[0], fixtureApartReport(principal, []string{"x-a"}), apartContent.Report[0],
			},
		},
	})
}

// TestSettle_KeywordsKeptApartTakeTheReasonTheyShare pins the reason of the
// object an entry key holds apart: the one its keywords share, else
// degraded_lowering, the keywords written in the order the entry writes them.
func TestSettle_KeywordsKeptApartTakeTheReasonTheyShare(t *testing.T) {
	t.Parallel()
	position, principal := fixturePositionSite(), fixtureEntrySite("allOf/0", WritesLoweredFrom, 0)
	entry := fixtureEntry(principal, `{"x-a":1,"minimum":3,"type":"string"}`)
	ownMinimum, ownExtension := fixturePendingKeep(position, "minimum", "1"), fixturePendingKeep(position, "x-a", "2")
	minimum := fixturePendingKeep(principal, "minimum", "3")
	minimum.Reason = ir.ReasonNoIRHome
	row := func(extensionReason, reason ir.UnmodeledReason) fixtureSettleRow {
		extension := fixturePendingKeep(principal, "x-a", "1")
		extension.Reason = extensionReason
		return fixtureSettleRow{
			entries: []KeptAllOfEntry{entry}, pendingKeeps: []PendingKeep{ownMinimum, ownExtension, minimum, extension},
			want: ir.Unmodeled{
				"openapi:minimum": fixtureKeptPlain(ownMinimum), "openapi:x-a": fixtureKeptPlain(ownExtension),
				"openapi:allOf/0": fixtureKeptAt(entry, `{"x-a":1,"minimum":3}`, reason),
			},
			reports: []ir.Diagnostic{ownMinimum.Report[0], ownExtension.Report[0], fixtureApartReport(principal, []string{"x-a", "minimum"})},
		}
	}
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// Both keywords no_ir_home.
		"one reason shared": row(ir.ReasonNoIRHome, ir.ReasonNoIRHome),
		// One keyword no_ir_home, the other a vendor extension.
		"two reasons": row(ir.ReasonVendorExtension, ir.ReasonDegradedLowering),
	})
}

// TestSettle_EachReadingOfAnEntryNamesWhatItKeepsApartInOneReport pins the
// reports of what an entry keeps apart: one per reading, in the order first
// pending, each keeping's keywords together, a reading marked as one
// together, the rest as one, and none naming a keyword reported where kept.
func TestSettle_EachReadingOfAnEntryNamesWhatItKeepsApartInOneReport(t *testing.T) {
	t.Parallel()
	position, principal := fixturePositionSite(), fixtureEntrySite("allOf/0", WritesLoweredFrom, 0)
	written := `{"x-f":1,"x-e":1,"x-d":1,"x-c":1,"x-b":1,"x-a":1,"type":"string"}`
	entry := fixtureEntry(principal, written)
	keepSettlement := fixturePendingKeeps([]KeptAllOfEntry{entry})
	keywords := []string{"x-a", "x-b", "x-c", "x-d", "x-e", "x-f"}
	reports := make([]ir.Diagnostic, 0, len(keywords)+4)
	for _, keyword := range keywords {
		keepSettlement.Add(fixturePendingKeep(position, keyword, "0"))
		reports = append(reports, fixturePendingKeepReport(position, keyword))
	}
	keeping := fixtureKeeping(nil)
	kept, keptToo := fixturePendingKeep(principal, "x-b", "1"), fixturePendingKeep(principal, "x-c", "1")
	kept.KeptBy, keptToo.KeptBy = keeping, keeping
	reportedWhereKept := fixturePendingKeep(principal, "x-f", "1")
	reportedWhereKept.Source = KeptByBuild{}
	for _, pendingKeep := range []PendingKeep{fixturePendingKeep(principal, "x-a", "1"), kept, keptToo, fixturePendingKeep(principal, "x-e", "1"), reportedWhereKept} {
		keepSettlement.Add(pendingKeep)
	}
	var reading PendingKeeps
	reading.Add(fixturePendingKeep(principal, "x-d", "1"))
	reading.AsOneReading()
	keepSettlement.AddAll(reading)
	want := ir.Unmodeled{"openapi:allOf/0": fixtureKeptAt(entry, `{"x-f":1,"x-e":1,"x-d":1,"x-c":1,"x-b":1,"x-a":1}`, ir.ReasonDegradedLowering)}
	for _, keyword := range keywords {
		want["openapi:"+keyword] = fixtureKeptPlain(fixturePendingKeep(position, keyword, "0"))
	}
	reports = append(reports,
		fixtureApartReport(principal, []string{"x-e", "x-a"}), fixtureApartReport(principal, []string{"x-c", "x-b"}),
		fixtureApartReport(principal, []string{"x-d"}), reportedWhereKept.Report[0])
	assertPendingKeepsSettle(t, keepSettlement, want, reports)
}

// fixtureReportsAs is the record of the entry site writes, whole as JSON,
// whose reports, kept whole or apart, name label and what they hold.
func fixtureReportsAs(site ConjunctSite, whole, label string) KeptAllOfEntry {
	entry := fixtureEntry(site, whole)
	entry.ReportWhole = func(held []string, _ ir.UnmodeledReason) []ir.Diagnostic {
		return []ir.Diagnostic{fixtureLabelledReport(site, label+" whole", held)}
	}
	entry.ReportApart = func(apart []string) []ir.Diagnostic {
		return []ir.Diagnostic{fixtureLabelledReport(site, label+" apart", apart)}
	}
	return entry
}

// fixtureLabelledReport is the report fixtureReportsAs draws at site.
func fixtureLabelledReport(site ConjunctSite, label string, keywords []string) ir.Diagnostic {
	return diag.Newf(ir.SeverityInfo, diag.DegradedConstruct, fixturePlace(site.Pointer), "%s: %q", label, keywords)
}

// TestSettle_ALaterRecordOfAnEntryCompletesTheFirst pins two records of one
// entry: the later completes the earlier, kept whole and measured only against
// what is kept where either says, its JSON where the earlier holds none, and
// each report it gives replacing the earlier's.
func TestSettle_ALaterRecordOfAnEntryCompletesTheFirst(t *testing.T) {
	t.Parallel()
	position, beside := fixturePositionSite(), fixtureEntrySite("allOf/1", WritesBeside, 1)
	written, other := `{"title":"A","type":"object"}`, `{"title":"A","type":"string"}`
	bare := KeptAllOfEntry{Site: beside, Provenance: fixturePlace(beside.Pointer)}
	cause, later, laterWhole, against := fixtureReportsAs(beside, written, "first"), fixtureReportsAs(beside, written, "second"), bare, bare
	cause.KeptWhole, later.KeptWhole, laterWhole.Whole, against.AgainstKept = true, true, fixtureJSON(other), true
	unheld, unheldLater := fixtureReportsAs(beside, "", "first"), fixtureReportsAs(beside, "", "second")
	title, ownTitle := fixturePendingKeep(beside, "title", `"A"`), fixturePendingKeep(position, "title", `"B"`)
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// The later record holds the JSON and the cause, and gives the report.
		"kept whole where the later says": {
			entries: []KeptAllOfEntry{unheld, later}, pendingKeeps: []PendingKeep{title},
			want:    ir.Unmodeled{"openapi:allOf/1": fixtureKeptWhole(later, ir.ReasonDegradedLowering)},
			reports: []ir.Diagnostic{fixtureLabelledReport(beside, "second whole", []string{"title"})},
		},
		// The earlier record holds the JSON, the cause and the report.
		"the earlier JSON and report kept": {
			entries: []KeptAllOfEntry{cause, laterWhole}, pendingKeeps: []PendingKeep{title},
			want:    ir.Unmodeled{"openapi:allOf/1": fixtureKeptWhole(cause, ir.ReasonDegradedLowering)},
			reports: []ir.Diagnostic{fixtureLabelledReport(beside, "first whole", []string{"title"})},
		},
		// The later record says the entry is measured only against what is kept.
		"against kept where the later says": {
			entries:      []KeptAllOfEntry{fixtureReportsAs(beside, written, "first"), against},
			pendingKeeps: []PendingKeep{fixtureRead(position, "title", `"B"`), title},
			want:         ir.Unmodeled{"openapi:allOf/1": fixtureKeptAt(cause, `{"title":"A"}`, ir.ReasonDegradedLowering)},
			reports:      []ir.Diagnostic{fixtureLabelledReport(beside, "first apart", []string{"title"})},
		},
		// Both records give a report of what the entry keeps apart.
		"the later apart report": {
			entries: []KeptAllOfEntry{unheld, unheldLater}, pendingKeeps: []PendingKeep{ownTitle, title},
			want: ir.Unmodeled{
				"openapi:title": fixtureKeptPlain(ownTitle), "openapi:allOf/1": fixtureKeptAt(unheld, `{"title":"A"}`, ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{ownTitle.Report[0], fixtureLabelledReport(beside, "second apart", []string{"title"})},
		},
	})
}

// TestSettle_ALaterRecordsDroppedReportsAreTheEntrys pins a later record of
// one entry made in a pending keeps whose reports are dropped: the entry takes the
// later record's dropping, so what it keeps apart is reported by no one.
func TestSettle_ALaterRecordsDroppedReportsAreTheEntrys(t *testing.T) {
	t.Parallel()
	position, beside := fixturePositionSite(), fixtureEntrySite("allOf/1", WritesBeside, 1)
	earlier := fixtureReportsAs(beside, "", "first")
	ownTitle := fixturePendingKeep(position, "title", `"B"`)
	keepSettlement := fixturePendingKeeps([]KeptAllOfEntry{earlier}, ownTitle, fixturePendingKeep(beside, "title", `"A"`))
	later := fixturePendingKeeps([]KeptAllOfEntry{fixtureReportsAs(beside, "", "second")})
	later.DropReports(func(ir.Diagnostic) bool { return true })
	keepSettlement.AddAll(*later)
	assertPendingKeepsSettle(t, keepSettlement, ir.Unmodeled{
		"openapi:title": fixtureKeptPlain(ownTitle), "openapi:allOf/1": fixtureKeptAt(earlier, `{"title":"A"}`, ir.ReasonDegradedLowering),
	}, ownTitle.Report)
}

// TestSettle_AValueNoJSONHoldsIsRefusedAsWrittenFlat pins a pending keep
// written as a node no JSON holds: it is kept nowhere, refused as written flat,
// by its chosen part where a keeping keeps it, its reports drawn where they
// would be, and alike to nothing, so another entry's value is kept under the
// key.
func TestSettle_AValueNoJSONHoldsIsRefusedAsWrittenFlat(t *testing.T) {
	t.Parallel()
	position, beside := fixturePositionSite(), fixtureEntrySite("allOf/1", WritesBeside, 1)
	invalid := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "\xff"}
	refused := PendingKeep{
		Key: "openapi:title", Keyword: "title", Written: invalid, Reason: ir.ReasonDegradedLowering,
		Report: []ir.Diagnostic{fixturePendingKeepReport(position, "title")}, Provenance: fixturePlace(fixtureKeywordPointer(position, "title")),
		WrittenBy: position,
	}
	keptBy := refused
	keptBy.KeptBy = fixtureKeeping(nil)
	besides := fixturePendingKeep(beside, "title", `"A"`)
	entries := []KeptAllOfEntry{fixtureEntry(beside, "")}
	want := ir.Unmodeled{"openapi:title": fixtureKeptPlain(besides)}
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// A pending keep no keeping keeps.
		"kept as written": {
			entries: entries, pendingKeeps: []PendingKeep{refused, besides}, want: want,
			reports: []ir.Diagnostic{refused.Report[0], besides.Report[0]},
		},
		// A pending keep a keeping keeps.
		"kept by a keeping": {
			entries: entries, pendingKeeps: []PendingKeep{keptBy, besides}, want: want,
			reports: []ir.Diagnostic{fixtureKeepingReport([]string{"title"}), besides.Report[0]},
		},
	})
}

// TestSettle_AValueWrittenAsANodeIsComparedAsItRenders pins a pending keep
// written as a node: it is compared with the other conjuncts' values as the
// node renders, so the principal's value written alike is that one part and one
// otherwise is kept apart, the position's kept by its keeping.
func TestSettle_AValueWrittenAsANodeIsComparedAsItRenders(t *testing.T) {
	t.Parallel()
	position, principal := fixturePositionSite(), fixtureEntrySite("allOf/0", WritesLoweredFrom, 0)
	node := PendingKeep{
		Key: "openapi:minimum", Keyword: "minimum", Written: &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "3"},
		Reason: ir.ReasonDegradedLowering, KeptBy: fixtureKeeping(map[string]string{"minimum": "3"}),
		Provenance: fixturePlace(fixtureKeywordPointer(position, "minimum")), WrittenBy: position,
	}
	otherwise := fixtureEntry(principal, `{"minimum":4,"type":"string"}`)
	keepingReport := fixtureKeepingReport([]string{"minimum"})
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// The principal writes the value the node renders to.
		"written alike": {
			entries:      []KeptAllOfEntry{fixtureEntry(principal, `{"minimum":3,"type":"string"}`)},
			pendingKeeps: []PendingKeep{node, fixturePendingKeep(principal, "minimum", "3")},
			want:         ir.Unmodeled{"openapi:minimum": fixtureKeptByKeeping("3")}, reports: []ir.Diagnostic{keepingReport},
		},
		// The principal writes another value.
		"written otherwise": {
			entries: []KeptAllOfEntry{otherwise}, pendingKeeps: []PendingKeep{node, fixturePendingKeep(principal, "minimum", "4")},
			want: ir.Unmodeled{
				"openapi:minimum": fixtureKeptByKeeping("3"), "openapi:allOf/0": fixtureKeptAt(otherwise, `{"minimum":4}`, ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{keepingReport, fixtureApartReport(principal, []string{"minimum"})},
		},
	})
}

// fixtureFlag is site's boolean exclusiveMinimum, value as JSON, which modifies
// the minimum it settles with.
func fixtureFlag(site ConjunctSite, value string) PendingKeep {
	pendingKeep := fixturePendingKeep(site, "exclusiveMinimum", value)
	pendingKeep.Modifies = "openapi:minimum"
	return pendingKeep
}

// TestSettle_ABoundAndItsFlagSettleAsOneUnit pins a boolean exclusive flag
// settling with the bound it modifies: a flag otherwise parts the bound
// written alike, both kept apart in the order the entry writes them; one
// alike keeps nothing apart; and a bound the entry reads is written nowhere.
func TestSettle_ABoundAndItsFlagSettleAsOneUnit(t *testing.T) {
	t.Parallel()
	position, principal := fixturePositionSite(), fixtureEntrySite("allOf/0", WritesLoweredFrom, 0)
	minimum, flag := fixturePendingKeep(position, "minimum", "1"), fixtureFlag(position, "true")
	own := ir.Unmodeled{"openapi:minimum": fixtureKeptPlain(minimum), "openapi:exclusiveMinimum": fixtureKeptPlain(flag)}
	otherwise := fixtureEntry(principal, `{"exclusiveMinimum":false,"minimum":1,"type":"number"}`)
	withApart := func(value string) ir.Unmodeled {
		out := ir.Unmodeled{"openapi:allOf/0": fixtureKeptAt(otherwise, value, ir.ReasonDegradedLowering)}
		maps.Copy(out, own)
		return out
	}
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// The principal writes the bound alike and the flag otherwise.
		"a flag otherwise": {
			entries:      []KeptAllOfEntry{otherwise},
			pendingKeeps: []PendingKeep{minimum, flag, fixturePendingKeep(principal, "minimum", "1"), fixtureFlag(principal, "false")},
			want:         withApart(`{"exclusiveMinimum":false,"minimum":1}`),
			reports:      []ir.Diagnostic{minimum.Report[0], flag.Report[0], fixtureApartReport(principal, []string{"exclusiveMinimum", "minimum"})},
		},
		// The principal writes both alike.
		"a flag alike": {
			entries:      []KeptAllOfEntry{fixtureEntry(principal, `{"exclusiveMinimum":true,"minimum":1,"type":"number"}`)},
			pendingKeeps: []PendingKeep{minimum, flag, fixturePendingKeep(principal, "minimum", "1"), fixtureFlag(principal, "true")},
			want:         own, reports: []ir.Diagnostic{minimum.Report[0], flag.Report[0]},
		},
		// The principal reads its bound and keeps its flag otherwise.
		"a bound read": {
			entries:      []KeptAllOfEntry{otherwise},
			pendingKeeps: []PendingKeep{minimum, flag, fixtureRead(principal, "minimum", "3"), fixtureFlag(principal, "false")},
			want:         withApart(`{"exclusiveMinimum":false}`),
			reports:      []ir.Diagnostic{minimum.Report[0], flag.Report[0], fixtureApartReport(principal, []string{"exclusiveMinimum"})},
		},
	})
}

// TestSettle_AConjunctReadingAndKeepingOneKeyKeepsIt pins one conjunct reading
// and keeping one key, in either order: what it keeps takes the place of what
// it reads, so its value otherwise is kept apart, and its second pending keep
// of the key adds nothing.
func TestSettle_AConjunctReadingAndKeepingOneKeyKeepsIt(t *testing.T) {
	t.Parallel()
	position, principal := fixturePositionSite(), fixtureEntrySite("allOf/0", WritesLoweredFrom, 0)
	entry := fixtureEntry(principal, `{"minimum":3,"type":"string"}`)
	own, read, kept := fixturePendingKeep(position, "minimum", "1"), fixtureRead(principal, "minimum", "3"), fixturePendingKeep(principal, "minimum", "3")
	want := ir.Unmodeled{
		"openapi:minimum": fixtureKeptPlain(own), "openapi:allOf/0": fixtureKeptAt(entry, `{"minimum":3}`, ir.ReasonDegradedLowering),
	}
	reports := []ir.Diagnostic{own.Report[0], fixtureApartReport(principal, []string{"minimum"})}
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// The conjunct reads the key, then keeps it.
		"read, then kept": {entries: []KeptAllOfEntry{entry}, pendingKeeps: []PendingKeep{own, read, kept}, want: want, reports: reports},
		// The conjunct keeps the key, then reads it.
		"kept, then read": {entries: []KeptAllOfEntry{entry}, pendingKeeps: []PendingKeep{own, kept, read}, want: want, reports: reports},
	})
}

// TestSettle_AKeywordKeptApartByAConjunctNoEntryRecordsIsAnInternalError pins a
// keyword kept apart by a conjunct the pending keeps records no entry of:
// nothing is kept for it, and an internal-invariant error at the position names
// the conjunct whose keyword has no entry to be kept under.
func TestSettle_AKeywordKeptApartByAConjunctNoEntryRecordsIsAnInternalError(t *testing.T) {
	t.Parallel()
	position, beside := fixturePositionSite(), fixtureEntrySite("allOf/1", WritesBeside, 1)
	own := fixturePendingKeep(position, "minimum", "1")
	keepSettlement := fixturePendingKeeps(nil, own, fixturePendingKeep(beside, "minimum", "2"))
	assertPendingKeepsSettle(t, keepSettlement, ir.Unmodeled{"openapi:minimum": fixtureKeptPlain(own)}, []ir.Diagnostic{
		own.Report[0],
		diag.Newf(ir.SeverityError, diag.InternalInvariant, fixturePlace(fixturePositionPointer),
			"internal: a keyword kept apart from %s names no entry the node holds", beside.Pointer),
	})
}

// TestSettle_AKeywordNoJSONNamesRefusesTheObjectKeptApart pins a keyword kept
// apart whose name no JSON string holds: the entry key keeps nothing, and an
// unpreservable-construct error at the entry says so, in place of the entry's
// report.
func TestSettle_AKeywordNoJSONNamesRefusesTheObjectKeptApart(t *testing.T) {
	t.Parallel()
	position, beside := fixturePositionSite(), fixtureEntrySite("allOf/1", WritesBeside, 1)
	entry := fixtureEntry(beside, "")
	own := fixturePendingKeep(position, "\xff", "1")
	keepSettlement := fixturePendingKeeps([]KeptAllOfEntry{entry}, own, fixturePendingKeep(beside, "\xff", "2"))
	_, quoteErr := jsontext.AppendQuote(nil, "\xff")
	require.Error(t, quoteErr, "the keyword is no JSON string")
	assertPendingKeepsSettle(t, keepSettlement, ir.Unmodeled{"openapi:\xff": fixtureKeptPlain(own)}, []ir.Diagnostic{
		own.Report[0],
		unpreservableDiag("openapi:allOf/1", entry.Provenance, fmt.Errorf("render kept keyword %q: %w", "\xff", quoteErr)),
	})
}

// TestSettle_AnEntryRecordedWithNoReportDrawsNone pins an entry recorded with
// no report of what its key holds: kept whole or apart, it is kept as any
// entry is and draws no report of its own.
func TestSettle_AnEntryRecordedWithNoReportDrawsNone(t *testing.T) {
	t.Parallel()
	position := fixturePositionSite()
	beside, principal := fixtureEntrySite("allOf/1", WritesBeside, 1), fixtureEntrySite("allOf/0", WritesLoweredFrom, 0)
	whole := KeptAllOfEntry{Site: beside, Whole: fixtureJSON(`{"title":"A","unevaluatedProperties":false}`), Provenance: fixturePlace(beside.Pointer), KeptWhole: true}
	apart := KeptAllOfEntry{Site: principal, Whole: fixtureJSON(`{"minimum":3,"type":"string"}`), Provenance: fixturePlace(principal.Pointer)}
	own := fixturePendingKeep(position, "minimum", "1")
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		// An entry kept whole.
		"kept whole": {
			entries: []KeptAllOfEntry{whole}, pendingKeeps: []PendingKeep{fixturePendingKeep(beside, "title", `"A"`)},
			want: ir.Unmodeled{"openapi:allOf/1": fixtureKeptWhole(whole, ir.ReasonDegradedLowering)},
		},
		// An entry keeping a keyword apart.
		"kept apart": {
			entries: []KeptAllOfEntry{apart}, pendingKeeps: []PendingKeep{own, fixturePendingKeep(principal, "minimum", "3")},
			want: ir.Unmodeled{
				"openapi:minimum": fixtureKeptPlain(own), "openapi:allOf/0": fixtureKeptAt(apart, `{"minimum":3}`, ir.ReasonDegradedLowering),
			},
			reports: own.Report,
		},
	})
}

// TestKeptUnderOwnKeyAt_NamesWhatTheSchemaAtAPointerKeepsUnderItsOwnKey holds
// the keywords the position keeps plain to those its own conjuncts pending
// keep: a keyword it only reads, one an entry writes and one kept under an
// entry key are none of them, and a keyword pending twice is named once.
func TestKeptUnderOwnKeyAt_NamesWhatTheSchemaAtAPointerKeepsUnderItsOwnKey(t *testing.T) {
	t.Parallel()
	position, entry := fixturePositionSite(), fixtureEntrySite("allOf/0", WritesBeside, 0)
	underEntryKey := fixturePendingKeep(position, "y", "2")
	underEntryKey.Key = "openapi:allOf/0"
	var pendingKeeps PendingKeeps
	for _, pendingKeep := range []PendingKeep{
		fixturePendingKeep(position, "x", "1"), fixtureRead(position, "r", "1"), fixturePendingKeep(entry, "z", "1"),
		underEntryKey, fixturePendingKeep(position, "x", "1"),
	} {
		pendingKeeps.Add(pendingKeep)
	}
	assert.Equal(t, []string{"x"}, pendingKeeps.KeptUnderOwnKeyAt(fixturePositionPointer))
	assert.Empty(t, pendingKeeps.KeptUnderOwnKeyAt(fixturePositionPointer+"/other"), "nothing is written there")
}

// TestSettle_AnEntryKeptWholeNamesWhatItsConjunctReads pins the report of an
// entry kept whole whose conjunct reads a keyword into the node beside one it
// keeps: the entry holds both, so its report names both, in the order the entry
// writes them.
func TestSettle_AnEntryKeptWholeNamesWhatItsConjunctReads(t *testing.T) {
	t.Parallel()
	first := fixtureEntrySite("allOf/0", WritesBeside, 0)
	entry := fixtureEntry(first, `{"x-k":1,"enum":["a"]}`)
	entry.KeptWhole = true
	keepSettlement := fixturePendingKeeps([]KeptAllOfEntry{entry}, fixturePendingKeep(first, "x-k", "1"), fixtureRead(first, "enum", `["a"]`))
	assertPendingKeepsSettle(t, keepSettlement, ir.Unmodeled{"openapi:allOf/0": fixtureKeptWhole(entry, ir.ReasonDegradedLowering)},
		[]ir.Diagnostic{fixtureWholeReport(first, []string{"x-k", "enum"}, ir.ReasonDegradedLowering)})
}

// TestSettle_AValueKeptApartWarnsOfTheExtensionsItLeavesOut holds a keyword
// kept apart, whose node writes a vendor extension no JSON holds, to the
// extension's own warning, at the keyword its conjunct writes and credited as
// the entry it settled under is, beside the entry's report: kept as the chosen
// part's value with the node it renders from or as the node alone.
func TestSettle_AValueKeptApartWarnsOfTheExtensionsItLeavesOut(t *testing.T) {
	t.Parallel()
	position, principal := fixturePositionSite(), fixtureEntrySite("allOf/0", WritesLoweredFrom, 0)
	apart := fixtureEntry(principal, `{"foo":{"a":1},"type":"string"}`)
	apart.Provenance.WrittenBy = 1
	node := ynode.Map(ynode.Scalar("a"), ynode.Scalar("1"), ynode.Scalar("x-bad"), nanNode())
	own := fixturePendingKeep(position, "foo", `{"a":2}`)
	warning := ExtensionDroppedDiag(ir.Provenance{Pointer: fixtureKeywordPointer(principal, "foo") + "/x-bad", WrittenBy: 1})
	kept := ir.Unmodeled{"openapi:foo": fixtureKeptPlain(own), "openapi:allOf/0": fixtureKeptAt(apart, `{"foo":{"a":1}}`, ir.ReasonDegradedLowering)}
	with := fixturePendingKeep(principal, "foo", `{"a":1}`)
	with.Written = node
	asNode := with
	asNode.Value = nil
	runPendingKeepSettleRows(t, map[string]fixtureSettleRow{
		"a value with the node it renders from": {
			entries: []KeptAllOfEntry{apart}, pendingKeeps: []PendingKeep{own, with}, want: kept,
			reports: []ir.Diagnostic{own.Report[0], warning, fixtureApartReport(principal, []string{"foo"})},
		},
		"the node alone": {
			entries: []KeptAllOfEntry{apart}, pendingKeeps: []PendingKeep{own, asNode}, want: kept,
			reports: []ir.Diagnostic{own.Report[0], warning, fixtureApartReport(principal, []string{"foo"})},
		},
	})
}

// TestSettle_AnEntryKeptWholeWarnsOfTheExtensionsItLeavesOut holds an entry
// kept whole that leaves out a vendor extension no JSON holds to the
// extension's warning, after the entry's report, credited as the entry is,
// whichever record of the entry names it.
func TestSettle_AnEntryKeptWholeWarnsOfTheExtensionsItLeavesOut(t *testing.T) {
	t.Parallel()
	beside := fixtureEntrySite("allOf/1", WritesBeside, 1)
	first := fixtureEntry(beside, `{"title":"A","unevaluatedProperties":false}`)
	first.KeptWhole, first.Provenance.WrittenBy = true, 1
	later := first
	later.Dropped = []jsontext.Pointer{"/x-bad"}
	warning := ExtensionDroppedDiag(ir.Provenance{Pointer: beside.Pointer + "/x-bad", WrittenBy: 1})
	for name, entries := range map[string][]KeptAllOfEntry{"one record": {later}, "a later record": {first, later}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assertPendingKeepsSettle(t, fixturePendingKeeps(entries, fixturePendingKeep(beside, "title", `"A"`)),
				ir.Unmodeled{"openapi:allOf/1": fixtureKeptWhole(later, ir.ReasonDegradedLowering)},
				[]ir.Diagnostic{fixtureWholeReport(beside, []string{"title"}, ir.ReasonDegradedLowering), warning})
		})
	}
}

// TestAppendNew_AppendsAKeywordOnce pins appendNew, through which the
// settlement lists the keywords a keeping or an entry names: a keyword the
// list holds already leaves it as it is, and another is appended last.
func TestAppendNew_AppendsAKeywordOnce(t *testing.T) {
	t.Parallel()
	keywords := []string{"minimum", "maximum"}
	assert.Equal(t, []string{"minimum", "maximum"}, appendNew(keywords, "minimum"), "a keyword held already")
	assert.Equal(t, []string{"minimum", "maximum", "title"}, appendNew(keywords, "title"), "a keyword not held")
}
