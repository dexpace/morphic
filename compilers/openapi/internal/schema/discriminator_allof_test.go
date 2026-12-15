// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"fmt"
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

func TestAllOf_DiscriminatorSubtypeValue(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Pet:
      type: object
      discriminator:
        propertyName: petType
        mapping:
          kitty: "#/components/schemas/Cat"
      properties:
        petType: {type: string}
    Cat:
      allOf:
        - {$ref: "#/components/schemas/Pet"}
        - type: object
          properties:
            meow: {type: string}
    Dog:
      allOf:
        - {$ref: "#/components/schemas/Pet"}
        - type: object
          properties:
            bark: {type: string}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	pet, ok := doc.Types[componentID("Pet")].(*ir.Model)
	require.True(t, ok, "Pet should be a model")
	require.NotNil(t, pet.Discriminator, "the base carries the discriminator")
	assert.Empty(t, pet.DiscriminatorValue, "the base itself has no wire tag value")

	cat, ok := doc.Types[componentID("Cat")].(*ir.Model)
	require.True(t, ok, "Cat should be a model")
	assert.Equal(t, componentID("Pet"), cat.Base.Target)
	assert.Equal(t, "kitty", cat.DiscriminatorValue,
		"mapping key pointing at Cat becomes its wire tag value")

	dog, ok := doc.Types[componentID("Dog")].(*ir.Model)
	require.True(t, ok, "Dog should be a model")
	assert.Equal(t, componentID("Pet"), dog.Base.Target)
	assert.Equal(t, "Dog", dog.DiscriminatorValue,
		"a subtype absent from the mapping falls back to its schema name")
}

// TestAllOf_InlineSubtypeHasNoImplicitDiscriminatorValue pins GitHub #517.
// OpenAPI's implicit discriminator mapping names a subtype by its component
// schema name; an inline subtype — declared here as a property, once keyed like
// the unrelated component Dog and once keyed like nothing in the document —
// has no schema name of its own and so gets no implicit tag. Before the fix the
// fallback read the subtype's pointer's last token instead, so Kennel's "Dog"
// property claimed the same tag as the component Dog, and its "pet" property
// claimed its own property key as a tag the document never assigned.
func TestAllOf_InlineSubtypeHasNoImplicitDiscriminatorValue(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Pet:
      type: object
      required: [kind]
      properties:
        kind: {type: string}
      discriminator:
        propertyName: kind
    Dog:
      allOf:
        - $ref: '#/components/schemas/Pet'
      type: object
      properties:
        bark: {type: string}
    Kennel:
      type: object
      properties:
        Dog:
          allOf:
            - $ref: '#/components/schemas/Pet'
          type: object
          properties:
            woof: {type: string}
        pet:
          allOf:
            - $ref: '#/components/schemas/Pet'
          type: object
          properties:
            meow: {type: string}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	kennelDog := ir.TypeID("type/anonymous/components/schemas/Kennel/properties/Dog")
	kennelPet := ir.TypeID("type/anonymous/components/schemas/Kennel/properties/pet")
	want := map[ir.TypeID]string{
		componentID("Dog"): "Dog",
		kennelDog:          "",
		kennelPet:          "",
	}
	got := discriminatorValues(t, doc, componentID("Dog"), kennelDog, kennelPet)
	assert.Empty(t, cmp.Diff(want, got),
		"the component keeps its implicit tag; neither inline subtype gets one")
}

// TestAllOf_ExtensionSubtypeIsTaggedOnlyByAMapping pins GitHub #572: a subtype
// declared under an extension and reached by $ref is no component schema, so a
// mapping entry tags it and nothing else does. A pointer under components/x-shared
// has a component entry's shape, so that host is what holds the implicit tag to
// ids.ComponentSchema's state: Dog must not answer to a name no schema has.
func TestAllOf_ExtensionSubtypeIsTaggedOnlyByAMapping(t *testing.T) {
	t.Parallel()
	const subtypes = `%[1]sCat: {allOf: [{$ref: '#/components/schemas/Pet'}], type: object, properties: {purr: {type: string}}}
%[1]sDog: {allOf: [{$ref: '#/components/schemas/Pet'}], type: object, properties: {bark: {type: string}}}
`
	for _, testCase := range []struct{ name, host, section string }{
		{"a root extension", "x-lib", "x-lib:\n" + fmt.Sprintf(subtypes, "  ")},
		{"another component kind", "components/x-shared", "  x-shared:\n" + fmt.Sprintf(subtypes, "    ")},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(`    Holder:
      type: object
      properties:
        c: {$ref: '#/%[1]s/Cat'}
        d: {$ref: '#/%[1]s/Dog'}
    Pet:
      type: object
      required: [kind]
      properties:
        kind: {type: string}
      discriminator:
        propertyName: kind
        mapping:
          cat: '#/%[1]s/Cat'
`, testCase.host))+testCase.section)
			assert.Empty(t, diags)

			cat := ir.TypeID("type/anonymous/" + testCase.host + "/Cat")
			dog := ir.TypeID("type/anonymous/" + testCase.host + "/Dog")
			assert.Empty(t, cmp.Diff(map[ir.TypeID]string{cat: "cat", dog: ""}, discriminatorValues(t, doc, cat, dog)),
				"the mapping tags Cat, and no name is implicit for Dog (-want +got)")
			pet, ok := doc.Types[componentID("Pet")].(*ir.Model)
			require.True(t, ok, "Pet lowers to a model")
			require.NotNil(t, pet.Discriminator)
			assert.Empty(t, cmp.Diff(map[string]ir.TypeID{"cat": cat, "Pet": componentID("Pet")}, pet.Discriminator.Mapping),
				"the base's mapping names the subtype's own node, and the concrete base by its name (-want +got)")
		})
	}
}

// TestAllOf_InlineSubtypeDiscriminatorValueFromMapping pins the path the #517
// fix leaves untouched: a mapping entry can still name an inline subtype by
// JSON reference, and mappingTagsFor — not subtypeDiscriminatorValue's
// implicit-name fallback — is what gives it that tag.
func TestAllOf_InlineSubtypeDiscriminatorValueFromMapping(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Kennel:
      type: object
      properties:
        Dog:
          allOf:
            - $ref: '#/components/schemas/Pet'
          type: object
          properties:
            woof: {type: string}
        pet:
          allOf:
            - $ref: '#/components/schemas/Pet'
          type: object
          properties:
            meow: {type: string}
    Pet:
      type: object
      required: [kind]
      properties:
        kind: {type: string}
      discriminator:
        propertyName: kind
        mapping:
          woofer: '#/components/schemas/Kennel/properties/Dog'
    Dog:
      allOf:
        - $ref: '#/components/schemas/Pet'
      type: object
      properties:
        bark: {type: string}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	kennelDog := ir.TypeID("type/anonymous/components/schemas/Kennel/properties/Dog")
	kennelPet := ir.TypeID("type/anonymous/components/schemas/Kennel/properties/pet")
	want := map[ir.TypeID]string{
		componentID("Dog"): "Dog",
		kennelDog:          "woofer",
		kennelPet:          "",
	}
	got := discriminatorValues(t, doc, componentID("Dog"), kennelDog, kennelPet)
	assert.Empty(t, cmp.Diff(want, got),
		"a mapping entry names Kennel's inline Dog by JSON reference; pet still gets no implicit tag")

	pet, ok := doc.Types[componentID("Pet")].(*ir.Model)
	require.True(t, ok, "Pet should be a model")
	require.NotNil(t, pet.Discriminator)
	assert.Equal(t, map[string]ir.TypeID{"woofer": kennelDog, "Dog": componentID("Dog"), "Pet": componentID("Pet")},
		pet.Discriminator.Mapping,
		"the base's own mapping resolves the same inline subtype the tag was read from, beside the routes names give")
}

// TestAllOf_DiscriminatorValueFromDistantMapping pins the mapping-key spelling of
// a tag at depth: the root names a grandchild explicitly, and the grandchild's own
// branch is an intermediate that declares no discriminator, so the key is only
// reachable by walking past the immediate parent (GitHub #305).
//
// The conformance case discriminator-transitive.yaml witnesses the same walk.
func TestAllOf_DiscriminatorValueFromDistantMapping(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Pet:
      type: object
      required: [petType]
      properties: {petType: {type: string}}
      discriminator:
        propertyName: petType
        mapping:
          dog: '#/components/schemas/Dog'
          puppy: '#/components/schemas/Puppy'
    Dog:
      allOf:
        - {$ref: '#/components/schemas/Pet'}
      properties: {bark: {type: boolean}}
    Puppy:
      allOf:
        - {$ref: '#/components/schemas/Dog'}
      properties: {weeks: {type: integer}}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	dog := typeByName(doc, "Dog").(*ir.Model)
	assert.Equal(t, "dog", dog.DiscriminatorValue, "the direct child takes its own mapping key")

	puppy := typeByName(doc, "Puppy").(*ir.Model)
	require.NotNil(t, puppy.Base)
	assert.Equal(t, componentID("Dog"), puppy.Base.Target,
		"Puppy composes Dog, which declares no discriminator of its own")
	assert.Equal(t, "puppy", puppy.DiscriminatorValue,
		"the key Pet's mapping spells for Puppy survives the intermediate")
}

// TestAllOf_DiscriminatorValueFromNearestAncestor pins which of two discriminated
// ancestors supplies the tag when both mappings name the same subtype. The walk
// is level by level so the answer is the nearer one, rather than whichever chain
// happened to be walked first — a subtype's own hierarchy outranks one it reaches
// only through a longer composition.
func TestAllOf_DiscriminatorValueFromNearestAncestor(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Far:
      type: object
      properties: {k: {type: string}}
      discriminator:
        propertyName: k
        mapping: {far: '#/components/schemas/Leaf'}
    Mid:
      allOf:
        - {$ref: '#/components/schemas/Far'}
      properties: {m: {type: string}}
    Near:
      type: object
      properties: {n: {type: string}}
      discriminator:
        propertyName: n
        mapping: {near: '#/components/schemas/Leaf'}
    Leaf:
      allOf:
        - {$ref: '#/components/schemas/Mid'}
        - {$ref: '#/components/schemas/Near'}
      properties: {l: {type: string}}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	leaf := typeByName(doc, "Leaf").(*ir.Model)
	assert.Equal(t, "near", leaf.DiscriminatorValue,
		"Near is one hop up and Far two, so Near's mapping key wins")
}

// TestAllOf_DiscriminatorValueUndiscriminatedChain is the boundary of the
// ancestor walk: composing at any depth is not on its own a reason to carry a
// tag. Without this, a walk that fell back to the implicit schema name whenever
// it found a base would stamp every composed model in the document.
func TestAllOf_DiscriminatorValueUndiscriminatedChain(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Plant:
      type: object
      properties: {stem: {type: string}}
    Shrub:
      allOf:
        - {$ref: '#/components/schemas/Plant'}
      properties: {twigs: {type: integer}}
    Sapling:
      allOf:
        - {$ref: '#/components/schemas/Shrub'}
      properties: {rings: {type: integer}}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	for _, name := range []string{"Shrub", "Sapling"} {
		model := typeByName(doc, name).(*ir.Model)
		require.NotNil(t, model.Base, "%s composes a base", name)
		assert.Empty(t, model.DiscriminatorValue,
			"%s has no discriminated ancestor at any depth", name)
	}
}

// TestAllOf_DiscriminatorValueCyclicComposition drives the ancestor walk over a
// composition cycle. Nothing upstream refuses one — this spec compiles without an
// error diagnostic — so the walk meets it, and the visited set rather than the
// depth cap is what has to stop it.
//
// The fan-out is what makes that a real claim: every schema composes every other,
// so a walk that re-entered a schema it had already left would branch five ways
// per level for the length of the cap instead of terminating.
func TestAllOf_DiscriminatorValueCyclicComposition(t *testing.T) {
	t.Parallel()
	const n = 6
	var builder strings.Builder
	for i := range n {
		refs := make([]string, 0, n-1)
		for j := range n {
			if j != i {
				refs = append(refs, fmt.Sprintf("{$ref: '#/components/schemas/X%d'}", j))
			}
		}
		fmt.Fprintf(&builder, "    X%d:\n      allOf: [%s]\n      properties: {p%d: {type: string}}\n",
			i, strings.Join(refs, ", "), i)
	}
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(builder.String()))
	openapitest.RequireNoErrorDiags(t, diags)

	for i := range n {
		name := fmt.Sprintf("X%d", i)
		model, ok := typeByName(doc, name).(*ir.Model)
		require.True(t, ok, "%s lowers to a Model", name)
		assert.Empty(t, model.DiscriminatorValue, "%s has no discriminated ancestor", name)
	}
}

// TestAllOf_DiscriminatorValueSelfAncestorInCycle pins that a composition cycle
// does not make a schema one of its own ancestors. A declares the discriminator
// and composes B, which composes A back, so walking A's ancestors comes round to
// A — whose mapping names A. A hierarchy of one schema above itself is
// not a hierarchy, so the walk skips the schema it started from.
func TestAllOf_DiscriminatorValueSelfAncestorInCycle(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    A:
      allOf: [{$ref: '#/components/schemas/B'}]
      required: [k]
      properties: {k: {type: string}}
      discriminator:
        propertyName: k
        mapping:
          selfkey: '#/components/schemas/A'
    B:
      allOf: [{$ref: '#/components/schemas/A'}]
      properties: {b: {type: string}}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	a, ok := typeByName(doc, "A").(*ir.Model)
	require.True(t, ok, "A lowers to a Model")
	require.NotNil(t, a.Discriminator, "A anchors the hierarchy it declares")
	assert.Empty(t, a.DiscriminatorValue,
		"and takes no tag from its own mapping by way of the cycle")
}

// TestAllOf_DiscriminatorValueTagsAChainOfAnyDepth pins that the climb to a
// discriminated ancestor stops at no depth: the leaf of a chain one hop and
// five hops past the 256 levels the climb once stopped at carries its name,
// which the root's Mapping routes, as the leaf of a shallower chain does.
func TestAllOf_DiscriminatorValueTagsAChainOfAnyDepth(t *testing.T) {
	t.Parallel()
	for _, hops := range []int{255, 257, 261} {
		t.Run(fmt.Sprintf("%d hops", hops), func(t *testing.T) {
			t.Parallel()
			var builder strings.Builder
			builder.WriteString("    Root:\n      type: object\n      properties: {k: {type: string}}\n" +
				"      discriminator: {propertyName: k}\n")
			prev := "Root"
			for i := range hops {
				fmt.Fprintf(&builder, "    S%d:\n      allOf: [{$ref: '#/components/schemas/%s'}]\n"+
					"      properties: {p%d: {type: string}}\n", i, prev, i)
				prev = fmt.Sprintf("S%d", i)
			}
			doc, diags := parseFull(t, openapitest.ComponentSpec(builder.String()))
			openapitest.RequireNoErrorDiags(t, diags)

			leaf := typeByName(doc, prev).(*ir.Model)
			assert.Equal(t, prev, leaf.DiscriminatorValue, "%s is %d hops below the discriminated root", prev, hops)
			root := typeByName(doc, "Root").(*ir.Model)
			require.NotNil(t, root.Discriminator)
			assert.Equal(t, componentID(prev), root.Discriminator.Mapping[prev], "the root routes the leaf by its name")
		})
	}
}

func TestAllOf_ModelWithOwnDiscriminator(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Base:
      allOf:
        - {$ref: '#/components/schemas/Common'}
      discriminator: {propertyName: kind}
      properties: {kind: {type: string}}
    Common: {type: object, properties: {id: {type: string}}}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	base := typeByName(doc, "Base").(*ir.Model)
	require.NotNil(t, base.Discriminator, "allOf model may declare its own discriminator")
	assert.NotEmpty(t, base.Discriminator.Property)
}

func TestAllOf_BoolRefEntryHasNoDiscriminator(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    BoolComp: false
    Sub:
      allOf:
        - {$ref: '#/components/schemas/BoolComp'}
        - {type: object, properties: {a: {type: string}}}
`)
	doc, diags := schema.LowerSpec(t, spec)
	require.NotNil(t, doc)
	sub := typeByName(doc, "Sub").(*ir.Model)
	assert.Empty(t, sub.DiscriminatorValue, "a bool-schema ref target anchors no hierarchy")
	_ = diags
}

// TestAllOf_DiscriminatorAliasTagIsOrderInvariant pins that a subtype two mapping
// keys name takes the same tag whichever key is written first (GitHub #410).
// Model.DiscriminatorValue holds one value, and a mapping is unordered, so the
// key it holds must be chosen by a rule the source order cannot reach: the
// smallest in byte order. The base keeps every key, so nothing is lost, and the
// choice is reported so a reader knows the subtype's tag set is wider than
// the field shows.
func TestAllOf_DiscriminatorAliasTagIsOrderInvariant(t *testing.T) {
	t.Parallel()
	const base = `    Pet:
      type: object
      required: [k]
      properties: {k: {type: string}}
      discriminator:
        propertyName: k
        mapping:
`
	const sub = `    Dog:
      allOf: [{$ref: '#/components/schemas/Pet'}]
      properties: {bark: {type: boolean}}
`
	const alpha = "          alpha: '#/components/schemas/Dog'\n"
	const zulu = "          zulu: '#/components/schemas/Dog'\n"

	for _, testCase := range []struct{ name, mapping string }{
		{"zulu first", zulu + alpha},
		{"alpha first", alpha + zulu},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(base+testCase.mapping+sub))
			openapitest.RequireNoErrorDiags(t, diags)

			dog, ok := doc.Types[componentID("Dog")].(*ir.Model)
			require.True(t, ok, "Dog should be a model")
			assert.Equal(t, "alpha", dog.DiscriminatorValue,
				"the smallest key in byte order, whichever was written first")

			pet, ok := doc.Types[componentID("Pet")].(*ir.Model)
			require.True(t, ok, "Pet should be a model")
			assert.Equal(t, map[string]ir.TypeID{"alpha": componentID("Dog"), "zulu": componentID("Dog"), "Pet": componentID("Pet")},
				pet.Discriminator.Mapping, "the base keeps both keys, beside its own name")

			assert.True(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/Dog"),
				"the choice is reported at the subtype: %+v", diags)
			assert.True(t, openapitest.HasDiagAt(diags, diag.DegradedConstruct, ir.SeverityInfo),
				"as information, since the base's mapping loses nothing")
		})
	}
}

// discriminatorValues reads the DiscriminatorValue of every Model named in
// typeIDs off doc, so a mismatch anywhere in the set shows every id at once
// rather than only the first one asserted.
func discriminatorValues(t *testing.T, doc *ir.Document, typeIDs ...ir.TypeID) map[ir.TypeID]string {
	t.Helper()
	got := make(map[ir.TypeID]string, len(typeIDs))
	for _, id := range typeIDs {
		model, ok := doc.Types[id].(*ir.Model)
		require.True(t, ok, "%s should be a model", id)
		got[id] = model.DiscriminatorValue
	}
	return got
}

// TestAllOf_AnEntrysDiscriminatorKeepsWhatItsFlatTwinKeeps holds a
// discriminator an allOf entry writes, which the Model the allOf composes
// holds, to keeping the keys OpenAPI defines for no Discriminator Object and
// its extensions under the keys and reasons the discriminator written flat
// keeps them, each at the pointer it is written at, in every spelling and in
// either order.
func TestAllOf_AnEntrysDiscriminatorKeepsWhatItsFlatTwinKeeps(t *testing.T) {
	t.Parallel()
	const rest = "type: object, required: [dogType], properties: {dogType: {type: string}}"
	const part = "discriminator: {propertyName: dogType, required: [dogType], x-ext: 1}"
	spellings := openapitest.Spellings(rest, part)
	for spelling, text := range openapitest.Reversed(rest, part) {
		spellings[spelling+"Reversed"] = text
	}
	var written strings.Builder
	for spelling, text := range spellings {
		written.WriteString("    " + spelling + ": " + text + "\n")
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
	openapitest.RequireNoErrorDiags(t, diags)
	want := map[string]ir.UnmodeledReason{"openapi:discriminator/required": ir.ReasonOutOfScope, "openapi:discriminator/x-ext": ir.ReasonVendorExtension}
	for spelling := range spellings {
		model, ok := typeByName(doc, spelling).(*ir.Model)
		require.True(t, ok, "%s: got %T", spelling, typeByName(doc, spelling))
		require.NotNil(t, model.Discriminator, spelling)
		got := map[string]ir.UnmodeledReason{}
		for key, entry := range model.Unmodeled {
			got[key] = entry.Reason
			assert.True(t, strings.HasSuffix(string(entry.Provenance.Pointer), "/discriminator/"+strings.TrimPrefix(key, "openapi:discriminator/")),
				"%s: %s at %s", spelling, key, entry.Provenance.Pointer)
		}
		assert.Equal(t, want, got, spelling)
	}
}
