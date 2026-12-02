// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"context"
	"maps"
	"slices"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

// members is the run's record of the models with members to settle, each with
// the fields that built it, and which of them settleMembers has read. The
// walks and the folds fill it; settleMembers alone reads it.
type members struct {
	byID    map[ir.TypeID]modelFields
	settled map[ir.TypeID]bool
	// tables holds the Table of each model settled, and of each model a part
	// names that the walks did not note, which composes nothing.
	tables map[ir.TypeID]merge.RedeclaredWireNameTable
	// shared is the wire names more than one model declares (sharedNames).
	shared map[string]bool
	// reads is what remains of the declarations settleMembers reads
	// (maxMemberReads), and cut the first model it read none for.
	reads budget.Budget
	cut   ir.TypeID
	// queued says settleMembers is queued, once a run.
	queued bool
	// reg is the registry the settlement reads, aliases the index of its alias
	// chains the settlement is handed, and aliasChainMemos merge's memos of
	// answers along them, built at the first model settled, whose fields are
	// their walk.
	reg             ir.TypeRegistry
	aliases         *ir.AliasChainIndex
	aliasChainMemos *merge.AliasChainAnswerMemos
	// valueAdmission is the folds' value admission reader over reg and
	// aliases (runValueAdmissionReader), built with aliasChainMemos.
	valueAdmission *ir.ValueAdmissionReader
	// reach answers what the round's composition reaches, from an index over
	// the registry as the round reads it, and minted holds the nodes the
	// round's folds minted, which it answers from their edges (isComposedOf).
	reach  *irfacts.DocumentFacts
	minted map[ir.TypeID]bool
}

// membersOf returns the run's record of models with members to settle.
func membersOf(loweringContext lowering.Ctx) *members {
	return lowering.Settled(loweringContext, func() *members {
		return &members{byID: map[ir.TypeID]modelFields{}, settled: map[ir.TypeID]bool{},
			tables: map[ir.TypeID]merge.RedeclaredWireNameTable{}, reads: budget.New(budget.AtMost(maxMemberReads))}
	})
}

// note records the model modelFieldsValue builds as one with members to settle,
// and queues the settlement at the first model noted (settleMembers). The first
// fields to note a model place what is minted and reported for it.
func (rec *members) note(modelFieldsValue modelFields) {
	if !rec.queued {
		modelFieldsValue.types.QueueSettlementBeforeDeferredOnes(settleMembers{loweringContext: modelFieldsValue.loweringContext})
		rec.queued = true
	}
	if _, ok := rec.byID[modelFieldsValue.model.ID]; !ok {
		rec.byID[modelFieldsValue.model.ID] = modelFieldsValue
	}
}

// forget drops the record of model, which a dry run built and registered
// nowhere (hoistHolding), so the fields of a node built at its ID later are
// the ones noted. A record of another model at that ID stays.
func (rec *members) forget(model *ir.Model) {
	if noted, ok := rec.byID[model.ID]; ok && noted.model == model {
		delete(rec.byID, model.ID)
	}
}

// settleMembers is the settlement folding, on each model the walk notes, each
// member more than one declaration decides, its own or those its entries bring
// (merge.ModelPropertyDeclarations.Settle;
// docs/compilers/openapi.md#allof-redeclared-property). It is a completion
// (compile.Types.QueueSettlementBeforeDeferredOnes), so it reads every node the
// walks built and every other settlement reads what it writes.
type settleMembers struct {
	loweringContext lowering.Ctx
}

// maxMemberRounds bounds the rounds Settle reads the record in. A round
// settles every model noted before it; a model a fold composes is noted during
// one and read in the next, so each round reads a fold nested one level deeper.
const maxMemberRounds = 8

// maxMemberReads bounds the declarations the settlement reads of what the
// models a model composes say (merge.RedeclaredWireNameTable), summed over the
// run (styleguide bounded-everything rule). A table holds only the names more
// than one model declares, so a hierarchy costs its depth again at each level
// only where every level adds such a name, or composes a model redeclaring one
// it holds, whose declaration may stand within the hierarchy
// (merge.Merger.Reads). A read of a model not settled yet, as a cycle's are,
// counts the composition its flattening walks too (chargeComposition). Past the
// bound each model left settles its own declarations alone.
const maxMemberReads = 1 << 24

// Settle settles each noted model. What every model composing a member's
// declarations reports alike is said once after pruning (merge.ReportOnce).
func (k settleMembers) Settle(ctx context.Context, reg ir.TypeRegistry, aliases *ir.AliasChainIndex) []ir.Diagnostic {
	return k.inRounds(ctx, reg, aliases)
}

// inRounds settles each noted model in rounds, each round in settleOrder, so
// every model settles after each noted model it composes, however deep a
// hierarchy nests, and the order models are declared in decides nothing. A
// cyclic component of the round's composition settles as one unit once each of
// its members is reached (settleRound). It asks ctx before each model, as one
// fold may judge 64 declarations pair by pair, and returns once it is done:
// the run then assembles no document.
func (k settleMembers) inRounds(ctx context.Context, reg ir.TypeRegistry, aliases *ir.AliasChainIndex) []ir.Diagnostic {
	rec := membersOf(k.loweringContext)
	rec.shared, rec.reg, rec.aliases = sharedNames(reg), reg, aliases
	sources := k.loweringContext.Sources()
	var diags []ir.Diagnostic
	for range maxMemberRounds {
		pending := rec.pending()
		if len(pending) == 0 {
			return append(diags, rec.budgetCut()...)
		}
		rec.reach, rec.minted = irfacts.New(&ir.Document{Types: reg}), map[ir.TypeID]bool{}
		roundDiags, done := rec.settleRound(ctx, reg, pending, sources)
		diags = append(diags, roundDiags...)
		if !done {
			return diags
		}
	}
	if pending := rec.pending(); len(pending) > 0 {
		first := rec.byID[pending[0]]
		diags = append(diags, first.loweringContext.DiagAt(ir.SeverityError, diag.BudgetExceeded, first.pointer,
			"models composing what a fold composes nest past the %d rounds their members are settled in; %d models "+
				"are left as their declarations stand", maxMemberRounds, len(pending)))
	}
	return append(diags, rec.budgetCut()...)
}

// budgetCut reports, at the first model the settlement read nothing for, that
// the reads ran out (maxMemberReads), or nothing where they did not.
func (rec *members) budgetCut() []ir.Diagnostic {
	if rec.cut == "" {
		return nil
	}
	modelFields := rec.byID[rec.cut]
	return []ir.Diagnostic{modelFields.loweringContext.DiagAt(ir.SeverityError, diag.BudgetExceeded, modelFields.pointer,
		"the settlement read past %d declarations and composition entries at this model; it and each model "+
			"settled after it fold only their own declarations, not those their entries bring", maxMemberReads)}
}

// pending returns the noted models not yet read, by ID.
func (rec *members) pending() []ir.TypeID {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(rec.byID)), func(id ir.TypeID) bool { return rec.settled[id] })
}

// settleFrame is one model on settleOrder's path, and the parts it has yet to
// visit.
type settleFrame struct {
	id    ir.TypeID
	parts []ir.TypeID
}

// settleOrder returns pending, the noted models a round reads, each after every
// pending model it composes: a depth-first walk from each in turn, by ID, that
// lists a model once its parts are listed, run on an explicit stack, as a
// hierarchy may nest as deep as a document is long. A part already on the path
// closes a cycle of compositions, so the model naming it reads it as it
// stands; which model of a cycle settles first follows their IDs, not the
// order the source declares them in (GitHub #1995).
func (rec *members) settleOrder(pending []ir.TypeID) []ir.TypeID {
	order := make([]ir.TypeID, 0, len(pending))
	seen := make(map[ir.TypeID]bool, len(pending))
	for _, root := range pending {
		if seen[root] {
			continue
		}
		seen[root] = true
		path := []settleFrame{{id: root, parts: rec.composed(root)}}
		for len(path) > 0 {
			top := &path[len(path)-1]
			if len(top.parts) == 0 {
				order = append(order, top.id)
				path = path[:len(path)-1]
				continue
			}
			part := top.parts[0]
			top.parts = top.parts[1:]
			if !seen[part] && !rec.settled[part] {
				seen[part] = true
				path = append(path, settleFrame{id: part, parts: rec.composed(part)})
			}
		}
	}
	return order
}

// settleRound settles pending, the round's noted models, in settleOrder: a
// model alone in its strongly connected component of the composition
// (irfacts.CompositionStronglyConnectedComponents) where settleOrder reaches
// it, and the members of a cyclic one together, once settleOrder has reached
// every one, after each model they compose outside it. It reports false where
// ctx ended the round.
func (rec *members) settleRound(ctx context.Context, reg ir.TypeRegistry, pending []ir.TypeID, sources []ir.SourceInfo) ([]ir.Diagnostic, bool) {
	components := irfacts.CompositionStronglyConnectedComponents(reg, pending)
	componentOf, unsettled := make(map[ir.TypeID]int, len(pending)), make([]int, len(components))
	for componentIndex, component := range components {
		for _, id := range component {
			componentOf[id] = componentIndex
		}
		unsettled[componentIndex] = len(component)
	}
	var diags []ir.Diagnostic
	for _, id := range rec.settleOrder(pending) {
		if ctx.Err() != nil {
			return diags, false
		}
		componentIndex := componentOf[id]
		if unsettled[componentIndex]--; len(components[componentIndex]) < 2 {
			diags = append(diags, rec.settle(reg, id, sources)...)
		} else if unsettled[componentIndex] == 0 {
			diags = append(diags, rec.settleCycle(reg, components[componentIndex], sources)...)
		}
	}
	return diags, true
}

// settle settles the model id names, reading each model it composes as it
// stands, which settleOrder puts first. A tag reading reads the members it
// settles (tagReadings), so one stored before it is a compiler bug, reported at
// the model.
func (rec *members) settle(reg ir.TypeRegistry, id ir.TypeID, sources []ir.SourceInfo) []ir.Diagnostic {
	rec.settled[id] = true
	modelFields := rec.byID[id]
	diags, table := modelFields.idx.Settle(rec.mergerFor(reg, modelFields, sources), rec.partTables(reg, modelFields.model, nil), rec.shared)
	rec.tables[id] = table
	rec.cutAt(id)
	return append(diags, rec.readBefore(modelFields)...)
}

// narrowCycleKinds settles the members of component, a cyclic component of the
// composition, as one unit (merge.SettleCompositionCycle), through a Merger
// built for its member of least ID, reading the table of each model they
// compose outside it.
func (rec *members) settleCycle(reg ir.TypeRegistry, component []ir.TypeID, sources []ir.SourceInfo) []ir.Diagnostic {
	ids := slices.Sorted(slices.Values(component))
	inComponent := map[ir.TypeID]bool{}
	declarations := make([]*merge.ModelPropertyDeclarations, len(ids))
	for i, id := range ids {
		rec.settled[id], inComponent[id] = true, true
		declarations[i] = rec.byID[id].idx
	}
	tables := map[ir.TypeID]merge.RedeclaredWireNameTable{}
	for _, id := range ids {
		maps.Copy(tables, rec.partTables(reg, rec.byID[id].model, inComponent))
	}
	least := rec.byID[ids[0]]
	diags, settled := merge.SettleCompositionCycle(declarations, rec.mergerFor(reg, least, sources), tables, rec.shared)
	maps.Copy(rec.tables, settled)
	rec.cutAt(least.model.ID)
	return append(diags, rec.readBefore(least)...)
}

// mergerFor returns the Merger the model modelFieldsValue builds settles
// through, reading the run's alias chains through the readings built at the
// first model settled.
func (rec *members) mergerFor(reg ir.TypeRegistry, modelFieldsValue modelFields, sources []ir.SourceInfo) merge.Merger {
	if rec.aliasChainMemos == nil {
		rec.aliasChainMemos = merge.NewAliasChainAnswerMemos(reg.Lookup, rec.aliases, modelFieldsValue)
	}
	trackers := runTrackersOf(modelFieldsValue.loweringContext)
	return merge.Merger{
		Reg:                   reg,
		IDs:                   modelFieldsValue.loweringContext.IDs(),
		Doc:                   modelFieldsValue.loweringContext.Place(),
		Sources:               sources,
		AliasChainAnswerMemos: rec.aliasChainMemos,
		ValueAdmissionReader:  runValueAdmissionReader(rec, reg),
		Discarded:             trackers.discarded,
		DiscardedSites:        &trackers.discardedSites,
		Walk:                  modelFieldsValue,
	}
}

// runValueAdmissionReader returns the run's value admission reader each
// fold's own is Fresh of (merge.NewFoldValueAdmissionReader), built at first
// use over reg and the run's alias index, so a chain or an enum many folds'
// values read is read once.
func runValueAdmissionReader(rec *members, reg ir.TypeRegistry) *ir.ValueAdmissionReader {
	if rec.valueAdmission == nil {
		rec.valueAdmission = merge.NewFoldValueAdmissionReader(reg.Lookup, rec.aliases)
	}
	return rec.valueAdmission
}

// readBefore reports, at the model modelFieldsValue builds, a tag reading
// stored before its members settled: a tag reading reads the members it
// settles (tagReadings), so one stored before it is a compiler bug.
func (rec *members) readBefore(modelFieldsValue modelFields) []ir.Diagnostic {
	if !readingsOf(modelFieldsValue.loweringContext).stored() {
		return nil
	}
	return []ir.Diagnostic{modelFieldsValue.loweringContext.DiagAt(ir.SeverityError, diag.InternalInvariant, modelFieldsValue.pointer,
		"internal: the model's members settle after a discriminator-inference reading is stored, which may "+
			"have read them unsettled")}
}

// isComposedOf reports whether id is composed of target, from the round's
// reach index (irfacts.DocumentFacts.CompositionReaches), a node a fold of the
// round minted answered from its ir.ComposedOf edges, each minted one in turn,
// once each, and every other asked of the index.
func (rec *members) isComposedOf(id, target ir.TypeID) bool {
	if !rec.minted[id] {
		return rec.reach.CompositionReaches(id, target)
	}
	seen := map[ir.TypeID]bool{id: true}
	for queue := []ir.TypeID{id}; len(queue) > 0; queue = queue[1:] {
		for _, part := range ir.ComposedOf(rec.reg[queue[0]]) {
			switch {
			case part == target:
				return true
			case rec.minted[part]:
				if !seen[part] {
					seen[part] = true
					queue = append(queue, part)
				}
			case rec.reach.CompositionReaches(part, target):
				return true
			}
		}
	}
	return false
}

// mint records id, a node a fold of the round minted (modelFields.Mint), which
// the round's reach index may not hold.
func (rec *members) mint(id ir.TypeID) {
	if rec.minted != nil {
		rec.minted[id] = true
	}
}

// composed returns the noted models id's composition reaches through alias
// scalars, by ID.
func (rec *members) composed(id ir.TypeID) []ir.TypeID {
	var out []ir.TypeID
	for _, part := range ir.ComposedOf(rec.byID[id].model) {
		if _, noted := rec.byID[part]; !noted {
			part, _ = rec.aliases.End(part)
		}
		if _, noted := rec.byID[part]; noted {
			out = append(out, part)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// partTables returns the Table of each type model composes (ir.ComposedOf),
// read for model (tableOf), but those naming a model of within, which settles
// beside it.
func (rec *members) partTables(reg ir.TypeRegistry, model *ir.Model, within map[ir.TypeID]bool) map[ir.TypeID]merge.RedeclaredWireNameTable {
	out := map[ir.TypeID]merge.RedeclaredWireNameTable{}
	for _, target := range ir.ComposedOf(model) {
		if id, isModel := rec.modelOf(reg, target); isModel && within[id] {
			continue
		}
		out[target] = rec.tableOf(reg, target, model.ID)
	}
	return out
}

// tableOf returns the table of the model target names through alias scalars,
// charged to the run's reads: the one its settlement left, or, for a model not
// settled yet, which a cycle reaches or the walks did not note, what its
// flattening takes as it stands but from's (asRegistered). A model the walks
// did not note composes nothing, so its table is kept. It returns none once the
// reads run out, and none for a type naming no model.
func (rec *members) tableOf(reg ir.TypeRegistry, target, from ir.TypeID) merge.RedeclaredWireNameTable {
	id, isModel := rec.modelOf(reg, target)
	if !isModel || rec.reads.Exhausted() {
		rec.cutAt(from)
		return nil
	}
	table, kept := rec.tables[id]
	if !kept {
		table = rec.asRegistered(reg, id, from)
		if _, noted := rec.byID[id]; !noted {
			rec.tables[id] = table
		}
	}
	if !rec.reads.Spend(len(table)) {
		rec.cutAt(from)
		return nil
	}
	return table
}

// cutAt records from as the first model the settlement read nothing for, where
// the reads have run out and none is recorded yet.
func (rec *members) cutAt(from ir.TypeID) {
	if rec.cut == "" && rec.reads.Exhausted() {
		rec.cut = from
	}
}

// modelOf returns the model target names through alias scalars, read through
// the run's index however long the chain, and false where it names none.
func (rec *members) modelOf(reg ir.TypeRegistry, target ir.TypeID) (ir.TypeID, bool) {
	end, _ := rec.aliases.End(target)
	_, isModel := reg[end].(*ir.Model)
	return end, isModel
}

// asRegistered returns the table of the model id as reg holds it: for each name
// more than one model declares, the declaration its flattening takes but
// from's (merge.TakenOutside), charging what the flattening walks and reads.
// It returns none once the reads run out.
func (rec *members) asRegistered(reg ir.TypeRegistry, id, from ir.TypeID) merge.RedeclaredWireNameTable {
	if !rec.chargeComposition(reg, id) {
		return nil
	}
	table := merge.RedeclaredWireNameTable{}
	for _, member := range ir.FlattenedProperties(reg, id).Properties {
		rec.reads.Spend(1 + len(member.Overridden))
		if propertyDecl, ok := merge.TakenOutside(member, from); ok && rec.shared[member.Property.WireName] {
			table[member.Property.WireName] = rec.declared(propertyDecl)
		}
	}
	return table
}

// declared is propertyDecl, a declaration a flattening takes, with where its
// type may be written: where the model declaring it says, once settled, or at
// propertyDecl itself.
func (rec *members) declared(propertyDecl ir.PropertyDecl) merge.Declared {
	if settled, ok := rec.tables[propertyDecl.Owner][propertyDecl.Property.WireName]; ok && settled.Property.ID == propertyDecl.Property.ID {
		return settled
	}
	return merge.DeclaredAt(propertyDecl)
}

// chargeComposition spends, of the run's reads, what a flattening of id walks
// besides the declarations it reads: each type its composition reaches
// through Base, Mixins and alias scalars, and each entry naming one. A model
// on a cycle is flattened at each read until it settles, and its composition
// may hold every other model of the cycle. It reports false once the reads
// run out.
func (rec *members) chargeComposition(reg ir.TypeRegistry, id ir.TypeID) bool {
	seen := map[ir.TypeID]bool{id: true}
	for queue := []ir.TypeID{id}; len(queue) > 0; {
		parts := ir.ComposedOf(reg[queue[len(queue)-1]])
		queue = queue[:len(queue)-1]
		if !rec.reads.Spend(1 + len(parts)) {
			return false
		}
		for _, part := range parts {
			if !seen[part] {
				seen[part] = true
				queue = append(queue, part)
			}
		}
	}
	return true
}

// sharedNames returns the wire names more than one model in reg declares, each
// model counted once: a name one model alone declares decides no member twice.
func sharedNames(reg ir.TypeRegistry) map[string]bool {
	first, shared := map[string]ir.TypeID{}, map[string]bool{}
	for id, typeDef := range reg {
		model, isModel := typeDef.(*ir.Model)
		if !isModel {
			continue
		}
		for _, property := range model.Properties {
			switch owner, seen := first[property.WireName]; {
			case !seen:
				first[property.WireName] = id
			case owner != id:
				shared[property.WireName] = true
			}
		}
	}
	return shared
}
