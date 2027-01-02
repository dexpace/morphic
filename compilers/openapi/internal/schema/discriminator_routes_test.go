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
	"github.com/dexpace/morphic/ir/irverify"
)

// routes is a discriminator's two route maps, each target spelled by the name
// of the component it is, so a table reads as the source does. An empty map is
// nil: none.
type routes struct {
	Mapping, DecodeOnly map[string]string
}

// routesOf returns the routes of the discriminator the component name's node
// holds, requiring it to hold one.
func routesOf(t *testing.T, doc *ir.Document, name string) routes {
	t.Helper()
	discriminator := heldDiscriminator(t, doc, name)
	require.NotNil(t, discriminator, "%s holds a discriminator", name)
	return routes{Mapping: spelledRoutes(discriminator.Mapping), DecodeOnly: spelledRoutes(discriminator.DecodeOnlyRoutes)}
}

// heldDiscriminator returns the discriminator of the model or union the
// component name lowers to, nil for none.
func heldDiscriminator(t *testing.T, doc *ir.Document, name string) *ir.Discriminator {
	t.Helper()
	switch node := typeByName(doc, name).(type) {
	case *ir.Model:
		return node.Discriminator
	case *ir.Union:
		return node.Discriminator
	case nil, *ir.Primitive, *ir.Scalar, *ir.Enum, *ir.List, *ir.Map, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
		require.Failf(t, "no discriminator holder", "%s lowers to %T", name, node)
	default:
	}
	return nil
}

// spelledRoutes spells each route's target by its component name, keeping any
// other ID whole, and gives nil for an empty map.
func spelledRoutes(byTag map[string]ir.TypeID) map[string]string {
	if len(byTag) == 0 {
		return nil
	}
	out := make(map[string]string, len(byTag))
	for tag, target := range byTag {
		out[tag] = strings.TrimPrefix(string(target), string(componentID("")))
	}
	return out
}

// tagsOf returns the DiscriminatorValue of each named component model.
func tagsOf(t *testing.T, doc *ir.Document, names map[string]string) map[string]string {
	t.Helper()
	out := make(map[string]string, len(names))
	for name := range names {
		model := openapitest.RequireKind[*ir.Model](t, typeByName(doc, name), name)
		out[name] = model.DiscriminatorValue
	}
	return out
}

// requireVerified fails t unless doc holds every structural invariant, the
// one-spelling-per-route rule among them.
func requireVerified(t *testing.T, doc *ir.Document) {
	t.Helper()
	require.Empty(t, irverify.Verify(doc), "the compiled document verifies")
}

// routeRow is a document whose discriminators the test reads: the block
// compiled first and the rest, the routes each named discriminator holds, the
// tag each named subtype carries, and the codes validation reports.
type routeRow struct {
	name, version, first, rest string
	want                       map[string]routes
	tags                       map[string]string
	told                       []string
}

// assertRouteRow compiles row in both declaration orders and holds each to its
// routes and tags, every document verified.
func assertRouteRow(t *testing.T, row routeRow) {
	t.Helper()
	version := row.version
	if version == "" {
		version = "3.1.0"
	}
	for _, doc := range discriminatedOrdersTold(t, version, row.first, row.rest, row.told) {
		requireVerified(t, doc)
		got := make(map[string]routes, len(row.want))
		for name := range row.want {
			got[name] = routesOf(t, doc, name)
		}
		assert.Empty(t, cmp.Diff(row.want, got), "routes (-want +got)")
		if row.tags != nil {
			assert.Equal(t, row.tags, tagsOf(t, doc, row.tags), "the tag each subtype carries")
		}
	}
}

// Shared blocks: a concrete base tagging petType, and subtypes of it.
const (
	petTypeBase = "    Pet:\n      type: object\n      required: [petType]\n      properties: {petType: {type: string}}\n"
	plainDog    = "    Dog: {allOf: [{$ref: '#/components/schemas/Pet'}]}\n"
	plainCat    = "    Cat: {allOf: [{$ref: '#/components/schemas/Pet'}]}\n"
)

// pinning declares name as a subtype of Pet pinning petType to pin.
func pinning(name, pin string) string {
	return "    " + name + ":\n      allOf:\n        - $ref: '#/components/schemas/Pet'\n" +
		"        - {type: object, properties: {petType: " + pin + "}}\n"
}

// TestDiscriminatorRoutes_AHierarchyMapsEveryRouteItGives pins what a model
// discriminator's Mapping holds: its whole route table, each entry it keeps
// typed, each subtype no entry keys under its pins or else its name, and a
// concrete base's own name (GitHub #2313, #1863). A name an entry routes under
// another key, or the tag refuses, is decode-only, and no route is spelled
// twice. DiscriminatorValue keeps what the base gives it.
func TestDiscriminatorRoutes_AHierarchyMapsEveryRouteItGives(t *testing.T) {
	t.Parallel()
	for _, row := range hierarchyRows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			assertRouteRow(t, row)
		})
	}
}

var hierarchyRows = []routeRow{
	{
		name: "an entry routes its subtype under a key, the name decode-only", version: "3.0.3",
		first: petTypeBase + "      discriminator: {propertyName: petType, mapping: {dog: Dog}}\n",
		rest:  plainDog + plainCat,
		want: map[string]routes{"Pet": {
			Mapping:    map[string]string{"dog": "Dog", "Cat": "Cat", "Pet": "Pet"},
			DecodeOnly: map[string]string{"Dog": "Dog"},
		}},
		tags: map[string]string{"Dog": "dog", "Cat": "Cat"},
	},
	{
		name:  "a concrete base no entry names routes by its own name",
		first: petTypeBase + "      discriminator: {propertyName: petType}\n",
		rest:  plainDog + plainCat,
		want:  map[string]routes{"Pet": {Mapping: map[string]string{"Pet": "Pet", "Dog": "Dog", "Cat": "Cat"}}},
		tags:  map[string]string{"Dog": "Dog", "Cat": "Cat"},
	},
	{
		name:  "each pinned string maps, the name the pin refuses decode-only",
		first: petTypeBase + "      discriminator: {propertyName: petType}\n",
		rest:  pinning("Dog", "{const: dog}") + pinning("Cat", "{enum: [cat]}"),
		want: map[string]routes{"Pet": {
			Mapping:    map[string]string{"Pet": "Pet", "dog": "Dog", "cat": "Cat"},
			DecodeOnly: map[string]string{"Dog": "Dog", "Cat": "Cat"},
		}},
		tags: map[string]string{"Dog": "dog", "Cat": "cat"},
	},
	{
		name:  "two subtypes pinning one string share no key",
		first: petTypeBase + "      discriminator: {propertyName: petType}\n",
		rest: pinning("Dog", "{const: dog}") + pinning("Cat", "{enum: [cat, kitty]}") +
			"    Labrador:\n      allOf:\n        - $ref: '#/components/schemas/Dog'\n" +
			"        - {type: object, properties: {coat: {type: string}}}\n",
		want: map[string]routes{"Pet": {
			Mapping:    map[string]string{"Pet": "Pet", "cat": "Cat", "kitty": "Cat"},
			DecodeOnly: map[string]string{"Dog": "Dog", "Labrador": "Labrador", "Cat": "Cat"},
		}},
		tags: map[string]string{"Dog": "dog", "Labrador": "dog", "Cat": ""},
	},
	{
		name:  "a pin listing the name maps it beside the other pins",
		first: petTypeBase + "      discriminator: {propertyName: petType}\n",
		rest:  pinning("Dog2", "{type: string, enum: [Dog2, dog]}") + pinning("Cat2", "{const: cat}"),
		want: map[string]routes{"Pet": {
			Mapping:    map[string]string{"Pet": "Pet", "Dog2": "Dog2", "dog": "Dog2", "cat": "Cat2"},
			DecodeOnly: map[string]string{"Cat2": "Cat2"},
		}},
		tags: map[string]string{"Dog2": "Dog2", "Cat2": "cat"},
	},
	{
		name: "a name an entry keys to another schema keeps that schema's route alone",
		first: petTypeBase + "      discriminator:\n        propertyName: petType\n" +
			"        mapping: {hound: '#/components/schemas/Hound', Hound: '#/components/schemas/Cat2'}\n",
		rest: "    Hound: {allOf: [{$ref: '#/components/schemas/Pet'}], properties: {petType: {type: string}}}\n" +
			"    Cat2: {allOf: [{$ref: '#/components/schemas/Pet'}]}\n",
		want: map[string]routes{"Pet": {
			Mapping:    map[string]string{"hound": "Hound", "Hound": "Cat2", "Pet": "Pet"},
			DecodeOnly: map[string]string{"Cat2": "Cat2"},
		}},
		tags: map[string]string{"Hound": "hound", "Cat2": "Hound"},
	},
	{
		// Hound pins hound, which Cat2 admits, its tag a plain string, but
		// does not pin: only another routed subtype pinning a string keeps it
		// from mapping, so hound routes to Hound, whose name an entry keys to
		// Cat2.
		name: "a string a sibling only admits still maps",
		first: petTypeBase + "      discriminator:\n        propertyName: petType\n" +
			"        mapping: {Hound: '#/components/schemas/Cat2'}\n",
		rest: "    Hound: {allOf: [{$ref: '#/components/schemas/Pet'}], properties: {petType: {const: hound}}}\n" +
			"    Cat2: {allOf: [{$ref: '#/components/schemas/Pet'}]}\n",
		want: map[string]routes{"Pet": {
			Mapping:    map[string]string{"hound": "Hound", "Hound": "Cat2", "Pet": "Pet"},
			DecodeOnly: map[string]string{"Cat2": "Cat2"},
		}},
		tags: map[string]string{"Hound": "hound", "Cat2": "Hound"},
	},
	{
		// Dog pins Cat, the name by which the source routes Cat: the pin
		// overrides no route the source gives, so Cat keeps it and Dog is
		// routed by its own name, for a decoder alone.
		name:  "a pin spelling another subtype's name leaves that name its route",
		first: petTypeBase + "      discriminator: {propertyName: petType}\n",
		rest:  pinning("Dog", "{const: Cat}") + plainCat,
		want: map[string]routes{"Pet": {
			Mapping:    map[string]string{"Pet": "Pet", "Cat": "Cat"},
			DecodeOnly: map[string]string{"Dog": "Dog"},
		}},
		tags: map[string]string{"Dog": "Cat", "Cat": "Cat"},
	},
	{
		// GitHub #2316: Kitten pins cat, which an entry spells, so its name is
		// its route, and no subtype is left unrouted.
		name:  "a subtype whose pin an entry spells routes by its name",
		first: petTypeBase + "      discriminator: {propertyName: petType, mapping: {cat: '#/components/schemas/Cat'}}\n",
		rest: "    Cat: {allOf: [{$ref: '#/components/schemas/Pet'}], type: object, properties: {petType: {const: cat}}}\n" +
			"    Kitten: {allOf: [{$ref: '#/components/schemas/Cat'}], type: object}\n",
		want: map[string]routes{"Pet": {
			Mapping:    map[string]string{"cat": "Cat", "Pet": "Pet"},
			DecodeOnly: map[string]string{"Cat": "Cat", "Kitten": "Kitten"},
		}},
		tags: map[string]string{"Cat": "cat", "Kitten": "cat"},
	},
	{
		// GitHub #2060: each spelling of one schema is a subtype tagged by its
		// name, a bare $ref among them.
		name:  "a bare $ref, its allOf and a $ref with notes are routed subtypes",
		first: "    Pet: {type: object, required: [kind], properties: {kind: {type: string}}, discriminator: {propertyName: kind}}\n",
		rest: "    A: {$ref: '#/components/schemas/Pet'}\n    B: {allOf: [{$ref: '#/components/schemas/Pet'}]}\n" +
			"    C: {$ref: '#/components/schemas/Pet', description: d}\n",
		want: map[string]routes{"Pet": {Mapping: map[string]string{"Pet": "Pet", "A": "A", "B": "B", "C": "C"}}},
		tags: map[string]string{"A": "A", "B": "B", "C": "C"},
	},
	{
		// A composes B composes A: A has no discriminated ancestor, B has A,
		// and C, below B, has A at two levels, as at the base.
		name: "a base on a composition cycle routes its own name and each subtype's",
		first: "    A:\n      allOf: [{$ref: '#/components/schemas/B'}]\n      required: [k]\n" +
			"      properties: {k: {type: string}}\n      discriminator: {propertyName: k}\n",
		rest: "    B: {allOf: [{$ref: '#/components/schemas/A'}], properties: {b: {type: string}}}\n" +
			"    C: {allOf: [{$ref: '#/components/schemas/B'}], properties: {c: {type: string}}}\n",
		want: map[string]routes{"A": {Mapping: map[string]string{"A": "A", "B": "B", "C": "C"}}},
		tags: map[string]string{"A": "", "B": "B", "C": "C"},
		told: []string{"pass/composition-cycle", "pass/composition-cycle"},
	},
}

// The three shapes of GitHub #2313: Labrador below Dog below Pet, each base
// discriminating a property of its own.
const (
	breedDog = "    Dog:\n      allOf: [{$ref: '#/components/schemas/Pet'}]\n      type: object\n" +
		"      required: [breed]\n      properties: {breed: {type: string}}\n"
	labrador = "    Labrador: {allOf: [{$ref: '#/components/schemas/Dog'}], type: object, properties: {bark: {type: boolean}}}\n"
)

// TestDiscriminatorRoutes_EachOfTwoDiscriminatorsMapsItsRoutes pins GitHub
// #2313's three shapes: each discriminator's Mapping holds every route it
// gives, so the route one gives Labrador is read off it whichever the other
// tags Labrador with. Each concrete base routes by its own name, and the
// document validates, a valid hierarchy of two discriminators drawing no
// error.
func TestDiscriminatorRoutes_EachOfTwoDiscriminatorsMapsItsRoutes(t *testing.T) {
	t.Parallel()
	for _, row := range []routeRow{
		{
			name: "no entries", first: petTypeBase + "      discriminator: {propertyName: petType}\n",
			rest: breedDog + "      discriminator: {propertyName: breed}\n" + labrador,
			want: map[string]routes{
				"Pet": {Mapping: map[string]string{"Pet": "Pet", "Dog": "Dog", "Labrador": "Labrador"}},
				"Dog": {Mapping: map[string]string{"Dog": "Dog", "Labrador": "Labrador"}},
			},
			tags: map[string]string{"Dog": "Dog", "Labrador": "Labrador"},
		},
		{
			name: "the nearer writes an entry", first: petTypeBase + "      discriminator: {propertyName: petType}\n",
			rest: breedDog + "      discriminator: {propertyName: breed, mapping: {lab: '#/components/schemas/Labrador'}}\n" + labrador,
			want: map[string]routes{
				"Pet": {Mapping: map[string]string{"Pet": "Pet", "Dog": "Dog", "Labrador": "Labrador"}},
				"Dog": {
					Mapping:    map[string]string{"Dog": "Dog", "lab": "Labrador"},
					DecodeOnly: map[string]string{"Labrador": "Labrador"},
				},
			},
			tags: map[string]string{"Dog": "Dog", "Labrador": "lab"},
		},
		{
			name: "the further writes entries",
			first: petTypeBase + "      discriminator:\n        propertyName: petType\n" +
				"        mapping: {lab: '#/components/schemas/Labrador', dog: '#/components/schemas/Dog'}\n",
			rest: breedDog + "      discriminator: {propertyName: breed}\n" + labrador,
			want: map[string]routes{
				"Pet": {
					Mapping:    map[string]string{"Pet": "Pet", "lab": "Labrador", "dog": "Dog"},
					DecodeOnly: map[string]string{"Dog": "Dog", "Labrador": "Labrador"},
				},
				"Dog": {Mapping: map[string]string{"Dog": "Dog", "Labrador": "Labrador"}},
			},
			tags: map[string]string{"Dog": "dog", "Labrador": "lab"},
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			assertRouteRow(t, row)
		})
	}
}

// TestDiscriminatorRoutes_AUnionRoutesEveryRouteTheSourceGives pins a union
// discriminator's two maps (GitHub #1863, #1798): Mapping holds each entry and
// the route implied to each variant no entry routes, and DecodeOnlyRoutes the
// name of each variant an entry routes under another key, or whose name
// inference replaces, whether or not the variant admits it. A name an entry
// keys to another variant routes there alone, and a variant no route reaches
// draws validation's info.
func TestDiscriminatorRoutes_AUnionRoutesEveryRouteTheSourceGives(t *testing.T) {
	t.Parallel()
	for _, row := range unionRows {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			assertRouteRow(t, row)
		})
	}
}

// Shared union variants: Dog and Cat leaving kind a plain string.
const (
	kindDog = "    Dog: {type: object, required: [kind, bark], properties: {kind: {type: string}, bark: {type: string}}}\n"
	kindCat = "    Cat: {type: object, required: [kind, name], properties: {kind: {type: string}, name: {type: string}}}\n"
	dogCat  = "      oneOf: [{$ref: '#/components/schemas/Dog'}, {$ref: '#/components/schemas/Cat'}]\n"
)

// pinnedVariant declares name as an object pinning kind to pin.
func pinnedVariant(name, pin string) string {
	return "    " + name + ": {type: object, required: [kind], properties: {kind: " + pin + "}}\n"
}

var unionRows = []routeRow{
	{
		name: "an entry routes a variant under a key, the name decode-only", version: "3.0.3",
		first: "    Pet:\n" + dogCat + "      discriminator: {propertyName: kind, mapping: {dog: '#/components/schemas/Dog'}}\n",
		rest:  kindDog + kindCat,
		want: map[string]routes{"Pet": {
			Mapping:    map[string]string{"dog": "Dog", "Cat": "Cat"},
			DecodeOnly: map[string]string{"Dog": "Dog"},
		}},
	},
	{
		name: "the name stays decode-only beside a default", version: "3.2.0",
		first: "    Pet:\n      oneOf: [{$ref: '#/components/schemas/Dog'}, {$ref: '#/components/schemas/Cat'}, " +
			"{$ref: '#/components/schemas/Other'}]\n      discriminator: {propertyName: kind, " +
			"mapping: {dog: '#/components/schemas/Dog'}, defaultMapping: '#/components/schemas/Other'}\n",
		rest: kindDog + kindCat +
			"    Other: {type: object, required: [kind, color], properties: {kind: {type: string}, color: {type: string}}}\n",
		want: map[string]routes{"Pet": {
			Mapping:    map[string]string{"dog": "Dog", "Cat": "Cat", "Other": "Other"},
			DecodeOnly: map[string]string{"Dog": "Dog"},
		}},
	},
	{
		// The golden spec's shape: entries route every variant under another
		// key, one variant pinning its tag to a value refusing its name, one
		// leaving it a plain string. Both names are routes.
		name: "every name an entry routes elsewhere is decode-only, admitted or not",
		first: "    Link:\n      oneOf: [{$ref: '#/components/schemas/Physical'}, {$ref: '#/components/schemas/Virtual'}]\n" +
			"      discriminator:\n        propertyName: kind\n" +
			"        mapping: {direct: '#/components/schemas/Physical', partner: '#/components/schemas/Virtual'}\n",
		rest: pinnedVariant("Physical", "{type: string, enum: [direct]}") + pinnedVariant("Virtual", "{type: string}"),
		want: map[string]routes{"Link": {
			Mapping:    map[string]string{"direct": "Physical", "partner": "Virtual"},
			DecodeOnly: map[string]string{"Physical": "Physical", "Virtual": "Virtual"},
		}},
	},
	{
		name:  "a name an entry keys to another variant routes there alone",
		first: "    U:\n" + dogCat + "      discriminator: {propertyName: kind, mapping: {dog: '#/components/schemas/Dog', Dog: '#/components/schemas/Cat'}}\n",
		rest:  kindDog + kindCat,
		want: map[string]routes{"U": {
			Mapping:    map[string]string{"dog": "Dog", "Dog": "Cat"},
			DecodeOnly: map[string]string{"Cat": "Cat"},
		}},
	},
	{
		// Dog pins dog, which Cat admits too, so nothing replaces its name, and
		// an entry keys that name to Cat: no route reaches Dog.
		name:  "a pinned variant whose name an entry keys elsewhere has no route",
		first: "    U:\n" + dogCat + "      discriminator: {propertyName: kind, mapping: {Dog: '#/components/schemas/Cat'}}\n",
		rest:  pinnedVariant("Dog", "{const: dog}") + pinnedVariant("Cat", "{type: string}"),
		want: map[string]routes{"U": {
			Mapping:    map[string]string{"Dog": "Cat"},
			DecodeOnly: map[string]string{"Cat": "Cat"},
		}},
		told: []string{"pass/discriminator-unmapped-variant"},
	},
	{
		// GitHub #1844: an inline variant has no name, and no entry routes it.
		name: "an inline variant no entry routes has no route",
		first: "    Pet:\n      discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}\n" +
			"      oneOf:\n        - $ref: '#/components/schemas/Cat'\n" +
			"        - {type: object, required: [kind, bark], properties: {kind: {type: string}, bark: {type: boolean}}}\n",
		rest: pinnedVariant("Cat", "{type: string}"),
		want: map[string]routes{"Pet": {
			Mapping:    map[string]string{"cat": "Cat"},
			DecodeOnly: map[string]string{"Cat": "Cat"},
		}},
		told: []string{"pass/discriminator-unmapped-variant"},
	},
	{
		// GitHub #1798: Dog, which no entry routes, pins dog, which no other
		// variant admits and no entry spells.
		name:  "a declared mapping's left-out variant maps the strings it pins",
		first: "    Pet:\n" + dogCat + "      discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}\n",
		rest:  pinnedVariant("Dog", "{const: dog}") + pinnedVariant("Cat", "{const: cat}"),
		want: map[string]routes{"Pet": {
			Mapping:    map[string]string{"cat": "Cat", "dog": "Dog"},
			DecodeOnly: map[string]string{"Cat": "Cat", "Dog": "Dog"},
		}},
	},
	{
		name:  "a left-out variant whose pin an entry spells keeps its name",
		first: "    Pet:\n" + dogCat + "      discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat', dog: '#/components/schemas/Cat'}}\n",
		rest:  pinnedVariant("Dog", "{const: dog}") + pinnedVariant("Cat", "{const: cat}"),
		want: map[string]routes{"Pet": {
			Mapping:    map[string]string{"cat": "Cat", "dog": "Cat", "Dog": "Dog"},
			DecodeOnly: map[string]string{"Cat": "Cat"},
		}},
	},
	{
		// With no mapping, inference maps both of Dog's pins, its name among
		// them, and replaces Cat's name, which is then decode-only.
		name:  "a name inference replaces is decode-only",
		first: "    U:\n" + dogCat + "      discriminator: {propertyName: kind}\n",
		rest:  pinnedVariant("Dog", "{type: string, enum: [Dog, dog]}") + pinnedVariant("Cat", "{const: cat}"),
		want: map[string]routes{"U": {
			Mapping:    map[string]string{"Dog": "Dog", "dog": "Dog", "cat": "Cat"},
			DecodeOnly: map[string]string{"Cat": "Cat"},
		}},
	},
}

// TestDiscriminatorRoutes_ADeclaredMappingInfersWhatItLeavesOut pins GitHub
// #1798's marks: the union whose left-out variants' tags inference reads is
// marked inferred and reported once at its discriminator, as an undeclared
// mapping's is, and one whose left-out variant's pin an entry spells is
// neither.
func TestDiscriminatorRoutes_ADeclaredMappingInfersWhatItLeavesOut(t *testing.T) {
	t.Parallel()
	const variants = "    Dog: {type: object, required: [kind], properties: {kind: {const: dog}}}\n" +
		"    Cat: {type: object, required: [kind], properties: {kind: {const: cat}}}\n"
	for _, c := range []struct {
		name, mapping string
		inferred      bool
	}{
		{"inferred", "{cat: '#/components/schemas/Cat'}", true},
		{"an entry spells the pin", "{cat: '#/components/schemas/Cat', dog: '#/components/schemas/Cat'}", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			pet := "    Pet:\n" + dogCat + "      discriminator: {propertyName: kind, mapping: " + c.mapping + "}\n"
			for _, doc := range discriminatedOrders(t, "3.1.0", pet, variants) {
				union := openapitest.RequireKind[*ir.Union](t, typeByName(doc, "Pet"))
				assert.Equal(t, c.inferred, strings.Contains(string(union.Provenance.Inferred), "discriminator-inference"),
					"inferred: %q", union.Provenance.Inferred)
				want := 0
				if c.inferred {
					want = 1
				}
				assert.Len(t, diagsAtPointer(doc.Diagnostics, diag.InferredDiscriminator, "/components/schemas/Pet/discriminator"), want)
			}
		})
	}
}

// TestDiscriminatorRoutes_ANameTheTagRefusesIsNoMappingKey pins both branches
// of a subtype's reading: one pinning strings maps them and leaves its name
// decode-only, and one pinning none whose tag member refuses its name has the
// name decode-only, so neither is a key an encoder writes and both are routed.
// The second reads the refusal through value admission, which the member
// fold's reader gives.
func TestDiscriminatorRoutes_ANameTheTagRefusesIsNoMappingKey(t *testing.T) {
	t.Parallel()
	for _, row := range []routeRow{
		{
			name: "pinned", first: petTypeBase + "      discriminator: {propertyName: petType}\n",
			rest: pinning("Dog", "{type: string, enum: [dog, hound]}") + pinning("Cat", "{const: cat}"),
			want: map[string]routes{"Pet": {
				Mapping:    map[string]string{"Pet": "Pet", "dog": "Dog", "hound": "Dog", "cat": "Cat"},
				DecodeOnly: map[string]string{"Dog": "Dog", "Cat": "Cat"},
			}},
		},
		{
			name: "refusing without a pin", first: petTypeBase + "      discriminator: {propertyName: petType}\n",
			rest: pinning("Dog", "{type: string, minLength: 4}") + plainCat,
			want: map[string]routes{"Pet": {
				Mapping:    map[string]string{"Pet": "Pet", "Cat": "Cat"},
				DecodeOnly: map[string]string{"Dog": "Dog"},
			}},
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			assertRouteRow(t, row)
		})
	}
}

// TestDiscriminatorRoutes_KeptEntriesShareOneObject pins where a model keeps
// the routes it sets aside: every entry routing to neither it nor a subtype
// under one openapi:discriminator/mapping object, spelled as the source's
// mapping writes them, each naming the type it lowered to and reported once
// at its value, and the entries routing to subtypes typed, in either
// declaration order.
func TestDiscriminatorRoutes_KeptEntriesShareOneObject(t *testing.T) {
	t.Parallel()
	pet := petTypeBase + "      discriminator:\n        propertyName: petType\n" +
		"        mapping: {a: '#/components/schemas/A', b: B, dog: '#/components/schemas/Dog'}\n"
	rest := plainDog + "    A: {type: object, properties: {x: {type: string}}}\n    B: {type: object, properties: {y: {type: string}}}\n"
	for _, doc := range discriminatedOrders(t, "3.1.0", pet, rest) {
		requireVerified(t, doc)
		assert.Equal(t, routes{Mapping: map[string]string{"dog": "Dog", "Pet": "Pet"}, DecodeOnly: map[string]string{"Dog": "Dog"}},
			routesOf(t, doc, "Pet"))
		kept := typeByName(doc, "Pet").Common().Unmodeled[schema.KeptMappingKey]
		assert.Equal(t, ir.ReasonUnimplemented, kept.Reason)
		assert.JSONEq(t, `{"a": "#/components/schemas/A", "b": "B"}`, string(kept.Value))
		assert.Equal(t, map[jsontext.Pointer]ir.TypeID{"/a": componentID("A"), "/b": componentID("B")}, kept.Targets)
		assert.Equal(t, ir.Provenance{Pointer: "/components/schemas/Pet/discriminator/mapping"}, kept.Provenance)
		for _, key := range []string{"a", "b"} {
			assert.Len(t, diagsAtPointer(doc.Diagnostics, diag.UnmodeledConstruct, "/components/schemas/Pet/discriminator/mapping/"+key), 1)
		}
	}
}

// TestDiscriminatorRoutes_APinSpellingANameMapsNothing pins that a string a
// subtype pins which is another subtype's name does not override that subtype's
// route: Cat keeps its name in Mapping, while Dog's name moves to
// DecodeOnlyRoutes under discriminator-inference (marking the base inferred); a
// subtype pinning its own name changes no route and leaves Inferred empty.
func TestDiscriminatorRoutes_APinSpellingANameMapsNothing(t *testing.T) {
	t.Parallel()
	pet := petTypeBase + "      discriminator: {propertyName: petType}\n"
	for _, doc := range discriminatedOrders(t, "3.1.0", pet, pinning("Dog", "{const: Cat}")+plainCat) {
		model := openapitest.RequireKind[*ir.Model](t, typeByName(doc, "Pet"))
		assert.Equal(t, ir.Inferred("discriminator-inference"), model.Provenance.Inferred, "Dog's name demoted to DecodeOnlyRoutes")
		assert.Equal(t, componentID("Cat"), model.Discriminator.Mapping["Cat"])
		assert.Equal(t, componentID("Dog"), model.Discriminator.DecodeOnlyRoutes["Dog"])
	}
	for _, doc := range discriminatedOrders(t, "3.1.0", pet, pinning("Dog", "{const: Dog}")+plainCat) {
		model := openapitest.RequireKind[*ir.Model](t, typeByName(doc, "Pet"))
		assert.Empty(t, model.Provenance.Inferred, "pinning own name changes no route")
		assert.Equal(t, componentID("Dog"), model.Discriminator.Mapping["Dog"])
	}
}
