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

// ledgerPositionPointer is the schema whose node each pending keeps here settles.
const ledgerPositionPointer jsontext.Pointer = "/components/schemas/Pet"

// ledgerPlace is the provenance of what is written at pointer.
func ledgerPlace(pointer jsontext.Pointer) ir.Provenance {
	return ir.Provenance{Pointer: pointer}
}

// ledgerPositionSite is the writer of the schema at the position.
func ledgerPositionSite() ConjunctSite {
	return ConjunctSite{Pointer: ledgerPositionPointer, Role: WritesAtPosition, Order: BesideAllOf}
}

// ledgerEntrySite is the writer of the allOf entry at path below the
// position, standing to it as role says, order its index as flattened.
func ledgerEntrySite(path string, role ConjunctRole, order int) ConjunctSite {
	return ConjunctSite{
		Pointer: ledgerPositionPointer + jsontext.Pointer("/"+path), EntryKey: "openapi:" + path, Role: role, Order: ConjunctIndex(order),
	}
}

// ledgerWrapperSite is a wrapper at allOf/0 the position lowers from.
func ledgerWrapperSite() ConjunctSite { return ledgerEntrySite("allOf/0", WritesLoweredFrom, 0) }

// ledgerNestedPrincipalSite is the principal flattened out of the wrapper's
// allOf, which the position lowers from too.
func ledgerNestedPrincipalSite() ConjunctSite {
	return ledgerEntrySite("allOf/0/allOf/0", WritesLoweredFrom, 1)
}

// ledgerKeywordPointer is where site writes keyword.
func ledgerKeywordPointer(site ConjunctSite, keyword string) jsontext.Pointer {
	return site.Pointer + "/" + jsontext.Pointer(keyword)
}

// ledgerClaim is site keeping value, as JSON, of keyword under the keyword's
// own key, located at the keyword and reported by ledgerClaimReport.
func ledgerClaim(site ConjunctSite, keyword, value string) KeptKeywordClaim {
	return KeptKeywordClaim{
		Key: "openapi:" + keyword, Keyword: keyword, Value: jsontext.Value(value), Reason: ir.ReasonDegradedLowering,
		Report:     []ir.Diagnostic{ledgerClaimReport(site, keyword)},
		Provenance: ledgerPlace(ledgerKeywordPointer(site, keyword)), WrittenBy: site,
	}
}

// ledgerRead is ledgerClaim read into the node rather than kept.
func ledgerRead(site ConjunctSite, keyword, value string) KeptKeywordClaim {
	pendingKeep := ledgerClaim(site, keyword, value)
	pendingKeep.Source = ConsumedIntoNode{}
	return pendingKeep
}

// ledgerClaimReport is the report the chosen writing of keyword at site draws.
func ledgerClaimReport(site ConjunctSite, keyword string) ir.Diagnostic {
	return diag.Newf(ir.SeverityInfo, diag.DegradedConstruct, ledgerPlace(ledgerKeywordPointer(site, keyword)), "%s kept", keyword)
}

// ledgerJSON is text as JSON, nil for "", which no JSON holds.
func ledgerJSON(text string) jsontext.Value {
	if text == "" {
		return nil
	}
	return jsontext.Value(text)
}

// ledgerEntry records the entry site writes, whole as JSON, "" where no JSON
// holds it, drawing ledgerWholeReport and ledgerApartReport.
func ledgerEntry(site ConjunctSite, whole string) KeptEntry {
	return KeptEntry{
		Site: site, Whole: ledgerJSON(whole), Provenance: ledgerPlace(site.Pointer),
		ReportWhole: func(held []string, reason ir.UnmodeledReason) []ir.Diagnostic {
			return []ir.Diagnostic{ledgerWholeReport(site, held, reason)}
		},
		ReportApart: func(apart []string) []ir.Diagnostic {
			return []ir.Diagnostic{ledgerApartReport(site, apart)}
		},
	}
}

// ledgerWholeReport is the report of site's entry kept whole as reason,
// naming held.
func ledgerWholeReport(site ConjunctSite, held []string, reason ir.UnmodeledReason) ir.Diagnostic {
	return diag.Newf(ir.SeverityInfo, diag.DegradedConstruct, ledgerPlace(site.Pointer), "kept whole as %s, naming %q", reason, held)
}

// ledgerApartReport is the report of what site's entry keeps apart, naming
// apart.
func ledgerApartReport(site ConjunctSite, apart []string) ir.Diagnostic {
	return diag.Newf(ir.SeverityInfo, diag.DegradedConstruct, ledgerPlace(site.Pointer), "kept apart, naming %q", apart)
}

// ledgerKeeping keeps each keyword it is handed under the keyword's own key
// at the position, as values writes it, nothing where values writes none, and
// reports them in one ledgerKeepingReport.
func ledgerKeeping(values map[string]string) *KeptKeywordKeeping {
	return &KeptKeywordKeeping{Keep: func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
		for _, key := range keys {
			PreserveInto(unmodeled, "openapi:"+key, ledgerJSON(values[key]), ir.ReasonOutOfScope, ledgerPlace(ledgerPositionPointer))
		}
		return []ir.Diagnostic{ledgerKeepingReport(keys)}
	}}
}

// ledgerKeepingReport is the one report of a ledgerKeeping handed keys.
func ledgerKeepingReport(keys []string) ir.Diagnostic {
	return diag.Newf(ir.SeverityInfo, diag.UnknownSchemaKeyword, ledgerPlace(ledgerPositionPointer), "kept together: %q", keys)
}

// ledgerKeptByKeeping is what a ledgerKeeping writes of value.
func ledgerKeptByKeeping(value string) ir.UnmodeledEntry {
	return ir.UnmodeledEntry{Reason: ir.ReasonOutOfScope, Value: jsontext.Value(value), Provenance: ledgerPlace(ledgerPositionPointer)}
}

// ledgerKeptPlain is pending keep kept under its own key, as pending.
func ledgerKeptPlain(pendingKeep KeptKeywordClaim) ir.UnmodeledEntry {
	return ir.UnmodeledEntry{Reason: pendingKeep.Reason, Value: pendingKeep.Value, Provenance: pendingKeep.Provenance}
}

// ledgerKeptAt is value, as JSON, kept under entry's key as reason, located at
// the entry.
func ledgerKeptAt(entry KeptEntry, value string, reason ir.UnmodeledReason) ir.UnmodeledEntry {
	return ir.UnmodeledEntry{Reason: reason, Value: jsontext.Value(value), Provenance: entry.Provenance}
}

// ledgerKeptWhole is entry kept whole under its key as reason.
func ledgerKeptWhole(entry KeptEntry, reason ir.UnmodeledReason) ir.UnmodeledEntry {
	return ledgerKeptAt(entry, string(entry.Whole), reason)
}

// ledgerReportedAtPosition is reports drawn at the position, as the node
// draws the report of a value only order tells its writers of apart.
func ledgerReportedAtPosition(reports ...ir.Diagnostic) []ir.Diagnostic {
	out := slices.Clone(reports)
	for i := range out {
		out[i].Provenance = ledgerPlace(ledgerPositionPointer)
	}
	return out
}

// ledgerOf is a pending keeps recording entries, then pending keeps, in the order given.
func ledgerOf(entries []KeptEntry, pendingKeeps ...KeptKeywordClaim) *KeptKeywordClaims {
	var keepSettlement KeptKeywordClaims
	for _, entry := range entries {
		keepSettlement.AddEntry(entry)
	}
	for _, pendingKeep := range pendingKeeps {
		keepSettlement.Add(pendingKeep)
	}
	return &keepSettlement
}

// ledgerReversed is values in reverse, a copy.
func ledgerReversed[T any](values []T) []T {
	out := slices.Clone(values)
	slices.Reverse(out)
	return out
}

// ledgerSettleRow is a pending keeps's entries and pending keeps and what the rule says it
// settles as: the Unmodeled entries and the reports, in the order drawn.
type ledgerSettleRow struct {
	entries      []KeptEntry
	pendingKeeps []KeptKeywordClaim
	want         ir.Unmodeled
	reports      []ir.Diagnostic
}

// runLedgerSettleRows settles each of rows in a subtest of its own.
func runLedgerSettleRows(t *testing.T, rows map[string]ledgerSettleRow) {
	t.Helper()
	for name, row := range rows {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assertLedgerSettles(t, ledgerOf(row.entries, row.pendingKeeps...), row.want, row.reports)
		})
	}
}

// assertLedgerSettles settles pending keeps at the position and holds what it keeps
// to want and what it reports to reports, an empty collection matching an
// absent one.
func assertLedgerSettles(t *testing.T, keepSettlement *KeptKeywordClaims, want ir.Unmodeled, reports []ir.Diagnostic) {
	t.Helper()
	gotUnmodeled, gotReports := keepSettlement.Settle(ledgerPlace(ledgerPositionPointer))
	assert.Empty(t, cmp.Diff(want, gotUnmodeled, cmpopts.EquateEmpty()), "the Unmodeled settled (-want +got)")
	assert.Empty(t, cmp.Diff(reports, gotReports, cmpopts.EquateEmpty()), "the reports drawn (-want +got)")
}

// TestAdd_AClaimThatKeepsNothingIsRefused pins Add's refusal: a pending keep with
// neither a value nor a node to render one from keeps nothing, nor does one
// under no key, and either leaves the pending keeps empty, as does any pending keep added
// once the pending keeps has settled, while a pending keep holding a value or a node under
// a key is recorded.
func TestAdd_AClaimThatKeepsNothingIsRefused(t *testing.T) {
	t.Parallel()
	written := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "A"}
	for name, tc := range map[string]struct {
		pendingKeep KeptKeywordClaim
		keywords    []string
		settled     bool
	}{
		// A pending keep holding nothing to keep is refused.
		"no value and no node": {pendingKeep: KeptKeywordClaim{Key: "openapi:title", Keyword: "title"}},
		// A pending keep with nowhere to be kept is refused.
		"no key": {pendingKeep: KeptKeywordClaim{Keyword: "title", Value: jsontext.Value(`"A"`)}},
		// A node stands for the value it renders to.
		"a node and no value": {
			pendingKeep: KeptKeywordClaim{Key: "openapi:title", Keyword: "title", Written: written}, keywords: []string{"title"},
		},
		// A value under a key is recorded.
		"a value under a key": {
			pendingKeep: KeptKeywordClaim{Key: "openapi:title", Keyword: "title", Value: jsontext.Value(`"A"`)},
			keywords:    []string{"title"},
		},
		// A pending keeps settles once, so one that has settled records nothing.
		"a value under a key, the ledger settled": {
			pendingKeep: KeptKeywordClaim{Key: "openapi:title", Keyword: "title", Value: jsontext.Value(`"A"`)}, settled: true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var keepSettlement KeptKeywordClaims
			if tc.settled {
				keepSettlement.Settle(ledgerPlace(ledgerPositionPointer))
			}
			keepSettlement.Add(tc.pendingKeep)
			assert.Equal(t, len(tc.keywords) == 0, keepSettlement.Empty())
			assert.Equal(t, tc.keywords, keepSettlement.Keywords())
		})
	}
}

// TestAdd_AClaimNamingNoSourceIsAReadersKeep pins Add's reading of a pending keep
// naming no Source: the node settles it as it settles the same pending keep naming
// KeptByReader, beside an entry writing the keyword otherwise.
func TestAdd_AClaimNamingNoSourceIsAReadersKeep(t *testing.T) {
	t.Parallel()
	position, beside := ledgerPositionSite(), ledgerEntrySite("allOf/1", WritesBeside, 1)
	settled := func(source KeptKeywordSource) (ir.Unmodeled, []ir.Diagnostic) {
		own, besides := ledgerClaim(position, "minimum", "1"), ledgerClaim(beside, "minimum", "2")
		own.Source, besides.Source = source, source
		return ledgerOf([]KeptEntry{ledgerEntry(beside, `{"minimum":2}`)}, own, besides).Settle(ledgerPlace(ledgerPositionPointer))
	}
	wantUnmodeled, wantReports := settled(KeptByReader{})
	require.NotEmpty(t, wantUnmodeled, "the readers' keeps keep something")
	gotUnmodeled, gotReports := settled(nil)
	assert.Empty(t, cmp.Diff(wantUnmodeled, gotUnmodeled), "the Unmodeled settled (-KeptByReader +none)")
	assert.Empty(t, cmp.Diff(wantReports, gotReports), "the reports drawn (-KeptByReader +none)")
}

// TestAddEntry_ALedgerThatSettledRecordsNoEntry pins AddEntry's refusal: a
// pending keeps settles once, so an entry recorded after it settled, alone or
// through AddAll, leaves it empty.
func TestAddEntry_ALedgerThatSettledRecordsNoEntry(t *testing.T) {
	t.Parallel()
	entry := ledgerEntry(ledgerEntrySite("allOf/0", WritesBeside, 0), `{}`)
	var keepSettlement KeptKeywordClaims
	keepSettlement.Settle(ledgerPlace(ledgerPositionPointer))
	keepSettlement.AddEntry(entry)
	assert.True(t, keepSettlement.Empty(), "an entry recorded alone")
	keepSettlement.AddAll(*ledgerOf([]KeptEntry{entry}))
	assert.True(t, keepSettlement.Empty(), "an entry recorded through AddAll")
}

// TestEmpty_AnEntryAloneMakesTheLedgerHoldSomething pins Empty: the zero
// pendingKeeps holds nothing, and one recording an entry and no pending keep holds
// something.
func TestEmpty_AnEntryAloneMakesTheLedgerHoldSomething(t *testing.T) {
	t.Parallel()
	var keepSettlement KeptKeywordClaims
	assert.True(t, keepSettlement.Empty(), "the zero value")
	keepSettlement.AddEntry(ledgerEntry(ledgerEntrySite("allOf/0", WritesBeside, 0), `{}`))
	assert.False(t, keepSettlement.Empty(), "an entry recorded")
}

// TestSettle_AnEmptyLedgerSettlesNothing pins the settlement of a pending keeps
// holding nothing: no Unmodeled entry and no report.
func TestSettle_AnEmptyLedgerSettlesNothing(t *testing.T) {
	t.Parallel()
	var keepSettlement KeptKeywordClaims
	unmodeled, reports := keepSettlement.Settle(ledgerPlace(ledgerPositionPointer))
	assert.Empty(t, unmodeled)
	assert.Empty(t, reports)
}

// TestKeywords_EachKeptKeywordOnceInTheOrderFirstClaimed pins Keywords: each
// keyword a writer keeps, once, in the order first added, and none a writer
// only reads into the node.
func TestKeywords_EachKeptKeywordOnceInTheOrderFirstClaimed(t *testing.T) {
	t.Parallel()
	position, beside := ledgerPositionSite(), ledgerEntrySite("allOf/0", WritesBeside, 0)
	keepSettlement := ledgerOf(nil,
		ledgerRead(position, "description", `"D"`),
		ledgerClaim(position, "minimum", "1"),
		ledgerClaim(beside, "title", `"A"`),
		ledgerClaim(beside, "minimum", "2"),
		ledgerRead(beside, "title", `"B"`))
	assert.Equal(t, []string{"minimum", "title"}, keepSettlement.Keywords())
}

// TestAddAll_TheOtherLedgersClaimsFollowAndItsEntriesWriteToTheNode pins
// AddAll: the other pending keeps's pending keeps follow those held already, and its
// entries write to the node, one kept whole holding what its pending keep keeps.
func TestAddAll_TheOtherLedgersClaimsFollowAndItsEntriesWriteToTheNode(t *testing.T) {
	t.Parallel()
	position, beside := ledgerPositionSite(), ledgerEntrySite("allOf/0", WritesBeside, 0)
	title := ledgerClaim(position, "title", `"A"`)
	keepSettlement := ledgerOf(nil, title)
	whole := ledgerEntry(beside, `{"minimum":2}`)
	whole.KeptWhole = true
	keepSettlement.AddAll(*ledgerOf([]KeptEntry{whole}, ledgerClaim(beside, "minimum", "2")))
	assert.Equal(t, []string{"title", "minimum"}, keepSettlement.Keywords())
	assertLedgerSettles(t, keepSettlement, ir.Unmodeled{
		"openapi:title": ledgerKeptPlain(title), "openapi:allOf/0": ledgerKeptWhole(whole, ir.ReasonDegradedLowering),
	}, []ir.Diagnostic{title.Report[0], ledgerWholeReport(beside, []string{"minimum"}, ir.ReasonDegradedLowering)})
}

// TestSettle_ThePositionAloneKeepsEachClaimAsClaimed pins the settlement of
// one writer: each pending keep kept under its key as pending, and a keeping called
// once, at its first pending keep, with each keyword it keeps once, its reports
// drawn where that pending keep's would be, in the order pending.
func TestSettle_ThePositionAloneKeepsEachClaimAsClaimed(t *testing.T) {
	t.Parallel()
	position := ledgerPositionSite()
	keeping := ledgerKeeping(map[string]string{"minimum": "1", "maximum": "9"})
	title, description := ledgerClaim(position, "title", `"A"`), ledgerClaim(position, "description", `"D"`)
	minimum, maximum := ledgerClaim(position, "minimum", "1"), ledgerClaim(position, "maximum", "9")
	minimum.KeptBy, maximum.KeptBy = keeping, keeping
	// The keeping's second pending keep of maximum hands the keyword over once.
	keepSettlement := ledgerOf(nil, title, minimum, maximum, maximum, description)
	assertLedgerSettles(t, keepSettlement, ir.Unmodeled{
		"openapi:title":       ledgerKeptPlain(title),
		"openapi:minimum":     ledgerKeptByKeeping("1"),
		"openapi:maximum":     ledgerKeptByKeeping("9"),
		"openapi:description": ledgerKeptPlain(description),
	}, []ir.Diagnostic{title.Report[0], ledgerKeepingReport([]string{"minimum", "maximum"}), description.Report[0]})
}

// TestSettle_ADroppedReportIsDrawnNowhereAndLeftInItsClaim pins DropReports on
// the position's own pending keeps: the reports it drops, a pending keep's and a keeping's,
// are drawn nowhere, what is kept stays, and the pending keep's own report list is
// left as it was.
func TestSettle_ADroppedReportIsDrawnNowhereAndLeftInItsClaim(t *testing.T) {
	t.Parallel()
	position := ledgerPositionSite()
	dropped := diag.Newf(ir.SeverityInfo, diag.UnknownSchemaKeyword, ledgerPlace(ledgerPositionPointer), "dropped")
	title := ledgerClaim(position, "title", `"A"`)
	title.Report = []ir.Diagnostic{ledgerClaimReport(position, "title"), dropped}
	held := title.Report
	minimum := ledgerClaim(position, "minimum", "1")
	minimum.KeptBy = ledgerKeeping(map[string]string{"minimum": "1"})
	keepSettlement := ledgerOf(nil, title, minimum)
	keepSettlement.DropReports(func(report ir.Diagnostic) bool { return report.Code == diag.UnknownSchemaKeyword })
	assertLedgerSettles(t, keepSettlement, ir.Unmodeled{
		"openapi:title": ledgerKeptPlain(title), "openapi:minimum": ledgerKeptByKeeping("1"),
	}, []ir.Diagnostic{ledgerClaimReport(position, "title")})
	assert.Equal(t, []ir.Diagnostic{ledgerClaimReport(position, "title"), dropped}, held, "the claim's own reports")
}

// TestSettle_ReportsAnAddedLedgerDropsAreDrawnNowhere pins DropReports on a
// pending keeps added into the node's (AddAll): every report its writers would draw, an
// entry's kept whole or apart and a pending keep's reported where kept, is drawn
// nowhere, while what they keep stays and the position's own reports stand.
func TestSettle_ReportsAnAddedLedgerDropsAreDrawnNowhere(t *testing.T) {
	t.Parallel()
	position := ledgerPositionSite()
	principal, beside := ledgerEntrySite("allOf/0", WritesLoweredFrom, 0), ledgerEntrySite("allOf/1", WritesBeside, 1)
	whole := ledgerEntry(beside, `{"title":"B","unevaluatedProperties":false}`)
	whole.KeptWhole = true
	apart := ledgerEntry(principal, `{"minimum":3,"type":"string"}`)
	besideTitle := ledgerClaim(beside, "title", `"B"`)
	besideTitle.Source = KeptByBuild{}
	joined := ledgerOf([]KeptEntry{apart, whole}, ledgerClaim(principal, "minimum", "3"), besideTitle)
	joined.DropReports(func(ir.Diagnostic) bool { return true })
	ownTitle, ownMinimum := ledgerClaim(position, "title", `"A"`), ledgerClaim(position, "minimum", "1")
	keepSettlement := ledgerOf(nil, ownTitle, ownMinimum)
	keepSettlement.AddAll(*joined)
	assertLedgerSettles(t, keepSettlement, ir.Unmodeled{
		"openapi:title":   ledgerKeptPlain(ownTitle),
		"openapi:minimum": ledgerKeptPlain(ownMinimum),
		"openapi:allOf/0": ledgerKeptAt(apart, `{"minimum":3}`, ir.ReasonDegradedLowering),
		"openapi:allOf/1": ledgerKeptWhole(whole, ir.ReasonDegradedLowering),
	}, []ir.Diagnostic{ownTitle.Report[0], ownMinimum.Report[0]})
}

// ledgerNestedEntries records a wrapper at allOf/0 writing wrapperMinimum and
// the principal flattened out of its allOf writing principalMinimum.
func ledgerNestedEntries(wrapperMinimum, principalMinimum string) []KeptEntry {
	principal := fmt.Sprintf(`{"minimum":%s,"type":"string"}`, principalMinimum)
	return []KeptEntry{
		ledgerEntry(ledgerWrapperSite(), fmt.Sprintf(`{"allOf":[%s],"minimum":%s}`, principal, wrapperMinimum)),
		ledgerEntry(ledgerNestedPrincipalSite(), principal),
	}
}

// TestSettle_ANestedPrincipalKeepsEachLevelOnce pins the rule's nested
// examples: each level is held against the levels around it, the outermost
// first, so the outermost writer's value is kept under the plain key, one
// otherwise under the level's entry key, and a level writing a value as one
// around it does is that one writing, reported once.
func TestSettle_ANestedPrincipalKeepsEachLevelOnce(t *testing.T) {
	t.Parallel()
	position, wrapper, principal := ledgerPositionSite(), ledgerWrapperSite(), ledgerNestedPrincipalSite()
	positionOne, positionTwo := ledgerClaim(position, "minimum", "1"), ledgerClaim(position, "minimum", "2")
	wrapperTwo, wrapperThree := ledgerClaim(wrapper, "minimum", "2"), ledgerClaim(wrapper, "minimum", "3")
	principalTwo, principalThree := ledgerClaim(principal, "minimum", "2"), ledgerClaim(principal, "minimum", "3")
	twoThree, threeTwo := ledgerNestedEntries("2", "3"), ledgerNestedEntries("3", "2")
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// {allOf: [{allOf: [{type: string, minimum: 3}], minimum: 2}], minimum: 1}
		"every level otherwise": {
			entries: twoThree, pendingKeeps: []KeptKeywordClaim{positionOne, wrapperTwo, principalThree},
			want: ir.Unmodeled{
				"openapi:minimum":         ledgerKeptPlain(positionOne),
				"openapi:allOf/0":         ledgerKeptAt(twoThree[0], `{"minimum":2}`, ir.ReasonDegradedLowering),
				"openapi:allOf/0/allOf/0": ledgerKeptAt(twoThree[1], `{"minimum":3}`, ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{
				positionOne.Report[0], ledgerApartReport(wrapper, []string{"minimum"}), ledgerApartReport(principal, []string{"minimum"}),
			},
		},
		// The same with no minimum beside the outer allOf, the principal claiming first.
		"no value beside the allOf": {
			entries: twoThree, pendingKeeps: []KeptKeywordClaim{principalThree, wrapperTwo},
			want: ir.Unmodeled{
				"openapi:minimum":         ledgerKeptPlain(wrapperTwo),
				"openapi:allOf/0/allOf/0": ledgerKeptAt(twoThree[1], `{"minimum":3}`, ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{ledgerApartReport(principal, []string{"minimum"}), wrapperTwo.Report[0]},
		},
		// {allOf: [{allOf: [{type: string, minimum: 2}], minimum: 3}], minimum: 2}
		"the principal alike with the position": {
			entries: threeTwo, pendingKeeps: []KeptKeywordClaim{positionTwo, wrapperThree, principalTwo},
			want: ir.Unmodeled{
				"openapi:minimum": ledgerKeptPlain(positionTwo),
				"openapi:allOf/0": ledgerKeptAt(threeTwo[0], `{"minimum":3}`, ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{positionTwo.Report[0], ledgerApartReport(wrapper, []string{"minimum"})},
		},
	})
}

// TestSettle_EntriesNoneAroundAnotherKeepOneValueOnceAtThePosition pins a
// value entries none of which stands around another write alike, member order
// aside, with nothing beside the allOf writing it: kept once, at the
// position's pointer, as the entry whose JSON renders first writes it, in
// either order of the entries.
func TestSettle_EntriesNoneAroundAnotherKeepOneValueOnceAtThePosition(t *testing.T) {
	t.Parallel()
	first, second := ledgerEntrySite("allOf/0", WritesBeside, 0), ledgerEntrySite("allOf/1", WritesBeside, 1)
	third := ledgerEntrySite("allOf/2", WritesBeside, 2)
	entries := []KeptEntry{
		ledgerEntry(first, `{"x-meta":{"b":2,"a":1},"title":"z"}`),
		ledgerEntry(second, `{"description":"y","x-meta":{"a":1,"b":2}}`),
		ledgerEntry(third, `{"x-meta":{"b":2,"a":1},"title":"m"}`),
	}
	pendingKeeps := []KeptKeywordClaim{
		ledgerClaim(first, "x-meta", `{"b":2,"a":1}`),
		ledgerClaim(second, "x-meta", `{"a":1,"b":2}`),
		ledgerClaim(third, "x-meta", `{"b":2,"a":1}`),
	}
	kept := ledgerKeptPlain(pendingKeeps[1])
	kept.Provenance = ledgerPlace(ledgerPositionPointer)
	want := ir.Unmodeled{"openapi:x-meta": kept}
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// The entries in the order written.
		"in order": {entries: entries, pendingKeeps: pendingKeeps, want: want, reports: pendingKeeps[1].Report},
		// The same entries recorded and claiming in reverse.
		"in reverse": {entries: ledgerReversed(entries), pendingKeeps: ledgerReversed(pendingKeeps), want: want, reports: pendingKeeps[1].Report},
	})
}

// TestSettle_AUseBindingKeywordWrittenAlikeIsKeptAtTheNearestEntry pins the
// keywords that bind a use, default, readOnly, writeOnly and xml: written
// alike by entries none of which stands around another, each is kept at the
// nearest entry writing it, as it pending keeps it, where a keyword binding no use is
// the position's. Order alone tells the two entries apart, so the one report
// is drawn at the position.
func TestSettle_AUseBindingKeywordWrittenAlikeIsKeptAtTheNearestEntry(t *testing.T) {
	t.Parallel()
	nearest, farther := ledgerEntrySite("allOf/0", WritesBeside, 0), ledgerEntrySite("allOf/1", WritesBeside, 1)
	for keyword, atPosition := range map[string]bool{
		"default": false, "readOnly": false, "writeOnly": false, "xml": false, "title": true,
	} {
		t.Run(keyword, func(t *testing.T) {
			t.Parallel()
			whole := `{"` + keyword + `":true}`
			kept := ledgerClaim(nearest, keyword, "true")
			want := ledgerKeptPlain(kept)
			if atPosition {
				want.Provenance = ledgerPlace(ledgerPositionPointer)
			}
			keepSettlement := ledgerOf([]KeptEntry{ledgerEntry(farther, whole), ledgerEntry(nearest, whole)},
				ledgerClaim(farther, keyword, "true"), kept)
			assertLedgerSettles(t, keepSettlement, ir.Unmodeled{"openapi:" + keyword: want}, ledgerReportedAtPosition(kept.Report...))
		})
	}
}

// TestSettle_EntriesWrittenAlikeReportTheirOneValueAtThePosition pins a value
// entries written alike keep, none standing around another: whichever keeps
// it is told from the other by order alone, so the one report is drawn at the
// position, in either order, by the keeping's own wording for that place where
// it has one, and as drawn otherwise.
func TestSettle_EntriesWrittenAlikeReportTheirOneValueAtThePosition(t *testing.T) {
	t.Parallel()
	first, second := ledgerEntrySite("allOf/0", WritesBeside, 0), ledgerEntrySite("allOf/1", WritesBeside, 1)
	entries := []KeptEntry{ledgerEntry(first, `{"minimum":1}`), ledgerEntry(second, `{"minimum":1}`)}
	beside := diag.Newf(ir.SeverityInfo, diag.DegradedConstruct, ledgerPlace(first.Pointer), "kept as written beside the allOf")
	worded := ledgerKeeping(map[string]string{"minimum": "1"})
	worded.KeepAtPosition = func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
		worded.Keep(unmodeled, keys)
		return []ir.Diagnostic{beside}
	}
	unworded := ledgerKeeping(map[string]string{"minimum": "1"})
	keptBy := func(site ConjunctSite, keeping *KeptKeywordKeeping) KeptKeywordClaim {
		pendingKeep := ledgerClaim(site, "minimum", "1")
		pendingKeep.Report, pendingKeep.KeptBy = nil, keeping
		return pendingKeep
	}
	kept := ledgerKeptByKeeping("1")
	kept.Provenance = ledgerPlace(ledgerPositionPointer)
	want := ir.Unmodeled{"openapi:minimum": kept}
	claimed := []KeptKeywordClaim{ledgerClaim(first, "minimum", "1"), ledgerClaim(second, "minimum", "1")}
	plain := ledgerKeptPlain(claimed[0])
	plain.Provenance = ledgerPlace(ledgerPositionPointer)
	rows := map[string]ledgerSettleRow{}
	for order, reverse := range map[string]bool{"in order": false, "in reverse": true} {
		arrange := func(pendingKeeps ...KeptKeywordClaim) []KeptKeywordClaim {
			if reverse {
				return ledgerReversed(pendingKeeps)
			}
			return pendingKeeps
		}
		rows[order+", reported as claimed"] = ledgerSettleRow{entries: entries, pendingKeeps: arrange(claimed...),
			want: ir.Unmodeled{"openapi:minimum": plain}, reports: ledgerReportedAtPosition(claimed[0].Report...)}
		rows[order+", worded for the position"] = ledgerSettleRow{entries: entries, pendingKeeps: arrange(keptBy(first, worded), keptBy(second, worded)),
			want: want, reports: ledgerReportedAtPosition(beside)}
		rows[order+", worded alike there"] = ledgerSettleRow{entries: entries, pendingKeeps: arrange(keptBy(first, unworded), keptBy(second, unworded)),
			want: want, reports: ledgerReportedAtPosition(ledgerKeepingReport([]string{"minimum"}))}
	}
	runLedgerSettleRows(t, rows)
}

// TestSettle_AValueThePositionWritesAlikeIsKeptAsThePositionKeepsIt pins
// values compared by rendering: one an entry writes as the position does,
// member order aside, is the position's, kept as it keeps it, while a number
// spelled two ways is two values, the entry's kept whole for writing it
// otherwise.
func TestSettle_AValueThePositionWritesAlikeIsKeptAsThePositionKeepsIt(t *testing.T) {
	t.Parallel()
	position, beside := ledgerPositionSite(), ledgerEntrySite("allOf/1", WritesBeside, 1)
	entry := func(value string) KeptEntry { return ledgerEntry(beside, `{"example":`+value+`,"type":"object"}`) }
	text, object, number := ledgerClaim(position, "example", `"A"`), ledgerClaim(position, "example", `{"a":1,"b":2}`),
		ledgerClaim(position, "example", "1")
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// One value spelled alike.
		"one spelling": {
			entries: []KeptEntry{entry(`"A"`)}, pendingKeeps: []KeptKeywordClaim{text, ledgerClaim(beside, "example", `"A"`)},
			want: ir.Unmodeled{"openapi:example": ledgerKeptPlain(text)}, reports: text.Report,
		},
		// Two writings alike but for the order of their members.
		"members in another order": {
			entries: []KeptEntry{entry(`{"b":2,"a":1}`)}, pendingKeeps: []KeptKeywordClaim{object, ledgerClaim(beside, "example", `{"b":2,"a":1}`)},
			want: ir.Unmodeled{"openapi:example": ledgerKeptPlain(object)}, reports: object.Report,
		},
		// 1 and 1.0 are two values.
		"a number spelled two ways": {
			entries: []KeptEntry{entry("1.0")}, pendingKeeps: []KeptKeywordClaim{number, ledgerClaim(beside, "example", "1.0")},
			want: ir.Unmodeled{
				"openapi:example": ledgerKeptPlain(number), "openapi:allOf/1": ledgerKeptWhole(entry("1.0"), ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{number.Report[0], ledgerWholeReport(beside, []string{"example"}, ir.ReasonDegradedLowering)},
		},
	})
}

// TestSettle_AValueEveryWriterReadsIsWrittenNowhere pins a value read into
// the node and kept by no writer: it is written nowhere and reported by none,
// whether the position reads it or entries none of which stands around
// another read it alike.
func TestSettle_AValueEveryWriterReadsIsWrittenNowhere(t *testing.T) {
	t.Parallel()
	position := ledgerPositionSite()
	first, second := ledgerEntrySite("allOf/0", WritesBeside, 0), ledgerEntrySite("allOf/1", WritesBeside, 1)
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// The position alone reads it.
		"read by the position": {pendingKeeps: []KeptKeywordClaim{ledgerRead(position, "title", `"A"`)}},
		// Two entries read it alike.
		"read alike by two entries": {
			entries:      []KeptEntry{ledgerEntry(first, `{"title":"A"}`), ledgerEntry(second, `{"title":"A"}`)},
			pendingKeeps: []KeptKeywordClaim{ledgerRead(first, "title", `"A"`), ledgerRead(second, "title", `"A"`)},
		},
	})
}

// TestSettle_AValueReadIntoTheNodePartsAnotherWritersOtherwise pins a value
// the position reads: it holds its key's one value, so the principal's value
// written otherwise is kept apart under the principal's entry key, and the
// position's is written nowhere.
func TestSettle_AValueReadIntoTheNodePartsAnotherWritersOtherwise(t *testing.T) {
	t.Parallel()
	position, principal := ledgerPositionSite(), ledgerEntrySite("allOf/0", WritesLoweredFrom, 0)
	entry := ledgerEntry(principal, `{"minimum":3,"type":"string"}`)
	keepSettlement := ledgerOf([]KeptEntry{entry}, ledgerRead(position, "minimum", "1"), ledgerClaim(principal, "minimum", "3"))
	assertLedgerSettles(t, keepSettlement, ir.Unmodeled{
		"openapi:allOf/0": ledgerKeptAt(entry, `{"minimum":3}`, ir.ReasonDegradedLowering),
	}, []ir.Diagnostic{ledgerApartReport(principal, []string{"minimum"})})
}

// TestSettle_AValueAReaderWritesAlikeIsKeptWhereTheReaderStands pins a value
// one writer reads and one inside it keeps alike: it is kept by the one
// keeping it, under the key the reader's place gives, the plain key at the
// position and the reader's entry key at a wrapper.
func TestSettle_AValueAReaderWritesAlikeIsKeptWhereTheReaderStands(t *testing.T) {
	t.Parallel()
	position, wrapper, nested := ledgerPositionSite(), ledgerWrapperSite(), ledgerNestedPrincipalSite()
	principal := ledgerEntrySite("allOf/0", WritesLoweredFrom, 0)
	kept, own := ledgerClaim(principal, "minimum", "3"), ledgerClaim(position, "example", `{"a":0}`)
	wrapperEntry := ledgerEntry(wrapper, `{"allOf":[{"example":{"a":1,"b":2}}],"example":{"a":1,"b":2}}`)
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// The position reads what the principal keeps alike.
		"the position reading": {
			entries:      []KeptEntry{ledgerEntry(principal, `{"minimum":3,"type":"string"}`)},
			pendingKeeps: []KeptKeywordClaim{ledgerRead(position, "minimum", "3"), kept},
			want:         ir.Unmodeled{"openapi:minimum": ledgerKeptPlain(kept)}, reports: kept.Report,
		},
		// A wrapper reads what the principal inside it keeps alike, the position otherwise.
		"a wrapper reading": {
			entries: []KeptEntry{wrapperEntry, ledgerEntry(nested, `{"example":{"a":1,"b":2}}`)},
			pendingKeeps: []KeptKeywordClaim{
				own, ledgerRead(wrapper, "example", `{"a":1,"b":2}`), ledgerClaim(nested, "example", `{"a":1,"b":2}`),
			},
			want: ir.Unmodeled{
				"openapi:example": ledgerKeptPlain(own),
				"openapi:allOf/0": ledgerKeptAt(wrapperEntry, `{"example":{"a":1,"b":2}}`, ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{own.Report[0], ledgerApartReport(wrapper, []string{"example"})},
		},
	})
}

// TestSettle_AValueKeptApartIsSpelledAsTheEntryHoldingItWritesIt pins the
// object an entry key holds apart: each keyword as the entry holding it is
// written, where its JSON writes the keyword, else as pending, for the
// entry's own pending keep and for one it holds for a writer inside it.
func TestSettle_AValueKeptApartIsSpelledAsTheEntryHoldingItWritesIt(t *testing.T) {
	t.Parallel()
	position, principal := ledgerPositionSite(), ledgerEntrySite("allOf/0", WritesLoweredFrom, 0)
	wrapper, nested := ledgerWrapperSite(), ledgerNestedPrincipalSite()
	own := ledgerClaim(position, "example", `{"a":0}`)
	spelled, unwritten := ledgerEntry(principal, `{"example":{"b":2,"a":1},"type":"string"}`), ledgerEntry(principal, `{"type":"string"}`)
	wrapperEntry := ledgerEntry(wrapper, `{"allOf":[{"example":{"a":1,"b":2}}],"example":{"b":2,"a":1}}`)
	claimed := ledgerClaim(principal, "example", `{"a":1,"b":2}`)
	ownReports := []ir.Diagnostic{own.Report[0], ledgerApartReport(principal, []string{"example"})}
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// The entry's JSON spells the keyword's members in another order.
		"the entry writing it": {
			entries: []KeptEntry{spelled}, pendingKeeps: []KeptKeywordClaim{own, claimed},
			want: ir.Unmodeled{
				"openapi:example": ledgerKeptPlain(own),
				"openapi:allOf/0": ledgerKeptAt(spelled, `{"example":{"b":2,"a":1}}`, ir.ReasonDegradedLowering),
			},
			reports: ownReports,
		},
		// The entry's JSON writes no such keyword.
		"the entry writing it not": {
			entries: []KeptEntry{unwritten}, pendingKeeps: []KeptKeywordClaim{own, claimed},
			want: ir.Unmodeled{
				"openapi:example": ledgerKeptPlain(own),
				"openapi:allOf/0": ledgerKeptAt(unwritten, `{"example":{"a":1,"b":2}}`, ir.ReasonDegradedLowering),
			},
			reports: ownReports,
		},
		// A wrapper reading the keyword holds what the principal inside it keeps alike.
		"a wrapper holding it for the principal": {
			entries: []KeptEntry{wrapperEntry, ledgerEntry(nested, `{"example":{"a":1,"b":2}}`)},
			pendingKeeps: []KeptKeywordClaim{
				own, ledgerRead(wrapper, "example", `{"b":2,"a":1}`), ledgerClaim(nested, "example", `{"a":1,"b":2}`),
			},
			want: ir.Unmodeled{
				"openapi:example": ledgerKeptPlain(own),
				"openapi:allOf/0": ledgerKeptAt(wrapperEntry, `{"example":{"b":2,"a":1}}`, ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{own.Report[0], ledgerApartReport(wrapper, []string{"example"})},
		},
	})
}

// TestSettle_AnEntryBesideWritingAKeywordOtherwiseIsKeptWhole pins an entry
// nothing lowers from that keeps a keyword another writer writes otherwise,
// the position kept or read: it is kept whole under its key, reported by its
// entry's report, the position's value standing; one only a kept value parts
// is kept whole against the position's kept value.
func TestSettle_AnEntryBesideWritingAKeywordOtherwiseIsKeptWhole(t *testing.T) {
	t.Parallel()
	position, beside := ledgerPositionSite(), ledgerEntrySite("allOf/1", WritesBeside, 1)
	entry := ledgerEntry(beside, `{"minimum":2,"properties":{"id":{}}}`)
	againstKept := entry
	againstKept.AgainstKept = true
	kept, read, besides := ledgerClaim(position, "minimum", "1"), ledgerRead(position, "minimum", "1"), ledgerClaim(beside, "minimum", "2")
	whole := ledgerKeptWhole(entry, ir.ReasonDegradedLowering)
	wholeReport := ledgerWholeReport(beside, []string{"minimum"}, ir.ReasonDegradedLowering)
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// The position keeps its value.
		"a value kept otherwise": {
			entries: []KeptEntry{entry}, pendingKeeps: []KeptKeywordClaim{kept, besides},
			want:    ir.Unmodeled{"openapi:minimum": ledgerKeptPlain(kept), "openapi:allOf/1": whole},
			reports: []ir.Diagnostic{kept.Report[0], wholeReport},
		},
		// The position reads its value into the node.
		"a value read otherwise": {
			entries: []KeptEntry{entry}, pendingKeeps: []KeptKeywordClaim{read, besides},
			want: ir.Unmodeled{"openapi:allOf/1": whole}, reports: []ir.Diagnostic{wholeReport},
		},
		// An entry measured only against what is kept, the position keeping its value.
		"against kept, a value kept otherwise": {
			entries: []KeptEntry{againstKept}, pendingKeeps: []KeptKeywordClaim{kept, besides},
			want:    ir.Unmodeled{"openapi:minimum": ledgerKeptPlain(kept), "openapi:allOf/1": whole},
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
	position, beside := ledgerPositionSite(), ledgerEntrySite("allOf/1", WritesBeside, 1)
	entry, unheld := ledgerEntry(beside, `{"minimum":2,"properties":{"id":{}}}`), ledgerEntry(beside, "")
	againstKept, causeUnheld := entry, unheld
	againstKept.AgainstKept, causeUnheld.KeptWhole = true, true
	kept, besides := ledgerClaim(position, "minimum", "1"), ledgerClaim(beside, "minimum", "2")
	folded := besides
	folded.Source = KeptByFold{}
	apart := []ir.Diagnostic{kept.Report[0], ledgerApartReport(beside, []string{"minimum"})}
	keptAndApart := func(entry KeptEntry) ir.Unmodeled {
		return ir.Unmodeled{
			"openapi:minimum": ledgerKeptPlain(kept), "openapi:allOf/1": ledgerKeptAt(entry, `{"minimum":2}`, ir.ReasonDegradedLowering),
		}
	}
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// Measured only against what is kept, beside a value the position reads.
		"against kept, a value read otherwise": {
			entries: []KeptEntry{againstKept}, pendingKeeps: []KeptKeywordClaim{ledgerRead(position, "minimum", "1"), besides},
			want:    ir.Unmodeled{"openapi:allOf/1": ledgerKeptAt(entry, `{"minimum":2}`, ir.ReasonDegradedLowering)},
			reports: apart[1:],
		},
		// No JSON holds the entry whole.
		"no JSON holding the entry": {
			entries: []KeptEntry{unheld}, pendingKeeps: []KeptKeywordClaim{kept, besides}, want: keptAndApart(unheld), reports: apart,
		},
		// Kept whole for a cause, but no JSON holds it.
		"kept whole for a cause no JSON holds": {
			entries: []KeptEntry{causeUnheld}, pendingKeeps: []KeptKeywordClaim{kept, besides}, want: keptAndApart(causeUnheld), reports: apart,
		},
		// A folding entry writes what every conjunct agrees on.
		"a folding entry": {
			entries: []KeptEntry{entry}, pendingKeeps: []KeptKeywordClaim{kept, folded}, want: keptAndApart(entry), reports: apart,
		},
	})
}

// TestSettle_EntriesNoneAroundAnotherWritingOneValueOtherwiseKeepItEachUnderItsKey
// pins two entries nothing lowers from and no JSON holds, writing one value
// otherwise than the position: each keeps it under its own entry key with its
// report, as Settle says of each writer but the outermost.
func TestSettle_EntriesNoneAroundAnotherWritingOneValueOtherwiseKeepItEachUnderItsKey(t *testing.T) {
	t.Parallel()
	position := ledgerPositionSite()
	first, second := ledgerEntrySite("allOf/1", WritesBeside, 1), ledgerEntrySite("allOf/2", WritesBeside, 2)
	firstEntry, secondEntry := ledgerEntry(first, ""), ledgerEntry(second, "")
	kept := ledgerClaim(position, "minimum", "1")
	keepSettlement := ledgerOf([]KeptEntry{firstEntry, secondEntry}, kept, ledgerClaim(first, "minimum", "2"), ledgerClaim(second, "minimum", "2"))
	assertLedgerSettles(t, keepSettlement, ir.Unmodeled{
		"openapi:minimum": ledgerKeptPlain(kept),
		"openapi:allOf/1": ledgerKeptAt(firstEntry, `{"minimum":2}`, ir.ReasonDegradedLowering),
		"openapi:allOf/2": ledgerKeptAt(secondEntry, `{"minimum":2}`, ir.ReasonDegradedLowering),
	}, []ir.Diagnostic{
		kept.Report[0], ledgerApartReport(first, []string{"minimum"}), ledgerApartReport(second, []string{"minimum"}),
	})
}

// TestSettle_AnEntryKeptWholeForACauseWritesNoKeywordForAnother pins an entry
// kept whole for a cause read before lowering: it holds what it writes, and
// another entry's value of the same keyword, alike or otherwise, is that
// entry's, kept at its keyword as it pending keeps it.
func TestSettle_AnEntryKeptWholeForACauseWritesNoKeywordForAnother(t *testing.T) {
	t.Parallel()
	cause, other := ledgerEntrySite("allOf/0", WritesBeside, 0), ledgerEntrySite("allOf/1", WritesBeside, 1)
	whole := ledgerEntry(cause, `{"title":"A","unevaluatedProperties":false}`)
	whole.KeptWhole = true
	causes := ledgerClaim(cause, "title", `"A"`)
	alike, otherwise := ledgerClaim(other, "title", `"A"`), ledgerClaim(other, "title", `"B"`)
	wholeReport := ledgerWholeReport(cause, []string{"title"}, ir.ReasonDegradedLowering)
	keptWhole := ledgerKeptWhole(whole, ir.ReasonDegradedLowering)
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// The other entry writes it alike.
		"another entry writing it alike": {
			entries: []KeptEntry{whole, ledgerEntry(other, `{"title":"A"}`)}, pendingKeeps: []KeptKeywordClaim{causes, alike},
			want:    ir.Unmodeled{"openapi:allOf/0": keptWhole, "openapi:title": ledgerKeptPlain(alike)},
			reports: []ir.Diagnostic{wholeReport, alike.Report[0]},
		},
		// The other entry writes it otherwise.
		"another entry writing it otherwise": {
			entries: []KeptEntry{whole, ledgerEntry(other, `{"title":"B"}`)}, pendingKeeps: []KeptKeywordClaim{causes, otherwise},
			want:    ir.Unmodeled{"openapi:allOf/0": keptWhole, "openapi:title": ledgerKeptPlain(otherwise)},
			reports: []ir.Diagnostic{wholeReport, otherwise.Report[0]},
		},
	})
}

// TestSettle_APromotedKeyAnEntryKeptWholeWritesIsKeptBesideIt pins a key the
// promotion policy reads, kept at every writer: an entry kept whole that
// alone writes it keeps it beside the whole entry too, reasoned apart from
// it, while one another writer writes is that writer's, the whole entry
// holding its own.
func TestSettle_APromotedKeyAnEntryKeptWholeWritesIsKeptBesideIt(t *testing.T) {
	t.Parallel()
	position, beside := ledgerPositionSite(), ledgerEntrySite("allOf/0", WritesBeside, 0)
	whole := ledgerEntry(beside, `{"unevaluatedProperties":false,"x-promoted":"a"}`)
	whole.KeptWhole = true
	unevaluated := ledgerClaim(beside, "unevaluatedProperties", "false")
	unevaluated.Reason = ir.ReasonValidationOnly
	promoted, positions := ledgerClaim(beside, "x-promoted", `"a"`), ledgerClaim(position, "x-promoted", `"b"`)
	promoted.Reason, positions.Reason = ir.ReasonVendorExtension, ir.ReasonVendorExtension
	promoted.KeptAtEveryConjunctSite, positions.KeptAtEveryConjunctSite = true, true
	keptWhole := ledgerKeptWhole(whole, ir.ReasonValidationOnly)
	wholeReport := ledgerWholeReport(beside, []string{"unevaluatedProperties"}, ir.ReasonValidationOnly)
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// The entry alone writes the key.
		"written by the entry alone": {
			entries: []KeptEntry{whole}, pendingKeeps: []KeptKeywordClaim{unevaluated, promoted},
			want:    ir.Unmodeled{"openapi:allOf/0": keptWhole, "openapi:x-promoted": ledgerKeptPlain(promoted)},
			reports: []ir.Diagnostic{wholeReport, promoted.Report[0]},
		},
		// The position writes the key otherwise.
		"written by the position too": {
			entries: []KeptEntry{whole}, pendingKeeps: []KeptKeywordClaim{positions, unevaluated, promoted},
			want:    ir.Unmodeled{"openapi:allOf/0": keptWhole, "openapi:x-promoted": ledgerKeptPlain(positions)},
			reports: []ir.Diagnostic{positions.Report[0], wholeReport},
		},
	})
}

// TestSettle_APrincipalKeptWholeHoldsTheOneWritingOfWhatItWrites pins a
// principal kept whole: what the position writes alike is that one writing,
// kept inside the whole entry alone, but a promoted key; what the position
// writes otherwise, or the principal does not write, stays the position's.
func TestSettle_APrincipalKeptWholeHoldsTheOneWritingOfWhatItWrites(t *testing.T) {
	t.Parallel()
	position, principal := ledgerPositionSite(), ledgerEntrySite("allOf/0", WritesLoweredFrom, 0)
	whole := ledgerEntry(principal, `{"title":"A","type":"string","unevaluatedItems":false}`)
	whole.KeptWhole = true
	keptWhole := ledgerKeptWhole(whole, ir.ReasonDegradedLowering)
	wholeReport := ledgerWholeReport(principal, []string{"title"}, ir.ReasonDegradedLowering)
	principals := ledgerClaim(principal, "title", `"A"`)
	alike, otherwise := ledgerClaim(position, "title", `"A"`), ledgerClaim(position, "title", `"B"`)
	promoted, description := alike, ledgerClaim(position, "description", `"D"`)
	promoted.KeptAtEveryConjunctSite = true
	besideWhole := func(pendingKeep KeptKeywordClaim) ledgerSettleRow {
		return ledgerSettleRow{
			entries: []KeptEntry{whole}, pendingKeeps: []KeptKeywordClaim{pendingKeep, principals},
			want:    ir.Unmodeled{pendingKeep.Key: ledgerKeptPlain(pendingKeep), "openapi:allOf/0": keptWhole},
			reports: []ir.Diagnostic{pendingKeep.Report[0], wholeReport},
		}
	}
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// The position writes the title alike.
		"written alike": {
			entries: []KeptEntry{whole}, pendingKeeps: []KeptKeywordClaim{alike, principals},
			want: ir.Unmodeled{"openapi:allOf/0": keptWhole}, reports: []ir.Diagnostic{wholeReport},
		},
		// The position reads the title alike.
		"read alike": {
			entries: []KeptEntry{whole}, pendingKeeps: []KeptKeywordClaim{ledgerRead(position, "title", `"A"`), principals},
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

// TestSettle_AWriterInsideAnEntryKeptWholeWritesNothingOfItsOwn pins a
// principal inside a wrapper kept whole: what it keeps is kept inside the
// wrapper alone, named by the wrapper's report only as the wrapper writes it,
// and the principal draws no report but the one it gives where kept.
func TestSettle_AWriterInsideAnEntryKeptWholeWritesNothingOfItsOwn(t *testing.T) {
	t.Parallel()
	wrapper, nested := ledgerWrapperSite(), ledgerNestedPrincipalSite()
	principal := `{"contentMediaType":"text/plain","minimum":3,"type":"string"}`
	wrapperEntry := ledgerEntry(wrapper, `{"allOf":[`+principal+`],"x-w":1}`)
	wrapperEntry.KeptWhole = true
	extension := ledgerClaim(wrapper, "x-w", "1")
	extension.Reason = ir.ReasonVendorExtension
	content := ledgerClaim(nested, "contentMediaType", `"text/plain"`)
	content.Source = KeptByBuild{}
	keepSettlement := ledgerOf([]KeptEntry{wrapperEntry, ledgerEntry(nested, principal)},
		extension, ledgerClaim(nested, "minimum", "3"), content)
	assertLedgerSettles(t, keepSettlement, ir.Unmodeled{
		"openapi:allOf/0": ledgerKeptWhole(wrapperEntry, ir.ReasonVendorExtension),
	}, []ir.Diagnostic{ledgerWholeReport(wrapper, []string{"x-w"}, ir.ReasonVendorExtension), content.Report[0]})
}

// TestSettle_AnEntryKeptWholeTakesTheReasonItsKeywordsShare pins the reason of
// an entry kept whole: the one its kept keywords share, else
// degraded_lowering, what its fold keeps typed as any entry's is and so
// reading no reason, and its report naming every keyword it holds.
func TestSettle_AnEntryKeptWholeTakesTheReasonItsKeywordsShare(t *testing.T) {
	t.Parallel()
	beside := ledgerEntrySite("allOf/1", WritesBeside, 1)
	entry := ledgerEntry(beside, `{"contentMediaType":"text/plain","if":{},"unevaluatedProperties":false,"x-a":1}`)
	entry.KeptWhole = true
	withReason := func(keyword, value string, reason ir.UnmodeledReason) KeptKeywordClaim {
		pendingKeep := ledgerClaim(beside, keyword, value)
		pendingKeep.Reason = reason
		return pendingKeep
	}
	unevaluated, conditional := withReason("unevaluatedProperties", "false", ir.ReasonValidationOnly), withReason("if", "{}", ir.ReasonValidationOnly)
	content, folded := withReason("contentMediaType", `"text/plain"`, ir.ReasonNoIRHome), withReason("x-a", "1", ir.ReasonVendorExtension)
	folded.Source = KeptByFold{}
	row := func(reason ir.UnmodeledReason, held []string, pendingKeeps ...KeptKeywordClaim) ledgerSettleRow {
		return ledgerSettleRow{
			entries: []KeptEntry{entry}, pendingKeeps: pendingKeeps, want: ir.Unmodeled{"openapi:allOf/1": ledgerKeptWhole(entry, reason)},
			reports: []ir.Diagnostic{ledgerWholeReport(beside, held, reason)},
		}
	}
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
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

// TestSettle_AKeywordReportedWhereKeptIsNamedByItsOwnReport pins a pending keep whose
// chosen writing reports it wherever it is kept: its report is drawn there, after the
// entry's, which names it neither kept whole nor kept apart, while its reason
// counts as any kept keyword's.
func TestSettle_AKeywordReportedWhereKeptIsNamedByItsOwnReport(t *testing.T) {
	t.Parallel()
	position := ledgerPositionSite()
	beside, principal := ledgerEntrySite("allOf/1", WritesBeside, 1), ledgerEntrySite("allOf/0", WritesLoweredFrom, 0)
	whole := ledgerEntry(beside, `{"contentMediaType":"text/plain","unevaluatedProperties":false}`)
	whole.KeptWhole = true
	apart := ledgerEntry(principal, `{"contentMediaType":"text/plain","type":"string","x-a":1}`)
	unevaluated := ledgerClaim(beside, "unevaluatedProperties", "false")
	unevaluated.Reason = ir.ReasonValidationOnly
	wholeContent, apartContent := ledgerClaim(beside, "contentMediaType", `"text/plain"`), ledgerClaim(principal, "contentMediaType", `"text/plain"`)
	wholeContent.Source, apartContent.Source = KeptByBuild{}, KeptByBuild{}
	ownContent, ownExtension := ledgerClaim(position, "contentMediaType", `"text/html"`), ledgerClaim(position, "x-a", "2")
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// Kept inside an entry kept whole.
		"kept whole": {
			entries: []KeptEntry{whole}, pendingKeeps: []KeptKeywordClaim{unevaluated, wholeContent},
			want: ir.Unmodeled{"openapi:allOf/1": ledgerKeptWhole(whole, ir.ReasonDegradedLowering)},
			reports: []ir.Diagnostic{
				ledgerWholeReport(beside, []string{"unevaluatedProperties"}, ir.ReasonDegradedLowering), wholeContent.Report[0],
			},
		},
		// Kept apart under the principal's entry key.
		"kept apart": {
			entries:      []KeptEntry{apart},
			pendingKeeps: []KeptKeywordClaim{ownContent, ownExtension, apartContent, ledgerClaim(principal, "x-a", "1")},
			want: ir.Unmodeled{
				"openapi:contentMediaType": ledgerKeptPlain(ownContent), "openapi:x-a": ledgerKeptPlain(ownExtension),
				"openapi:allOf/0": ledgerKeptAt(apart, `{"contentMediaType":"text/plain","x-a":1}`, ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{
				ownContent.Report[0], ownExtension.Report[0], ledgerApartReport(principal, []string{"x-a"}), apartContent.Report[0],
			},
		},
	})
}

// TestSettle_KeywordsKeptApartTakeTheReasonTheyShare pins the reason of the
// object an entry key holds apart: the one its keywords share, else
// degraded_lowering, the keywords written in the order the entry writes them.
func TestSettle_KeywordsKeptApartTakeTheReasonTheyShare(t *testing.T) {
	t.Parallel()
	position, principal := ledgerPositionSite(), ledgerEntrySite("allOf/0", WritesLoweredFrom, 0)
	entry := ledgerEntry(principal, `{"x-a":1,"minimum":3,"type":"string"}`)
	ownMinimum, ownExtension := ledgerClaim(position, "minimum", "1"), ledgerClaim(position, "x-a", "2")
	minimum := ledgerClaim(principal, "minimum", "3")
	minimum.Reason = ir.ReasonNoIRHome
	row := func(extensionReason, reason ir.UnmodeledReason) ledgerSettleRow {
		extension := ledgerClaim(principal, "x-a", "1")
		extension.Reason = extensionReason
		return ledgerSettleRow{
			entries: []KeptEntry{entry}, pendingKeeps: []KeptKeywordClaim{ownMinimum, ownExtension, minimum, extension},
			want: ir.Unmodeled{
				"openapi:minimum": ledgerKeptPlain(ownMinimum), "openapi:x-a": ledgerKeptPlain(ownExtension),
				"openapi:allOf/0": ledgerKeptAt(entry, `{"x-a":1,"minimum":3}`, reason),
			},
			reports: []ir.Diagnostic{ownMinimum.Report[0], ownExtension.Report[0], ledgerApartReport(principal, []string{"x-a", "minimum"})},
		}
	}
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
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
	position, principal := ledgerPositionSite(), ledgerEntrySite("allOf/0", WritesLoweredFrom, 0)
	written := `{"x-f":1,"x-e":1,"x-d":1,"x-c":1,"x-b":1,"x-a":1,"type":"string"}`
	entry := ledgerEntry(principal, written)
	keepSettlement := ledgerOf([]KeptEntry{entry})
	keywords := []string{"x-a", "x-b", "x-c", "x-d", "x-e", "x-f"}
	reports := make([]ir.Diagnostic, 0, len(keywords)+4)
	for _, keyword := range keywords {
		keepSettlement.Add(ledgerClaim(position, keyword, "0"))
		reports = append(reports, ledgerClaimReport(position, keyword))
	}
	keeping := ledgerKeeping(nil)
	kept, keptToo := ledgerClaim(principal, "x-b", "1"), ledgerClaim(principal, "x-c", "1")
	kept.KeptBy, keptToo.KeptBy = keeping, keeping
	reportedWhereKept := ledgerClaim(principal, "x-f", "1")
	reportedWhereKept.Source = KeptByBuild{}
	for _, pendingKeep := range []KeptKeywordClaim{ledgerClaim(principal, "x-a", "1"), kept, keptToo, ledgerClaim(principal, "x-e", "1"), reportedWhereKept} {
		keepSettlement.Add(pendingKeep)
	}
	var reading KeptKeywordClaims
	reading.Add(ledgerClaim(principal, "x-d", "1"))
	reading.AsOneReading()
	keepSettlement.AddAll(reading)
	want := ir.Unmodeled{"openapi:allOf/0": ledgerKeptAt(entry, `{"x-f":1,"x-e":1,"x-d":1,"x-c":1,"x-b":1,"x-a":1}`, ir.ReasonDegradedLowering)}
	for _, keyword := range keywords {
		want["openapi:"+keyword] = ledgerKeptPlain(ledgerClaim(position, keyword, "0"))
	}
	reports = append(reports,
		ledgerApartReport(principal, []string{"x-e", "x-a"}), ledgerApartReport(principal, []string{"x-c", "x-b"}),
		ledgerApartReport(principal, []string{"x-d"}), reportedWhereKept.Report[0])
	assertLedgerSettles(t, keepSettlement, want, reports)
}

// ledgerReportsAs is the record of the entry site writes, whole as JSON,
// whose reports, kept whole or apart, name label and what they hold.
func ledgerReportsAs(site ConjunctSite, whole, label string) KeptEntry {
	entry := ledgerEntry(site, whole)
	entry.ReportWhole = func(held []string, _ ir.UnmodeledReason) []ir.Diagnostic {
		return []ir.Diagnostic{ledgerLabelledReport(site, label+" whole", held)}
	}
	entry.ReportApart = func(apart []string) []ir.Diagnostic {
		return []ir.Diagnostic{ledgerLabelledReport(site, label+" apart", apart)}
	}
	return entry
}

// ledgerLabelledReport is the report ledgerReportsAs draws at site.
func ledgerLabelledReport(site ConjunctSite, label string, keywords []string) ir.Diagnostic {
	return diag.Newf(ir.SeverityInfo, diag.DegradedConstruct, ledgerPlace(site.Pointer), "%s: %q", label, keywords)
}

// TestSettle_ALaterRecordOfAnEntryCompletesTheFirst pins two records of one
// entry: the later completes the earlier, kept whole and measured only against
// what is kept where either says, its JSON where the earlier holds none, and
// each report it gives replacing the earlier's.
func TestSettle_ALaterRecordOfAnEntryCompletesTheFirst(t *testing.T) {
	t.Parallel()
	position, beside := ledgerPositionSite(), ledgerEntrySite("allOf/1", WritesBeside, 1)
	written, other := `{"title":"A","type":"object"}`, `{"title":"A","type":"string"}`
	bare := KeptEntry{Site: beside, Provenance: ledgerPlace(beside.Pointer)}
	cause, later, laterWhole, against := ledgerReportsAs(beside, written, "first"), ledgerReportsAs(beside, written, "second"), bare, bare
	cause.KeptWhole, later.KeptWhole, laterWhole.Whole, against.AgainstKept = true, true, ledgerJSON(other), true
	unheld, unheldLater := ledgerReportsAs(beside, "", "first"), ledgerReportsAs(beside, "", "second")
	title, ownTitle := ledgerClaim(beside, "title", `"A"`), ledgerClaim(position, "title", `"B"`)
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// The later record holds the JSON and the cause, and gives the report.
		"kept whole where the later says": {
			entries: []KeptEntry{unheld, later}, pendingKeeps: []KeptKeywordClaim{title},
			want:    ir.Unmodeled{"openapi:allOf/1": ledgerKeptWhole(later, ir.ReasonDegradedLowering)},
			reports: []ir.Diagnostic{ledgerLabelledReport(beside, "second whole", []string{"title"})},
		},
		// The earlier record holds the JSON, the cause and the report.
		"the earlier JSON and report standing": {
			entries: []KeptEntry{cause, laterWhole}, pendingKeeps: []KeptKeywordClaim{title},
			want:    ir.Unmodeled{"openapi:allOf/1": ledgerKeptWhole(cause, ir.ReasonDegradedLowering)},
			reports: []ir.Diagnostic{ledgerLabelledReport(beside, "first whole", []string{"title"})},
		},
		// The later record says the entry is measured only against what is kept.
		"against kept where the later says": {
			entries:      []KeptEntry{ledgerReportsAs(beside, written, "first"), against},
			pendingKeeps: []KeptKeywordClaim{ledgerRead(position, "title", `"B"`), title},
			want:         ir.Unmodeled{"openapi:allOf/1": ledgerKeptAt(cause, `{"title":"A"}`, ir.ReasonDegradedLowering)},
			reports:      []ir.Diagnostic{ledgerLabelledReport(beside, "first apart", []string{"title"})},
		},
		// Both records give a report of what the entry keeps apart.
		"the later apart report": {
			entries: []KeptEntry{unheld, unheldLater}, pendingKeeps: []KeptKeywordClaim{ownTitle, title},
			want: ir.Unmodeled{
				"openapi:title": ledgerKeptPlain(ownTitle), "openapi:allOf/1": ledgerKeptAt(unheld, `{"title":"A"}`, ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{ownTitle.Report[0], ledgerLabelledReport(beside, "second apart", []string{"title"})},
		},
	})
}

// TestSettle_ALaterRecordsDroppedReportsAreTheEntrys pins a later record of
// one entry made in a pending keeps whose reports are dropped: the entry takes the
// later record's dropping, so what it keeps apart is reported by no one.
func TestSettle_ALaterRecordsDroppedReportsAreTheEntrys(t *testing.T) {
	t.Parallel()
	position, beside := ledgerPositionSite(), ledgerEntrySite("allOf/1", WritesBeside, 1)
	earlier := ledgerReportsAs(beside, "", "first")
	ownTitle := ledgerClaim(position, "title", `"B"`)
	keepSettlement := ledgerOf([]KeptEntry{earlier}, ownTitle, ledgerClaim(beside, "title", `"A"`))
	later := ledgerOf([]KeptEntry{ledgerReportsAs(beside, "", "second")})
	later.DropReports(func(ir.Diagnostic) bool { return true })
	keepSettlement.AddAll(*later)
	assertLedgerSettles(t, keepSettlement, ir.Unmodeled{
		"openapi:title": ledgerKeptPlain(ownTitle), "openapi:allOf/1": ledgerKeptAt(earlier, `{"title":"A"}`, ir.ReasonDegradedLowering),
	}, ownTitle.Report)
}

// TestSettle_AValueNoJSONHoldsIsRefusedAsWrittenFlat pins a pending keep written as a
// node no JSON holds: it is kept nowhere, refused as written flat, by its
// chosen writing where a keeping keeps it, its reports drawn where they would be, and
// alike to nothing, so another entry's value is kept under the key.
func TestSettle_AValueNoJSONHoldsIsRefusedAsWrittenFlat(t *testing.T) {
	t.Parallel()
	position, beside := ledgerPositionSite(), ledgerEntrySite("allOf/1", WritesBeside, 1)
	invalid := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "\xff"}
	refused := KeptKeywordClaim{
		Key: "openapi:title", Keyword: "title", Written: invalid, Reason: ir.ReasonDegradedLowering,
		Report: []ir.Diagnostic{ledgerClaimReport(position, "title")}, Provenance: ledgerPlace(ledgerKeywordPointer(position, "title")),
		WrittenBy: position,
	}
	keptBy := refused
	keptBy.KeptBy = ledgerKeeping(nil)
	besides := ledgerClaim(beside, "title", `"A"`)
	entries := []KeptEntry{ledgerEntry(beside, "")}
	want := ir.Unmodeled{"openapi:title": ledgerKeptPlain(besides)}
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// A pending keep no keeping keeps.
		"kept as claimed": {
			entries: entries, pendingKeeps: []KeptKeywordClaim{refused, besides}, want: want,
			reports: []ir.Diagnostic{refused.Report[0], besides.Report[0]},
		},
		// A pending keep a keeping keeps.
		"kept by a keeping": {
			entries: entries, pendingKeeps: []KeptKeywordClaim{keptBy, besides}, want: want,
			reports: []ir.Diagnostic{ledgerKeepingReport([]string{"title"}), besides.Report[0]},
		},
	})
}

// TestSettle_AValueWrittenAsANodeIsComparedAsItRenders pins a pending keep written as
// a node: it is compared with the other writers' values as the node renders,
// so the principal's value written alike is that one writing and one
// otherwise is kept apart, the position's kept by its keeping.
func TestSettle_AValueWrittenAsANodeIsComparedAsItRenders(t *testing.T) {
	t.Parallel()
	position, principal := ledgerPositionSite(), ledgerEntrySite("allOf/0", WritesLoweredFrom, 0)
	node := KeptKeywordClaim{
		Key: "openapi:minimum", Keyword: "minimum", Written: &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "3"},
		Reason: ir.ReasonDegradedLowering, KeptBy: ledgerKeeping(map[string]string{"minimum": "3"}),
		Provenance: ledgerPlace(ledgerKeywordPointer(position, "minimum")), WrittenBy: position,
	}
	otherwise := ledgerEntry(principal, `{"minimum":4,"type":"string"}`)
	keepingReport := ledgerKeepingReport([]string{"minimum"})
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// The principal writes the value the node renders to.
		"written alike": {
			entries:      []KeptEntry{ledgerEntry(principal, `{"minimum":3,"type":"string"}`)},
			pendingKeeps: []KeptKeywordClaim{node, ledgerClaim(principal, "minimum", "3")},
			want:         ir.Unmodeled{"openapi:minimum": ledgerKeptByKeeping("3")}, reports: []ir.Diagnostic{keepingReport},
		},
		// The principal writes another value.
		"written otherwise": {
			entries: []KeptEntry{otherwise}, pendingKeeps: []KeptKeywordClaim{node, ledgerClaim(principal, "minimum", "4")},
			want: ir.Unmodeled{
				"openapi:minimum": ledgerKeptByKeeping("3"), "openapi:allOf/0": ledgerKeptAt(otherwise, `{"minimum":4}`, ir.ReasonDegradedLowering),
			},
			reports: []ir.Diagnostic{keepingReport, ledgerApartReport(principal, []string{"minimum"})},
		},
	})
}

// ledgerFlag is site's boolean exclusiveMinimum, value as JSON, which modifies
// the minimum it settles with.
func ledgerFlag(site ConjunctSite, value string) KeptKeywordClaim {
	pendingKeep := ledgerClaim(site, "exclusiveMinimum", value)
	pendingKeep.Modifies = "openapi:minimum"
	return pendingKeep
}

// TestSettle_ABoundAndItsFlagSettleAsOneUnit pins a boolean exclusive flag
// settling with the bound it modifies: a flag otherwise parts the bound
// written alike, both kept apart in the order the entry writes them; one
// alike keeps nothing apart; and a bound the entry reads is written nowhere.
func TestSettle_ABoundAndItsFlagSettleAsOneUnit(t *testing.T) {
	t.Parallel()
	position, principal := ledgerPositionSite(), ledgerEntrySite("allOf/0", WritesLoweredFrom, 0)
	minimum, flag := ledgerClaim(position, "minimum", "1"), ledgerFlag(position, "true")
	own := ir.Unmodeled{"openapi:minimum": ledgerKeptPlain(minimum), "openapi:exclusiveMinimum": ledgerKeptPlain(flag)}
	otherwise := ledgerEntry(principal, `{"exclusiveMinimum":false,"minimum":1,"type":"number"}`)
	withApart := func(value string) ir.Unmodeled {
		out := ir.Unmodeled{"openapi:allOf/0": ledgerKeptAt(otherwise, value, ir.ReasonDegradedLowering)}
		maps.Copy(out, own)
		return out
	}
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// The principal writes the bound alike and the flag otherwise.
		"a flag otherwise": {
			entries:      []KeptEntry{otherwise},
			pendingKeeps: []KeptKeywordClaim{minimum, flag, ledgerClaim(principal, "minimum", "1"), ledgerFlag(principal, "false")},
			want:         withApart(`{"exclusiveMinimum":false,"minimum":1}`),
			reports:      []ir.Diagnostic{minimum.Report[0], flag.Report[0], ledgerApartReport(principal, []string{"exclusiveMinimum", "minimum"})},
		},
		// The principal writes both alike.
		"a flag alike": {
			entries:      []KeptEntry{ledgerEntry(principal, `{"exclusiveMinimum":true,"minimum":1,"type":"number"}`)},
			pendingKeeps: []KeptKeywordClaim{minimum, flag, ledgerClaim(principal, "minimum", "1"), ledgerFlag(principal, "true")},
			want:         own, reports: []ir.Diagnostic{minimum.Report[0], flag.Report[0]},
		},
		// The principal reads its bound and keeps its flag otherwise.
		"a bound read": {
			entries:      []KeptEntry{otherwise},
			pendingKeeps: []KeptKeywordClaim{minimum, flag, ledgerRead(principal, "minimum", "3"), ledgerFlag(principal, "false")},
			want:         withApart(`{"exclusiveMinimum":false}`),
			reports:      []ir.Diagnostic{minimum.Report[0], flag.Report[0], ledgerApartReport(principal, []string{"exclusiveMinimum"})},
		},
	})
}

// TestSettle_AWriterReadingAndKeepingOneKeyKeepsIt pins one writer reading and
// keeping one key, in either order: what it keeps stands for what it reads, so
// its value otherwise is kept apart, and its second pending keep of the key adds
// nothing.
func TestSettle_AWriterReadingAndKeepingOneKeyKeepsIt(t *testing.T) {
	t.Parallel()
	position, principal := ledgerPositionSite(), ledgerEntrySite("allOf/0", WritesLoweredFrom, 0)
	entry := ledgerEntry(principal, `{"minimum":3,"type":"string"}`)
	own, read, kept := ledgerClaim(position, "minimum", "1"), ledgerRead(principal, "minimum", "3"), ledgerClaim(principal, "minimum", "3")
	want := ir.Unmodeled{
		"openapi:minimum": ledgerKeptPlain(own), "openapi:allOf/0": ledgerKeptAt(entry, `{"minimum":3}`, ir.ReasonDegradedLowering),
	}
	reports := []ir.Diagnostic{own.Report[0], ledgerApartReport(principal, []string{"minimum"})}
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// The writer reads the key, then keeps it.
		"read, then kept": {entries: []KeptEntry{entry}, pendingKeeps: []KeptKeywordClaim{own, read, kept}, want: want, reports: reports},
		// The writer keeps the key, then reads it.
		"kept, then read": {entries: []KeptEntry{entry}, pendingKeeps: []KeptKeywordClaim{own, kept, read}, want: want, reports: reports},
	})
}

// TestSettle_AKeywordKeptApartByAWriterNoEntryRecordsIsAnInternalError pins a
// keyword kept apart by a writer the pending keeps records no entry of: nothing is
// kept for it, and an internal-invariant error at the position names the
// writer whose keyword has no entry to be kept under.
func TestSettle_AKeywordKeptApartByAWriterNoEntryRecordsIsAnInternalError(t *testing.T) {
	t.Parallel()
	position, beside := ledgerPositionSite(), ledgerEntrySite("allOf/1", WritesBeside, 1)
	own := ledgerClaim(position, "minimum", "1")
	keepSettlement := ledgerOf(nil, own, ledgerClaim(beside, "minimum", "2"))
	assertLedgerSettles(t, keepSettlement, ir.Unmodeled{"openapi:minimum": ledgerKeptPlain(own)}, []ir.Diagnostic{
		own.Report[0],
		diag.Newf(ir.SeverityError, diag.InternalInvariant, ledgerPlace(ledgerPositionPointer),
			"internal: a keyword kept apart from %s names no entry the node holds", beside.Pointer),
	})
}

// TestSettle_AKeywordNoJSONNamesRefusesTheObjectKeptApart pins a keyword kept
// apart whose name no JSON string holds: the entry key keeps nothing, and an
// unpreservable-construct error at the entry says so, in place of the entry's
// report.
func TestSettle_AKeywordNoJSONNamesRefusesTheObjectKeptApart(t *testing.T) {
	t.Parallel()
	position, beside := ledgerPositionSite(), ledgerEntrySite("allOf/1", WritesBeside, 1)
	entry := ledgerEntry(beside, "")
	own := ledgerClaim(position, "\xff", "1")
	keepSettlement := ledgerOf([]KeptEntry{entry}, own, ledgerClaim(beside, "\xff", "2"))
	_, quoteErr := jsontext.AppendQuote(nil, "\xff")
	require.Error(t, quoteErr, "the keyword is no JSON string")
	assertLedgerSettles(t, keepSettlement, ir.Unmodeled{"openapi:\xff": ledgerKeptPlain(own)}, []ir.Diagnostic{
		own.Report[0],
		unpreservableDiag("openapi:allOf/1", entry.Provenance, fmt.Errorf("render kept keyword %q: %w", "\xff", quoteErr)),
	})
}

// TestSettle_AnEntryRecordedWithNoReportDrawsNone pins an entry recorded with
// no report of what its key holds: kept whole or apart, it is kept as any
// entry is and draws no report of its own.
func TestSettle_AnEntryRecordedWithNoReportDrawsNone(t *testing.T) {
	t.Parallel()
	position := ledgerPositionSite()
	beside, principal := ledgerEntrySite("allOf/1", WritesBeside, 1), ledgerEntrySite("allOf/0", WritesLoweredFrom, 0)
	whole := KeptEntry{Site: beside, Whole: ledgerJSON(`{"title":"A","unevaluatedProperties":false}`), Provenance: ledgerPlace(beside.Pointer), KeptWhole: true}
	apart := KeptEntry{Site: principal, Whole: ledgerJSON(`{"minimum":3,"type":"string"}`), Provenance: ledgerPlace(principal.Pointer)}
	own := ledgerClaim(position, "minimum", "1")
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		// An entry kept whole.
		"kept whole": {
			entries: []KeptEntry{whole}, pendingKeeps: []KeptKeywordClaim{ledgerClaim(beside, "title", `"A"`)},
			want: ir.Unmodeled{"openapi:allOf/1": ledgerKeptWhole(whole, ir.ReasonDegradedLowering)},
		},
		// An entry keeping a keyword apart.
		"kept apart": {
			entries: []KeptEntry{apart}, pendingKeeps: []KeptKeywordClaim{own, ledgerClaim(principal, "minimum", "3")},
			want: ir.Unmodeled{
				"openapi:minimum": ledgerKeptPlain(own), "openapi:allOf/0": ledgerKeptAt(apart, `{"minimum":3}`, ir.ReasonDegradedLowering),
			},
			reports: own.Report,
		},
	})
}

// TestKeptUnderOwnKeyAt_NamesWhatTheSchemaAtAPointerKeepsUnderItsOwnKey holds
// the keywords the position keeps plain to those its own writings pending keep: a
// keyword it only reads, one an entry writes and one kept under an entry key
// are none of them, and a keyword pending twice is named once.
func TestKeptUnderOwnKeyAt_NamesWhatTheSchemaAtAPointerKeepsUnderItsOwnKey(t *testing.T) {
	t.Parallel()
	position, entry := ledgerPositionSite(), ledgerEntrySite("allOf/0", WritesBeside, 0)
	underEntryKey := ledgerClaim(position, "y", "2")
	underEntryKey.Key = "openapi:allOf/0"
	var pendingKeeps KeptKeywordClaims
	for _, pendingKeep := range []KeptKeywordClaim{
		ledgerClaim(position, "x", "1"), ledgerRead(position, "r", "1"), ledgerClaim(entry, "z", "1"),
		underEntryKey, ledgerClaim(position, "x", "1"),
	} {
		pendingKeeps.Add(pendingKeep)
	}
	assert.Equal(t, []string{"x"}, pendingKeeps.KeptUnderOwnKeyAt(ledgerPositionPointer))
	assert.Empty(t, pendingKeeps.KeptUnderOwnKeyAt(ledgerPositionPointer+"/other"), "nothing is written there")
}

// TestSettle_AnEntryKeptWholeNamesWhatItsWriterReads pins the report of an
// entry kept whole whose writer reads a keyword into the node beside one it
// keeps: the entry holds both, so its report names both, in the order the
// entry writes them.
func TestSettle_AnEntryKeptWholeNamesWhatItsWriterReads(t *testing.T) {
	t.Parallel()
	first := ledgerEntrySite("allOf/0", WritesBeside, 0)
	entry := ledgerEntry(first, `{"x-k":1,"enum":["a"]}`)
	entry.KeptWhole = true
	keepSettlement := ledgerOf([]KeptEntry{entry}, ledgerClaim(first, "x-k", "1"), ledgerRead(first, "enum", `["a"]`))
	assertLedgerSettles(t, keepSettlement, ir.Unmodeled{"openapi:allOf/0": ledgerKeptWhole(entry, ir.ReasonDegradedLowering)},
		[]ir.Diagnostic{ledgerWholeReport(first, []string{"x-k", "enum"}, ir.ReasonDegradedLowering)})
}

// TestSettle_AValueKeptApartWarnsOfTheExtensionsItLeavesOut holds a keyword
// kept apart, whose node writes a vendor extension no JSON holds, to the
// extension's own warning, at the keyword its writer writes and credited as
// the entry it settled under is, beside the entry's report: kept as the
// chosen writing's value with the node it renders from or as the node alone.
func TestSettle_AValueKeptApartWarnsOfTheExtensionsItLeavesOut(t *testing.T) {
	t.Parallel()
	position, principal := ledgerPositionSite(), ledgerEntrySite("allOf/0", WritesLoweredFrom, 0)
	apart := ledgerEntry(principal, `{"foo":{"a":1},"type":"string"}`)
	apart.Provenance.WrittenBy = 1
	node := ynode.Map(ynode.Scalar("a"), ynode.Scalar("1"), ynode.Scalar("x-bad"), nanNode())
	own := ledgerClaim(position, "foo", `{"a":2}`)
	warning := ExtensionDroppedDiag(ir.Provenance{Pointer: ledgerKeywordPointer(principal, "foo") + "/x-bad", WrittenBy: 1})
	kept := ir.Unmodeled{"openapi:foo": ledgerKeptPlain(own), "openapi:allOf/0": ledgerKeptAt(apart, `{"foo":{"a":1}}`, ir.ReasonDegradedLowering)}
	with := ledgerClaim(principal, "foo", `{"a":1}`)
	with.Written = node
	asNode := with
	asNode.Value = nil
	runLedgerSettleRows(t, map[string]ledgerSettleRow{
		"a value with the node it renders from": {
			entries: []KeptEntry{apart}, pendingKeeps: []KeptKeywordClaim{own, with}, want: kept,
			reports: []ir.Diagnostic{own.Report[0], warning, ledgerApartReport(principal, []string{"foo"})},
		},
		"the node alone": {
			entries: []KeptEntry{apart}, pendingKeeps: []KeptKeywordClaim{own, asNode}, want: kept,
			reports: []ir.Diagnostic{own.Report[0], warning, ledgerApartReport(principal, []string{"foo"})},
		},
	})
}

// TestSettle_AnEntryKeptWholeWarnsOfTheExtensionsItLeavesOut holds an entry
// kept whole that leaves out a vendor extension no JSON holds to the
// extension's warning, after the entry's report, credited as the entry is,
// whichever record of the entry names it.
func TestSettle_AnEntryKeptWholeWarnsOfTheExtensionsItLeavesOut(t *testing.T) {
	t.Parallel()
	beside := ledgerEntrySite("allOf/1", WritesBeside, 1)
	first := ledgerEntry(beside, `{"title":"A","unevaluatedProperties":false}`)
	first.KeptWhole, first.Provenance.WrittenBy = true, 1
	later := first
	later.Dropped = []jsontext.Pointer{"/x-bad"}
	warning := ExtensionDroppedDiag(ir.Provenance{Pointer: beside.Pointer + "/x-bad", WrittenBy: 1})
	for name, entries := range map[string][]KeptEntry{"one record": {later}, "a later record": {first, later}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assertLedgerSettles(t, ledgerOf(entries, ledgerClaim(beside, "title", `"A"`)),
				ir.Unmodeled{"openapi:allOf/1": ledgerKeptWhole(later, ir.ReasonDegradedLowering)},
				[]ir.Diagnostic{ledgerWholeReport(beside, []string{"title"}, ir.ReasonDegradedLowering), warning})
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
