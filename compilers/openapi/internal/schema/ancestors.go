// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
)

// ancestorsOfRun keys the run's ancestorIndex.
type ancestorsOfRun struct{}

// ancestorIndex holds each schema's discriminated ancestors, read once a run
// over the source's composition edges
// (docs/compilers/openapi.md#discriminator-value). The climb runs while the
// lowering decides each Base, so it reads the source rather than the IR.
type ancestorIndex struct {
	answers map[*schemaast.Schema]ancestorAnswer
	parents map[*schemaast.Schema][]*schemaast.Schema
	// components numbers each answered schema's strongly connected component
	// of the composition edges.
	components map[*schemaast.Schema]int
	walks      componentWalkPool[*schemaast.Schema]
}

// ancestorAnswer is one schema's discriminated ancestors: each with its least
// distance, nearest first, and the same grouped by distance.
type ancestorAnswer struct {
	at     []ancestorAt
	levels [][]*schemaast.Schema
}

// ancestorAt is a discriminated ancestor and the least number of composition
// edges the climb takes to it.
type ancestorAt struct {
	schema   *schemaast.Schema
	distance int
}

// ancestorIndexOf returns the run's ancestorIndex.
func ancestorIndexOf(loweringContext schemactx.Context) *ancestorIndex {
	return schemactx.Memoize(loweringContext, ancestorsOfRun{}, func() *ancestorIndex {
		return &ancestorIndex{answers: map[*schemaast.Schema]ancestorAnswer{}, parents: map[*schemaast.Schema][]*schemaast.Schema{},
			components: map[*schemaast.Schema]int{}}
	})
}

// ancestorLevels returns schema's discriminated ancestors grouped by least
// distance, nearest first, each level in the order the climb meets them: the
// nearest decides between two whose mappings name one subtype. The answer is
// the run's: a caller reorders a copy, never it.
func ancestorLevels(loweringContext schemactx.Context, schema *schemaast.Schema) [][]*schemaast.Schema {
	index := ancestorIndexOf(loweringContext)
	if answer, solved := index.answers[schema]; solved {
		return answer.levels
	}
	index.solve(loweringContext, schema)
	return index.answers[schema].levels
}

// onOneCompositionCycle reports whether a and b, two schemas, lie on one cycle
// of composition edges: each composes the other, at any depth.
func onOneCompositionCycle(loweringContext schemactx.Context, a, b *schemaast.Schema) bool {
	if a == nil || b == nil || a == b {
		return false
	}
	index := ancestorIndexOf(loweringContext)
	for _, schema := range [...]*schemaast.Schema{a, b} {
		if _, solved := index.answers[schema]; !solved {
			index.solve(loweringContext, schema)
		}
	}
	return index.components[a] == index.components[b]
}

// parentsOf returns the schemas schema's composition edges land on, in source
// order, each once: its $ref allOf entries, and the $ref of an
// aloneRefComponent. It counts each edge it reads (ancestorStepCount).
func (x *ancestorIndex) parentsOf(loweringContext schemactx.Context, schema *schemaast.Schema) []*schemaast.Schema {
	if parents, read := x.parents[schema]; read {
		return parents
	}
	var parents []*schemaast.Schema
	add := func(target *schemaast.Schema) {
		*ancestorStepCount(loweringContext)++
		if stated(target) && !slices.Contains(parents, target) {
			parents = append(parents, target)
		}
	}
	if aloneRefComponent(schema) {
		add(refBranchTarget(loweringContext, loweringContext.Statements().Read(schema)))
	}
	for branch := range allOfRefEntries(loweringContext, schema) {
		add(refBranchTarget(loweringContext, branch))
	}
	x.parents[schema] = parents
	return parents
}

// aloneRefComponent reports whether schema is a component of the entry
// document writing a $ref and nothing beside it, which lowers to a model with
// the Base the $ref names (docs/compilers/openapi.md#discriminator-value).
func aloneRefComponent(schema *schemaast.Schema) bool {
	if schema == nil || schema.Ref == nil || schema.At.Doc != reftable.Source {
		return false
	}
	_, state := ids.ComponentSchema(schema.At.Pointer)
	return state == ids.NamedComponent
}

// solve answers each unanswered schema the climb from start reaches, one
// strongly connected component at a time, parents first. A component's
// members are answered in source order, so no climb's start orders an answer.
func (x *ancestorIndex) solve(loweringContext schemactx.Context, start *schemaast.Schema) {
	walkComponentsIn(&x.walks, start,
		func(schema *schemaast.Schema) []*schemaast.Schema { return x.parentsOf(loweringContext, schema) },
		func(parent *schemaast.Schema) bool { _, solved := x.answers[parent]; return solved },
		func(component closedComponent[*schemaast.Schema]) {
			members := slices.Clone(component.members)
			slices.SortFunc(members, compareSchemaPlaces)
			x.answerComponent(loweringContext, members)
		})
}

// compareSchemaPlaces orders two schemas by their documents, then their
// pointers as the documents are written.
func compareSchemaPlaces(a, b *schemaast.Schema) int {
	return cmp.Or(cmp.Compare(a.At.Doc, b.At.Doc), jsonpointer.ComparePointers(a.At.Pointer, b.At.Pointer))
}

// answerComponent answers each member of a strongly connected component whose
// edges out land on answered components. The members share the ancestors
// outside it and add the component's other discriminated members, never
// themselves: a schema on a composition cycle is no ancestor of its own.
func (x *ancestorIndex) answerComponent(loweringContext schemactx.Context, members []*schemaast.Schema) {
	in := make(map[*schemaast.Schema]bool, len(members))
	for _, member := range members {
		in[member] = true
	}
	var outside []ancestorAt
	children := map[*schemaast.Schema][]*schemaast.Schema{}
	for _, member := range members {
		for _, parent := range x.parentsOf(loweringContext, member) {
			if in[parent] {
				children[parent] = append(children[parent], member)
				continue
			}
			outside = x.through(loweringContext, outside, parent)
		}
	}
	component := len(x.components)
	found := make(map[*schemaast.Schema][]ancestorAt, len(members))
	for _, discriminated := range members {
		if discriminates(loweringContext, discriminated) {
			for member, distance := range distancesTo(children, discriminated) {
				found[member] = append(found[member], ancestorAt{schema: discriminated, distance: distance})
			}
		}
	}
	for _, member := range members {
		inside := found[member]
		slices.SortFunc(inside, func(a, b ancestorAt) int { return compareSchemaPlaces(a.schema, b.schema) })
		x.answers[member] = groupedAnswer(slices.Concat(outside, inside))
		x.components[member] = component
	}
}

// through appends to found what the edge to parent brings: parent itself one
// edge away, where it writes a discriminator, then each of its answer's
// ancestors one edge further.
func (x *ancestorIndex) through(loweringContext schemactx.Context, found []ancestorAt, parent *schemaast.Schema) []ancestorAt {
	if discriminates(loweringContext, parent) {
		found = append(found, ancestorAt{schema: parent, distance: 1})
	}
	for _, ancestor := range x.answers[parent].at {
		found = append(found, ancestorAt{schema: ancestor.schema, distance: ancestor.distance + 1})
	}
	return found
}

// distancesTo returns the least number of a component's edges from each
// member that reaches target to it, target itself left out, walking
// children, the component's edges reversed, breadth first from target.
func distancesTo(children map[*schemaast.Schema][]*schemaast.Schema, target *schemaast.Schema) map[*schemaast.Schema]int {
	distances := map[*schemaast.Schema]int{}
	level := []*schemaast.Schema{target}
	for distance := 1; len(level) > 0; distance++ {
		var next []*schemaast.Schema
		for _, schema := range level {
			for _, child := range children[schema] {
				if _, seen := distances[child]; seen || child == target {
					continue
				}
				distances[child] = distance
				next = append(next, child)
			}
		}
		level = next
	}
	return distances
}

// groupedAnswer keeps each ancestor of found at its least distance, nearest
// first and, at one distance, in the order found lists them, and groups them
// by distance.
func groupedAnswer(found []ancestorAt) ancestorAnswer {
	least := make(map[*schemaast.Schema]int, len(found))
	for _, ancestor := range found {
		if distance, seen := least[ancestor.schema]; !seen || ancestor.distance < distance {
			least[ancestor.schema] = ancestor.distance
		}
	}
	var answer ancestorAnswer
	for _, ancestor := range found {
		if least[ancestor.schema] == ancestor.distance {
			answer.at = append(answer.at, ancestor)
			delete(least, ancestor.schema)
		}
	}
	slices.SortStableFunc(answer.at, func(a, b ancestorAt) int { return cmp.Compare(a.distance, b.distance) })
	for i, ancestor := range answer.at {
		if i == 0 || answer.at[i-1].distance != ancestor.distance {
			answer.levels = append(answer.levels, nil)
		}
		answer.levels[len(answer.levels)-1] = append(answer.levels[len(answer.levels)-1], ancestor.schema)
	}
	return answer
}
