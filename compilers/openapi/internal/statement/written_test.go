// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package statement_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// writtenNode parses src, a YAML document, into its root mapping.
func writtenNode(t *testing.T, src string) *yaml.Node {
	t.Helper()
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
	return doc.Content[0]
}

// TestWrittenDiscriminator_ReadsWhatTheBindingReads pins the reading of a
// discriminator no model holds: its property, each mapping entry a scalar
// names, in the order a merge key and the mapping's own pairs give them, and
// its defaultMapping, an alias followed; a value that is no scalar names
// nothing, and a node that is no mapping is no discriminator.
func TestWrittenDiscriminator_ReadsWhatTheBindingReads(t *testing.T) {
	t.Parallel()
	at := reftable.DocumentPointer{Pointer: "/x/discriminator"}
	node := writtenNode(t, "base: &b {m: '#/M'}\nd: {propertyName: k, defaultMapping: &d '#/D', "+
		"mapping: {<<: *b, a: '#/A', bad: [1], again: *d}}\n").Content[3]
	assert.Equal(t, &statement.Discriminator{
		PropertyName: "k", DefaultMapping: "#/D", Node: node, At: at,
		Mapping: []statement.MappingEntry{{Value: "m", Target: "#/M"}, {Value: "a", Target: "#/A"}, {Value: "again", Target: "#/D"}},
	}, statement.WrittenDiscriminator(node, at))

	bare := writtenNode(t, "d: {propertyName: [k]}\n").Content[1]
	assert.Equal(t, &statement.Discriminator{Node: bare, At: at}, statement.WrittenDiscriminator(bare, at),
		"a property that is no scalar reads as none")
	assert.Nil(t, statement.WrittenDiscriminator(writtenNode(t, "d: 5\n").Content[1], at))
	assert.Nil(t, statement.WrittenDiscriminator(nil, at))
}
