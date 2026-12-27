// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// refEntryBesideExtension is a $ref entry at pointer naming #/T beside x-a,
// whose value is the scalar value.
func refEntryBesideExtension(pointer jsontext.Pointer, value string) keptRefEntry {
	const text = "#/T"
	node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map", Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "$ref"}, {Kind: yaml.ScalarNode, Tag: "!!str", Value: text},
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "x-a"}, {Kind: yaml.ScalarNode, Tag: "!!str", Value: value},
	}}
	schemaStatement := &schemaast.NormalizedSchema{Schema: &schemaast.Schema{Node: node, Ref: &schemaast.Reference{Keyword: "$ref", Text: text}}}
	return keptRefEntry{entry: allOfEntry{schema: schemaStatement, pointer: pointer}}
}

// renderedTexts renders each entry's node, nil where it cannot render, as
// keepRefConjuncts gives keptRefKeys each entry's text.
func renderedTexts(entries []keptRefEntry) []ir.RawValue {
	out := make([]ir.RawValue, len(entries))
	for i, refEntry := range entries {
		if raw, err := unmodeled.RawFromNode(refEntry.entry.schema.Node); err == nil {
			out[i] = raw
		}
	}
	return out
}

// TestKeptRefKeys_AnEntryThatCannotRenderIsAlikeToNoOther pins the rank of a
// kept $ref entry that does not render as JSON, here for invalid UTF-8: it is
// ranked by its pointer, so two such entries writing one reference are two
// keys, each at its own entry, where two entries rendering alike are one key at
// the position.
func TestKeptRefKeys_AnEntryThatCannotRenderIsAlikeToNoOther(t *testing.T) {
	t.Parallel()
	const bad = "\xff"
	_, err := unmodeled.RawFromNode(refEntryBesideExtension("", bad).entry.schema.Node)
	require.Error(t, err, "the entry must be one that does not render")

	entries := []keptRefEntry{refEntryBesideExtension("/S/allOf/0", bad), refEntryBesideExtension("/S/allOf/1", bad)}
	keys := keptRefKeys(entries, renderedTexts(entries), "/S")
	assert.Equal(t, map[jsontext.Pointer]keptRef{
		"/S/allOf/0": {key: "openapi:$ref/0", at: "/S/allOf/0"},
		"/S/allOf/1": {key: "openapi:$ref/1", at: "/S/allOf/1"},
	}, keys)

	entries = []keptRefEntry{refEntryBesideExtension("/S/allOf/0", "ok"), refEntryBesideExtension("/S/allOf/1", "ok")}
	keys = keptRefKeys(entries, renderedTexts(entries), "/S")
	assert.Equal(t, map[jsontext.Pointer]keptRef{
		"/S/allOf/0": {key: "openapi:$ref", at: "/S"},
		"/S/allOf/1": {key: "openapi:$ref", at: "/S"},
	}, keys)
}
