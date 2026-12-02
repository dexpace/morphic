// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/componentlookup"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// lowerDiscriminator lowers discriminator, a discriminator the schema written
// at pointer declares, nil for none: its tag, located by exactly one of
// Property, PropertyName and Index (docs/ir/models.md#discriminator), and its
// routes, each mapping value and the defaultMapping read by
// discriminatorMapping. model is the model declaring it, whose property's
// PropertyID locates the tag, else PropertyName; a nil model, for a union,
// names it by PropertyName alone. branchIndexValue is a union's branches, nil
// for a model: a union routes to its variants (branchIndex.route), a model to
// the type each value's chain ends on (hierarchyRoute).
func lowerDiscriminator(loweringContext lowering.Ctx, types *compile.Types, discriminator *statement.Discriminator, pointer jsontext.Pointer, model *ir.Model, branchIndexValue *branchIndex) (*ir.Discriminator, []ir.Diagnostic) {
	if discriminator == nil || !tagLocated(discriminator, model) {
		return nil, nil
	}
	mapping, diags := discriminatorMapping(loweringContext, types, discriminator, branchIndexValue, pointer)
	disc := &ir.Discriminator{Mapping: mapping}
	if pid, ok := propertyIDByName(model, discriminator.PropertyName); ok {
		disc.Property = pid
	} else {
		disc.PropertyName = discriminator.PropertyName
	}
	defaultID, defaultDiags := discriminatorDefault(loweringContext, types, discriminator, branchIndexValue, pointer)
	disc.Default = defaultID
	return disc, append(diags, defaultDiags...)
}

// tagLocated reports whether the IR can locate the tag d names, on m where a
// model declares it: by any name but the empty one, which PropertyName empty
// cannot spell, and by that one only as the PropertyID of a property m declares
// itself (docs/compilers/openapi.md#discriminator). One it cannot locate is no
// node's, and it is kept verbatim, unread.
func tagLocated(discriminator *statement.Discriminator, model *ir.Model) bool {
	if discriminator.PropertyName != "" {
		return true
	}
	_, ok := propertyIDByName(model, "")
	return ok
}

// propertyIDByName returns the PropertyID of the model property with the given
// source name, if the model declares it. model is nil-safe:
// lowerDiscriminator's oneOf/anyOf union case has no model to search, only a
// tag name.
func propertyIDByName(model *ir.Model, name string) (ir.PropertyID, bool) {
	if model == nil {
		return "", false
	}
	for i := range model.Properties {
		if model.Properties[i].Name.Source == name {
			return model.Properties[i].ID, true
		}
	}
	return "", false
}

// subtypeTag is the wire tag an allOf subtype carries in its hierarchy, as
// subtypeDiscriminatorValue reads it.
type subtypeTag struct {
	// value is the tag, "" being one (docs/ir/models.md).
	value string
	// routed reports that a discriminator routes to the subtype, value being
	// the tag it routes by.
	routed bool
	// byName is the discriminator routing it by its component name, OpenAPI's
	// implicit mapping, nil where a mapping key tags it or none routes to it.
	byName *statement.Discriminator
}

// subtypeDiscriminatorValue returns the wire tag this allOf subtype carries:
// the mapping key naming it, else its declared schema name where a
// discriminator routes to it by name (GitHub #505, #517).
//
// Every discriminated ancestor is asked, nearest first (GitHub #305); within a
// level, first, the schema schema's Base names, and its ancestors lead, so the
// Base's hierarchy tags it whichever entry is written first. Of several keys
// the smallest in byte order is elected (GitHub #410), with an info.
func subtypeDiscriminatorValue(loweringContext lowering.Ctx, schema *statement.Schema, id ir.TypeID, pointer jsontext.Pointer,
	first *statement.Schema,
) (subtypeTag, []ir.Diagnostic) {
	var lead []*statement.Schema
	if stated(first) {
		lead = append([]*statement.Schema{first}, discriminatedAncestors(loweringContext, first)...)
	}
	var ancestors []*statement.Schema
	for _, level := range ancestorLevels(loweringContext, schema) {
		level = slices.Clone(level)
		slices.SortStableFunc(level, func(a, b *statement.Schema) int {
			return compareTrueFirst(slices.Contains(lead, a), slices.Contains(lead, b))
		})
		ancestors = append(ancestors, level...)
	}
	for _, a := range ancestors {
		tags := mappingTagsFor(loweringContext, modelDiscriminator(loweringContext, a).discriminator, id)
		if len(tags) == 0 {
			continue
		}
		tag := subtypeTag{value: tags[0], routed: true}
		if len(tags) == 1 {
			return tag, nil
		}
		return tag, []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
			"the discriminator mapping names this schema under %d keys (%s); "+
				"discriminatorValue holds the smallest in byte order, and the base's mapping keeps them all",
			len(tags), strings.Join(tags, ", "))}
	}
	// Read the state, not only the name: a top-level entry of another kind, such
	// as components/x-shared/Cat, has none to read (GitHub #572), and a name
	// routes only a component of the entry document (componentNamed).
	name, state := ids.ComponentSchema(pointer)
	source := ids.DocumentIDNamespace{}
	if state != ids.NamedComponent || source.NamedType(ids.Ptr("components", "schemas", name)) != id {
		return subtypeTag{}, nil
	}
	for _, a := range ancestors {
		if routesByName(loweringContext, a, schema) {
			return subtypeTag{value: name, routed: true, byName: modelDiscriminator(loweringContext, a).discriminator}, nil
		}
	}
	return subtypeTag{}, nil
}

// listedBy keys the schemas the union a schema writes lists (routesByName).
type listedBy struct {
	schema *statement.Schema
}

// routesByName reports whether the discriminator the ancestor declarer declares
// routes the component schema schema by its name, OpenAPI's implicit mapping.
// One standing with no oneOf or anyOf routes every schema composing declarer
// through allOf. One standing with either (unionOfDiscriminator) routes the
// schemas that union lists, every possible one listed there
// (docs/compilers/openapi.md#discriminator-value): those a $ref branch of it
// ends on, as discriminatedAncestors reads a $ref, read once a run, as every
// subtype of declarer asks. Any other schema composing declarer narrows that
// union, each instance carrying its variant's tag, and composes it as written
// (docs/ir/models.md#a-union-a-composition-names).
func routesByName(loweringContext lowering.Ctx, declarer, schema *statement.Schema) bool {
	holder := unionOfDiscriminator(loweringContext, declarer)
	if !stated(holder) {
		return true
	}
	branches := loweredKeyword(loweringContext, declarer, holder).branchesOf(holder)
	listed := lowering.ReadOncePerRun(loweringContext, listedBy{declarer}, func() map[*statement.Schema]bool {
		set := make(map[*statement.Schema]bool, len(branches))
		for _, branch := range branches {
			if target := refBranchTarget(loweringContext, loweringContext.Statements().Subschema(branch)); stated(target) {
				set[target] = true
			}
		}
		return set
	})
	return listed[schema]
}

// unionOfDiscriminator returns the schema writing the union the discriminator
// declarer declares stands with: declarer where it writes one, else the entry
// of declarer's allOf writing the union declarer's conjunction elects
// (readConjunction), which writes no discriminator of its own beside
// declarer's, and nil for none, a hierarchy's base.
func unionOfDiscriminator(loweringContext lowering.Ctx, declarer *statement.Schema) *statement.Schema {
	if declaresUnion(declarer) {
		return declarer
	}
	loweredUnion, ok := readConjunction(loweringContext, declarer).loweredUnion()
	if !ok || loweredUnion.holder.Discriminator() != nil {
		return nil
	}
	return loweredUnion.holder
}

// discriminatedAncestors returns s's composition ancestors declaring a
// discriminator, nearest first, level by level (ancestorLevels): nearest means
// fewest hops, which decides between two ancestors whose mappings name the
// same subtype.
func discriminatedAncestors(loweringContext lowering.Ctx, schema *statement.Schema) []*statement.Schema {
	return slices.Concat(ancestorLevels(loweringContext, schema)...)
}

// composedByOf keys what composedByBranch read of one schema and the union
// standing with it.
type composedByOf struct {
	schema, holder *statement.Schema
}

// composedByBranch reports whether a branch of u, a union of s's, the
// combinator unionBranches elects, composes s through allOf at any depth, so
// that s's discriminator routes to a subtype of s: s is then the base of a
// hierarchy, which a union of its subtypes would no longer be
// (docs/compilers/openapi.md#union-beside-structure). Such a branch finds s's
// discriminator among its ancestors' (discriminatedAncestors). Where s writes
// one, it is the one standing with u (discriminatorBesideUnion). Every reader
// of the position asks, so it is read once a run.
func composedByBranch(loweringContext lowering.Ctx, schema *statement.Schema, unionSite loweredUnionSite) bool {
	discriminator := schema.Discriminator()
	if discriminator == nil {
		return false
	}
	return lowering.ReadOncePerRun(loweringContext, composedByOf{schema, unionSite.holder}, func() bool {
		branches := unionSite.branches(loweringContext)
		return slices.ContainsFunc(branches, func(branch statement.Subschema) bool {
			schemaStatement := loweringContext.Statements().Subschema(branch)
			target := schemaStatement.Schema
			if schemaStatement.Ref != nil {
				target = refBranchTarget(loweringContext, schemaStatement)
			}
			return stated(target) && slices.ContainsFunc(discriminatedAncestors(loweringContext, target),
				func(a *statement.Schema) bool {
					return modelDiscriminator(loweringContext, a).discriminator == discriminator
				})
		})
	})
}

// deferDiscriminatorBesideUnion marks the discriminator schema writes, which
// the model typeDef holds beside the union holder writes, kept verbatim, as
// standing beside it: beside the model by lowerBesideUnmodeledUnion, or with
// its allOf entry. The run's settlement of model discriminators then routes
// the components that union's branches name by their names. A body that
// lowered to anything else holds none: its discriminator was kept unread
// where the rest was, a multi-typed body's on its union (lowerTypeVariant).
func deferDiscriminatorBesideUnion(loweringContext lowering.Ctx, schema, holder *statement.Schema, typeDef ir.TypeDef) {
	if isKind(typeDef, ir.KindModel) {
		modelDiscriminatorsOf(loweringContext).besideKeptUnion(loweringContext, typeDef.Common().ID, schema, holder)
	}
}

// namedBranches returns the components named by $ref among the branches of
// the union holder elects at the position schema, in branch order, each once,
// with where its branch is written: the types a discriminator routes to by
// name. An inline branch has no name and neither has any other position, so
// the discriminator reaches those only through its mapping.
func namedBranches(loweringContext lowering.Ctx, schema, holder *statement.Schema) []namedBranch {
	scope := loweringContext.RefScope()
	key := loweredKeyword(loweringContext, schema, holder)
	branches := key.branchesOf(holder)
	var named []namedBranch
	for i, branch := range branches {
		name, id, ok := componentNamed(scope, referenceOf(loweringContext, loweringContext.Statements().Subschema(branch)))
		if ok && !slices.ContainsFunc(named, func(n namedBranch) bool { return n.id == id }) {
			named = append(named, namedBranch{name: name, id: id, at: key.branchAt(holder.At.Pointer, i)})
		}
	}
	return named
}

// componentNamed returns the source component the union branch names by
// $ref, by name and by ID: the route OpenAPI's implicit mapping takes to it. It
// is false for a branch naming none, one written inline or a $ref to any other
// position. branch is the branch's reference (referenceOf), nil for none.
func componentNamed(scope componentlookup.Scope, branch *statement.Statement) (string, ir.TypeID, bool) {
	if branch == nil {
		return "", "", false
	}
	at, ok := landsAt(branch)
	if !ok || at.Doc != reftable.Source {
		return "", "", false
	}
	id, state := scope.ComponentRef(at.Pointer)
	if state != ids.NamedComponent {
		return "", "", false
	}
	name, _ := ids.ComponentSchema(at.Pointer)
	return name, id, true
}

// spellImplicitRoutes writes into the discriminator of union, the Union
// unionSite lowers, the route OpenAPI implies to each variant: the name of the
// component its $ref branch names, unless another branch names it too or an
// entry spells it. It is a Mapping key for a variant no entry routes, and
// decode-only for one an entry routes under another key, whose writer takes
// its tag from the Mapping alone. The routes are written out where a nil
// Mapping, read as type names (docs/ir/models.md#discriminator), would not
// say them. A non-null branch lacking its variant is a compiler bug, reported
// at pointer.
func spellImplicitRoutes(loweringContext lowering.Ctx, unionSite loweredUnionSite, union *ir.Union, pointer jsontext.Pointer) []ir.Diagnostic {
	discriminator := union.Discriminator
	if discriminator == nil {
		return nil
	}
	routes := implicitRoutes(loweringContext, unionSite)
	if len(routes) != len(union.Variants) {
		return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityError, diag.InternalInvariant, pointer,
			"internal: the union has %d variants for %d branches, so no route is written for them",
			len(union.Variants), len(routes))}
	}
	if len(discriminator.Mapping) == 0 && typesAreNamed(routes, union.Variants) {
		return nil
	}
	count := map[string]int{}
	for _, implicitRoute := range routes {
		if implicitRoute.named {
			count[implicitRoute.name]++
		}
	}
	routed := make(map[ir.TypeID]bool, len(discriminator.Mapping))
	for _, target := range discriminator.Mapping {
		routed[target] = true
	}
	spelled := maps.Clone(discriminator.Mapping)
	for i, implicitRoute := range routes {
		// An unnamed route writes nothing. count skips one too, but only as it
		// counts named routes alone, so the guard says it where it is meant.
		if !implicitRoute.named || count[implicitRoute.name] != 1 {
			continue
		}
		if _, keyed := spelled[implicitRoute.name]; keyed {
			continue
		}
		variant := union.Variants[i].Type.Target
		if routed[variant] {
			addRoute(&discriminator.DecodeOnlyRoutes, implicitRoute.name, variant)
			continue
		}
		addRoute(&discriminator.Mapping, implicitRoute.name, variant)
	}
	return nil
}

// addRoute routes tag to target in routes, made where it is nil.
func addRoute(routes *map[string]ir.TypeID, tag string, target ir.TypeID) {
	if *routes == nil {
		*routes = map[string]ir.TypeID{}
	}
	(*routes)[tag] = target
}

// implicitRoute is the route OpenAPI's implicit mapping takes to a union
// branch: the name of the component its $ref names, and that component's ID,
// where it names one.
type implicitRoute struct {
	name      string
	component ir.TypeID
	named     bool
}

// routesExactly reports whether r routes by the one string set holds, and so
// by all a variant admitting set admits.
func (r implicitRoute) routesExactly(set []string) bool {
	return r.named && len(set) == 1 && set[0] == r.name
}

// typesAreNamed reports whether each variant's branch names a component of
// the entry document, routes holding the route to each in order, and the
// variant is of that component's type, so that the name of its type is its
// route and no other variant's type name is read as one.
func typesAreNamed(routes []implicitRoute, variants []ir.Variant) bool {
	for i, implicitRoute := range routes {
		if !implicitRoute.named || implicitRoute.component != variants[i].Type.Target {
			return false
		}
	}
	return true
}

// implicitRoutes returns the implicit route to each branch of the union
// unionSite that is a variant (loweredUnionSite.variantBranch), in branch
// order: one per variant. A branch written inline, or a $ref to any other
// position, names none.
func implicitRoutes(loweringContext lowering.Ctx, unionSite loweredUnionSite) []implicitRoute {
	scope := loweringContext.RefScope()
	branches := unionSite.branches(loweringContext)
	routes := make([]implicitRoute, 0, len(branches))
	for i, branch := range branches {
		schemaStatement := loweringContext.Statements().Subschema(branch)
		if !unionSite.variantBranch(loweringContext, i, schemaStatement) {
			continue
		}
		name, id, ok := componentNamed(scope, referenceOf(loweringContext, schemaStatement))
		routes = append(routes, implicitRoute{name: name, component: id, named: ok})
	}
	return routes
}

// discriminatorFactsBuilt keys the count of document indexes the run's
// model-discriminator settlement built.
type discriminatorFactsBuilt struct{}

// discriminatorFactsCount returns how many document indexes the run's
// model-discriminator settlement built, which only the tests read.
func discriminatorFactsCount(loweringContext lowering.Ctx) *int {
	return lowering.ReadOncePerRun(loweringContext, discriminatorFactsBuilt{}, func() *int { return new(int) })
}

// ancestorStepsTaken keys the count of composition edges the climb to
// discriminated ancestors followed.
type ancestorStepsTaken struct{}

// ancestorStepCount returns how many composition edges the climb to each
// schema's discriminated ancestors followed in the run, which only the tests
// read.
func ancestorStepCount(loweringContext lowering.Ctx) *int {
	return lowering.ReadOncePerRun(loweringContext, ancestorStepsTaken{}, func() *int { return new(int) })
}
