// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// oneRefRestBranches are the branches the $ref-body rows write beside a body
// holding one $ref to B, a string: formats choosing a narrower primitive or
// none, bounds, the content vocabulary, $refs, one writing beside its $ref,
// and a branch restating B.
var oneRefRestBranches = []string{
	"{format: uuid, minLength: 2}", "{format: foo}", "{$ref: '#/components/schemas/U'}", "{$ref: '#/components/schemas/C'}",
	"{$ref: '#/components/schemas/C', description: c}", "{$ref: '#/components/schemas/U', maxLength: 3}", "{format: byte}",
	"{contentEncoding: base64}", "{format: email, contentEncoding: base64}", "{type: string}",
}

// equivalentSpec writes, beside B, U and C, the position P, the body written
// with a union of oneRefRestBranches, and Twin<i>, the allOf of equivalent, the
// body less its own bounds, and branch i.
func equivalentSpec(body, equivalent string) string {
	src := `    B: {type: string, maxLength: 40}
    U: {type: string, format: uuid}
    C: {type: string, pattern: '^c'}
    P: {` + body + `, oneOf: [`
	for i, branch := range oneRefRestBranches {
		if i > 0 {
			src += ", "
		}
		src += branch
	}
	src += "]}\n"
	for i, branch := range oneRefRestBranches {
		src += "    Twin" + string(rune('0'+i)) + ": {allOf: [{" + equivalent + "}, " + branch + "]}\n"
	}
	return src
}

// nodeView is node as a variant and its twin compare: its JSON with where it
// sits, its name, its notes and where what it keeps is written left out. A
// bound kept beside a root of another text is read by its reason and keyword
// alone, whether kept under its keyword or under the entry writing it, since a
// variant and its twin write it at different places.
func nodeView(t *testing.T, node ir.TypeDef) map[string]any {
	t.Helper()
	require.NotNil(t, node)
	raw, err := json.Marshal(node, json.Deterministic(true))
	require.NoError(t, err)
	var view map[string]any
	require.NoError(t, json.Unmarshal(raw, &view))
	for _, key := range []string{"id", "name", "provenance", "anonymous", "docs"} {
		delete(view, key)
	}
	if kept, ok := view["unmodeled"].(map[string]any); ok {
		var written []string
		for key, entry := range kept {
			fields := entry.(map[string]any)
			delete(fields, "provenance")
			if keyword, plain := strings.CutPrefix(key, "openapi:"); plain && slices.Contains([]string{"maxLength", "minLength", "pattern"}, keyword) {
				fields["value"] = map[string]any{keyword: fields["value"]}
			} else if !strings.Contains(key, "/") {
				continue
			}
			encoded, err := json.Marshal(fields, json.Deterministic(true))
			require.NoError(t, err)
			written = append(written, string(encoded))
			delete(kept, key)
		}
		slices.Sort(written)
		view["keptWhereWritten"] = written
	}
	return view
}

// useOf returns the target twin, a component's node, aliases where it holds
// nothing beside it, as a component's allOf naming one target lowers.
func useOf(equivalent ir.TypeDef) (ir.TypeID, bool) {
	alias, isScalar := equivalent.(*ir.Scalar)
	if !isScalar || alias.Base == nil || alias.Constraints != nil || alias.Encoding != nil || len(alias.Unmodeled) > 0 {
		return "", false
	}
	return alias.Base.Target, true
}

// TestUnionBeside_ARefBodyConjoinsEachBranchAsItsAllOf holds each variant of a
// union beside a body holding one $ref to a string to what the allOf of that
// $ref, a type written beside it, and its branch lowers to, written as a
// component: over a body that is the $ref alone, one writing a bound beside
// it, on an entry or the $ref's own object, and one writing its type. A
// variant whose allOf is a use of a shared target is that target. The Union
// keeps the body's length, which binds no uuid's or bytes' text, and holds
// none of B's bounds.
func TestUnionBeside_ARefBodyConjoinsEachBranchAsItsAllOf(t *testing.T) {
	t.Parallel()
	const ref = "$ref: '#/components/schemas/B'"
	for _, row := range []struct{ body, equivalent string }{
		{"allOf: [{" + ref + "}]", "allOf: [{" + ref + "}]"},
		{"allOf: [{" + ref + "}, {maxLength: 9}]", "allOf: [{" + ref + "}]"},
		{"allOf: [{" + ref + "}], type: string", "allOf: [{" + ref + "}], type: string"},
		{ref + ", maxLength: 9", ref},
	} {
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", equivalentSpec(row.body, row.equivalent)))
		openapitest.RequireNoErrorDiags(t, diags)
		union, ok := typeByName(doc, "P").(*ir.Union)
		require.True(t, ok, "%s: P is a Union of its conjoined branches; got %T", row.body, typeByName(doc, "P"))
		require.Len(t, union.Variants, len(oneRefRestBranches), row.body)
		assert.Nil(t, union.Constraints, "%s: neither B's bound nor the body's is the Union's", row.body)
		if row.body != row.equivalent {
			kept := union.Unmodeled["openapi:maxLength"]
			assert.Equal(t, ir.ReasonUnimplemented, kept.Reason, "%s: the body's length is kept", row.body)
			assert.JSONEq(t, "9", string(kept.Value), row.body)
		}
		for i, variant := range union.Variants {
			equivalent := typeByName(doc, "Twin"+string(rune('0'+i)))
			if use, isUse := useOf(equivalent); isUse {
				assert.Equal(t, use, variant.Type.Target, "%s: branch %d is the target its allOf uses", row.body, i)
				continue
			}
			assert.Equal(t, nodeView(t, equivalent), nodeView(t, doc.Types[variant.Type.Target]), "%s: branch %d lowers as its allOf", row.body, i)
		}
	}
}

// TestUnionBeside_ARefBodysBoundsAreTheUnionsAsInline holds a bound written
// beside a body's $ref, on an entry of the allOf or beside the $ref itself, to
// the Union's Constraints, as a bound beside a type written inline is, in the
// spellings a union beside such a body has, its variants each a string whose
// value is its text.
func TestUnionBeside_ARefBodysBoundsAreTheUnionsAsInline(t *testing.T) {
	t.Parallel()
	const union = "oneOf: [{format: email}, {format: hostname}]"
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    B: {type: string}
    Inline: {type: string, maxLength: 5, `+union+`}
    Entry: {allOf: [{$ref: '#/components/schemas/B'}, {maxLength: 5}], `+union+`}
    Sibling: {$ref: '#/components/schemas/B', maxLength: 5, `+union+`}
    UnionEntry: {allOf: [{$ref: '#/components/schemas/B', maxLength: 5}, {`+union+`}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	inline, ok := typeByName(doc, "Inline").(*ir.Union)
	require.True(t, ok)
	for _, name := range []string{"Entry", "Sibling", "UnionEntry"} {
		spelled, isUnion := typeByName(doc, name).(*ir.Union)
		require.True(t, isUnion, "%s; got %T", name, typeByName(doc, name))
		assert.Equal(t, inline.Constraints, spelled.Constraints, name)
		assert.Len(t, spelled.Variants, len(inline.Variants), name)
		assert.Empty(t, spelled.Unmodeled, "%s keeps nothing", name)
		for _, variant := range spelled.Variants {
			assert.Nil(t, doc.Types[variant.Type.Target].(*ir.Scalar).Constraints, "%s: no variant holds the body's bound", name)
		}
	}
}

// TestUnionBeside_ARefBodysNotesStayThePositions holds the notes of a body
// holding one $ref, its own and its entries', to the Union the position
// lowers to, each once, and a branch's to the variant conjoining it.
func TestUnionBeside_ARefBodysNotesStayThePositions(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    B: {type: string}
    Own: {allOf: [{$ref: '#/components/schemas/B'}], description: d, oneOf: [{format: uuid}, {format: date, description: b}]}
    Entry: {allOf: [{$ref: '#/components/schemas/B'}, {maxLength: 5, description: e}], oneOf: [{format: uuid}, {format: date}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, want := range map[string]string{"Own": "d", "Entry": "e"} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, "%s; got %T", name, typeByName(doc, name))
		assert.Equal(t, want, union.Docs.Description, name)
		require.Len(t, union.Variants, 2, name)
		assert.Empty(t, doc.Types[union.Variants[0].Type.Target].Common().Docs.Description, "%s: the body's notes are no variant's", name)
	}
	own := typeByName(doc, "Own").(*ir.Union)
	assert.Equal(t, "b", doc.Types[own.Variants[1].Type.Target].Common().Docs.Description, "a branch's notes are its variant's")
}

// TestUnionBeside_AHolderWritingMoreIsReadAsTheBody holds a union written on
// an allOf entry beside a second $ref to no body of one $ref, the entry's
// $ref kept, and one whose entry writes an allOf of its own to the body that
// allOf is a conjunct of: the Union keeps its bound, as written beside it.
func TestUnionBeside_AHolderWritingMoreIsReadAsTheBody(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    B: {type: string, maxLength: 40}
    X: {type: string, pattern: '^x'}
    Two: {allOf: [{$ref: '#/components/schemas/B'}, {$ref: '#/components/schemas/X', oneOf: [{format: uuid}, {format: date}]}]}
    Wrap: {allOf: [{$ref: '#/components/schemas/B'}, {oneOf: [{format: uuid}, {format: date}], allOf: [{maxLength: 5}]}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	two, ok := typeByName(doc, "Two").(*ir.Scalar)
	require.True(t, ok, "Two; got %T", typeByName(doc, "Two"))
	kept, isKept := two.Unmodeled["openapi:$ref"]
	require.True(t, isKept, "the entry's $ref is kept")
	assert.JSONEq(t, `"#/components/schemas/X"`, string(kept.Value))
	wrap, ok := typeByName(doc, "Wrap").(*ir.Union)
	require.True(t, ok, "Wrap; got %T", typeByName(doc, "Wrap"))
	assert.Len(t, wrap.Variants, 2)
	kept, isKept = wrap.Unmodeled["openapi:maxLength"]
	require.True(t, isKept, "the entry's own allOf is read")
	assert.Equal(t, ir.ReasonUnimplemented, kept.Reason, "a length binds no uuid's or date's value")
}

// TestUnionBeside_ABodyTypedApartIsNoRefBody holds a body whose type, written
// beside its $ref or on an entry of its allOf, names another kind than the
// $ref's target to no body of one $ref, alike in either spelling: its
// conjuncts share no value, which no variant conjoins.
func TestUnionBeside_ABodyTypedApartIsNoRefBody(t *testing.T) {
	t.Parallel()
	doc, _ := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    B: {type: string}
    Own: {allOf: [{$ref: '#/components/schemas/B'}], type: integer, oneOf: [{format: uuid}, {format: date}]}
    Entry: {allOf: [{$ref: '#/components/schemas/B'}, {type: integer}], oneOf: [{format: uuid}, {format: date}]}
`))
	for _, name := range []string{"Own", "Entry"} {
		_, isUnion := typeByName(doc, name).(*ir.Union)
		assert.False(t, isUnion, "%s's body is typed apart from its $ref", name)
	}
	assert.Equal(t, typeByName(doc, "Own").Kind(), typeByName(doc, "Entry").Kind(), "alike in either spelling")
}
