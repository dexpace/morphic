// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// keptBy is an entry kept verbatim holding value under reason, written at the
// keyword below the nth declaration declsOf gives.
func keptBy(n int, keyword, value string, reason ir.UnmodeledReason) ir.UnmodeledEntry {
	return ir.UnmodeledEntry{Reason: reason, Value: ir.RawValue(value), Provenance: ptrAt(declaredAt(n) + jsontext.Pointer("/"+keyword))}
}

// entryRow is what a test reads of one entry: its value, reason and where it
// is written.
type entryRow struct {
	value   string
	reason  ir.UnmodeledReason
	pointer jsontext.Pointer
}

// rowsOf reads unmodeled as entry rows.
func rowsOf(unmodeled ir.Unmodeled) map[string]entryRow {
	out := map[string]entryRow{}
	for key, entry := range unmodeled {
		out[key] = entryRow{string(entry.Value), entry.Reason, entry.Provenance.Pointer}
	}
	return out
}

// foldKeepsReports lists where the fold reported keeping keywords of a
// declaration apart, each its code and pointer.
func foldKeepsReports(diags []ir.Diagnostic) []string {
	var out []string
	for _, diagnostic := range diags {
		if strings.Contains(diagnostic.Message, "the other declarations write") {
			out = append(out, diagnostic.Code+" "+string(diagnostic.Provenance.Pointer))
		}
	}
	slices.Sort(out)
	return out
}

// TestFold_NodesKeepingAKeywordApartKeepItUnderEachDeclaration pins what a
// node built of copies keeps of what each keeps verbatim, in both orders of
// the declarations: a keyword one value is written under once, as the first
// written keeps it, under its reason, with no report; a keyword kept apart
// under the key of each declaration writing it, an object of what that one
// keeps apart, under degraded_lowering, with one info at it; and the field
// takes the node, minted at the fold's key.
func TestFold_NodesKeepingAKeywordApartKeepItUnderEachDeclaration(t *testing.T) {
	t.Parallel()
	text := primitiveRef(ir.PrimitiveString)
	for _, reversed := range []bool{false, true} {
		// values[n] is the minimum the nth declaration keeps; the first two
		// keep one maximum alike, and the rest one readOnly alike, the node
		// built from the first.
		values := []string{"1", "2", "1"}
		if reversed {
			slices.Reverse(values)
		}
		reg := narrowingRegistry()
		targets := make([]ir.TypeID, 3)
		for n, value := range values {
			unmodeled := ir.Unmodeled{"openapi:minimum": keptBy(n, "minimum", value, ir.ReasonDegradedLowering)}
			if n < 2 {
				unmodeled["openapi:maximum"] = keptBy(n, "maximum", "9", ir.ReasonDegradedLowering)
			}
			if n > 0 {
				unmodeled["openapi:readOnly"] = keptBy(n, "readOnly", "true", ir.ReasonNoIRHome)
			}
			targets[n] = ir.TypeID("type/s" + string(rune('0'+n)))
			reg[targets[n]] = hoisted(n, &ir.Scalar{ID: targets[n], Base: &text, Unmodeled: unmodeled})
		}
		stubbed, recorded := stubMerger(reg)

		got := stubbed.fold(declsOf(targets...))

		require.Equal(t, composedAt(foldKey), got.Type.Target, "reversed %v", reversed)
		node, ok := reg[got.Type.Target].(*ir.Scalar)
		require.True(t, ok)
		assert.Equal(t, map[string]entryRow{
			"openapi:maximum":                 {"9", ir.ReasonDegradedLowering, declaredAt(0) + "/maximum"},
			"openapi:readOnly":                {"true", ir.ReasonNoIRHome, declaredAt(1) + "/readOnly"},
			"openapi:allOf/0/properties/data": {`{"minimum":` + values[0] + `}`, ir.ReasonDegradedLowering, declaredAt(0)},
			"openapi:allOf/1/properties/data": {`{"minimum":` + values[1] + `}`, ir.ReasonDegradedLowering, declaredAt(1)},
			"openapi:allOf/2/properties/data": {`{"minimum":` + values[2] + `}`, ir.ReasonDegradedLowering, declaredAt(2)},
		}, rowsOf(node.Unmodeled), "reversed %v", reversed)
		assert.Equal(t, []string{diag.DegradedConstruct + " " + string(declaredAt(0)), diag.DegradedConstruct + " " + string(declaredAt(1)),
			diag.DegradedConstruct + " " + string(declaredAt(2))}, foldKeepsReports(*recorded), "reversed %v", reversed)
		assert.Len(t, *recorded, 3, "nothing else is reported: %v", *recorded)
		assert.Empty(t, got.Unmodeled, "no declaration is kept verbatim beside the field")
	}
}

// TestMeetEntries_KeepsNothingAnotherModelBringsOrTheEnumKeepsWhole pins the
// keyword a declaration another model brings keeps apart, which stays on its
// own node, the enum of no member, which keeps each declaration whole and so
// only what is kept alike, and an entry no object can hold, which fails the
// build.
func TestMeetEntries_KeepsNothingAnotherModelBringsOrTheEnumKeepsWhole(t *testing.T) {
	t.Parallel()
	text := primitiveRef(ir.PrimitiveString)
	node := func(n int, minimum string) ir.TypeDef {
		return &ir.Scalar{Base: &text, Unmodeled: ir.Unmodeled{
			"openapi:minimum": keptBy(n, "minimum", minimum, ir.ReasonDegradedLowering),
			"openapi:maximum": keptBy(n, "maximum", "9", ir.ReasonDegradedLowering),
		}}
	}
	stubbed, _ := stubMerger(narrowingRegistry())
	decls := declsOf("type/a", "type/b")
	decls[1].via = &composedEntry{target: "type/other", at: "/other"}
	f := &folding{g: &stubbed.Merger, decls: decls, field: foldKey, notes: make([][]note, 2)}
	b := builder{f: f}
	all := []member{{decl: 0}, {decl: 1}}
	nodes := []ir.TypeDef{node(0, "1"), node(1, "2")}

	assert.Equal(t, []string{"openapi:allOf/0/properties/data", "openapi:maximum"},
		slices.Sorted(maps.Keys(b.meetEntries(nodes[0].Common().Unmodeled, all, nodes, false))), "one another model brings stays there")
	assert.Equal(t, []string{"openapi:maximum"}, slices.Sorted(maps.Keys(b.meetEntries(nodes[0].Common().Unmodeled, all, nodes, true))),
		"an enum keeping each declaration whole keeps only what is kept alike")
	assert.False(t, b.failed)

	broken := node(1, "{")
	b.meetEntries(nodes[0].Common().Unmodeled, []member{{decl: 0}, {decl: 0}}, []ir.TypeDef{nodes[0], broken}, false)
	assert.True(t, b.failed, "an entry no object holds fails the build")
}
