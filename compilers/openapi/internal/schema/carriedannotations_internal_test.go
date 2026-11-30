// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestAnnotationsOf_ReadsWhatTheEncodingDocuments pins the annotations a node
// gives: each member of a docs object, its own or a property's, and a
// deprecation, each at its place, and not a member spelt docs inside text
// kept verbatim, which is the source's; a node not held, or not encoding,
// gives none.
func TestAnnotationsOf_ReadsWhatTheEncodingDocuments(t *testing.T) {
	t.Parallel()
	model := &ir.Model{ID: "type/m", Docs: ir.Docs{Summary: "title", Description: "about"},
		Deprecation: &ir.Deprecation{}, Unmodeled: ir.Unmodeled{"openapi:x-note": {Reason: ir.ReasonVendorExtension,
			Value: ir.RawValue(`{"docs":{"description":"verbatim"}}`)}},
		Properties: []ir.Property{{ID: "property/m/a", WireName: "a", Type: ir.TypeRef{Target: "type/primitive/string"},
			Docs: ir.Docs{Description: "member"}}}}

	items := annotationsOf(model, true)
	places := make([]jsontext.Pointer, 0, len(items))
	for _, item := range items {
		places = append(places, item.at)
	}

	slices.Sort(places)
	assert.Equal(t, []jsontext.Pointer{"/deprecation", "/docs/description", "/docs/summary", "/properties/0/docs/description"}, places)
	assert.Empty(t, annotationsOf(nil, false), "a node not held")
	odd := &ir.Scalar{ID: "type/odd", Unmodeled: ir.Unmodeled{"openapi:x": {Reason: ir.ReasonNoIRHome, Value: ir.RawValue(`{`)}}}
	assert.Empty(t, annotationsOf(odd, true), "a node that does not encode")
}
