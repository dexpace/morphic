// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package dialect

import (
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
)

// Table is the rows each schema of a compile is read with: by where
// it is (RulesAt), by its node (RulesForNode), and by its document (DocumentDefaultRules). Nothing writes it
// once a Builder returns it, so every copy may read it at once. The zero Table
// reads every schema with the zero rows, which define nothing.
type Table struct {
	// byRoot is the rows of each schema resource root naming its dialect
	// (reftable.ReferencedDocument.Dialects), and byNode those of each mapping
	// and list such a root's tree holds, a root it holds governing its own.
	byRoot map[reftable.DocumentPointer]specrules.SchemaRules
	byNode map[*yaml.Node]specrules.SchemaRules
	// byDoc is the rows each document's schemas no root governs are read with,
	// the source's at reftable.Source.
	byDoc map[reftable.DocID]specrules.SchemaRules
}

// RulesAt returns the rows the schema at documentPointer is read with: those of the
// innermost root at or above it naming its dialect, else those of
// documentPointer's document, else the source's, as for a document the compile
// did not read beside it.
func (t Table) RulesAt(documentPointer reftable.DocumentPointer) specrules.SchemaRules {
	if schemaRules, ok := reftable.DialectAt(t.byRoot, documentPointer); ok {
		return schemaRules
	}
	return t.DocumentDefaultRules(documentPointer.Doc)
}

// RootAt returns the rows of the root naming its dialect at documentPointer,
// and false where none is there, a root above documentPointer not counted: what
// a check entering the schema at documentPointer switches to.
func (t Table) RootAt(documentPointer reftable.DocumentPointer) (specrules.SchemaRules, bool) {
	schemaRules, ok := t.byRoot[documentPointer]
	return schemaRules, ok
}

// RulesForNode is RulesAt for a reading that has the schema's node and not where it is: the
// rows of the root whose tree holds it, else the source's. A node an alias
// places at several positions reads at all of them the rows of the first root
// to govern it (Builder.Root), so a reading asks RulesForNode of a schema the bindings
// place nowhere, and asks RulesAt of one they place.
func (t Table) RulesForNode(node *yaml.Node) specrules.SchemaRules {
	if schemaRules, ok := t.byNode[yamltree.Deref(node)]; ok {
		return schemaRules
	}
	return t.byDoc[reftable.Source]
}

// DocumentDefaultRules returns the rows the schemas document id declares are read with where
// no root names a dialect: the document's own, else the source's, as for the
// source and for a document the compile did not read beside it.
func (t Table) DocumentDefaultRules(id reftable.DocID) specrules.SchemaRules {
	if schemaRules, ok := t.byDoc[id]; ok {
		return schemaRules
	}
	return t.byDoc[reftable.Source]
}

// Builder fills a Table as the load phase reads each document's dialects:
// each document's rows (Document), and each root naming one, innermost first
// (Root). It is used once, by one goroutine, and Build hands its maps over.
type Builder struct {
	t Table
}

// NewBuilder returns a Builder of a Table reading the source's schemas no
// root governs with source.
func NewBuilder(source specrules.SchemaRules) *Builder {
	return &Builder{t: Table{byRoot: map[reftable.DocumentPointer]specrules.SchemaRules{}, byNode: map[*yaml.Node]specrules.SchemaRules{},
		byDoc: map[reftable.DocID]specrules.SchemaRules{reftable.Source: source}}}
}

// Document notes that the schemas of document id that no root governs are
// read with rules.
func (b *Builder) Document(id reftable.DocID, rules specrules.SchemaRules) {
	b.t.byDoc[id] = rules
}

// Root notes that the schema resource root at at, whose node is node, names a
// dialect read with rules, and governs what its tree holds (AssignSubtree). Roots
// are noted innermost first, so a nested root keeps its own.
func (b *Builder) Root(at reftable.DocumentPointer, node *yaml.Node, rules specrules.SchemaRules) {
	b.t.byRoot[at] = rules
	b.AssignSubtree(node, rules)
}

// AssignSubtree notes that every mapping and list of the tree under root, which
// aliases place there included, reads rules, but those a root governed before
// it holds. No scalar is noted, since the only schema one can be is a boolean,
// which writes no keyword. Each mapping and list is walked once, so the walk
// reads each entry the document writes once.
func (b *Builder) AssignSubtree(root *yaml.Node, rules specrules.SchemaRules) {
	stack := []*yaml.Node{root}
	for len(stack) > 0 {
		node := yamltree.Deref(stack[len(stack)-1])
		stack = stack[:len(stack)-1]
		if node == nil || node.Kind == yaml.ScalarNode {
			continue
		}
		if _, governed := b.t.byNode[node]; governed {
			continue
		}
		b.t.byNode[node] = rules
		stack = append(stack, node.Content...)
	}
}

// Build returns the table b filled. b is not used after.
func (b *Builder) Build() Table {
	return b.t
}
