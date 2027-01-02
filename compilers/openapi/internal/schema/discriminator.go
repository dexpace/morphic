// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
)

// lowerDiscriminator lowers discriminator, a discriminator the schema written
// at pointer declares, nil for none: its tag, located by exactly one of
// Property, PropertyName and Index (docs/ir/models.md#discriminator), and its
// routes, each mapping value and the defaultMapping read by
// discriminatorMapping. model is the model declaring it, whose property's
// PropertyID locates the tag, else PropertyName; a nil model, for a union,
// names it by PropertyName alone. branchIndex is a union's branches, nil
// for a model: a union routes to its variants (branchIndex.route), a model to
// the type each value's chain ends on (hierarchyRoute).
func lowerDiscriminator(loweringContext schemactx.Context, types *compilerkit.TypeInterner, discriminator *schemaast.Discriminator, pointer jsontext.Pointer, model *ir.Model, branchIndex *branchIndex) (*ir.Discriminator, []ir.Diagnostic) {
	if discriminator == nil || !tagLocated(discriminator, model) {
		return nil, nil
	}
	mapping, diags := discriminatorMapping(loweringContext, types, discriminator, branchIndex, pointer)
	disc := &ir.Discriminator{Mapping: mapping}
	if pid, ok := propertyIDByName(model, discriminator.PropertyName); ok {
		disc.Property = pid
	} else {
		disc.PropertyName = discriminator.PropertyName
	}
	defaultID, defaultDiags := discriminatorDefault(loweringContext, types, discriminator, branchIndex, pointer)
	disc.Default = defaultID
	return disc, append(diags, defaultDiags...)
}

// tagLocated reports whether the IR can locate the tag discriminator names, on
// model where a model declares it: by any name but the empty one, which
// PropertyName empty cannot spell, and by that one only as the PropertyID of a
// property model declares itself (docs/compilers/openapi.md#discriminator).
// One it cannot locate is no node's, and it is kept verbatim, unread.
func tagLocated(discriminator *schemaast.Discriminator, model *ir.Model) bool {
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
	byName *schemaast.Discriminator
}

// subtypeDiscriminatorValue returns the wire tag this allOf subtype carries:
// the mapping key naming it, else its declared schema name where a
// discriminator routes to it by name (GitHub #505, #517).
//
// Every discriminated ancestor is asked, nearest first (GitHub #305); within a
// level, first, the schema the Base of schema names, and its ancestors lead, so
// the Base's hierarchy tags it whichever entry is written first. Of several
// keys the smallest in byte order is chosen (GitHub #410), with an info.
func subtypeDiscriminatorValue(loweringContext schemactx.Context, schema *schemaast.Schema, id ir.TypeID, pointer jsontext.Pointer,
	first *schemaast.Schema,
) (subtypeTag, []ir.Diagnostic) {
	var lead []*schemaast.Schema
	if stated(first) {
		lead = append([]*schemaast.Schema{first}, slices.Concat(ancestorLevels(loweringContext, first)...)...)
	}
	var ancestors []*schemaast.Schema
	for _, level := range ancestorLevels(loweringContext, schema) {
		level = slices.Clone(level)
		slices.SortStableFunc(level, func(a, b *schemaast.Schema) int {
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
	source := ids.DocNamespace{}
	if state != ids.NamedComponent || source.NamedType(jsonpointer.Append("", "components", "schemas", name)) != id {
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
	schema *schemaast.Schema
}

// routesByName reports whether the discriminator the ancestor declarer declares
// routes the component schema by its name, OpenAPI's implicit mapping. One
// beside no union routes every schema composing declarer, one beside a union
// only those its $ref branches end on
// (docs/compilers/openapi.md#discriminator-value): any other narrows that union
// (docs/ir/models.md#a-union-a-composition-names).
func routesByName(loweringContext schemactx.Context, declarer, schema *schemaast.Schema) bool {
	holder := unionOfDiscriminator(loweringContext, declarer)
	if !stated(holder) {
		return true
	}
	branches := loweredKeyword(loweringContext, declarer, holder).branchesOf(holder)
	listed := schemactx.Memoize(loweringContext, listedBy{declarer}, func() map[*schemaast.Schema]bool {
		set := make(map[*schemaast.Schema]bool, len(branches))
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
// declarer declares sits with, declarer itself or an allOf entry writing no
// discriminator of its own, and nil for a hierarchy's base.
func unionOfDiscriminator(loweringContext schemactx.Context, declarer *schemaast.Schema) *schemaast.Schema {
	if declaresUnion(declarer) {
		return declarer
	}
	loweredUnion, ok := readConjunction(loweringContext, declarer).loweredUnion()
	if !ok || loweredUnion.holder.Discriminator() != nil {
		return nil
	}
	return loweredUnion.holder
}

// composedByOf keys what composedByBranch read of one schema and the union
// beside it.
type composedByOf struct {
	schema, holder *schemaast.Schema
}

// composedByBranch reports whether a branch of the union unionSite lowers
// composes schema through allOf at any depth, so that schema's discriminator
// routes to a subtype of it: schema is then the base of a hierarchy, which a
// union of its subtypes would no longer be
// (docs/compilers/openapi.md#union-beside-structure). Every reader of the
// position asks, so it is read once a run.
func composedByBranch(loweringContext schemactx.Context, schema, holder *schemaast.Schema) bool {
	discriminator := schema.Discriminator()
	if discriminator == nil {
		return false
	}
	return schemactx.Memoize(loweringContext, composedByOf{schema, holder}, func() bool {
		branches := loweredKeyword(loweringContext, schema, holder).branchesOf(holder)
		return slices.ContainsFunc(branches, func(branch schemaast.Subschema) bool {
			schemaStatement := loweringContext.Statements().Subschema(branch)
			target := schemaStatement.Schema
			if schemaStatement.Ref != nil {
				target = refBranchTarget(loweringContext, schemaStatement)
			}
			return stated(target) && slices.ContainsFunc(slices.Concat(ancestorLevels(loweringContext, target)...),
				func(a *schemaast.Schema) bool {
					return modelDiscriminator(loweringContext, a).discriminator == discriminator
				})
		})
	})
}

// deferDiscriminatorBesideUnion marks the discriminator schema writes beside
// the union holder writes, which the model typeDef holds, so the run's
// settlement of model discriminators routes the components that union's
// branches name by their names. A rest lowered to anything else holds none:
// its discriminator was kept unread where the rest was.
func deferDiscriminatorBesideUnion(loweringContext schemactx.Context, schema, holder *schemaast.Schema, typeDef ir.TypeDef) {
	if isKind(typeDef, ir.KindModel) {
		modelDiscriminatorsOf(loweringContext).besideKeptUnion(loweringContext, typeDef.Common().ID, schema, holder)
	}
}

// namedBranches returns the components named by $ref among the branches of
// the union holder chooses at the position schema, each once in branch order:
// the types a discriminator routes to by name. It reaches any other branch only
// through its mapping.
func namedBranches(loweringContext schemactx.Context, schema, holder *schemaast.Schema) []namedBranch {
	scope := loweringContext.RefScope()
	key := loweredKeyword(loweringContext, schema, holder)
	branches := key.branchesOf(holder)
	var named []namedBranch
	for i, branch := range branches {
		name, id, ok := componentNamed(scope, referenceOf(loweringContext, loweringContext.Statements().Subschema(branch)))
		if ok && !slices.ContainsFunc(named, func(entry namedBranch) bool { return entry.id == id }) {
			named = append(named, namedBranch{name: name, id: id, at: key.branchAt(holder.At.Pointer, i)})
		}
	}
	return named
}

// componentNamed returns the source component the union branch, its reference
// (referenceOf) or nil, names by $ref, by name and by ID: the route OpenAPI's
// implicit mapping takes to it.
func componentNamed(scope refmodel.Scope, branch *schemaast.NormalizedSchema) (string, ir.TypeID, bool) {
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
// unionSite lowers, the route OpenAPI implies to each variant, unless another
// branch names it too or an entry spells it. A variant an entry routes under
// another key takes it decode-only, as its conjunct takes its tag from the
// Mapping alone. Nothing is written where a nil Mapping, read as type names
// (docs/ir/models.md#discriminator), says them already.
func spellImplicitRoutes(loweringContext schemactx.Context, unionSite loweredUnionSite, union *ir.Union, pointer jsontext.Pointer) []ir.Diagnostic {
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
		// An unnamed route writes nothing: count leaves it out only incidentally.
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

// typesAreNamed reports whether each variant, routes holding the route to each
// in order, is the component its branch names, so its type's name is its route
// and no other variant's type name is read as one.
func typesAreNamed(routes []implicitRoute, variants []ir.Variant) bool {
	for i, implicitRoute := range routes {
		if !implicitRoute.named || implicitRoute.component != variants[i].Type.Target {
			return false
		}
	}
	return true
}

// implicitRoutes returns the implicit route to each branch of the union
// unionSite that is a variant, in branch order: one per variant.
func implicitRoutes(loweringContext schemactx.Context, unionSite loweredUnionSite) []implicitRoute {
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
func discriminatorFactsCount(loweringContext schemactx.Context) *int {
	return schemactx.Memoize(loweringContext, discriminatorFactsBuilt{}, func() *int { return new(int) })
}

// ancestorStepsTaken keys the count of composition edges the climb to
// discriminated ancestors followed.
type ancestorStepsTaken struct{}

// ancestorStepCount returns how many composition edges the climb to each
// schema's discriminated ancestors followed in the run, which only the tests
// read.
func ancestorStepCount(loweringContext schemactx.Context) *int {
	return schemactx.Memoize(loweringContext, ancestorStepsTaken{}, func() *int { return new(int) })
}
