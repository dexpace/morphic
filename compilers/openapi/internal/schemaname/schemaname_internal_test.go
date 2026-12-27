// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schemaname

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi/internal/load"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/engine/docloader"
)

// loaded returns the statement table over what a load of spec binds.
func loaded(t *testing.T, spec string) *schemaast.SchemaCache {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "root.yaml"), []byte(spec), 0o600))
	doc, _, err := load.Load(t.Context(), 0, compilers.Source{Path: filepath.Join(dir, "root.yaml"),
		Data: []byte(spec)}, load.Options{Reader: docloader.Default{}})
	require.NoError(t, err)
	require.NotNil(t, doc)
	return schemaast.NewSchemaCache(schemaast.Source{Bindings: doc.Bindings, Rules: doc.Dialects})
}

// TestItems_ReadsASequenceAlone pins that a list's items are those of a
// sequence alone: a list written as a mapping, which load reports, and no node
// have none to read.
func TestItems_ReadsASequenceAlone(t *testing.T) {
	t.Parallel()
	sequence := &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{{Kind: yaml.ScalarNode, Value: "a"}}}
	assert.Equal(t, sequence.Content, items(sequence))
	assert.Nil(t, items(&yaml.Node{Kind: yaml.MappingNode}))
	assert.Nil(t, items(nil))
}

// TestNode_ReadsNothingTheTableDoesNotHold pins that node reads only a
// document the table holds, and nothing a namer with no table is asked for.
func TestNode_ReadsNothingTheTableDoesNotHold(t *testing.T) {
	t.Parallel()
	tb := loaded(t, openapitest.ComponentSpec("    A: {type: object}\n"))
	namer := New(tb, true)
	require.NotNil(t, namer.node(reftable.Source, "/components/schemas/A"), "sanity: the source holds A")
	assert.Nil(t, namer.node(-1, "/components/schemas/A"))
	assert.Nil(t, namer.node(reftable.DocID(tb.ReferenceTargets().DocumentCount()), "/components/schemas/A"))
	assert.Nil(t, New(nil, true).node(reftable.Source, "/components/schemas/A"))
}

// TestNode_ReadsNothingPastTheMergeBound pins that a position reached through
// a `<<` chain deeper than the view reads is no node: the parser may read one
// there, so reading none names nothing rather than guessing.
func TestNode_ReadsNothingPastTheMergeBound(t *testing.T) {
	t.Parallel()
	spec := func(levels int) string {
		return openapitest.ComponentSpec("    A: {type: object}\n") +
			"x-deep: " + openapitest.NestedMerges(levels, "{b: {name: x}}") + "\n"
	}
	assert.NotNil(t, New(loaded(t, spec(yamltree.MergeDepthLimit)), true).node(reftable.Source, "/x-deep/b"))
	assert.Nil(t, New(loaded(t, spec(yamltree.MergeDepthLimit+1)), true).node(reftable.Source, "/x-deep/b"))
}
