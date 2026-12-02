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
// which one deferred settlement judges against one irfacts.DocumentFacts
// (lowering.Settled). Its soundness rests on the completions, which fold every
// member before it reads a tag, and on no deferred settlement rewriting a
// supertype edge; the settlement itself only takes discriminators off models
// and swaps a model left a map for its MapT.
type modelDiscriminators struct {
	stored   map[ir.TypeID]*storedDiscriminator
	deferred bool
	// admission is the settlement's value admission reader, built at its
	// first question, which each route table's is Fresh of (valueAdmission).
	admission *ir.ValueAdmissionReader
}

// storedDiscriminator is one model's discriminator as the store holds it.
type storedDiscriminator struct {
	loweringContext lowering.Ctx
	model           *ir.Model
	schema          *statement.Schema // writes discriminator: the model's schema or an inline entry of its allOf
	discriminator   *statement.Discriminator
	pointer         jsontext.Pointer // where schema is written
	besideUnion     bool             // it stands beside a union kept verbatim
	branches        []namedBranch    // the components that union's $ref branches name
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
		return &modelDiscriminators{stored: map[ir.TypeID]*storedDiscriminator{}}
	})
}

// holdModelDiscriminator stores the discriminator model, written at pointer,
// holds, as written says, and queues the run's one settlement of them on the
// first.
func holdModelDiscriminator(loweringContext lowering.Ctx, ts *compile.Types, written writtenDiscriminator, pointer jsontext.Pointer, model *ir.Model) {
	if model.Discriminator == nil {
		return
	}
	store := modelDiscriminatorsOf(loweringContext)
	store.stored[model.ID] = &storedDiscriminator{loweringContext: loweringContext, model: model, schema: written.writer,
		discriminator: written.discriminator, pointer: pointer + written.rel}
	if !store.deferred {
		store.deferred = true
		ts.Defer(modelRouteSettlement{loweringContext: loweringContext, store: store})
	}
}

// forget drops what the store holds of model, a node a dry run built and
// registered nowhere.
func (s *modelDiscriminators) forget(model *ir.Model) {
	if stored, ok := s.stored[model.ID]; ok && stored.model == model {
		delete(s.stored, model.ID)
	}
}

// besideKeptUnion marks the discriminator the model id holds as standing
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

// Settle builds the run's one index of the document's facts and settles each
// held discriminator in model ID order, asking ctx between them. A model its
// settlement leaves a map is swapped for its MapT here, where the registry
// is written.
func (s modelRouteSettlement) Settle(ctx context.Context, reg ir.TypeRegistry, aliases *ir.AliasChainIndex) []ir.Diagnostic {
	*discriminatorFactsCount(s.loweringContext)++
	facts := irfacts.New(&ir.Document{Types: reg})
	var diags []ir.Diagnostic
	for _, id := range slices.Sorted(maps.Keys(s.store.stored)) {
		if ctx.Err() != nil {
			return diags
		}
		settled, asMap := s.store.stored[id].settle(facts, reg, aliases)
		diags = append(diags, settled...)
		if asMap != nil {
			reg[id] = asMap
		}
	}
	return diags
}

// settle writes the model's whole route table, keeping verbatim each route to
// a type that is neither the model nor a subtype of it, and keeps the
// discriminator whole where no route stays typed. It returns the MapT the
// model's node is to become where that leaves it a map, nil otherwise. It
// reads reg's alias chains through aliases.
func (stored *storedDiscriminator) settle(facts *irfacts.DocumentFacts, reg ir.TypeRegistry, aliases *ir.AliasChainIndex) ([]ir.Diagnostic, *ir.MapT) {
	if mt, isMap := reg[stored.model.ID].(*ir.MapT); isMap && mt != nil {
		return nil, nil
	}
	if reg[stored.model.ID] != ir.TypeDef(stored.model) || stored.model.Discriminator == nil {
		return []ir.Diagnostic{stored.loweringContext.DiagAt(ir.SeverityError, diag.InternalInvariant, stored.pointer,
			"internal: %q is not the model holding the discriminator its lowering stored, so its routes are not settled", stored.model.ID)}, nil
	}
	table := newRouteTable(stored, facts, reg, aliases)
	table.judge()
	if table.lost > 0 && table.empty() {
		return stored.keepWhole()
	}
	table.route()
	return table.keep(), nil
}

// keepWhole moves the model's discriminator, none of whose routes stays
// typed, whole to its Unmodeled, which keeps it as every keeper of one does
// (preserveSchemaKeyword), and returns the model's MapT where that leaves it a
// map (ir.AsMap), which homes all the model did, nil otherwise.
func (stored *storedDiscriminator) keepWhole() ([]ir.Diagnostic, *ir.MapT) {
	model := stored.model
	kept, diags := preserveSchemaKeyword(stored.loweringContext, &model.Unmodeled, stored.schema, "discriminator", ir.ReasonDegradedLowering, stored.pointer)
	if !kept {
		return diags, nil
	}
	model.Discriminator = nil
	diags = append(diags, stored.loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, stored.pointer+ids.Ptr("discriminator"),
		"every route the discriminator gives names a type that is not a subtype of the model holding it, so "+
			"none stays typed; the discriminator is kept verbatim under Unmodeled"))
	if mt, isMap := ir.AsMap(model); isMap {
		return diags, mt
	}
	return diags, nil
}

// routeTable is one model discriminator's routes as its settlement builds
// them.
type routeTable struct {
	stored    *storedDiscriminator
	facts     *irfacts.DocumentFacts
	reg       ir.TypeRegistry
	aliases   *ir.AliasChainIndex // the index of reg's alias chains
	disc      *ir.Discriminator
	property  string               // the tag's wire name
	spelled   map[string]bool      // every key the source's mapping writes
	kept      map[string]string    // each entry kept verbatim, by key
	keptIDs   map[string]ir.TypeID // the type each kept entry named
	keptDef   string               // the defaultMapping kept verbatim, "" for none
	keptDefID ir.TypeID            // the type it named
	lost      int                  // the routes kept verbatim
	byEntry   map[ir.TypeID]bool
	byName    map[ir.TypeID]string // each type routed by its component name
	branchOut []namedBranch        // the branches naming a type no route can reach
	inferred  bool                 // a string a type pins is mapped, by the inference policy
	// admission is the table's value admission reader (valueAdmission).
	admission *ir.ValueAdmissionReader
}

// newRouteTable starts the table of stored's discriminator, reading reg's alias
// chains through aliases.
func newRouteTable(stored *storedDiscriminator, facts *irfacts.DocumentFacts, reg ir.TypeRegistry, aliases *ir.AliasChainIndex) *routeTable {
	table := &routeTable{stored: stored, facts: facts, reg: reg, aliases: aliases, disc: stored.model.Discriminator, property: stored.discriminator.PropertyName,
		spelled: map[string]bool{}, kept: map[string]string{}, keptIDs: map[string]ir.TypeID{}, byEntry: map[ir.TypeID]bool{}, byName: map[ir.TypeID]string{}}
	for _, entry := range stored.discriminator.Mapping {
		table.spelled[entry.Value] = true
	}
	return table
}

// routes reports whether target may be routed to: the model itself, which is
// never Abstract here, or a subtype of it (ir.Supertypes, which counts no
// mixin).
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
		t.lost++
	}
	if t.disc.Default != "" && !t.routes(t.disc.Default) {
		t.keptDef, t.keptDefID = t.stored.discriminator.DefaultMapping, t.disc.Default
		t.disc.Default = ""
		t.lost++
	}
	t.nameRoutes()
}

// nameRoutes collects the types the discriminator routes by their component
// names, OpenAPI's implicit mapping: the model's own, and, beside a kept
// union, each component a branch names that is a subtype, or else each
// subtype the entry document declares as a component. A branch naming any
// other type is set aside, its route lost.
func (t *routeTable) nameRoutes() {
	model := t.stored.model
	if name, ok := entryComponentName(t.stored.loweringContext, t.reg, model.ID); ok && !model.Abstract {
		t.byName[model.ID] = name
	}
	if t.stored.besideUnion {
		for _, branch := range t.stored.branches {
			if !t.routes(branch.id) {
				t.branchOut = append(t.branchOut, branch)
				t.lost++
				continue
			}
			t.byName[branch.id] = branch.name
		}
		return
	}
	for _, sub := range t.facts.Subtypes(model.ID) {
		if name, ok := entryComponentName(t.stored.loweringContext, t.reg, sub); ok && sub != model.ID {
			t.byName[sub] = name
		}
	}
}

// route writes each route the names and fixedTags give
// (docs/compilers/openapi.md#discriminator): a type an entry routes has its
// name decode-only unless an entry keys the name; any other routed by its name
// maps each string it fixedTags that no other routed type fixedTags and no
// entry spells, its name then decode-only, or, pinning none, its name,
// decode-only where its tag refuses it. A name an entry keys is never a route
// of another type, and no tag has two routes.
func (t *routeTable) route() {
	fixedTags := t.fixedTagsOfRouted()
	pinners := map[string]int{}
	for _, set := range fixedTags {
		for _, tag := range set {
			pinners[tag]++
		}
	}
	named := slices.SortedFunc(maps.Keys(t.byName), cmp.Compare[ir.TypeID])
	for _, id := range named {
		if t.byEntry[id] {
			continue
		}
		for _, tag := range fixedTags[id] {
			if pinners[tag] == 1 && !t.spelled[tag] && !t.namesAnother(tag, id) {
				t.mapRoute(tag, id)
				t.inferred = true
			}
		}
	}
	for _, id := range named {
		t.routeName(id, fixedTags[id])
	}
	if t.inferred {
		model := t.stored.model
		model.Provenance.Inferred = ir.JoinInferred(model.Provenance.Inferred, lowering.DiscriminatorInferenceHeuristic)
	}
}

// namesAnother reports whether tag is the name of a type other than id that
// the discriminator routes by its name, a route the source gives, which a
// string a type pins does not override.
func (t *routeTable) namesAnother(tag string, id ir.TypeID) bool {
	for other, name := range t.byName {
		if other != id && name == tag {
			return true
		}
	}
	return false
}

// routeName writes the route the name of id, a type routed by its name, gives
// once its fixedTags are mapped: decode-only for one an entry routes, one
// pinning strings and one whose tag refuses the name, else a Mapping key.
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
		}
	case t.refusesName(id, name):
		t.decodeOnly(name, id)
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

// fixedTagsOfRouted returns the strings each routed type fixedTags for the tag,
// an entry's included, as discriminator-inference reads a subtype's
// (docs/compilers/openapi.md#discriminator-inference), and none for one pinning
// none or where the policy is off.
func (t *routeTable) fixedTagsOfRouted() map[ir.TypeID][]string {
	fixedTags := map[ir.TypeID][]string{}
	if !t.stored.loweringContext.DiscriminatorInference.Honours() {
		return fixedTags
	}
	for id := range t.byEntry {
		fixedTags[id] = t.fixedTagsOf(id)
	}
	for id := range t.byName {
		fixedTags[id] = t.fixedTagsOf(id)
	}
	return fixedTags
}

// fixedTagsOf returns the strings the type id fixedTagsOf for the tag, sorted,
// nil for none.
func (t *routeTable) fixedTagsOf(id ir.TypeID) []string {
	got := t.tagOf(id)
	if !got.fixesTags() {
		return nil
	}
	return slices.Sorted(slices.Values(got.strings))
}

// refusesName reports whether the tag member of id refuses its name, as the
// discriminator-inference policy reads it: the strings the member pins leave
// it out, or a declaration of the member refuses it as a value
// (declarationRefuses).
func (t *routeTable) refusesName(id ir.TypeID, name string) bool {
	if !t.stored.loweringContext.DiscriminatorInference.Honours() {
		return false
	}
	return !t.tagOf(id).admits(name) || t.declarationRefuses(id, name)
}

// declarationRefuses reports whether a declaration of the tag member of id,
// the one its flattening takes or one it overrides, refuses name as a string
// value at its position, as the value admission reader judges it: an instance
// meets every declaration.
func (t *routeTable) declarationRefuses(id ir.TypeID, name string) bool {
	member, declared := flatMember(ir.FlattenedProperties(t.reg, id), t.property)
	if !declared {
		return false
	}
	value := ir.Value{Kind: ir.ValueString, String: name}
	for _, declaration := range slices.Concat([]ir.PropertyDecl{member.PropertyDecl}, member.Overridden) {
		if t.valueAdmission().AdmitsAtPosition(declaration.Property.Type, declaration.Property.Constraints, value) == ir.AdmitsNo {
			return true
		}
	}
	return false
}

// valueAdmission returns the table's value admission reader, built at its
// first question: a Fresh one of the settlement's, of the kind the folds ask
// (merge.NewFoldValueAdmissionReader) over its registry and the run's alias
// index, as the settlement swaps a model it leaves a map between two tables.
func (t *routeTable) valueAdmission() *ir.ValueAdmissionReader {
	if t.admission != nil {
		return t.admission
	}
	store := modelDiscriminatorsOf(t.stored.loweringContext)
	if store.admission == nil {
		store.admission = merge.NewFoldValueAdmissionReader(t.reg.Lookup, t.aliases)
	}
	t.admission = store.admission.Fresh()
	return t.admission
}

// tagOf returns what an instance of id holds at the tag.
func (t *routeTable) tagOf(id ir.TypeID) tagSet {
	flat := ir.FlattenedProperties(t.reg, id)
	member, declared := flatMember(flat, t.property)
	return readingsOf(t.stored.loweringContext).object(aliasedTypes{registry: t.reg, aliases: t.aliases}, flat, member, declared, t.property)
}

// keep keeps what judge set aside verbatim on the model, the entries under
// one object as the source's mapping writes them, and reports each.
func (t *routeTable) keep() []ir.Diagnostic {
	var diags []ir.Diagnostic
	at := t.stored.pointer + ids.Ptr("discriminator")
	model := t.stored.model
	if len(t.kept) > 0 {
		raw, err := json.Marshal(t.kept, json.Deterministic(true))
		if err == nil {
			preserveRoute(&model.Unmodeled, KeptMappingKey, raw, t.stored.loweringContext.Place().At(at+ids.Ptr("mapping")))
		}
		for _, key := range slices.Sorted(maps.Keys(t.kept)) {
			diags = append(diags, t.stored.loweringContext.DiagAt(ir.SeverityInfo, diag.UnhomedConstruct, at+ids.Ptr("mapping", key),
				"the mapping routes %q to %s, which is neither the model holding the discriminator nor a subtype of it; "+
					"the entry is kept verbatim under Unmodeled, the other routes typed", key, strconv.Quote(t.kept[key])))
		}
	}
	if t.keptDef != "" {
		raw, err := json.Marshal(t.keptDef)
		if err == nil {
			preserveRoute(&model.Unmodeled, "openapi:discriminator/defaultMapping", raw, t.stored.loweringContext.Place().At(at+ids.Ptr("defaultMapping")))
		}
		diags = append(diags, t.stored.loweringContext.DiagAt(ir.SeverityInfo, diag.UnhomedConstruct, at+ids.Ptr("defaultMapping"),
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

// recordKeptRoutes saves the type each route kept verbatim named, at the
// entries keep kept them under below at, the discriminator's pointer, so each
// kept entry's Targets name them (ReferenceLandings).
func (t *routeTable) recordKeptRoutes(at jsontext.Pointer) {
	trackers := runTrackersOf(t.stored.loweringContext)
	source := t.stored.loweringContext.Place().Source
	if len(t.kept) > 0 {
		landings := make([]Landing, 0, len(t.kept))
		for _, key := range slices.Sorted(maps.Keys(t.kept)) {
			landings = append(landings, Landing{ID: t.keptIDs[key], Path: ids.Ptr(key), Ref: t.kept[key]})
		}
		trackers.keptDiscriminatorRoutes[LandingSite{Source: source, Pointer: at + ids.Ptr("mapping")}] = landings
	}
	if t.keptDef != "" {
		trackers.keptDiscriminatorRoutes[LandingSite{Source: source, Pointer: at + ids.Ptr("defaultMapping")}] =
			[]Landing{{ID: t.keptDefID, Ref: t.keptDef}}
	}
}

// preserveRoute keeps raw, a route set aside, under key in unmodeled, as a
// route that reaches no typed field (ir.ReasonNoIRHome).
func preserveRoute(unmodeled *ir.Unmodeled, key string, raw jsontext.Value, prov ir.Provenance) {
	if *unmodeled == nil {
		*unmodeled = ir.Unmodeled{}
	}
	(*unmodeled)[key] = ir.UnmodeledEntry{Reason: ir.ReasonNoIRHome, Value: raw, Provenance: prov}
}

// entryComponentName returns the name of the entry document's component the
// type id, which reg holds, is, false for any other type: the name OpenAPI's
// implicit mapping routes it by (componentNamed).
func entryComponentName(loweringContext lowering.Ctx, reg ir.TypeRegistry, id ir.TypeID) (string, bool) {
	pointer := reg[id].Common().Provenance.Pointer
	name, state := ids.ComponentSchema(pointer)
	source := ids.DocumentIDNamespace{}
	if state != ids.NamedComponent || !loweringContext.DeclaresSchema(name) || source.NamedType(ids.Ptr("components", "schemas", name)) != id {
		return "", false
	}
	return name, true
}
