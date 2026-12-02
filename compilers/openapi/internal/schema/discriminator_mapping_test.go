// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// TestDiscriminatorMapping_InlineTargetResolvesInEitherOrder pins that a
// discriminator mapping, or a 3.2 defaultMapping, naming an inline position
// resolves whichever is declared first: the base carrying the discriminator, or
// the schema enclosing the target. With the base first the target was not yet
// built when the mapping was read, so the entry was dropped as unresolved
// (GitHub #530). The two-order harness proves both orders only for the targets
// the committed specs hold; a row here pins each kind of target.
//
// Each row's spec is written base-first, the order that failed; the other order
// moves the base's block after the owner's.
func TestDiscriminatorMapping_InlineTargetResolvesInEitherOrder(t *testing.T) {
	t.Parallel()

	const subBody = `{allOf: [{$ref: '#/components/schemas/Pet'}], type: object, properties: {woof: {type: string}}}`
	// pet is the discriminated base, entry its mapping or defaultMapping line.
	pet := func(entry string) string {
		return `    Pet:
      type: object
      required: [kind]
      properties: {kind: {type: string}}
      discriminator:
        propertyName: kind
        ` + entry + "\n"
	}
	mapping := func(target string) string { return pet(`mapping: {woofer: '#` + target + `'}`) }
	spec32 := func(schemas string) string { return openapitest.ComponentSpecVer("3.2.0", schemas) }

	const (
		propertyTarget = "/components/schemas/Kennel/properties/Dog"
		itemsTarget    = "/components/schemas/Kennel/items"
		keywordTarget  = "/components/schemas/Kennel/properties/items/items"
		defsTarget     = "/components/schemas/Kennel/$defs/Dog"
		pathsBase      = "/paths/~1a/get/responses/200/content/application~1json/schema"
		pathsTarget    = "/paths/~1b/get/responses/200/content/application~1json/schema/items"
	)
	ownerProperty := `    Kennel:
      type: object
      properties:
        Dog: ` + subBody + "\n"
	ownerItems := `    Kennel:
      type: array
      items: ` + subBody + "\n"
	ownerKeywordKey := `    Kennel:
      type: object
      properties:
        items:
          type: array
          items: ` + subBody + "\n"
	ownerDefs := `    Kennel:
      type: object
      $defs:
        Dog: ` + subBody + "\n"
	pathBase := `  /a:
    get:
      operationId: getA
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                type: object
                required: [kind]
                properties: {kind: {type: string}}
                discriminator:
                  propertyName: kind
                  mapping: {woofer: '#` + pathsTarget + `'}
`
	pathOwner := `  /b:
    get:
      operationId: getB
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                type: array
                items:
                  allOf: [{$ref: '#` + pathsBase + `'}]
                  type: object
                  properties: {woof: {type: string}}
`

	cases := []struct {
		name             string
		spec             func(string) string
		base, owner      string
		baseID, targetID ir.TypeID
		wantDefault      bool
	}{
		{"a property", openapitest.ComponentSpec, mapping(propertyTarget), ownerProperty,
			componentID("Pet"), "type/anonymous" + propertyTarget, false},
		{"items", openapitest.ComponentSpec, mapping(itemsTarget), ownerItems,
			componentID("Pet"), "type/anonymous" + itemsTarget, false},
		{"a keyword-named key", openapitest.ComponentSpec, mapping(keywordTarget), ownerKeywordKey,
			componentID("Pet"), "type/anonymous" + keywordTarget, false},
		{"a $defs entry", openapitest.ComponentSpec, mapping(defsTarget), ownerDefs,
			componentID("Pet"), "type/anonymous" + defsTarget, false},
		{"a 3.2 defaultMapping", spec32, pet(`defaultMapping: '#` + propertyTarget + `'`), ownerProperty,
			componentID("Pet"), "type/anonymous" + propertyTarget, true},
		{"a /paths inline subtype", openapitest.PathsSpec, pathBase, pathOwner,
			"type/anonymous" + pathsBase, "type/anonymous" + pathsTarget, false},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			first, diags := parseFull(t, testCase.spec(testCase.base+testCase.owner))
			openapitest.RequireNoErrorDiags(t, diags)
			last, diags := parseFull(t, testCase.spec(testCase.owner+testCase.base))
			openapitest.RequireNoErrorDiags(t, diags)

			for _, doc := range []*ir.Document{first, last} {
				base, ok := doc.Types[testCase.baseID].(*ir.Model)
				require.True(t, ok, "the discriminator base is a model")
				require.NotNil(t, base.Discriminator)

				subtype, ok := doc.Types[testCase.targetID].(*ir.Model)
				require.True(t, ok, "the mapping target is a model")

				if testCase.wantDefault {
					assert.Equal(t, testCase.targetID, base.Discriminator.Default)
					// defaultMapping is the fallback for a tag the mapping does not
					// recognize, so it names no tag for its target, and an inline
					// subtype has no name to imply one (GitHub #517).
					assert.Empty(t, subtype.DiscriminatorValue)
				} else {
					assert.Equal(t, testCase.targetID, base.Discriminator.Mapping["woofer"])
					assert.Equal(t, "woofer", subtype.DiscriminatorValue)
				}
			}

			// The type registry is a map, so this is the properly order-blind
			// claim; the /paths row's operation LIST legitimately reorders with
			// its two path items, which is declaration order working as
			// designed and no part of what this test is pinning.
			assert.Empty(t, cmp.Diff(first.Types, last.Types),
				"declaring the base before or after the owner must not change the registry")
		})
	}
}

// TestDiscriminatorMapping_ToAPureRefNamesItsTarget pins GitHub #758. A
// mapping names a type, and a position that is only a $ref to another is a use
// of that one's type, so a mapping to it names what the $ref names, as a union
// variant written there does. A component is a declaration of its own and
// keeps its own node. Each row is compiled base-first and reversed: both must
// map each tag to the same type, with nothing reported, pass.Validate included.
// A model base routes itself by its own name beside.
func TestDiscriminatorMapping_ToAPureRefNamesItsTarget(t *testing.T) {
	t.Parallel()
	const subtype = "{allOf: [{$ref: '#/components/schemas/Pet'}], type: object, properties: {woof: {type: string}}}"
	pet := "    Pet:\n      type: object\n      required: [kind]\n      properties: {kind: {type: string}}\n" +
		"      discriminator: {propertyName: kind, mapping: {%s}}\n"
	union := "    Pet:\n      oneOf: [%s]\n" +
		"      discriminator: {propertyName: kind, mapping: {%s}}\n"
	for _, c := range []struct {
		name  string
		base  string
		owner string
		want  map[string]ir.TypeID
	}{
		{
			name:  "a model base's mapping to a property",
			base:  fmt.Sprintf(pet, "woofer: '#/components/schemas/Kennel/properties/Dog'"),
			owner: "    Dog: " + subtype + "\n    Kennel: {type: object, properties: {Dog: {$ref: '#/components/schemas/Dog'}}}\n",
			want:  map[string]ir.TypeID{"woofer": componentID("Dog"), "Pet": componentID("Pet")},
		},
		{
			name: "a union's mapping to its branches",
			base: fmt.Sprintf(union, "{$ref: '#/components/schemas/Cat'}, {type: object, properties: {kind: {type: string}}}",
				"c: '#/components/schemas/Pet/oneOf/0', d: '#/components/schemas/Pet/oneOf/1'"),
			owner: "    Cat: {type: object, properties: {kind: {type: string}}}\n",
			want: map[string]ir.TypeID{"c": componentID("Cat"),
				"d": "type/anonymous/components/schemas/Pet/oneOf/1"},
		},
		{
			name: "a chain of such positions",
			base: fmt.Sprintf(pet, "woofer: '#/components/schemas/Kennel/properties/a'"),
			owner: "    Dog: " + subtype + "\n    Kennel:\n      type: object\n      properties:\n" +
				"        a: {$ref: '#/components/schemas/Kennel/properties/b'}\n" +
				"        b: {$ref: '#/components/schemas/Dog'}\n",
			want: map[string]ir.TypeID{"woofer": componentID("Dog"), "Pet": componentID("Pet")},
		},
		{
			name: "a union branch naming a component alias",
			base: fmt.Sprintf(union, "{$ref: '#/components/schemas/CatAlias'}",
				"c: '#/components/schemas/Pet/oneOf/0'"),
			owner: "    Cat: {type: object, properties: {kind: {type: string}}}\n" +
				"    CatAlias: {$ref: '#/components/schemas/Cat'}\n",
			want: map[string]ir.TypeID{"c": componentID("CatAlias")},
		},
		{
			name: "a union branch naming the component keyed by the empty string",
			base: fmt.Sprintf(union, "{$ref: '#/components/schemas/'}", "c: '#/components/schemas/'"),
			owner: "    Cat: {type: object, properties: {kind: {type: string}}}\n" +
				"    '': {$ref: '#/components/schemas/Cat'}\n",
			want: map[string]ir.TypeID{"c": "type/openapi/components/schemas/"},
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			first, diags := parseFull(t, openapitest.ComponentSpec(c.base+c.owner))
			openapitest.RequireNoErrorDiags(t, diags)
			last, diags := parseFull(t, openapitest.ComponentSpec(c.owner+c.base))
			openapitest.RequireNoErrorDiags(t, diags)

			assert.Empty(t, cmp.Diff(first, last, orderInvariantIR()...))
			for _, doc := range []*ir.Document{first, last} {
				assert.Equal(t, c.want, discriminatorOf(t, doc, componentID("Pet")).Mapping)
				assert.Empty(t, routeFindings(t, doc), "every target is a variant")
			}
		})
	}
}

// TestDiscriminatorMapping_ChainOfPositionsDeeperThanCap pins the chain's
// bound as behaviour rather than as a comment, as
// TestAllOf_DiscriminatorValueChainDeeperThanCap does for the ancestor walk. A
// chain of $ref positions, or of components, longer than the bound that is no
// cycle stops at the position the bound reached, so the mapping names what is
// declared there. The chain exactly the bound long is the control: it reads
// through to Dog, and tags it.
func TestDiscriminatorMapping_ChainOfPositionsDeeperThanCap(t *testing.T) {
	t.Parallel()
	const hopCap = schema.MaxChainHops
	// Each kind writes a chain of links $refs from its first position, which
	// first names, to Dog, and names its i-th position.
	kinds := []struct {
		name, first string
		chain       func(links int) string
		at          func(i int) ir.TypeID
	}{
		{"positions", "'#/components/schemas/Kennel/properties/a0'", func(links int) string {
			var kennel strings.Builder
			kennel.WriteString("    Kennel:\n      type: object\n      properties:\n")
			for i := range links - 1 {
				fmt.Fprintf(&kennel, "        a%d: {$ref: '#/components/schemas/Kennel/properties/a%d'}\n", i, i+1)
			}
			fmt.Fprintf(&kennel, "        a%d: {$ref: '#/components/schemas/Dog'}\n", links-1)
			return kennel.String()
		}, func(i int) ir.TypeID {
			return ir.TypeID(fmt.Sprintf("type/anonymous/components/schemas/Kennel/properties/a%d", i))
		}},
		{"components", "C0", func(links int) string {
			var chain strings.Builder
			for i := range links - 1 {
				fmt.Fprintf(&chain, "    C%d: {$ref: '#/components/schemas/C%d'}\n", i, i+1)
			}
			fmt.Fprintf(&chain, "    C%d: {$ref: '#/components/schemas/Dog'}\n", links-1)
			return chain.String()
		}, func(i int) ir.TypeID { return componentID(fmt.Sprintf("C%d", i)) }},
	}
	for _, kind := range kinds {
		for _, testCase := range []struct {
			name  string
			links int
			want  ir.TypeID
			tag   string
		}{
			{"as long as the cap", hopCap, componentID("Dog"), "woofer"},
			{"beyond the cap", hopCap + 1, kind.at(hopCap), "Dog"},
		} {
			t.Run(kind.name+"/"+testCase.name, func(t *testing.T) {
				t.Parallel()
				spec := "    Pet:\n      type: object\n      required: [kind]\n      properties: {kind: {type: string}}\n" +
					"      discriminator: {propertyName: kind, mapping: {woofer: " + kind.first + "}}\n" +
					"    Dog: {allOf: [{$ref: '#/components/schemas/Pet'}], type: object, properties: {woof: {type: string}}}\n" +
					kind.chain(testCase.links)

				doc, diags := parseFull(t, openapitest.ComponentSpec(spec))

				openapitest.RequireNoErrorDiags(t, diags)
				mapping := discriminatorOf(t, doc, componentID("Pet")).Mapping
				assert.Equal(t, testCase.want, mapping["woofer"], "the first is %d $refs above Dog", testCase.links)
				assert.Equal(t, componentID("Pet"), mapping["Pet"], "the base routes itself by its name")
				dog, ok := doc.Types[componentID("Dog")].(*ir.Model)
				require.True(t, ok)
				assert.Equal(t, testCase.tag, dog.DiscriminatorValue, "a key, or Dog's name where none reaches it")
			})
		}
	}
}

// TestDiscriminatorMapping_ABrokenChainDrawsOnlyItsRefsError pins a value
// whose chain reaches a $ref that lands on no schema, or on a loop: the one
// mistake draws the one error its $ref draws where it is written, and no other
// error, pass.Validate's included, in either declaration order. A union's value
// naming the failing branch routes to the variant there, and a model's is left
// out, as nothing is declared where its chain ends. Its last position is
// lowered all the same, so a $ref only the mapping reaches is reported.
func TestDiscriminatorMapping_ABrokenChainDrawsOnlyItsRefsError(t *testing.T) {
	t.Parallel()
	const m = "/components/schemas/M/"
	union := func(key, branches, entry string) []string {
		return []string{"    M:\n      " + key + ": [" + branches + "]\n" +
			"      discriminator: {propertyName: k, " + entry + "}\n"}
	}
	ref := func(pointer string) string { return "{$ref: '#" + pointer + "'}" }
	model := func(mapping string) string {
		return "    B:\n      type: object\n      properties: {k: {type: string}}\n" +
			"      $defs: {Broken: {$ref: '#/components/schemas/Ghost', description: kept}}\n" +
			"      discriminator: {propertyName: k, mapping: {" + mapping + "}}\n"
	}
	top := map[string]ir.TypeID{"a": "type/primitive/any"}
	// A model's entry is left out, and B routes itself and C, which composes
	// it, by their names.
	ownAndC := map[string]ir.TypeID{"B": componentID("B"), "C": componentID("C")}
	tests := []struct {
		name, version, owner string
		blocks               []string
		want                 []string // each diagnostic: severity, code and pointer
		routes               map[string]ir.TypeID
	}{
		{"a branch on a loop", "3.1.0", "M", union("oneOf", ref(m+"oneOf/0"), "mapping: {a: '#"+m+"oneOf/0'}"),
			[]string{"error openapi/cyclic-ref " + m + "oneOf/0"}, top},
		{"a branch leading into a loop", "3.1.0", "M", union("oneOf", ref(m+"oneOf/1")+", "+ref(m+"oneOf/0"),
			"mapping: {a: '#"+m+"oneOf/1'}"), []string{"error openapi/cyclic-ref " + m + "oneOf/0"}, top},
		{"an anyOf branch", "3.1.0", "M", union("anyOf", ref(m+"anyOf/0"), "mapping: {a: '#"+m+"anyOf/0'}"),
			[]string{"error openapi/cyclic-ref " + m + "anyOf/0"}, top},
		{"a 3.2 defaultMapping", "3.2.0", "M", union("oneOf", ref(m+"oneOf/0"), "defaultMapping: '#"+m+"oneOf/0'"),
			[]string{"error openapi/cyclic-ref " + m + "oneOf/0"}, map[string]ir.TypeID{"default": "type/primitive/any"}},
		{"a branch to nothing", "3.1.0", "M", union("oneOf", ref("/components/schemas/Ghost"),
			"mapping: {a: '#"+m+"oneOf/0'}"), []string{"error openapi/unresolved-ref " + m + "oneOf/0"}, top},
		{"a branch to a document not read", "3.1.0", "M", union("oneOf", "{$ref: 'other.yaml#/X'}",
			"mapping: {a: '#"+m+"oneOf/0'}"), []string{"error openapi/unresolved-ref " + m + "oneOf/0"}, top},
		{"a subtype's branch on a loop", "3.1.0", "B", []string{
			"    B:\n      type: object\n      properties: {k: {type: string}}\n" +
				"      discriminator: {propertyName: k, mapping: {a: '#/components/schemas/C/allOf/0'}}\n",
			"    C: {allOf: [" + ref("/components/schemas/C/allOf/0") + ", " + ref("/components/schemas/B") + "]}\n",
		}, []string{"error openapi/cyclic-ref /components/schemas/C/allOf/0"}, ownAndC},
		{"what only the mapping reaches", "3.1.0", "B", []string{
			model("a: '#/components/schemas/B/$defs/Broken', b: '#/components/schemas/C/allOf/0'"),
			"    C: {allOf: [" + ref("/components/schemas/Ghost2") + ", " + ref("/components/schemas/B") + "]}\n",
		}, []string{"error openapi/unresolved-ref /components/schemas/B/$defs/Broken",
			"error openapi/unresolved-ref /components/schemas/C/allOf/0"}, ownAndC},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			for _, reversed := range []bool{false, true} {
				doc, diags := parseFull(t, rawSpec(testCase.version, testCase.blocks, "", reversed))
				var got []string
				for _, diagnostic := range append(diags, validated(t, doc)...) {
					if diagnostic.Severity == ir.SeverityError {
						got = append(got, fmt.Sprintf("%s %s %s", diagnostic.Severity, diagnostic.Code, diagnostic.Provenance.Pointer))
					}
				}
				slices.Sort(got)
				assert.Equal(t, testCase.want, got, "reversed %t", reversed)
				discriminator := discriminatorOf(t, doc, componentID(testCase.owner))
				routes := maps.Clone(discriminator.Mapping)
				if routes == nil {
					routes = map[string]ir.TypeID{}
				}
				if discriminator.Default != "" {
					routes["default"] = discriminator.Default
				}
				assert.Equal(t, testCase.routes, routes, "reversed %t", reversed)
			}
		})
	}
	t.Run("the last position is lowered", func(t *testing.T) {
		t.Parallel()
		src := openapitest.ComponentSpec(model("a: '#/components/schemas/B/$defs/Broken'"))
		lowerer, _ := schema.LoweredFor(t, src)
		lowerer.Diags.AppendAll(schema.LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas()))
		lowered := lowerer.Document(t)
		broken, ok := lowered.Types["type/anonymous/components/schemas/B/$defs/Broken"]
		require.True(t, ok, "only the mapping reaches $defs/Broken during lowering")
		assert.Equal(t, "kept", broken.Common().Docs.Description, "what is written beside its $ref")

		full, _ := parseFull(t, src)
		assert.NotContains(t, full.Types, ir.TypeID("type/anonymous/components/schemas/B/$defs/Broken"),
			"unreferenced broken node is pruned after reporting its failing $ref")
	})
}

// TestDiscriminatorMapping_ThroughARefNamingTheSourceByItsFileName pins a
// pure $ref position whose $ref names the source by its file name, with
// external references off: a same-document reference, read as the source, so
// the mapping reaches the schema it names in either order of its entries. Read
// as another document, it would be refused, and the mapping would name whatever
// interned the next position first.
func TestDiscriminatorMapping_ThroughARefNamingTheSourceByItsFileName(t *testing.T) {
	t.Parallel()
	pet := func(mapping string) string {
		return "    Pet:\n      type: object\n      required: [kind]\n      properties: {kind: {type: string}}\n" +
			"      discriminator: {propertyName: kind, mapping: {" + mapping + "}}\n"
	}
	const lib = "x-lib:\n  Cat: {allOf: [{$ref: '#/components/schemas/Pet'}], type: object}\n" +
		"  CatAlias: {$ref: 'spec.yaml#/x-lib/Cat'}\n"
	for _, mapping := range []string{"cat: '#/x-lib/Cat', alias: '#/x-lib/CatAlias'",
		"alias: '#/x-lib/CatAlias', cat: '#/x-lib/Cat'"} {
		doc, diags := parseFull(t, openapitest.ComponentSpec(pet(mapping))+lib)
		openapitest.RequireNoErrorDiags(t, diags)
		got := discriminatorOf(t, doc, componentID("Pet")).Mapping
		assert.Equal(t, map[string]ir.TypeID{"cat": "type/anonymous/x-lib/Cat", "alias": "type/anonymous/x-lib/Cat",
			"Pet": componentID("Pet")}, got, mapping)
	}
}

// TestDiscriminatorMapping_ToASubtypeThroughAPureRefTagsIt pins the subtype's
// side of GitHub #758: the mapping key that names a subtype through a pure
// $ref position is its discriminatorValue, in either order, not its name.
func TestDiscriminatorMapping_ToASubtypeThroughAPureRefTagsIt(t *testing.T) {
	t.Parallel()
	const base = `    Pet:
      type: object
      required: [kind]
      properties: {kind: {type: string}}
      discriminator: {propertyName: kind, mapping: {woofer: '#/components/schemas/Kennel/properties/Dog'}}
`
	const owner = `    Dog: {allOf: [{$ref: '#/components/schemas/Pet'}], type: object}
    Kennel: {type: object, properties: {Dog: {$ref: '#/components/schemas/Dog'}}}
`
	for _, spec := range []string{base + owner, owner + base} {
		doc, diags := parseFull(t, openapitest.ComponentSpec(spec))
		openapitest.RequireNoErrorDiags(t, diags)
		dog, ok := doc.Types[componentID("Dog")].(*ir.Model)
		require.True(t, ok)
		assert.Equal(t, "woofer", dog.DiscriminatorValue)
	}
}

// TestDiscriminatorMapping_NamesWhatAVariantWrittenThereNames pins that the
// read-through stops exactly where the lowering gives a $ref position a node of
// its own. A branch carries the $ref beside one keyword at a time, and the
// mapping to it must name what the union's variant there names: the target,
// or the alias holding what the keyword says. A keyword the lowering keeps on
// an alias, but the read-through did not stop for, makes them differ.
func TestDiscriminatorMapping_NamesWhatAVariantWrittenThereNames(t *testing.T) {
	t.Parallel()
	for _, sibling := range []string{
		"", "description: d", "title: t", "deprecated: true", "example: {}", "examples: [{}]",
		"x-ext: 1", "minProperties: 1", "readOnly: true", "not: {required: [x]}",
		"oneOf: [{type: object}]", "allOf: [{type: object}]", "if: {required: [x]}",
		"$comment: c", "externalDocs: {url: 'https://example.com'}", "nullable: true",
		"properties: {extra: {type: string}}", "required: [kind]", "type: object",
	} {
		branch := "{$ref: '#/components/schemas/Cat'}"
		if sibling != "" {
			branch = "{$ref: '#/components/schemas/Cat', " + sibling + "}"
		}
		doc, _ := parseFull(t, openapitest.ComponentSpec(
			"    Pet:\n      oneOf: ["+branch+"]\n      discriminator: {propertyName: kind, mapping: {c: '#/components/schemas/Pet/oneOf/0'}}\n"+
				"    Cat: {type: object, properties: {kind: {type: string}}}\n"))
		pet, ok := doc.Types[componentID("Pet")].(*ir.Union)
		require.True(t, ok, sibling)
		require.Len(t, pet.Variants, 1, sibling)
		assert.Equal(t, pet.Variants[0].Type.Target, pet.Discriminator.Mapping["c"], "beside %q", sibling)
	}
}

// TestDiscriminatorMapping_NamesTheVariantNamingThePosition pins a union whose
// variant is a $ref to the position its mapping names, or to a position on the
// way there. That $ref hoists an alias at the position, as a $ref to any
// position does, so the mapping names that alias and not the target past it,
// which is no variant (GitHub #758). Where no variant names the position, the
// mapping still reads through it. Each row is compiled with the union first and
// again last: both must map the tag to the variant's type, which pass.Validate
// accepts, and build the same registry.
func TestDiscriminatorMapping_NamesTheVariantNamingThePosition(t *testing.T) {
	t.Parallel()
	const (
		cat    = "    Cat: {type: object, properties: {kind: {type: string}}}\n"
		catRef = "x-lib:\n  CatRef: {$ref: '#/components/schemas/Cat'}\n"
	)
	union := func(branch, discriminator string) string {
		return "    Pet:\n      oneOf: [{$ref: '" + branch + "'}]\n" +
			"      discriminator: {propertyName: kind, " + discriminator + "}\n"
	}
	tests := []struct {
		name       string
		version    string
		components []string
		tail       string
		variant    ir.TypeID // what the variant names
		isDefault  bool      // the discriminator's defaultMapping, not its mapping c
	}{
		{
			name:       "an extension's value",
			components: []string{union("#/x-lib/CatRef", "mapping: {c: '#/x-lib/CatRef'}"), cat},
			tail:       catRef,
			variant:    "type/anonymous/x-lib/CatRef",
		},
		{
			name: "a property",
			components: []string{union("#/components/schemas/Lib/properties/c",
				"mapping: {c: '#/components/schemas/Lib/properties/c'}"), cat,
				"    Lib: {type: object, properties: {c: {$ref: '#/components/schemas/Cat'}}}\n"},
			variant: "type/anonymous/components/schemas/Lib/properties/c",
		},
		{
			name: "a $defs entry",
			components: []string{union("#/$defs/C", "mapping: {c: '#/$defs/C'}") +
				"      $defs: {C: {$ref: '#/components/schemas/Cat'}}\n", cat},
			variant: "type/anonymous/components/schemas/Pet/$defs/C",
		},
		{
			name: "another union's branch",
			components: []string{union("#/components/schemas/Other/oneOf/0",
				"mapping: {c: '#/components/schemas/Other/oneOf/0'}"), cat,
				"    Other: {oneOf: [{$ref: '#/components/schemas/Cat'}, {type: string}]}\n"},
			variant: "type/anonymous/components/schemas/Other/oneOf/0",
		},
		{
			name:       "a 3.2 defaultMapping",
			version:    "3.2.0",
			components: []string{union("#/x-lib/CatRef", "defaultMapping: '#/x-lib/CatRef'"), cat},
			tail:       catRef,
			variant:    "type/anonymous/x-lib/CatRef",
			isDefault:  true,
		},
		{
			name:       "the union's own branch, through to the position its $ref names",
			components: []string{union("#/x-lib/A", "mapping: {c: '#/components/schemas/Pet/oneOf/0'}"), cat},
			tail:       "x-lib:\n  A: {$ref: '#/x-lib/B'}\n  B: {$ref: '#/components/schemas/Cat'}\n",
			variant:    "type/anonymous/x-lib/A",
		},
		{
			name: "a position no variant names, read through to the variant",
			components: []string{"    Pet:\n      oneOf: [{$ref: '#/components/schemas/Cat'}]\n" +
				"      discriminator: {propertyName: kind, mapping: {c: '#/x-lib/CatRef'}}\n", cat},
			tail:    catRef,
			variant: componentID("Cat"),
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			version := testCase.version
			if version == "" {
				version = "3.1.0"
			}
			first, diags := parseFull(t, rawSpec(version, testCase.components, testCase.tail, false))
			openapitest.RequireNoErrorDiags(t, diags)
			last, diags := parseFull(t, rawSpec(version, testCase.components, testCase.tail, true))
			openapitest.RequireNoErrorDiags(t, diags)

			for _, doc := range []*ir.Document{first, last} {
				pet, ok := doc.Types[componentID("Pet")].(*ir.Union)
				require.True(t, ok, "Pet is a union")
				require.Len(t, pet.Variants, 1)
				require.NotNil(t, pet.Discriminator)
				assert.Equal(t, testCase.variant, pet.Variants[0].Type.Target)
				got := pet.Discriminator.Mapping["c"]
				if testCase.isDefault {
					got = pet.Discriminator.Default
				}
				assert.Equal(t, pet.Variants[0].Type.Target, got, "the mapping names what the variant names")
				assert.Empty(t, routeFindings(t, doc), "every target is a variant")
			}
			assert.Empty(t, cmp.Diff(first.Types, last.Types),
				"declaring the union before or after what its variant names must not change the registry")
		})
	}
}

// TestDiscriminatorMapping_HoistedTargetKeepsItsDiagnostics pins that what
// lowering a mapping target reports reaches the compile's diagnostics, for a
// mapping entry and a defaultMapping alike. The targets sit under not and if,
// which no declaration lowers, so the hoist is the only lowering that sees the
// format each declares beside a model: dropping its findings would lose them.
// Neither target is a subtype, so each route is kept verbatim on Pet, naming
// the type it lowered to.
func TestDiscriminatorMapping_HoistedTargetKeepsItsDiagnostics(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.2.0", `    Pet:
      type: object
      required: [kind]
      properties: {kind: {type: string}}
      discriminator:
        propertyName: kind
        mapping: {n: '#/components/schemas/Kennel/not'}
        defaultMapping: '#/components/schemas/Kennel/if'
    Kennel:
      type: object
      not: {type: object, format: wat, properties: {a: {type: string}}}
      if: {type: object, format: huh, properties: {b: {type: string}}}
      then: {required: [b]}
`))
	openapitest.RequireNoErrorDiags(t, diags)

	pet, ok := doc.Types[componentID("Pet")].(*ir.Model)
	require.True(t, ok, "Pet is a model")
	require.NotNil(t, pet.Discriminator)
	assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/Kennel/not"), keptRoute(t, pet, "n"))
	assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/Kennel/if"), keptRoute(t, pet, ""))

	for _, pointer := range []string{"/components/schemas/Kennel/not", "/components/schemas/Kennel/if"} {
		assert.True(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, pointer),
			"the format beside the model hoisted at %s is reported", pointer)
	}
}

// TestMapping_InAnotherDocumentIsReportedWhereItIsWritten pins the report of a
// discriminator mapping value another document writes that names nothing
// there: once, at the value in that document's Document.Sources entry, in the
// words a mapping in the source draws, so the message does not name the
// document its Provenance already does. The value naming what it declares
// resolves and draws nothing.
func TestMapping_InAnotherDocumentIsReportedWhereItIsWritten(t *testing.T) {
	t.Parallel()
	_, diags, _ := compileBeside(t, map[string]string{"pets.yaml": `Pet:
  oneOf: [{$ref: '#/Cat'}]
  discriminator: {propertyName: kind, mapping: {cat: '#/Cat', dog: '#/Dog'}}
Cat: {type: object, properties: {kind: {type: string}}}
`}, `openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
components:
  schemas:
    A: {$ref: './pets.yaml#/Pet'}
`)

	assert.Empty(t, cmp.Diff([]ir.Diagnostic{{Severity: ir.SeverityError, Code: "openapi/unresolved-ref",
		Message: `discriminator mapping "dog" references unresolved schema "#/Dog": ` +
			"it names nothing in the document it points into",
		Provenance: ir.Provenance{Source: 1, Pointer: "/Pet/discriminator/mapping/dog"}}},
		withCode(diags, "openapi/unresolved-ref")))
}

// TestDiscriminatorMapping_ToRawTargetsIsOrderInvariant pins that a mapping or
// defaultMapping naming a position the parsed model holds as raw YAML, an
// extension's value or an enum member, resolves to the type at that position
// whichever order the document declares things in (GitHub #757). Each row is
// written in the order that failed, with the mapping before any $ref to its
// target, and compiled again reversed. Neither compile may report an error,
// and both must produce the same registry.
func TestDiscriminatorMapping_ToRawTargetsIsOrderInvariant(t *testing.T) {
	t.Parallel()
	const (
		petSub = "allOf: [{$ref: '#/components/schemas/Pet'}], type: object"
		cat    = "  Cat: {" + petSub + ", properties: {meow: {type: string}}}\n"
	)
	pet := componentID("Pet")
	anonymous := func(pointer string) ir.TypeID { return ir.TypeID("type/anonymous/" + pointer) }
	model := func(base ir.TypeID, tag, pointer string) wantMapping {
		return wantMapping{base: base, tag: tag, target: anonymous(pointer), kind: ir.KindModel}
	}
	tests := []struct {
		name       string
		version    string
		components []string
		tail       string
		wants      []wantMapping
	}{
		{
			name:       "an extension's value named by a mapping alone",
			components: []string{rawBase("mapping: {c: '#/x-lib/Cat'}")},
			tail:       "x-lib:\n" + cat,
			wants:      []wantMapping{model(pet, "c", "x-lib/Cat")},
		},
		{
			name: "an extension's value also named by a $ref",
			components: []string{
				rawBase("mapping: {c: '#/x-lib/Cat'}"),
				"    Holder: {$ref: '#/x-lib/Cat'}\n",
			},
			tail:  "x-lib:\n" + cat,
			wants: []wantMapping{model(pet, "c", "x-lib/Cat")},
		},
		{
			name: "an enum member",
			components: []string{
				rawBase("mapping: {e: '#/components/schemas/Kennel/properties/e/enum/0'}"),
				"    Kennel:\n      type: object\n      properties:\n        e:\n          enum:\n" +
					"            - {type: object, properties: {wingspan: {type: number}}}\n",
			},
			// A member that is an object is lowered to a literal, which no model
			// subtypes, so its route is kept verbatim on Pet, naming the type
			// the resolution gives.
			wants: []wantMapping{{pet, "e", anonymous("components/schemas/Kennel/properties/e/enum/0"), ir.KindLiteral}},
		},
		{
			name:       "a defaultMapping to an extension's value",
			version:    "3.2.0",
			components: []string{rawBase("defaultMapping: '#/x-lib/Cat'")},
			tail:       "x-lib:\n" + cat,
			wants:      []wantMapping{model(pet, "", "x-lib/Cat")},
		},
		{
			name:       "a mapping in a raw schema only a $ref reaches",
			components: []string{"    Holder: {$ref: '#/x-lib/Inner'}\n"},
			tail: "x-lib:\n" +
				"  Inner:\n    type: object\n    required: [tag]\n    properties: {tag: {type: string}}\n" +
				"    discriminator: {propertyName: tag, mapping: {d: '#/x-lib/Dog'}}\n" +
				"  Dog: {allOf: [{$ref: '#/x-lib/Inner'}], type: object}\n",
			wants: []wantMapping{model(anonymous("x-lib/Inner"), "d", "x-lib/Dog")},
		},
		{
			name:       "a mapping in a raw schema only another mapping reaches",
			components: []string{rawBase("mapping: {i: '#/x-lib/Inner'}")},
			tail: "x-lib:\n" +
				"  Inner:\n    allOf: [{$ref: '#/components/schemas/Pet'}]\n    type: object\n" +
				"    required: [tag]\n    properties: {tag: {type: string}}\n" +
				"    discriminator: {propertyName: tag, mapping: {d: '#/x-lib/Dog'}}\n" +
				"  Dog: {allOf: [{$ref: '#/x-lib/Inner'}], type: object}\n",
			wants: []wantMapping{
				model(pet, "i", "x-lib/Inner"),
				model(anonymous("x-lib/Inner"), "d", "x-lib/Dog"),
			},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			version := testCase.version
			if version == "" {
				version = "3.1.0"
			}
			first, diags := parseFull(t, rawSpec(version, testCase.components, testCase.tail, false))
			openapitest.RequireNoErrorDiags(t, diags)
			last, diags := parseFull(t, rawSpec(version, testCase.components, testCase.tail, true))
			openapitest.RequireNoErrorDiags(t, diags)

			for _, doc := range []*ir.Document{first, last} {
				for _, want := range testCase.wants {
					base, ok := doc.Types[want.base].(*ir.Model)
					require.True(t, ok, "%s is a model", want.base)
					require.NotNil(t, base.Discriminator, "%s is discriminated", want.base)

					got := base.Discriminator.Default
					if want.tag != "" {
						got = base.Discriminator.Mapping[want.tag]
					}
					if want.kind != ir.KindModel {
						got = keptRoute(t, base, want.tag)
					}
					assert.Equal(t, want.target, got, "%s %q", want.base, want.tag)

					target, ok := doc.Types[want.target]
					require.True(t, ok, "the target %s is in the registry", want.target)
					assert.Equal(t, want.kind, target.Kind(), "the kind of %s", want.target)
				}
			}

			assert.Empty(t, cmp.Diff(first.Types, last.Types),
				"declaring the mapping before or after what names its target must not change the registry")
		})
	}
}

// keptRoute returns the type the route of base's discriminator keyed tag, or
// its defaultMapping for "", names, where the route is kept verbatim as it
// reaches no subtype.
func keptRoute(t *testing.T, base *ir.Model, tag string) ir.TypeID {
	t.Helper()
	if tag == "" {
		entry, ok := base.Unmodeled["openapi:discriminator/defaultMapping"]
		require.True(t, ok, "the defaultMapping is kept")
		return entry.Targets[""]
	}
	entry, ok := base.Unmodeled[schema.KeptMappingKey]
	require.True(t, ok, "the entries are kept")
	return entry.Targets[jsontext.Pointer("/"+tag)]
}

// discriminatorOf returns the discriminator the model or union id declares.
func discriminatorOf(t *testing.T, doc *ir.Document, id ir.TypeID) *ir.Discriminator {
	t.Helper()
	switch td := doc.Types[id].(type) {
	case *ir.Model:
		require.NotNil(t, td.Discriminator, id)
		return td.Discriminator
	case *ir.Union:
		require.NotNil(t, td.Discriminator, id)
		return td.Discriminator
	default:
		require.Failf(t, "not a discriminated type", "%s is a %T", id, td)
		return nil
	}
}

// rawBase is a discriminated Pet whose mapping is mapping, followed by whatever
// the row declares after it.
func rawBase(mapping string) string {
	return "    Pet:\n" +
		"      type: object\n" +
		"      required: [kind]\n" +
		"      properties: {kind: {type: string}}\n" +
		"      discriminator: {propertyName: kind, " + mapping + "}\n"
}

// rawSpec writes components in the order given, and the root-level extensions
// tail after them. With reversed set it declares the components in the opposite
// order and the extensions ahead of them.
func rawSpec(version string, components []string, tail string, reversed bool) string {
	if !reversed {
		return openapitest.ComponentSpecVer(version, strings.Join(components, "")) + tail
	}
	rev := make([]string, len(components))
	for i, c := range components {
		rev[len(components)-1-i] = c
	}
	doc := openapitest.ComponentSpecVer(version, strings.Join(rev, ""))
	return strings.Replace(doc, "paths: {}\n", tail+"paths: {}\n", 1)
}

// wantMapping names a discriminator, one of its mapping entries (or its default
// when tag is empty), and the type of the given kind that entry must resolve to.
type wantMapping struct {
	base   ir.TypeID
	tag    string
	target ir.TypeID
	kind   ir.TypeKind
}

// valueFiles are the documents beside the root that
// TestDiscriminatorMapping_ReadsAValueNamingNoComponentAsAReference's mapping
// values name: subtypes of the root's Pet, and variants of its Pets.
var valueFiles = map[string]string{
	"cat.yaml":  "allOf: [{$ref: 'root.yaml#/components/schemas/Pet'}]\nproperties: {meow: {type: boolean}}\n",
	"dog.yaml":  "allOf: [{$ref: 'root.yaml#/components/schemas/Pet'}]\nproperties: {bark: {type: boolean}}\n",
	"cat2.yaml": "type: object\nproperties: {kind: {type: string}, meow: {type: boolean}}\n",
	"dog2.yaml": "type: object\nproperties: {kind: {type: string}, bark: {type: boolean}}\n",
	"other.yaml": "X: {allOf: [{$ref: 'root.yaml#/components/schemas/Pet'}], properties: {x: {type: boolean}}}\n" +
		"Y: {type: object, properties: {kind: {type: string}, y: {type: boolean}}}\n",
}

// TestDiscriminatorMapping_ReadsAValueNamingNoComponentAsAReference pins how
// a mapping value or a 3.2 defaultMapping naming no schema component lowers: as
// a URI reference written at the discriminator, a fragment or none, to a
// sibling file, a schema in one, or a schema's $id, read against the resource
// the discriminator is in, Animal's $id resolving `cat`. A base routes to the
// subtype, which takes the least key as its tag, and itself by its name, and a
// union to the variant, in either declaration order, and pass.Validate holds
// every route.
func TestDiscriminatorMapping_ReadsAValueNamingNoComponentAsAReference(t *testing.T) {
	t.Parallel()
	blocks := []string{`    Pet:
      type: object
      required: [kind]
      properties: {kind: {type: string}}
      discriminator:
        propertyName: kind
        mapping: {f: cat.yaml, g: ./cat.yaml, x: 'other.yaml#/X'}
        defaultMapping: dog.yaml
`, `    Animal:
      $id: 'https://x.test/animal'
      type: object
      properties: {kind: {type: string}}
      discriminator: {propertyName: kind, mapping: {c: 'https://x.test/cat', r: cat}}
`, "    Tabby: {$id: 'https://x.test/cat', allOf: [{$ref: animal}], properties: {meow: {type: boolean}}}\n", `    Pets:
      oneOf:
        - $ref: '#/components/schemas/Tabby2'
        - $ref: cat2.yaml
        - $ref: 'other.yaml#/Y'
        - $ref: dog2.yaml
      discriminator:
        propertyName: kind
        mapping: {c: 'https://x.test/cat2', f: cat2.yaml, g: ./cat2.yaml, y: 'other.yaml#/Y'}
        defaultMapping: dog2.yaml
`, "    Tabby2: {$id: 'https://x.test/cat2', type: object, properties: {kind: {type: string}}}\n"}
	want := map[ir.TypeID]*ir.Discriminator{
		componentID("Pet"): {Mapping: map[string]ir.TypeID{"f": "type/anonymous@cat.yaml", "g": "type/anonymous@cat.yaml",
			"x": "type/anonymous@other.yaml/X", "Pet": componentID("Pet")}, Default: "type/anonymous@dog.yaml"},
		componentID("Animal"): {Mapping: map[string]ir.TypeID{"c": componentID("Tabby"), "r": componentID("Tabby"),
			"Animal": componentID("Animal")}},
		componentID("Pets"): {Mapping: map[string]ir.TypeID{"c": componentID("Tabby2"), "f": "type/anonymous@cat2.yaml",
			"g": "type/anonymous@cat2.yaml", "y": "type/anonymous@other.yaml/Y"}, Default: "type/anonymous@dog2.yaml"},
	}
	tags := map[ir.TypeID]string{"type/anonymous@cat.yaml": "f", "type/anonymous@other.yaml/X": "x", componentID("Tabby"): "c"}

	docs := make([]*ir.Document, 0, 2)
	for _, reversed := range []bool{false, true} {
		doc, diags, _ := compileFiles(t, valueFiles, rawSpec("3.2.0", blocks, "", reversed), openapi.Options{})
		openapitest.RequireNoErrorDiags(t, diags)
		for id, discriminator := range want {
			got := discriminatorOf(t, doc, id)
			assert.Equal(t, discriminator.Mapping, got.Mapping, "%s, reversed %t", id, reversed)
			assert.Equal(t, discriminator.Default, got.Default, "%s, reversed %t", id, reversed)
		}
		for id, tag := range tags {
			model, ok := doc.Types[id].(*ir.Model)
			require.True(t, ok, "%s is a model", id)
			assert.Equal(t, tag, model.DiscriminatorValue, "%s, reversed %t", id, reversed)
		}
		assert.Empty(t, validated(t, doc), "every route is a subtype or a variant")
		docs = append(docs, doc)
	}
	assert.Empty(t, cmp.Diff(docs[0].Types, docs[1].Types), "the declaration order changes no type")
}

// TestDiscriminatorMapping_ReadsAComponentsNameFirst pins the reading OpenAPI
// recommends for a mapping value that is both a schema component's name and a
// relative URI reference: the name. Dog is a component and a document beside
// the source, which is never read; `a/b`, `a#b` and the empty string are names
// whatever their characters, the last interned anonymously. Each routes to its
// variant in either declaration order.
func TestDiscriminatorMapping_ReadsAComponentsNameFirst(t *testing.T) {
	t.Parallel()
	const kind = "{type: object, properties: {kind: {type: string}}}"
	blocks := []string{`    Pets:
      oneOf:
        - $ref: '#/components/schemas/Dog'
        - $ref: '#/components/schemas/a~1b'
        - $ref: '#/components/schemas/a%23b'
        - $ref: '#/components/schemas/'
      discriminator: {propertyName: kind, mapping: {d: Dog, s: a/b, h: 'a#b', e: ''}}
`, "    Dog: " + kind + "\n", "    a/b: " + kind + "\n", "    'a#b': " + kind + "\n", "    '': " + kind + "\n"}
	want := map[string]ir.TypeID{"d": componentID("Dog"), "s": componentID("a~1b"), "h": componentID("a#b"),
		"e": "type/openapi/components/schemas/"}
	for _, reversed := range []bool{false, true} {
		doc, diags, _ := compileFiles(t, map[string]string{"Dog": "type: object\nproperties: {bark: {type: boolean}}\n"},
			rawSpec("3.1.0", blocks, "", reversed), openapi.Options{})
		openapitest.RequireNoErrorDiags(t, diags)
		assert.Equal(t, want, discriminatorOf(t, doc, componentID("Pets")).Mapping, "reversed %t", reversed)
		assert.Len(t, doc.Sources, 1, "the document named Dog is never read")
		assert.Empty(t, validated(t, doc), "every route is a variant")
	}
}

// TestDiscriminatorMapping_ReportsAValueNamingNothingOnce pins the report of a
// mapping value, or a 3.2 defaultMapping, naming no schema: one
// openapi/unresolved-ref error at its entry, which the Mapping leaves out, in
// either declaration order. One holding no '#' was read first as a
// component's name, so its reason says both readings failed: a misspelt name,
// a file that is not there, and a network location, which a compile not
// allowing external references does not read.
func TestDiscriminatorMapping_ReportsAValueNamingNothingOnce(t *testing.T) {
	t.Parallel()
	blocks := []string{"    Cat: {type: object, properties: {kind: {type: string}}}\n", `    Pets:
      oneOf: [{$ref: '#/components/schemas/Cat'}]
      discriminator:
        propertyName: kind
        mapping: {c: Cat, g: Ghost, n: ./nope.yaml, w: 'https://y.test/z', h: '#/components/schemas/Ghost'}
        defaultMapping: Ghost
`}
	const (
		both    = ": the entry document declares no schema component of that name, and as a URI reference "
		at      = "/components/schemas/Pets/discriminator/"
		refused = "the document it names could not be read: external document https://y.test/z refused: " +
			"it is on the network, which a read reaches only when external references are allowed; " +
			"a locate option maps its URL to a location"
	)
	for _, reversed := range []bool{false, true} {
		doc, diags, dir := compileFiles(t, nil, rawSpec("3.2.0", blocks, "", reversed), openapi.Options{})
		unread := func(name string) string {
			return "the document it names could not be read: open " + filepath.Join(dir, name) + ": no such file or directory"
		}
		report := func(pointer, message string) string {
			return "error " + diag.UnresolvedRef + " " + at + pointer + ": " + message
		}
		assert.Equal(t, []string{
			report("defaultMapping", `discriminator defaultMapping references unresolved schema "Ghost"`+both+unread("Ghost")),
			report("mapping/g", `discriminator mapping "g" references unresolved schema "Ghost"`+both+unread("Ghost")),
			report("mapping/h", `discriminator mapping "h" references unresolved schema "#/components/schemas/Ghost": `+
				"it names nothing in the document it points into"),
			report("mapping/n", `discriminator mapping "n" references unresolved schema "./nope.yaml"`+both+unread("nope.yaml")),
			report("mapping/w", `discriminator mapping "w" references unresolved schema "https://y.test/z"`+both+refused),
		}, reported(diags), "reversed %t", reversed)
		assert.Equal(t, map[string]ir.TypeID{"c": componentID("Cat")}, discriminatorOf(t, doc, componentID("Pets")).Mapping)
		assert.Empty(t, discriminatorOf(t, doc, componentID("Pets")).Default)
		assert.Empty(t, validated(t, doc), "what is left routes to a variant")
	}
}

// TestDiscriminatorMapping_ReadsThroughAComponentThatIsARef pins a value
// naming a component that writes a $ref, bare or beside a keyword, the last of
// a chain of three, or before a position that writes one: the component lowers
// to an alias over what its $ref names, which is no subtype or variant, so the
// value routes to the type its chain ends on. A base routes each to Sub, which
// takes the least key as its tag, and a union to the variant, writing no route
// by name for a variant an entry routes. Each holds in either declaration
// order, and the document validates.
func TestDiscriminatorMapping_ReadsThroughAComponentThatIsARef(t *testing.T) {
	t.Parallel()
	blocks := []string{`    Root:
      type: object
      required: [kind]
      properties: {kind: {type: string}}
      discriminator:
        propertyName: kind
        mapping: {sub: AliasSub, sib: '#/components/schemas/SiblingSub', tri: Alias3, via: Holder}
`, "    Sub: {allOf: [{$ref: '#/components/schemas/Root'}], properties: {extra: {type: string}}}\n",
		"    AliasSub: {$ref: '#/components/schemas/Sub'}\n",
		"    SiblingSub: {$ref: '#/components/schemas/Sub', description: a ref with a sibling}\n",
		"    Alias3: {$ref: '#/components/schemas/Alias2'}\n",
		"    Alias2: {$ref: '#/components/schemas/AliasSub'}\n",
		"    Holder: {$ref: '#/components/schemas/Box/properties/p'}\n",
		"    Box: {type: object, properties: {p: {$ref: '#/components/schemas/Sub'}}}\n", `    Pet:
      oneOf: [{$ref: '#/components/schemas/Cat'}, {$ref: '#/components/schemas/Dog'}]
      discriminator: {propertyName: kind, mapping: {cat: CatAlias, sib: CatSibling, dog: Dog}}
`, "    Cat: {type: object, required: [kind], properties: {kind: {type: string}}}\n",
		"    Dog: {type: object, required: [kind], properties: {kind: {type: string}}}\n",
		"    CatAlias: {$ref: '#/components/schemas/Cat'}\n",
		"    CatSibling: {$ref: '#/components/schemas/Cat', description: a ref with a sibling}\n"}
	for _, reversed := range []bool{false, true} {
		doc, diags := parseFull(t, rawSpec("3.1.0", blocks, "", reversed))
		openapitest.RequireNoErrorDiags(t, diags)
		assert.Empty(t, routeFindings(t, doc), "every route is a subtype or a variant")
		sub := componentID("Sub")
		root := discriminatorOf(t, doc, componentID("Root"))
		assert.Equal(t, map[string]ir.TypeID{"sub": sub, "sib": sub, "tri": sub, "via": sub, "Root": componentID("Root"),
			"AliasSub": componentID("AliasSub"), "SiblingSub": componentID("SiblingSub"), "Alias2": componentID("Alias2"),
			"Alias3": componentID("Alias3"), "Holder": componentID("Holder")}, root.Mapping, "reversed %t", reversed)
		assert.Equal(t, map[string]ir.TypeID{"Sub": sub}, root.DecodeOnlyRoutes, "reversed %t", reversed)
		subModel, ok := doc.Types[sub].(*ir.Model)
		require.True(t, ok)
		assert.Equal(t, "sib", subModel.DiscriminatorValue)
		assert.Equal(t, []string{"info " + diag.DegradedConstruct + " /components/schemas/Sub: the discriminator mapping " +
			"names this schema under 4 keys (sib, sub, tri, via); discriminatorValue holds the smallest in byte order, " +
			"and the base's mapping keeps them all"}, reported(diags), "the keys naming Sub, and nothing else")
		assert.Equal(t, map[string]ir.TypeID{"cat": componentID("Cat"), "sib": componentID("Cat"), "dog": componentID("Dog")},
			discriminatorOf(t, doc, componentID("Pet")).Mapping, "no route by name: an entry routes Cat")
	}
}

// TestDiscriminatorMapping_AChainEndsWhereTheTableReadNoRef pins where a
// value's chain ends on a component whose $ref is merged in through nested
// `<<` keys. Within nodeview.MergeDepthLimit the table read the $ref, and
// the value routes to what it names. One level past it the parser's model
// alone holds the $ref (GitHub #2020), so the chain ends on the component
// writing it, which the value then routes to.
func TestDiscriminatorMapping_AChainEndsWhereTheTableReadNoRef(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		levels int
		want   ir.TypeID
	}{
		{"a $ref the table read", nodeview.MergeDepthLimit, componentID("Cat")},
		{"a $ref merged in past the bound", nodeview.MergeDepthLimit + 1, componentID("CatAlias")},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			doc, _ := parseFull(t, openapitest.ComponentSpec("    Pet:\n"+
				"      oneOf: [{$ref: '#/components/schemas/Dog'}]\n"+
				"      discriminator: {propertyName: kind, mapping: {c: CatAlias}}\n"+
				"    Dog: {type: object, properties: {kind: {type: string}}}\n"+
				"    Cat: {type: object, properties: {kind: {type: string}}}\n"+
				"    CatAlias: "+openapitest.NestedMerges(c.levels, "{$ref: '#/components/schemas/Cat'}")+"\n"))
			assert.Equal(t, c.want, discriminatorOf(t, doc, componentID("Pet")).Mapping["c"])
		})
	}
}

// TestDiscriminatorMapping_RoutesToTheNearestVariant pins which variant a
// union's value routes to (docs/compilers/openapi.md#discriminator): reading
// its chain from the position it names, the first position a branch meets
// decides, a branch being that position, or having that type, before a branch
// whose $ref chain passes it. Each row holds in either declaration order, with
// nothing reported and the document valid.
func TestDiscriminatorMapping_RoutesToTheNearestVariant(t *testing.T) {
	t.Parallel()
	const (
		viaAlias  = "{$ref: '#/components/schemas/CatAlias', description: a cat}"
		cat       = "{$ref: '#/components/schemas/Cat'}"
		aliasCat  = "{$ref: '#/components/schemas/Cat', description: a cat}"
		catAlias  = "{$ref: '#/components/schemas/CatAlias'}"
		inline    = "{type: object, properties: {kind: {type: string}}}"
		branchOne = "type/anonymous/components/schemas/Pet/oneOf/0"
	)
	for _, c := range []struct {
		name, branches, value string
		want                  ir.TypeID // "" for the variant the second branch has
	}{
		{"a component a branch passes, before the type one is", viaAlias + ", " + cat, "CatAlias", branchOne},
		{"the type a branch has, before a branch passing it", viaAlias + ", " + cat, "Cat", componentID("Cat")},
		{"the type a branch has, written first", cat + ", " + viaAlias, "Cat", componentID("Cat")},
		{"a component a branch has", catAlias, "CatAlias", componentID("CatAlias")},
		{"a branch by its pointer", catAlias, "'#/components/schemas/Pet/oneOf/0'", componentID("CatAlias")},
		{"an inline branch by its pointer", cat + ", " + inline, "'#/components/schemas/Pet/oneOf/1'",
			"type/anonymous/components/schemas/Pet/oneOf/1"},
		{"the one branch passing a type", aliasCat, "Cat", branchOne},
		{"the one branch passing what a component names", aliasCat, "CatAlias", branchOne},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			blocks := []string{"    Pet:\n      oneOf: [" + c.branches + "]\n" +
				"      discriminator: {propertyName: kind, mapping: {c: " + c.value + "}}\n",
				"    Cat: {type: object, properties: {kind: {type: string}}}\n",
				"    CatAlias: {$ref: '#/components/schemas/Cat'}\n"}
			for _, reversed := range []bool{false, true} {
				doc, diags := parseFull(t, rawSpec("3.1.0", blocks, "", reversed))
				assert.Empty(t, withCode(diags, diag.DegradedConstruct), "nothing is elected")
				openapitest.RequireNoErrorDiags(t, diags)
				assert.Empty(t, validated(t, doc), "the route is a variant")
				assert.Equal(t, c.want, discriminatorOf(t, doc, componentID("Pet")).Mapping["c"], "reversed %t", reversed)
			}
		})
	}
}

// TestDiscriminatorMapping_LeavesAValueNamingNoVariantToValidate pins a value
// naming a schema that is no variant of its union: the compiler routes to it
// and reports nothing, as the value names a schema, and pass.Validate reports
// the route once, in either declaration order. On a base, one naming no
// subtype is set aside: kept verbatim on the base, reported once where it is
// written, so validation finds nothing there.
func TestDiscriminatorMapping_LeavesAValueNamingNoVariantToValidate(t *testing.T) {
	t.Parallel()
	blocks := []string{
		"    Pet:\n      oneOf: [{$ref: '#/components/schemas/Cat'}]\n" +
			"      discriminator: {propertyName: kind, mapping: {c: Cat, b: Bird}}\n",
		"    Base:\n      type: object\n      properties: {kind: {type: string}}\n" +
			"      discriminator: {propertyName: kind, mapping: {b: '#/components/schemas/Bird'}}\n",
		"    Cat: {type: object, properties: {kind: {type: string}}}\n",
		"    Bird: {type: object, properties: {kind: {type: string}}}\n",
	}
	for _, reversed := range []bool{false, true} {
		doc, diags := parseFull(t, rawSpec("3.1.0", blocks, "", reversed))
		assert.Equal(t, []string{"info " + diag.UnhomedConstruct + " /components/schemas/Base/discriminator/mapping/b"},
			reportedAt(diags), "the base's entry is set aside, and reported once")
		assert.Equal(t, componentID("Bird"), discriminatorOf(t, doc, componentID("Pet")).Mapping["b"])
		assert.Equal(t, map[string]ir.TypeID{"Base": componentID("Base")}, discriminatorOf(t, doc, componentID("Base")).Mapping)
		var got []string
		for _, diagnostic := range validated(t, doc) {
			got = append(got, diagnostic.Code+": "+diagnostic.Message)
		}
		const missing = "pass/discriminator-missing-variant: discriminator mapping \"b\" on "
		const bird = " references \"type/openapi/components/schemas/Bird\", which is not a variant of it"
		assert.Equal(t, []string{missing + string(componentID("Pet")) + bird}, got, "reversed %t", reversed)
	}
}
