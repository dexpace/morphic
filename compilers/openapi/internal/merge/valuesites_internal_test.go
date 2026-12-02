// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// TestFold_RecordsWhereAFieldsOneSourceWritesIt pins the value sites a fold
// returns for a member written nowhere: for each field it takes from one
// declaration, the place of the first written of those giving the value kept,
// and nothing for a field none gives. A fold taking no field from one
// declaration returns none.
func TestFold_RecordsWhereAFieldsOneSourceWritesIt(t *testing.T) {
	t.Parallel()
	described := func(pointer, description string) declaration {
		property := declared("p", "type/primitive/string", pointer)
		property.Docs.Description = description
		return declaration{property: property, source: written(`{}`)}
	}
	decls := []declaration{described("/D/p", "other"), described("/A/p", "kept"), described("/B/p", "kept")}

	stubbed, _ := stubMerger(membersRegistry())
	_, valueSites, _ := stubbed.foldAt(decls, "/M/allOf/properties/p", nil)

	require.Contains(t, valueSites, "description")
	assert.Equal(t, "/A/p", string(valueSites["description"].Pointer), "the first written of the two giving it, not the last, which the field keeps")
	assert.NotContains(t, valueSites, "title", "a field no declaration gives")

	plain := []declaration{described("/A/p", ""), described("/B/p", "")}
	_, none, _ := stubbed.foldAt(plain, "/M/allOf/properties/p", nil)
	assert.Nil(t, none, "a fold taking no field from one declaration")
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

// TestFold_RefusesEachValueWhereItIsWritten pins where a refusal of a member
// written nowhere sits: its default and examples in one note where one place
// writes both, and each in a note of its own, at and naming its place, where
// the member took them from two.
func TestFold_RefusesEachValueWhereItIsWritten(t *testing.T) {
	t.Parallel()
	stubbed, _ := stubMerger(membersRegistry())
	for name, tc := range map[string]struct {
		examplesAt jsontext.Pointer
		want       map[string]string
	}{
		"one place writing both": {examplesAt: "/A/p", want: map[string]string{"/A/p": "default and examples the declaration at /A/p gives"}},
		"two places": {examplesAt: "/B/p", want: map[string]string{"/A/p": "default the declaration at /A/p gives",
			"/B/p": "examples the declaration at /B/p gives"}},
	} {
		brought := declaration{property: declared("p", "type/primitive/string", "/M/p"), typeAt: sitesAt("/T/p"),
			valueAt: map[string]ir.Provenance{"default": ptrAt("/A/p"), "examples": ptrAt(tc.examplesAt)},
			via:     &composedEntry{target: "type/A", at: "/N/allOf/0"}}
		foldingValue := &folding{g: &stubbed.Merger, decls: []declaration{brought}, notes: make([][]note, 1)}

		foldingValue.refuse(0, []string{"default", "examples"})

		got := map[string]string{}
		for _, noteValue := range foldingValue.notes[0] {
			got[string(noteValue.at.Pointer)] = noteValue.message
		}
		require.Len(t, got, len(tc.want), name)
		for at, says := range tc.want {
			assert.Contains(t, got[at], "admits the "+says+";", name)
		}
	}
}
