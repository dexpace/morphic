// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// TestRefConjunction_ABareRefHoistsNoNode holds that a $ref to a string or an
// object writing nothing beside it is a use of the target at every position:
// no anonymous node stands there or names the target as its base, and a
// component over a string is the alias that owns it.
func TestRefConjunction_ABareRefHoistsNoNode(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0"} {
		for _, target := range []string{"Obj", "Str"} {
			for _, site := range conjSites {
				if site.name == "component" && target == "Obj" {
					continue // a component over an object is a model, which a bare $ref makes only from now on
				}
				t.Run(fmt.Sprintf("%s/%s/%s", version, target, site.name), func(t *testing.T) {
					t.Parallel()
					requireNothingHoisted(t, version, target, site, "{"+refTo(target)+"}")
				})
			}
		}
	}
}

// TestRefConjunction_TwoUnionsOnEntriesLowerTheOneOfWhicheverEntryWritesIt holds
// that a oneOf and an anyOf on two entries beside a body, in either order of the
// entries, distribute the oneOf and keep the anyOf whole once, on the Union.
func TestRefConjunction_TwoUnionsOnEntriesLowerTheOneOfWhicheverEntryWritesIt(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0"} {
		for _, name := range []string{"Entries", "EntriesRev"} {
			t.Run(version+"/"+name, func(t *testing.T) {
				t.Parallel()
				doc, _ := compileUnrefused(t, admissionSpec(version, "", "Use: "+twoUnionShapes[name]))
				requireOneOfDistributed(t, doc)
			})
		}
	}
}

// TestRefConjunction_KeywordsAnOverlayWritesBesideARefConjoinAsWritten holds
// that an overlay's update writing keywords beside a $ref makes the same
// conjunction the source would: a bound and a description beside a $ref to a
// string are the alias's own, and a oneOf of bounds beside one at a property
// is validation logic, kept once on the node over the target standing at the
// property, as the body's node keeps such a union at a property in every
// spelling.
func TestRefConjunction_KeywordsAnOverlayWritesBesideARefConjoinAsWritten(t *testing.T) {
	t.Parallel()
	doc, diags := compileWithPatch(t, `openapi: 3.1.0
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    T: {type: string}
    U: {$ref: '#/components/schemas/T'}
    H: {type: object, properties: {p: {$ref: '#/components/schemas/T'}}}
`, `overlay: 1.0.0
info: {title: p, version: '1'}
actions:
  - target: $.components.schemas.U
    update: {description: d, minLength: 2}
  - target: $.components.schemas.H.properties.p
    update: {description: e, oneOf: [{minLength: 1}, {maxLength: 5}]}
`)
	requireErrorsAndWarnings(t, diags, nil)
	scalar, ok := kindNode(t, doc, componentID("U")).(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, scalar.Base)
	assert.Equal(t, componentID("T"), scalar.Base.Target)
	assert.Equal(t, "d", scalar.Docs.Description)
	require.NotNil(t, scalar.Constraints)
	require.NotNil(t, scalar.Constraints.MinLength)
	assert.Equal(t, int64(2), *scalar.Constraints.MinLength)
	assert.Empty(t, scalar.Unmodeled)

	model := requireModelNode(t, doc, componentID("H"))
	property, ok := propertyByWire(model, "p")
	require.True(t, ok)
	node, ok := kindNode(t, doc, property.Type.Target).(*ir.Scalar)
	require.True(t, ok, "the property names a node of its own")
	require.NotNil(t, node.Base)
	assert.Equal(t, componentID("T"), node.Base.Target, "over the target")
	assert.Equal(t, "e", node.Docs.Description)
	assert.Equal(t, ir.ReasonValidationOnly, unmodeledEntry(t, node.Unmodeled, "openapi:oneOf").Reason)
	assert.Len(t, node.Unmodeled, 1)
	assert.Empty(t, property.Unmodeled, "the property keeps nothing of its own")
}

// TestRefConjunction_ACarrierOfAnAllOfOfOneRefReadsItsTargetsDocs holds that a
// property or a parameter whose schema is an allOf of one $ref saying nothing
// is the use of the target a bare $ref is: no node stands between them, and the
// carrier reads the target's description as it does through the bare $ref.
func TestRefConjunction_ACarrierOfAnAllOfOfOneRefReadsItsTargetsDocs(t *testing.T) {
	t.Parallel()
	params := make([]ir.Parameter, 0, 2)
	for _, schema := range []string{"{" + refTo("Doc") + "}", "{allOf: [{" + refTo("Doc") + "}]}"} {
		paths := "paths:\n  /a:\n    get:\n      parameters:\n        - {name: q, in: query, schema: " + schema +
			"}\n      responses: {'200': {description: ok}}\n"
		doc, diags := compileUnrefused(t, admissionSpec("3.1.0", paths,
			"Doc: {type: object, description: the target's own, properties: {a: {type: string}}}",
			"Holder: {type: object, properties: {p: "+schema+"}}"))
		requireErrorsAndWarnings(t, diags, nil)
		property, ok := propertyByWire(requireModelNode(t, doc, componentID("Holder")), "p")
		require.True(t, ok)
		assert.Equal(t, componentID("Doc"), property.Type.Target, schema)
		assert.Equal(t, "the target's own", property.Docs.Description, schema)
		operation := operationAt(t, doc, "GET", "/a")
		require.Len(t, operation.Params, 1)
		assert.Equal(t, componentID("Doc"), operation.Params[0].Type.Target, schema)
		params = append(params, operation.Params[0])
	}
	assert.Equal(t, params[0].Docs, params[1].Docs, "the parameter reads the docs alike in either spelling")
}

// TestRefConjunction_ABoundBesideAValueSetIsHeldOnItsNode holds that a bound
// of the value kind, written beside a value set narrowing a $ref, is held once
// in the Constraints of the Enum the position lowers to (GitHub #2004), and the
// beaten $ref kept once on it, whether the value set is written beside the
// $ref, beside an allOf of it or on an entry of that allOf, at a component and
// at a property. Where the $ref is read beside a value set turns on the
// keyword-reach decisions.
func TestRefConjunction_ABoundBesideAValueSetIsHeldOnItsNode(t *testing.T) {
	t.Parallel()
	for name, schema := range map[string]string{
		"beside the $ref":   "{" + refTo("Str") + ", enum: [a, b], pattern: '^a'}",
		"beside an allOf":   "{allOf: [{" + refTo("Str") + "}], enum: [a, b], pattern: '^a'}",
		"on an allOf entry": "{allOf: [{" + refTo("Str") + "}, {enum: [a, b]}], pattern: '^a'}",
	} {
		for _, site := range conjSites[:2] {
			doc, diags := compileUnrefused(t, site.write("3.1.0", schema, conjTargets["Str"]))
			at := name + " at " + site.name
			id := ir.TypeID("type/anonymous" + site.pointer)
			if site.name == "component" {
				id = componentID("Use")
			}
			enum, ok := kindNode(t, doc, id).(*ir.Enum)
			require.True(t, ok, at)
			assert.ElementsMatch(t, []string{"openapi:$ref"}, slices.Collect(maps.Keys(enum.Unmodeled)), at)
			assert.Equal(t, &ir.Constraints{Pattern: "^a"}, enum.Constraints, at)
			assert.Equal(t, 1, degradedInfosUnder(diags, site.pointer), "%s: one report, for the $ref kept", at)
		}
	}
}

// TestRefConjunction_AKeptRefsSiblingsAreKeptEachUnderItsOwnKey holds that a
// $ref a value set passes over is kept under openapi:$ref alone, and each
// keyword beside it, beside the $ref or on its entry, under its own key and
// reason: a note is the node's, a format degraded, an unknown keyword out of
// scope, an extension a vendor's, while a bound of the kind the enum lists is
// held in the Enum's Constraints (GitHub #2004). Beside an object, which the
// string shares no kind with, the bottom keeps each keyword the position
// writes under its plain key and each entry, its $ref inside, under its
// entry key.
func TestRefConjunction_AKeptRefsSiblingsAreKeptEachUnderItsOwnKey(t *testing.T) {
	t.Parallel()
	const siblings = "description: d, maxLength: 9, format: email, foo: bar, x-v: 1"
	ref := refTo("Str")
	object := "{type: object, properties: {p: {type: string}}}"
	ownKeys := map[string]ir.UnmodeledReason{
		"openapi:$ref":   ir.ReasonDegradedLowering,
		"openapi:format": ir.ReasonDegradedLowering, "openapi:foo": ir.ReasonOutOfScope,
		"openapi:x-v": ir.ReasonVendorExtension,
	}
	for name, tc := range map[string]struct {
		schema string
		want   []string
	}{
		"a value set, beside the $ref":   {"{" + ref + ", " + siblings + ", enum: [a]}", nil},
		"a value set, on an entry":       {"{allOf: [{" + ref + ", " + siblings + "}], enum: [a]}", nil},
		"a composition, beside the $ref": {"{" + ref + ", " + siblings + ", allOf: [" + object + "]}", []string{"openapi:$ref", "openapi:allOf/0", "openapi:foo", "openapi:format", "openapi:maxLength", "openapi:x-v"}},
		"a composition, on an entry":     {"{allOf: [{" + ref + ", " + siblings + "}, " + object + "]}", []string{"openapi:allOf/0", "openapi:allOf/1"}},
	} {
		doc, _ := compileAnnotationSpec(t, "kept", admissionSpec("3.1.0", "", conjTargets["Str"], "Use: "+tc.schema))
		node := kindNode(t, doc, componentID("Use"))
		kept := node.Common().Unmodeled
		if tc.want != nil {
			assert.ElementsMatch(t, tc.want, slices.Collect(maps.Keys(kept)), "%s: the bottom's keys", name)
			if entry, ok := kept["openapi:allOf/0"]; ok && name == "a composition, on an entry" {
				assert.Contains(t, string(entry.Value), "#/components/schemas/Str", "%s: the entry holds its $ref", name)
			}
			continue
		}
		got := map[string]ir.UnmodeledReason{}
		for key, entry := range kept {
			got[key] = entry.Reason
		}
		assert.Equal(t, ownKeys, got, name)
		assert.JSONEq(t, `"#/components/schemas/Str"`, string(kept["openapi:$ref"].Value), "%s: the reference's text alone", name)
		assert.Equal(t, "d", node.Common().Docs.Description, "%s: the note is the node's", name)
		enum, isEnum := node.(*ir.Enum)
		require.True(t, isEnum, name)
		assert.Equal(t, &ir.Constraints{MaxLength: new(int64(9))}, enum.Constraints, "%s: the bound is the Enum's", name)
	}
}

// TestRefConjunction_AFailedRefBesideKeywordsIsKeptAsBesideAnAllOfOfIt holds
// that a $ref naming nothing written beside keywords is the conjunction
// `{allOf: [{$ref: …}], …}` writes, which admits every kind and cuts nothing:
// in both spellings the position lowers as the keywords alone do, its note
// and bound on the node, the reference's text kept under openapi:$ref, and the
// failure reported once.
func TestRefConjunction_AFailedRefBesideKeywordsIsKeptAsBesideAnAllOfOfIt(t *testing.T) {
	t.Parallel()
	const keywords = "description: why, minLength: 2, x-a: 1"
	for _, version := range []string{"3.0.3", "3.1.0"} {
		for name, schema := range map[string]string{
			"beside the $ref": "{$ref: '#/components/schemas/Ghost', " + keywords + "}",
			"beside an allOf": "{allOf: [{$ref: '#/components/schemas/Ghost'}], " + keywords + "}",
		} {
			at := version + ", " + name
			doc := requireLowersWithoutRefs(t, version, []string{"Use: " + schema},
				[]string{"$ref: '#/components/schemas/Ghost', ", "allOf: [{$ref: '#/components/schemas/Ghost'}], "}, 1)
			use, ok := doc.Types[componentID("Use")].(*ir.Scalar)
			require.True(t, ok, "%s: the keywords alone are a scalar, got %T", at, doc.Types[componentID("Use")])
			assert.Equal(t, "why", use.Docs.Description, at)
			assert.Equal(t, &ir.Constraints{MinLength: new(int64(2))}, use.Constraints, at)
			assert.JSONEq(t, `"#/components/schemas/Ghost"`, string(use.Unmodeled["openapi:$ref"].Value), at)
		}
	}
}
