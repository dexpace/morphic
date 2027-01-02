// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// maxUnevaluatedScope bounds the schemas an unevaluated keyword's scope is read
// across, and the oneOf branches read for exclusive tags; a scope past it is
// read as meeting an untyped evaluator, so the keyword is kept as written.
const maxUnevaluatedScope = 256

// maxOneOfExclusiveSteps bounds the total pair, tag, and value comparison steps
// across oneOfExclusive so wide tag maps or large enum sets stay bounded.
const maxOneOfExclusiveSteps = 1 << 16

// unevaluatedScopeKey keys the run's reading of the scope of the unevaluated
// keywords a schema writes (unevaluatedScopeOf).
type unevaluatedScopeKey struct{ schema *schemaast.Schema }

// oneOfExclusiveKey keys the run's memoized exclusivity check for a schema's
// oneOf branches (oneOfExclusive).
type oneOfExclusiveKey struct{ schema *schemaast.Schema }

// requiredTagsKey keys the run's memoized required tag sets for a branch schema
// (requiredTags).
type requiredTagsKey struct{ schema *schemaast.Schema }

// requiredTag holds one required const or enum property and its admitted value
// keys for deterministic comparison order in tagsApart.
type requiredTag struct {
	name   string
	values map[string]kindSet
}

// branchRequiredTags holds a branch's required const/enum tags both sorted by
// (len(values), name) for deterministic iteration and indexed by name for O(1)
// lookup.
type branchRequiredTags struct {
	ordered []requiredTag
	byName  map[string]map[string]kindSet
}

// unevaluatedScope is the scope of the unevaluated keywords a schema writes,
// beside it and through each composition.
type unevaluatedScope struct {
	// typed says every evaluator reached is one the IR types; an if, a
	// dependentSchemas, a contains, an anyOf or an overlapping oneOf evaluates
	// locations it does not, so the keyword is kept verbatim
	// (docs/compilers/openapi.md#validation-only).
	typed bool
	// pastTheFlattening says a schema reached evaluates members a catch-all
	// beyond the flattening would read too (evaluatesPastTheFlattening).
	pastTheFlattening bool
}

// unevaluatedScopeOf returns the scope of schema's unevaluated keywords, read
// once a run.
func unevaluatedScopeOf(loweringContext schemactx.Context, schema *schemaast.Schema) unevaluatedScope {
	return schemactx.Memoize(loweringContext, unevaluatedScopeKey{schema}, func() unevaluatedScope {
		return readUnevaluatedScope(loweringContext, schema)
	})
}

// readUnevaluatedScope walks what the composition brings, each schema once, the
// first way it is reached, within maxUnevaluatedScope.
func readUnevaluatedScope(loweringContext schemactx.Context, schema *schemaast.Schema) unevaluatedScope {
	var out unevaluatedScope
	seen := map[*schemaast.Schema]bool{schema: true}
	queue := []composedReach{{schema: schema}}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		if writesUntypedEvaluator(loweringContext, at) {
			return unevaluatedScope{}
		}
		out.pastTheFlattening = out.pastTheFlattening || at.schema != schema && at.evaluatesPastTheFlattening()
		for _, next := range at.brought(loweringContext) {
			if seen[next.schema] {
				continue
			}
			if len(seen) == maxUnevaluatedScope {
				return unevaluatedScope{}
			}
			seen[next.schema] = true
			queue = append(queue, next)
		}
	}
	out.typed = true
	return out
}

// writesUntypedEvaluator reports whether the schema reached writes an evaluator
// of locations the IR does not type: besides those unevaluatedScope.typed
// names, a dynamic reference expanding nowhere the walk reads, whose target it
// cannot see, or an allOf a cut read or the flattening depth keeps whole.
func writesUntypedEvaluator(loweringContext schemactx.Context, reached composedReach) bool {
	schema := reached.schema
	if hasKey(schema, "if") || hasKey(schema, "dependentSchemas") || hasKey(schema, "contains") {
		return true
	}
	if declaresDynamicRef(schema) && loweringContext.Statements().Read(schema).Ref == nil {
		if _, expanded := reached.expansion(loweringContext); !expanded {
			return true
		}
	}
	if len(schema.AllOf) > 0 {
		decision := decisionOf(loweringContext, schema)
		if _, keepsWhole := decision.(refinedKeepingAllOfWholeDecision); keepsWhole || decisionCutBy(decision) != "" {
			return true
		}
	}
	choice := schema.ChoiceKeywords()
	return len(choice.AnyOf) > 0 || len(choice.OneOf) > 0 && !oneOfExclusive(loweringContext, schema)
}

// oneOfExclusive reports whether schema's oneOf branches exclude each other:
// each pair requires one property whose const or enum tags share no value. A
// discriminator alone does not, as every branch is still validated; more
// branches than maxUnevaluatedScope, or comparisons exceeding
// maxOneOfExclusiveSteps, read as overlapping.
func oneOfExclusive(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	return schemactx.Memoize(loweringContext, oneOfExclusiveKey{schema}, func() bool {
		branches := schema.ChoiceKeywords().OneOf
		if len(branches) > maxUnevaluatedScope {
			return false
		}
		tags := make([]branchRequiredTags, len(branches))
		for i, branch := range branches {
			branchNode, _ := branchSchema(loweringContext, branch)
			tags[i] = requiredTags(loweringContext, branchNode)
		}
		steps := budget.New(budget.AtMost(maxOneOfExclusiveSteps))
		for i := range tags {
			for j := i + 1; j < len(tags); j++ {
				if !tagsApart(tags[i], tags[j], &steps) {
					return false
				}
			}
		}
		return true
	})
}

// branchSchema returns the schema a union branch writes, or the one its chain
// of bare references lands on within maxUnevaluatedScope hops, nil for none,
// and whether a reference brought it.
func branchSchema(loweringContext schemactx.Context, branch schemaast.Subschema) (*schemaast.Schema, bool) {
	schemaStatement := loweringContext.Statements().Subschema(branch)
	if schemaStatement.Ref == nil {
		return schemaStatement.Schema, false
	}
	for range maxUnevaluatedScope {
		target, _ := declaredOf(loweringContext, schemaStatement)
		if target == nil {
			return nil, true
		}
		if !writesItsReferenceAlone(target) {
			return target.Schema, true
		}
		schemaStatement = target
	}
	return nil, true
}

// writesItsReferenceAlone reports whether schemaStatement is a reference its
// schema writes nothing beside, so what it names is what the reference
// lands on.
func writesItsReferenceAlone(schemaStatement *schemaast.NormalizedSchema) bool {
	return schemaStatement.Ref != nil && stated(schemaStatement.Schema) && !slices.ContainsFunc(schemaStatement.Keys, func(key schemaast.Key) bool { return key.Name != refKeyword(schemaStatement) })
}

// requiredTags returns, for each property schema requires whose own schema
// writes a const or an enum every reading converts, the values it admits in
// canonical (len(values), name) order and by name (memberSetOf), memoized per
// schema for the run.
func requiredTags(loweringContext schemactx.Context, schema *schemaast.Schema) branchRequiredTags {
	if !stated(schema) {
		return branchRequiredTags{}
	}
	return schemactx.Memoize(loweringContext, requiredTagsKey{schema}, func() branchRequiredTags {
		return readRequiredTags(loweringContext, schema)
	})
}

// readRequiredTags extracts the required const/enum property tag sets for a
// stated schema, ordered once by (len(values), name) so narrow const tags are
// checked before wide enums deterministically.
func readRequiredTags(loweringContext schemactx.Context, schema *schemaast.Schema) branchRequiredTags {
	object := schema.ObjectKeywords()
	if len(object.Required) == 0 {
		return branchRequiredTags{}
	}
	required := make(map[string]bool, len(object.Required))
	for _, name := range object.Required {
		required[name] = true
	}
	byName := map[string]map[string]kindSet{}
	for _, property := range object.Properties {
		if !required[property.Name] {
			continue
		}
		tag := loweringContext.Statements().Subschema(property).Schema
		if !stated(tag) {
			continue
		}
		key, members := valueSetOf{tag, "enum"}, tag.Enum()
		if constant := tag.Const(); constant != nil {
			key, members = valueSetOf{tag, "const"}, []*yaml.Node{constant}
		}
		if set := memberSetOf(loweringContext, key, members); len(members) > 0 && !set.unread {
			byName[property.Name] = set.values
		}
	}
	ordered := make([]requiredTag, 0, len(byName))
	for name, values := range byName {
		ordered = append(ordered, requiredTag{name: name, values: values})
	}
	slices.SortFunc(ordered, compareRequiredTag)
	return branchRequiredTags{ordered: ordered, byName: byName}
}

// compareRequiredTag orders tags by value-set size ascending, then property
// name ascending.
func compareRequiredTag(a, b requiredTag) int {
	return cmp.Or(cmp.Compare(len(a.values), len(b.values)), cmp.Compare(a.name, b.name))
}

// compareTagLists orders two sorted tag lists by length ascending, breaking
// equal-length ties lexicographically on compareRequiredTag.
func compareTagLists(left, right []requiredTag) int {
	if order := cmp.Compare(len(left), len(right)); order != 0 {
		return order
	}
	return slices.CompareFunc(left, right, compareRequiredTag)
}

// tagsApart reports whether two branches' tags (requiredTags) hold one
// property whose values share none, spending comparison steps against steps and
// returning false on exhaustion. Iteration order is symmetric between left and
// right.
func tagsApart(left, right branchRequiredTags, steps *budget.Counter) bool {
	if compareTagLists(left.ordered, right.ordered) > 0 {
		left, right = right, left
	}
	for _, tag := range left.ordered {
		other, both := right.byName[tag.name]
		charge := 1
		if both {
			charge = min(len(tag.values), len(other))
		}
		if !steps.Spend(charge) {
			return false
		}
		if both && !valuesShareMember(tag.values, other) {
			return true
		}
	}
	return false
}

// valuesShareMember reports whether a and b contain at least one common value
// key, iterating the smaller map.
func valuesShareMember(a, b map[string]kindSet) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	for value := range a {
		if _, in := b[value]; in {
			return true
		}
	}
	return false
}

// closesAfterComposition reports whether schema's live `unevaluatedProperties:
// false` closes its model once composition is resolved, every evaluator it
// reaches being typed.
func closesAfterComposition(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	return unmodeled.ClosesAfterComposition(schema) && unevaluatedScopeOf(loweringContext, schema).typed
}

// unevaluatedTyped says which of schema's unevaluated keywords built, the node
// it lowered to, holds, so its entry keeps neither.
func unevaluatedTyped(loweringContext schemactx.Context, schema *schemaast.Schema, built builtPosition) unmodeled.LoweredUnevaluated {
	_, model := built.node.(*ir.Model)
	_, list := built.node.(*ir.List)
	_, tuple := built.node.(*ir.Tuple)
	return unmodeled.LoweredUnevaluated{
		Closure:  closureTyped(loweringContext, schema, built),
		CatchAll: model && catchAllTyped(loweringContext, schema),
		Items:    (list || tuple) && unevaluatedItemsTyped(loweringContext, schema),
	}
}

// unevaluatedItemsTyped reports whether the array schema writes lowers its
// unevaluatedItems as the elements past its prefixItems. An items beside it
// evaluates every element and leaves it saying nothing, and one reached through
// a composition is kept, as at the base.
func unevaluatedItemsTyped(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	array := schema.ArrayKeywords()
	if _, listed := listedItems(schema); listed || array.UnevaluatedItems.SchemaValueForm() == schemaast.FormAbsent ||
		array.Items.SchemaValueForm() != schemaast.FormAbsent || len(effectiveTypes(schema)) > 1 {
		return false
	}
	return len(loweringContext.Statements().Read(schema).Entries) == 0 && unevaluatedScopeOf(loweringContext, schema).typed
}

// elementsPast returns the schema typing the array's elements past its
// prefixItems, and its keyword: unevaluatedItems where that is typed
// (unevaluatedItemsTyped), else items.
func elementsPast(loweringContext schemactx.Context, schema *schemaast.Schema) (schemaast.Subschema, string) {
	if unevaluatedItemsTyped(loweringContext, schema) {
		return schema.ArrayKeywords().UnevaluatedItems, "unevaluatedItems"
	}
	return itemsSchema(schema), "items"
}

// catchAllTyped reports whether the model schema lowers to holds its
// unevaluatedProperties schema as its catch-all. An additionalProperties beside
// it leaves it saying nothing, and an evaluator reached past the flattening
// (composedReach.evaluatesPastTheFlattening) reads members the model's own
// catch-all does not. The false form is the closure's.
func catchAllTyped(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	form := schema.ObjectKeywords().UnevaluatedProperties.SchemaValueForm()
	if form == schemaast.FormAbsent || form.IsFalseSchema() || schema.ObjectKeywords().AdditionalProperties.SchemaValueForm() != schemaast.FormAbsent {
		return false
	}
	scope := unevaluatedScopeOf(loweringContext, schema)
	return scope.typed && !scope.pastTheFlattening
}

// composedReach is a schema a composition brings, whether a $ref on the way
// brought it, which the model composes rather than flattens, and whether it
// is an allOf entry beside another conjunct, where no position
// expands a dynamic reference it writes (entryAdmissionIn).
type composedReach struct {
	schema     *schemaast.Schema
	composed   bool
	entryApart bool
}

// expansion returns the statement the dynamic reference r's schema writes
// expands to where r is reached, as its $ref twin lands (dynamicExpansionOf),
// and false where it expands to none; an entry apart expands read alone.
func (r composedReach) expansion(loweringContext schemactx.Context) (*schemaast.NormalizedSchema, bool) {
	if r.entryApart {
		return nil, false
	}
	at, expanded := dynamicExpansionOf(loweringContext, loweringContext.Statements().Read(r.schema))
	if !expanded {
		return nil, false
	}
	return loweringContext.Statements().At(at), true
}

// target returns the statement r's own reference lands on: its $ref's first
// hop (declaredOf), else where a dynamic reference it writes expands to
// (expansion); nil for none.
func (r composedReach) target(loweringContext schemactx.Context) *schemaast.NormalizedSchema {
	if target, _ := declaredOf(loweringContext, loweringContext.Statements().Read(r.schema)); target != nil {
		return target
	}
	expanded, _ := r.expansion(loweringContext)
	return expanded
}

// evaluatesPastTheFlattening reports whether the schema r reaches evaluates
// members a catch-all beyond the flattening would read too, as an
// additionalProperties or an unevaluatedProperties evaluates every member its
// own schema leaves.
func (r composedReach) evaluatesPastTheFlattening() bool {
	object := r.schema.ObjectKeywords()
	if object.AdditionalProperties.SchemaValueForm() != schemaast.FormAbsent ||
		object.UnevaluatedProperties.SchemaValueForm() != schemaast.FormAbsent {
		return true
	}
	return r.composed && (len(object.PatternProperties) > 0 || unmodeled.ClosesAfterComposition(r.schema))
}

// brought returns the stated schemas r brings, each evaluating the instance
// too: what its reference lands on, its conjuncts and its oneOf branches, each
// composed where r is or a reference brings it.
func (r composedReach) brought(loweringContext schemactx.Context) []composedReach {
	var out []composedReach
	if target := r.target(loweringContext); target != nil && stated(target.Schema) {
		out = append(out, composedReach{schema: target.Schema, composed: true})
	}
	for _, branch := range r.schema.ChoiceKeywords().OneOf {
		if next, viaRef := branchSchema(loweringContext, branch); stated(next) {
			out = append(out, composedReach{schema: next, composed: r.composed || viaRef})
		}
	}
	for _, conjunct := range loweringContext.Statements().Read(r.schema).Entries {
		next := conjunct.Schema
		if conjunct.Ref != nil {
			next = nil
			if target, _ := declaredOf(loweringContext, loweringContext.Statements().Read(conjunct.Schema)); target != nil {
				next = target.Schema
			}
		}
		if stated(next) {
			apart := conjunct.Ref == nil && !endsInPlaceChain(loweringContext, r.schema, next)
			out = append(out, composedReach{schema: next, composed: r.composed || conjunct.Ref != nil, entryApart: apart})
		}
	}
	return out
}

// typeUnevaluatedCatchAll gives model, which schema written at pointer lowers
// to, its unevaluatedProperties schema as the catch-all typing every member
// its flattening declares none for (catchAllTyped), beside the patterns it
// holds.
func typeUnevaluatedCatchAll(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, model *ir.Model, schema *schemaast.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	if !catchAllTyped(loweringContext, schema) {
		return nil
	}
	ref, diags := LowerTypeRef(loweringContext, types, depth, loweringContext.Statements().Subschema(schema.ObjectKeywords().UnevaluatedProperties), jsonpointer.Append(pointer, "unevaluatedProperties"))
	if model.AdditionalProperties == nil {
		model.AdditionalProperties = &ir.AdditionalProperties{}
	}
	model.AdditionalProperties.Value = &ref
	return diags
}
