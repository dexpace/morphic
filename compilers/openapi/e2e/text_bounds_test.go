// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// textBoundsSpec writes a length, a pattern or a numeric bound beside each kind
// of value: an instant, a uuid, a url, base64 text, octets, a number carried
// as text, a string, the top type, an integer, and unions holding text, a
// number or an instant beside an integer, with a carrier over a shared uuid.
func textBoundsSpec() string {
	return admissionSpec("3.1.0", "",
		"Instant: {type: string, format: date-time, maxLength: 5}",
		"Id: {type: string, format: uuid, minLength: 36, pattern: '^[0-9a-f-]+$'}",
		"Link: {type: string, format: uri, maxLength: 9}",
		"Blob: {type: string, format: byte, minLength: 4, maxLength: 20}",
		"Bin: {type: string, format: binary, maxLength: 20}",
		"Num: {type: string, format: int64, maxLength: 3}",
		"NumMin: {type: string, format: int64, minimum: 3}",
		"Plain: {type: string, maxLength: 3}",
		"TopLength: {minLength: 2}",
		"TopMinimum: {minimum: 2}",
		"IntLength: {type: integer, maxLength: 3}",
		"Port: {anyOf: [{type: integer}, {type: string}], minimum: 1, maximum: 65535}",
		"TextOrInt: {anyOf: [{type: string}, {type: integer}], maxLength: 5}",
		"InstantOrInt: {anyOf: [{type: string, format: date-time}, {type: integer}], maxLength: 5}",
		"Holder: {type: object, properties: {wm: {type: string, format: uuid, maxLength: 36, minLength: 1}}}")
}

// textBoundRow is where one schema's bounds land: the keywords its node, or
// its carrier, keeps verbatim with no IR home, and the bounds its Constraints
// hold, by JSON member.
type textBoundRow struct {
	name string
	kept []string
	held []string
}

// heldMembers lists the JSON members constraints sets, uniqueItems aside.
func heldMembers(t *testing.T, constraints *ir.Constraints) []string {
	t.Helper()
	if constraints == nil {
		return nil
	}
	var out []string
	for member := range marshalToMap(t, constraints) {
		if member != "uniqueItems" {
			out = append(out, member)
		}
	}
	slices.Sort(out)
	return out
}

// keptNoHome lists the keywords unmodeled keeps with no IR home.
func keptNoHome(unmodeled ir.Unmodeled) []string {
	var out []string
	for key, entry := range unmodeled {
		if entry.Reason == ir.ReasonUnimplemented {
			out = append(out, key)
		}
	}
	slices.Sort(out)
	return out
}

// TestTextBounds_AKeywordOfTheTextBindsOnlyText holds a length, pattern or
// text format to a node whose value is that text, a string, the top type,
// octets, or a union whose text variants are strings: written of another
// kind's text, an instant, a uuid, a url, base64 or a number carried as text,
// it is kept verbatim with no IR home and one info at the keyword. A numeric
// bound binds a number carried as a number alone, and a bound applying to
// none of a node's kinds stays degraded, as at the base.
func TestTextBounds_AKeywordOfTheTextBindsOnlyText(t *testing.T) {
	t.Parallel()
	doc, diags := compileUnrefused(t, textBoundsSpec())
	for _, row := range []textBoundRow{
		{"Instant", []string{"openapi:maxLength"}, nil},
		{"Id", []string{"openapi:minLength", "openapi:pattern"}, nil},
		{"Link", []string{"openapi:maxLength"}, nil},
		{"Blob", []string{"openapi:maxLength", "openapi:minLength"}, nil},
		{"Bin", nil, []string{"maxLength"}},
		{"Num", []string{"openapi:maxLength"}, nil},
		{"NumMin", []string{"openapi:minimum"}, nil},
		{"Plain", nil, []string{"maxLength"}},
		{"TopLength", nil, []string{"minLength"}},
		{"TopMinimum", nil, []string{"min"}},
		{"IntLength", nil, nil},
		{"Port", nil, []string{"max", "min"}},
		{"TextOrInt", nil, []string{"maxLength"}},
		{"InstantOrInt", []string{"openapi:maxLength"}, nil},
	} {
		node := doc.Types[ir.TypeID("type/openapi/components/schemas/"+row.name)]
		require.NotNil(t, node, row.name)
		assert.Equal(t, row.kept, keptNoHome(node.Common().Unmodeled), "%s keeps", row.name)
		assert.Equal(t, row.held, heldMembers(t, heldConstraints(node)), "%s holds", row.name)
		for _, key := range row.kept {
			pointer := "/components/schemas/" + row.name + "/" + key[len("openapi:"):]
			assert.Equal(t, 1, infosAt(diags, diag.UnmodeledConstruct, pointer, ""), "one info at %s", pointer)
			assert.Zero(t, infosAt(diags, diag.DegradedConstruct, pointer, ""), "under the unmodeled-construct code at %s", pointer)
		}
	}
	intLength := openapitest.RequireKind[*ir.Scalar](t, doc.Types["type/openapi/components/schemas/IntLength"])
	assert.Equal(t, ir.ReasonDegradedLowering, intLength.Unmodeled["openapi:maxLength"].Reason, "a bound of no kind the node takes, as at the base")
}

// TestTextBounds_ACarrierOverASharedPrimitiveKeepsItsOwn holds a property over
// the shared uuid primitive writing two lengths: the carrier keeps both in its
// own Unmodeled with an info each, holds no Constraints, and no node is
// hoisted for it, as the golden spec's watermark ID is written.
func TestTextBounds_ACarrierOverASharedPrimitiveKeepsItsOwn(t *testing.T) {
	t.Parallel()
	doc, diags := compileUnrefused(t, textBoundsSpec())
	wm := componentMemberOf(t, doc, "Holder", "wm")
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveUUID), wm.Type.Target)
	assert.Nil(t, wm.Constraints)
	assert.Equal(t, []string{"openapi:maxLength", "openapi:minLength"}, keptNoHome(wm.Unmodeled))
	for _, keyword := range []string{"maxLength", "minLength"} {
		assert.Equal(t, 1, infosAt(diags, diag.UnmodeledConstruct, "/components/schemas/Holder/properties/wm/"+keyword, ""), keyword)
	}
	requireNoNodeAt(t, doc, "/components/schemas/Holder/properties/wm")
}

// TestTextBounds_TheFoldStillRefusesAnOverlongInstant holds what moving a
// length off an instant leaves: the fold reads the kept length through its
// source format, so it still refuses an over-long default another
// declaration writes, while passes, holding no source format, no longer
// reports the same default written beside its bound at one use.
func TestTextBounds_TheFoldStillRefusesAnOverlongInstant(t *testing.T) {
	t.Parallel()
	spec := admissionSpec("3.1.0", "",
		"F: {allOf: [{type: object, properties: {t: {type: string, format: date-time, maxLength: 5}}}, "+
			"{type: object, properties: {t: {type: string, format: date-time, default: '2024-01-01T00:00:00Z'}}}]}",
		"H: {type: object, properties: {at: {type: string, format: date-time, maxLength: 5, default: '2024-01-01T00:00:00Z'}}}")
	inBothAllOfOrders(t, spec, func(t *testing.T, spec string) {
		doc, diags := compiledAndValidated(t, spec)
		assert.Nil(t, componentMemberOf(t, doc, "F", "t").Default, "the fold refuses the default by the kept length")
		assert.Equal(t, 1, infosAt(diags, diag.DegradedConstruct, "", "refuses the default"), "and says so once")
		assert.NotNil(t, componentMemberOf(t, doc, "H", "at").Default, "a use keeps its own default")
		assert.Empty(t, codedPointers(diags, "pass/invalid-default-value"), "which passes no longer reads the kept length against")
	})
}
