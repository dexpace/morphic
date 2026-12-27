// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

func TestAllOf_SoleRefBecomesBase(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Animal:
      type: object
      properties:
        name: {type: string}
    Dog:
      allOf:
        - {$ref: "#/components/schemas/Animal"}
        - type: object
          properties:
            bark: {type: string}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	dog, ok := doc.Types[componentID("Dog")].(*ir.Model)
	require.True(t, ok, "Dog should be a model")
	require.NotNil(t, dog.Base, "sole $ref becomes Base")
	assert.Equal(t, componentID("Animal"), dog.Base.Target)
	assert.Empty(t, dog.Mixins, "no extra refs, no mixins")
	require.Len(t, dog.Properties, 1, "only the inline entry's own property")
	assert.Equal(t, "bark", dog.Properties[0].Name.Source)
	assert.Contains(t, dog.Properties[0].Provenance.Pointer, "/allOf/1",
		"merged property provenance points into its allOf entry")
}

func TestAllOf_ExtraRefsBecomeMixins(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    A:
      type: object
      properties:
        a: {type: string}
    B:
      type: object
      properties:
        b: {type: string}
    C:
      allOf:
        - {$ref: "#/components/schemas/A"}
        - {$ref: "#/components/schemas/B"}
        - type: object
          properties:
            c: {type: string}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := doc.Types[componentID("C")].(*ir.Model)
	require.True(t, ok, "C should be a model")
	assert.Nil(t, model.Base, "two non-hierarchy refs, neither sole: no Base")
	require.Len(t, model.Mixins, 2, "both refs become mixins")
	assert.Equal(t, componentID("A"), model.Mixins[0].Target)
	assert.Equal(t, componentID("B"), model.Mixins[1].Target)
	require.Len(t, model.Properties, 1)
	assert.Equal(t, "c", model.Properties[0].Name.Source)
}

// TestAllOf_ARefToAHierarchyMemberIsTheBase pins the Base an allOf of several
// $refs chooses (docs/compilers/openapi.md#allof-classification): the first
// whose target takes part in a discriminator hierarchy, declaring the
// discriminator or composing one that does at any depth, so a schema composing
// a subtype is a subtype too, in either declaration order; where none does,
// each $ref is a Mixin (GitHub #986).
func TestAllOf_ARefToAHierarchyMemberIsTheBase(t *testing.T) {
	t.Parallel()
	ref := func(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }
	for _, doc := range discriminatedOrders(t, "3.1.0", `    Leaf: {allOf: [`+ref("Other")+`, `+ref("Mid")+`]}
    Deeper: {allOf: [`+ref("Other")+`, `+ref("Low")+`]}
    First: {allOf: [`+ref("Mid")+`, `+ref("Other")+`]}
    Two: {allOf: [`+ref("Other")+`, `+ref("Mid2")+`, `+ref("Mid")+`]}
    Declaring: {allOf: [`+ref("Other")+`, `+ref("Root")+`]}
    None: {allOf: [`+ref("Other")+`, `+ref("Extra")+`]}
`, `    Low: {allOf: [`+ref("Mid")+`]}
    Mid: {allOf: [`+ref("Root")+`]}
    Mid2: {allOf: [`+ref("Root")+`]}
    Root:
      type: object
      properties: {kind: {type: string}}
      discriminator: {propertyName: kind}
    Other: {type: object, properties: {x: {type: string}}}
    Extra: {type: object, properties: {y: {type: string}}}
`) {
		for name, testCase := range map[string]struct {
			base   string
			mixins []string
		}{
			"Leaf": {"Mid", []string{"Other"}}, "Deeper": {"Low", []string{"Other"}}, "First": {"Mid", []string{"Other"}},
			"Two": {"Mid", []string{"Other", "Mid2"}}, "Declaring": {"Root", []string{"Other"}}, "None": {"", []string{"Other", "Extra"}},
		} {
			model, ok := typeByName(doc, name).(*ir.Model)
			require.True(t, ok, "%s composes; got %T", name, typeByName(doc, name))
			mixins := make([]string, 0, len(model.Mixins))
			for _, typeRef := range model.Mixins {
				mixins = append(mixins, strings.TrimPrefix(string(typeRef.Target), string(componentID(""))))
			}
			assert.Equal(t, testCase.mixins, mixins, name)
			if testCase.base == "" {
				assert.Nil(t, model.Base, name)
				assert.False(t, ir.IsSubtype(doc, componentID(name), componentID("Root")), name)
				continue
			}
			require.NotNil(t, model.Base, name)
			assert.Equal(t, componentID(testCase.base), model.Base.Target, name)
			assert.True(t, ir.IsSubtype(doc, componentID(name), componentID("Root")), "%s is a subtype of Root", name)
		}
	}
}

func TestAllOf_DiscriminatorHierarchy(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.2.0", `    Pet:
      type: object
      discriminator:
        propertyName: petType
        mapping:
          cat: '#/components/schemas/Cat'
        defaultMapping: '#/components/schemas/Dog'
      properties: {petType: {type: string}}
    Extra:
      type: object
      properties: {x: {type: string}}
    Cat:
      allOf:
        - {$ref: '#/components/schemas/Pet'}
        - {type: object, properties: {meow: {type: boolean}}}
    Dog:
      allOf:
        - {$ref: '#/components/schemas/Pet'}
        - {$ref: '#/components/schemas/Extra'}
        - {type: object, properties: {bark: {type: boolean}}}
`)
	doc, _ := schema.LowerSpec(t, spec)

	pet := typeByName(doc, "Pet").(*ir.Model)
	require.NotNil(t, pet.Discriminator)
	assert.NotEmpty(t, pet.Discriminator.Property, "declared petType resolves to a PropertyID")
	assert.NotEmpty(t, pet.Discriminator.Mapping)
	assert.NotEmpty(t, pet.Discriminator.Default, "defaultMapping resolved")

	cat := typeByName(doc, "Cat").(*ir.Model)
	require.NotNil(t, cat.Base)
	assert.Equal(t, "cat", cat.DiscriminatorValue, "mapping key wins")

	dog := typeByName(doc, "Dog").(*ir.Model)
	require.NotNil(t, dog.Base, "the discriminator-anchoring ref is the base")
	require.Len(t, dog.Mixins, 1, "the second ref becomes a mixin")
	assert.Equal(t, "Dog", dog.DiscriminatorValue, "falls back to schema name")
}

// TestAllOf_AUnionItNamesComposesAsWritten pins a union an allOf names by
// $ref (docs/ir/models.md#a-union-a-composition-names): the schema is a Model
// naming the union as its Base, or as a Mixin beside a hierarchy's base, and
// declaring its own members alone. Nothing is distributed over the union's
// variants or reported, discriminated or not, in either declaration order.
func TestAllOf_AUnionItNamesComposesAsWritten(t *testing.T) {
	t.Parallel()
	const branches = "[{$ref: '#/components/schemas/Block'}, {$ref: '#/components/schemas/Log'}]\n"
	const hierarchy = "    Pet: {type: object, properties: {kind: {type: string}}, discriminator: {propertyName: kind}}\n" +
		"    Stored:\n      allOf:\n        - $ref: '#/components/schemas/Pet'\n" +
		"        - $ref: '#/components/schemas/Rule'\n" +
		"        - {type: object, required: [id], properties: {id: {type: string}}}\n"
	const unpinned = "    Block: {type: object, properties: {action: {type: string}}}\n" +
		"    Log: {type: object, properties: {action: {type: string}}}\n"
	cases := []struct {
		name, union, rest string
		base              string   // the component Stored's Base names
		mixins            []string // the components its Mixins name
		discriminated     bool     // Rule carries a discriminator, declared or inferred
	}{
		{"a discriminated oneOf", "    Rule:\n      discriminator: {propertyName: action}\n      oneOf: " + branches,
			pinnedRules + stored, "Rule", nil, true},
		{"an undiscriminated anyOf", "    Rule:\n      anyOf: " + branches, unpinned + stored, "Rule", nil, false},
		{"beside a hierarchy's base", "    Rule:\n      oneOf: " + branches, pinnedRules + hierarchy, "Pet",
			[]string{"Rule"}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, doc := range taggedOrders(t, c.union, c.rest) {
				model, ok := typeByName(doc, "Stored").(*ir.Model)
				require.True(t, ok, "Stored lowers to a model; got %T", typeByName(doc, "Stored"))
				assert.Equal(t, &ir.TypeRef{Target: componentID(c.base)}, model.Base)
				var mixins []ir.TypeRef
				for _, m := range c.mixins {
					mixins = append(mixins, ir.TypeRef{Target: componentID(m)})
				}
				assert.Equal(t, mixins, model.Mixins)
				var properties []string
				for _, property := range model.Properties {
					properties = append(properties, property.Name.Source)
				}
				assert.Equal(t, []string{"id"}, properties, "Stored declares its own members alone")

				union, ok := typeByName(doc, "Rule").(*ir.Union)
				require.True(t, ok, "Rule lowers to a union; got %T", typeByName(doc, "Rule"))
				assert.Equal(t, c.discriminated, union.Discriminator != nil)
				var variants []ir.TypeID
				for _, variant := range union.Variants {
					variants = append(variants, variant.Type.Target)
				}
				assert.Equal(t, []ir.TypeID{componentID("Block"), componentID("Log")}, variants)
				for id := range doc.Types {
					assert.NotContains(t, string(id), "type/composed/", "nothing is distributed")
				}
				assert.Empty(t, withCode(doc.Diagnostics, diag.CompositionLowering))
			}
		})
	}
}

// TestAllOf_ARefEntryNamingNothingIsReportedByTheLowering pins the other side
// of fillRefEntry's gate: a $ref off any loop that resolves to nothing, whether
// it names an absent component or the whole document, is reported at the entry
// and adds neither the Base nor a Mixin, including beside a $ref that resolves,
// where it would be a Mixin. Alone, saying nothing else, it is the reference,
// the alias over the top type the bare $ref is. Load reports these $refs at
// that pointer too, so a full compile drops the lowering's report
// (withoutRereported), and only the lowering's own list can show it gone here.
func TestAllOf_ARefEntryNamingNothingIsReportedByTheLowering(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, entries string
		mixins        []ir.TypeRef
		reference     bool
	}{
		{"a component that is absent", `        - $ref: '#/components/schemas/Ghost'
`, nil, true},
		{"the whole document beside an inline entry", `        - {$ref: '#'}
        - {type: object, properties: {a: {type: string}}}
`, nil, false},
		{"a component that is absent beside one that resolves", `        - $ref: '#/components/schemas/Ghost'
        - $ref: '#/components/schemas/A'
`, []ir.TypeRef{{Target: componentID("A")}}, false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := lowerSpecOnly(t, openapitest.ComponentSpec("    A: {type: object, properties: {a: {type: string}}}\n    Y:\n      allOf:\n"+testCase.entries))
			require.Len(t, diags, 1, "got %+v", diags)
			assert.Equal(t, diag.UnresolvedRef, diags[0].Code)
			assert.Equal(t, ir.SeverityError, diags[0].Severity)
			assert.Equal(t, jsontext.Pointer("/components/schemas/Y/allOf/0"), diags[0].Provenance.Pointer)

			if testCase.reference {
				scalar, ok := typeByName(doc, "Y").(*ir.Scalar)
				require.True(t, ok, "Y is the reference, got %T", typeByName(doc, "Y"))
				assert.Equal(t, ir.TypeID("type/primitive/any"), scalar.Base.Target)
				return
			}
			model, ok := typeByName(doc, "Y").(*ir.Model)
			require.True(t, ok, "Y is a Model, got %T", typeByName(doc, "Y"))
			assert.Nil(t, model.Base, "the entry naming nothing is not the base")
			assert.Equal(t, testCase.mixins, model.Mixins, "the entry naming nothing is not a mixin")
		})
	}
}

func TestAllOf_MultiRefWithUnresolvedDoesNotAnchor(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Base:
      type: object
      discriminator: {propertyName: t}
      properties: {t: {type: string}}
    Sub:
      allOf:
        - {$ref: '#/components/schemas/Ghost'}
        - {$ref: '#/components/schemas/Base'}
        - {type: object, properties: {a: {type: string}}}
`)
	doc, diags := schema.LowerSpec(t, spec)
	require.NotNil(t, doc)
	sub := typeByName(doc, "Sub").(*ir.Model)
	require.NotNil(t, sub.Base, "the discriminator-anchoring Base becomes base despite an unresolved sibling ref")
	assert.Equal(t, "Sub", sub.DiscriminatorValue)
	_ = diags
}

// TestAllOf_EmptyAllOfBesideNonObjectTypeNamesBoth pins that an entry whose
// empty allOf was not flattened lists allOf among the keywords it keeps: only
// a capped entry leaves it out. Conjuncts sharing null alone, a union among
// them, are the null type, the closed empty Enum no Model is, so the entry's
// report is an info. The source breaks the schema's minItems, an error the
// load reports and parseFull tolerates.
func TestAllOf_EmptyAllOfBesideNonObjectTypeNamesBoth(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, openapitest.ComponentSpec(nestedAB+`    M:
      allOf:
        - {type: [string, 'null'], allOf: []}
        - {oneOf: [{type: object, properties: {u: {type: string}}}, {type: 'null'}]}
`))
	node, ok := typeByName(doc, "M").(*ir.Enum)
	require.True(t, ok, "the null type; got %T", typeByName(doc, "M"))
	assert.True(t, node.Closed)
	assert.Empty(t, node.Members)
	message := openapitest.DiagMessageAt(t, doc.Diagnostics, diag.DegradedConstruct,
		ir.SeverityInfo, "/components/schemas/M/allOf/0")
	assert.Contains(t, message, "the entry (allOf) is kept verbatim", "naming the allOf it holds")
}

// TestAllOf_FalseEntryClosesTheCatchAllItForbids pins that a `false` allOf
// entry leaves a catch-all only its patterns, since the closure it writes
// forbids every key they leave (docs/ir/models.md#catch-alls), and keeps a
// written additionalProperties verbatim instead, at the composed model and at
// each variant a union beside the allOf distributes over.
func TestAllOf_FalseEntryClosesTheCatchAllItForbids(t *testing.T) {
	t.Parallel()
	const pq = `    P: {type: object, properties: {p: {type: string}}}
    Q: {type: object, properties: {q: {type: string}}}
`
	const written, patterns = "      additionalProperties: {type: string}\n", "      patternProperties: {'^x-': {type: string}}\n"
	tests := []struct {
		name, beside string
		kept, raw    bool
	}{
		{"a written catch-all", written, false, true},
		{"patterns alone", patterns, true, false},
		{"patterns beside a written catch-all", written + patterns, true, true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			const entries = "      allOf: [false, {type: object, required: [a]}]\n"
			spec := openapitest.ComponentSpec(pq + "    M:\n" + entries + testCase.beside +
				"    U:\n      oneOf: [{$ref: '#/components/schemas/P'}, {$ref: '#/components/schemas/Q'}]\n" + entries + testCase.beside)
			doc, diags := schema.LowerSpec(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)

			for _, id := range []ir.TypeID{
				componentID("M"), "type/composed/components/schemas/U/oneOf/0", "type/composed/components/schemas/U/oneOf/1",
			} {
				model, ok := doc.Types[id].(*ir.Model)
				require.True(t, ok, "%s is a model, not %T", id, doc.Types[id])
				assert.Equal(t, ir.AdditionalClosed, model.AdditionalPropertiesMode, id)
				entry, raw := model.Unmodeled["openapi:additionalProperties"]
				require.Equal(t, testCase.raw, raw, "%s: what the source writes is kept, and only that: %+v", id, model.Unmodeled)
				if raw {
					assert.JSONEq(t, `{"type": "string"}`, string(entry.Value), id)
					assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason, id)
				}
				if !testCase.kept {
					assert.Nil(t, model.AdditionalProperties, "%s: a catch-all left no pattern is none", id)
					continue
				}
				require.NotNil(t, model.AdditionalProperties, id)
				assert.Nil(t, model.AdditionalProperties.Value, "%s: no key beyond the patterns is allowed", id)
				assert.Len(t, model.AdditionalProperties.Patterns, 1, id)
			}
		})
	}
}

// TestAllOf_ACatchAllLeavesAClosureAfterCompositionSayingNothing pins the other
// side of that rule: a catch-all `additionalProperties` writes evaluates every
// key the patterns leave, so `unevaluatedProperties: false` beside it forbids
// none of them. The value stays, the model stays open, and the keyword is kept
// beside the catch-all that leaves it saying nothing.
func TestAllOf_ACatchAllLeavesAClosureAfterCompositionSayingNothing(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    M:
      allOf: [{type: object, required: [a]}]
      additionalProperties: {type: integer}
      unevaluatedProperties: false
`))
	openapitest.RequireNoErrorDiags(t, diags)

	model, ok := typeByName(doc, "M").(*ir.Model)
	require.True(t, ok, "M is a model, not %T", typeByName(doc, "M"))
	assert.Empty(t, model.AdditionalPropertiesMode, "the catch-all, not the closure, says what the model admits")
	require.NotNil(t, model.AdditionalProperties)
	assert.Equal(t, &ir.TypeRef{Target: "type/primitive/integer"}, model.AdditionalProperties.Value)
	assert.NotContains(t, model.Unmodeled, "openapi:additionalProperties", "a catch-all the IR holds is not kept twice")
	require.Contains(t, model.Unmodeled, "openapi:unevaluated")
	assert.Equal(t, `{"additionalProperties":{"type":"integer"},"unevaluatedProperties":false}`,
		string(model.Unmodeled["openapi:unevaluated"].Value))
}

// TestAllOf_FalseEntryBesideUnionClosesEveryVariant pins that a `false` allOf
// branch, flat or inside a wrapper, closes every variant of a schema that also
// declares a oneOf, and is kept and reported once for the document.
func TestAllOf_FalseEntryBesideUnionClosesEveryVariant(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, allOf, key, pointer string
	}{
		{"flat", `        - {$ref: '#/components/schemas/A'}
        - false
`, "openapi:allOf/1", "/components/schemas/U/allOf/1"},
		{"nested", `        - allOf:
            - {$ref: '#/components/schemas/A'}
            - false
`, "openapi:allOf/0/allOf/1", "/components/schemas/U/allOf/0/allOf/1"},
	}
	const pq = `    P: {type: object, properties: {p: {type: string}}}
    Q: {type: object, properties: {q: {type: string}}}
`
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			u := "    U:\n      oneOf: [{$ref: '#/components/schemas/P'}, {$ref: '#/components/schemas/Q'}]\n      allOf:\n" + testCase.allOf
			for _, doc := range nestedOrders(t, u, nestedAB+pq) {
				for _, id := range []ir.TypeID{
					"type/composed/components/schemas/U/oneOf/0",
					"type/composed/components/schemas/U/oneOf/1",
				} {
					model, ok := doc.Types[id].(*ir.Model)
					require.True(t, ok, "%s should be a model", id)
					assert.Equal(t, ir.AdditionalClosed, model.AdditionalPropertiesMode, id)
					entry, ok := model.Unmodeled[testCase.key]
					require.True(t, ok, "%s: the false is kept under %s; got %+v", id, testCase.key, model.Unmodeled)
					assert.Equal(t, "false", string(entry.Value))
					assert.Equal(t, jsontext.Pointer(testCase.pointer), entry.Provenance.Pointer)
				}
				n := 0
				for _, diagnostic := range doc.Diagnostics {
					if diagnostic.Code == diag.FalseSchema && diagnostic.Severity == ir.SeverityInfo &&
						diagnostic.Provenance.Pointer == jsontext.Pointer(testCase.pointer) {
						n++
					}
				}
				assert.Equal(t, 1, n, "one false-schema diagnostic for the document, not one per variant")
			}
		})
	}
}

// TestAllOf_FalseEntryClosesTheComposition pins what a `false` allOf entry
// does to the composed node. `false` admits nothing, so the composition admits
// nothing: the model closes and the entry is kept verbatim beside it, which is
// the same answer a bare `false` schema gets in its own right.
func TestAllOf_FalseEntryClosesTheComposition(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    Never:
      allOf:
        - false
        - type: object
          properties: {id: {type: string}}
`))
	openapitest.RequireNoErrorDiags(t, diags)

	model, ok := typeByName(doc, "Never").(*ir.Model)
	require.True(t, ok, "the composition still lowers to a model")
	assert.Equal(t, ir.AdditionalClosed, model.AdditionalPropertiesMode, "an entry matching nothing closes the composition")
	require.Len(t, model.Unmodeled, 1, "the entry is kept verbatim")
	assert.Equal(t, ir.RawValue("false"), model.Unmodeled["openapi:allOf/0"].Value,
		"keyed by the entry index, so sibling entries cannot overwrite one another")
	assert.True(t, openapitest.HasDiagAt(diags, diag.FalseSchema, ir.SeverityInfo), "and it is announced")
}

// nestedOrders compiles first and last in both declaration orders and requires
// each to validate, report no error, and the two to agree on their types and on
// what they report. Flattening reads a nested entry's $refs, so a decision
// taken off the registry while M lowers would see only the targets declared
// before it.
func nestedOrders(t *testing.T, first, last string) []*ir.Document {
	t.Helper()
	require.NotEmpty(t, last, "one block compiles the same document twice")
	docs := make([]*ir.Document, 0, 2)
	for _, src := range []string{first + last, last + first} {
		doc, diags := parseFull(t, openapitest.ComponentSpec(src))
		openapitest.RequireNoErrorDiags(t, diags)
		assert.Empty(t, validated(t, doc), "the document must validate")
		docs = append(docs, doc)
	}
	assert.Empty(t, cmp.Diff(docs[0].Types, docs[1].Types, orderInvariantIR()...),
		"declaration order must not change the types")
	assert.Equal(t, reported(docs[0].Diagnostics), reported(docs[1].Diagnostics),
		"declaration order must not change what is reported")
	return docs
}

const nestedAB = `    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
`

// TestAllOf_AnEntryNamingATypeListOfNoObjectComposesNone pins an allOf entry
// whose $ref names a type list holding no object: no variant of the list is a
// model to compose, so the model takes no base and keeps the $ref, as it does
// for a target of one type that is no object.
func TestAllOf_AnEntryNamingATypeListOfNoObjectComposesNone(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpecVer("3.1.0", `    SI: {type: [string, integer]}
    S:
      allOf:
        - $ref: '#/components/schemas/SI'
        - {type: object, properties: {a: {type: string}}}
`))
	openapitest.RequireNoErrorDiags(t, diags)

	model, ok := doc.Types[componentID("S")].(*ir.Model)
	require.True(t, ok, "%T", doc.Types[componentID("S")])
	assert.Nil(t, model.Base)
	assert.Empty(t, model.Mixins)
	assert.Contains(t, model.Unmodeled, "openapi:$ref")
}
