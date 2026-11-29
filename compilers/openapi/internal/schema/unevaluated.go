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

// maxUnevaluatedReach bounds how many schemas the reach of an unevaluated
// keyword is read across, and how many branches a oneOf it reaches is read
// for exclusive tags: a reach past it is read as meeting an evaluator the IR
// does not type, so the keyword is kept as written.
const maxUnevaluatedReach = 256

// unevaluatedReachKey keys the run's reading of the reach of the unevaluated
// keywords a schema writes (typesUnevaluatedCatchAll).
type unevaluatedReachKey struct{ schema *statement.Schema }

// typesUnevaluatedCatchAll reports whether every evaluator an unevaluated
// keyword schema writes reaches, beside it and through each composition, is
// one the IR types: own properties, patternProperties, a catch-all, items and
// prefixItems, every schema an allOf entry brings, inline or through a $ref,
// transitively, and a oneOf whose branches require disjoint const or enum
// tags. An if, a dependentSchemas, a contains or an anyOf it reaches, or a
// oneOf whose branches may overlap, evaluates locations the IR does not
// type, so the keyword is kept verbatim (docs/compilers/openapi.md#validation-only).
// It is read once a run.
func typesUnevaluatedCatchAll(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return lowering.ReadOncePerRun(loweringContext, unevaluatedReachKey{schema}, func() bool {
		return readUnevaluatedReach(loweringContext, schema)
	})
}

// readUnevaluatedReach reads what typesUnevaluatedCatchAll remembers, each
// schema the composition brings once, its walk bounded by
// maxUnevaluatedReach.
func readUnevaluatedReach(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	seen := map[*statement.Schema]bool{schema: true}
	queue := []*statement.Schema{schema}
	for len(queue) > 0 {
		reached := queue[0]
		queue = queue[1:]
		if writesUntypedEvaluator(loweringContext, reached) {
			return false
		}
		for _, brought := range broughtSchemas(loweringContext, reached) {
			if seen[brought] {
				continue
			}
			if len(seen) == maxUnevaluatedReach {
				return false
			}
			seen[brought] = true
			queue = append(queue, brought)
		}
	}
	return true
}

// writesUntypedEvaluator reports whether schema writes an evaluator of
// locations the IR does not type into the node an unevaluated keyword reads
// over: an if, a dependentSchemas, a contains, an anyOf, or a oneOf whose
// branches may overlap (oneOfExclusive).
func writesUntypedEvaluator(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	if !stated(schema) {
		return false
	}
	if hasKey(schema, "if") || hasKey(schema, "dependentSchemas") || hasKey(schema, "contains") {
		return true
	}
	choice := schema.ChoiceKeywords()
	return len(choice.AnyOf) > 0 || len(choice.OneOf) > 0 && !oneOfExclusive(loweringContext, choice.OneOf)
}

// broughtSchemas returns the schemas schema's conjuncts bring: each inline
// allOf entry, and what the $ref it writes beside its keywords, or a $ref
// entry, lands on, none for one landing on no schema.
func broughtSchemas(loweringContext lowering.Ctx, schema *statement.Schema) []*statement.Schema {
	if !stated(schema) {
		return nil
	}
	var out []*statement.Schema
	for _, conjunct := range loweringContext.Statements().Read(schema).Entries {
		if conjunct.Schema == nil {
			continue
		}
		if conjunct.Ref == nil {
			out = append(out, conjunct.Schema)
			continue
		}
		if target, _ := declaredOf(loweringContext, loweringContext.Statements().Read(conjunct.Schema)); target != nil && target.Schema != nil {
			out = append(out, target.Schema)
		}
	}
	return out
}

// oneOfExclusive reports whether the branches of a oneOf exclude each other
// whatever an unevaluated keyword beside them says: each pair requires one
// property whose const or enum tags share no value. A discriminator alone
// does not, since every branch is still validated. More branches than
// maxUnevaluatedReach are read as overlapping.
func oneOfExclusive(loweringContext lowering.Ctx, branches []statement.Subschema) bool {
	if len(branches) > maxUnevaluatedReach {
		return false
	}
	tags := make([]map[string]map[string]kindSet, len(branches))
	for i, branch := range branches {
		tags[i] = requiredTags(loweringContext, branchSchema(loweringContext, branch))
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

// branchSchema returns the schema a union branch writes, or the one its $ref
// lands on, nil for none.
func branchSchema(loweringContext lowering.Ctx, branch statement.Subschema) *statement.Schema {
	st := loweringContext.Statements().Subschema(branch)
	if st.Ref == nil {
		return st.Schema
	}
	if target, _ := declaredOf(loweringContext, st); target != nil {
		return target.Schema
	}
	return nil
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
// items beside it, which would evaluate each and leave it inert, no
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
// unevaluatedProperties schema as its catch-all: no additionalProperties
// beside it, which would leave it inert, no evaluator it reaches the IR does
// not type (typesUnevaluatedCatchAll), and none the flattening holds no member
// of (reachesComposedCatchAll). The false form is the closure's.
func catchAllTyped(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	form := schema.ObjectKeywords().UnevaluatedProperties.SchemaValueForm()
	if form == statement.Unwritten || form.ReadsFalse() || schema.ObjectKeywords().AdditionalProperties.SchemaValueForm() != statement.Unwritten {
		return false
	}
	return typesUnevaluatedCatchAll(loweringContext, schema) && !reachesComposedCatchAll(loweringContext, schema)
}

// reachesComposedCatchAll reports whether a schema schema's composition brings
// evaluates members the model's catch-all would read beyond: an
// additionalProperties anywhere it reaches, which evaluates every member, and,
// through a $ref, a patternProperties or a closure after composition, which
// the composed model holds and its own catch-all does not read past. An
// inline entry the node flattens is its own, its patterns the model's.
func reachesComposedCatchAll(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	seen := map[*statement.Schema]bool{schema: true}
	queue := []composedReach{{schema: schema}}
	for len(queue) > 0 {
		at := queue[0]
		queue = queue[1:]
		if at.schema != schema && at.evaluatesPastTheFlattening() {
			return true
		}
		for _, next := range at.brought(loweringContext) {
			if seen[next.schema] {
				continue
			}
			if len(seen) == maxUnevaluatedReach {
				return true
			}
			seen[next.schema] = true
			queue = append(queue, next)
		}
	}
	return false
}

// composedReach is a schema a composition brings, and whether a $ref on the
// way brought it, which the model composes rather than flattens.
type composedReach struct {
	schema   *statement.Schema
	composed bool
}

// evaluatesPastTheFlattening reports whether the schema r reaches evaluates
// members a catch-all beyond the flattening would read too: an
// additionalProperties, and, composed, a patternProperties or a closure after
// composition.
func (r composedReach) evaluatesPastTheFlattening() bool {
	object := r.schema.ObjectKeywords()
	if object.AdditionalProperties.SchemaValueForm() != statement.Unwritten {
		return true
	}
	return r.composed && (len(object.PatternProperties) > 0 || annotation.ClosesAfterComposition(r.schema))
}

// brought returns the stated schemas r's conjuncts bring, each composed where
// r is or a $ref brings it.
func (r composedReach) brought(loweringContext lowering.Ctx) []composedReach {
	var out []composedReach
	for _, conjunct := range loweringContext.Statements().Read(r.schema).Entries {
		next := conjunct.Schema
		if conjunct.Ref != nil {
			next = nil
			if target, _ := declaredOf(loweringContext, loweringContext.Statements().Read(conjunct.Schema)); target != nil {
				next = target.Schema
			}
		}
		if stated(next) {
			out = append(out, composedReach{schema: next, composed: r.composed || conjunct.Ref != nil})
		}
	}
	return out
}

// typeUnevaluatedCatchAll gives model, which schema written at pointer lowers
// to, its unevaluatedProperties schema as the catch-all typing every member
// its flattening declares none for (catchAllTyped), beside the patterns it
// holds.
func typeUnevaluatedCatchAll(loweringContext lowering.Ctx, ts *compile.Types, depth int, model *ir.Model, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	if !catchAllTyped(loweringContext, schema) {
		return nil
	}
	ref, diags := Ref(loweringContext, ts, depth, loweringContext.Statements().Subschema(schema.ObjectKeywords().UnevaluatedProperties), pointer+ids.Ptr("unevaluatedProperties"))
	if model.AdditionalProperties == nil {
		model.AdditionalProperties = &ir.AdditionalProperties{}
	}
	model.AdditionalProperties.Value = &ref
	return diags
}
