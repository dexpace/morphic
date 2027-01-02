// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package load

import (
	"slices"
	"sync"

	yaml "go.yaml.in/yaml/v3"
)

// aside holds each node the load changed so that the parser reads the tree as
// the rule table judged it, with the node as it was, until restore. The model
// faults on a few shapes the table reports and reads as left out
// (docs/parser-library.md#nil-populate-panic): those are set aside for every
// build of the model, from maskInvalidNodes until the references' targets are
// validated, and then put back, so every later reader sees the source as
// written.
type aside struct {
	mu      sync.Mutex // a document a reference reads is readied on its reader
	changed []asWritten
}

// asWritten is a node the load changed, what it was before, and the change,
// which whileWritten makes again.
type asWritten struct {
	node   *yaml.Node
	was    yaml.Node
	change func()
}

// hide takes out of the mapping node each pair drop reports, until restore.
func (a *aside) hide(node *yaml.Node, drop func(key, val *yaml.Node) bool) {
	if node == nil || node.Kind != yaml.MappingNode {
		return
	}
	kept := make([]*yaml.Node, 0, len(node.Content))
	for i := 0; i+1 < len(node.Content); i += 2 {
		if !drop(node.Content[i], node.Content[i+1]) {
			kept = append(kept, node.Content[i], node.Content[i+1])
		}
	}
	if len(kept) == len(node.Content) {
		return
	}
	a.keep(node, func() { a.hide(node, drop) })
	node.Content = kept
}

// spoil has node, a null, read as an empty sequence until restore.
func (a *aside) spoil(node *yaml.Node) {
	a.keep(node, func() { a.spoil(node) })
	*node = yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle, Line: node.Line, Column: node.Column}
}

// readAsEmptyReference has the mapping node read as a Reference Object whose
// $ref is an empty sequence, as spoil leaves one, until restore.
func (a *aside) readAsEmptyReference(node *yaml.Node) {
	a.keep(node, func() { a.readAsEmptyReference(node) })
	node.Content = []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: "$ref", Line: node.Line, Column: node.Column},
		{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle, Line: node.Line, Column: node.Column},
	}
}

// keep records node as it is now, so restore puts it back, and change, the
// change about to be made to it.
func (a *aside) keep(node *yaml.Node, change func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.changed = append(a.changed, asWritten{node: node, was: *node, change: change})
}

// restore puts back every node the aside changed, newest first, and then
// holds nothing, so a second restore changes nothing.
func (a *aside) restore() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, asWritten := range slices.Backward(a.changed) {
		*asWritten.node = asWritten.was
	}
	a.changed = nil
}

// whileWritten puts back every node the aside changed, runs read over the tree
// as written, and then makes each change again, oldest first: what read
// leaves refused reads as left out (yamltree.MaskAsNull) whether or not a change
// covers it, and a change to a node read turned is made to that node as it
// now is.
func (a *aside) whileWritten(read func()) {
	a.mu.Lock()
	changes := make([]func(), len(a.changed))
	for i, asWritten := range a.changed {
		changes[i] = asWritten.change
	}
	a.mu.Unlock()
	a.restore()
	read()
	for _, change := range changes {
		change()
	}
}
