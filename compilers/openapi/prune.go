// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package openapi

import (
	"context"
	"maps"
	"reflect"
	"slices"

	"github.com/dexpace/morphic/ir"
)

// typeIDType is the reflect.Type of ir.TypeID, which a walk tells a reference
// to a type by.
var typeIDType = reflect.TypeFor[ir.TypeID]()

// walkContextFunc is how pruneUnreferencedTypes walks a value:
// ir.WalkDocumentContext in production, or a stub in tests that exercises
// truncation and cancellation.
type walkContextFunc func(ctx context.Context, root any, path string, visitors ...ir.Visitor) (bool, error)

// pruneUnreferencedTypes returns doc with every unreachable anonymous type
// seeded from discarded (a discarded node or an anonymous descendant reachable
// only through discarded nodes) removed through an ir.Editor. A node is live
// when any non-anonymous type or any typed ir.TypeID outside doc.Types reaches
// it through typed TypeID references (including UnmodeledEntry.Targets). Any
// unreachable anonymous node not seeded from discarded is deliberately left in
// doc.Types so irverify reports accidental orphans instead of hiding them. A
// cancelled or truncated walk removes nothing so no live type is dropped.
func pruneUnreferencedTypes(ctx context.Context, doc *ir.Document, discarded map[ir.TypeID]bool) (*ir.Document, []ir.Diagnostic) {
	return pruneUnreferencedTypesWith(ctx, doc, discarded, ir.WalkDocumentContext)
}

// pruneUnreferencedTypesWith is pruneUnreferencedTypes walking with walk.
func pruneUnreferencedTypesWith(ctx context.Context, doc *ir.Document, discarded map[ir.TypeID]bool, walk walkContextFunc) (*ir.Document, []ir.Diagnostic) {
	if len(discarded) == 0 {
		return doc, nil
	}
	anon := anonymousTypes(doc.Types)
	seeds := anonymousSeeds(anon, discarded)
	if len(seeds) == 0 {
		return doc, nil
	}
	roots, complete := rootsOutsideTypes(ctx, doc, anon, walk)
	if !complete {
		return doc, nil
	}
	named, edges := anonymousEdges(doc.Types, anon)
	live := reachableFrom(append(roots, named...), edges, nil)
	dead := slices.Sorted(maps.Keys(reachableFrom(seeds, edges, live)))
	if len(dead) == 0 {
		return doc, nil
	}
	editor := ir.NewEditor(doc)
	for _, id := range dead {
		editor.RemoveType(id)
	}
	return editor.Finish()
}

// anonymousSeeds returns the IDs in discarded that exist as anonymous types in
// anon.
func anonymousSeeds(anon, discarded map[ir.TypeID]bool) []ir.TypeID {
	var seeds []ir.TypeID
	for id := range discarded {
		if anon[id] {
			seeds = append(seeds, id)
		}
	}
	return seeds
}

// anonymousTypes returns the set of anonymous type IDs in types, skipping any
// nil definition.
func anonymousTypes(types ir.TypeRegistry) map[ir.TypeID]bool {
	anon := make(map[ir.TypeID]bool)
	for id, td := range types {
		if !ir.IsNilTypeDef(td) && td.Common().Anonymous {
			anon[id] = true
		}
	}
	return anon
}

// rootsOutsideTypes returns each anonymous type of anon that doc references
// outside doc.Types, through any typed ir.TypeID, reporting false where the
// walk was truncated or cancelled and may have missed one.
func rootsOutsideTypes(ctx context.Context, doc *ir.Document, anon map[ir.TypeID]bool, walk walkContextFunc) ([]ir.TypeID, bool) {
	outside := *doc
	outside.Types = nil
	var roots []ir.TypeID
	visit := ir.VisitFunc(func(value reflect.Value, _ ir.WalkPath) bool {
		if value.Type() != typeIDType {
			return true
		}
		if id, _ := reflect.TypeAssert[ir.TypeID](value); anon[id] {
			roots = append(roots, id)
		}
		return false
	})
	truncated, err := walk(ctx, &outside, ir.DocumentPath, visit)
	return roots, err == nil && !truncated
}

// anonymousEdges returns each anonymous type of anon a non-anonymous definition
// of types references, and those each anonymous definition does, by its ID. An
// ir.EntityRef or an ir.DocRef, which ir.TypeEdges counts as no reference, is
// filled only after pruning (applyWholeDocumentPolicies).
func anonymousEdges(types ir.TypeRegistry, anon map[ir.TypeID]bool) (named []ir.TypeID, edges map[ir.TypeID][]ir.TypeID) {
	edges = make(map[ir.TypeID][]ir.TypeID, len(anon))
	for id, typeDef := range types {
		for target := range ir.TypeEdges(typeDef) {
			switch {
			case !anon[target]:
			case anon[id]:
				edges[id] = append(edges[id], target)
			default:
				named = append(named, target)
			}
		}
	}
	return named, edges
}

// reachableFrom returns each ID the edges lead to from starts, the starts
// among them, entering none of barred.
func reachableFrom(starts []ir.TypeID, edges map[ir.TypeID][]ir.TypeID, barred map[ir.TypeID]bool) map[ir.TypeID]bool {
	reached := make(map[ir.TypeID]bool, len(starts))
	stack := slices.Clone(starts)
	for len(stack) > 0 {
		id := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if barred[id] || reached[id] {
			continue
		}
		reached[id] = true
		stack = append(stack, edges[id]...)
	}
	return reached
}
