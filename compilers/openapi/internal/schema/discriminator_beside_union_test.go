// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// TestDiscriminatorBesideUnion_KeepsEachRouteToNoSubtype pins that a model
// beside a kept union keeps its discriminator, each route to a type not its
// subtype set aside: an entry or the default kept verbatim, a branch's name
// route unwritten, each reported once where written. A "lowers to" row's type
// names Pet in its allOf but is no Model with that Base. A mixin is no
// subtype, Cat taking Animal, which maps it too, as Base; a $ref beside an
// allOf naming Pet composes a subtype, while a value naming it reads through
// its $ref to Other.
func TestDiscriminatorBesideUnion_KeepsEachRouteToNoSubtype(t *testing.T) {
	t.Parallel()
	const viaPet = "{allOf: [{$ref: '#/components/schemas/Pet'}]"
	const entry, catBranch, dogBranch, defaultMapping = "discriminator/mapping/cat", "oneOf/0", "oneOf/1", "discriminator/defaultMapping"
	cases := []struct {
		name, version, discriminator, rest string
		mapping, decodeOnly                map[string]string
		keptVerbatim                       []string
	}{
		{"mapped", "3.1.0", "{propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}", cat + subDog,
			map[string]string{"Dog": "Dog", "Pet": "Pet"}, nil, []string{entry, catBranch}},
		{"named by branch", "3.1.0", "{propertyName: kind}", cat + subDog,
			map[string]string{"Dog": "Dog", "Pet": "Pet"}, nil, []string{catBranch}},
		{"one mapped subtype and one branch that is not", "3.1.0",
			"{propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}",
			"    Cat: " + viaPet + "}\n" + dog,
			map[string]string{"cat": "Cat", "Pet": "Pet"}, map[string]string{"Cat": "Cat"}, []string{dogBranch}},
		{"default", "3.2.0", "{propertyName: kind, defaultMapping: '#/components/schemas/Other'}",
			subtypes + "    Other: {type: object}\n",
			map[string]string{"Cat": "Cat", "Dog": "Dog", "Pet": "Pet"}, nil, []string{defaultMapping}},
		{"mixin only", "3.1.0", "{propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}",
			"    Cat: {allOf: [{$ref: '#/components/schemas/Animal'}, {$ref: '#/components/schemas/Pet'}]}\n" + subDog +
				"    Animal: {type: object, properties: {kind: {type: string}}, " +
				"discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}}\n",
			map[string]string{"Dog": "Dog", "Pet": "Pet"}, nil, []string{entry, catBranch}},
		{"position declaring an inline object", "3.1.0",
			"{propertyName: kind, mapping: {cat: '#/components/schemas/Holder/properties/pet'}}",
			subtypes + "    Holder: {type: object, properties: {pet: {type: object, properties: {kind: {type: string}}}}}\n",
			map[string]string{"Cat": "Cat", "Dog": "Dog", "Pet": "Pet"}, nil, []string{entry}},
		{"component that is a $ref to no subtype", "3.1.0", "{propertyName: kind, mapping: {cat: '#/components/schemas/Alias'}}",
			cat + subDog + "    Alias: {$ref: '#/components/schemas/Cat'}\n",
			map[string]string{"Dog": "Dog", "Pet": "Pet"}, nil, []string{entry, catBranch}},
		{"lowers to an enum", "3.1.0", "{propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}",
			"    Cat: " + viaPet + ", enum: [{kind: cat}]}\n" + subDog,
			map[string]string{"Dog": "Dog", "Pet": "Pet"}, nil, []string{entry, catBranch}},
		{"lowers to a literal", "3.1.0", "{propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}",
			"    Cat: " + viaPet + ", const: {kind: cat}}\n" + subDog,
			map[string]string{"Dog": "Dog", "Pet": "Pet"}, nil, []string{entry, catBranch}},
		{"a $ref beside its allOf composing Pet, a subtype", "3.1.0", "{propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}",
			"    Cat: {$ref: '#/components/schemas/Other', allOf: [{$ref: '#/components/schemas/Pet'}]}\n" +
				"    Other: {type: object}\n" + dog,
			map[string]string{"Cat": "Cat", "Pet": "Pet"}, nil, []string{entry, dogBranch}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, doc := range discriminatedOrders(t, c.version, petWith(c.discriminator), c.rest) {
				assertStayed(t, doc)
				assert.Equal(t, routes{Mapping: c.mapping, DecodeOnly: c.decodeOnly}, routesOf(t, doc, "Pet"))
				assertKeptVerbatimRoutes(t, doc, c.keptVerbatim)
			}
		})
	}
}

// assertKeptVerbatimRoutes requires one info at each route set aside, its
// pointer below Pet's, and none elsewhere.
func assertKeptVerbatimRoutes(t *testing.T, doc *ir.Document, keptVerbatim []string) {
	t.Helper()
	const at = "/components/schemas/Pet/"
	want := make([]string, 0, len(keptVerbatim))
	for _, pointer := range keptVerbatim {
		want = append(want, at+pointer)
	}
	var got []string
	for _, diagnostic := range doc.Diagnostics {
		if diagnostic.Code == diag.UnmodeledConstruct {
			got = append(got, string(diagnostic.Provenance.Pointer))
		}
	}
	assert.ElementsMatch(t, want, got, "one info at each route set aside")
	assert.False(t, openapitest.HasDiagCodeAt(doc.Diagnostics, diag.DegradedConstruct, at+"discriminator"),
		"the discriminator is not kept whole")
}

// TestDiscriminatorBesideUnion_AMapKeepingARouteStaysAModel pins a body whose
// one other member fact is its catch-all: its discriminator, keeping the
// routes to itself and to Dog, stays, so the body is a Model, the route to
// Cat, no subtype, set aside (docs/ir/containers.md).
func TestDiscriminatorBesideUnion_AMapKeepingARouteStaysAModel(t *testing.T) {
	t.Parallel()
	for _, doc := range discriminatedOrders(t, "3.1.0", mapPet, cat+subDog) {
		assertStayed(t, doc)
		assert.NotNil(t, petModel(t, doc).AdditionalProperties, "the catch-all stays beside the discriminator")
		assert.Equal(t, routes{Mapping: map[string]string{"Dog": "Dog", "Pet": "Pet"}}, routesOf(t, doc, "Pet"))
		assertKeptVerbatimRoutes(t, doc, []string{"oneOf/0"})
	}
}

// TestDiscriminatorBesideUnion_SettlesAMapAReferenceNamesFirst is
// TestDiscriminatorBesideUnion_SettlesAPositionAReferenceNamesFirst over a map
// body: the reference builds nothing, so the one settlement the declaration
// defers moves the discriminator and leaves the Map, in either order.
func TestDiscriminatorBesideUnion_SettlesAMapAReferenceNamesFirst(t *testing.T) {
	t.Parallel()
	const at = "/components/schemas/Holder/properties/pet"
	outside := "    Outside: {$ref: '#/components/schemas/Holder/properties/pet'}\n"
	holder := "    Holder:\n      type: object\n      properties:\n        pet:\n          type: object\n" +
		"          additionalProperties: {type: string}\n" +
		"          discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}\n" +
		"          oneOf: [{required: [kind]}, {required: [x]}]\n"
	for _, doc := range discriminatedOrders(t, "3.1.0", outside, holder+cat+dog) {
		assertMovedToMap(t, doc.Types["type/anonymous"+at])
		assert.Contains(t, openapitest.DiagMessageAt(t, doc.Diagnostics, diag.DegradedConstruct, ir.SeverityInfo, at+"/discriminator"),
			"not a subtype", "one move, reported once")
		assert.Empty(t, unreadReports(doc.Diagnostics, at), "the map homes all that would otherwise be kept unread")
	}
}

// TestDiscriminatorBesideUnion_ARequiredNameKeepsTheBodyAModel pins a body
// whose catch-all sits beside a required name its properties do not declare,
// at a position whose discriminator keeps no route typed, so it is kept
// whole: the name is in Model.RequiredProperties, which no map holds, so the body stays
// a Model, nothing kept verbatim for want of a home. It holds for a plain
// object and a composed one.
func TestDiscriminatorBesideUnion_ARequiredNameKeepsTheBodyAModel(t *testing.T) {
	t.Parallel()
	const (
		body = "          additionalProperties: {type: string}\n          required: [a]\n" +
			"          discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}\n" +
			"          oneOf: [{required: [kind]}, {required: [x]}]\n"
		pointer = "/components/schemas/Holder/properties/pet"
	)
	outside := "    Outside: {$ref: '#/components/schemas/Holder/properties/pet'}\n"
	for _, testCase := range []struct{ name, pet string }{
		{"plain", "    Holder:\n      type: object\n      properties:\n        pet:\n          type: object\n" + body},
		{"composed", "    Holder:\n      type: object\n      properties:\n        pet:\n          allOf: [{type: object}]\n" + body},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			for _, doc := range discriminatedOrders(t, "3.1.0", outside, testCase.pet+cat+dog) {
				node := doc.Types["type/anonymous"+pointer]
				model, ok := node.(*ir.Model)
				require.True(t, ok, "a required name keeps the body a Model; got %T", node)
				assert.Nil(t, model.Discriminator, "the discriminator is kept whole")
				assert.Contains(t, model.Unmodeled, "openapi:discriminator")
				assert.Equal(t, []string{"a"}, model.RequiredProperties)
				assert.NotContains(t, model.Unmodeled, "openapi:required")
				assert.Empty(t, unreadReports(doc.Diagnostics, pointer))
			}
		})
	}
}

// TestDiscriminatorBesideUnion_KeepsARoutingMapAModel pins the other outcome:
// a discriminator every route of which is a subtype stays, and a model that is
// a hierarchy's base is no map, whatever else it declares.
func TestDiscriminatorBesideUnion_KeepsARoutingMapAModel(t *testing.T) {
	t.Parallel()
	for _, doc := range discriminatedOrders(t, "3.1.0", mapPet, subtypes) {
		assertStayed(t, doc)
		assert.NotNil(t, petModel(t, doc).AdditionalProperties, "the catch-all stays beside the discriminator")
	}
}

// TestDiscriminatorBesideUnion_StaysWhenEveryRouteIsASubtype pins the case the
// model keeps its discriminator beside a kept union: every route is a subtype,
// at any distance and however spelled, a route writing a union beside its
// allOf among them. A branch no name reaches, inline or a position, is no
// route, an inline one composing Pet keeping Pet a model. A subtype the union
// does not list no route reaches, which validation notes: a component that is
// a $ref composes what it names; an inline branch the kept union holds
// verbatim is none.
func TestDiscriminatorBesideUnion_StaysWhenEveryRouteIsASubtype(t *testing.T) {
	t.Parallel()
	const grand = "    Cat: {allOf: [{$ref: '#/components/schemas/Mid'}], type: object}\n" +
		"    Mid: {allOf: [{$ref: '#/components/schemas/Pet'}], type: object}\n" +
		"    Dog: {allOf: [{$ref: '#/components/schemas/Pet'}], type: object}\n"
	unnamed := "    Pet:\n      type: object\n      discriminator: {propertyName: kind}\n" +
		"      oneOf: [{allOf: [{$ref: '#/components/schemas/Pet'}], properties: {kind: {type: string}}}, " +
		"{$ref: '#/components/schemas/Holder/properties/pet'}]\n"
	const unrouted = "pass/discriminator-unmapped-variant"
	cases := []struct {
		name, version, pet, rest string
		told                     []string
	}{
		{"mapped", "3.1.0", petWith("{propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}"), subtypes, nil},
		{"named by branch", "3.1.0", petWith("{propertyName: kind}"), subtypes, nil},
		{"mapped by bare name", "3.1.0", petWith("{propertyName: kind, mapping: {cat: Cat, dog: Dog}}"), subtypes, nil},
		{"mapped through a position that is only a $ref", "3.1.0",
			petWith("{propertyName: kind, mapping: {cat: '#/components/schemas/Holder/properties/pet'}}"),
			subtypes + "    Holder: {type: object, properties: {pet: {$ref: '#/components/schemas/Cat'}}}\n", nil},
		{"mapped through a component that is a $ref", "3.1.0",
			petWith("{propertyName: kind, mapping: {cat: '#/components/schemas/Alias'}}"),
			subtypes + "    Alias: {$ref: '#/components/schemas/Cat'}\n", []string{unrouted}},
		{"grandchild", "3.1.0", petWith("{propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}"), grand, []string{unrouted}},
		{"default", "3.2.0", petWith("{propertyName: kind, defaultMapping: '#/components/schemas/Dog'}"), subtypes, nil},
		{"branches no name reaches", "3.1.0", unnamed, cat + "    Holder: {type: object, properties: {pet: {type: object}}}\n", nil},
		{"a union beside its allOf, which a route keeps undistributed", "3.1.0",
			petWith("{propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}"),
			"    Cat: {allOf: [{$ref: '#/components/schemas/Pet'}], " +
				"oneOf: [{$ref: '#/components/schemas/House'}, {$ref: '#/components/schemas/Wild'}]}\n" +
				"    House: {type: object}\n    Wild: {type: object}\n" + subDog, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, doc := range discriminatedOrdersTold(t, c.version, c.pet, c.rest, c.told) {
				assertStayed(t, doc)
			}
		})
	}
}

// TestDiscriminatorBesideUnion_StaysForASubtypeAtAnyDepth pins that no depth bound
// sits between a route and Pet: passes.Validate follows a hierarchy to any
// depth, so a bound here would move a discriminator it accepts. The hops the
// union does not list and no entry routes are subtypes no route reaches.
func TestDiscriminatorBesideUnion_StaysForASubtypeAtAnyDepth(t *testing.T) {
	t.Parallel()
	var chain strings.Builder
	for i := range 300 {
		fmt.Fprintf(&chain, "    C%d: {allOf: [{$ref: '#/components/schemas/C%d'}], type: object}\n", i, i+1)
	}
	chain.WriteString("    C300: {allOf: [{$ref: '#/components/schemas/Pet'}], type: object}\n")
	pet := petWith("{propertyName: kind, mapping: {c: '#/components/schemas/C0'}}")
	told := slices.Repeat([]string{"pass/discriminator-unmapped-variant"}, 300)
	for _, doc := range discriminatedOrdersTold(t, "3.1.0", pet, subtypes+chain.String(), told) {
		assertStayed(t, doc)
	}
}

// TestDiscriminatorBesideUnion_ReportsEachLostRouteOnce pins the diagnostics:
// exactly one at each route set aside, the entry and the branch naming Cat,
// in either declaration order, none where every route is a subtype, and the
// discriminator never reported as kept whole.
func TestDiscriminatorBesideUnion_ReportsEachLostRouteOnce(t *testing.T) {
	t.Parallel()
	pet := petWith("{propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}")
	for _, doc := range discriminatedOrders(t, "3.1.0", pet, cat+subDog) {
		assertKeptVerbatimRoutes(t, doc, []string{"discriminator/mapping/cat", "oneOf/0"})
	}
	for _, doc := range discriminatedOrders(t, "3.1.0", pet, subtypes) {
		assertKeptVerbatimRoutes(t, doc, nil)
	}
}

// TestDiscriminatorBesideUnion_EveryDegradedShapeIsSettled pins that the rule
// holds on every union kept verbatim beside a model, not only one its
// discriminator alone degrades, both ways: an entry routing to no subtype is
// kept alone, and one routing to a subtype stays. Dog, which no inline branch
// lists, no route reaches.
func TestDiscriminatorBesideUnion_EveryDegradedShapeIsSettled(t *testing.T) {
	t.Parallel()
	for _, shape := range degradedShapes {
		t.Run(shape.name, func(t *testing.T) {
			t.Parallel()
			for _, doc := range discriminatedOrders(t, "3.1.0", degradedPet(shape.branches), cat+dog) {
				assertEntryKept(t, doc, "cat", "#/components/schemas/Cat")
				assert.Equal(t, map[string]string{"Pet": "Pet"}, routesOf(t, doc, "Pet").Mapping)
			}
			told := []string{"pass/discriminator-unmapped-variant"}
			for _, doc := range discriminatedOrdersTold(t, "3.1.0", degradedPet(shape.branches), subtypes, told) {
				assertStayed(t, doc)
				assert.Equal(t, map[string]string{"cat": "Cat", "Pet": "Pet"}, routesOf(t, doc, "Pet").Mapping)
			}
		})
	}
}

// TestDiscriminatorBesideUnion_AllOfBodyIsSettled pins the other model body a
// kept union can sit beside: one composed with allOf lowers through
// lowerAllOf, and its discriminator is settled the same way.
func TestDiscriminatorBesideUnion_AllOfBodyIsSettled(t *testing.T) {
	t.Parallel()
	pet := "    Pet:\n      allOf: [{$ref: '#/components/schemas/Base'}]\n" +
		"      discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}\n" + petBranches
	for _, doc := range discriminatedOrders(t, "3.1.0", pet, cat+subDog+"    Base: {type: object}\n") {
		assertStayed(t, doc)
		assert.Equal(t, routes{Mapping: map[string]string{"Dog": "Dog", "Pet": "Pet"}}, routesOf(t, doc, "Pet"))
		assertKeptVerbatimRoutes(t, doc, []string{"discriminator/mapping/cat", "oneOf/0"})
	}
}

// TestDiscriminatorBesideUnion_KeepsWholeOnlyWhatItCopied pins that keeping a
// discriminator no route of which stays typed never loses one it could not
// keep verbatim. One merged in through `<<` is read as a written one is
// (GitHub #395), so the position lowers as it does with the discriminator
// written in place. One writing an extension that converts to no JSON is kept
// as it is without it, the extension alone dropped with its own warning, and
// no error drawn: what its twin does with the discriminator, the spelling with
// the extension does.
func TestDiscriminatorBesideUnion_KeepsWholeOnlyWhatItCopied(t *testing.T) {
	t.Parallel()
	const disc = "{propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}"
	holder := func(discriminator string) string {
		return "    Holder:\n      type: object\n      properties:\n        pet:\n          type: object\n" +
			"          properties: {name: {type: string}}\n" + discriminator +
			"          oneOf: [{required: [kind]}, {required: [x]}]\n"
	}
	at := "type/anonymous" + anonymousPetPointer
	written, _ := parseFull(t, openapitest.ComponentSpec(cat+dog+holder("          discriminator: "+disc+"}\n")))
	merged, diags := parseFull(t, openapitest.ComponentSpec(cat+dog+holder("          <<: {discriminator: "+disc+"}}\n")))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, cmp.Diff(written.Types[ir.TypeID(at)], merged.Types[ir.TypeID(at)]),
		"a merged discriminator lowers as a written one (-written +merged)")

	requireKeptWithoutExtension(t, parseFull, openapitest.ComponentSpec(cat+dog+
		holder("          discriminator: "+disc+unconvertibleExtension+"}\n")),
		unconvertibleExtension, anonymousPetPointer+"/discriminator")
}

// anonymousPetPointer is where the Holder those tests declare writes the
// position its pet property is.
const anonymousPetPointer = "/components/schemas/Holder/properties/pet"

// TestDiscriminatorBesideUnion_UnreachableBranchesAreNoRoute pins that a
// branch the discriminator cannot route to by name decides nothing, whichever
// way it is unreachable: a $ref to an undeclared component, or one into
// another document, though its fragment spells a component this one declares,
// Lone, which is no subtype. Beside a non-subtype the discriminator stays, its
// routes to Cat set aside. The unresolved $refs are error diagnostics, so the
// document is checked with passes.Validate directly.
func TestDiscriminatorBesideUnion_UnreachableBranchesAreNoRoute(t *testing.T) {
	t.Parallel()
	const branches = "      oneOf: [{$ref: '#/components/schemas/Cat'}, {$ref: '#/components/schemas/Nope'}, " +
		"{$ref: 'https://example.com/x.yaml#/components/schemas/Lone'}]\n"
	const lone = "    Lone: {type: object}\n"
	for _, c := range []struct {
		name, rest string
		stays      bool
	}{
		{"beside a subtype", subtypes + lone, true},
		{"beside a non-subtype", cat + dog + lone, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			pet := degradedPet(branches)
			docs := make([]*ir.Document, 0, 2)
			for _, src := range []string{pet + c.rest, c.rest + pet} {
				doc, _ := parseFull(t, openapitest.ComponentSpec(src))
				assert.Empty(t, routeFindings(t, doc), "the document must validate")
				docs = append(docs, doc)
				assertStayed(t, doc)
				if !c.stays {
					assert.Equal(t, routes{Mapping: map[string]string{"Pet": "Pet"}}, routesOf(t, doc, "Pet"))
					assertKeptVerbatimRoutes(t, doc, []string{"discriminator/mapping/cat", "oneOf/0"})
				}
			}
			assert.Empty(t, cmp.Diff(docs[0].Types, docs[1].Types, orderInvariantIR()...))
			assert.Equal(t, reported(docs[0].Diagnostics), reported(docs[1].Diagnostics))
		})
	}
}

// TestDiscriminatorBesideUnion_CyclicRouteMoves pins that a route whose
// hierarchy loops without reaching Pet is no subtype, and the check ends: its
// entry is kept alone, the routes to the subtypes staying typed. A loop of
// allOf hops is a reference loop, reported once at its least member, the top
// type, so it composes nothing and no composition cycle is reported, in either
// declaration order.
func TestDiscriminatorBesideUnion_CyclicRouteMoves(t *testing.T) {
	t.Parallel()
	pet := petWith("{propertyName: kind, mapping: {loop: '#/components/schemas/Loop'}}")
	rest := subtypes +
		"    Loop: {allOf: [{$ref: '#/components/schemas/LoopB'}]}\n" +
		"    LoopB: {allOf: [{$ref: '#/components/schemas/Loop'}]}\n"
	for _, src := range []string{pet + rest, rest + pet} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", src))
		var errs []string
		for _, diagnostic := range diags {
			if diagnostic.Severity == ir.SeverityError {
				errs = append(errs, diagnostic.Code+" "+string(diagnostic.Provenance.Pointer))
			}
		}
		assert.Equal(t, []string{diag.CyclicRef + " /components/schemas/Loop"}, errs, "the one error is the loop's")
		assert.Empty(t, irtest.DiagnosticCodes(validated(t, doc)), "the document must validate")
		assertEntryKept(t, doc, "loop", "#/components/schemas/Loop")
		assert.Equal(t, map[string]string{"Cat": "Cat", "Dog": "Dog", "Pet": "Pet"}, routesOf(t, doc, "Pet").Mapping)
	}
}

// TestDiscriminatorBesideUnion_SubtypeKeepsItsTag pins what keeping an entry
// leaves alone: a route that is a subtype still carries the tag the mapping
// gives it, since that is the value its instances carry on the wire, and stays
// typed beside the entry kept.
func TestDiscriminatorBesideUnion_SubtypeKeepsItsTag(t *testing.T) {
	t.Parallel()
	pet := petWith("{propertyName: kind, mapping: {cat: '#/components/schemas/Cat', dog: '#/components/schemas/Dog'}}")
	rest := subCat + dog
	for _, doc := range discriminatedOrders(t, "3.1.0", pet, rest) {
		assertEntryKept(t, doc, "dog", "#/components/schemas/Dog")
		assert.Equal(t, map[string]string{"cat": "Cat", "Pet": "Pet"}, routesOf(t, doc, "Pet").Mapping)
		sub, ok := typeByName(doc, "Cat").(*ir.Model)
		require.True(t, ok)
		assert.Equal(t, "cat", sub.DiscriminatorValue)
	}
}

// TestDiscriminatorBesideUnion_SettlesAnOperationsSchemaToo pins that the
// settlement waits for the operations as well as the components: a request
// body lowers in the service walk, after every component. Its one route names
// no subtype and it has no name of its own, so no route stays typed and the
// discriminator is kept whole, reported once.
func TestDiscriminatorBesideUnion_SettlesAnOperationsSchemaToo(t *testing.T) {
	t.Parallel()
	spec := `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /pets:
    post:
      requestBody:
        content:
          application/json:
            schema:
              type: object
              properties: {name: {type: string}}
              discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}
              oneOf: [{required: [kind]}, {required: [x]}]
      responses:
        "204": {description: none}
components:
  schemas:
` + cat + dog
	doc, diags := parseFull(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, validated(t, doc))
	const at = "/paths/~1pets/post/requestBody/content/application~1json/schema/discriminator"
	assert.Len(t, diagsAtPointer(diags, diag.DegradedConstruct, at), 1, "kept whole, reported once: %+v", diags)
	assert.Empty(t, withCode(diags, diag.UnmodeledConstruct), "no entry is reported apart")
}

// TestDiscriminatorBesideUnion_SettlesAPositionAReferenceNamesFirst pins a
// model a $ref names before its declaration lowers it: the reference builds
// nothing, so the declaration alone lowers the model and defers its
// settlement, which keeps the discriminator whole once, in either order, as no
// route stays typed: its one entry names no subtype, and the position has no
// name of its own.
func TestDiscriminatorBesideUnion_SettlesAPositionAReferenceNamesFirst(t *testing.T) {
	t.Parallel()
	const at = anonymousPetPointer
	outside := "    Outside: {$ref: '#/components/schemas/Holder/properties/pet'}\n"
	holder := "    Holder:\n      type: object\n      properties:\n        pet:\n          type: object\n" +
		"          properties: {name: {type: string}}\n" +
		"          discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}\n" +
		"          oneOf: [{required: [kind]}, {required: [x]}]\n"
	for _, doc := range discriminatedOrders(t, "3.1.0", outside, holder+cat+dog) {
		pet, ok := doc.Types["type/anonymous"+at].(*ir.Model)
		require.True(t, ok)
		assert.Nil(t, pet.Discriminator)
		assert.Equal(t, map[jsontext.Pointer]ir.TypeID{"/mapping/cat": componentID("Cat")}, pet.Unmodeled["openapi:discriminator"].Targets,
			"kept whole, its entry naming the type it lowered to")
		assert.Contains(t, openapitest.DiagMessageAt(t, doc.Diagnostics, diag.DegradedConstruct, ir.SeverityInfo, at+"/discriminator"),
			"not a subtype", "kept whole, reported once")
		assert.Empty(t, withCode(doc.Diagnostics, diag.UnmodeledConstruct), "no entry is reported apart")
	}
}

// petWith declares Pet, a model whose oneOf names Cat and Dog, beside the
// discriminator text given.
func petWith(discriminator string) string {
	return "    Pet:\n      type: object\n      discriminator: " + discriminator + "\n" + petBranches
}

// discriminatedOrders compiles pet and rest in both declaration orders, rest
// first second, and requires each to validate and the two to agree on their
// types and on what they report. A decision read off the registry while Pet
// lowers sees no subtype declared after it.
func discriminatedOrders(t *testing.T, version, pet, rest string) []*ir.Document {
	t.Helper()
	return discriminatedOrdersTold(t, version, pet, rest, nil)
}

// discriminatedOrdersTold is discriminatedOrders for a source whose
// validation reports the codes in told, a warning at each of the types that
// the source writes as a loop.
func discriminatedOrdersTold(t *testing.T, version, pet, rest string, told []string) []*ir.Document {
	t.Helper()
	docs := make([]*ir.Document, 0, 2)
	for _, src := range []string{pet + rest, rest + pet} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer(version, src))
		openapitest.RequireNoErrorDiags(t, diags)
		assert.ElementsMatch(t, told, irtest.DiagnosticCodes(validated(t, doc)), "the document must validate")
		docs = append(docs, doc)
	}
	assert.Empty(t, cmp.Diff(docs[0].Types, docs[1].Types, orderInvariantIR()...),
		"declaration order must not change the types")
	assert.Equal(t, reported(docs[0].Diagnostics), reported(docs[1].Diagnostics),
		"declaration order must not change what is reported, only the order it is reported in")
	return docs
}

// assertEntryKept requires Pet to hold its discriminator less the entry
// routing to no subtype, which is kept verbatim on Pet, naming target, and
// reported once where it is written, and the discriminator nowhere else.
func assertEntryKept(t *testing.T, doc *ir.Document, entry, target string) {
	t.Helper()
	pet := petModel(t, doc)
	require.NotNil(t, pet.Discriminator, "an entry routing to no subtype leaves the rest on the model")
	assert.NotContains(t, pet.Discriminator.Mapping, entry, "the entry is no typed route")
	assert.NotContains(t, pet.Unmodeled, "openapi:discriminator", "the discriminator is not kept whole")
	assert.Equal(t, 1, keptNamingTarget(pet.Unmodeled, target), "the entry is kept verbatim, once")
	assert.Len(t, diagsAtPointer(doc.Diagnostics, diag.UnmodeledConstruct, movedPointer+"/mapping/"+entry), 1)
	assert.False(t, openapitest.HasDiagCodeAt(doc.Diagnostics, diag.DegradedConstruct, movedPointer))
}

// assertStayed requires Pet to hold its discriminator and to store it nowhere
// else.
func assertStayed(t *testing.T, doc *ir.Document) {
	t.Helper()
	pet := petModel(t, doc)
	require.NotNil(t, pet.Discriminator, "every route is a subtype, so the model keeps it")
	assert.Equal(t, "kind", pet.Discriminator.PropertyName)
	assert.NotContains(t, pet.Unmodeled, "openapi:discriminator", "nothing is stored twice")
}

// mapPet declares Pet as a map beside its union: a catch-all is its only member
// fact other than the discriminator.
const mapPet = "    Pet:\n      type: object\n      additionalProperties: {type: string}\n" +
	"      discriminator: {propertyName: kind}\n" + petBranches

// unreadReports returns the messages of the reports of unread keywords made at
// pointer, each naming the keywords that position kept for want of a home.
func unreadReports(diags []ir.Diagnostic, pointer jsontext.Pointer) []string {
	var out []string
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.DegradedConstruct && diagnostic.Provenance.Pointer == pointer &&
			strings.HasPrefix(diagnostic.Message, "this position lowered to ") {
			out = append(out, diagnostic.Message)
		}
	}
	return out
}

// assertMovedToMap requires typeDef to be the Map a map body is once its
// discriminator has moved, holding the union and the discriminator verbatim.
func assertMovedToMap(t *testing.T, typeDef ir.TypeDef) {
	t.Helper()
	mt, ok := typeDef.(*ir.Map)
	require.True(t, ok, "got %T", typeDef)
	assert.Equal(t, ir.TypeRef{Target: "type/primitive/string"}, mt.Value)
	assert.Contains(t, mt.Unmodeled, "openapi:oneOf", "the union is kept beside it")
	assert.Contains(t, mt.Unmodeled, "openapi:discriminator", "and the discriminator with it")
}

// degradedShapes are the cases besides the discriminator itself that keep a
// union verbatim beside a model, each with the branch text that makes the
// union that case. Each goes through lowerBesideUnmodeledUnion.
var degradedShapes = []struct {
	name     string
	branches string
}{
	{"validation-only branches", "      oneOf: [{required: [kind]}, {required: [x]}]\n"},
}

// degradedPet declares Pet, a model whose discriminator maps cat to Cat,
// beside the branches given, with a property no branch says, so the body is
// one whatever the branches are.
func degradedPet(branches string) string {
	return "    Pet:\n      type: object\n      properties: {name: {type: string}}\n" +
		"      discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}\n" + branches
}

// petModel returns Pet, which lowers to a model beside its kept union.
func petModel(t *testing.T, doc *ir.Document) *ir.Model {
	t.Helper()
	pet, ok := typeByName(doc, "Pet").(*ir.Model)
	require.True(t, ok, "Pet lowers to a model beside its union")
	assert.Contains(t, pet.Unmodeled, "openapi:oneOf", "the union is kept beside it")
	return pet
}

// TestDiscriminatorBesideUnion_ASettledDiscriminatorHoldsItsExtensions holds
// a discriminator kept whole onto its model's Unmodeled, as no route of it
// stays typed, to that one entry: an extension written inside it is within
// the entry, so the model keeps it no second time under
// openapi:discriminator/<key>. One that stays keeps its extension under that
// key, beside the entry it sets aside.
func TestDiscriminatorBesideUnion_ASettledDiscriminatorHoldsItsExtensions(t *testing.T) {
	t.Parallel()
	const disc = "discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}, x-tag: 5}\n"
	outside := "    Outside: {$ref: '#/components/schemas/Holder/properties/pet'}\n"
	holder := "    Holder:\n      type: object\n      properties:\n        pet:\n" +
		"          allOf: [{$ref: '#/components/schemas/Base'}]\n          " + disc +
		"          oneOf: [{required: [kind]}, {required: [x]}]\n"
	for _, doc := range discriminatedOrders(t, "3.1.0", outside, holder+cat+dog+"    Base: {type: object}\n") {
		kept := doc.Types[ir.TypeID("type/anonymous"+anonymousPetPointer)].Common().Unmodeled
		assert.Contains(t, string(kept["openapi:discriminator"].Value), `"x-tag":5`)
		assert.NotContains(t, kept, "openapi:discriminator/x-tag")
	}
	pet := "    Pet:\n      allOf: [{$ref: '#/components/schemas/Base'}]\n      " + disc + petBranches
	for _, doc := range discriminatedOrders(t, "3.1.0", pet, cat+subDog+"    Base: {type: object}\n") {
		kept := petModel(t, doc).Unmodeled
		assert.Equal(t, `5`, string(kept["openapi:discriminator/x-tag"].Value))
		assert.Contains(t, kept, "openapi:discriminator/mapping")
		assert.NotContains(t, kept, "openapi:discriminator")
	}
}
