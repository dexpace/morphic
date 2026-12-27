// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify_test

import (
	"math"
	"testing"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irverify"
)

// TestVerify_InRangeProvenanceSourceIsClean pins the negative half: a document
// that declares its source and indexes it must report nothing.
func TestVerify_InRangeProvenanceSourceIsClean(t *testing.T) {
	doc := validDoc()
	doc.Sources = oneSource()
	// The pointer matches the ID's own path, as a derived ID's always does: an ID
	// disagreeing with the coordinate it records is its own violation.
	doc.Types["type/x/Model"].Common().Provenance = ir.Provenance{Source: 0, Pointer: "/Model"}
	assert.Empty(t, verifyDeclared(doc))
}

// TestVerify_OutOfRangeProvenanceSourceIsAViolation mutates a source index past
// the declared table — the stale-index bug that makes a report point at a file
// the document never loaded.
func TestVerify_OutOfRangeProvenanceSourceIsAViolation(t *testing.T) {
	doc := validDoc()
	doc.Sources = oneSource()
	doc.Types["type/x/Model"].Common().Provenance = ir.Provenance{Source: 3}

	got := verifyDeclared(doc)
	require.Len(t, got, 1)
	assert.Equal(t, "ir/provenance-source-out-of-range", got[0].Code)
	assert.Equal(t, "document.Types[type/x/Model].Provenance", got[0].Path)
}

// TestVerify_NoSourceSentinelIsClean pins the declared out-of-table value: a
// node that came from no input file says so with ir.NoSource, and holding it to
// the source table would fail every document carrying a pass diagnostic.
func TestVerify_NoSourceSentinelIsClean(t *testing.T) {
	doc := validDoc()
	doc.Sources = oneSource()
	doc.Types["type/x/Model"].Common().Provenance = ir.Provenance{Source: ir.NoSource}
	assert.Empty(t, verifyDeclared(doc))
}

// TestVerify_BelowSentinelProvenanceSourceIsAViolation covers the end of the
// range a bare `>= len` test would let through, and pins that admitting
// ir.NoSource admits nothing else negative: a second, undeclared sentinel is the
// drift this check exists to catch.
func TestVerify_BelowSentinelProvenanceSourceIsAViolation(t *testing.T) {
	for _, src := range []int{ir.NoSource - 1, ir.NoSource - 2, math.MinInt} {
		doc := validDoc()
		doc.Sources = oneSource()
		doc.Types["type/x/Model"].Common().Provenance = ir.Provenance{Source: src}
		assert.Contains(t, codesOf(verifyDeclared(doc)), "ir/provenance-source-out-of-range",
			"source %d addresses no declared source and is not the declared sentinel", src)
	}
}

// sourcelessDoc returns tabledDoc without its source table, the one node of
// which indexes it with source.
func sourcelessDoc(source int) *ir.Document {
	doc := tabledDoc()
	doc.Sources = nil
	doc.Types["type/x/Model"].Common().Provenance = ir.Provenance{Source: source}
	return doc
}

// TestVerify_SourcelessDocAdmitsZeroAndTheSentinel pins the one tolerance: an
// empty source table is ir/sources-absent's to report, once, so a node indexing
// it with the zero value or the no-source sentinel draws no
// ir/provenance-source-out-of-range as well. Any other index still names a
// table entry that cannot exist.
func TestVerify_SourcelessDocAdmitsZeroAndTheSentinel(t *testing.T) {
	t.Parallel()
	for _, src := range []int{0, ir.NoSource} {
		got := irverify.Verify(sourcelessDoc(src))
		assert.Equal(t, []string{"ir/sources-absent"}, codesOf(got),
			"source %d is admitted by an empty table, which is reported once on its own", src)
	}

	for _, src := range []int{1, ir.NoSource - 1} {
		got := irverify.Verify(sourcelessDoc(src))
		assert.Equal(t, []string{"ir/provenance-source-out-of-range", "ir/sources-absent"}, codesOf(got),
			"source %d addresses no entry of an empty source table", src)
	}
}

// TestVerify_ProvenanceIsCheckedEverywhere confirms the check is document-wide
// rather than scoped to one carrier: a diagnostic and an Unmodeled entry are
// neither of them types, and both must be reached.
func TestVerify_ProvenanceIsCheckedEverywhere(t *testing.T) {
	doc := validDoc()
	doc.Sources = oneSource()
	doc.Diagnostics = []ir.Diagnostic{
		ir.NewDiagnostic(ir.SeverityWarning, "openapi/x", "m", ir.Provenance{Source: 9}),
	}
	doc.Types["type/x/Model"].Common().Unmodeled = ir.Unmodeled{
		"openapi:x-ext": {
			Reason:     ir.ReasonVendorExtension,
			Value:      ir.RawValue(`1`),
			Provenance: ir.Provenance{Source: 4},
		},
	}

	var paths []string
	for _, violation := range verifyDeclared(doc) {
		if violation.Code == "ir/provenance-source-out-of-range" {
			paths = append(paths, violation.Path)
		}
	}
	assert.Len(t, paths, 2, "both the diagnostic and the preserved entry must be reported: %v", paths)
}

// TestVerify_ProvenanceLocatorRules is the table for appendLocatorViolations:
// each rule's boundaries (a malformed pointer, a malformed position, a locator
// on NoSource) with the clean neighbour beside them, so a rule tightened to
// catch more than it should reddens a clean row. The provenance sits on a
// diagnostic — the shape GitHub #400's ill-formed message bytes were found on —
// and each row asserts the exact set of codes Verify reports, not merely that
// some code fired: ill-formed UTF-8 in a pointer is ir/invalid-utf8's alone, and
// a second code for it would be one defect reported twice.
func TestVerify_ProvenanceLocatorRules(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		prov ir.Provenance
		want []string
	}{
		{
			name: "pointer with no leading slash is malformed",
			prov: ir.Provenance{Pointer: "components/x"},
			want: []string{"ir/provenance-pointer-malformed"},
		},
		{
			name: "pointer with a tilde escaping nothing is malformed",
			prov: ir.Provenance{Pointer: "/a~2b"},
			want: []string{"ir/provenance-pointer-malformed"},
		},
		{
			name: "a grammatical pointer with invalid UTF-8 draws only the encoding rule",
			prov: ir.Provenance{Pointer: "/a\xffb"},
			want: []string{"ir/invalid-utf8"},
		},
		{
			name: "a pointer broken in grammar and encoding draws each rule once",
			prov: ir.Provenance{Pointer: "a\xffb"},
			want: []string{"ir/invalid-utf8", "ir/provenance-pointer-malformed"},
		},
		{
			name: "the empty pointer names the whole document and is clean",
			prov: ir.Provenance{Pointer: ""},
			want: nil,
		},
		{
			name: "an escaped tilde and slash are clean",
			prov: ir.Provenance{Pointer: "/a~0b~1c"},
			want: nil,
		},
		{
			name: "line 0 with a column is malformed: lines are 1-based",
			prov: ir.Provenance{Position: ir.Position{Line: 0, Column: 3}},
			want: []string{"ir/provenance-position-malformed"},
		},
		{
			name: "a negative line is malformed even with no column",
			prov: ir.Provenance{Position: ir.Position{Line: -1}},
			want: []string{"ir/provenance-position-malformed"},
		},
		{
			name: "a negative column is malformed",
			prov: ir.Provenance{Position: ir.Position{Line: 3, Column: -1}},
			want: []string{"ir/provenance-position-malformed"},
		},
		{
			name: "a positive line with column 0 is clean: the column is merely unknown",
			prov: ir.Provenance{Position: ir.Position{Line: 3, Column: 0}},
			want: nil,
		},
		{
			name: "a pointer on NoSource has nothing to be inside",
			prov: ir.Provenance{Source: ir.NoSource, Pointer: "/x"},
			want: []string{"ir/provenance-locator-without-source"},
		},
		{
			name: "a position on NoSource has nothing to be inside",
			prov: ir.Provenance{Source: ir.NoSource, Position: ir.Position{Line: 5, Column: 1}},
			want: []string{"ir/provenance-locator-without-source"},
		},
		{
			name: "a line with no column on NoSource has nothing to be inside",
			prov: ir.Provenance{Source: ir.NoSource, Position: ir.Position{Line: 5}},
			want: []string{"ir/provenance-locator-without-source"},
		},
		{
			name: "a node on NoSource is exactly what a pass finding looks like",
			prov: ir.Provenance{Source: ir.NoSource, Node: "operation/x"},
			want: nil,
		},
		{
			name: "a source with a pointer, a position and a node all together is clean",
			prov: ir.Provenance{
				Source:   0,
				Pointer:  "/x",
				Position: ir.Position{Line: 5, Column: 1},
				Node:     "operation/x",
			},
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			doc := &ir.Document{
				IRVersion: ir.IRVersion,
				Diagnostics: []ir.Diagnostic{
					{Severity: ir.SeverityWarning, Code: "test/x", Message: "m", Provenance: tt.prov},
				},
			}

			got := verifyDeclared(doc)
			var codes []string
			for _, violation := range got {
				codes = append(codes, violation.Code)
				assert.True(t, utf8.ValidString(violation.Message),
					"a violation's message is valid UTF-8 even when it quotes an ill-formed pointer (#400)")
			}
			if diff := cmp.Diff(tt.want, codes); diff != "" {
				t.Errorf("codes mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

// TestVerify_AWriterIsAnOverlayWritingIntoTheSource pins ir/provenance-writer:
// a WrittenBy names an overlay entry other than the provenance's own source, or
// is 0; one out of range, one on a provenance naming no source, one naming the
// source itself and one naming a source that is no overlay are each reported at
// the field.
func TestVerify_AWriterIsAnOverlayWritingIntoTheSource(t *testing.T) {
	t.Parallel()
	sources := []ir.SourceInfo{{Format: "openapi@3.1"}, {Format: "overlay@1.0.0"}, {Format: "openapi@3.1"}}
	for _, tc := range []struct {
		name   string
		source int
		writer int
		want   []string
	}{
		{"none", 0, 0, nil},
		{"the overlay", 0, 1, nil},
		{"past the table", 0, 3, []string{"document.Types[type/x/M].Provenance.WrittenBy"}},
		{"negative", 0, -1, []string{"document.Types[type/x/M].Provenance.WrittenBy"}},
		{"no source to write into", ir.NoSource, 1, []string{"document.Types[type/x/M].Provenance.WrittenBy"}},
		{"the source itself", 1, 1, []string{"document.Types[type/x/M].Provenance.WrittenBy"}},
		{"a source that is no overlay", 0, 2, []string{"document.Types[type/x/M].Provenance.WrittenBy"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := &ir.Document{Sources: sources, Types: ir.TypeRegistry{"type/x/M": &ir.Model{
				ID: "type/x/M", Provenance: ir.Provenance{Source: tc.source, Pointer: "/m", WrittenBy: tc.writer},
			}}}
			assert.Equal(t, tc.want, violationPaths(irverify.Verify(doc), "ir/provenance-writer"))
		})
	}
}

// TestVerify_ARelatedEntryIsHeldAsAProvenanceIs holds what else a diagnostic
// concerns to the rules its own place answers to: a related entry's source is
// in the table, and its pointer is one.
func TestVerify_ARelatedEntryIsHeldAsAProvenanceIs(t *testing.T) {
	t.Parallel()
	doc := validDoc()
	doc.Sources = oneSource()
	diagnostic := ir.NewDiagnostic(ir.SeverityWarning, "openapi/x", "m", ir.Provenance{})
	diagnostic.Related = []ir.Related{
		{Role: ir.RelatedPrecedent, Provenance: ir.Provenance{Source: 9}},
		{Role: ir.RelatedPrecedent, Provenance: ir.Provenance{Pointer: "no-slash"}},
		{Role: ir.RelatedPrecedent, Provenance: ir.Provenance{Pointer: "/a"}},
	}
	doc.Diagnostics = []ir.Diagnostic{diagnostic}

	got := verifyDeclared(doc)
	assert.Equal(t, []string{"document.Diagnostics[0].Related[0].Provenance"}, violationPaths(got, "ir/provenance-source-out-of-range"))
	assert.Equal(t, []string{"document.Diagnostics[0].Related[1].Provenance"}, violationPaths(got, "ir/provenance-pointer-malformed"))
}

// TestVerify_ARelatedEntryNamesSomething holds every related entry to naming a
// place or a node: one on NoSource naming no node concerns nothing, whatever
// its role, and a decided one draws its own code beside. An entry naming a
// source, the whole of it or a pointer, or a node, names something, and a
// decided entry pointing into a source but naming no node draws only the code
// of its role.
func TestVerify_ARelatedEntryNamesSomething(t *testing.T) {
	t.Parallel()
	doc := validDoc()
	doc.Sources = oneSource()
	diagnostic := ir.NewDiagnostic(ir.SeverityWarning, "openapi/x", "m", ir.Provenance{})
	diagnostic.Related = []ir.Related{
		{Role: ir.RelatedPrecedent, Provenance: ir.Provenance{Source: ir.NoSource}},
		{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Source: ir.NoSource}},
		{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Pointer: "/a"}},
		{Role: ir.RelatedPrecedent, Provenance: ir.Provenance{}},
		{Role: ir.RelatedPrecedent, Provenance: ir.Provenance{Source: ir.NoSource, Node: "property/x/a"}},
		{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Source: ir.NoSource, Node: "property/x/a"}},
	}
	doc.Diagnostics = []ir.Diagnostic{diagnostic}

	got := verifyDeclared(doc)

	assert.Equal(t, []string{"document.Diagnostics[0].Related[0].Provenance", "document.Diagnostics[0].Related[1].Provenance"},
		violationPaths(got, "ir/empty-related"))
	assert.Equal(t, []string{"document.Diagnostics[0].Related[1].Provenance", "document.Diagnostics[0].Related[2].Provenance"},
		violationPaths(got, "ir/empty-related-provenance"))
	for _, violation := range got {
		if violation.Code == "ir/empty-related" {
			assert.Equal(t, "diagnostic's related entry names no place and no node", violation.Message)
		}
	}
}

// TestVerify_ADecidedEntryNamesItsNode holds a related entry saying the
// finding decided a node to naming one, and leaves every other role and a
// named one alone.
func TestVerify_ADecidedEntryNamesItsNode(t *testing.T) {
	t.Parallel()
	doc := validDoc()
	doc.Sources = oneSource()
	diagnostic := ir.NewDiagnostic(ir.SeverityWarning, "openapi/x", "m", ir.Provenance{})
	diagnostic.Related = []ir.Related{
		{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Source: ir.NoSource, Node: "property/x/a"}},
		{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Source: ir.NoSource}},
		{Role: ir.RelatedPrecedent, Provenance: ir.Provenance{Pointer: "/a"}},
	}
	doc.Diagnostics = []ir.Diagnostic{diagnostic}

	got := verifyDeclared(doc)
	assert.Equal(t, []string{"document.Diagnostics[0].Related[1].Provenance"}, violationPaths(got, "ir/empty-related-provenance"))
	for _, violation := range got {
		if violation.Code == "ir/empty-related-provenance" {
			assert.Equal(t, "diagnostic's related entry says the finding decided a node and names none", violation.Message)
		}
	}
}

// TestVerify_ADecidedEntryNamesANodeTheDocumentHolds holds a related entry
// saying the finding decided a node to one the document holds: a type of its
// registry, or a property a model of it declares. One naming a node pruning
// removed, or never minted, sends a consumer listing what the finding decided
// to nothing. Every other role, and a decided entry naming no node, which
// ir/empty-related-provenance reports, is left to the checks of its own.
func TestVerify_ADecidedEntryNamesANodeTheDocumentHolds(t *testing.T) {
	t.Parallel()
	doc := validDoc()
	model, ok := doc.Types["type/x/Model"].(*ir.Model)
	require.True(t, ok)
	model.Properties = []ir.Property{{ID: "property/x/Model/a", Name: named("a"), WireName: "a",
		Type: ir.TypeRef{Target: "type/x/Model"}}}
	decided := func(node string) ir.Related {
		return ir.Related{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Source: ir.NoSource, Node: node}}
	}
	first := ir.NewDiagnostic(ir.SeverityInfo, "openapi/x", "m", ir.Provenance{Source: ir.NoSource})
	first.Related = []ir.Related{decided("property/x/Model/a"), decided("type/x/Model"), decided("property/x/Gone/a")}
	second := ir.NewDiagnostic(ir.SeverityInfo, "openapi/x", "m", ir.Provenance{Source: ir.NoSource})
	second.Related = []ir.Related{
		{Role: ir.RelatedPrecedent, Provenance: ir.Provenance{Source: ir.NoSource, Node: "property/x/Kept/a"}},
		decided("type/x/Gone"), decided(""),
	}
	doc.Diagnostics = []ir.Diagnostic{first, second}

	got := verifyDeclared(doc)

	assert.Equal(t, []string{"document.Diagnostics[0].Related[2].Provenance", "document.Diagnostics[1].Related[1].Provenance"},
		violationPaths(got, "ir/dangling-decided-node"))
	for _, violation := range got {
		if violation.Code == "ir/dangling-decided-node" {
			assert.Contains(t, violation.Message, `"property/x/Gone/a"`)
			break
		}
	}
}
