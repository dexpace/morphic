// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"cmp"
	"encoding/json/jsontext"
	"maps"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// SettleCompositionCycle settles the members of a cyclic composition component
// as one unit: one fold per wire name over every member's declarations, own and
// brought, each member taking its result, the reports said once with each
// member's field as decided. tables holds the settled table of each type a
// member composes outside the component. It returns each member's table.
//
// merger is built for the member of least type ID, and a fold mints at that
// member's brought form, <member>/allOf/properties/<name> (composedMember): one
// model belongs to one component. The declarations fold in the order they are
// written (settleAcross).
func SettleCompositionCycle(members []*ModelPropertyDeclarations, merger Merger,
	tables map[ir.TypeID]RedeclaredWireNameTable, shared map[string]bool,
) ([]ir.Diagnostic, map[ir.TypeID]RedeclaredWireNameTable) {
	members = slices.SortedFunc(slices.Values(members), func(a, b *ModelPropertyDeclarations) int { return cmp.Compare(a.m.ID, b.m.ID) })
	inComponent := make(map[ir.TypeID]bool, len(members))
	for _, member := range members {
		inComponent[member.m.ID] = true
	}
	brought, inherited, diags := componentBrought(members, merger, tables, inComponent)
	own := componentOwn(members)
	for _, wire := range slices.Sorted(maps.Keys(own)) {
		diags = append(diags, settleAcross(members, merger, slices.Concat(own[wire], brought[wire]))...)
		delete(brought, wire)
	}
	for _, wire := range slices.Sorted(maps.Keys(brought)) {
		diags = append(diags, settleAcross(members, merger, brought[wire])...)
	}
	return diags, componentTables(members, own, inherited, shared)
}

// componentBrought returns, by wire name, the declarations the parts of the
// component's members outside it bring, each brought once (leftOf) through the
// entry naming its part in the member composing it, and the one declaration
// each name its parts leave one of. A part outside the component brings no
// declaration a member makes, since a part composing a member is in the
// component: one that does is an internal error, and is not brought.
func componentBrought(members []*ModelPropertyDeclarations, merger Merger, tables map[ir.TypeID]RedeclaredWireNameTable,
	inComponent map[ir.TypeID]bool,
) (map[string][]declaration, RedeclaredWireNameTable, []ir.Diagnostic) {
	type broughtCandidate struct {
		candidate
		parts []composedEntry
	}
	byWire := map[string][]broughtCandidate{}
	var diags []ir.Diagnostic
	for _, member := range members {
		parts := member.parts()
		for i, part := range parts {
			for _, wire := range slices.Sorted(maps.Keys(tables[part.target])) {
				declared := tables[part.target][wire]
				if inComponent[declared.Owner] {
					diags = append(diags, diag.Newf(ir.SeverityError, diag.InternalInvariant, merger.Doc.At(part.at),
						"internal: %s, outside a cycle of compositions, brings %q as %s declares it, a model of the cycle", part.target,
						wire, declared.Owner))
					continue
				}
				byWire[wire] = append(byWire[wire], broughtCandidate{decl: declared, part: i, parts: parts})
			}
		}
	}
	out, inherited := map[string][]declaration{}, RedeclaredWireNameTable{}
	for _, wire := range slices.Sorted(maps.Keys(byWire)) {
		candidates := make([]candidate, len(byWire[wire]))
		for i, broughtValue := range byWire[wire] {
			candidates[i] = broughtValue.candidate
			candidates[i].listed = i
		}
		left := leftOf(merger.Walk, candidates)
		for _, leftValue := range left {
			from := byWire[wire][leftValue.listed]
			out[wire] = append(out[wire], broughtDeclaration(leftValue.decl, &from.parts[from.part]))
		}
		if len(left) == 1 {
			inherited[wire] = left[0].decl
		}
	}
	return out, inherited, diags
}

// componentOwn returns, by wire name, every declaration the component's
// members make themselves, the first of each member's read off its model, each
// naming the member as its owner (foldedSoFar).
func componentOwn(members []*ModelPropertyDeclarations) map[string][]declaration {
	out := map[string][]declaration{}
	for _, member := range members {
		for _, fieldValue := range member.byWire {
			decls := slices.Clone(fieldValue.decls)
			decls[0].property = member.m.Properties[fieldValue.pos]
			for i := range decls {
				decls[i].owner = member.m.ID
			}
			wire := decls[0].property.WireName
			out[wire] = append(out[wire], decls...)
		}
	}
	return out
}

// settleAcross folds decls, every declaration of one wire name the component
// holds, where at least two are, every member taking the result at an identity
// of its own (take), each report listing every member's field as decided.
// Declarations that fit one fold's bound (maxFoldDeclarations) fold in one
// flat fold, as a model's own do, so the cycle keeps and reports what that
// fold keeps and reports; more fold as a chain of pairwise folds in the order
// they are written (foldChain).
func settleAcross(members []*ModelPropertyDeclarations, merger Merger, decls []declaration) []ir.Diagnostic {
	if len(decls) < 2 {
		return nil
	}
	written := inWrittenOrder(&merger, decls)
	wire := written[0].property.WireName
	field := composedMember(merger.IDs, members[0].m, wire)
	var merged ir.Property
	var diags []ir.Diagnostic
	valueSites := map[string]ir.Provenance{}
	if len(written) <= maxFoldDeclarations {
		merger.valueSites = valueSites
		merged, diags = merger.foldAt(written, field, assembledFrom(written))
		merger.discardDropped(written, merged)
	} else {
		merged, valueSites, diags = foldChain(merger, written, field)
	}
	assembled, typeSites := assembledFrom(written), merger.typeSites(merged, written)
	for _, member := range members {
		id := member.take(merger, merged, assembled)
		member.typeAt[wire], member.valueAt[wire] = typeSites, valueSites
		diags = deciding(diags, id, member.m.Provenance)
	}
	return diags
}

// foldChain folds written, more declarations than one fold judges, as a chain
// of pairwise folds in the order they are written, each folding what the ones
// before it gave (foldedSoFar), and returns the last fold's result, where it
// took each field from one declaration, and what the chain reports. What a
// step mints is a working value (stagedMints), so each step mints at the keys
// the last does, and the registry holds the last fold's nodes alone. Each loss
// is said against the last fold (chainReports.sayAgainst).
func foldChain(merger Merger, written []declaration, field jsontext.Pointer) (ir.Property, map[string]ir.Provenance, []ir.Diagnostic) {
	step := merger
	step.staged = &stagedMints{FieldDeclarationContext: merger.Walk, nodes: map[ir.TypeID]stagedMint{},
		registered: merger.registryLookup(), heldAsPart: map[ir.TypeID]bool{}, registeredAt: map[ir.TypeID]bool{},
		parts: map[ir.TypeID][]composedPart{}}
	step.Walk = step.staged
	chain := chainFold{step: step, written: written, field: field, folded: written[0], reports: newChainReports(len(written))}
	for next := 1; next < len(written); next++ {
		chain.fold(next)
	}
	merged, diags := chain.merged, chain.diags
	diags = append(diags, chain.reports.sayAgainst(step, chain.folded, written, chain.winner, chain.field)...)
	for _, own := range chain.lostOwn {
		diags = append(diags, merger.keepLosingDeclaration(&merged, own.property.Provenance, own.source)...)
	}
	return merged, chain.valueSites, append(diags, step.staged.commit(merger, merged)...)
}

// chainFold is the chain of pairwise folds settleAcross settles one wire name
// by: what it has folded so far, and what its steps keep and report.
type chainFold struct {
	step    Merger
	written []declaration
	field   jsontext.Pointer
	// merged is what the last step folded to, valueSites where it took each
	// field from one declaration, and folded merged as the next step reads it
	// (foldedSoFar).
	merged     ir.Property
	valueSites map[string]ir.Provenance
	folded     declaration
	// winner is the index into written of the declaration whose type the
	// chain kept: each step's winner where it is the declaration the step
	// folded in, and the one before it otherwise.
	winner int
	// lostOwn holds the own declarations of the members the chain carried and
	// then lost (carriedAfter), diags what keeping each step's losses said,
	// and reports what the steps noted.
	lostOwn []declaration
	diags   []ir.Diagnostic
	reports chainReports
}

// fold folds what the chain has folded so far with written[next], keeping
// what the step loses of a declaration the model declares, and records what
// it notes (chainReports.record).
func (chain *chainFold) fold(next int) {
	pair := []declaration{chain.folded, chain.written[next]}
	chain.valueSites = map[string]ir.Provenance{}
	chain.step.valueSites = chain.valueSites
	stepFolding, _ := chain.step.folded(pair, chain.field, assembledFrom(pair))
	for i := range pair {
		chain.diags = append(chain.diags, stepFolding.keepLost(i)...)
	}
	chain.merged = stepFolding.merged
	if stepFolding.winner == 1 {
		chain.winner = next
	}
	chain.reports.record(stepFolding, next)
	chain.step.discardDropped(pair, chain.merged)
	chain.folded = foldedSoFar(chain.step, chain.merged, pair, chain.valueSites)
	chain.folded.carries, chain.lostOwn = carriedAfter(pair, stepFolding.lost, chain.lostOwn)
}

// carriedAfter returns the own declarations of the component's members the
// fold of pair carries, the first what the chain folded so far, and lostOwn
// with those it carried no more: a declaration pair's fold lost something of
// is kept verbatim, by that fold where the model declares it and after the
// chain where the first stood for it, as a flat fold keeps each it loses.
func carriedAfter(pair []declaration, lost []bool, lostOwn []declaration) (carries, lostAfter []declaration) {
	for i, declarationValue := range pair {
		standsFor := declarationValue.carries
		if declarationValue.via == nil {
			standsFor = []declaration{declarationValue}
		}
		switch {
		case !lost[i]:
			carries = append(carries, standsFor...)
		case declarationValue.via != nil:
			lostOwn = append(lostOwn, standsFor...)
		}
	}
	return carries, lostOwn
}

// inWrittenOrder returns decls in the order their places are written
// (compareSourceOrder), one written before another first.
func inWrittenOrder(merger *Merger, decls []declaration) []declaration {
	places, order := make([]ir.Provenance, len(decls)), make([]int, len(decls))
	for i := range decls {
		places[i], order[i] = fieldPlace(merger, decls[i], jointField), i
	}
	slices.SortStableFunc(order, func(a, b int) int { return compareSourceOrder(places[a], places[b]) })
	out := make([]declaration, len(decls))
	for i, at := range order {
		out[i] = decls[at]
	}
	return out
}

// foldedSoFar is merged, what a pair of a chain folded to, as the next pair
// reads it: a declaration the model declaring the pair's first brings, as a
// part settled below a hierarchy's level is, its type and values written where
// the pair's fold says.
func foldedSoFar(merger Merger, merged ir.Property, pair []declaration, valueSites map[string]ir.Provenance) declaration {
	owner := pair[0].owner
	held := merged
	declared := Declared{Owner: owner, Property: &held, TypeAt: merger.typeSites(merged, pair), ValueAt: valueSites}
	return broughtDeclaration(declared, &composedEntry{target: owner, at: held.Provenance.Pointer})
}

// take places merged, the member a component's fold settled, on the model at
// the identity its own declarations give it (settleAcross), and returns that
// identity.
func (idx *ModelPropertyDeclarations) take(merger Merger, merged ir.Property, assembled []jsontext.Pointer) ir.PropertyID {
	wire := merged.WireName
	pos := -1
	var own []declaration
	if fieldValue, declares := idx.byWire[wire]; declares {
		pos, own = fieldValue.pos, fieldValue.decls
	}
	inferred := merged.Provenance.Inferred
	var elected ir.Property
	if len(own) > 0 {
		judged, _ := judgedFirst(&merger, own)
		elected = identityDeclaration(judged).property
	}
	if len(own) > 0 && idx.heldAlone(merger, elected) {
		merged.ID, merged.Provenance = elected.ID, elected.Provenance
	} else {
		field := composedMember(merger.IDs, idx.m, wire)
		merged.ID, merged.Provenance = merger.IDs.ComposedProperty(field), merger.Doc.At(field, assembled...)
	}
	merged.Provenance.Inferred = inferred
	if i := slices.Index(idx.m.Requires, wire); i >= 0 {
		idx.m.Requires = slices.Delete(idx.m.Requires, i, i+1)
		merged.Required = true
	}
	idx.place(pos, merged)
	return merged.ID
}

// componentTables returns each member's table once the component settled: every
// shared name a member declares, at its own, and every other the component
// holds one declaration of, the one a member declares or a part brings.
func componentTables(members []*ModelPropertyDeclarations, own map[string][]declaration, inherited RedeclaredWireNameTable,
	shared map[string]bool,
) map[ir.TypeID]RedeclaredWireNameTable {
	single := maps.Clone(inherited)
	for _, member := range members {
		for wire, decls := range own {
			if fieldValue, declares := member.byWire[wire]; declares && len(decls) == 1 && shared[wire] {
				single[wire] = DeclaredAt(ir.PropertyDecl{Owner: member.m.ID, Property: &member.m.Properties[fieldValue.pos]})
			}
		}
	}
	out := make(map[ir.TypeID]RedeclaredWireNameTable, len(members))
	for _, member := range members {
		out[member.m.ID] = member.members(shared, single)
	}
	return out
}

// stagedMints is the walk the steps of a cycle's fold mint through: the walk
// the cycle settles under, but that a node a step mints is placed as Mint
// places it (FieldDeclarationContext.Stage) and held here, keyed by the ID it
// would be registered under, a later step's replacing an earlier one's. No
// registry holds them until the last step commits those its member reaches.
type stagedMints struct {
	FieldDeclarationContext
	nodes map[ir.TypeID]stagedMint
	// registered is the lookup of the registry the cycle settles in.
	registered func(ir.TypeID) (ir.TypeDef, bool)
	// heldAsPart marks each ID whose node a step replaced by one holding it
	// as a part: no ID is left to register the one replaced at. registeredAt
	// marks each ID a step staged that the registry holds, which a chain the
	// run's readings answer could pass through (registry.chainsFrom).
	heldAsPart, registeredAt map[ir.TypeID]bool
	// parts holds, for each model a step composed, the parts it composes,
	// which a later step composing it takes in its place (composedParts).
	parts map[ir.TypeID][]composedPart
}

// stagedMint is one node a step minted and what Mint takes to register it.
type stagedMint struct {
	node               ir.TypeDef
	pointer            jsontext.Pointer
	brought, assembled []jsontext.Pointer
}

// Mint places node as the walk's Mint would and holds it, registering
// nothing (FieldDeclarationContext.Mint), and forgets the parts a model held
// at its ID before composed (holdParts).
func (staged *stagedMints) Mint(pointer jsontext.Pointer, node ir.TypeDef, brought, assembled []jsontext.Pointer) ir.TypeID {
	id := staged.Stage(pointer, node, assembled)
	if _, replaces := staged.nodes[id]; replaces && slices.Contains(slices.Collect(ir.TypeEdges(node)), id) {
		staged.heldAsPart[id] = true
	}
	if _, registered := staged.registered(id); registered {
		staged.registeredAt[id] = true
	}
	staged.nodes[id] = stagedMint{node: node, pointer: pointer, brought: brought, assembled: assembled}
	delete(staged.parts, id)
	return id
}

// holdParts records parts as what the model a step composed at id composes,
// for a later step composing it to take in its place. A fold no cycle stages
// holds none.
func (staged *stagedMints) holdParts(id ir.TypeID, parts []composedPart) {
	if staged != nil {
		staged.parts[id] = parts
	}
}

// partsOf returns the parts of the model a step composed at id, and false
// where id is no model a step staged, or no cycle stages the fold.
func (staged *stagedMints) partsOf(id ir.TypeID) ([]composedPart, bool) {
	if staged == nil {
		return nil, false
	}
	parts, held := staged.parts[id]
	return parts, held
}

// holds reports whether a step staged a node at id; a nil staged holds none.
func (staged *stagedMints) holds(id ir.TypeID) bool {
	if staged == nil {
		return false
	}
	_, held := staged.nodes[id]
	return held
}

// lookup returns the node a step reads at id: the one staged there, else the
// registry's.
func (staged *stagedMints) lookup(id ir.TypeID) (ir.TypeDef, bool) {
	if held, ok := staged.nodes[id]; ok {
		return held.node, true
	}
	return staged.registered(id)
}

// IsComposedOf reports whether id is composed of target
// (FieldDeclarationContext.IsComposedOf): a node staged reads its own edges,
// each staged one in turn under a seen-set, and the walk answers the rest, as
// it answers for a node a fold minted.
func (staged *stagedMints) IsComposedOf(id, target ir.TypeID) bool {
	if _, held := staged.nodes[id]; !held {
		return staged.FieldDeclarationContext.IsComposedOf(id, target)
	}
	seen := map[ir.TypeID]bool{id: true}
	for queue := []ir.TypeID{id}; len(queue) > 0; queue = queue[1:] {
		for _, part := range ir.ComposedOf(staged.nodes[queue[0]].node) {
			_, held := staged.nodes[part]
			switch {
			case part == target:
				return true
			case held:
				if !seen[part] {
					seen[part] = true
					queue = append(queue, part)
				}
			case staged.FieldDeclarationContext.IsComposedOf(part, target):
				return true
			}
		}
	}
	return false
}

// commit mints through merger's walk each staged node merged, the member the
// last step folded to, reaches, in the order of their IDs, and reports an
// internal error where the walk registers one under another ID than it
// staged it at, or where one holds as a part the node it replaced, which is
// lost. A node no step after it kept is never registered.
func (staged *stagedMints) commit(merger Merger, merged ir.Property) []ir.Diagnostic {
	reached := map[ir.TypeID]bool{}
	queue := slices.Collect(ir.TypeEdges(&ir.Model{Properties: []ir.Property{merged}}))
	for ; len(queue) > 0; queue = queue[1:] {
		held, ok := staged.nodes[queue[0]]
		if !ok || reached[queue[0]] {
			continue
		}
		reached[queue[0]] = true
		queue = slices.AppendSeq(queue, ir.TypeEdges(held.node))
	}
	var diags []ir.Diagnostic
	for _, id := range slices.Sorted(maps.Keys(reached)) {
		held := staged.nodes[id]
		at := merger.Doc.At(held.pointer, held.assembled...)
		if staged.heldAsPart[id] {
			diags = append(diags, diag.Newf(ir.SeverityError, diag.InternalInvariant, at,
				"internal: a step of a cycle's fold holds as a part the node an earlier step staged at %s, "+
					"which no other ID can register", id))
		}
		if staged.registeredAt[id] {
			diags = append(diags, diag.Newf(ir.SeverityError, diag.InternalInvariant, at,
				"internal: a step of a cycle's fold staged a node at %s, which the registry holds, so a chain "+
					"the run's readings answer may read another node there", id))
		}
		if minted := merger.Walk.Mint(held.pointer, held.node, held.brought, held.assembled); minted != id {
			diags = append(diags, diag.Newf(ir.SeverityError, diag.InternalInvariant, at,
				"internal: a cycle's fold staged a node at %s, which the walk registered at %s", id, minted))
		}
	}
	return diags
}
