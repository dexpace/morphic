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

// TestReferenceAlone_IsAnObjectWritingOneReference pins what reads alike in
// every dialect: an object writing one reference keyword with a string value,
// and nothing else; a reference beside another keyword, one whose value is no
// string, another keyword alone, and text that is no object are not.
func TestReferenceAlone_IsAnObjectWritingOneReference(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]bool{
		`{"$ref":"#/x"}`:               true,
		`{"$dynamicRef":"#node"}`:      true,
		`{"$ref":"#/x","maxLength":3}`: false,
		`{"$ref":{"a":1}}`:             false,
		`{"type":"string"}`:            false,
		`"#/x"`:                        false,
		`{}`:                           false,
	} {
		assert.Equal(t, want, annotation.ReferenceAlone(ir.RawValue(raw)), raw)
	}
}

// TestKeptReferenceKey_ReadsEveryReferenceKeywordsKey holds the one reader of
// the key a reference naming no schema is kept under to every keyword a
// schema resolves against its base, ranked or not: a $dynamicRef kept so is
// as much a reference naming nothing as a $ref is. A key of another keyword,
// a rank that is no index and a key kept under an allOf entry's path are none.
func TestKeptReferenceKey_ReadsEveryReferenceKeywordsKey(t *testing.T) {
	t.Parallel()
	for key, want := range map[string]bool{
		"openapi:$ref":          true,
		"openapi:$ref/1":        true,
		"openapi:$dynamicRef":   true,
		"openapi:$dynamicRef/0": true,
		"openapi:$recursiveRef": true,
		"openapi:$refs":         false,
		"openapi:$ref/a":        false,
		"openapi:$ref/00":       false,
		"openapi:$ref/01":       false,
		"openapi:$ref/":         false,
		"openapi:allOf/0/$ref":  false,
		"openapi:not":           false,
		"vendor:$ref":           false,
	} {
		assert.Equal(t, want, annotation.KeptReferenceKey(key), key)
	}
}
