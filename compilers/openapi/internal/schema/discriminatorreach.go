// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// discriminatorReach is what a run knows of which schemas compose a schema
// writing a discriminator (composesDiscriminator), with the count of schemas
// the run's walks for discriminators read, its own and ancestorLevels', which
// only the tests read.
type discriminatorReach struct {
	of    map[*statement.Schema]bool
	reads int
}

// discriminatorReachKey keys the run's discriminatorReach.
type discriminatorReachKey struct{}

// discriminatorReachStore returns the run's discriminatorReach, made on the
// first ask.
func discriminatorReachStore(loweringContext lowering.Ctx) *discriminatorReach {
	return lowering.ReadOncePerRun(loweringContext, discriminatorReachKey{}, func() *discriminatorReach {
		return &discriminatorReach{of: map[*statement.Schema]bool{}}
	})
}

// composesDiscriminator reports whether a $ref entry of schema's allOf names,
// at any depth, a schema writing a discriminator, along the entries
// ancestorLevels follows (unvisitedRefTargets) but with no depth cut: where it
// is false, that walk finds nothing. Each schema is read once a run, in one
// walk with no recursion, as a hierarchy may be as deep as it is large, and one
// that walk meets again on its own path, a composition cycle, answers true,
// which only leaves the question to ancestorLevels.
func composesDiscriminator(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	store := discriminatorReachStore(loweringContext)
	if answer, read := store.of[schema]; read {
		return answer
	}
	walk := discriminatorWalk{c: loweringContext, store: store, onPath: map[*statement.Schema]bool{}}
	walk.enter(schema)
	for len(walk.path) > 0 {
		walk.step()
	}
	return store.of[schema]
}

// discriminatorWalk is one walk of composesDiscriminator: the schemas entered
// and not yet answered, deepest last, each with the targets of its $ref
// entries and how many of them it has read.
type discriminatorWalk struct {
	c      lowering.Ctx
	store  *discriminatorReach
	path   []discriminatorFrame
	onPath map[*statement.Schema]bool
}

// discriminatorFrame is one schema on a discriminatorWalk's path.
type discriminatorFrame struct {
	schema  *statement.Schema
	targets []*statement.Schema
	next    int
	found   bool
}

// enter puts schema on the walk's path, with the stated targets of its $ref
// entries in source order.
func (w *discriminatorWalk) enter(schema *statement.Schema) {
	w.store.reads++
	var targets []*statement.Schema
	for entry := range allOfRefEntries(w.c, schema) {
		if target := refBranchTarget(w.c, entry); stated(target) {
			targets = append(targets, target)
		}
	}
	w.onPath[schema] = true
	w.path = append(w.path, discriminatorFrame{schema: schema, targets: targets})
}

// step reads the next target of the deepest schema on the path, entering one
// no walk has answered, or, where the schema has an answer, records it and
// hands it to the schema below.
func (w *discriminatorWalk) step() {
	top := &w.path[len(w.path)-1]
	if top.found || top.next == len(top.targets) {
		found, schema := top.found, top.schema
		w.store.of[schema] = found
		delete(w.onPath, schema)
		w.path = w.path[:len(w.path)-1]
		if found && len(w.path) > 0 {
			w.path[len(w.path)-1].found = true
		}
		return
	}
	target := top.targets[top.next]
	top.next++
	answer, read := w.store.of[target]
	switch {
	case target.Discriminator() != nil, w.onPath[target]:
		top.found = true
	case read:
		top.found = answer
	default:
		w.enter(target)
	}
}
