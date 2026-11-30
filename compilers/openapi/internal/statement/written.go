// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package statement

import (
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
)

// WrittenDiscriminator returns what the discriminator object node, written at
// at, says where no model holds the schema writing it, as beneath a field
// whose content none holds: its property, each mapping entry whose value is a
// scalar, in the order the parser holds a mapping's pairs, and its
// defaultMapping, read as the binding reads the values it binds there
// (reftable.ReferenceTargetTable.Mapping). It is nil for a node that is no
// mapping.
func WrittenDiscriminator(node *yaml.Node, at reftable.DocumentPointer) *Discriminator {
	node = nodeview.Deref(node)
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	view := nodeview.New()
	out := &Discriminator{PropertyName: scalarText(view.ChildByToken(node, "propertyName")), Node: node, At: at,
		DefaultMapping: scalarText(view.ChildByToken(node, "defaultMapping"))}
	for _, pair := range view.MappingPairs(view.ChildByToken(node, "mapping")) {
		if value := nodeview.Deref(pair.Val); value != nil && value.Kind == yaml.ScalarNode {
			out.Mapping = append(out.Mapping, MappingEntry{Value: pair.Key, Target: value.Value})
		}
	}
	return out
}

// scalarText is the text of node, a scalar once its alias is followed, and
// empty for any other node.
func scalarText(node *yaml.Node) string {
	if node = nodeview.Deref(node); node == nil || node.Kind != yaml.ScalarNode {
		return ""
	}
	return node.Value
}
