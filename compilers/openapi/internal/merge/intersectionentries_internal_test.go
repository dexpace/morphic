// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// entryKeptAt is an entry kept verbatim holding value under reason, written at the
// keyword below the nth declaration declsOf gives.
func entryKeptAt(count int, keyword, value string, reason ir.UnmodeledReason) ir.UnmodeledEntry {
	return ir.UnmodeledEntry{Reason: reason, Value: ir.RawValue(value), Provenance: ptrAt(declaredAt(count) + jsontext.Pointer("/"+keyword))}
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
			unmodeled := ir.Unmodeled{"openapi:minimum": entryKeptAt(n, "minimum", value, ir.ReasonDegradedLowering)}
			if n < 2 {
				unmodeled["openapi:maximum"] = entryKeptAt(n, "maximum", "9", ir.ReasonDegradedLowering)
			}
			if n > 0 {
				unmodeled["openapi:readOnly"] = entryKeptAt(n, "readOnly", "true", ir.ReasonUnimplemented)
			}
			targets[n] = ir.TypeID("type/s" + string(rune('0'+n)))
			reg[targets[n]] = hoisted(n, &ir.Scalar{ID: targets[n], Base: &text, Unmodeled: unmodeled})
		}
		stubbed, recorded := stubMerger(reg)

		got := stubbed.fold(declsOf(targets...))

		require.Equal(t, composedAt(foldKey), got.Type.Target, "reversed %v", reversed)
		node := openapitest.RequireKind[*ir.Scalar](t, reg[got.Type.Target])
		assert.Empty(t, cmp.Diff(map[string]entryRow{
			"openapi:maximum":                 {"9", ir.ReasonDegradedLowering, declaredAt(0) + "/maximum"},
			"openapi:readOnly":                {"true", ir.ReasonUnimplemented, declaredAt(1) + "/readOnly"},
			"openapi:allOf/0/properties/data": {`{"minimum":` + values[0] + `}`, ir.ReasonDegradedLowering, declaredAt(0)},
			"openapi:allOf/1/properties/data": {`{"minimum":` + values[1] + `}`, ir.ReasonDegradedLowering, declaredAt(1)},
			"openapi:allOf/2/properties/data": {`{"minimum":` + values[2] + `}`, ir.ReasonDegradedLowering, declaredAt(2)},
		}, rowsOf(node.Unmodeled), cmp.AllowUnexported(entryRow{})), "reversed %v (-want +got)", reversed)
		assert.Equal(t, []string{diag.DegradedConstruct + " " + string(declaredAt(0)), diag.DegradedConstruct + " " + string(declaredAt(1)),
			diag.DegradedConstruct + " " + string(declaredAt(2))}, foldKeepsReports(*recorded), "reversed %v", reversed)
		assert.Len(t, *recorded, 3, "nothing else is reported: %v", *recorded)
		assert.Empty(t, got.Unmodeled, "no declaration is kept verbatim beside the field")
	}
}

// TestIntersectionEntries_KeepsNothingAnotherModelBringsOrTheEnumKeepsWhole pins the
// keyword a declaration another model brings keeps apart, which stays on its
// own node, the enum of no member, which keeps each declaration whole and so
// only what is kept alike, and an entry no object can hold, which fails the
// build.
func TestIntersectionEntries_KeepsNothingAnotherModelBringsOrTheEnumKeepsWhole(t *testing.T) {
	t.Parallel()
	text := primitiveRef(ir.PrimitiveString)
	node := func(count int, minimum string) ir.TypeDef {
		return &ir.Scalar{Base: &text, Unmodeled: ir.Unmodeled{
			"openapi:minimum": entryKeptAt(count, "minimum", minimum, ir.ReasonDegradedLowering),
			"openapi:maximum": entryKeptAt(count, "maximum", "9", ir.ReasonDegradedLowering),
		}}
	}
	stubbed, _ := stubMerger(narrowingRegistry())
	decls := declsOf("type/a", "type/b")
	decls[1].via = &composedEntry{target: "type/other", at: "/other"}
	reports := &foldReports{merger: &stubbed.Merger, declarations: decls, notes: make([][]note, 2)}
	b := builder{reports: reports, fieldPointer: foldKey}
	all := []member{{decl: 0}, {decl: 1}}
	nodes := []ir.TypeDef{node(0, "1"), node(1, "2")}

	assert.Equal(t, []string{"openapi:allOf/0/properties/data", "openapi:maximum"},
		slices.Sorted(maps.Keys(b.intersectionEntries(nodes[0].Common().Unmodeled, all, nodes, false, true))), "one another model brings stays there")
	assert.Equal(t, []string{"openapi:maximum"}, slices.Sorted(maps.Keys(b.intersectionEntries(nodes[0].Common().Unmodeled, all, nodes, true, true))),
		"an enum keeping each declaration whole keeps only what is kept alike")
	assert.False(t, b.failed)

	broken := node(1, "{")
	b.intersectionEntries(nodes[0].Common().Unmodeled, []member{{decl: 0}, {decl: 0}}, []ir.TypeDef{nodes[0], broken}, false, true)
	assert.True(t, b.failed, "an entry no object holds fails the build")
}

// TestFold_KeptTextBoundsIntersectByKeyword pins lengths declarations keep
// verbatim with no IR home, as a text bound over a text of another kind is:
// the declarations intersect, the narrowest under the plain key, the least maximum
// and the greatest minimum, as the first written giving it keeps it, and each
// other declaration's under its own key, with one info, in both orders.
func TestFold_KeptTextBoundsIntersectByKeyword(t *testing.T) {
	t.Parallel()
	uuid := primitiveRef(ir.PrimitiveUUID)
	for _, tc := range []struct {
		name, keyword string
		values        [3]string
		plain         string
	}{
		{"maximums", "maxLength", [3]string{"40", "36", "36"}, "36"},
		{"minimums", "minLength", [3]string{"30", "36", "32"}, "36"},
	} {
		for _, reversed := range []bool{false, true} {
			values := tc.values
			if reversed {
				values = [3]string{values[2], values[1], values[0]}
			}
			reg := narrowingRegistry()
			targets := make([]ir.TypeID, 3)
			for n, value := range values {
				targets[n] = ir.TypeID("type/s" + strconv.Itoa(n))
				reg[targets[n]] = hoisted(n, &ir.Scalar{ID: targets[n], Base: &uuid,
					Unmodeled: ir.Unmodeled{"openapi:" + tc.keyword: entryKeptAt(n, tc.keyword, value, ir.ReasonUnimplemented)}})
			}
			stubbed, recorded := stubMerger(reg)

			got := stubbed.fold(declsOf(targets...))

			node := openapitest.RequireKind[*ir.Scalar](t, reg[got.Type.Target], "%s, reversed %v", tc.name, reversed)
			from := slices.Index(values[:], tc.plain)
			want := map[string]entryRow{"openapi:" + tc.keyword: {tc.plain, ir.ReasonUnimplemented, declaredAt(from) + jsontext.Pointer("/"+tc.keyword)}}
			var reports []string
			for n, value := range values {
				if value != tc.plain {
					want["openapi:allOf/"+strconv.Itoa(n)+"/properties/data"] = entryRow{`{"` + tc.keyword + `":` + value + `}`,
						ir.ReasonDegradedLowering, declaredAt(n)}
					reports = append(reports, diag.DegradedConstruct+" "+string(declaredAt(n)))
				}
			}
			assert.Equal(t, composedAt(foldKey), got.Type.Target, "%s, reversed %v", tc.name, reversed)
			assert.Empty(t, cmp.Diff(want, rowsOf(node.Unmodeled), cmp.AllowUnexported(entryRow{})), "%s, reversed %v (-want +got)", tc.name, reversed)
			assert.Equal(t, reports, foldKeepsReports(*recorded), "%s, reversed %v", tc.name, reversed)
			assert.Len(t, *recorded, len(reports), "%s, reversed %v: nothing else is reported", tc.name, reversed)
		}
	}
}

// TestKeptLength_ReadsALengthKeptAsACount pins which entries the fold reads as
// a kept length: minLength or maxLength under its own key, written as a count,
// and no other key, no count that is no whole number at least zero.
func TestKeptLength_ReadsALengthKeptAsACount(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		key, value string
		want       bool
	}{
		{"openapi:maxLength", "3", true},
		{"openapi:minLength", "0", true},
		{"openapi:maxLength/inner", "3", false},
		{"openapi:minimum", "3", false},
		{"openapi:maxLength", "-1", false},
		{"openapi:maxLength", `"3"`, false},
	} {
		_, _, ok := keptLength(tc.key, ir.UnmodeledEntry{Value: ir.RawValue(tc.value)})
		assert.Equal(t, tc.want, ok, "%s %s", tc.key, tc.value)
	}
}

// TestTypeJudge_KeptLengthsAreReadAsBounds pins two nodes of a text kind
// keeping lengths: apart, they intersect; one keeping a length the other does
// not is narrower; alike, they are one type; a length that is no count is read
// as any kept entry, and one kept on an integer, saying nothing, decides
// nothing.
func TestTypeJudge_KeptLengthsAreReadAsBounds(t *testing.T) {
	t.Parallel()
	uuid, integer := primitiveRef(ir.PrimitiveUUID), primitiveRef(ir.PrimitiveInteger)
	scalar := func(id ir.TypeID, count int, base ir.TypeRef, unmodeled ir.Unmodeled) *ir.Scalar {
		return hoisted(count, &ir.Scalar{ID: id, Base: &base, Unmodeled: unmodeled})
	}
	length := func(count int, value string) ir.Unmodeled {
		return ir.Unmodeled{"openapi:maxLength": entryKeptAt(count, "maxLength", value, ir.ReasonUnimplemented)}
	}
	reg := narrowingRegistry()
	reg["type/u40"], reg["type/u36"] = scalar("type/u40", 0, uuid, length(0, "40")), scalar("type/u36", 1, uuid, length(1, "36"))
	reg["type/u40-again"] = scalar("type/u40-again", 1, uuid, length(1, "40"))
	reg["type/u-documented"] = scalar("type/u-documented", 1, uuid, nil)
	reg["type/u-documented"].Common().Docs.Description = "documented"
	reg["type/u-text"], reg["type/u-text2"] = scalar("type/u-text", 0, uuid, length(0, `"40"`)), scalar("type/u-text2", 1, uuid, length(1, `"36"`))
	reg["type/i40"], reg["type/i36"] = scalar("type/i40", 0, integer, length(0, "40")), scalar("type/i36", 1, integer, length(1, "36"))
	stubbed, _ := stubMerger(reg)
	judgeAt := stubbed.judgeAt(sitesAt(declaredAt(0)), sitesAt(declaredAt(1)))
	for _, tc := range []struct {
		name string
		a, b ir.TypeID
		want relation
	}{
		{"lengths apart", "type/u40", "type/u36", relIntersect},
		{"lengths alike", "type/u40", "type/u40-again", relSame},
		{"a length beside docs", "type/u40", "type/u-documented", relIntersect},
		{"docs beside a length", "type/u-documented", "type/u40", relIntersect},
		{"lengths that are no counts", "type/u-text", "type/u-text2", relOverlap},
		{"lengths on integers", "type/i40", "type/i36", relSame},
	} {
		assert.Equal(t, tc.want, judgeAt.relate(ref(tc.a), ref(tc.b)), tc.name)
	}
}

// TestIntersectionEntries_ALengthNotEveryHolderKeepsAsACountIsKeptApart pins a
// length two nodes keep apart where one keeps it as no count: no narrowest is
// read, and each declaration keeps its own under its key.
func TestIntersectionEntries_ALengthNotEveryHolderKeepsAsACountIsKeptApart(t *testing.T) {
	t.Parallel()
	uuid := primitiveRef(ir.PrimitiveUUID)
	node := func(count int, value string) ir.TypeDef {
		return &ir.Scalar{Base: &uuid, Unmodeled: ir.Unmodeled{"openapi:maxLength": entryKeptAt(count, "maxLength", value, ir.ReasonUnimplemented)}}
	}
	stubbed, _ := stubMerger(narrowingRegistry())
	b := builder{reports: &foldReports{merger: &stubbed.Merger, declarations: declsOf("type/a", "type/b"), notes: make([][]note, 2)}, fieldPointer: foldKey}
	nodes := []ir.TypeDef{node(0, "3"), node(1, `"4"`)}

	got := b.intersectionEntries(nodes[0].Common().Unmodeled, []member{{decl: 0}, {decl: 1}}, nodes, false, true)

	assert.Equal(t, []string{"openapi:allOf/0/properties/data", "openapi:allOf/1/properties/data"}, slices.Sorted(maps.Keys(got)))
}

// TestFold_LengthsSayingNothingAreKeptUnderEachDeclaration pins lengths two integer
// declarations keep apart: saying nothing beside an integer's values, they are no
// bound, so each is kept under its declaration's key and none under its own.
func TestFold_LengthsSayingNothingAreKeptUnderEachDeclaration(t *testing.T) {
	t.Parallel()
	integer := primitiveRef(ir.PrimitiveInteger)
	reg := narrowingRegistry()
	for n, value := range []string{"3", "4"} {
		id := ir.TypeID("type/i" + strconv.Itoa(n))
		reg[id] = hoisted(n, &ir.Scalar{ID: id, Base: &integer,
			Unmodeled: ir.Unmodeled{"openapi:maxLength": entryKeptAt(n, "maxLength", value, ir.ReasonDegradedLowering)}})
	}
	stubbed, _ := stubMerger(reg)

	got := stubbed.fold(declsOf("type/i0", "type/i1"))

	node := openapitest.RequireKind[*ir.Scalar](t, reg[got.Type.Target])
	assert.Equal(t, []string{"openapi:allOf/0/properties/data", "openapi:allOf/1/properties/data"}, slices.Sorted(maps.Keys(node.Unmodeled)))
}
