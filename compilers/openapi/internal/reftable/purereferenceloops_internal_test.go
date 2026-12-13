// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"testing"

	"github.com/stretchr/testify/assert"
	yaml "go.yaml.in/yaml/v3"
)

// TestSequenceItems_ReadsASequenceAlone pins that an allOf a pure reference is
// read through holds items only where it is a sequence, an alias to one
// included.
func TestSequenceItems_ReadsASequenceAlone(t *testing.T) {
	t.Parallel()
	item := &yaml.Node{Kind: yaml.MappingNode}
	list := &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{item}}
	assert.Equal(t, []*yaml.Node{item}, sequenceItems(list))
	assert.Equal(t, []*yaml.Node{item}, sequenceItems(&yaml.Node{Kind: yaml.AliasNode, Alias: list}))
	assert.Empty(t, sequenceItems(&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{item, item}}))
	assert.Empty(t, sequenceItems(nil))
}
