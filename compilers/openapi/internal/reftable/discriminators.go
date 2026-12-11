// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"encoding/json/jsontext"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
)

// Discriminator is a discriminator object a schema the walks read writes. The
// walks encounter one wherever the grammar reads a schema, a field whose
// content no model holds included.
type Discriminator struct {
	At   DocumentPointer
	Node *yaml.Node
}

// Discriminators is each discriminator the walks found in one document, in the
// order of their pointers' bytes, so those beneath one position are
// contiguous (Within).
type Discriminators []Discriminator

// Within returns each of d written at pointer or beneath it, in d's order:
// those a node keeping the value written at pointer verbatim keeps with it.
func (d Discriminators) Within(pointer jsontext.Pointer) Discriminators {
	from, _ := slices.BinarySearchFunc(d, pointer, func(written Discriminator, target jsontext.Pointer) int {
		return strings.Compare(string(written.At.Pointer), string(target))
	})
	var out Discriminators
	for _, written := range d[from:] {
		if !strings.HasPrefix(string(written.At.Pointer), string(pointer)) {
			break
		}
		if pointer.Contains(written.At.Pointer) {
			out = append(out, written)
		}
	}
	return out
}

// noteDiscriminator notes the discriminator mapping the schema node at
// schemaPointer writes, keeping the first node a walk found it at.
func (w *finder) noteDiscriminator(view *nodeview.View, node *yaml.Node, schemaPointer DocumentPointer) {
	discriminatorNode := nodeview.Deref(view.ChildByToken(node, "discriminator"))
	if discriminatorNode == nil || discriminatorNode.Kind != yaml.MappingNode {
		return
	}
	disc := schemaPointer.below("discriminator")
	if _, seen := w.discriminators[disc]; !seen {
		w.discriminators[disc] = discriminatorNode
	}
}

// discriminatorsByDocument returns what found notes by the document each is
// written in, each document's in the order Discriminators.Within searches.
func discriminatorsByDocument(found map[DocumentPointer]*yaml.Node) map[DocID]Discriminators {
	out := map[DocID]Discriminators{}
	for at, node := range found {
		out[at.Doc] = append(out[at.Doc], Discriminator{At: at, Node: node})
	}
	for _, list := range out {
		slices.SortFunc(list, func(a, b Discriminator) int { return strings.Compare(string(a.At.Pointer), string(b.At.Pointer)) })
	}
	return out
}
