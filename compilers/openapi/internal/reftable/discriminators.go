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

// Discriminator is a discriminator object a schema the walks read writes: where
// it is written, and its node. The walks meet one wherever the grammar reads a
// schema, a field whose content no model holds included, as they bind its
// mapping values there (mappingsOf).
type Discriminator struct {
	At   DocumentPointer
	Node *yaml.Node
}

// Discriminators is each discriminator the walks met in one document, in the
// order of their pointers' bytes, so those beneath one position are
// contiguous (Within).
type Discriminators []Discriminator

// Within returns each of d written at pointer or beneath it, in d's order:
// those a keeper keeping the value written at pointer verbatim keeps with it.
func (d Discriminators) Within(pointer jsontext.Pointer) Discriminators {
	from, _ := slices.BinarySearchFunc(d, pointer, func(written Discriminator, target jsontext.Pointer) int {
		return strings.Compare(string(written.At.Pointer), string(target))
	})
	var out Discriminators
	for _, written := range d[from:] {
		rest, prefixed := strings.CutPrefix(string(written.At.Pointer), string(pointer))
		if !prefixed {
			break
		}
		if rest == "" || rest[0] == '/' {
			out = append(out, written)
		}
	}
	return out
}

// noteDiscriminator notes the discriminator object the schema node, read at
// at, writes, a mapping alone, and the first node a walk met it at.
func (w *finder) noteDiscriminator(view *nodeview.View, node *yaml.Node, at DocumentPointer) {
	discriminatorNode := nodeview.Deref(view.ChildByToken(node, "discriminator"))
	if discriminatorNode == nil || discriminatorNode.Kind != yaml.MappingNode {
		return
	}
	disc := at.below("discriminator")
	if _, met := w.discriminators[disc]; !met {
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
