// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness

import (
	"context"
	"encoding/json/jsontext"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// TestSequenceOrderInvariant_AMovedReportNamingItsNodeForgivesNothing adds a
// report that moves with the order and names, in its node, the property it
// decided. A moved report ties nothing, and no stated tie decides p, which
// both entries declare alike, so untied forgives nothing here: a difference in
// p, in any fact of it, or in another member is found. Where p differs, the
// report naming it pairs with nothing and is found too; where p is alike, the
// two orders' reports name one node and pair (sameNodes).
func TestSequenceOrderInvariant_AMovedReportNamingItsNodeForgivesNothing(t *testing.T) {
	const moved = "/components/schemas/AB/allOf/1/properties/p"
	retype := func(doc *ir.Document) { property(t, doc, "p").Type.Target = "type/primitive/integer" }
	exemplify := func(doc *ir.Document) {
		property(t, doc, "p").Examples = []ir.Example{{Value: &ir.Value{Kind: ir.ValueString, String: "x"}}}
	}
	other := func(doc *ir.Document) { property(t, doc, "alpha").Docs.Description = "reversed" }
	for name, tc := range map[string]struct {
		change      func(doc *ir.Document)
		reportFound bool
	}{
		"a difference in the type of the property it names": {change: retype, reportFound: true},
		"a difference in any other fact of that property":   {change: exemplify, reportFound: true},
		"a difference in another member":                    {change: other},
	} {
		t.Run(name, func(t *testing.T) {
			plant(t, func(t *testing.T, reversed bool, doc *ir.Document, diags []ir.Diagnostic) (*ir.Document, []ir.Diagnostic, error) {
				irProperty := property(t, doc, "p")
				diags = append(slices.Clip(diags), diagnostic(ir.SeverityWarning, "x/tie", moved, string(irProperty.ID)))
				if reversed {
					tc.change(doc)
				}
				return doc, diags, nil
			})

			got := sequenceOrderInvariant(context.Background(), "spec.yaml", []byte(fixtureY), true)

			require.True(t, got.Failed(), "the oracle must find the difference: %+v", got)
			assert.Contains(t, got.Detail, "document depends on sequence order")
			assert.Equal(t, tc.reportFound, strings.Contains(got.Detail, "diagnostics depend on sequence order"), got.Detail)
		})
	}
}

// TestSequenceOrderInvariant_AReportNamingItsNodePairsAtAnyDepth plants a
// report that moves from an entry to the model holding it, as one moves
// between an entry of a nested allOf and an outer one: naming the node it
// decided, it is a tie whatever its depth, and naming none, a difference.
func TestSequenceOrderInvariant_AReportNamingItsNodePairsAtAnyDepth(t *testing.T) {
	tests := []struct {
		name  string
		named bool
		found bool
	}{
		{name: "a report naming its node pairs", named: true},
		{name: "a report naming no node does not", found: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			plant(t, func(t *testing.T, reversed bool, doc *ir.Document, diags []ir.Diagnostic) (*ir.Document, []ir.Diagnostic, error) {
				at, node := "/components/schemas/AB/allOf/1/properties/p", ""
				if reversed {
					at = "/components/schemas/AB"
				}
				if tc.named {
					node = string(property(t, doc, "p").ID)
				}
				return doc, append(slices.Clip(diags), diagnostic(ir.SeverityWarning, "x/tie", at, node)), nil
			})

			got := sequenceOrderInvariant(context.Background(), "spec.yaml", []byte(fixtureY), true)

			if !tc.found {
				assert.Equal(t, passed(OracleSequenceOrder), got)
				return
			}
			require.True(t, got.Failed(), "a report naming no node must pair by its pointer: %+v", got)
			assert.Contains(t, got.Detail, "diagnostics depend on sequence order")
		})
	}
}

// settledDoc is a model composing AB and declaring p over AB's, a model
// declaring q apart, and a union whose discriminator over p was inferred,
// and another's declared.
func settledDoc() *ir.Document {
	member := func(id ir.PropertyID, wire, at string) ir.Property {
		return ir.Property{ID: id, WireName: wire, Type: ir.TypeRef{Target: "type/primitive/string"},
			Provenance: ir.Provenance{Pointer: jsontext.Pointer(at)}}
	}
	discriminated := func(id ir.TypeID, inferred bool) *ir.Union {
		return &ir.Union{ID: id, Variants: []ir.Variant{{Type: ir.TypeRef{Target: "type/M"}}},
			Discriminator: &ir.Discriminator{PropertyName: "p", IsInferred: inferred}}
	}
	return &ir.Document{Types: ir.TypeRegistry{
		"type/AB":       &ir.Model{ID: "type/AB", Properties: []ir.Property{member("property/AB/p", "p", "/AB/p")}},
		"type/M":        &ir.Model{ID: "type/M", Base: &ir.TypeRef{Target: "type/AB"}, Properties: []ir.Property{member("property/M/p", "p", "/M/allOf/properties/p")}},
		"type/Q":        &ir.Model{ID: "type/Q", Properties: []ir.Property{member("property/Q/q", "q", "/Q/q")}},
		"type/inferred": discriminated("type/inferred", true),
		"type/declared": discriminated("type/declared", false),
		"type/apart": &ir.Union{ID: "type/apart", Variants: []ir.Variant{{Type: ir.TypeRef{Target: "type/Q"}}},
			Discriminator: &ir.Discriminator{PropertyName: "q", IsInferred: true}},
	}}
}

// TestSettledFrom_TiesWhatATiedMemberDecides pins the closure of a tie: a
// member whose flattening overrides a tied one is tied, its pointer joining
// the tied members', and so is a union whose discriminator was inferred from
// it, and the model holding it holds a tied member; a member declared at a
// tied member's pointer is tied, and one declared beneath it, or at a pointer
// no member is declared at, is not. A declared discriminator, one inferred
// from a member apart, a member apart, and a document with no tie add
// nothing.
func TestSettledFrom_TiesWhatATiedMemberDecides(t *testing.T) {
	t.Parallel()
	doc := settledDoc()

	got := expandConflictClosure(conflictExemptions{nodes: []string{"property/AB/p"}}, doc, nil)

	assert.Equal(t, []string{"property/AB/p", "property/M/p", "type/inferred"}, got.nodes)
	assert.Equal(t, []string{"/AB/p", "/M/allOf/properties/p"}, got.members, "where the tied members sit")
	assert.Equal(t, []string{"type/AB", "type/M"}, got.holders, "the models holding a tied member")
	atMember := expandConflictClosure(conflictExemptions{members: []string{"/AB/p"}}, doc, nil)
	assert.Equal(t, []string{"property/AB/p", "property/M/p", "type/inferred"}, atMember.nodes, "a member declared where a tied member sits is tied")
	assert.Empty(t, cmp.Diff(conflictExemptions{members: []string{"/AB"}}, expandConflictClosure(conflictExemptions{members: []string{"/AB"}}, doc, nil), cmp.AllowUnexported(conflictExemptions{})),
		"a member declared beneath a tied member's pointer is written there in either order (-want +got)")
	assert.Empty(t, cmp.Diff(conflictExemptions{members: []string{"/x"}}, expandConflictClosure(conflictExemptions{members: []string{"/x"}}, doc, nil), cmp.AllowUnexported(conflictExemptions{})),
		"a pointer no member is declared at ties none (-want +got)")
	assert.Empty(t, cmp.Diff(conflictExemptions{nodes: []string{"property/AB/p"}}, expandConflictClosure(conflictExemptions{nodes: []string{"property/AB/p"}}, nil, nil), cmp.AllowUnexported(conflictExemptions{})),
		"a refused compile adds none (-want +got)")
}

// TestCanonicalForm_LeavesOutANodeATieMints pins a node a fold mints where a
// tied member sits: whether the fold mints it follows the tie, so a document
// holding it reads as one that does not, and without the tie it differs.
func TestCanonicalForm_LeavesOutANodeATieMints(t *testing.T) {
	t.Parallel()
	minted := &ir.Model{ID: "type/composed/M/allOf/properties/p", Provenance: ir.Provenance{Pointer: "/M/allOf/properties/p"}}
	with := settledDoc()
	with.Types[minted.ID] = minted
	exemptions := conflictExemptions{nodes: []string{"property/M/p"}, members: []string{"/M/allOf/properties/p"}}

	a, err := canonicalForm(with, nil, exemptions)
	require.NoError(t, err)
	b, err := canonicalForm(settledDoc(), nil, exemptions)
	require.NoError(t, err)
	assert.Equal(t, b.document, a.document)
	assert.Equal(t, b.shape, a.shape)

	untied, err := canonicalForm(with, nil, conflictExemptions{})
	require.NoError(t, err)
	assert.NotEqual(t, b.document, untied.document, "the node is compared where no tie decides it")
}

// TestCanonicalForm_LeavesOutBeneathATiedMemberOnlyWhatItsFoldMints pins what
// is compared where a tied member sits: a node in the composed namespace at its
// pointer, or beneath it where a fold builds a member, follows the tie and is
// left out, while a node the source writes there, or one minted beneath it at
// another position, as a fold of the member's own type's declarations mints
// one, is compared.
func TestCanonicalForm_LeavesOutBeneathATiedMemberOnlyWhatItsFoldMints(t *testing.T) {
	t.Parallel()
	const at = "/M/allOf/properties/p"
	exemptions := conflictExemptions{nodes: []string{"property/M/p"}, members: []string{at}}
	described := func(id ir.TypeID, pointer, description string) *ir.Document {
		doc := settledDoc()
		doc.Types[id] = &ir.Scalar{ID: id, Base: &ir.TypeRef{Target: "type/primitive/string"}, Docs: ir.Docs{Description: description},
			Provenance: ir.Provenance{Pointer: jsontext.Pointer(pointer)}}
		return doc
	}
	for name, tc := range map[string]struct {
		id       ir.TypeID
		pointer  string
		compared bool
	}{
		"written where the member sits":             {id: "type/anonymous/M/allOf/properties/p", pointer: at, compared: true},
		"written beneath the member":                {id: "type/anonymous/M/allOf/properties/p/items", pointer: at + "/items", compared: true},
		"minted where the member sits":              {id: "type/composed/M/allOf/properties/p", pointer: at},
		"minted for its items":                      {id: "type/composed/M/allOf/properties/p/items", pointer: at + "/items"},
		"minted for a tuple's position's map value": {id: "type/composed/x", pointer: at + "/prefixItems/2/additionalProperties"},
		"minted beneath the member by another fold": {id: "type/composed/x", pointer: at + "/allOf/properties/x", compared: true},
		"minted beside the member":                  {id: "type/composed/x", pointer: at + "q", compared: true},
	} {
		a, err := canonicalForm(described(tc.id, tc.pointer, "one"), nil, exemptions)
		require.NoError(t, err, name)
		b, err := canonicalForm(described(tc.id, tc.pointer, "two"), nil, exemptions)
		require.NoError(t, err, name)
		assert.Equal(t, tc.compared, !slices.Equal(a.document, b.document), name)
	}
}

// TestMintedPosition_ReadsThePositionsAFoldBuildsAMemberAt pins the positions
// beneath a tied member a fold mints at, a level down each: items,
// additionalProperties, prefixItems with an index, a member of a model it
// composes, an allOf deeper, in any nesting, and the member's own pointer.
// Anything else beneath, or beside, is written.
func TestMintedPosition_ReadsThePositionsAFoldBuildsAMemberAt(t *testing.T) {
	t.Parallel()
	for rest, want := range map[string]bool{
		"":                                    true,
		"/items":                              true,
		"/additionalProperties/items":         true,
		"/prefixItems/0/items/prefixItems/12": true,
		"/items/allOf/allOf/properties/q":     true,
		"/allOf/allOf/properties/q/items":     true,
		"/allOf/allOf/properties":             false,
		"/allOf/allOf/x/q":                    false,
		"/allOf/x/properties/q":               false,
		"/allOf/properties/q":                 false,
		"/prefixItems":                        false,
		"/prefixItems/x":                      false,
		"/properties/x":                       false,
		"/items/allOf/0":                      false,
		"items":                               false,
		"/itemsX":                             false,
	} {
		assert.Equal(t, want, mintedPosition(rest), rest)
	}
}

// TestAtFoldKey_ReadsEachPlaceTheKeyIsWritten pins the fold's key read in a
// minted node's pointer: a schema holding the member, then allOf, properties
// and its name, at the key or at a position a fold builds a member at beneath
// it, wherever in the pointer it sits, so a key a schema not holding the member
// writes first passes on to the next.
func TestAtFoldKey_ReadsEachPlaceTheKeyIsWritten(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		member, erased string
		want           bool
	}{
		{"/X/properties/p", "/X/allOf/properties/p", true},
		{"/X/allOf/0/properties/p", "/X/allOf/properties/p", true},
		{"/X/allOf/-/properties/p", "/X/allOf/properties/p", true},
		{"/X/allOf/0/allOf/properties/p", "/X/allOf/properties/p", true},
		{"/X/allOf/0/properties/p", "/X/allOf/properties/p/items", true},
		{"/X/allOf/properties/p/allOf/0/properties/p", "/X/allOf/properties/p/allOf/properties/p", true},
		{"/X/allOf/0/properties/p", "/X/allOf/properties/p/allOf/properties/p", false},
		{"/components/schemas/M/properties/q/properties/x", "/components/schemas/M/allOf/properties/x", false},
		{"/X/allOf/notanindex/properties/p", "/X/allOf/properties/p", false},
		{"/X/items/p", "/X/allOf/properties/p", false},
		{"/Y/properties/p", "/X/allOf/properties/p", false},
		{"/X/allOf/0/properties/p", "/X/properties/p", false},
	} {
		assert.Equal(t, tc.want, atFoldKey(tc.member, tc.erased), "%s at %s", tc.member, tc.erased)
	}
}

// TestCanonicalForm_ForgivesANodeATieNamesWhereverItSits pins a node a moved
// report names, away from any tie site: a document whose member differs there
// reads as one that does not, in its own form and in its flattened shape, and
// one differing in a member no tie names does not.
func TestCanonicalForm_ForgivesANodeATieNamesWhereverItSits(t *testing.T) {
	t.Parallel()
	retyped := settledDoc()
	retyped.Types["type/M"].(*ir.Model).Properties[0].Type.Target = "type/primitive/integer"
	exemptions := conflictExemptions{nodes: []string{"property/M/p"}}

	a, err := canonicalForm(settledDoc(), nil, exemptions)
	require.NoError(t, err)
	b, err := canonicalForm(retyped, nil, exemptions)
	require.NoError(t, err)
	assert.Equal(t, a.document, b.document)
	assert.Equal(t, a.shape, b.shape)

	canonical, err := canonicalForm(retyped, nil, conflictExemptions{nodes: []string{"property/Q/q"}})
	require.NoError(t, err)
	assert.NotEqual(t, a.shape, canonical.shape, "a member no tie names is compared")
}

// TestUntied_LeavesOutWhatATieDecided pins which reports one order alone makes
// are no difference: one naming a tied node or a model holding one, or one at
// or beneath a tied member's pointer, says what a tie decided; any other is a
// difference.
func TestUntied_LeavesOutWhatATieDecided(t *testing.T) {
	t.Parallel()
	exemptions := conflictExemptions{nodes: []string{"property/M/p"}, members: []string{"/M/allOf/properties/p", "/N/q"}, holders: []string{"type/M"}}
	rs := []report{
		{key: "tied node", node: "property/M/p", pointer: "/elsewhere"},
		{key: "holder", node: "type/M", pointer: "/elsewhere"},
		{key: "at a tied member", pointer: "/N/q"},
		{key: "beneath a tied member", pointer: "/M/allOf/properties/p/items"},
		{key: "another node", node: "type/Q", pointer: "/Q"},
		{key: "beside a tied member", pointer: "/M/allOf/properties/pq"},
	}

	got := excludeConflictDiagnostics(rs, exemptions, nil)

	keys := make([]string, 0, len(got))
	for _, entry := range got {
		keys = append(keys, entry.key)
	}
	assert.Equal(t, []string{"another node", "beside a tied member"}, keys)
}

// fixtureMinted: both entries declare r as an object of their own, each with a
// member of its own beside two whose names share a neutral form, so the fold
// mints a model composing both at the entry written later, and pass.Validate
// reports the collision on each.
var fixtureMinted = schemas("AB: {allOf: [{type: object, properties: {r: {type: object, " +
	"properties: {'+1': {type: integer}, '-1': {type: integer}, alpha: {type: string}}}}}, " +
	"{type: object, properties: {r: {type: object, properties: {'+1': {type: integer}, '-1': {type: integer}, " +
	"beta: {type: integer}}}}}]}")

// TestSequenceOrderInvariant_AReportOnANodeAReversalMovesPairsByWhatItHolds
// pins how a report naming a node is compared: a node a fold mints at the
// entry written later carries that entry's index in either order, so a
// report on it pairs with its counterpart by what each node holds, as the
// document's forms tell such IDs apart, and one moved to a node holding
// something else does not.
func TestSequenceOrderInvariant_AReportOnANodeAReversalMovesPairsByWhatItHolds(t *testing.T) {
	t.Run("the real compiler's reports on the minted node pair", func(t *testing.T) {
		got := sequenceOrderInvariant(context.Background(), "spec.yaml", []byte(fixtureMinted), true)

		assert.Equal(t, passed(OracleSequenceOrder), got)
	})
	t.Run("a report moved to another node is found", func(t *testing.T) {
		plant(t, func(t *testing.T, reversed bool, doc *ir.Document, diags []ir.Diagnostic) (*ir.Document, []ir.Diagnostic, error) {
			// Each compile names the node in its own coordinates: alpha's entry
			// is first as written, beta's first reversed.
			const node = "type/anonymous/components/schemas/AB/allOf/0/properties/r"
			return doc, append(slices.Clip(diags), diagnostic(ir.SeverityWarning, "x/node", "", node)), nil
		})

		got := sequenceOrderInvariant(context.Background(), "spec.yaml", []byte(fixtureMinted), true)

		require.True(t, got.Failed(), "the report names alpha's model as written and beta's reversed: %+v", got)
		assert.Contains(t, got.Detail, "x/node")
	})
}

// TestNodeKey_PairsOnlyANodeItsFormTellsByWhatItHolds pins what a report's
// node key is: none for a report naming no node, none where the form cannot
// tell the node by what it holds, so the report pairs with nothing and stays
// a difference, and otherwise the node as the form writes it, with no pointer,
// the report's own or that of the model declaring a member it decided.
func TestNodeKey_PairsOnlyANodeItsFormTellsByWhatItHolds(t *testing.T) {
	t.Parallel()
	named := report{raw: diagnostic(ir.SeverityWarning, "x/node", "/a/allOf/0", "type/anonymous/a/allOf/0")}
	tells := func(id string) (string, bool) { return id + "#held", true }
	fails := func(id string) (string, bool) { return id, false }

	assert.Empty(t, nodeKey(report{raw: diagnostic(ir.SeverityWarning, "x/node", "/a", "")}, tells), "no node")
	assert.Empty(t, nodeKey(named, fails), "a node no form tells")
	want := named.raw
	want.Provenance = ir.Provenance{Node: "type/anonymous/a/allOf/0#held"}
	assert.Equal(t, diagnosticKey(want), nodeKey(named, tells))

	decided := diagnostic(ir.SeverityInfo, "x/refused", "/a/allOf/0/properties/p", "")
	decided.Related = []ir.Related{{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Pointer: "/a/allOf/0", Node: "property/a/allOf/0/properties/p"}}}
	want = decided
	want.Provenance = ir.Provenance{}
	want.Related = []ir.Related{{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Node: "property/a/allOf/0/properties/p#held"}}}
	assert.Equal(t, diagnosticKey(want), nodeKey(report{raw: decided}, tells), "a member a report lists as decided")
}

// TestReportsOf_ReadsAReportAboutOneDeclarationPerMember pins which node a
// report is about: the one its place names, else, for a report naming no chosen
// place, the member it decided, read once per member where it decided several,
// each listing that member alone; a report naming a chosen place is about none
// beside its place, whatever it decided.
func TestReportsOf_ReadsAReportAboutOneDeclarationPerMember(t *testing.T) {
	t.Parallel()
	decided := func(node string) ir.Related {
		return ir.Related{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Source: ir.NoSource, Node: node}}
	}
	refusal := diagnostic(ir.SeverityInfo, "x/refused", "/D/properties/p", "")
	refusal.Related = []ir.Related{decided("property/M/allOf/1/properties/p"), decided("property/N/allOf/0/properties/p")}
	pair := refusal
	pair.Related = append([]ir.Related{{Role: ir.RelatedPrecedent, Provenance: ir.Provenance{Pointer: "/K/properties/p"}}}, refusal.Related...)
	named := diagnostic(ir.SeverityWarning, "x/node", "/a", "type/M/allOf/1")
	seqs := sequences{"/M/allOf": 2}

	got := reportsOf([]ir.Diagnostic{refusal, pair, named}, seqs, seqs)

	nodes := make([]string, len(got))
	for i, entry := range got {
		nodes[i] = entry.node
	}
	assert.Equal(t, []string{"property/M/allOf/0/properties/p", "property/N/allOf/0/properties/p", "", "type/M/allOf/0"}, nodes,
		"each member rebased, none for a report naming a chosen place, and a named node")
	assert.Equal(t, []ir.Related{decided("property/M/allOf/1/properties/p")}, got[0].raw.Related, "a member alone")
	assert.Equal(t, []ir.Related{decided("property/N/allOf/0/properties/p")}, got[1].raw.Related)
	assert.Equal(t, pair.Related, got[2].raw.Related, "a report naming a chosen place is read once")
	assert.Len(t, refusal.Related, 2, "the diagnostics handed in are left as they were")
}

// TestUntied_ComparesTheUntiedModelsPieceOfAReportSaidForTwo pins a report
// about one declaration, naming no chosen place, that the run said once for two
// models: read a piece per member it decided, a tie deciding one model's member
// leaves out that model's piece alone, and the other's is compared.
func TestUntied_ComparesTheUntiedModelsPieceOfAReportSaidForTwo(t *testing.T) {
	t.Parallel()
	decided := func(node string) ir.Related {
		return ir.Related{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Source: ir.NoSource, Node: node}}
	}
	const (
		tiedMember   = "property/composed/components/schemas/M/allOf/properties/p"
		untiedMember = "property/composed/components/schemas/N/allOf/properties/p"
	)
	refusal := diagnostic(ir.SeverityInfo, "x/refused", "/components/schemas/D/properties/p", "")
	refusal.Related = []ir.Related{decided(tiedMember), decided(untiedMember)}

	got := excludeConflictDiagnostics(reportsOf([]ir.Diagnostic{refusal}, nil, nil), conflictExemptions{nodes: []string{tiedMember}}, nil)

	require.Len(t, got, 1, "the untied model's piece alone")
	assert.Equal(t, untiedMember, got[0].node)
	assert.Equal(t, []ir.Related{decided(untiedMember)}, got[0].raw.Related)
}

// TestCanonicalForm_ComparesWhatATiedMembersFoldSettlesFromEveryDeclaration
// pins what of a tied member the forms compare beside whether it is required:
// whether its declaration is secret and where it is visible, in the document
// and in the shape, however the tie reaches it, and its deprecation, docs,
// name and XML hints where a direct conflict alone decided it, and not
// otherwise.
func TestCanonicalForm_ComparesWhatATiedMembersFoldSettlesFromEveryDeclaration(t *testing.T) {
	t.Parallel()
	folded := map[string]func(*ir.Property){
		"secret":     func(property *ir.Property) { property.Secret = true },
		"visibility": func(property *ir.Property) { property.Visibility = ir.Visibility{None: true} },
	}
	stated := map[string]func(*ir.Property){
		"deprecation": func(property *ir.Property) { property.Deprecation = &ir.Deprecation{Message: "m"} },
		"docs":        func(property *ir.Property) { property.Docs.Description = "d" },
		"name":        func(property *ir.Property) { property.Name = ir.Naming{Source: "n", Canonical: "n"} },
		"xml":         func(property *ir.Property) { property.XML = &ir.XMLHints{Name: "x"} },
	}
	compare := func(exemptions conflictExemptions, change func(*ir.Property)) (document, shape bool) {
		changed := settledDoc()
		change(&changed.Types["type/M"].(*ir.Model).Properties[0])
		a, err := canonicalForm(settledDoc(), nil, exemptions)
		require.NoError(t, err)
		b, err := canonicalForm(changed, nil, exemptions)
		require.NoError(t, err)
		return !slices.Equal(a.document, b.document), !slices.Equal(a.shape, b.shape)
	}
	sensitive := settledDoc()
	sensitive.Types["type/S"] = &ir.Scalar{ID: "type/S", Base: &ir.TypeRef{Target: "type/primitive/string"}, Sensitive: true}
	sensitive.Types["type/M"].(*ir.Model).Properties[0].Type.Target = "type/S"
	for how, exemptions := range map[string]conflictExemptions{
		"by its ID":               {nodes: []string{"property/M/p"}},
		"by its ID where it sits": {nodes: []string{"property/M/p"}, members: []string{"/M/allOf/properties/p"}},
	} {
		a, err := canonicalForm(settledDoc(), nil, exemptions)
		require.NoError(t, err)
		b, err := canonicalForm(sensitive, nil, exemptions)
		require.NoError(t, err)
		assert.Equal(t, a.shape, b.shape, "%s: a Sensitive type the tie picks decides no secret flag compared", how)
		for name, change := range folded {
			document, shape := compare(exemptions, change)
			assert.True(t, document, "%s, %s", how, name)
			assert.True(t, shape, "%s, %s", how, name)
		}
		for name, change := range stated {
			document, shape := compare(exemptions, change)
			assert.False(t, document, "%s, %s, no direct conflict", how, name)
			assert.False(t, shape, "%s, %s, no direct conflict", how, name)
			exemptions.directConflicts = []string{"property/M/p"}
			document, shape = compare(exemptions, change)
			exemptions.directConflicts = nil
			assert.True(t, document, "%s, %s, a direct conflict", how, name)
			assert.True(t, shape, "%s, %s, a direct conflict", how, name)
		}
	}
}

// TestCanonicalForm_ComparesWhetherATiedMemberIsRequired pins the one thing of
// a tied member the forms compare: a member is required where any of its
// declarations or its model says so, which no tie decides, so two documents
// differing there differ, in the document and in the shape, by the member's ID
// alone and where it sits alike.
func TestCanonicalForm_ComparesWhetherATiedMemberIsRequired(t *testing.T) {
	t.Parallel()
	required := settledDoc()
	required.Types["type/M"].(*ir.Model).Properties[0].Required = true
	for name, exemptions := range map[string]conflictExemptions{
		"by its ID":               {nodes: []string{"property/M/p"}},
		"by its ID where it sits": {nodes: []string{"property/M/p"}, members: []string{"/M/allOf/properties/p"}},
	} {
		a, err := canonicalForm(settledDoc(), nil, exemptions)
		require.NoError(t, err)
		b, err := canonicalForm(required, nil, exemptions)
		require.NoError(t, err)
		assert.NotEqual(t, a.document, b.document, name)
		assert.NotEqual(t, a.shape, b.shape, name)
		assert.Contains(t, strings.Join(b.document, "\n"), `"required": true`, name)
	}
}
