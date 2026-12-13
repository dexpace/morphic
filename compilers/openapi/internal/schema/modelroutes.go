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

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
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
	// admission is the settlement's value admission reader, built at its
	// first question, which each route table's is Fresh of (valueAdmission).
	admission *ir.ValueAdmissionReader
	// refusals caches whether (id, property) refuses name across the settlement.
	refusals map[refusalKey]bool
	// ownPropertiesByModel caches each model's own properties indexed by effective wire name.
	ownPropertiesByModel map[ir.TypeID]map[string][]*ir.Property
	// constrainedProperties caches collapsed constrained declarations of
	// (id, property) along each model's Base/Implements/Mixins composition.
	constrainedProperties map[propertyTagKey]tagConstraints
	tagWalks              componentWalkPool[ir.TypeID]
	deferred              bool
}

// propertyTagKey keys cached constrained tag-property declarations for (id, property).
type propertyTagKey struct {
	id       ir.TypeID
	property string
}

// tagConstraints summarizes every constrained string-tag declaration reachable
// along a model's Base/Implements/Mixins composition for one wire property:
// plain string/any length bounds collapse into bounds, distinct plain
// string/any patterns deduplicate into patterns, and non-collapsible
// declarations (formatted primitives, aliases, enums, literals) deduplicate into
// extraProperties.
type tagConstraints struct {
	bounds          *ir.Constraints
	patterns        []string
	extraProperties []*ir.Property
}

// isEmpty reports whether c holds no bounds, patterns, or extra properties.
func (c tagConstraints) isEmpty() bool {
	return c.bounds == nil && len(c.patterns) == 0 && len(c.extraProperties) == 0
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
	schema          *statement.Schema // writes discriminator: the model's schema or an inline entry of its allOf
	discriminator   *statement.Discriminator
	loweringContext lowering.Ctx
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
func modelDiscriminatorsOf(loweringContext lowering.Ctx) *modelDiscriminators {
	return lowering.Settled(loweringContext, func() *modelDiscriminators {
		return &modelDiscriminators{
			stored:                map[ir.TypeID]*storedDiscriminator{},
			refusals:              map[refusalKey]bool{},
			ownPropertiesByModel:  map[ir.TypeID]map[string][]*ir.Property{},
			constrainedProperties: map[propertyTagKey]tagConstraints{},
		}
	})
}

// holdModelDiscriminator stores the discriminator model, written at pointer,
// holds, as written says, and queues the run's one settlement of them on the
// first.
func holdModelDiscriminator(loweringContext lowering.Ctx, types *compile.Types, written writtenDiscriminator, pointer jsontext.Pointer, model *ir.Model) {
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
func (s *modelDiscriminators) besideKeptUnion(loweringContext lowering.Ctx, id ir.TypeID, schema, holder *statement.Schema) {
	stored, ok := s.stored[id]
	if !ok {
		return
	}
	stored.besideUnion = true
	stored.branches = namedBranches(loweringContext, schema, holder)
}

// modelRouteSettlement judges every model discriminator of the run.
type modelRouteSettlement struct {
	loweringContext lowering.Ctx
	store           *modelDiscriminators
}

// Settle settles each held discriminator in model ID order against one index
// of the document's facts, swapping a model it leaves a map for its MapT.
func (s modelRouteSettlement) Settle(ctx context.Context, registry ir.TypeRegistry, aliases *ir.AliasChainIndex) []ir.Diagnostic {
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
		}
	}
	return diags
}

// settle keeps verbatim each route to a type neither the model nor a subtype
// of it, or the whole discriminator where no route stays typed, and returns
// the MapT the model becomes where that leaves it a map.
func (stored *storedDiscriminator) settle(ctx context.Context, facts *irfacts.DocumentFacts, registry ir.TypeRegistry, aliases *ir.AliasChainIndex) ([]ir.Diagnostic, *ir.MapT) {
	if mapType, isMap := registry[stored.model.ID].(*ir.MapT); isMap && mapType != nil {
		return nil, nil
	}
	if registry[stored.model.ID] != ir.TypeDef(stored.model) || stored.model.Discriminator == nil {
		return []ir.Diagnostic{stored.loweringContext.DiagAt(ir.SeverityError, diag.InternalInvariant, stored.pointer,
			"internal: %q is not the model holding the discriminator its lowering stored, so its routes are not settled", stored.model.ID)}, nil
	}
	table := newRouteTable(stored, facts, registry, aliases)
	table.judge()
	if table.keptVerbatim > 0 && table.empty() {
		return stored.keepWhole()
	}
	if !table.route(ctx) {
		return nil, nil
	}
	return table.keep(), nil
}

// keepWhole moves the model's discriminator, none of whose routes stays
// typed, to its Unmodeled, and returns the model's MapT where that leaves it a
// map.
func (stored *storedDiscriminator) keepWhole() ([]ir.Diagnostic, *ir.MapT) {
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
	stored   *storedDiscriminator
	facts    *irfacts.DocumentFacts
	registry ir.TypeRegistry
	aliases  *ir.AliasChainIndex // the index of registry's alias chains
	disc     *ir.Discriminator
	// admission is the table's value admission reader (valueAdmission).
	admission    *ir.ValueAdmissionReader
	spelled      map[string]bool      // every key the source's mapping writes
	kept         map[string]string    // each entry kept verbatim, by key
	keptIDs      map[string]ir.TypeID // the type each kept entry named
	byEntry      map[ir.TypeID]bool
	byName       map[ir.TypeID]string // each type routed by its component name
	property     string               // the tag's wire name
	keptDef      string               // the defaultMapping kept verbatim, "" for none
	keptDefID    ir.TypeID            // the type it named
	branchOut    []namedBranch        // the branches naming a type no route can reach
	keptVerbatim int                  // the routes kept verbatim
	inferred     bool                 // a string a type pins is mapped, by the inference policy
}

// newRouteTable starts the table of stored's discriminator.
func newRouteTable(stored *storedDiscriminator, facts *irfacts.DocumentFacts, registry ir.TypeRegistry, aliases *ir.AliasChainIndex) *routeTable {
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
		t.keptVerbatim++
	}
	if t.disc.Default != "" && !t.routes(t.disc.Default) {
		t.keptDef, t.keptDefID = t.stored.discriminator.DefaultMapping, t.disc.Default
		t.disc.Default = ""
		t.keptVerbatim++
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
				t.keptVerbatim++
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
		model.Provenance.Inferred = ir.JoinInferred(model.Provenance.Inferred, lowering.DiscriminatorInferenceHeuristic)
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
	if !t.stored.loweringContext.DiscriminatorInference.Honours() {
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

// refusesName reports whether id's tag member refuses name, as the
// discriminator-inference policy reads it, memoized per (id, property, name)
// across the settlement.
func (t *routeTable) refusesName(id ir.TypeID, name string) bool {
	if !t.stored.loweringContext.DiscriminatorInference.Honours() {
		return false
	}
	store := modelDiscriminatorsOf(t.stored.loweringContext)
	key := refusalKey{id: id, property: t.property, name: name}
	if refused, cached := store.refusals[key]; cached {
		return refused
	}
	refused := !t.tagOf(id).admits(name) || store.declarationRefuses(t.registry, t.aliases, t.valueAdmission(), id, t.property, name)
	store.refusals[key] = refused
	return refused
}

// declarationRefuses reports whether any constrained declaration of id's tag
// member along id's composition refuses name within maxRouteTagJudgments,
// reading memoized constraints from s.
func (s *modelDiscriminators) declarationRefuses(registry ir.TypeRegistry, aliases *ir.AliasChainIndex, admission *ir.ValueAdmissionReader, id ir.TypeID, property, name string) bool {
	constraints := s.constrainedTagProperties(registry, aliases, id, property)
	if constraints.isEmpty() {
		return false
	}
	value := ir.Value{Kind: ir.ValueString, String: name}
	left := maxRouteTagJudgments
	if constraints.bounds != nil {
		answer, used, ok := admission.ConstraintsAdmitWithin(constraints.bounds, value, left)
		left -= used
		if !ok || answer == ir.AdmitsNo {
			return ok
		}
	}
	for _, pattern := range constraints.patterns {
		answer, used, ok := admission.ConstraintsAdmitWithin(&ir.Constraints{Pattern: pattern}, value, left)
		left -= used
		if !ok || answer == ir.AdmitsNo {
			return ok
		}
	}
	for _, extraProperty := range constraints.extraProperties {
		answer, used, ok := admission.Admits(extraProperty.Type, extraProperty.Constraints, value, left)
		left -= used
		if !ok || answer == ir.AdmitsNo {
			return ok
		}
	}
	return false
}

// constrainedTagProperties returns the collapsed constrained declarations of
// property along id's Base/Implements/Mixins composition (skipping unconstrained
// string/any declarations), settling each reachable model once per run.
func (s *modelDiscriminators) constrainedTagProperties(registry ir.TypeRegistry, aliases *ir.AliasChainIndex, id ir.TypeID, property string) tagConstraints {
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
			merged := s.mergeConstrainedTagProperties(registry, aliases, component.members, property)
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

// mergeConstrainedTagProperties collapses constrained string-tag declarations
// across a settled component of models: plain string/any length bounds fold via
// ConstraintIntersection, distinct patterns deduplicate, and non-collapsible
// declarations deduplicate while reusing parent slices where possible.
func (s *modelDiscriminators) mergeConstrainedTagProperties(registry ir.TypeRegistry, aliases *ir.AliasChainIndex, members []ir.TypeID, property string) tagConstraints {
	var bounds ir.ConstraintIntersection
	var ownPatterns []string
	var parentPatterns [][]string
	var ownExtra []*ir.Property
	var parentExtra [][]*ir.Property
	for _, member := range members {
		if model, _ := registry[member].(*ir.Model); model != nil {
			for _, candidate := range s.ownProperties(member, model, property) {
				bounds, ownPatterns, ownExtra = collectTagProperty(registry, aliases, candidate, bounds, ownPatterns, ownExtra)
			}
		}
		for _, parent := range modelParents(registry, aliases, member) {
			inherited := s.constrainedProperties[propertyTagKey{id: parent, property: property}]
			if inherited.bounds != nil {
				bounds = bounds.Intersect(ir.ConstraintIntersectionOf(inherited.bounds))
			}
			if len(inherited.patterns) > 0 {
				parentPatterns = append(parentPatterns, inherited.patterns)
			}
			if len(inherited.extraProperties) > 0 {
				parentExtra = append(parentExtra, inherited.extraProperties)
			}
		}
	}
	return tagConstraints{
		bounds:          bounds.AgreedConstraints(),
		patterns:        mergeUniqueSlice(ownPatterns, parentPatterns),
		extraProperties: mergeUniqueSlice(ownExtra, parentExtra),
	}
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

// mergeUniqueSlice combines own and parents into one deduplicated slice,
// reusing parents[0] directly when there is one non-empty parent slice and
// every item in own already appears in it.
func mergeUniqueSlice[T comparable](own []T, parents [][]T) []T {
	if len(own) == 0 && len(parents) == 0 {
		return nil
	}
	if len(parents) == 1 && !slices.ContainsFunc(own, func(item T) bool { return !slices.Contains(parents[0], item) }) {
		return parents[0]
	}
	seen := make(map[T]bool, len(own)+len(parents))
	merged := make([]T, 0, len(own)+len(parents))
	add := func(items []T) {
		for _, item := range items {
			if !seen[item] {
				seen[item] = true
				merged = append(merged, item)
			}
		}
	}
	add(own)
	for _, parent := range parents {
		add(parent)
	}
	return merged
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
	case *ir.Scalar, *ir.Model, *ir.List, *ir.MapT, *ir.Tuple, *ir.Union, *ir.External, *ir.Any:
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

// valueAdmission returns a Fresh copy of the run's value admission reader,
// building the shared base reader once against registry and aliases.
func (s *modelDiscriminators) valueAdmission(loweringContext lowering.Ctx, registry ir.TypeRegistry, aliases *ir.AliasChainIndex) *ir.ValueAdmissionReader {
	if s.admission == nil {
		s.admission = merge.NewFoldValueAdmissionReader(registry.Lookup, aliases, patternCacheOf(loweringContext))
	}
	return s.admission.Fresh()
}

// valueAdmission returns the table's value admission reader, a Fresh copy of
// the settlement's, since the settlement swaps a model it leaves a map
// between two tables.
func (t *routeTable) valueAdmission() *ir.ValueAdmissionReader {
	if t.admission != nil {
		return t.admission
	}
	t.admission = modelDiscriminatorsOf(t.stored.loweringContext).valueAdmission(t.stored.loweringContext, t.registry, t.aliases)
	return t.admission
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
			diags = append(diags, t.stored.loweringContext.DiagAt(ir.SeverityInfo, diag.UnhomedConstruct, jsonpointer.Append(at, "mapping", key),
				"the mapping routes %q to %s, which is neither the model holding the discriminator nor a subtype of it; "+
					"the entry is kept verbatim under Unmodeled, the other routes typed", key, strconv.Quote(t.kept[key])))
		}
	}
	if t.keptDef != "" {
		raw, err := json.Marshal(t.keptDef)
		if err == nil {
			keepRoute(&model.Unmodeled, "openapi:discriminator/defaultMapping", raw, t.stored.loweringContext.Place().At(jsonpointer.Append(at, "defaultMapping")))
		}
		diags = append(diags, t.stored.loweringContext.DiagAt(ir.SeverityInfo, diag.UnhomedConstruct, jsonpointer.Append(at, "defaultMapping"),
			"the defaultMapping names %s, which is neither the model holding the discriminator nor a subtype of it; "+
				"it is kept verbatim under Unmodeled, the other routes typed", strconv.Quote(t.keptDef)))
	}
	t.recordKeptRoutes(at)
	for _, branch := range t.branchOut {
		diags = append(diags, t.stored.loweringContext.DiagAt(ir.SeverityInfo, diag.UnhomedConstruct, branch.at,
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
		landings := make([]Landing, 0, len(t.kept))
		for _, key := range slices.Sorted(maps.Keys(t.kept)) {
			landings = append(landings, Landing{ID: t.keptIDs[key], Path: jsonpointer.Append("", key), Ref: t.kept[key]})
		}
		trackers.keptDiscriminatorRoutes[LandingSite{Source: source, Pointer: jsonpointer.Append(at, "mapping")}] = landings
	}
	if t.keptDef != "" {
		trackers.keptDiscriminatorRoutes[LandingSite{Source: source, Pointer: jsonpointer.Append(at, "defaultMapping")}] =
			[]Landing{{ID: t.keptDefID, Ref: t.keptDef}}
	}
}

// keepRoute keeps raw, a route set aside, under key in unmodeled, as a
// route that reaches no typed field (ir.ReasonNoIRHome).
func keepRoute(unmodeled *ir.Unmodeled, key string, raw jsontext.Value, prov ir.Provenance) {
	if *unmodeled == nil {
		*unmodeled = ir.Unmodeled{}
	}
	(*unmodeled)[key] = ir.UnmodeledEntry{Reason: ir.ReasonNoIRHome, Value: raw, Provenance: prov}
}

// entryComponentName returns the name of the entry document's component the
// type id, which registry holds, is, false for any other type: the name
// OpenAPI's implicit mapping routes it by (componentNamed).
func entryComponentName(loweringContext lowering.Ctx, registry ir.TypeRegistry, id ir.TypeID) (string, bool) {
	pointer := registry[id].Common().Provenance.Pointer
	name, state := ids.ComponentSchema(pointer)
	source := ids.DocumentIDNamespace{}
	if state != ids.NamedComponent || !loweringContext.DeclaresSchema(name) || source.NamedType(jsonpointer.Append("", "components", "schemas", name)) != id {
		return "", false
	}
	return name, true
}
