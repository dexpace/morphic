// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestAnnotationsOf_ReadsEachDocsMemberAndDeprecation pins the annotations a
// node gives: each member of a docs object its encoding writes, its own or a
// property's, and a deprecation, empty or not, each at its place with its
// value's encoding, and not a member spelt docs inside text kept verbatim,
// which is the source's, nor one the encoding cannot write; a node not held
// gives none.
func TestAnnotationsOf_ReadsEachDocsMemberAndDeprecation(t *testing.T) {
	t.Parallel()
	model := &ir.Model{ID: "type/m", Docs: ir.Docs{Summary: "title", Description: "about"},
		Deprecation: &ir.Deprecation{}, Unmodeled: ir.Unmodeled{"openapi:x-note": {Reason: ir.ReasonVendorExtension,
			Value: ir.RawValue(`{"docs":{"description":"verbatim"}}`)}},
		Properties: []ir.Property{
			{ID: "property/m/a", WireName: "a", Type: ir.TypeRef{Target: "type/primitive/string"}, Docs: ir.Docs{Description: "member"}},
			{ID: "property/m/b", WireName: "b", Type: ir.TypeRef{Target: "type/primitive/string"}, Docs: ir.Docs{Description: "\xff"}},
		}}

	items := annotationsOf(model, true)
	slices.SortFunc(items, func(a, b givenAnnotation) int { return strings.Compare(a.at, b.at) })
	assert.Empty(t, cmp.Diff([]givenAnnotation{
		{at: ".Deprecation", value: `{}`},
		{at: ".Docs.Description", value: `"about"`},
		{at: ".Docs.Summary", value: `"title"`},
		{at: ".Properties[0].Docs.Description", value: `"member"`},
	}, items, cmp.AllowUnexported(givenAnnotation{})), "(-want +got)")
	assert.Empty(t, annotationsOf(nil, false), "a node not held")
}
