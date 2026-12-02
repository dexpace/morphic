// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// maxUnevaluatedScope bounds how many schemas the scope of an unevaluated
// keyword is read across, and how many branches a oneOf it reaches is read
// for exclusive tags: a scope past it is read as meeting an evaluator the IR
// does not type, so the keyword is kept as written.
const maxUnevaluatedScope = 256

// unevaluatedScopeKey keys the run's reading of the scope of the unevaluated
// keywords a schema writes (unevaluatedScopeOf).
type unevaluatedScopeKey struct{ schema *statement.Schema }

// unevaluatedScope is the scope of the unevaluated keywords a schema writes,
// beside it and through each composition.
type unevaluatedScope struct {
	// typed says every evaluator reached is one the IR types.
	typed bool
	// pastTheFlattening says a schema reached evaluates members a catch-all
	// beyond the flattening would read too (evaluatesPastTheFlattening).
	pastTheFlattening bool
}

// typesUnevaluatedCatchAll reports whether every evaluator an unevaluated
// keyword schema writes reaches, beside it and through each composition, is
// one the IR types: own properties, patternProperties, a catch-all, items and
// prefixItems, every schema an allOf entry brings, inline or through a $ref,
// transitively, and a oneOf whose branches require disjoint const or enum
// tags. An if, a dependentSchemas, a contains or an anyOf it reaches, or a
// oneOf whose branches may overlap, evaluates locations the IR does not
// type, so the keyword is kept verbatim
// (docs/compilers/openapi.md#validation-only).
func typesUnevaluatedCatchAll(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return unevaluatedScopeOf(loweringContext, schema).typed
}

// unevaluatedScopeOf returns the scope of schema's unevaluated keywords, read
// once a run.
func unevaluatedScopeOf(loweringContext lowering.Ctx, schema *statement.Schema) unevaluatedScope {
	return lowering.ReadOncePerRun(loweringContext, unevaluatedScopeKey{schema}, func() unevaluatedScope {
		return readUnevaluatedScope(loweringContext, schema)
	})
}

// readUnevaluatedScope reads what unevaluatedScopeOf remembers, each schema
// the composition brings once, the first way it is reached, its walk bounded
// by maxUnevaluatedScope.
func readUnevaluatedScope(loweringContext lowering.Ctx, schema *statement.Schema) unevaluatedScope {
	var out unevaluatedScope
	seen := map[*statement.Schema]bool{schema: true}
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

// writesUntypedEvaluator reports whether the schema reached writes an
// evaluator of locations the IR does not type into the node an unevaluated
// keyword reads over: an if, a dependentSchemas, a contains, an anyOf, a oneOf
// whose branches may overlap (oneOfExclusive), a dynamic reference the
// bindings read as no $ref and that expands nowhere the walk reads it
// (composedReach.expansion), whose target it cannot see, or an allOf whose
// entries a cut read or the flattening depth keeps whole, unread.
func writesUntypedEvaluator(loweringContext lowering.Ctx, reached composedReach) bool {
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
		if decision := decisionOf(loweringContext, schema); decision.outcome == decisionRefinesKeepingAllOfWhole || decision.refinement.cutBy != "" {
			return true
		}
	}
	choice := schema.ChoiceKeywords()
	return len(choice.AnyOf) > 0 || len(choice.OneOf) > 0 && !oneOfExclusive(loweringContext, choice.OneOf)
}

// oneOfExclusive reports whether the branches of a oneOf exclude each other
// whatever an unevaluated keyword beside them says: each pair requires one
// property whose const or enum tags share no value. A discriminator alone
// does not, since every branch is still validated. More branches than
// maxUnevaluatedScope are read as overlapping.
func oneOfExclusive(loweringContext lowering.Ctx, branches []statement.Subschema) bool {
	if len(branches) > maxUnevaluatedScope {
		return false
	}
	tags := make([]map[string]map[string]kindSet, len(branches))
	for i, branch := range branches {
		schema, _ := branchSchema(loweringContext, branch)
		tags[i] = requiredTags(loweringContext, schema)
	}
	for i := range tags {
		for j := i + 1; j < len(tags); j++ {
			if !tagsApart(tags[i], tags[j]) {
				return false
			}
		}
	}
	return true
}

// branchSchema returns the schema a union branch writes, or the one its chain
// of references lands on, read through each schema writing its reference
// alone up to maxUnevaluatedScope of them, nil for none; and whether a
// reference brought it.
func branchSchema(loweringContext lowering.Ctx, branch statement.Subschema) (*statement.Schema, bool) {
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
func writesItsReferenceAlone(schemaStatement *statement.Statement) bool {
	return schemaStatement.Ref != nil && stated(schemaStatement.Schema) && !slices.ContainsFunc(schemaStatement.Keys, func(key statement.Key) bool { return key.Name != refKeyword(schemaStatement) })
}

// requiredTags returns, for each property schema requires whose own schema
// writes a const or an enum every reading converts, the values it admits, by
// key (memberSetOf).
func requiredTags(loweringContext lowering.Ctx, schema *statement.Schema) map[string]map[string]kindSet {
	if !stated(schema) {
		return nil
	}
	object := schema.ObjectKeywords()
	out := map[string]map[string]kindSet{}
	for _, property := range object.Properties {
		if !slices.Contains(object.Required, property.Name) {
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
			out[property.Name] = set.values
		}
	}
	return out
}

// tagsApart reports whether two branches' tags (requiredTags) hold one
// property whose values share none.
func tagsApart(a, b map[string]map[string]kindSet) bool {
	for name, values := range a {
		other, both := b[name]
		if !both {
			continue
		}
		shared := false
		for value := range values {
			if _, in := other[value]; in {
				shared = true
				break
			}
		}
		if !shared {
			return true
		}
	}
	return false
}

// closesAfterComposition reports whether schema's `unevaluatedProperties:
// false` closes its model once composition is resolved: the keyword is live
// (annotation.ClosesAfterComposition), and every evaluator it reaches is one
// the IR types (typesUnevaluatedCatchAll).
func closesAfterComposition(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return annotation.ClosesAfterComposition(schema) && typesUnevaluatedCatchAll(loweringContext, schema)
}

// unevaluatedTyped says which of schema's unevaluated keywords built, the node
// it lowered to, holds, so its entry keeps neither: the closure as a model's
// openness (closureTyped), a schema as a model's catch-all
// (catchAllTyped), and unevaluatedItems as a List's or a Tuple's elements past
// its prefix (unevaluatedItemsTyped).
func unevaluatedTyped(loweringContext lowering.Ctx, schema *statement.Schema, built builtPosition) annotation.Typed {
	_, model := built.node.(*ir.Model)
	_, list := built.node.(*ir.List)
	_, tuple := built.node.(*ir.Tuple)
	return annotation.Typed{
		Closure:  closureTyped(loweringContext, schema, built),
		CatchAll: model && catchAllTyped(loweringContext, schema),
		Items:    (list || tuple) && unevaluatedItemsTyped(loweringContext, schema),
	}
}

// unevaluatedItemsTyped reports whether the array schema writes lowers its
// unevaluatedItems as the elements past its prefixItems, or past none: no
// items beside it, which would evaluate each and leave it saying nothing, no
// composition it reaches through, which is kept as at the base, one type, and
// no evaluator it reaches the IR does not type (typesUnevaluatedCatchAll).
func unevaluatedItemsTyped(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	array := schema.ArrayKeywords()
	if _, listed := listedItems(schema); listed || array.UnevaluatedItems.SchemaValueForm() == statement.Unwritten ||
		array.Items.SchemaValueForm() != statement.Unwritten || len(effectiveTypes(schema)) > 1 {
		return false
	}
	return len(loweringContext.Statements().Read(schema).Entries) == 0 && typesUnevaluatedCatchAll(loweringContext, schema)
}

// elementsPast returns the schema typing the elements of the array schema
// writes past its prefixItems, or past none, and the keyword it is written
// under: its unevaluatedItems where that is typed (unevaluatedItemsTyped),
// else its items.
func elementsPast(loweringContext lowering.Ctx, schema *statement.Schema) (statement.Subschema, string) {
	if unevaluatedItemsTyped(loweringContext, schema) {
		return schema.ArrayKeywords().UnevaluatedItems, "unevaluatedItems"
	}
	return itemsSchema(schema), "items"
}

// catchAllTyped reports whether the model schema lowers to holds its
// unevaluatedProperties schema as its catch-all: no additionalProperties beside
// it, which leaves it saying nothing, and every evaluator it reaches one
// the IR types, none of them evaluating members past the flattening: an
// additionalProperties or an unevaluatedProperties anywhere it reaches, which
// evaluates every member its own schema leaves, and, through a $ref, a
// patternProperties or a closure after composition, which the composed model
// holds and its own catch-all does not read past. An inline entry the node
// flattens is its own, its patterns the model's. The false form is the
// closure's.
func catchAllTyped(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	form := schema.ObjectKeywords().UnevaluatedProperties.SchemaValueForm()
	if form == statement.Unwritten || form.ReadsFalse() || schema.ObjectKeywords().AdditionalProperties.SchemaValueForm() != statement.Unwritten {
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
	schema     *statement.Schema
	composed   bool
	entryApart bool
}

// expansion returns the statement a dynamic reference r's schema writes, which
// the bindings read as no $ref, expands to where r is reached, as its $ref
// twin lands: anywhere but as an entry apart, where it expands read alone
// (dynamicExpansionOf); and false where it expands to none.
func (r composedReach) expansion(loweringContext lowering.Ctx) (*statement.Statement, bool) {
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
func (r composedReach) target(loweringContext lowering.Ctx) *statement.Statement {
	if target, _ := declaredOf(loweringContext, loweringContext.Statements().Read(r.schema)); target != nil {
		return target
	}
	expanded, _ := r.expansion(loweringContext)
	return expanded
}

// evaluatesPastTheFlattening reports whether the schema r reaches evaluates
// members a catch-all beyond the flattening would read too: an
// additionalProperties or an unevaluatedProperties, each evaluating every
// member its own schema leaves, and, composed, a patternProperties or a
// closure after composition.
func (r composedReach) evaluatesPastTheFlattening() bool {
	object := r.schema.ObjectKeywords()
	if object.AdditionalProperties.SchemaValueForm() != statement.Unwritten ||
		object.UnevaluatedProperties.SchemaValueForm() != statement.Unwritten {
		return true
	}
	return r.composed && (len(object.PatternProperties) > 0 || annotation.ClosesAfterComposition(r.schema))
}

// brought returns the stated schemas r brings, each composed where r is or a
// reference brings it: what r's own reference lands on (target), its
// conjuncts and the branches of its oneOf, each of which evaluates the
// instance too.
func (r composedReach) brought(loweringContext lowering.Ctx) []composedReach {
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
func typeUnevaluatedCatchAll(loweringContext lowering.Ctx, types *compile.Types, depth int, model *ir.Model, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	if !catchAllTyped(loweringContext, schema) {
		return nil
	}
	ref, diags := Ref(loweringContext, types, depth, loweringContext.Statements().Subschema(schema.ObjectKeywords().UnevaluatedProperties), pointer+ids.Ptr("unevaluatedProperties"))
	if model.AdditionalProperties == nil {
		model.AdditionalProperties = &ir.AdditionalProperties{}
	}
	model.AdditionalProperties.Value = &ref
	return diags
}
