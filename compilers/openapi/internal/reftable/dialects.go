// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"maps"
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
)

// dialectRuleKey is a document and a dialect its schemas name.
type dialectRuleKey struct {
	dialect string
	doc     DocID
}

// cachedDialectRule holds the most recently requested dialect rule.
type cachedDialectRule struct {
	rule  DialectRule
	key   dialectRuleKey
	asked bool
}

// dialectRules remembers each document's DialectRule for each dialect URI it
// names, keeping the last lookup inline so repeated asks in one dialect avoid
// a map lookup.
type dialectRules struct {
	resolve func(name, dialect string) DialectRule
	cache   map[dialectRuleKey]DialectRule
	last    cachedDialectRule
}

// newDialectRules returns a dialect rule cache backed by resolve.
func newDialectRules(resolve func(name, dialect string) DialectRule) dialectRules {
	return dialectRules{resolve: resolve, cache: map[dialectRuleKey]DialectRule{}}
}

// rule returns how the table reads a schema of document id (named name) in
// dialect, defaulting the identifier keyword to `$id`.
func (r *dialectRules) rule(id DocID, name, dialect string) DialectRule {
	key := dialectRuleKey{doc: id, dialect: dialect}
	if r.last.key == key && r.last.asked {
		return r.last.rule
	}
	resolved, asked := r.cache[key]
	if !asked {
		if r.resolve != nil {
			resolved = r.resolve(name, dialect)
		}
		if resolved.Keyword == "" {
			resolved.Keyword = "$id"
		}
		r.cache[key] = resolved
	}
	r.last.key, r.last.rule, r.last.asked = key, resolved, true
	return resolved
}

// DialectRoot is a schema resource root whose `$schema` names its dialect: a
// schema no other holds, or one whose identifier roots a resource of its own
// (enterIn); where it is, its node, and the URI its `$schema` names. OAS 3.1
// has a `$schema` choose the dialect of the resource it roots
// (docs/compilers/openapi.md#dialect-keywords).
type DialectRoot struct {
	Node *yaml.Node
	URI  string
	At   DocumentPointer
}

// heldBySchema reports whether a schema holds the position tokens reach from a
// document's root read at start, the state the document is identified by:
// a position below a Schema Object, or below the root of a document that is no
// OpenAPI document, which holds every schema in it. The root of a resource an
// $id embeds is held so, and roots a resource all the same.
func heldBySchema(start grammarState, tokens []string) bool {
	current := start
	for _, token := range tokens {
		if current == sSchema || current == sLoose {
			return true
		}
		current = step(current, token)
	}
	return false
}

// dialectsByDocument returns the dialect roots of roots by the document each
// is in, each document's in pointer order.
func dialectsByDocument(roots map[DocumentPointer]DialectRoot) map[DocID][]DialectRoot {
	out := map[DocID][]DialectRoot{}
	for _, dialectRoot := range roots {
		out[dialectRoot.At.Doc] = append(out[dialectRoot.At.Doc], dialectRoot)
	}
	for _, list := range out {
		slices.SortFunc(list, func(a, b DialectRoot) int { return comparePositions(a.At, b.At) })
	}
	return out
}

// stepIn is step for a token of the mapping node of document id, read at
// current in dialect, which a dialect the drafts before 2020-12 spell reads
// otherwise (dialectStep), at a schema or at a document of schemas' root alike.
// Every child a walk reads asks it, so the other tokens take step without a
// call more.
func stepIn(docs *documentSet, id DocID, node *yaml.Node, current grammarState, token, dialect string) grammarState {
	if current == sSchema || current == sLoose {
		switch token {
		case "items", "additionalItems", "definitions", "dependencies":
			return dialectStep(docs, id, node, current, token, dialect)
		}
	}
	return step(current, token)
}

// dialectStep is stepIn for a schema's token a dialect reads otherwise
// (DialectRule): where it has `items` written as a list be a tuple, that list
// holds schemas and the `additionalItems` beside it holds its rest, and where
// it has `definitions`, or `dependencies`, hold schemas, they do, a property's
// list of names among the latter's entries holding none.
func dialectStep(docs *documentSet, id DocID, node *yaml.Node, current grammarState, token, dialect string) grammarState {
	switch token {
	case "definitions":
		if docs.dialectRule(id, dialect).Definitions {
			return sSchemaMap
		}
	case "dependencies":
		if docs.dialectRule(id, dialect).Dependencies {
			return sSchemaMap
		}
	case "items":
		if listsItems(docs.at(id).view, node) && docs.dialectRule(id, dialect).Tuples {
			return sSchemaList
		}
	case "additionalItems":
		if listsItems(docs.at(id).view, node) && docs.dialectRule(id, dialect).Tuples {
			return sSchema
		}
	}
	return step(current, token)
}

// listsItems reports whether the schema mapping node writes `items` as a list,
// a tuple, as view reads it.
func listsItems(view *nodeview.View, node *yaml.Node) bool {
	items := nodeview.Deref(view.ChildByToken(nodeview.Deref(node), "items"))
	return items != nil && items.Kind == yaml.SequenceNode
}

// schemaEntry is what reading a schema enters: the resource its content is in,
// whether it roots that resource, whether that is known (resources.enter), the
// dialect its content is read in, and whether its `$schema` names that dialect.
type schemaEntry struct {
	dialect              string
	res                  schemaResource
	rooted, known, names bool
}

// enterIn returns what the schema node at at enters, held in the resource in,
// its parent read in enclosing and, where schemaHeld says so, held by a schema
// (heldBySchema). A schema no other holds is read in the dialect its `$schema`
// names, which spells its identifier. One a schema holds roots a resource where
// it writes an identifier as its embedder reads one (enter), as 2020-12 has an
// embedded resource do (§9.3.1), or as its `$schema`'s dialect spells one
// beside no $ref its embedder ignores, and only then is read in that dialect. A
// `$schema` naming no dialect (DialectRule.NamesNone) chooses none.
func (r resources) enterIn(in schemaResource, at DocumentPointer, node *yaml.Node, enclosing string, schemaHeld func() bool) schemaEntry {
	doc := at.Doc
	uri, written := scalarOf(r.docs.at(doc).view.ChildByToken(nodeview.Deref(node), "$schema"))
	hasDialect := written && !r.docs.dialectRule(doc, uri).NamesNone
	held := hasDialect && schemaHeld()
	own := r.docs.dialectRule(doc, enclosing)
	if hasDialect && !held {
		own = r.docs.dialectRule(doc, uri)
	}
	entry := r.enter(in, node, own)
	switch {
	case !hasDialect:
		entry.dialect = enclosing
		return entry
	case !held:
		entry.names, entry.dialect = true, uri
		return entry
	}
	spelled := r.docs.dialectRule(doc, uri)
	if !entry.rooted && spelled.Keyword != own.Keyword && !r.ignoresIdentifier(doc, node, own) {
		entry = r.enter(in, node, spelled)
	}
	if !entry.rooted {
		entry.dialect = enclosing
		return entry
	}
	entry.names, entry.dialect = true, uri
	return entry
}

// heldAt reports whether a schema holds the position at (heldBySchema).
func heldAt(docs *documentSet, at DocumentPointer) bool {
	return heldBySchema(docs.at(at.Doc).identityState(), slices.Collect(at.Pointer.Tokens()))
}

// DialectAt returns the innermost of roots, a dialect root by where it is, at
// documentPointer or holding it in documentPointer's document, and false where
// none does: the root whose `$schema` names the dialect the schema at
// documentPointer is read in. A position reads it by where it is, not by its
// node, so a node an alias places under two roots reads each one's at each.
func DialectAt[V any](roots map[DocumentPointer]V, documentPointer DocumentPointer) (V, bool) {
	for ptr := documentPointer.Pointer; len(roots) > 0; ptr = ptr.Parent() {
		if found, ok := roots[DocumentPointer{Doc: documentPointer.Doc, Pointer: ptr}]; ok {
			return found, true
		}
		if ptr == "" {
			break
		}
	}
	var none V
	return none, false
}

// dialectAbove returns the dialect the schema at documentPointer is read in,
// which a walk from documentPointer starts in: that of the dialect root at or
// above it the documents declare (dialects), or its document's default.
func dialectAbove(docs *documentSet, dialects map[DocumentPointer]DialectRoot, documentPointer DocumentPointer) string {
	if dialectRoot, ok := DialectAt(dialects, documentPointer); ok {
		return dialectRoot.URI
	}
	return docs.at(documentPointer.Doc).defaultDialect()
}

// rootDialect returns the dialect the root at documentPointer names in
// dialects, where one is there, and inherited, that of the schema holding it,
// otherwise.
func rootDialect(dialects map[DocumentPointer]DialectRoot, documentPointer DocumentPointer, inherited string) string {
	if dialectRoot, ok := dialects[documentPointer]; ok {
		return dialectRoot.URI
	}
	return inherited
}

// landingRoot returns the dialect root a landing at documentPointer, holding
// node, is, where it is one: a schema the identity walk placed no schema at or
// above, content no grammar reads, writing a `$schema` naming a dialect, that
// no other landing's schema holds, so the `$schema` chooses the dialect of what
// it holds (docs/compilers/openapi.md#dialect-keywords). Whether one holds it
// turns on the landings alone, so no order of reading decides it.
func landingRoot(docs *documentSet, landings map[DocumentPointer]bool, documentPointer DocumentPointer, node *yaml.Node) (DialectRoot, bool) {
	if !landings[documentPointer] || heldBySchema(docs.at(documentPointer.Doc).identityState(), slices.Collect(documentPointer.Pointer.Tokens())) {
		return DialectRoot{}, false
	}
	for above := documentPointer.Pointer; above != ""; {
		above = above.Parent()
		if landings[DocumentPointer{Doc: documentPointer.Doc, Pointer: above}] {
			return DialectRoot{}, false
		}
	}
	node = nodeview.Deref(node)
	uri, written := scalarOf(docs.at(documentPointer.Doc).view.ChildByToken(node, "$schema"))
	if !written || docs.dialectRule(documentPointer.Doc, uri).NamesNone {
		return DialectRoot{}, false
	}
	return DialectRoot{At: documentPointer, URI: uri, Node: node}, true
}

// startDialect is the dialect a walk from documentPointer, holding node, starts
// in: the one documentPointer roots as a landing (landingRoot), else the one
// above it (dialectAbove).
func startDialect(docs *documentSet, dialects map[DocumentPointer]DialectRoot, landings map[DocumentPointer]bool, documentPointer DocumentPointer, node *yaml.Node) string {
	if dialectRoot, ok := landingRoot(docs, landings, documentPointer, node); ok {
		return dialectRoot.URI
	}
	return dialectAbove(docs, dialects, documentPointer)
}

// withLandingRoots returns roots with each landing in landings that is a
// dialect root of its own (landingRoot) added, roots itself where none is. Each
// landing's node is read as the walk that found it read it, charged then.
func withLandingRoots(docs *documentSet, landings map[DocumentPointer]bool, roots map[DocumentPointer]DialectRoot) map[DocumentPointer]DialectRoot {
	out := roots
	for at := range landings {
		doc := docs.at(at.Doc)
		path, _ := doc.view.DocumentPath(doc.root, at.Pointer)
		if dialectRoot, ok := landingRoot(docs, landings, at, path[len(path)-1]); ok {
			if len(out) == len(roots) {
				out = make(map[DocumentPointer]DialectRoot, len(roots)+1)
				maps.Copy(out, roots)
			}
			out[at] = dialectRoot
		}
	}
	return out
}
