// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/ir"
)

// The codes of the two discriminator checks a variant's own reading draws.
const (
	refusesTag      = "pass/discriminator-variant-refuses-tag"
	unroutedVariant = "pass/discriminator-unrouted-variant"
)

// compiledSchemas compiles schemas as the components of a minimal 3.1
// document, requiring the compile to finish.
func compiledSchemas(t *testing.T, schemas string) *ir.Document {
	t.Helper()
	src := "openapi: 3.1.0\ninfo: {title: t, version: \"1\"}\npaths: {}\ncomponents:\n  schemas:\n" + schemas
	doc, _, err := openapi.New().Compile(t.Context(), []compilers.Source{{Path: "spec.yaml", Data: []byte(src)}}, compilers.Options{})
	require.NoError(t, err)
	require.NotNil(t, doc)
	return doc
}

// findingsNaming returns the findings of code in diags, and for each whether
// its node or message names the type at id.
func findingsNaming(diags []ir.Diagnostic, code string, id ir.TypeID) (count int, naming int) {
	for _, diagnostic := range withCode(diags, code) {
		count++
		if diagnostic.Provenance.Node == string(id) || strings.Contains(diagnostic.Message, string(id)) {
			naming++
		}
	}
	return count, naming
}

// componentType is the TypeID the OpenAPI compiler gives a named component
// schema.
func componentType(name string) ir.TypeID {
	return ir.TypeID("type/openapi/components/schemas/" + name)
}

// TestValidate_AVariantRefusingItsTagIsWarned pins GitHub #1807: a union
// locating its tag by PropertyName warns at a variant no payload carrying the
// tag can be, its flattening declaring no member of the tag's name and a
// model of its composition refusing one. A variant that admits the member, as
// one closed after composing a catch-all admitting it, one requiring other
// members, or one typing its tag as a number does, draws nothing. A
// catch-all's refusal is read by the closure reading of the member fold.
func TestValidate_AVariantRefusingItsTagIsWarned(t *testing.T) {
	t.Parallel()
	const tagged = "    W: {type: object, required: [petType], properties: {petType: {type: string}}}\n"
	union := func(variant string) string {
		return "    U:\n      oneOf: [{$ref: '#/components/schemas/" + variant + "'}, {$ref: '#/components/schemas/W'}]\n" +
			"      discriminator: {propertyName: petType}\n" + tagged
	}
	for _, c := range []struct {
		name, schemas string
		warned        bool
	}{
		{"closed, declaring no tag", union("V") +
			"    V: {type: object, additionalProperties: false, properties: {bark: {type: boolean}}}\n", true},
		{"composing a closed model", union("V") +
			"    Closed: {type: object, properties: {a: {type: string}}, additionalProperties: false}\n" +
			"    V: {allOf: [{$ref: '#/components/schemas/Closed'}], properties: {x: {type: string}}}\n", true},
		{"closed after composing a catch-all refusing the tag", union("V") +
			"    Numbers: {type: object, additionalProperties: {type: integer}}\n" +
			"    V: {allOf: [{$ref: '#/components/schemas/Numbers'}], properties: {x: {type: string}}, unevaluatedProperties: false}\n", true},
		{"closed after composing a catch-all admitting the tag", union("V") +
			"    Open: {type: object, properties: {a: {type: string}}, additionalProperties: {type: string}}\n" +
			"    V: {allOf: [{$ref: '#/components/schemas/Open'}], properties: {x: {type: string}}, unevaluatedProperties: false}\n", false},
		{"open, requiring other members", union("V") +
			"    V: {type: object, required: [bark], properties: {bark: {type: boolean}}}\n", false},
		{"closed, typing the tag as an integer", union("V") +
			"    V: {type: object, additionalProperties: false, required: [petType], properties: {petType: {type: integer}}}\n", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			count, naming := findingsNaming(validated(t, compiledSchemas(t, c.schemas)), refusesTag, componentType("V"))
			if !c.warned {
				assert.Zero(t, count)
				return
			}
			assert.Equal(t, 1, count, "one warning")
			assert.Equal(t, 1, naming, "at the variant")
		})
	}
}

// TestValidate_AVariantRefusingItsTagIsWarnedAsAWarning pins the finding's
// severity on GitHub #1807's own document.
func TestValidate_AVariantRefusingItsTagIsWarnedAsAWarning(t *testing.T) {
	t.Parallel()
	found := withCode(validated(t, compiledSchemas(t, `    Pet:
      oneOf: [{$ref: '#/components/schemas/Cat'}, {$ref: '#/components/schemas/Dog'}]
      discriminator: {propertyName: kind}
    Cat: {type: object, required: [kind], properties: {kind: {const: Cat}}}
    Dog: {type: object, additionalProperties: false, properties: {bark: {type: boolean}}}
`)), refusesTag)
	require.Len(t, found, 1)
	assert.Equal(t, ir.SeverityWarning, found[0].Severity)
}

// TestValidate_AVariantNoRouteReachesIsReported pins GitHub #1844: an info at
// each union variant, or hierarchy subtype, that no route of its
// discriminator reaches: no Mapping entry, no type name beside a nil Mapping,
// no decode-only route and no Default. A variant whose type has no name
// beside a nil Mapping is routed by none, which the verifier accepts as a fact
// of the source (TestVerify_AVariantWhoseTypeIsUnnamedOrMissingRoutesNoName).
// A variant admitting null alone carries no tag and draws none.
func TestValidate_AVariantNoRouteReachesIsReported(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		doc      func() (*ir.Document, ir.TypeID)
		reported bool
	}{
		{"a variant no entry routes", func() (*ir.Document, ir.TypeID) { return routedUnion(nil, ""), "type/y" }, true},
		{"a variant a decode-only route reaches", func() (*ir.Document, ir.TypeID) {
			return routedUnion(map[string]ir.TypeID{"y": "type/y"}, ""), "type/y"
		}, false},
		{"a variant the default reaches", func() (*ir.Document, ir.TypeID) { return routedUnion(nil, "type/y"), "type/y" }, false},
		{"a nil mapping routing by type name", func() (*ir.Document, ir.TypeID) { return besideNilMapping("Y"), "type/y" }, false},
		{"a variant whose type has no name beside a nil mapping", func() (*ir.Document, ir.TypeID) {
			return besideNilMapping(""), "type/y"
		}, true},
		{"a variant admitting null alone", func() (*ir.Document, ir.TypeID) {
			doc := routedUnion(nil, "")
			// An empty closed enum behind a nullable reference admits null
			// alone, as the IR spells such a variant.
			doc.Types["type/y"] = &ir.Enum{ID: "type/y", ValueType: ir.PrimitiveString, Closed: true}
			union := doc.Types["type/u"].(*ir.Union)
			union.Variants[1].Type.Nullable = true
			return doc, "type/y"
		}, false},
		{"a subtype no entry routes", func() (*ir.Document, ir.TypeID) { return routedHierarchy(), "type/b" }, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			doc, variant := c.doc()
			found := withCode(validated(t, doc), unroutedVariant)
			if !c.reported {
				assert.Empty(t, found)
				return
			}
			require.Len(t, found, 1)
			assert.Equal(t, ir.SeverityInfo, found[0].Severity)
			assert.True(t, found[0].Provenance.Node == string(variant) || strings.Contains(found[0].Message, string(variant)),
				"the finding names the variant: %+v", found[0])
		})
	}
}

// routedUnion is a union over the models type/x and type/y whose Mapping routes
// x alone, beside decodeOnly and defaultRoute.
func routedUnion(decodeOnly map[string]ir.TypeID, defaultRoute ir.TypeID) *ir.Document {
	doc := validDoc()
	for _, id := range []ir.TypeID{"type/x", "type/y"} {
		doc.Types[id] = &ir.Model{ID: id, Properties: []ir.Property{{
			ID: ir.PropertyID("property/" + id + "/kind"), WireName: "kind", Required: true,
			Type: ir.TypeRef{Target: "type/primitive/string"},
		}}}
	}
	doc.Types["type/u"] = &ir.Union{ID: "type/u", Exclusive: true, WireTagged: true, Closed: true,
		Variants: []ir.Variant{{Type: ir.TypeRef{Target: "type/x"}}, {Type: ir.TypeRef{Target: "type/y"}}},
		Discriminator: &ir.Discriminator{PropertyName: "kind", Mapping: map[string]ir.TypeID{"x": "type/x"},
			DecodeOnlyRoutes: decodeOnly, Default: defaultRoute}}
	return doc
}

// besideNilMapping is routedUnion with a nil Mapping, type/x named X and
// type/y named name.
func besideNilMapping(name string) *ir.Document {
	doc := routedUnion(nil, "")
	doc.Types["type/u"].(*ir.Union).Discriminator.Mapping = nil
	doc.Types["type/x"].Common().Name = ir.Naming{Source: "X", Canonical: "x"}
	doc.Types["type/y"].Common().Name = ir.Naming{Source: name, Canonical: strings.ToLower(name)}
	return doc
}

// routedHierarchy is a base model type/base, abstract, whose discriminator
// routes its subtype type/a and not its subtype type/b.
func routedHierarchy() *ir.Document {
	doc := validDoc()
	tag := ir.Property{ID: "property/base/kind", WireName: "kind", Required: true, Type: ir.TypeRef{Target: "type/primitive/string"}}
	doc.Types["type/base"] = &ir.Model{ID: "type/base", Abstract: true, Properties: []ir.Property{tag},
		Discriminator: &ir.Discriminator{Property: tag.ID, Mapping: map[string]ir.TypeID{"a": "type/a"}}}
	for _, id := range []ir.TypeID{"type/a", "type/b"} {
		doc.Types[id] = &ir.Model{ID: id, Base: &ir.TypeRef{Target: "type/base"}}
	}
	return doc
}

// level is a model of a hierarchy: its supertypes, Base first, then each
// Implements entry, whether it holds a discriminator, and the subtypes that
// discriminator routes, each under its ID as the tag.
type level struct {
	supertypes []ir.TypeID
	holds      bool
	routes     []ir.TypeID
}

// hierarchyOf is a document of the models levels names.
func hierarchyOf(levels map[ir.TypeID]level) *ir.Document {
	doc := validDoc()
	for id, model := range levels {
		node := &ir.Model{ID: id}
		for i, supertype := range model.supertypes {
			if i == 0 {
				node.Base = &ir.TypeRef{Target: supertype}
				continue
			}
			node.Implements = append(node.Implements, ir.TypeRef{Target: supertype})
		}
		if model.holds {
			mapping := map[string]ir.TypeID{}
			for _, route := range model.routes {
				mapping[string(route)] = route
			}
			node.Discriminator = &ir.Discriminator{PropertyName: "kind", Mapping: mapping}
		}
		doc.Types[id] = node
	}
	return doc
}

// unroutedSubtypes returns, for each subtype pass/discriminator-unrouted-variant
// reports in diags, the model holding the discriminator it is reported at, and
// whether it is worded as routing only through its subtypes.
func unroutedSubtypes(t *testing.T, diags []ir.Diagnostic) (at map[ir.TypeID]ir.TypeID, throughSubtypes map[ir.TypeID]bool) {
	t.Helper()
	at, throughSubtypes = map[ir.TypeID]ir.TypeID{}, map[ir.TypeID]bool{}
	for _, diagnostic := range withCode(diags, unroutedVariant) {
		_, rest, found := strings.Cut(diagnostic.Message, "its subtype ")
		require.True(t, found, diagnostic.Message)
		subtype := ir.TypeID(strings.FieldsFunc(rest, func(character rune) bool { return character == ' ' || character == ':' })[0])
		require.NotContains(t, at, subtype, "one finding a subtype")
		at[subtype] = ir.TypeID(diagnostic.Provenance.Node)
		throughSubtypes[subtype] = strings.Contains(diagnostic.Message, "routes only through its subtypes")
		assert.Equal(t, ir.SeverityInfo, diagnostic.Severity)
	}
	return at, throughSubtypes
}

// TestValidate_ASubtypeIsJudgedOnceByItsNearestDiscriminator holds the
// hierarchy's finding to one a subtype, at the discriminator nearest above it,
// not one a pair of discriminator and subtype: a model below two
// discriminators routing nothing draws one finding, at the nearer, one the
// nearer routes draws none though the farther does not route it, and one the
// farther routes draws one at the nearer. Of two at one distance, the first in
// ID order judges.
func TestValidate_ASubtypeIsJudgedOnceByItsNearestDiscriminator(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		levels map[ir.TypeID]level
		want   map[ir.TypeID]ir.TypeID
	}{
		{"a chain of discriminators routing nothing", map[ir.TypeID]level{
			"type/base": {holds: true}, "type/mid": {supertypes: []ir.TypeID{"type/base"}, holds: true},
			"type/leaf": {supertypes: []ir.TypeID{"type/mid"}},
		}, map[ir.TypeID]ir.TypeID{"type/mid": "type/base", "type/leaf": "type/mid"}},
		{"the nearer routing it", map[ir.TypeID]level{
			"type/base": {holds: true}, "type/mid": {supertypes: []ir.TypeID{"type/base"}, holds: true, routes: []ir.TypeID{"type/leaf"}},
			"type/leaf": {supertypes: []ir.TypeID{"type/mid"}},
		}, map[ir.TypeID]ir.TypeID{"type/mid": "type/base"}},
		{"the farther routing it", map[ir.TypeID]level{
			"type/base": {holds: true, routes: []ir.TypeID{"type/mid", "type/leaf"}},
			"type/mid":  {supertypes: []ir.TypeID{"type/base"}, holds: true}, "type/leaf": {supertypes: []ir.TypeID{"type/mid"}},
		}, map[ir.TypeID]ir.TypeID{"type/leaf": "type/mid"}},
		{"two at one distance", map[ir.TypeID]level{
			"type/a": {holds: true}, "type/b": {holds: true, routes: []ir.TypeID{"type/leaf"}},
			"type/leaf": {supertypes: []ir.TypeID{"type/b", "type/a"}},
		}, map[ir.TypeID]ir.TypeID{"type/leaf": "type/a"}},
		{"a cycle back to the discriminator", map[ir.TypeID]level{
			"type/base": {supertypes: []ir.TypeID{"type/leaf"}, holds: true}, "type/leaf": {supertypes: []ir.TypeID{"type/base"}},
		}, map[ir.TypeID]ir.TypeID{"type/leaf": "type/base"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			at, _ := unroutedSubtypes(t, validated(t, hierarchyOf(c.levels)))
			assert.Equal(t, c.want, at)
		})
	}
}

// TestValidate_ASubtypeRoutedOnlyThroughItsSubtypesIsWordedSo holds an
// abstract subtype, one its discriminator routes no tag to while routing a
// model below it, to a finding worded as routing only through its subtypes:
// it has no route of its own. A route by another discriminator below it makes
// no subtype of the first abstract.
func TestValidate_ASubtypeRoutedOnlyThroughItsSubtypesIsWordedSo(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name            string
		levels          map[ir.TypeID]level
		throughSubtypes map[ir.TypeID]bool
	}{
		{"a subtype whose subtype is routed", map[ir.TypeID]level{
			"type/pet": {holds: true, routes: []ir.TypeID{"type/kitten"}},
			"type/cat": {supertypes: []ir.TypeID{"type/pet"}}, "type/kitten": {supertypes: []ir.TypeID{"type/cat"}},
		}, map[ir.TypeID]bool{"type/cat": true}},
		{"two levels above the routed one", map[ir.TypeID]level{
			"type/pet": {holds: true, routes: []ir.TypeID{"type/kitten"}}, "type/cat": {supertypes: []ir.TypeID{"type/pet"}},
			"type/young": {supertypes: []ir.TypeID{"type/cat"}}, "type/kitten": {supertypes: []ir.TypeID{"type/young"}},
		}, map[ir.TypeID]bool{"type/cat": true, "type/young": true}},
		{"a subtype routed by a discriminator below it", map[ir.TypeID]level{
			"type/pet": {holds: true}, "type/cat": {supertypes: []ir.TypeID{"type/pet"}, holds: true, routes: []ir.TypeID{"type/kitten"}},
			"type/kitten": {supertypes: []ir.TypeID{"type/cat"}},
		}, map[ir.TypeID]bool{"type/cat": false}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, throughSubtypes := unroutedSubtypes(t, validated(t, hierarchyOf(c.levels)))
			assert.Equal(t, c.throughSubtypes, throughSubtypes)
		})
	}
}

// TestValidate_ACompiledAbstractSubtypeIsWordedSo is the abstract subtype on
// a compiled document: an entry keys Cat's name to Kitten, which composes Cat,
// so Cat, pinning nothing, has no route of its own while Pet routes Kitten.
func TestValidate_ACompiledAbstractSubtypeIsWordedSo(t *testing.T) {
	t.Parallel()
	doc := compiledSchemas(t, `    Pet:
      type: object
      required: [petType]
      properties: {petType: {type: string}}
      discriminator: {propertyName: petType, mapping: {Cat: '#/components/schemas/Kitten'}}
    Cat: {allOf: [{$ref: '#/components/schemas/Pet'}, {properties: {lives: {type: integer}}}]}
    Kitten: {allOf: [{$ref: '#/components/schemas/Cat'}, {properties: {age: {type: integer}}}]}
`)
	at, throughSubtypes := unroutedSubtypes(t, validated(t, doc))
	assert.Equal(t, map[ir.TypeID]ir.TypeID{componentType("Cat"): componentType("Pet")}, at)
	assert.Equal(t, map[ir.TypeID]bool{componentType("Cat"): true}, throughSubtypes)
}

// TestValidate_AnInlineVariantNoEntryRoutesIsReported is GitHub #1844's own
// document: its inline variant has no name, and the mapping routes the other
// variant alone.
func TestValidate_AnInlineVariantNoEntryRoutesIsReported(t *testing.T) {
	t.Parallel()
	doc := compiledSchemas(t, `    Pet:
      discriminator: {propertyName: kind, mapping: {cat: '#/components/schemas/Cat'}}
      oneOf:
        - $ref: '#/components/schemas/Cat'
        - type: object
          required: [kind, bark]
          properties: {kind: {type: string}, bark: {type: boolean}}
    Cat: {type: object, required: [kind], properties: {kind: {type: string}}}
`)
	count, naming := findingsNaming(validated(t, doc), unroutedVariant, "type/anonymous/components/schemas/Pet/oneOf/1")
	assert.Equal(t, 1, count)
	assert.Equal(t, 1, naming, "at the inline variant")
}

// TestValidate_AnInlineVariantBesideNoMappingIsReported is the same fact on
// a compiled document: a union of inline variants whose discriminator writes
// no mapping holds a nil Mapping, and a variant with no name is routed by
// none, each reported once.
func TestValidate_AnInlineVariantBesideNoMappingIsReported(t *testing.T) {
	t.Parallel()
	doc := compiledSchemas(t, `    Pet:
      discriminator: {propertyName: kind}
      oneOf:
        - {type: object, required: [kind], properties: {kind: {type: string}, a: {type: string}}}
        - {type: object, required: [kind], properties: {kind: {type: string}, b: {type: string}}}
`)
	union, ok := doc.Types[componentType("Pet")].(*ir.Union)
	require.True(t, ok)
	require.NotNil(t, union.Discriminator)
	require.Nil(t, union.Discriminator.Mapping, "no route is written")
	found := validated(t, doc)
	for _, variant := range []ir.TypeID{"type/anonymous/components/schemas/Pet/oneOf/0", "type/anonymous/components/schemas/Pet/oneOf/1"} {
		_, naming := findingsNaming(found, unroutedVariant, variant)
		assert.Equal(t, 1, naming, "at %s", variant)
	}
	assert.Len(t, withCode(found, unroutedVariant), 2)
}

// TestNames_VariantsNamingOneTypeDrawNoCollision pins GitHub #1828: two
// variants naming one type share its name because they share the type, which
// the repeated-variant warning reports, so the names pass leaves the pair out
// of the union's scope. Variants of two types alike in name still collide
// (TestNames_ReportsEachScope).
func TestNames_VariantsNamingOneTypeDrawNoCollision(t *testing.T) {
	t.Parallel()
	doc := compiledSchemas(t, `    Fruit:
      oneOf:
        - $ref: '#/components/schemas/Apple'
        - $ref: '#/components/schemas/Apple'
    Apple: {type: object, properties: {cultivar: {type: string}}}
`)
	assert.Empty(t, withCode(namesOf(t, doc), "pass/name-collision"))
	assert.Len(t, withCode(validated(t, doc), "pass/exclusive-union-repeated-variant"), 1, "the repeat is reported once, as itself")
}
