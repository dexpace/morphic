// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// assertAllOfEntryInfersArray holds allof-entry-infers-array: an allOf entry
// claiming the array the policy reads the position as is its principal, so
// each allOf spelling is a use of the marked node its entry builds, as each
// flat spelling is that node, a bound beside it folding onto the use.
func assertAllOfEntryInfersArray(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	assert.Empty(t, degradedInfoPointers(diags), "nothing is kept")
	for name, kind := range map[string]ir.TypeKind{"Names": ir.KindList, "Pair": ir.KindTuple} {
		flat := kindNode(t, doc, componentID(name))
		assert.Equal(t, kind, flat.Kind(), name)
		assert.True(t, markedKindInference(flat), name)
		entry := kindNode(t, doc, componentID(name+"Entry"))
		assert.Equal(t, kind, entry.Kind(), "%sEntry is the node its entry builds", name)
		assert.True(t, markedKindInference(entry), "%sEntry's node is the policy's reading", name)
		assert.Equal(t, jsontext.Pointer("/components/schemas/"+name+"Entry"), entry.Common().Provenance.Pointer, name)
	}

	bounded := openapitest.RequireKind[*ir.List](t, doc.Types[componentID("NamesBounded")],
		"NamesBounded is the list its entry builds")
	require.NotNil(t, bounded.Constraints, "the bound folds onto the list")
	assert.Equal(t, new(int64(1)), bounded.Constraints.MinItems)

	tagged := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("Tagged")])
	properties := openapitest.PropertiesByWire(tagged.Properties)
	assert.Equal(t, ir.KindList, kindNode(t, doc, properties["flat"].Type.Target).Kind())
	assert.Equal(t, ir.KindList, kindNode(t, doc, properties["entry"].Type.Target).Kind())
	require.NotNil(t, properties["bounded"].Constraints)
	assert.Equal(t, new(int64(3)), properties["bounded"].Constraints.MaxItems, "the carrier holds the use's bound")

	operation := operationAt(t, doc, "GET", "/tags")
	require.Len(t, operation.Params, 1)
	assert.Equal(t, ir.KindList, kindNode(t, doc, operation.Params[0].Type.Target).Kind())
}

// assertRefUseBoundKeywords holds ref-use-bound-keywords: each carried use
// whose keywords beside its $ref to an object only bind the use names the
// object, holding the keyword, with no node at its position, and the component
// writing the same owns the Model over the object.
func assertRefUseBoundKeywords(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	filter := componentID("Filter")
	meeting := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("Meeting")])
	properties := openapitest.PropertiesByWire(meeting.Properties)
	for _, name := range []string{"owner", "draft", "parent", "audit"} {
		assert.Equal(t, filter, properties[name].Type.Target, "%s names the reference", name)
		assert.NotContains(t, doc.Types, ir.TypeID("type/anonymous/components/schemas/Meeting/properties/"+name), name)
	}
	assert.Equal(t, []ir.Lifecycle{ir.LifecycleRead, ir.LifecycleDelete, ir.LifecycleQuery}, properties["owner"].Visibility.Only)
	assert.Equal(t, properties["owner"].Visibility, properties["audit"].Visibility, "both spellings hold it alike")
	require.NotNil(t, properties["draft"].Default)
	assert.True(t, properties["parent"].Type.Nullable)

	operation := operationAt(t, doc, "GET", "/meetings")
	require.Len(t, operation.Params, 1)
	assert.Equal(t, filter, operation.Params[0].Type.Target)
	require.NotNil(t, operation.Params[0].Default)

	component := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("ReadOnlyFilter")],
		"a component owns the Model over the object")
	require.NotNil(t, component.Base)
	assert.Equal(t, filter, component.Base.Target)
	assert.Contains(t, component.Unmodeled, "openapi:readOnly")
}

// assertApplicatorSayingNothing holds silent-applicator: each applicator
// holding a schema that writes only a comment lowers as its twin holding `{}`
// does, the same kind over the same base, keeping the same keys under the same
// reasons, marked by no policy and reported where its twin is; and one holding
// a note stays a list.
func assertApplicatorSayingNothing(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	reportedUnder := func(name string) []string {
		var out []string
		for _, pointer := range degradedInfoPointers(diags) {
			rest, ok := strings.CutPrefix(string(pointer), "/components/schemas/"+name)
			if ok && (rest == "" || strings.HasPrefix(rest, "/")) {
				out = append(out, rest)
			}
		}
		return out
	}
	for saysNothing, empty := range map[string]string{"Comment": "Empty", "MapComment": "MapEmpty", "EntryComment": "EntryEmpty"} {
		got, want := kindNode(t, doc, componentID(saysNothing)), kindNode(t, doc, componentID(empty))
		assert.Equal(t, want.Kind(), got.Kind(), "%s lowers as %s", saysNothing, empty)
		if wantScalar, ok := want.(*ir.Scalar); ok {
			gotScalar := openapitest.RequireKind[*ir.Scalar](t, got, saysNothing)
			assert.Equal(t, wantScalar.Base, gotScalar.Base, saysNothing)
		}
		assert.Equal(t, keptOn(want), keptOn(got), saysNothing)
		assert.False(t, markedKindInference(got), "%s infers no kind from a comment", saysNothing)
		assert.Equal(t, reportedUnder(empty), reportedUnder(saysNothing), "%s is reported where %s is", saysNothing, empty)
	}
	assert.Equal(t, ir.KindList, kindNode(t, doc, componentID("Described")).Kind(), "a note types the elements")
}
