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
	// conjuncts are the members the position composes (composition), or none.
	conjuncts []conjunct
	// chosen is the member whose type holds the most members' types.
	chosen int
}

// judgePosition judges ms, members of decls at depth, against each other, each
// pair at the sites its two declarations were written, and picks the chosen member
// (widestCone) and the conjuncts (composition).
func (g *Merger) judgePosition(decls []declaration, ms []member, depth int) position {
	memberCount := len(ms)
	pos := position{members: ms, rel: make([][]relation, memberCount), written: make([]ir.Provenance, memberCount)}
	for i := range memberCount {
		pos.rel[i] = make([]relation, memberCount)
		pos.rel[i][i] = relSame
		if typeDef, ok := g.resolve(ms[i].ref.Target); ok {
			pos.written[i] = typeDef.Common().Provenance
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
			pos.rel[i][j], pos.rel[j][i] = rel, rel.flipped()
		}
	}
	pos.chosen = pos.widestCone()
	pos.conjuncts = pos.composition(g.registryReader())
	return pos
}

// subsumes reports whether member i's type is the same as member j's,
// narrower, or intersects it, so a type of member i's, with what an
// intersection adds, loses nothing member j says of its type.
func (p position) subsumes(i, j int) bool {
	return p.rel[i][j] == relSame || p.rel[i][j] == firstTypeIsNarrower || p.rel[i][j] == relIntersect
}

// widestCone returns the member whose type holds the most members' types: of
// those holding as many, the one representing its type (represents), and of
// different types the last, where a spec writes the specialization. Of the
// chosen member's copies the least is chosen (leastOfItsCopies), so no order of
// them decides which node the field names.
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

// leastOfItsCopies returns, of member chosen and every member whose type is
// the same as its, the one representing the rest (represents), which a tie in
// widestCone may have passed over where a copy came before a member of another
// type it was then passed over for.
func (p position) leastOfItsCopies(chosen int) int {
	best := chosen
	for k := range p.members {
		if p.rel[chosen][k] == relSame && p.compareTargets(k, best) < 0 {
			best = k
		}
	}
	return best
}

// represents reports whether member i is the one member j, of one type with
// it, is read as: the one whose target is the least (compareTargets), so no
// declaration order decides which node the field names, else the later.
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

// intersecting returns the chosen member and each other member of the cone
// whose type intersects its, or is a copy of it whose node nothing else holds
// (hasUnheldCopy), the later first: the members a node holding them all is
// built of. A copy differing in its notes alone gives them to that node, so no
// note is passed over.
func (p position) intersecting(cone, hasUnheldCopy memberPredicate) (member, []member) {
	var partners []member
	for k, member := range slices.Backward(p.members) {
		if k == p.chosen || !cone(k) {
			continue
		}
		if rel := p.rel[p.chosen][k]; rel == relIntersect || rel == relSame && member.ref.Target != p.members[p.chosen].ref.Target && hasUnheldCopy(k) {
			partners = append(partners, member)
		}
	}
	return p.members[p.chosen], partners
}

// null returns a TypeRef targeting target whose null admission is the
// intersection of every cone member's null admission (registry.nullAdmission),
// including null admitted via union variants or the top type. When every cone
// member admits null and target itself already admits null (e.g. a union with a
// nullable variant or the top type), Nullable is set only if every cone
// member's reference also sets Nullable; otherwise Nullable is set with the
// joined inference markers of every cone member's null admission.
func (p position) null(registry registryReader, cone memberPredicate, target ir.TypeID, depth int) ir.TypeRef {
	var refNull ir.TypeRef
	seeded := false
	allAdmitNull := true
	var joinedInferred ir.Inferred
	for index, member := range p.members {
		if !cone(index) {
			continue
		}
		admits, inferred := registry.nullAdmission(member.ref, depth)
		if !admits {
			allAdmitNull = false
			break
		}
		joinedInferred = ir.JoinInferred(joinedInferred, inferred)
		if !seeded {
			refNull, seeded = member.ref, true
		} else {
			refNull = intersectNull(refNull, member.ref)
		}
	}
	if !allAdmitNull {
		return ir.TypeRef{Target: target}
	}
	if targetAdmitsNull, _ := registry.targetNullAdmission(target, depth); targetAdmitsNull {
		return ir.TypeRef{Target: target, Nullable: refNull.Nullable, Inferred: refNull.Inferred}
	}
	return ir.TypeRef{Target: target, Nullable: true, Inferred: joinedInferred}
}
