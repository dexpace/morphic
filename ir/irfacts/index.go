// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts

import (
	"sync"
	"sync/atomic"

	"github.com/dexpace/morphic/ir"
)

// DocumentFacts holds the facts of one [ir.Document]. Each of its indexes is
// built in full the first time one of its facts needs it, and never written
// again. A relation [ir] walks, subtypes and exposed properties, is walked as
// ir walks it while the walks cost less than indexing would: until they have
// taken as many steps as the registry holds types.
//
// An Index never writes its document. Its answers do not follow later changes,
// so a caller that changes the document builds a new Index. It is safe for
// concurrent use. Its zero value indexes no document.
type DocumentFacts struct {
	doc         *ir.Document
	hierarchy   *hierarchy
	exposure    *exposure
	graph       *typeGraph
	usage       map[ir.TypeID]UsageFlags
	components  *components
	composition *composition
	correlation *correlations
	ownerPaths  map[ir.TypeID]*ownerStep

	subtypeWalks  atomic.Int64 // steps left to walk subtype questions before indexing the hierarchy
	exposureWalks atomic.Int64 // steps left to walk exposure questions before indexing them

	hierarchyOnce   sync.Once
	exposureOnce    sync.Once
	graphOnce       sync.Once
	usageOnce       sync.Once
	componentsOnce  sync.Once
	compositionOnce sync.Once
	correlationOnce sync.Once
	ownerPathOnce   sync.Once
	partialOnce     sync.Once

	partial bool
}

// New returns the index of doc's facts. It builds nothing: each index is built
// when one of its facts first needs it. A nil doc is allowed and has no facts.
func New(doc *ir.Document) *DocumentFacts {
	documentFacts := &DocumentFacts{doc: doc}
	steps := int64(len(documentFacts.registry()))
	documentFacts.subtypeWalks.Store(steps)
	documentFacts.exposureWalks.Store(steps)
	return documentFacts
}

// IsSubtype answers ir.IsSubtype for the index's document. Its first questions
// are walked as ir.IsSubtype walks them, until the walks have taken as many
// steps as the registry holds types. After that, or once another fact has
// indexed the hierarchy, a question is a few comparisons, unless one of base's
// subtypes has a supertype that is neither base nor below it, as only a model
// naming two supertypes can bring about; a pair the comparisons leave open is
// walked.
func (x *DocumentFacts) IsSubtype(target, base ir.TypeID) bool {
	if limit := x.subtypeWalks.Load(); limit > 0 {
		sub, spent, ok := ir.IsSubtypeWithin(x.doc, target, base, int(limit))
		x.subtypeWalks.Add(-int64(spent))
		if ok {
			return sub
		}
	}
	if sub, settled := x.hierarchyIndex().subtype(target, base); settled {
		return sub
	}
	return ir.IsSubtype(x.doc, target, base)
}

// Subtypes returns every type of the document that [DocumentFacts.IsSubtype]
// holds a subtype of base, in sorted order, as a slice the caller owns. It is
// nil when there are none.
func (x *DocumentFacts) Subtypes(base ir.TypeID) []ir.TypeID {
	return x.hierarchyIndex().descendants(base)
}

// DirectSubtypes returns the declared models naming base among their
// supertypes, as ir.Supertypes reads them, in sorted order, each once for
// every time it names base. The slice is the index's own: the caller must
// not modify it.
func (x *DocumentFacts) DirectSubtypes(base ir.TypeID) []ir.TypeID {
	return x.hierarchyIndex().childrenOf(base)
}

// Partial reports whether the facts the index reads from the document's
// operations, Usage, Correlation and OwnerPath, may answer for part of it: whether
// ir.ForEachOperation, which reads at least what they read, stopped at a bound.
// A caller taking those answers as the whole document's asks it first.
func (x *DocumentFacts) Partial() bool {
	x.partialOnce.Do(func() { x.partial = ir.ForEachOperation(x.doc, func(ir.Operation) {}) })
	return x.partial
}

// registry returns the document's registry, nil when there is no document.
func (x *DocumentFacts) registry() ir.TypeRegistry {
	if x.doc == nil {
		return nil
	}
	return x.doc.Types
}

// hierarchyIndex returns the subtype index, built once, after which subtype
// questions stop walking.
func (x *DocumentFacts) hierarchyIndex() *hierarchy {
	x.hierarchyOnce.Do(func() {
		x.hierarchy = newHierarchy(x.registry())
		x.subtypeWalks.Store(0)
	})
	return x.hierarchy
}

// exposureIndex returns the index of what each type exposes, built once, after
// which exposure questions stop walking.
func (x *DocumentFacts) exposureIndex() *exposure {
	x.exposureOnce.Do(func() {
		x.exposure = newExposure(x.registry())
		x.exposureWalks.Store(0)
	})
	return x.exposure
}

// typeGraph returns the type graph, built once.
func (x *DocumentFacts) typeGraph() *typeGraph {
	x.graphOnce.Do(func() { x.graph = newTypeGraph(x.registry(), x.hierarchyIndex()) })
	return x.graph
}

// usageIndex returns the usage of every type, derived once.
func (x *DocumentFacts) usageIndex() map[ir.TypeID]UsageFlags {
	x.usageOnce.Do(func() { x.usage = newUsage(x.doc, x.typeGraph()) })
	return x.usage
}

// componentIndex returns the components of the type graph, built once.
func (x *DocumentFacts) componentIndex() *components {
	x.componentsOnce.Do(func() { x.components = newComponents(x.typeGraph()) })
	return x.components
}
