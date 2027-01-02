// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// unevaluatedTargets are the components the unevaluated rows compose or
// reference.
var unevaluatedTargets = []string{
	"B: {type: object, properties: {a: {type: integer}}, additionalProperties: {type: string}}",
	"BC: {type: object, additionalProperties: {type: integer}}",
	"BU: {type: object, properties: {a: {type: integer}}, unevaluatedProperties: false}",
	"T: {type: object, properties: {a: {type: integer}}, if: {required: [a]}, then: {properties: {k: {type: integer}}}}",
	"AItems: {type: array, items: {type: string}}",
	"APrefix: {type: array, prefixItems: [{type: string}]}",
	"P: {type: object, properties: {x: {type: integer}}}",
	"Q: {type: object, properties: {y: {type: integer}}}",
	"U: {oneOf: [{$ref: '#/components/schemas/P'}, {$ref: '#/components/schemas/Q'}]}",
	"A: {type: object, properties: {t: {type: string}, a: {type: integer}}}",
	"AB: {type: object, properties: {t: {type: string}, b: {type: integer}}}",
	"TA: {type: object, properties: {t: {const: a}, a: {type: integer}}, required: [t]}",
	"TB: {type: object, properties: {t: {const: b}, b: {type: integer}}, required: [t]}",
	"EA: {type: object, properties: {t: {enum: [a, c]}, a: {type: integer}}, required: [t]}",
	"EB: {type: object, properties: {t: {enum: [b]}, b: {type: integer}}, required: [t]}",
}

// unevaluatedRef is a $ref to the component named, as a one-line YAML
// mapping.
func unevaluatedRef(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }

// TestUnevaluated_AnUntypedEvaluatorKeepsTheKeyword holds #1904's other half:
// where the evaluation reaches an evaluator the IR does not type into the node
// the closure reads over, beside the keyword or in a schema a $ref brings, the
// keyword is kept verbatim under openapi:unevaluated, once, on the node, a
// distributed union's on the Union, and no model is closed after composition. A distributed oneOf whose branches may both match, with a
// discriminator or without, and a distributed anyOf are such evaluators; one
// whose branches require disjoint const or enum tags is not, and closes.
func TestUnevaluated_AnUntypedEvaluatorKeepsTheKeyword(t *testing.T) {
	t.Parallel()
	const body = "type: object, properties: {c: {type: string}}, "
	schemas := append(slices.Clone(unevaluatedTargets),
		"Conditional: {type: object, properties: {a: {type: string}}, if: {required: [a]}, then: {properties: {b: {type: string}}}, unevaluatedProperties: false}",
		"Dependent: {type: object, properties: {a: {type: string}}, dependentSchemas: {a: {properties: {b: {type: string}}}}, unevaluatedProperties: false}",
		"S: {allOf: ["+unevaluatedRef("T")+"], unevaluatedProperties: false}",
		"Disc: {"+body+"oneOf: ["+unevaluatedRef("A")+", "+unevaluatedRef("AB")+"], discriminator: {propertyName: t}, unevaluatedProperties: false}",
		"Plain: {"+body+"oneOf: ["+unevaluatedRef("A")+", "+unevaluatedRef("AB")+"], unevaluatedProperties: false}",
		"Any: {"+body+"anyOf: ["+unevaluatedRef("TA")+", "+unevaluatedRef("TB")+"], unevaluatedProperties: false}",
		"Tagged: {"+body+"oneOf: ["+unevaluatedRef("TA")+", "+unevaluatedRef("TB")+"], discriminator: {propertyName: t}, unevaluatedProperties: false}",
		"EnumTagged: {"+body+"oneOf: ["+unevaluatedRef("EA")+", "+unevaluatedRef("EB")+"], unevaluatedProperties: false}",
		"Contains: {type: array, prefixItems: [{type: string}], contains: {type: integer}, unevaluatedItems: false}",
	)
	inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
		doc, _ := compileUnrefused(t, admissionSpec("3.1.0", "", schemas...))
		for _, name := range []string{"Conditional", "Dependent", "S", "Disc", "Plain", "Any", "Contains"} {
			assert.Equal(t, []ir.UnmodeledReason{ir.ReasonValidationOnly}, keptReasonsOf(doc, name, "openapi:unevaluated"),
				"%s keeps the keyword once", name)
			assert.Equal(t, ir.ReasonValidationOnly, keptOn(kindNode(t, doc, componentID(name)))["openapi:unevaluated"],
				"%s: on its own node, a distributed union's on the Union", name)
			assert.Empty(t, closedAfterCompositionUnder(doc, name), "%s closes no model", name)
		}
		for _, name := range []string{"Tagged", "EnumTagged"} {
			assert.NotContains(t, keptKeywordsOf(doc, name), "openapi:unevaluated", name)
			assert.Len(t, closedAfterCompositionUnder(doc, name), 2, "%s: each variant closes after composition", name)
		}
	})
}

// TestUnevaluated_AKeywordSayingNothingOrComposedScopeIsKeptAsAtTheBase holds what the rule
// leaves as the base lowers it: a keyword reaching an items or a catch-all
// beside it or through an inline entry evaluates nothing and is kept, the
// entry's spelling alone; one reaching a catch-all through a $ref is
// closed_after_composition over it; an array's reaching an items or a prefix
// through a $ref is kept on the alias; and an unevaluatedProperties S reaching
// a composed catch-all, a composed model closed after composition or a
// composed union is kept, not typed. #1904's inline catch-all and pattern rows
// stay as they are.
func TestUnevaluated_AKeywordSayingNothingOrComposedScopeIsKeptAsAtTheBase(t *testing.T) {
	t.Parallel()
	schemas := append(slices.Clone(unevaluatedTargets),
		"ItemsBeside: {type: array, items: {type: string}, unevaluatedItems: false}",
		"ItemsEntry: {allOf: [{items: {type: string}}], unevaluatedItems: false}",
		"CatchEntry: {allOf: [{type: object, additionalProperties: {type: string}}], unevaluatedProperties: false}",
		"CB: {allOf: ["+unevaluatedRef("B")+"], unevaluatedProperties: false}",
		"RefItems: {allOf: ["+unevaluatedRef("AItems")+"], unevaluatedItems: false}",
		"RefPrefix: {allOf: ["+unevaluatedRef("APrefix")+"], unevaluatedItems: false}",
		"X: {allOf: ["+unevaluatedRef("BU")+"], properties: {b: {type: integer}}, unevaluatedProperties: {type: string}}",
		"CS: {allOf: ["+unevaluatedRef("BC")+"], unevaluatedProperties: {type: string}}",
		"RefUnionS: {allOf: ["+unevaluatedRef("U")+"], unevaluatedProperties: {type: string}}",
		"BranchCatchAll: {type: object, allOf: [{additionalProperties: {type: integer}}], unevaluatedProperties: false}",
		"BranchPatterns: {type: object, allOf: [{patternProperties: {'^x-': {type: string}}}], unevaluatedProperties: false}",
	)
	inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
		doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "", schemas...))
		for _, name := range []string{"ItemsBeside", "ItemsEntry", "CatchEntry", "RefItems", "RefPrefix", "X", "CS", "RefUnionS", "BranchCatchAll"} {
			assert.Equal(t, []ir.UnmodeledReason{ir.ReasonValidationOnly}, keptReasonsOf(doc, name, "openapi:unevaluated"),
				"%s keeps the keyword once", name)
			assert.Len(t, byCode(diagsBeneath(diags, "/components/schemas/"+name), diag.ValidationOnlyKeyword), 1, "%s reports it once", name)
		}
		for name, elem := range map[string]ir.TypeID{"ItemsBeside": "type/primitive/string", "ItemsEntry": "type/primitive/string"} {
			list := openapitest.RequireKind[*ir.List](t, kindNode(t, doc, componentID(name)), "%s is the list of its items", name)
			assert.Equal(t, elem, list.ElementType.Target, name)
		}
		catchEntry := openapitest.RequireKind[*ir.Map](t, kindNode(t, doc, componentID("CatchEntry")),
			"CatchEntry is the map of its catch-all")
		assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), catchEntry.Value.Target)
		for name, base := range map[string]string{"CB": "B", "X": "BU", "CS": "BC"} {
			model := requireModelOf(t, doc, name)
			require.NotNil(t, model.Base, name)
			assert.Equal(t, componentID(base), model.Base.Target, name)
		}
		assert.Equal(t, ir.AdditionalClosedAfterComposition, requireModelOf(t, doc, "CB").AdditionalPropertiesMode)
		assert.Nil(t, requireModelOf(t, doc, "CS").AdditionalProperties, "CS takes no catch-all of its own")
		assert.Nil(t, requireModelOf(t, doc, "X").AdditionalProperties, "X takes no catch-all of its own")
		assert.Equal(t, ir.AdditionalClosedAfterComposition, requireModelOf(t, doc, "BranchPatterns").AdditionalPropertiesMode)
	})
}

// keptReasonsOf lists the reason of each entry under key that the component
// named, or a node beneath it, keeps.
func keptReasonsOf(doc *ir.Document, name, key string) []ir.UnmodeledReason {
	entries := keptKeywordsOf(doc, name)[key]
	out := make([]ir.UnmodeledReason, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.reason)
	}
	return out
}

// closedAfterCompositionUnder lists the models at or beneath the component
// named, its distributed variants among them, closed after composition.
func closedAfterCompositionUnder(doc *ir.Document, name string) []ir.TypeID {
	var out []ir.TypeID
	for id, td := range doc.Types {
		model, ok := td.(*ir.Model)
		if !ok || model.AdditionalPropertiesMode != ir.AdditionalClosedAfterComposition {
			continue
		}
		at := "/components/schemas/" + name
		if s := string(id); strings.HasSuffix(s, at) || strings.Contains(s, at+"/") {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}
