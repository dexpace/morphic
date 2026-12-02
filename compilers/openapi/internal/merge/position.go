// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"slices"

	"github.com/dexpace/morphic/ir"
)

// member is one declaration's type at a position of a field: the field's own
// type, or what a container that declaration's type names holds there.
type member struct {
	ref  ir.TypeRef
	decl declarationIndex
}

// position is the members at one position of a field, every pair judged once:
// the one holding the most (chosen member) and those the field composes, judged alike
// for the field's own types and for what their containers hold.
type position struct {
	members []member
	// rel[i][j] is the judgment of members[i]'s type against members[j]'s.
	rel [][]relation
	// written is where each member's target node is written, the zero
	// provenance for one the registry does not hold (compareTargets).
	written []ir.Provenance
	// chosen is the member whose type holds the most members' types.
	chosen int
	// conjuncts are the members the position composes (composition), or none.
	conjuncts []conjunct
}

// judgePosition judges ms, members of decls at depth, against each other, each
// pair at the sites its two declarations were written, and picks the chosen member
// (widestCone) and the conjuncts (composition).
func (g *Merger) judgePosition(decls []declaration, ms []member, depth int) position {
	memberCount := len(ms)
	position := position{members: ms, rel: make([][]relation, memberCount), written: make([]ir.Provenance, memberCount)}
	for i := range memberCount {
		position.rel[i] = make([]relation, memberCount)
		position.rel[i][i] = relSame
		if typeDef, ok := g.resolve(ms[i].ref.Target); ok {
			position.written[i] = typeDef.Common().Provenance
		}
	}
	sites := make([][]ir.Provenance, len(decls))
	for _, member := range ms {
		sites[member.decl] = decls[member.decl].sites()
	}
	for i := range memberCount {
		for j := i + 1; j < memberCount; j++ {
			judge := g.judgeAt(sites[ms[i].decl], sites[ms[j].decl])
			rel := judge.relateFrom(ms[i].ref, ms[j].ref, depth)
			position.rel[i][j], position.rel[j][i] = rel, rel.flipped()
		}
	}
	position.chosen = position.widestCone()
	position.conjuncts = position.composition(g.registryReader())
	return position
}

// subsumes reports whether member i's type is the same as member j's or narrower,
// or intersects it: a type of member i's, with what a intersecting adds, loses nothing
// member j says of its type.
func (p position) subsumes(i, j int) bool {
	return p.rel[i][j] == relSame || p.rel[i][j] == firstTypeIsNarrower || p.rel[i][j] == relIntersect
}

// widestCone returns the member whose type holds the most members' types: of
// those holding as many, the one representing its type (represents), and of
// different types the last, where a spec writes the specialization. A type
// within every other is the intersection and wins whatever the order; types
// that intersect each hold the other, and the chosen member's node takes what
// each adds (builder). Otherwise the type losing the fewest members is chosen,
// each loss reported. Of the chosen member's copies the least wins
// (leastOfItsCopies), so no order of them decides which node the field names.
func (p position) widestCone() int {
	best, widest := 0, 0
	for i := range p.members {
		width := 0
		for j := range p.members {
			if p.subsumes(i, j) {
				width++
			}
		}
		if width > widest || (width == widest && (p.rel[i][best] != relSame || p.represents(i, best))) {
			best, widest = i, width
		}
	}
	return p.leastOfItsCopies(best)
}

// leastOfItsCopies returns, of chosen member and every member whose type is the same
// as its, the one representing the rest (represents): the least target, which a
// tie in the loop above may have passed over where a copy came before a member
// of another type it then lost to.
func (p position) leastOfItsCopies(chosen int) int {
	best := chosen
	for k := range p.members {
		if p.rel[chosen][k] == relSame && p.compareTargets(k, best) < 0 {
			best = k
		}
	}
	return best
}

// represents reports whether member i is the one member j is read as, the two of one type: the
// one whose target is the least (compareTargets), so no declaration order
// decides which node the field names, else the later.
func (p position) represents(i, j int) bool {
	if order := p.compareTargets(i, j); order != 0 {
		return order < 0
	}
	return i > j
}

// compareTargets orders the targets of members i and j as a fold names the
// least of nodes alike (compareWrittenTargets), zero where they name one.
func (p position) compareTargets(i, j int) int {
	a, b := p.members[i].ref.Target, p.members[j].ref.Target
	if a == b {
		return 0
	}
	return compareWrittenTargets(a, p.written[i], b, p.written[j])
}

// intersecting returns the chosen member and each other member of the cone whose type
// intersects its (relIntersect), or is a copy of it whose node nothing else holds
// (unheldCopy), the members a node holding them all is built of, the later
// first: what two give differently is the first's (builder.adoptInto). A copy
// differing in its notes alone gives them to that node, so no note is lost.
func (p position) intersecting(cone, unheldCopy func(k int) bool) (member, []member) {
	var partners []member
	for k, member := range slices.Backward(p.members) {
		if k == p.chosen || !cone(k) {
			continue
		}
		if rel := p.rel[p.chosen][k]; rel == relIntersect || rel == relSame && member.ref.Target != p.members[p.chosen].ref.Target && unheldCopy(k) {
			partners = append(partners, member)
		}
	}
	return p.members[p.chosen], partners
}

// null is what null the type of the members cone keeps admits: where every one
// of them does (intersectNull), as foldNullVerdicts states for a single schema.
// The top type admits null whatever its bit says, so a member of it below a
// chosen member of another type says nothing of null.
func (p position) null(reg registryReader, cone func(k int) bool, depth int) ir.TypeRef {
	var merged ir.TypeRef
	seeded := false
	for k, member := range p.members {
		switch {
		case !cone(k):
		case p.rel[p.chosen][k] != relSame && targetsTop(reg, member.ref, depth):
		case !seeded:
			merged, seeded = member.ref, true
		default:
			merged = intersectNull(merged, member.ref)
		}
	}
	return merged
}

// targetsTop reports whether ref, a member's type at depth, targets the
// schemaless top type as the judgment reads one (registry.topAt).
func targetsTop(reg registryReader, ref ir.TypeRef, depth int) bool {
	typeDef, ok := reg.resolve(ref.Target)
	return ok && reg.topAt(typeDef, depth)
}
