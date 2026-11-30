// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation_test

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/ir"
)

// TestWritesReference_FindsAReferenceMemberAtAnyDepth pins what a base can
// change: a `$ref` or `$dynamicRef` named as a member, however deep, whose value
// is no absolute URI, and never one spelled only as a string value. A value
// that is no string, and text that does not decode, count, since the comparison
// it guards errs towards the bases.
func TestWritesReference_FindsAReferenceMemberAtAnyDepth(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{`{"$ref":"n.json"}`, true},
		{`{"not":{"anyOf":[{"type":"string"},{"$ref":"#/$defs/a"}]}}`, true},
		{`{"items":{"$dynamicRef":"#node"}}`, true},
		{`{"default":{"$ref":"data"}}`, true},
		{`{"minLength":1}`, false},
		{`{"const":"$ref","enum":["$dynamicRef"]}`, false},
		{`["$ref",{"a":"$ref"}]`, false},
		{`{"$refs":1,"ref":2}`, false},
		{``, false},
		{`{"a":`, true},
		{`{"$ref":`, true},
		{`{"$ref":{"a":1}}`, true},
		{`{"$ref":"https://ex.test/n.json"}`, false},
		{`{"not":{"$dynamicRef":"https://ex.test/n.json#node"},"$ref":"n.json"}`, true},
		{`{"$dynamicRef":"urn:x:n#node"}`, false},
		{`{"$ref":"c:/n.json"}`, true},
	} {
		assert.Equal(t, tc.want, annotation.WritesReference(ir.RawValue(tc.raw)), tc.raw)
	}
}

// TestReferenceSites_NamesEachObjectWritingARelativeReference pins where a
// text writes what a base resolves: the pointer of each object naming a
// reference member whose value is no absolute URI, in the order written, from
// the text's root. A value that is no string, and text that does not decode,
// name no site, so are false.
func TestReferenceSites_NamesEachObjectWritingARelativeReference(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		raw   string
		sites []jsontext.Pointer
		read  bool
	}{
		{`{"$ref":"n.json"}`, []jsontext.Pointer{""}, true},
		{`{"not":{"anyOf":[{"type":"string"},{"$ref":"#/$defs/a"}]},"items":{"$dynamicRef":"#node"}}`,
			[]jsontext.Pointer{"/not/anyOf/1", "/items"}, true},
		{`{"properties":{"a~b/c":{"$ref":"x.yaml"}}}`, []jsontext.Pointer{"/properties/a~0b~1c"}, true},
		{`{"$ref":"https://ex.test/n.json","minLength":1}`, nil, true},
		{`{"const":"$ref"}`, nil, true},
		{``, nil, true},
		{`{"$ref":{"a":1}}`, nil, false},
		{`{"$ref":`, nil, false},
		{`{"a":`, nil, false},
	} {
		sites, read := annotation.ReferenceSites(ir.RawValue(tc.raw))
		assert.Equal(t, tc.read, read, tc.raw)
		assert.Equal(t, tc.sites, sites, tc.raw)
	}
}
