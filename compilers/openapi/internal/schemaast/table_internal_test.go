// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schemaast

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"
)

// TestReference_AReferenceNoKeyNamesIsReadFromItsText pins the state a schema
// reaches where the model holds a $ref merged in past yamltree.MergeDepthLimit
// and its keys list none: it still conjoins with the keys beside it, and its
// reference, read alone, writes the reference's text rather than indexing a
// key it lacks.
func TestReference_AReferenceNoKeyNamesIsReadFromItsText(t *testing.T) {
	t.Parallel()
	schema := &Schema{
		Ref:  &Reference{Keyword: "$ref", Text: "#/components/schemas/T"},
		Keys: []Key{{Name: "description", Node: &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "d"}}},
	}
	_, named := refKey(schema)
	require.False(t, named)
	assert.True(t, conjoins(schema), "the description is beside the reference wherever it was merged from")
	table := NewSchemaCache(Source{})
	var built *Schema
	require.NotPanics(t, func() { built = table.reference(schema) })
	assert.Empty(t, built.Keys)
	assert.Same(t, schema.Ref, built.Ref)
	require.Len(t, built.Node.Content, 2)
	assert.Equal(t, "$ref", built.Node.Content[0].Value)
	assert.Equal(t, "#/components/schemas/T", built.Node.Content[1].Value)
	assert.Same(t, built, table.reference(schema), "read once")
}
