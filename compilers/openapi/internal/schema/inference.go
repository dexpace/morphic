// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
)

// untypedKinds returns the kinds schema, which writes no kind of its own,
// lowers to as its shape keywords speak of them (shapeKinds), and whether the
// kind-inference policy read them (lowersTo). Where its conjuncts, as a union
// kept beside it, admit a kind the keywords do not speak of, there are none, as
// where nothing names a kind. Else schema lowers to the kinds they admit: the
// policy's where it read any, off schema or a conjunct, the document's
// otherwise.
func untypedKinds(loweringContext schemactx.Context, schema *schemaast.Schema) (kindSet, bool) {
	inferredKinds := shapeKinds(schema)
	if inferredKinds == 0 || !stated(schema) {
		return 0, false
	}
	kinds, inferred := lowersTo(loweringContext, loweringContext.Statements().Read(schema))
	if kinds&^inferredKinds != 0 {
		return 0, false
	}
	return kinds, inferred
}

// inferredKinds are the types a schema whose shape keywords speak of an object
// and an array lowers by, in the order a type array listing both writes them,
// whichever order the keywords are written in.
var inferredKinds = []schemaast.JSONSchemaTypeName{schemaast.KindObject, schemaast.KindArray}

// lowerTypeList lowers schema, at pointer, by the several types typed
// names, one variant per type, each from this same schema
// (lowerTypeArrayUnion): the types it lists, an object and an array its shape
// keywords speak of, or the kinds an allOf choosing no entry admits (typingOf).
// The homes are the variants', not the Union's, and a type list is what built
// them, so its `type` is read. Where the policy read the kinds, the union and
// each variant are marked, as each variant's kind was read off the keywords
// too. The union is placed where placement says.
func lowerTypeList(loweringContext schemactx.Context, types *compilerkit.TypeInterner, depth int, schema *schemaast.Schema, pointer jsontext.Pointer, typed typing,
	placement nodePlacement,
) (builtPosition, []ir.Diagnostic) {
	var read keySet
	if typed.by == byType {
		read = keyBit("type")
	}
	built, diags := lowerTypeArrayUnion(loweringContext, types, depth, schema, pointer, typeArray{types: typed.types, inferred: typed.inferred}, placement)
	if built.node != nil {
		if typed.inferred {
			markKindInferred(built.node)
		}
		diags = append(diags, keepUnreadAcross(loweringContext, schema, nodeShape(ir.KindUnion), read, pointer, placement.position, placement.positionPointer, &built)...)
	}
	return built, diags
}

// kindsInferredFromShape returns the kinds the kind-inference policy reads off
// the keywords schema writes that give a type to the instances they apply to,
// a member's, an element's or a value's (siblingKeyword.infers), and none
// where the policy is off. The run's admission reads it as the kinds a
// statement declaring none lowers to (readOne), which lowerTyping lowers by
// (untypedKinds).
func kindsInferredFromShape(loweringContext schemactx.Context, schema *schemaast.Schema) kindSet {
	if !loweringContext.KindInference.Enabled() {
		return 0
	}
	var out kindSet
	for _, sibling := range siblingKeywordTable {
		if sibling.infers && sibling.inferredKinds&^out != 0 && sibling.writes(schema) &&
			(sibling.typed == nil || sibling.typed(loweringContext.Statements(), schema)) {
			out |= sibling.inferredKinds
		}
	}
	return out
}

// shapeKinds returns the kinds of instance the shape keywords schema writes
// apply to alone, whether or not they infer one: an object for a
// `discriminator` and for each keyword whose row in siblingKeywordTable claims
// one, as its predicate reads it written, an array likewise (docs/compilers/openapi.md#shape-applicator). It is the one reading
// of what they speak of.
func shapeKinds(schema *schemaast.Schema) kindSet {
	var out kindSet
	if schema.Discriminator() != nil {
		out = kindObject
	}
	for _, sibling := range siblingKeywordTable {
		if sibling.inferredKinds&^out != 0 && sibling.writes(schema) {
			out |= sibling.inferredKinds
		}
	}
	return out
}

// markKindInferred names the kind-inference policy in the provenance of
// typeDef, in hand, the node a position owns whose kind lowerTyping read off
// its shape keywords (docs/compilers/openapi.md#policies).
func markKindInferred(typeDef ir.TypeDef) {
	common := typeDef.Common()
	common.Provenance.Inferred = ir.JoinInferred(common.Provenance.Inferred, schemactx.KindInferenceHeuristic)
}

// siblingKeyword is a keyword whose presence beside a union or a $dynamicRef
// leaves something for the position to carry, with how a schema writes it and
// the kind of instance it speaks of where it applies to one kind alone. infers
// marks one giving the type of a member, an element or a value, so a schema
// naming no kind is read as that kind (kindsInferredFromShape): wherever it is
// written, or, where typed is not nil, where typed reports that it gives one.
type siblingKeyword struct {
	key           string
	writes        func(*schemaast.Schema) bool
	inferredKinds kindSet
	infers        bool
	typed         func(*schemaast.SchemaCache, *schemaast.Schema) bool
}

// siblingKeywordTable holds first the keywords that declare data shape — a
// type, a property set, a value set, composition, or a catch-all — then, from
// `required` on, those only narrowing what an already-declared shape accepts
// (docs/compilers/openapi.md#union-beside-structure). That line is about what
// to *build*. Wherever the question is instead whether a lowering can carry
// what the position wrote, the distinction does not apply: an ir.Union has no
// element type, so `{oneOf: [...], items: {...}}` loses the `items` as surely
// as a co-declared property set. An `items` list narrows too, read off the raw
// node, since nothing documents what the parser's model holds there.
var siblingKeywordTable = []siblingKeyword{
	{"properties", func(schema *schemaast.Schema) bool { return len(schema.ObjectKeywords().Properties) > 0 }, kindObject, true, nil},
	{"const", func(schema *schemaast.Schema) bool { return schema.Const() != nil }, 0, false, nil},
	{"enum", enumWritten, 0, false, nil},
	{"allOf", writesConjuncts, 0, false, nil},
	{"additionalProperties", func(schema *schemaast.Schema) bool {
		return written(schema.ObjectKeywords().AdditionalProperties)
	}, kindObject, true, func(memoizingSchemaReader *schemaast.SchemaCache, schema *schemaast.Schema) bool {
		return typesInstances(memoizingSchemaReader, schema.ObjectKeywords().AdditionalProperties)
	}},
	{"patternProperties", func(schema *schemaast.Schema) bool { return len(schema.ObjectKeywords().PatternProperties) > 0 }, kindObject, true, nil},
	{"type", func(schema *schemaast.Schema) bool { return len(effectiveTypes(schema)) > 0 }, 0, false, nil},
	{"required", func(schema *schemaast.Schema) bool { return len(schema.ObjectKeywords().Required) > 0 }, kindObject, false, nil},
	{"items", writesItems, kindArray, true, func(memoizingSchemaReader *schemaast.SchemaCache, schema *schemaast.Schema) bool {
		_, listed := listedItems(schema)
		return listed || typesInstances(memoizingSchemaReader, schema.ArrayKeywords().Items)
	}},
	{"prefixItems", func(schema *schemaast.Schema) bool { return len(schema.ArrayKeywords().PrefixItems) > 0 }, kindArray, true, nil},
}

// typesInstances reports whether sub, the schema an `items` or an
// `additionalProperties` writes, gives a type to the instances it applies to: a
// schema object writing a keyword past identifier and meta keywords. `true`,
// `{}` and a schema writing only those state nothing, as leaving the keyword
// out does (JSON Schema Core 2020-12 §10.3.1.2, §10.3.2.3), and `false`, which
// admits no instance, types none either.
func typesInstances(memoizingSchemaReader *schemaast.SchemaCache, sub schemaast.Subschema) bool {
	return sub.SchemaValueForm() == schemaast.FormObject && !memoizingSchemaReader.Subschema(sub).WritesOnlyIdentifierAndMetaKeywords()
}

// siblingKeywords returns the keywords of siblingKeywordTable that schema
// writes, in that order.
func siblingKeywords(schema *schemaast.Schema) []string {
	var out []string
	for _, sibling := range siblingKeywordTable {
		if sibling.writes(schema) {
			out = append(out, sibling.key)
		}
	}
	return out
}

// writesSiblingKeyword reports whether siblingKeywords(schema) holds any
// keyword but those but names, without building the list, as most schemas a
// reader asks of write one.
func writesSiblingKeyword(schema *schemaast.Schema, but ...string) bool {
	return slices.ContainsFunc(siblingKeywordTable, func(sibling siblingKeyword) bool {
		return !slices.Contains(but, sibling.key) && sibling.writes(schema)
	})
}
