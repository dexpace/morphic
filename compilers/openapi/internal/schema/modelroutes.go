// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"slices"
	"strconv"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

// KeptMappingKey is the Unmodeled key a model keeps the entries of its
// discriminator's mapping under that route to neither it nor a subtype of it,
// as one object shaped as the source's mapping.
const KeptMappingKey = "openapi:discriminator/mapping"

// modelDiscriminators is the run's store of the discriminators models hold,
// which one deferred settlement judges. That is sound while every member is
// folded before a tag is read and no deferred settlement rewrites a supertype
// edge.
type modelDiscriminators struct {
	stored map[ir.TypeID]*storedDiscriminator
	// admission is the settlement's value checker, built lazily at
	// the first constrained tag refusal check and reset if a model swaps to a
	// Map.
	admission *ir.ValueChecker
	// refusals caches whether constrained declarations of (id, property) refuse
	// name across routeTable and subtypeTagReading settlements.
	refusals map[refusalKey]bool
	// ownPropertiesByModel caches each model's own properties indexed by effective wire name.
	ownPropertiesByModel map[ir.TypeID]map[string][]*ir.Property
	// constrainedProperties caches canonical tagConstraints DAG nodes for
	// (id, property) along each model's Base/Implements/Mixins composition.
	constrainedProperties map[propertyTagKey]*tagConstraints
	tagWalks              componentWalkPool[ir.TypeID]
	tagQueue              []*tagConstraints
	tagVisitStamp         uint64
	deferred              bool
}

// propertyTagKey keys cached constrained tag-property declarations for (id, property).
type propertyTagKey struct {
	id       ir.TypeID
	property string
}

// tagConstraints is one canonical DAG node summarizing constrained string-tag
// declarations for a strongly connected component of models and one wire
// property: plain string/any length bounds collapse into bounds across the
// reachable graph, while ownPatterns, ownExtras, and dynamic parents stay
// sorted canonically so building each node is O(1) in hierarchy depth.
type tagConstraints struct {
	bounds      *ir.Constraints
	ownPatterns []string
	ownExtras   []*ir.Property
	parents     []*tagConstraints
	id          ir.TypeID
	visitStamp  uint64
}

// hasDynamic reports whether c reaches a pattern or an extra property, its own
// or a parent's.
func (c *tagConstraints) hasDynamic() bool {
	return len(c.ownPatterns) > 0 || len(c.ownExtras) > 0 || len(c.parents) > 0
}

// isEmpty reports whether c holds no collapsed bounds and reaches no dynamic
// patterns or extra properties.
func (c *tagConstraints) isEmpty() bool {
	return c.bounds == nil && !c.hasDynamic()
}

// refusalKey keys one memoized discriminator tag-name refusal check.
type refusalKey struct {
	id       ir.TypeID
	property string
	name     string
}

// ownProperties returns the own properties of model matching wire name,
// indexing model.Properties once per settlement.
func (s *modelDiscriminators) ownProperties(id ir.TypeID, model *ir.Model, name string) []*ir.Property {
	index, indexed := s.ownPropertiesByModel[id]
	if !indexed {
		index = make(map[string][]*ir.Property, len(model.Properties))
		for i := range model.Properties {
			wire := model.Properties[i].EffectiveWireName()
			index[wire] = append(index[wire], &model.Properties[i])
		}
		s.ownPropertiesByModel[id] = index
	}
	return index[name]
}

// storedDiscriminator is one model's discriminator as the store holds it.
type storedDiscriminator struct {
	model           *ir.Model
	schema          *schemaast.Schema // writes discriminator: the model's schema or an inline entry of its allOf
	discriminator   *schemaast.Discriminator
	loweringContext schemactx.Context
	pointer         jsontext.Pointer // where schema is written
	branches        []namedBranch    // the components that union's $ref branches name
	besideUnion     bool             // it sits beside a union kept verbatim
}

// namedBranch is a union branch naming a component by $ref: the route OpenAPI's
// implicit mapping takes to it, and where the branch is written.
type namedBranch struct {
	name string
	id   ir.TypeID
	at   jsontext.Pointer
}

// modelDiscriminatorsOf returns the run's store, which every copy of
// loweringContext shares.
func modelDiscriminatorsOf(loweringContext schemactx.Context) *modelDiscriminators {
	return schemactx.FixupStore(loweringContext, func() *modelDiscriminators {
		return &modelDiscriminators{
			stored:                map[ir.TypeID]*storedDiscriminator{},
			refusals:              map[refusalKey]bool{},
			ownPropertiesByModel:  map[ir.TypeID]map[string][]*ir.Property{},
			constrainedProperties: map[propertyTagKey]*tagConstraints{},
		}
	})
}

// holdModelDiscriminator stores the discriminator model, written at pointer,
// holds, as written says, and queues the run's one settlement of them on the
// first.
func holdModelDiscriminator(loweringContext schemactx.Context, types *compilerkit.TypeInterner, written writtenDiscriminator, pointer jsontext.Pointer, model *ir.Model) {
	if model.Discriminator == nil {
		return
	}
	store := modelDiscriminatorsOf(loweringContext)
	store.stored[model.ID] = &storedDiscriminator{loweringContext: loweringContext, model: model, schema: written.conjunctSchema,
		discriminator: written.discriminator, pointer: pointer + written.rel}
	if !store.deferred {
		store.deferred = true
		types.Defer(modelRouteSettlement{loweringContext: loweringContext, store: store})
	}
}

// forget drops what the store holds of model, a node a dry run built and
// registered nowhere.
func (s *modelDiscriminators) forget(model *ir.Model) {
	if stored, ok := s.stored[model.ID]; ok && stored.model == model {
		delete(s.stored, model.ID)
	}
}

// besideKeptUnion marks the discriminator the model id holds as written
// beside the union holder writes, kept verbatim, whose $ref branches it routes
// by name (routesByName).
func (s *modelDiscriminators) besideKeptUnion(loweringContext schemactx.Context, id ir.TypeID, schema, holder *schemaast.Schema) {
	stored, ok := s.stored[id]
	if !ok {
		return
	}
	stored.besideUnion = true
	stored.branches = namedBranches(loweringContext, schema, holder)
}

// modelRouteSettlement judges every model discriminator of the run.
type modelRouteSettlement struct {
	loweringContext schemactx.Context
	store           *modelDiscriminators
}

// Apply settles each held discriminator in model ID order against one index
// of the document's facts, swapping a model it leaves a map for its Map.
func (s modelRouteSettlement) Apply(ctx context.Context, registry ir.TypeRegistry, aliases *ir.AliasChainIndex) []ir.Diagnostic {
	*discriminatorFactsCount(s.loweringContext)++
	facts := irfacts.New(&ir.Document{Types: registry})
	var diags []ir.Diagnostic
	for _, id := range slices.Sorted(maps.Keys(s.store.stored)) {
		if ctx.Err() != nil {
			return diags
		}
		settled, asMap := s.store.stored[id].settle(ctx, facts, registry, aliases)
		diags = append(diags, settled...)
		if asMap != nil {
			registry[id] = asMap
			s.store.admission = nil
		}
	}
	return diags
}

// settle keeps verbatim each route to a type neither the model nor a subtype
// of it, or the whole discriminator where no route stays typed, and returns
// the Map the model becomes where that leaves it a map.
func (stored *storedDiscriminator) settle(ctx context.Context, facts *irfacts.Index, registry ir.TypeRegistry, aliases *ir.AliasChainIndex) ([]ir.Diagnostic, *ir.Map) {
	if mapType, isMap := registry[stored.model.ID].(*ir.Map); isMap && mapType != nil {
		return nil, nil
	}
	if registry[stored.model.ID] != ir.TypeDef(stored.model) || stored.model.Discriminator == nil {
		return []ir.Diagnostic{stored.loweringContext.DiagAt(ir.SeverityError, diag.InternalInvariant, stored.pointer,
			"internal: %q is not the model holding the discriminator its lowering stored, so its routes are not settled", stored.model.ID)}, nil
	}
	table := newRouteTable(stored, facts, registry, aliases)
	table.judge()
	if table.keepsRoute() && table.empty() {
		return stored.keepWhole()
	}
	if !table.route(ctx) {
		return nil, nil
	}
	return table.keep(), nil
}

// keepWhole moves the model's discriminator, none of whose routes stays
// typed, to its Unmodeled, and returns the model's Map where that leaves it a
// map.
func (stored *storedDiscriminator) keepWhole() ([]ir.Diagnostic, *ir.Map) {
	model := stored.model
	kept, diags := keepSchemaKeyword(stored.loweringContext, &model.Unmodeled, stored.schema, "discriminator", ir.ReasonDegradedLowering, stored.pointer)
	if !kept {
		return diags, nil
	}
	model.Discriminator = nil
	diags = append(diags, stored.loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, jsonpointer.Append(stored.pointer, "discriminator"),
		"every route the discriminator gives names a type that is not a subtype of the model holding it, so "+
			"none stays typed; the discriminator is kept verbatim under Unmodeled"))
	if mapType, isMap := ir.AsMap(model); isMap {
		return diags, mapType
	}
	return diags, nil
}

// routeTable is one model discriminator's routes as its settlement builds
// them.
type routeTable struct {
	stored    *storedDiscriminator
	facts     *irfacts.Index
	registry  ir.TypeRegistry
	aliases   *ir.AliasChainIndex // the index of registry's alias chains
	disc      *ir.Discriminator
	spelled   map[string]bool      // every key the source's mapping writes
	kept      map[string]string    // each entry kept verbatim, by key
	keptIDs   map[string]ir.TypeID // the type each kept entry named
	byEntry   map[ir.TypeID]bool
	byName    map[ir.TypeID]string // each type routed by its component name
	property  string               // the tag's wire name
	keptDef   string               // the defaultMapping kept verbatim, "" for none
	keptDefID ir.TypeID            // the type it named
	branchOut []namedBranch        // the branches naming a type no route can reach
	inferred  bool                 // a string a type pins is mapped, by the inference policy
}

// newRouteTable starts the table of stored's discriminator.
func newRouteTable(stored *storedDiscriminator, facts *irfacts.Index, registry ir.TypeRegistry, aliases *ir.AliasChainIndex) *routeTable {
	table := &routeTable{stored: stored, facts: facts, registry: registry, aliases: aliases, disc: stored.model.Discriminator, property: stored.discriminator.PropertyName,
		spelled: map[string]bool{}, kept: map[string]string{}, keptIDs: map[string]ir.TypeID{}, byEntry: map[ir.TypeID]bool{}, byName: map[ir.TypeID]string{}}
	for _, entry := range stored.discriminator.Mapping {
		table.spelled[entry.Value] = true
	}
	return table
}

// routes reports whether target may be routed to: the model itself unless
// Abstract, or a subtype of it, which a mixin is not.
func (t *routeTable) routes(target ir.TypeID) bool {
	model := t.stored.model
	return (target == model.ID && !model.Abstract) || t.facts.IsSubtype(target, model.ID)
}

// empty reports whether no route of the table stays typed.
func (t *routeTable) empty() bool {
	return len(t.disc.Mapping) == 0 && len(t.disc.DecodeOnlyRoutes) == 0 && t.disc.Default == "" && len(t.byName) == 0
}

// keepsRoute reports whether the table keeps a route verbatim.
func (t *routeTable) keepsRoute() bool {
	return len(t.kept) > 0 || t.keptDef != "" || len(t.branchOut) > 0
}

// judge keeps each entry, the defaultMapping and each branch's name route that
// reaches neither the model nor a subtype of it out of the typed routes, and
// collects the types the rest route to.
func (t *routeTable) judge() {
	written := map[string]string{}
	for _, entry := range t.stored.discriminator.Mapping {
		written[entry.Value] = entry.Target
	}
	for _, key := range slices.Sorted(maps.Keys(t.disc.Mapping)) {
		target := t.disc.Mapping[key]
		if t.routes(target) {
			t.byEntry[target] = true
			continue
		}
		delete(t.disc.Mapping, key)
		t.kept[key], t.keptIDs[key] = written[key], target
	}
	if t.disc.Default != "" && !t.routes(t.disc.Default) {
		t.keptDef, t.keptDefID = t.stored.discriminator.DefaultMapping, t.disc.Default
		t.disc.Default = ""
	}
	t.nameRoutes()
}

// nameRoutes collects the types OpenAPI's implicit mapping routes by component
// name: the model's own and, beside a kept union, each branch's that routes,
// else each subtype's.
func (t *routeTable) nameRoutes() {
	model := t.stored.model
	if name, ok := entryComponentName(t.stored.loweringContext, t.registry, model.ID); ok && !model.Abstract {
		t.byName[model.ID] = name
	}
	if t.stored.besideUnion {
		for _, branch := range t.stored.branches {
			if !t.routes(branch.id) {
				t.branchOut = append(t.branchOut, branch)
				continue
			}
			t.byName[branch.id] = branch.name
		}
		return
	}
	for _, sub := range t.facts.Subtypes(model.ID) {
		if name, ok := entryComponentName(t.stored.loweringContext, t.registry, sub); ok && sub != model.ID {
			t.byName[sub] = name
		}
	}
}

// route writes each route the names and pinned tags give
// (docs/compilers/openapi.md#discriminator), returning false if ctx was
// cancelled before completion. A name an entry keys is never a route of another
// type, and no tag has two routes.
func (t *routeTable) route(ctx context.Context) bool {
	fixedTags, ok := t.fixedTagsOfRouted(ctx)
	if !ok {
		return false
	}
	named := slices.SortedFunc(maps.Keys(t.byName), cmp.Compare[ir.TypeID])
	mapPinnedRoutes(t, named, fixedTags)
	for _, id := range named {
		if ctx.Err() != nil {
			return false
		}
		t.routeName(id, fixedTags[id])
	}
	if t.inferred {
		model := t.stored.model
		model.Provenance.Inferred = ir.JoinInferred(model.Provenance.Inferred, schemactx.DiscriminatorInferenceHeuristic)
	}
	return true
}

// mapPinnedRoutes writes every unambiguous pinned tag route on table, marking
// table.inferred when a pinned tag differs from the type's own component name.
func mapPinnedRoutes(table *routeTable, named []ir.TypeID, fixedTags map[ir.TypeID][]string) {
	pinners := map[string]int{}
	for _, set := range fixedTags {
		for _, tag := range set {
			pinners[tag]++
		}
	}
	nameCount := make(map[string]int, len(table.byName))
	for _, name := range table.byName {
		nameCount[name]++
	}
	for _, id := range named {
		if table.byEntry[id] {
			continue
		}
		for _, tag := range fixedTags[id] {
			if pinners[tag] == 1 && !table.spelled[tag] && !namesAnother(nameCount, table.byName[id], tag) {
				table.mapRoute(tag, id)
				if tag != table.byName[id] {
					table.inferred = true
				}
			}
		}
	}
}

// namesAnother reports whether tag is the name of a type other than id that
// the discriminator routes by its name, a route the source gives, which a
// string a type pins does not override.
func namesAnother(nameCount map[string]int, ownName, tag string) bool {
	count := nameCount[tag]
	if ownName == tag {
		return count > 1
	}
	return count > 0
}

// routeName writes the route the name of id gives once its pinned tags are
// mapped.
func (t *routeTable) routeName(id ir.TypeID, fixedTags []string) {
	name := t.byName[id]
	if t.spelled[name] {
		return
	}
	switch {
	case t.byEntry[id]:
		t.decodeOnly(name, id)
	case len(fixedTags) > 0:
		if t.disc.Mapping[name] != id {
			t.decodeOnly(name, id)
			t.inferred = true
		}
	case t.refusesName(id, name):
		t.decodeOnly(name, id)
		t.inferred = true
	default:
		t.mapRoute(name, id)
	}
}

// mapRoute maps tag to id. No two routes meet at one tag: an entry's key is
// spelled, a pin is one type's alone and no other type's name, and a name is
// one type's.
func (t *routeTable) mapRoute(tag string, id ir.TypeID) {
	addRoute(&t.disc.Mapping, tag, id)
}

// decodeOnly routes tag, a type's own name, to id for a decoder alone.
func (t *routeTable) decodeOnly(tag string, id ir.TypeID) {
	addRoute(&t.disc.DecodeOnlyRoutes, tag, id)
}

// fixedTagsOfRouted returns the strings each routed type pins the tag to, as
// discriminator-inference reads them
// (docs/compilers/openapi.md#discriminator-inference), none where the policy
// is off, or false if ctx was cancelled before completion.
func (t *routeTable) fixedTagsOfRouted(ctx context.Context) (map[ir.TypeID][]string, bool) {
	fixedTags := map[ir.TypeID][]string{}
	if !t.stored.loweringContext.DiscriminatorInference.Enabled() {
		return fixedTags, true
	}
	for id := range t.byEntry {
		if ctx.Err() != nil {
			return nil, false
		}
		fixedTags[id] = t.fixedTagsOf(id)
	}
	for id := range t.byName {
		if ctx.Err() != nil {
			return nil, false
		}
		if _, already := fixedTags[id]; !already {
			fixedTags[id] = t.fixedTagsOf(id)
		}
	}
	return fixedTags, true
}

// fixedTagsOf returns the strings id pins the tag to, sorted, nil for none.
func (t *routeTable) fixedTagsOf(id ir.TypeID) []string {
	got := t.tagOf(id)
	if !got.fixesTags() {
		return nil
	}
	return slices.Sorted(slices.Values(got.strings))
}

// maxRouteTagJudgments bounds value-admission judgments for one discriminator
// tag refusal check so adversarial patterns cannot stall settlement.
const maxRouteTagJudgments = 1 << 18

// maxRouteTagDeclarations bounds distinct dynamic tag patterns and extra
// declarations evaluated for one discriminator tag refusal check.
const maxRouteTagDeclarations = 64

// maxRouteTagVisits bounds DAG nodes visited during one discriminator tag
// refusal check so repeated declarations across deep chains stay bounded.
const maxRouteTagVisits = 256

// refusesName reports whether id's tag member refuses name, as the
// discriminator-inference policy reads it, sharing constraint-refusal
// memoization with subtypeTagReading.
func (t *routeTable) refusesName(id ir.TypeID, name string) bool {
	if !t.stored.loweringContext.DiscriminatorInference.Enabled() {
		return false
	}
	if !t.tagOf(id).admits(name) {
		return true
	}
	return modelDiscriminatorsOf(t.stored.loweringContext).refusesTag(
		t.stored.loweringContext, t.registry, t.aliases, id, t.property, name)
}

// refusesTag reports whether any constrained declaration of id's tag member
// along id's composition refuses name, memoized per (id, property, name) across
// routeTable and subtypeTagReading settlements. It skips allocating a value
// checker when no constrained declaration exists.
func (s *modelDiscriminators) refusesTag(loweringContext schemactx.Context, registry ir.TypeRegistry, aliases *ir.AliasChainIndex,
	id ir.TypeID, property, name string,
) bool {
	key := refusalKey{id: id, property: property, name: name}
	if refused, cached := s.refusals[key]; cached {
		return refused
	}
	constraints := s.constrainedTagProperties(registry, aliases, id, property)
	if constraints.isEmpty() {
		s.refusals[key] = false
		return false
	}
	refused := s.declarationRefuses(s.valueAdmission(loweringContext, registry, aliases), constraints, name)
	s.refusals[key] = refused
	return refused
}

// declarationRefuses reports whether constraints refuse name within
// maxRouteTagDeclarations distinct dynamic declarations and
// maxRouteTagJudgments value-admission judgments.
func (s *modelDiscriminators) declarationRefuses(admission *ir.ValueChecker, constraints *tagConstraints, name string) bool {
	value := ir.Value{Kind: ir.ValueString, String: name}
	left := maxRouteTagJudgments
	if constraints.bounds != nil {
		answer, used, ok := admission.CheckConstraintsWithin(constraints.bounds, value, left)
		left -= used
		if !ok || answer == ir.MatchInvalid {
			return ok
		}
	}
	if !constraints.hasDynamic() {
		return false
	}
	return s.dynamicRefuses(admission, constraints, value, left)
}

// tagCheckState holds stack-allocated traversal state for one dynamicRefuses
// walk so evaluating up to maxRouteTagDeclarations distinct declarations
// allocates no per-call maps or slices.
type tagCheckState struct {
	admission    *ir.ValueChecker
	value        ir.Value
	left         int
	patternCount int
	extraCount   int
	patterns     [maxRouteTagDeclarations]string
	extras       [maxRouteTagDeclarations]*ir.Property
}

// dynamicRefuses walks root's canonically ordered DAG breadth-first using s's
// reusable visit stamp and queue, checking at most maxRouteTagDeclarations
// distinct patterns and extra declarations within left judgments.
func (s *modelDiscriminators) dynamicRefuses(admission *ir.ValueChecker, root *tagConstraints, value ir.Value, left int) bool {
	s.tagVisitStamp++
	stamp := s.tagVisitStamp
	s.tagQueue = append(s.tagQueue[:0], root)
	root.visitStamp = stamp
	state := tagCheckState{admission: admission, value: value, left: left}
	refused := false
	for head := 0; head < len(s.tagQueue) && head < maxRouteTagVisits; head++ {
		node := s.tagQueue[head]
		decided, rejected := state.checkPatterns(node.ownPatterns)
		if !decided {
			decided, rejected = state.checkExtras(node.ownExtras)
		}
		if decided {
			refused = rejected
			break
		}
		for _, parent := range node.parents {
			if parent.visitStamp != stamp {
				parent.visitStamp = stamp
				s.tagQueue = append(s.tagQueue, parent)
			}
		}
	}
	clear(s.tagQueue)
	s.tagQueue = s.tagQueue[:0]
	return refused
}

// checkPatterns evaluates each unseen pattern in patterns against state.value,
// returning decided=true on refusal, budget exhaustion, or declaration cap.
func (state *tagCheckState) checkPatterns(patterns []string) (decided, refused bool) {
	for _, pattern := range patterns {
		if slices.Contains(state.patterns[:state.patternCount], pattern) {
			continue
		}
		if state.patternCount+state.extraCount == maxRouteTagDeclarations {
			return true, false
		}
		state.patterns[state.patternCount] = pattern
		state.patternCount++
		answer, used, ok := state.admission.CheckConstraintsWithin(&ir.Constraints{Pattern: pattern}, state.value, state.left)
		state.left -= used
		if !ok || answer == ir.MatchInvalid {
			return true, ok
		}
	}
	return false, false
}

// checkExtras evaluates each unseen extra property declaration in extras
// against state.value, returning decided=true on refusal, budget exhaustion, or
// declaration cap.
func (state *tagCheckState) checkExtras(extras []*ir.Property) (decided, refused bool) {
	for _, extraProperty := range extras {
		if slices.ContainsFunc(state.extras[:state.extraCount], func(seen *ir.Property) bool {
			return sameTagDeclaration(seen, extraProperty)
		}) {
			continue
		}
		if state.patternCount+state.extraCount == maxRouteTagDeclarations {
			return true, false
		}
		state.extras[state.extraCount] = extraProperty
		state.extraCount++
		answer, used, ok := state.admission.Check(extraProperty.Type, extraProperty.Constraints, state.value, state.left)
		state.left -= used
		if !ok || answer == ir.MatchInvalid {
			return true, ok
		}
	}
	return false, false
}

// constrainedTagProperties returns the canonical tagConstraints DAG node for
// property along id's Base/Implements/Mixins composition, settling each
// reachable model once per run.
func (s *modelDiscriminators) constrainedTagProperties(registry ir.TypeRegistry, aliases *ir.AliasChainIndex, id ir.TypeID, property string) *tagConstraints {
	root := throughAliases(aliases, id)
	key := propertyTagKey{id: root, property: property}
	if constraints, settled := s.constrainedProperties[key]; settled {
		return constraints
	}
	walkComponentsIn(&s.tagWalks, root,
		func(current ir.TypeID) []ir.TypeID { return modelParents(registry, aliases, current) },
		func(next ir.TypeID) bool {
			_, settled := s.constrainedProperties[propertyTagKey{id: next, property: property}]
			return settled
		},
		func(component closedComponent[ir.TypeID]) {
			merged := s.mergeConstrainedTagProperties(registry, aliases, component, property)
			for _, member := range component.members {
				s.constrainedProperties[propertyTagKey{id: member, property: property}] = merged
			}
		})
	return s.constrainedProperties[key]
}

// modelParents returns current's direct Base, Implements, and Mixins model IDs
// resolved through aliases.
func modelParents(registry ir.TypeRegistry, aliases *ir.AliasChainIndex, current ir.TypeID) []ir.TypeID {
	model, _ := registry[current].(*ir.Model)
	if model == nil {
		return nil
	}
	var out []ir.TypeID
	if model.Base != nil {
		out = append(out, throughAliases(aliases, model.Base.Target))
	}
	for _, impl := range model.Implements {
		out = append(out, throughAliases(aliases, impl.Target))
	}
	for _, mixin := range model.Mixins {
		out = append(out, throughAliases(aliases, mixin.Target))
	}
	return out
}

// mergeConstrainedTagProperties builds one canonical tagConstraints DAG node
// for a settled component of models: plain string/any length bounds collapse
// via ConstraintIntersection, own patterns and extra properties sort and
// deduplicate canonically, and dynamic parents sort and deduplicate by
// canonical TypeID.
func (s *modelDiscriminators) mergeConstrainedTagProperties(registry ir.TypeRegistry, aliases *ir.AliasChainIndex, component closedComponent[ir.TypeID], property string) *tagConstraints {
	var bounds ir.ConstraintIntersection
	var ownPatterns []string
	var ownExtras []*ir.Property
	var parents []*tagConstraints
	minID := component.members[0]
	for _, member := range component.members {
		minID = min(minID, member)
		if model, _ := registry[member].(*ir.Model); model != nil {
			for _, candidate := range s.ownProperties(member, model, property) {
				bounds, ownPatterns, ownExtras = collectTagProperty(registry, aliases, candidate, bounds, ownPatterns, ownExtras)
			}
		}
		for _, parent := range component.edges[member] {
			inherited := s.constrainedProperties[propertyTagKey{id: parent, property: property}]
			if inherited == nil {
				continue
			}
			if inherited.bounds != nil {
				bounds = bounds.Intersect(ir.ConstraintIntersectionOf(inherited.bounds))
			}
			if inherited.hasDynamic() {
				parents = append(parents, dynamicParentTarget(inherited))
			}
		}
	}
	ownPatterns = canonicalPatterns(ownPatterns)
	ownExtras = canonicalExtras(ownExtras)
	parents = canonicalTagParents(parents)
	if len(parents) == 1 && coveredByParent(ownPatterns, ownExtras, parents[0]) {
		ownPatterns, ownExtras = nil, nil
	}
	return &tagConstraints{
		bounds:      bounds.ConsistentConstraints(),
		ownPatterns: ownPatterns,
		ownExtras:   ownExtras,
		parents:     parents,
		id:          minID,
	}
}

// dynamicParentTarget skips a pass-through node carrying no own dynamic
// constraints and a single dynamic parent so deep chains without new patterns
// stay O(1) hops.
func dynamicParentTarget(node *tagConstraints) *tagConstraints {
	if len(node.ownPatterns) == 0 && len(node.ownExtras) == 0 && len(node.parents) == 1 {
		return node.parents[0]
	}
	return node
}

// canonicalPatterns sorts patterns by (length, text) and deduplicates them.
func canonicalPatterns(patterns []string) []string {
	if len(patterns) < 2 {
		return patterns
	}
	slices.SortFunc(patterns, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b))
	})
	return slices.Compact(patterns)
}

// canonicalExtras sorts extra tag properties by canonical identity and
// deduplicates identical entries.
func canonicalExtras(extras []*ir.Property) []*ir.Property {
	if len(extras) < 2 {
		return extras
	}
	slices.SortFunc(extras, func(a, b *ir.Property) int {
		return cmp.Or(
			cmp.Compare(a.ID, b.ID),
			cmp.Compare(a.EffectiveWireName(), b.EffectiveWireName()),
			cmp.Compare(a.Type.Target, b.Type.Target),
		)
	})
	return slices.CompactFunc(extras, sameExtraProperty)
}

// canonicalTagParents sorts parent DAG nodes by canonical TypeID and
// deduplicates shared pointers.
func canonicalTagParents(parents []*tagConstraints) []*tagConstraints {
	if len(parents) < 2 {
		return parents
	}
	slices.SortFunc(parents, func(a, b *tagConstraints) int {
		return cmp.Compare(a.id, b.id)
	})
	return slices.Compact(parents)
}

// coveredByParent reports whether every own pattern and extra declaration is
// already directly held on parent, allowing repeated single-parent constraints
// to collapse to parent.
func coveredByParent(ownPatterns []string, ownExtras []*ir.Property, parent *tagConstraints) bool {
	if len(ownPatterns) == 0 && len(ownExtras) == 0 {
		return false
	}
	for _, pattern := range ownPatterns {
		if !slices.Contains(parent.ownPatterns, pattern) {
			return false
		}
	}
	for _, extra := range ownExtras {
		if !slices.ContainsFunc(parent.ownExtras, func(parentExtra *ir.Property) bool {
			return sameTagDeclaration(extra, parentExtra)
		}) {
			return false
		}
	}
	return true
}

// sameExtraProperty reports whether two extra properties share canonical
// identity, type, and constraints.
func sameExtraProperty(a, b *ir.Property) bool {
	return a.ID == b.ID && a.EffectiveWireName() == b.EffectiveWireName() && sameTagDeclaration(a, b)
}

// sameTagDeclaration reports whether two properties carry identical type and
// constraints for tag admission.
func sameTagDeclaration(a, b *ir.Property) bool {
	return a.Type == b.Type && merge.SameConstraints(a.Constraints, b.Constraints)
}

// collectTagProperty classifies candidate into collapsed length bounds, plain
// string/any patterns, or non-collapsible extra properties.
func collectTagProperty(registry ir.TypeRegistry, aliases *ir.AliasChainIndex, candidate *ir.Property,
	bounds ir.ConstraintIntersection, patterns []string, extra []*ir.Property,
) (ir.ConstraintIntersection, []string, []*ir.Property) {
	if !constrainedStringTagProperty(registry, aliases, candidate) {
		return bounds, patterns, extra
	}
	if candidate.Type.Target == ir.PrimitiveTypeID(ir.PrimitiveString) || candidate.Type.Target == ir.PrimitiveTypeID(ir.PrimitiveAny) {
		if candidate.Constraints.MinLength != nil || candidate.Constraints.MaxLength != nil {
			lengthOnly := &ir.Constraints{MinLength: candidate.Constraints.MinLength, MaxLength: candidate.Constraints.MaxLength}
			bounds = bounds.Intersect(ir.ConstraintIntersectionOf(lengthOnly))
		}
		if candidate.Constraints.Pattern != "" {
			patterns = append(patterns, candidate.Constraints.Pattern)
		}
		return bounds, patterns, extra
	}
	return bounds, patterns, append(extra, candidate)
}

// constrainedStringTagProperty reports whether property is a constrained string
// (or constrained any) declaration that can refuse a string discriminator tag.
// Non-string types (such as numbers) admit any wire string per
// docs/compilers/openapi.md#discriminator-inference.
func constrainedStringTagProperty(registry ir.TypeRegistry, aliases *ir.AliasChainIndex, property *ir.Property) bool {
	if unconstrainedStringOrAny(property) {
		return false
	}
	end := throughAliases(aliases, property.Type.Target)
	if end == ir.PrimitiveTypeID(ir.PrimitiveString) || end == ir.PrimitiveTypeID(ir.PrimitiveAny) {
		return true
	}
	switch node := registry[end].(type) {
	case *ir.Primitive:
		return isStringTagPrimitive(node.PrimitiveKind)
	case *ir.Enum:
		return isStringTagPrimitive(node.ValueType)
	case *ir.Literal:
		return node.Value.Kind == ir.ValueString
	case *ir.Union:
		return true
	case *ir.Scalar, *ir.Model, *ir.List, *ir.Map, *ir.Tuple, *ir.External, *ir.Any:
	default:
	}
	return false
}

// isStringTagPrimitive reports whether kind admits wire strings (string, any,
// or a formatted string primitive in valuePrimitives).
func isStringTagPrimitive(kind ir.PrimitiveKind) bool {
	return kind == ir.PrimitiveString || kind == ir.PrimitiveAny || slices.Contains(valuePrimitives, kind)
}

// unconstrainedStringOrAny reports whether property's Type is directly the
// shared string or any primitive with no Constraints, which admits every
// string.
func unconstrainedStringOrAny(property *ir.Property) bool {
	if property.Constraints != nil {
		return false
	}
	return property.Type.Target == ir.PrimitiveTypeID(ir.PrimitiveString) || property.Type.Target == ir.PrimitiveTypeID(ir.PrimitiveAny)
}

// valueAdmission returns the run's shared value checker, building it
// lazily against registry and aliases on first constrained tag check.
func (s *modelDiscriminators) valueAdmission(loweringContext schemactx.Context, registry ir.TypeRegistry, aliases *ir.AliasChainIndex) *ir.ValueChecker {
	if s.admission == nil {
		s.admission = merge.NewFoldValueChecker(registry.Lookup, aliases, patternCacheOf(loweringContext))
	}
	return s.admission
}

// tagOf returns what an instance of id holds at the tag, read once per
// (id, property) via tagSetMemo without flattening unrelated properties.
func (t *routeTable) tagOf(id ir.TypeID) tagSet {
	return tagSetMemoOf(t.stored.loweringContext).modelTag(aliasedTypes{registry: t.registry, aliases: t.aliases}, id, t.property)
}

// keep keeps what judge set aside verbatim on the model, the entries under
// one object as the source's mapping writes them, and reports each.
func (t *routeTable) keep() []ir.Diagnostic {
	var diags []ir.Diagnostic
	at := jsonpointer.Append(t.stored.pointer, "discriminator")
	model := t.stored.model
	if len(t.kept) > 0 {
		raw, err := json.Marshal(t.kept, json.Deterministic(true))
		if err == nil {
			keepRoute(&model.Unmodeled, KeptMappingKey, raw, t.stored.loweringContext.Place().At(jsonpointer.Append(at, "mapping")))
		}
		for _, key := range slices.Sorted(maps.Keys(t.kept)) {
			diags = append(diags, t.stored.loweringContext.DiagAt(ir.SeverityInfo, diag.UnmodeledConstruct, jsonpointer.Append(at, "mapping", key),
				"the mapping routes %q to %s, which is neither the model holding the discriminator nor a subtype of it; "+
					"the entry is kept verbatim under Unmodeled, the other routes typed", key, strconv.Quote(t.kept[key])))
		}
	}
	if t.keptDef != "" {
		raw, err := json.Marshal(t.keptDef)
		if err == nil {
			keepRoute(&model.Unmodeled, "openapi:discriminator/defaultMapping", raw, t.stored.loweringContext.Place().At(jsonpointer.Append(at, "defaultMapping")))
		}
		diags = append(diags, t.stored.loweringContext.DiagAt(ir.SeverityInfo, diag.UnmodeledConstruct, jsonpointer.Append(at, "defaultMapping"),
			"the defaultMapping names %s, which is neither the model holding the discriminator nor a subtype of it; "+
				"it is kept verbatim under Unmodeled, the other routes typed", strconv.Quote(t.keptDef)))
	}
	t.recordKeptRoutes(at)
	for _, branch := range t.branchOut {
		diags = append(diags, t.stored.loweringContext.DiagAt(ir.SeverityInfo, diag.UnmodeledConstruct, branch.at,
			"the discriminator beside this union routes this branch by its component name, %q, which names a type "+
				"that is neither the model holding the discriminator nor a subtype of it; no route is written for it",
			branch.name))
	}
	return diags
}

// recordKeptRoutes saves the type each route kept verbatim names, under at,
// the discriminator's pointer, so the kept entries' Targets name them.
func (t *routeTable) recordKeptRoutes(at jsontext.Pointer) {
	trackers := runTrackersOf(t.stored.loweringContext)
	source := t.stored.loweringContext.Place().Source
	if len(t.kept) > 0 {
		landings := make([]TypeTarget, 0, len(t.kept))
		for _, key := range slices.Sorted(maps.Keys(t.kept)) {
			landings = append(landings, TypeTarget{ID: t.keptIDs[key], Path: jsonpointer.Append("", key), Ref: t.kept[key]})
		}
		trackers.keptDiscriminatorRoutes[TypeTargetSite{Source: source, Pointer: jsonpointer.Append(at, "mapping")}] = landings
	}
	if t.keptDef != "" {
		trackers.keptDiscriminatorRoutes[TypeTargetSite{Source: source, Pointer: jsonpointer.Append(at, "defaultMapping")}] =
			[]TypeTarget{{ID: t.keptDefID, Ref: t.keptDef}}
	}
}

// keepRoute keeps raw, a route set aside, under key in unmodeled, as a
// route that reaches no typed field (ir.ReasonUnimplemented).
func keepRoute(unmodeled *ir.Unmodeled, key string, raw jsontext.Value, prov ir.Provenance) {
	if *unmodeled == nil {
		*unmodeled = ir.Unmodeled{}
	}
	(*unmodeled)[key] = ir.UnmodeledEntry{Reason: ir.ReasonUnimplemented, Value: raw, Provenance: prov}
}

// entryComponentName returns the name of the entry document's component the
// type id, which registry holds, is, false for any other type: the name
// OpenAPI's implicit mapping routes it by (componentNamed).
func entryComponentName(loweringContext schemactx.Context, registry ir.TypeRegistry, id ir.TypeID) (string, bool) {
	pointer := registry[id].Common().Provenance.Pointer
	name, state := ids.ComponentSchema(pointer)
	source := ids.DocNamespace{}
	if state != ids.NamedComponent || !loweringContext.DeclaresSchema(name) || source.NamedType(jsonpointer.Append("", "components", "schemas", name)) != id {
		return "", false
	}
	return name, true
}
