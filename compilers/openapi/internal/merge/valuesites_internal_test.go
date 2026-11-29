// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// TestFold_RecordsWhereAFieldsOneSourceWritesIt pins what a fold records of a
// member written nowhere: for each field it takes from one declaration, the
// place of the first written of those giving the value kept, and nothing for
// a field none gives. A fold recording no sites records none.
func TestFold_RecordsWhereAFieldsOneSourceWritesIt(t *testing.T) {
	t.Parallel()
	described := func(pointer, description string) declaration {
		property := declared("p", "type/primitive/string", pointer)
		property.Docs.Description = description
		return declaration{property: property, source: written(`{}`)}
	}
	decls := []declaration{described("/D/p", "other"), described("/A/p", "kept"), described("/B/p", "kept")}

	stubbed, _ := stubMerger(membersRegistry())
	stubbed.valueSites = map[string]ir.Provenance{}
	_, _ = stubbed.foldAt(decls, "/M/allOf/properties/p", nil)

	require.Contains(t, stubbed.valueSites, "description")
	assert.Equal(t, "/A/p", string(stubbed.valueSites["description"].Pointer), "the first written of the two giving it, not the last, which the field keeps")
	assert.NotContains(t, stubbed.valueSites, "title", "a field no declaration gives")

	quiet, _ := stubMerger(membersRegistry())
	_, _ = quiet.foldAt(decls, "/M/allOf/properties/p", nil)
	assert.Nil(t, quiet.valueSites, "a fold recording no sites")
}

// TestFold_PlacesAFieldWhereItsOneSourceWritesIt pins where a report about a
// field of a member written nowhere sits: where the declaration it took that
// field from writes it, and, for a field it records no place of, a joint one,
// as any report about the member sits.
func TestFold_PlacesAFieldWhereItsOneSourceWritesIt(t *testing.T) {
	t.Parallel()
	stubbed, _ := stubMerger(membersRegistry())
	member := declared("p", "type/primitive/string", "/M/p")
	brought := declaration{property: member, typeAt: sitesAt("/T/p"), valueAt: map[string]ir.Provenance{"description": ptrAt("/A/p")},
		via: &composedEntry{target: "type/A", at: "/N/allOf/0"}}
	foldingValue := &folding{g: &stubbed.Merger, decls: []declaration{brought}}

	assert.Equal(t, "/A/p", string(placeOf(foldingValue, 0, "description").Pointer))
	assert.Equal(t, string(foldingValue.place(0).Pointer), string(placeOf(foldingValue, 0, jointField).Pointer))
	assert.Equal(t, "/A/p", atOf(foldingValue, 0, 0, "description"))
}
