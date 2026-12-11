// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
)

// baseCache answers the resource a position read as a schema is in
// (ReferenceTargetTable.Base, ReferenceTargetTable.Resource) as
// resources.holding does, remembering the walk at each position it passes. A
// position below one walked before starts there rather than at its document's
// root, so asking at every level of a deep schema walks its depth once rather
// than once a level. Where ids says a document is read through its dialects
// (identifiers.readsDialects), each schema is read in the one the schema
// holding it enters (resources.enterIn).
type baseCache struct {
	res   resources
	walks map[DocumentPointer]baseWalkEntry
	ids   *identifiers
}

// baseWalkEntry is the walk to a position, stopped there on the way to one
// below: the node there, the state the grammar reads it at, the resource the
// walk is in past it, with whether that is known, the dialect what is below it
// is read in, and whether a schema holds it (heldBySchema).
type baseWalkEntry struct {
	node    *yaml.Node
	in      schemaResource
	dialect string
	inState grammarState
	known   bool
	held    bool
}

// newBases returns a baseCache over resReader, whose documents' dialect roots
// ids holds, having walked nothing.
func newBases(resReader resources, ids *identifiers) *baseCache {
	return &baseCache{res: resReader, walks: map[DocumentPointer]baseWalkEntry{}, ids: ids}
}

// holding is resources.holding of documentPointer read as a schema, along what
// its pointer reaches from its document's root. A pointer that is not valid is
// walked from the root each time, as holding spells a resource's root on one
// otherwise than by its prefixes.
func (b *baseCache) holding(documentPointer DocumentPointer) (schemaResource, bool) {
	if !documentPointer.Pointer.IsValid() {
		path, _ := b.res.docs.path(documentPointer)
		return b.res.holding(documentPointer, path, true /* schema */, b.ids.readsDialects(documentPointer.Doc))
	}
	at := prefixes(documentPointer, nodeview.MaxPointerSegments)
	reached, ok := b.walk(at)
	if !ok {
		return b.res.document(documentPointer.Doc), true
	}
	// Read as a schema whatever the grammar reads it as, its own identifier
	// counts, so it is entered from the walk above it, as past enters a schema.
	before := b.start(documentPointer.Doc)
	if reached > 0 {
		before = b.walks[at[reached-1]]
	}
	entry := b.entered(before, b.walks[at[reached]].node, at[reached])
	return entry.res, entry.known
}

// start is where a walk of document id starts, above its root: in its own
// resource, read in its default dialect, held by nothing.
func (b *baseCache) start(id DocID) baseWalkEntry {
	return baseWalkEntry{in: b.res.document(id), known: true, dialect: b.res.docs.at(id).defaultDialect()}
}

// walk walks at, the positions on the way to one, as far as its document holds
// them, from the deepest one walked before, remembering each it passes. It
// returns the index of the last one reached, and false where the document's
// root is no node at all.
func (b *baseCache) walk(at []DocumentPointer) (int, bool) {
	doc := b.res.docs.at(at[0].Doc)
	k := b.deepest(at)
	if k < 0 {
		docRoot := nodeview.Deref(doc.root)
		if docRoot == nil {
			return 0, false
		}
		b.res.docs.work.spend(1)
		b.walks[at[0]] = b.past(b.start(at[0].Doc), docRoot, doc.identityState(), at[0])
		k = 0
	}
	for ; k+1 < len(at); k++ {
		from, token := b.walks[at[k]], at[k+1].Pointer.LastToken()
		child := nodeview.Deref(doc.view.ChildByToken(from.node, token))
		if child == nil {
			break
		}
		b.res.docs.work.spend(1)
		nextState := stepIn(b.res.docs, at[0].Doc, from.node, from.inState, token, from.dialect)
		b.walks[at[k+1]] = b.past(from, child, nextState, at[k+1])
	}
	return k, true
}

// deepest is the index of the deepest of at walked before, or -1 for none. A
// walk remembers every position on its way, so those walked are a run from the
// first, and a search halving it finds its end.
func (b *baseCache) deepest(at []DocumentPointer) int {
	depth := len(at) - 1
	if _, ok := b.walks[at[depth]]; ok {
		return depth
	}
	lo, hi := -1, depth
	if depth > 0 {
		if _, ok := b.walks[at[depth-1]]; ok {
			return depth - 1 // the parent of a position asked, as a deep schema's levels ask
		}
		hi = depth - 1
	}
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if _, ok := b.walks[at[mid]]; ok {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}

// prefixes is the positions on the way to documentPointer from its document's
// root, documentPointer's among them, of at most most tokens, as
// nodeview.View.DocumentPath follows at most that many. documentPointer's
// pointer is valid, so each '/' past the first character begins a token.
func prefixes(documentPointer DocumentPointer, most int) []DocumentPointer {
	at := []DocumentPointer{{Doc: documentPointer.Doc}}
	for i := 1; i < len(documentPointer.Pointer) && len(at) <= most; i++ {
		if documentPointer.Pointer[i] == '/' {
			at = append(at, DocumentPointer{Doc: documentPointer.Doc, Pointer: documentPointer.Pointer[:i]})
		}
	}
	if documentPointer.Pointer != "" && len(at) <= most {
		at = append(at, documentPointer)
	}
	return at
}

// past is the walk from, gone on to node at here, which the grammar reads at
// curState: a schema, or a position of a document of schemas, is entered, so
// an identifier it writes starts the resource the walk is in past it, and its
// `$schema` the dialect (resources.holding).
func (b *baseCache) past(from baseWalkEntry, node *yaml.Node, curState grammarState, here DocumentPointer) baseWalkEntry {
	out := baseWalkEntry{node: node, inState: curState, in: from.in, known: from.known, dialect: from.dialect, held: heldBelow(from)}
	if curState == sSchema || curState == sLoose {
		entry := b.entered(from, node, here)
		out.in, out.known, out.dialect = entry.res, entry.known, entry.dialect
	}
	return out
}

// entered is what the walk from enters at the schema node at here: the resource
// it is in past it, whether that is known, and the dialect what node holds is
// read in, as resources.holding enters each schema on its way.
func (b *baseCache) entered(from baseWalkEntry, node *yaml.Node, here DocumentPointer) schemaEntry {
	entry := schemaEntry{dialect: from.dialect}
	if b.ids.readsDialects(here.Doc) {
		held := heldBelow(from)
		entry = b.res.enterIn(from.in, here, node, from.dialect, func() bool { return held })
	} else {
		entry = b.res.enter(from.in, node, b.res.docs.dialectRule(here.Doc, from.dialect))
		entry.dialect = from.dialect
	}
	if entry.rooted {
		entry.res.root = here
	}
	entry.known = from.known && entry.known
	return entry
}

// heldBelow reports whether a schema holds what lies directly below the walk
// from: one does at or above it.
func heldBelow(from baseWalkEntry) bool {
	return from.held || from.inState == sSchema || from.inState == sLoose
}
