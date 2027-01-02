// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
	"github.com/dexpace/morphic/ir/irverify"
)

// TestDiscriminatorRoutes_ARouteToItsOwnModelKeepsTheDiscriminator pins
// GitHub #1806: beside a union kept verbatim, an entry routing to the model
// itself, which is not Abstract, is a route, so the discriminator stays on the
// model, every entry typed, in either declaration order. The base, routed
// under another key, has its own name decode-only, as each subtype does.
func TestDiscriminatorRoutes_ARouteToItsOwnModelKeepsTheDiscriminator(t *testing.T) {
	t.Parallel()
	pet := "    Pet:\n      type: object\n      required: [kind]\n      properties: {kind: {type: string}}\n" + petBranches +
		"      discriminator:\n        propertyName: kind\n        mapping:\n" +
		"          pet: '#/components/schemas/Pet'\n          cat: '#/components/schemas/Cat'\n" +
		"          dog: '#/components/schemas/Dog'\n"
	for _, doc := range discriminatedOrders(t, "3.1.0", pet, subtypes) {
		requireVerified(t, doc)
		model := petModel(t, doc)
		require.NotNil(t, model.Discriminator, "every route is the model or a subtype of it")
		assert.NotContains(t, model.Unmodeled, "openapi:discriminator", "nothing is kept twice")
		assert.False(t, openapitest.HasDiagCodeAt(doc.Diagnostics, diag.DegradedConstruct, movedPointer))
		assert.Empty(t, cmp.Diff(routes{
			Mapping:    map[string]string{"pet": "Pet", "cat": "Cat", "dog": "Dog"},
			DecodeOnly: map[string]string{"Pet": "Pet", "Cat": "Cat", "Dog": "Dog"},
		}, routesOf(t, doc, "Pet")), "(-want +got)")
	}
}

// TestDiscriminatorRoutes_AnEntryRoutingToNoSubtypeIsKeptOnItsModel pins
// GitHub #2051: an entry routing to neither the model nor a subtype of it is
// kept verbatim on the model with one info at the entry, the document
// compiling and validating, and the routes to the model and its subtypes stay
// typed. A schema composing the model only as a mixin is no subtype (the
// lowering keeps the other discriminated parent as Base), so its entry is
// kept alike. Each row holds in either declaration order.
func TestDiscriminatorRoutes_AnEntryRoutingToNoSubtypeIsKeptOnItsModel(t *testing.T) {
	t.Parallel()
	const kind = "      type: object\n      required: [kind]\n      properties: {kind: {type: string}}\n"
	for _, c := range []struct {
		name, version, pet, rest, entry, target string
		want                                    map[string]routes
	}{
		{
			name: "an unrelated schema", version: "3.0.3",
			pet:   "    Pet:\n" + kind + "      discriminator: {propertyName: kind, mapping: {a: '#/components/schemas/A'}}\n",
			rest:  "    A: {type: object, properties: {kind: {type: string}, x: {type: string}}}\n",
			entry: "a", target: "#/components/schemas/A",
			want: map[string]routes{"Pet": {Mapping: map[string]string{"Pet": "Pet"}}},
		},
		{
			name: "a sibling composing the same base", version: "3.1.0",
			pet: "    Pet:\n      allOf: [{$ref: '#/components/schemas/Base'}]\n" +
				"      discriminator: {propertyName: kind, mapping: {c: '#/components/schemas/Cat'}}\n",
			rest: "    Base: {type: object, properties: {kind: {type: string}}}\n" +
				"    Cat: {allOf: [{$ref: '#/components/schemas/Base'}], properties: {lives: {type: integer}}}\n",
			entry: "c", target: "#/components/schemas/Cat",
			want: map[string]routes{"Pet": {Mapping: map[string]string{"Pet": "Pet"}}},
		},
		{
			name: "a schema composing the model as a mixin", version: "3.1.0",
			pet: "    Pet:\n" + kind + "      discriminator: {propertyName: kind, mapping: {dog: '#/components/schemas/Dog'}}\n",
			rest: "    Animal:\n" + kind + "      discriminator: {propertyName: kind, mapping: {dog: '#/components/schemas/Dog'}}\n" +
				"    Dog:\n      allOf:\n        - $ref: '#/components/schemas/Pet'\n        - $ref: '#/components/schemas/Animal'\n" +
				"        - {type: object, properties: {bark: {type: boolean}}}\n",
			entry: "dog", target: "#/components/schemas/Dog",
			want: map[string]routes{
				"Pet":    {Mapping: map[string]string{"Pet": "Pet"}},
				"Animal": {Mapping: map[string]string{"dog": "Dog", "Animal": "Animal"}, DecodeOnly: map[string]string{"Dog": "Dog"}},
			},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			at := "/components/schemas/Pet/discriminator/mapping/" + c.entry
			for _, doc := range discriminatedOrders(t, c.version, c.pet, c.rest) {
				requireVerified(t, doc)
				got := make(map[string]routes, len(c.want))
				for name := range c.want {
					got[name] = routesOf(t, doc, name)
				}
				assert.Empty(t, cmp.Diff(c.want, got), "the routes to the model and its subtypes stay typed (-want +got)")
				reports := diagsAtPointer(doc.Diagnostics, diag.UnmodeledConstruct, at)
				if assert.Len(t, reports, 1, "one info at the entry") {
					assert.Equal(t, ir.SeverityInfo, reports[0].Severity)
				}
				assert.Equal(t, 1, keptNamingTarget(typeByName(doc, "Pet").Common().Unmodeled, c.target),
					"the entry is kept verbatim on the model, once")
			}
		})
	}
}

// keptNamingTarget counts the entries of kept, each kept for want of a home,
// whose value spells target.
func keptNamingTarget(kept ir.Unmodeled, target string) int {
	count := 0
	for _, entry := range kept {
		if entry.Reason == ir.ReasonUnimplemented && strings.Contains(string(entry.Value), target) {
			count++
		}
	}
	return count
}

// TestDiscriminatorRoutes_AnEntryDiscriminatorLowersAsOneBesideTheAllOf pins
// GitHub #2052: a discriminator an inline allOf entry writes, whose
// propertyName the composed model holds, lowers as the same one written
// beside the allOf does, the entry's property its tag, and routes the subtype
// composing the model, in either declaration order. Nothing is kept of it, and
// nothing reported.
func TestDiscriminatorRoutes_AnEntryDiscriminatorLowersAsOneBesideTheAllOf(t *testing.T) {
	t.Parallel()
	const base = "    Base: {type: object, properties: {id: {type: string}}}\n"
	for _, c := range []struct{ name, pet, cat, tag string }{
		{"beside the allOf", "PetBeside", "CatBeside", "property/openapi/components/schemas/PetBeside/properties/kind"},
		{"on an entry", "PetEntry", "CatEntry", "property/openapi/components/schemas/PetEntry/allOf/1/properties/kind"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			mapping := "{propertyName: kind, mapping: {cat: '#/components/schemas/" + c.cat + "'}}"
			pet := "    " + c.pet + ":\n      allOf:\n        - $ref: '#/components/schemas/Base'\n"
			if c.pet == "PetEntry" {
				pet += "        - type: object\n          properties: {kind: {type: string}}\n          discriminator: " + mapping + "\n"
			} else {
				pet += "      type: object\n      properties: {kind: {type: string}}\n      discriminator: " + mapping + "\n"
			}
			cat := "    " + c.cat + ": {allOf: [{$ref: '#/components/schemas/" + c.pet + "'}, " +
				"{type: object, properties: {lives: {type: integer}}}]}\n"
			for _, doc := range discriminatedOrders(t, "3.1.0", pet, base+cat) {
				requireVerified(t, doc)
				model, ok := typeByName(doc, c.pet).(*ir.Model)
				require.True(t, ok)
				require.NotNil(t, model.Discriminator, "the model holds the discriminator")
				assert.Equal(t, ir.PropertyID(c.tag), model.Discriminator.Property)
				assert.Empty(t, cmp.Diff(routes{
					Mapping:    map[string]string{"cat": c.cat, c.pet: c.pet},
					DecodeOnly: map[string]string{c.cat: c.cat},
				}, routesOf(t, doc, c.pet)), "(-want +got)")
				assert.Equal(t, map[string]string{c.cat: "cat"}, tagsOf(t, doc, map[string]string{c.cat: ""}))
				assert.Empty(t, model.Unmodeled, "nothing of the discriminator is kept")
				assert.Empty(t, withCode(doc.Diagnostics, diag.DegradedConstruct))
			}
		})
	}
}

// TestDiscriminatorRoutes_AnEntryDiscriminatorNamingNoMemberLowersAsItsTwin
// pins GitHub #2052 where the composed model declares no member the
// discriminator's propertyName names: written on an inline allOf entry, beside
// the schema's properties or beside an entry writing them, it lowers as its
// flat twin, the name as written its tag, and routes the subtype composing the
// model, in either declaration order. Nothing is kept of it, and nothing
// reported.
func TestDiscriminatorRoutes_AnEntryDiscriminatorNamingNoMemberLowersAsItsTwin(t *testing.T) {
	t.Parallel()
	const disc = "{propertyName: b, mapping: {sub: '#/components/schemas/Sub'}}"
	const sub = "    Sub: {allOf: [{$ref: '#/components/schemas/Pet'}, {type: object, properties: {c: {type: integer}}}]}\n"
	want := &ir.Discriminator{PropertyName: "b",
		Mapping:          map[string]ir.TypeID{"sub": componentID("Sub"), "Pet": componentID("Pet")},
		DecodeOnlyRoutes: map[string]ir.TypeID{"Sub": componentID("Sub")}}
	for _, c := range []struct{ name, pet string }{
		{"flat", "    Pet: {type: object, properties: {a: {type: string}}, discriminator: " + disc + "}\n"},
		{"on an entry beside the properties", "    Pet: {type: object, properties: {a: {type: string}}, allOf: [{discriminator: " + disc + "}]}\n"},
		{"on an entry beside an entry declaring them",
			"    Pet: {allOf: [{type: object, properties: {a: {type: string}}}, {discriminator: " + disc + "}]}\n"},
		{"on a wrapper entry nesting an allOf",
			"    Pet: {allOf: [{allOf: [{type: object, properties: {a: {type: string}}}], discriminator: " + disc + "}]}\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, doc := range discriminatedOrders(t, "3.1.0", c.pet, sub) {
				requireVerified(t, doc)
				model, ok := typeByName(doc, "Pet").(*ir.Model)
				require.True(t, ok)
				assert.Empty(t, cmp.Diff(want, model.Discriminator), "the flat twin's discriminator (-want +got)")
				assert.Equal(t, map[string]string{"Sub": "sub"}, tagsOf(t, doc, map[string]string{"Sub": ""}))
				assert.Empty(t, model.Unmodeled, "nothing of the discriminator is kept")
				assert.Empty(t, doc.Diagnostics, "nothing is reported")
			}
		})
	}
}

// TestDiscriminatorRoutes_AVariantOfAnotherDocumentIsRoutedAlikeUnderEither
// pins GitHub #1829: a component name routes only what the entry document's
// components hold, so a variant whose branch names another document's
// component takes no name route beneath a mapping holding an entry or beneath
// none, the second written out rather than nil, which would route the
// variant by its type's name. Each variant no route reaches draws
// validation's info.
func TestDiscriminatorRoutes_AVariantOfAnotherDocumentIsRoutedAlikeUnderEither(t *testing.T) {
	t.Parallel()
	const branches = "      oneOf: [{$ref: '#/components/schemas/Cat'}, {$ref: './other.yaml#/components/schemas/Dog'}]\n"
	doc, diags, _ := compileBeside(t,
		map[string]string{"other.yaml": "openapi: 3.1.0\ninfo: {title: o, version: \"1\"}\npaths: {}\n" +
			"components:\n  schemas:\n    Dog: {type: object, properties: {kind: {type: string}, bark: {type: string}}}\n"},
		openapitest.ComponentSpec("    Mapped:\n      discriminator: {propertyName: kind, mapping: {c: '#/components/schemas/Cat'}}\n"+
			branches+"    Unmapped:\n      discriminator: {propertyName: kind}\n"+branches+
			"    Cat: {type: object, properties: {kind: {type: string}}}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	requireVerified(t, doc)
	assert.Empty(t, cmp.Diff(map[string]routes{
		"Mapped":   {Mapping: map[string]string{"c": "Cat"}, DecodeOnly: map[string]string{"Cat": "Cat"}},
		"Unmapped": {Mapping: map[string]string{"Cat": "Cat"}},
	}, map[string]routes{"Mapped": routesOf(t, doc, "Mapped"), "Unmapped": routesOf(t, doc, "Unmapped")}), "(-want +got)")
	assert.Equal(t, []string{"pass/discriminator-unmapped-variant", "pass/discriminator-unmapped-variant"},
		irtest.DiagnosticCodes(validated(t, doc)), "Dog is reached by recognition alone, beneath either")
}

// TestDiscriminatorRoutes_ASubtypeOfAnotherDocumentHasNoName pins GitHub
// #1829 on a hierarchy: a component name routes only what the entry
// document's components hold, so a subtype another document declares
// carries no name as its tag and takes no route by it, which validation
// notes, while the entry document's own subtype is routed by its name.
func TestDiscriminatorRoutes_ASubtypeOfAnotherDocumentHasNoName(t *testing.T) {
	t.Parallel()
	doc, diags, _ := compileBeside(t,
		map[string]string{"other.yaml": "openapi: 3.1.0\ninfo: {title: o, version: \"1\"}\npaths: {}\n" +
			"components:\n  schemas:\n    Dog: {allOf: [{$ref: 'root.yaml#/components/schemas/Pet'}], properties: {bark: {type: string}}}\n"},
		openapitest.ComponentSpec(petTypeBase+"      discriminator: {propertyName: petType}\n"+plainCat+
			"    Kennel: {type: object, properties: {dog: {$ref: './other.yaml#/components/schemas/Dog'}}}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	requireVerified(t, doc)
	assert.Equal(t, routes{Mapping: map[string]string{"Pet": "Pet", "Cat": "Cat"}}, routesOf(t, doc, "Pet"))
	var dog *ir.Model
	for _, node := range doc.Types {
		if model, ok := node.(*ir.Model); ok && model.Name.Source == "Dog" {
			dog = model
		}
	}
	require.NotNil(t, dog, "other.yaml's Dog is lowered")
	assert.Empty(t, dog.DiscriminatorValue, "no name of the entry document tags it")
	assert.Equal(t, []string{"pass/discriminator-unmapped-variant"}, irtest.DiagnosticCodes(validated(t, doc)))
}

// TestDiscriminatorSettlement_LeavesEverySupertypeEdge holds the settlements
// to the supertype edges the lowering built, which the model discriminators'
// settlement reads them by: each model's Base, Mixins and Implements are the
// same once the registry has settled, beside routes set aside, a discriminator
// kept whole and a map body swapped for its Map.
func TestDiscriminatorSettlement_LeavesEverySupertypeEdge(t *testing.T) {
	t.Parallel()
	src := openapitest.ComponentSpec(petWith("{propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}") + cat + subDog +
		"    Animal: {type: object, properties: {kind: {type: string}}, discriminator: {propertyName: kind, mapping: {m: '#/components/schemas/Mix'}}}\n" +
		"    Mix: {allOf: [{$ref: '#/components/schemas/Animal'}, {$ref: '#/components/schemas/Pet'}]}\n" +
		"    Holder:\n      type: object\n      properties:\n        pet:\n          type: object\n" +
		"          additionalProperties: {type: string}\n" +
		"          discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}\n" +
		"          oneOf: [{required: [kind]}, {required: [x]}]\n")
	lowerer, diags := schema.LoweredFor(t, src)
	lowerer.Diags.AppendAll(schema.LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas()))
	openapitest.RequireNoErrorDiags(t, diags)
	type edges struct {
		base              *ir.TypeRef
		mixins, implement []ir.TypeRef
	}
	before := map[ir.TypeID]edges{}
	for _, name := range []string{"Pet", "Cat", "Dog", "Animal", "Mix", "Holder"} {
		if model, ok := lowerer.Types.Node(componentID(name)); ok {
			if model, isModel := model.(*ir.Model); isModel {
				before[model.ID] = edges{base: model.Base, mixins: slices.Clone(model.Mixins), implement: slices.Clone(model.Implements)}
			}
		}
	}
	require.Len(t, before, 6, "every component lowered to a model")
	doc := lowerer.Document(t)
	for id, was := range before {
		model, ok := doc.Types[id].(*ir.Model)
		require.True(t, ok, "%s stays a model", id)
		assert.Empty(t, cmp.Diff(was, edges{base: model.Base, mixins: model.Mixins, implement: model.Implements},
			cmp.AllowUnexported(edges{})), "%s (-want +got)", id)
	}
	assert.IsType(t, &ir.Map{}, doc.Types["type/anonymous/components/schemas/Holder/properties/pet"], "the map body is swapped")
}

// TestDiscriminatorValue_ALoopOfTwoBasesTagsEachByTheNearest pins a
// composition loop holding two discriminated members, A and B, and C, which
// reaches both: each member answers to the loop's other discriminated members
// at their distances from it, never to itself, so A is tagged by B, B by A and
// C by B, the nearer, by their names, in either declaration order.
func TestDiscriminatorValue_ALoopOfTwoBasesTagsEachByTheNearest(t *testing.T) {
	t.Parallel()
	blocks := []string{
		"    A: {allOf: [{$ref: '#/components/schemas/C'}], properties: {k: {type: string}}, discriminator: {propertyName: k}}\n",
		"    B: {allOf: [{$ref: '#/components/schemas/A'}], properties: {k: {type: string}}, discriminator: {propertyName: k}}\n",
		"    C: {allOf: [{$ref: '#/components/schemas/B'}], properties: {c: {type: string}}}\n",
	}
	docs := make([]*ir.Document, 0, 2)
	for _, src := range []string{strings.Join(blocks, ""), blocks[2] + blocks[1] + blocks[0]} {
		doc, diags := parseFull(t, openapitest.ComponentSpec(src))
		openapitest.RequireNoErrorDiags(t, diags)
		assert.Equal(t, map[string]string{"A": "A", "B": "B", "C": "C"}, tagsOf(t, doc, map[string]string{"A": "", "B": "", "C": ""}))
		docs = append(docs, doc)
	}
	assert.Empty(t, cmp.Diff(docs[0].Types, docs[1].Types, orderInvariantIR()...), "declaration order must not change the types (-first +second)")
}

// deepHierarchy declares Pet, discriminated, and hops subtypes C1 to Cn, each
// composing the one before, written top down or bottom up.
func deepHierarchy(hops int, bottomUp bool) string {
	blocks := make([]string, 0, hops+1)
	blocks = append(blocks, "    Pet: {type: object, required: [kind], properties: {kind: {type: string}}, discriminator: {propertyName: kind}}\n")
	previous := "Pet"
	for i := 1; i <= hops; i++ {
		blocks = append(blocks, fmt.Sprintf("    C%d: {allOf: [{$ref: '#/components/schemas/%s'}]}\n", i, previous))
		previous = fmt.Sprintf("C%d", i)
	}
	if bottomUp {
		for i, j := 0, len(blocks)-1; i < j; i, j = i+1, j-1 {
			blocks[i], blocks[j] = blocks[j], blocks[i]
		}
	}
	return strings.Join(blocks, "")
}

// TestDiscriminatorRoutes_EveryLevelOfADeepHierarchyIsRouted pins that no
// bound on the climb to a discriminated ancestor stops a route: in a
// 300-level hierarchy every level carries its name and the base's Mapping
// routes each, where the base left the levels past 256 untagged, in either
// declaration order.
func TestDiscriminatorRoutes_EveryLevelOfADeepHierarchyIsRouted(t *testing.T) {
	t.Parallel()
	const hops = 300
	want := routes{Mapping: map[string]string{"Pet": "Pet"}}
	tags := map[string]string{}
	for i := 1; i <= hops; i++ {
		name := fmt.Sprintf("C%d", i)
		want.Mapping[name] = name
		tags[name] = name
	}
	for _, bottomUp := range []bool{false, true} {
		doc, diags := parseFull(t, openapitest.ComponentSpec(deepHierarchy(hops, bottomUp)))
		openapitest.RequireNoErrorDiags(t, diags)
		requireVerified(t, doc)
		assert.Empty(t, validated(t, doc))
		assert.Empty(t, cmp.Diff(want, routesOf(t, doc, "Pet")), "bottom up: %v (-want +got)", bottomUp)
		assert.Empty(t, cmp.Diff(tags, tagsOf(t, doc, tags)), "bottom up: %v (-want +got)", bottomUp)
	}
}

// TestDiscriminatorRoutes_TheChecksReachACompiledDocument holds the route
// checks to compiled output, not only to hand-built documents: a union's and
// a hierarchy's decode-only routes verify and validate clean as compiled, and
// a second spelling of one route, or a route to no variant, planted in the
// compiled document, is each found.
func TestDiscriminatorRoutes_TheChecksReachACompiledDocument(t *testing.T) {
	t.Parallel()
	const stray = "    Stray: {type: object, properties: {kind: {type: string}}}\n"
	for _, c := range []struct{ name, schemas, holder string }{
		{"a union", "    Pet:\n" + dogCat + "      discriminator: {propertyName: kind, mapping: {dog: '#/components/schemas/Dog'}}\n" +
			kindDog + kindCat + stray, "Pet"},
		{"a hierarchy", petTypeBase + "      discriminator: {propertyName: petType, mapping: {dog: '#/components/schemas/Dog'}}\n" +
			plainDog + plainCat + stray, "Pet"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec(c.schemas))
			openapitest.RequireNoErrorDiags(t, diags)
			discriminator := heldDiscriminator(t, doc, c.holder)
			require.NotNil(t, discriminator)
			require.Equal(t, componentID("Dog"), discriminator.DecodeOnlyRoutes["Dog"], "the compile fills a decode-only route")
			requireVerified(t, doc)
			require.Empty(t, validated(t, doc))

			discriminator.Mapping["Dog"] = componentID("Dog")
			assert.Equal(t, []string{"ir/discriminator-route-duplicate"}, violationCodes(irverify.Verify(doc)),
				"a key both maps hold is a route spelled twice")
			delete(discriminator.Mapping, "Dog")

			discriminator.DecodeOnlyRoutes["Dog"] = componentID("Stray")
			found := validated(t, doc)
			require.Len(t, found, 1)
			assert.Equal(t, "pass/discriminator-missing-variant", found[0].Code)
			assert.Contains(t, found[0].Message, `decode-only route "Dog"`)
		})
	}
}

// violationCodes returns the code of each violation, in order.
func violationCodes(violations []irverify.Violation) []string {
	out := make([]string, 0, len(violations))
	for _, violation := range violations {
		out = append(out, violation.Code)
	}
	return out
}
