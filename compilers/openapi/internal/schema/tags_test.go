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

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/ir"
)

// taggedVariants declares Json and Text, objects requiring a `type` each pins
// to a value other than its name, and Plain, which pins nothing.
const taggedVariants = "    Json: {type: object, required: [type], properties: {type: {type: string, enum: [json]}}}\n" +
	"    Text: {type: object, required: [type], properties: {type: {const: text}}}\n" +
	"    Plain: {type: object, required: [type], properties: {type: {type: string}}}\n"

// TestDiscriminatorInference_MapsAnUnmappedDiscriminator pins the policy's
// reading of a declared discriminator with no mapping
// (docs/compilers/openapi.md#discriminator-inference): where every variant pins
// the tag to a set of strings no other variant shares, and the implicit mapping
// does not route each by all it admits, every string is mapped to its variant,
// the union marked inferred and the reading reported once. A set is read off
// an enum, a const, a union of them, or a union the variant composes. Where
// each variant admits its name alone, or a variant pins none or shares a
// string with another, nothing is read in.
func TestDiscriminatorInference_MapsAnUnmappedDiscriminator(t *testing.T) {
	t.Parallel()
	const disc = "      discriminator: {propertyName: type}\n"
	cases := []struct {
		name, union, rest string
		want              map[string]string // tag -> the variant's target, "" for no mapping
		report            string
	}{
		{"names disagree", "      oneOf: [{$ref: '#/components/schemas/Json'}, {$ref: '#/components/schemas/Text'}]\n", "",
			map[string]string{"json": "Json", "text": "Text"}, `"json" where it routes by "Json", "text" where it routes by "Text"`},
		{"inline variant", "      oneOf: [{$ref: '#/components/schemas/json'}, " +
			"{type: object, required: [type], properties: {type: {const: other}}}]\n",
			"    json: {type: object, required: [type], properties: {type: {const: json}}}\n",
			map[string]string{"json": "json", "other": "U/oneOf/1"}, `"other" where it names none`},
		{"beside a null branch", "      oneOf: [{$ref: '#/components/schemas/Json'}, {type: 'null'}, {$ref: '#/components/schemas/Text'}]\n", "",
			map[string]string{"json": "Json", "text": "Text"}, `"json" where it routes by "Json"`},
		{"names agree", "      oneOf: [{$ref: '#/components/schemas/json'}, {$ref: '#/components/schemas/text'}]\n",
			"    json: {type: object, required: [type], properties: {type: {const: json}}}\n" +
				"    text: {type: object, required: [type], properties: {type: {const: text}}}\n", nil, ""},
		{"a variant pins none", "      oneOf: [{$ref: '#/components/schemas/Json'}, {$ref: '#/components/schemas/Plain'}]\n", "", nil, ""},
		{"two variants pin one", "      oneOf: [{$ref: '#/components/schemas/Json'}, {$ref: '#/components/schemas/Json2'}]\n",
			"    Json2: {type: object, required: [type], properties: {type: {const: json}}}\n", nil, ""},
		{"through an alias", "      anyOf: [{$ref: '#/components/schemas/Aliased'}, {$ref: '#/components/schemas/Text'}]\n",
			"    Aliased: {type: object, required: [type], properties: {type: {$ref: '#/components/schemas/TagAlias'}}}\n" +
				"    TagAlias: {$ref: '#/components/schemas/Tag'}\n    Tag: {const: tagged}\n",
			map[string]string{"tagged": "Aliased", "text": "Text"}, `"tagged" where it routes by "Aliased"`},
		{"inline variants pinning sets", "      oneOf: [" + inlinePin("{enum: [round, circle]}") + ", " +
			inlinePin("{type: string, enum: [square, box]}") + "]\n", "",
			map[string]string{"circle": "U/oneOf/0", "round": "U/oneOf/0", "square": "U/oneOf/1", "box": "U/oneOf/1"},
			`"circle", "round" where it names none, "box", "square" where it names none`},
		{"sets sharing a string", "      oneOf: [" + inlinePin("{enum: [a, b]}") + ", " + inlinePin("{enum: [b, c]}") + "]\n", "",
			nil, ""},
		{"a set holding its name", "      oneOf: [{$ref: '#/components/schemas/json'}, {$ref: '#/components/schemas/Text'}]\n",
			"    json: {type: object, required: [type], properties: {type: {enum: [json, JSON]}}}\n",
			map[string]string{"json": "json", "JSON": "json", "text": "Text"},
			`"JSON", "json" where it routes by "json", "text" where it routes by "Text"`},
		{"many in a set", "      oneOf: [{$ref: '#/components/schemas/Many'}, {$ref: '#/components/schemas/Text'}]\n",
			"    Many: {type: object, required: [type], properties: {type: {enum: [a, b, c, d, e]}}}\n",
			map[string]string{"a": "Many", "b": "Many", "c": "Many", "d": "Many", "e": "Many", "text": "Text"},
			`"a", "b", "c" and 2 more where it routes by "Many"`},
		{"a union of values", "      oneOf: [{$ref: '#/components/schemas/Circle'}, {$ref: '#/components/schemas/Text'}]\n",
			"    Circle: {type: object, required: [type], properties: {type: {oneOf: [{const: circle}, {const: round}]}}}\n",
			map[string]string{"circle": "Circle", "round": "Circle", "text": "Text"}, `"circle", "round" where it routes by "Circle"`},
		{"a union a variant composes", "      oneOf: [{$ref: '#/components/schemas/Shaped'}, {$ref: '#/components/schemas/Text'}]\n",
			"    Shaped: {allOf: [{$ref: '#/components/schemas/Shapes'}]}\n" +
				"    Shapes: {oneOf: [" + inlinePin("{const: circle}") + ", " + inlinePin("{const: square}") + "]}\n",
			map[string]string{"circle": "Shaped", "square": "Shaped", "text": "Text"},
			`"circle", "square" where it routes by "Shaped"`},
		{"a tag a fold narrows", "      oneOf: [{$ref: '#/components/schemas/Folded'}, {$ref: '#/components/schemas/Text'}]\n",
			"    Folded: {type: object, required: [type], allOf: [{type: object, properties: {type: {type: string}}}], " +
				"properties: {type: {const: folded}}}\n",
			map[string]string{"folded": "Folded", "text": "Text"}, `"folded" where it routes by "Folded"`},
		{"an inline variant pinning the empty string", "      oneOf: [{$ref: '#/components/schemas/json'}, " +
			inlinePin("{const: ''}") + "]\n", "    json: {type: object, required: [type], properties: {type: {const: json}}}\n",
			map[string]string{"json": "json", "": "U/oneOf/1"}, `"" where it names none`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, doc := range taggedOrders(t, "    U:\n"+disc+c.union, taggedVariants+c.rest) {
				union := taggedUnion(t, doc)
				require.NotNil(t, union.Discriminator)
				assert.False(t, union.Discriminator.IsInferred, "the discriminator is declared")
				if c.want == nil {
					assert.Nil(t, union.Discriminator.Mapping, "the implicit mapping remains")
					assert.Empty(t, union.Provenance.Inferred)
					assert.False(t, openapitest.HasDiagCodeAt(doc.Diagnostics, diag.InferredDiscriminator, unionAt+"/discriminator"))
					continue
				}
				assert.Equal(t, mappingOf(c.want), union.Discriminator.Mapping)
				assert.Equal(t, openapi.DiscriminatorInferenceHeuristic, union.Provenance.Inferred)
				assert.Contains(t, openapitest.DiagMessageAt(t, doc.Diagnostics, diag.InferredDiscriminator, ir.SeverityInfo,
					unionAt+"/discriminator"), c.report)
			}
		})
	}
}

// TestDiscriminatorInference_LeavesADeclaredMapping pins that a mapping the
// document writes decides the tags, whatever the variants pin: the policy
// reads only a discriminator declaring none.
func TestDiscriminatorInference_LeavesADeclaredMapping(t *testing.T) {
	t.Parallel()
	union := "    U:\n      discriminator: {propertyName: type, mapping: {j: Json, t: '#/components/schemas/Text'}}\n" +
		"      oneOf: [{$ref: '#/components/schemas/Json'}, {$ref: '#/components/schemas/Text'}]\n"
	for _, doc := range taggedOrders(t, union, taggedVariants) {
		union := taggedUnion(t, doc)
		require.NotNil(t, union.Discriminator)
		assert.Equal(t, mappingOf(map[string]string{"j": "Json", "t": "Text"}), union.Discriminator.Mapping)
		assert.Empty(t, union.Provenance.Inferred)
		assert.Zero(t, openapitest.CountDiagsAt(doc.Diagnostics, diag.InferredDiscriminator, ir.SeverityInfo))
	}
}

// TestDiscriminatorInference_NamesAFewDisagreements pins that the report names
// the first few variants whose pinned tag the implicit mapping misses and
// counts the rest, so a union of many stays one line.
func TestDiscriminatorInference_NamesAFewDisagreements(t *testing.T) {
	t.Parallel()
	var branches, variants strings.Builder
	for i := range 5 {
		fmt.Fprintf(&branches, "{$ref: '#/components/schemas/V%d'}, ", i)
		fmt.Fprintf(&variants, "    V%d: {type: object, required: [k], properties: {k: {const: v%d}}}\n", i, i)
	}
	union := "    U:\n      discriminator: {propertyName: k}\n      oneOf: [" + strings.TrimSuffix(branches.String(), ", ") + "]\n"
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", union+variants.String()))
	openapitest.RequireNoErrorDiags(t, diags)
	require.Len(t, taggedUnion(t, doc).Discriminator.Mapping, 5)
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.InferredDiscriminator, ir.SeverityInfo, unionAt+"/discriminator"),
		`"v2" where it routes by "V2", 2 more)`)
}

// TestDiscriminatorInference_InfersAnUndeclaredDiscriminator pins the policy's
// reading of a union declaring no discriminator: where every variant requires
// one property and pins it to a set of strings no other variant shares, the
// first such property of the first variant is the inferred tag, and the union
// is tagged by it. A property a variant may leave out, lacks, may hold null,
// pins to no string or to a string another shares, and a variant that is no
// model, read nothing in. A oneOf of values admits what any of them does,
// as a constraint may rule a string out of one.
func TestDiscriminatorInference_InfersAnUndeclaredDiscriminator(t *testing.T) {
	t.Parallel()
	variant := func(name, properties string, required ...string) string {
		return fmt.Sprintf("    %s: {type: object, required: [%s], properties: {%s}}\n", name, strings.Join(required, ", "), properties)
	}
	union := "    U:\n      oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]\n"
	cases := []struct {
		name, rest string
		tag        string
		want       map[string]string
	}{
		{"pinned and required", variant("A", "kind: {const: a}", "kind") + variant("B", "kind: {type: string, enum: [b]}", "kind"),
			"kind", map[string]string{"a": "A", "b": "B"}},
		{"the first property of the first variant", variant("A", "x: {const: a}, y: {const: c}", "x", "y") +
			variant("B", "y: {const: d}, x: {const: b}", "x", "y"), "x", map[string]string{"a": "A", "b": "B"}},
		{"a later property where an earlier one is shared", variant("A", "v: {const: one}, kind: {const: a}", "v", "kind") +
			variant("B", "v: {const: one}, kind: {const: b}", "v", "kind"), "kind", map[string]string{"a": "A", "b": "B"}},
		{"pinned to sets", variant("A", "kind: {enum: [a, x]}", "kind") + variant("B", "kind: {const: b}", "kind"),
			"kind", map[string]string{"a": "A", "x": "A", "b": "B"}},
		{"pinned by a union of values", variant("A", "kind: {anyOf: [{const: a}, {const: x}]}", "kind") +
			variant("B", "kind: {const: b}", "kind"), "kind", map[string]string{"a": "A", "x": "A", "b": "B"}},
		{"sets sharing a string", variant("A", "kind: {enum: [a, b]}", "kind") + variant("B", "kind: {const: b}", "kind"), "", nil},
		{"a oneOf of values two admit", variant("A",
			"kind: {oneOf: [{type: string, enum: [x, y]}, {type: string, enum: [x, zz], minLength: 2}]}", "kind") +
			variant("B", "kind: {const: x}", "kind"), "", nil},
		{"a union of values admitting null", variant("A", "kind: {anyOf: [{const: a}, {enum: [x, null]}]}", "kind") +
			variant("B", "kind: {const: b}", "kind"), "", nil},
		{"not required", variant("A", "kind: {const: a}", "kind") + variant("B", "kind: {const: b}, other: {type: string}", "other"), "", nil},
		{"nullable", variant("A", "kind: {const: a}", "kind") + variant("B", "kind: {type: [string, 'null'], enum: [b, null]}", "kind"), "", nil},
		{"a number", variant("A", "kind: {const: 1}", "kind") + variant("B", "kind: {const: 2}", "kind"), "", nil},
		{"absent from a variant", variant("A", "kind: {const: a}", "kind") + variant("B", "other: {const: b}", "other"), "", nil},
		{"a variant no model", variant("A", "kind: {const: a}", "kind") + "    B: {type: string}\n", "", nil},
	}
	// drawn holds the codes a row's document draws, by the row's name: a
	// constraint ruling a string out of one branch refuses a member it lists.
	drawn := map[string][]string{"a oneOf of values two admit": {"pass/enum-value-out-of-bounds"}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, doc := range taggedOrders(t, union, c.rest, drawn[c.name]...) {
				union := taggedUnion(t, doc)
				if c.want == nil {
					assert.Nil(t, union.Discriminator)
					assert.False(t, union.WireTagged)
					assert.Empty(t, union.Provenance.Inferred)
					continue
				}
				assert.True(t, union.WireTagged)
				assert.Equal(t, &ir.Discriminator{PropertyName: c.tag, Mapping: mappingOf(c.want), IsInferred: true}, union.Discriminator)
				assert.Equal(t, openapi.DiscriminatorInferenceHeuristic, union.Provenance.Inferred)
				assert.False(t, openapitest.HasDiagCodeAt(doc.Diagnostics, diag.InferredDiscriminator, unionAt),
					"an undeclared discriminator departs from nothing the document says, so it is not reported")
			}
		})
	}
}

// TestDiscriminatorInference_LeavesALoneOrNullableVariant pins the unions an
// undeclared discriminator is never inferred for though every variant pins a
// tag: one naming a schema twice, whose two variants share the tag, one whose
// variant admits null, which no tag names, and one of a single variant, which
// a tag tells from nothing.
func TestDiscriminatorInference_LeavesALoneOrNullableVariant(t *testing.T) {
	t.Parallel()
	const a = "    A: {type: object, required: [kind], properties: {kind: {const: a}}}\n"
	for name, rest := range map[string]string{
		"one schema twice": "    U: {oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/A'}]}\n" + a,
		"nullable": "    U: {oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}\n" + a +
			"    B: {type: [object, 'null'], required: [kind], properties: {kind: {const: b}}}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", rest))
			openapitest.RequireNoErrorDiags(t, diags)
			union := taggedUnion(t, doc)
			assert.Nil(t, union.Discriminator, "got %+v", union.Variants)
		})
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    U: {oneOf: [{$ref: '#/components/schemas/A'}]}\n"+a))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Nil(t, taggedUnion(t, doc).Discriminator, "one variant needs no tag")
}

// TestDiscriminatorInference_DisabledReadsNothing pins that the policy turned
// off leaves every reading undone: the unmapped discriminator routes by name,
// the undeclared union stays untagged, and a subtype routed by name keeps its
// name as its tag, whatever it pins, nothing marked or reported.
func TestDiscriminatorInference_DisabledReadsNothing(t *testing.T) {
	t.Parallel()
	src := openapitest.ComponentSpecVer("3.1.0", "    U:\n      discriminator: {propertyName: type}\n"+
		"      oneOf: [{$ref: '#/components/schemas/Json'}, {$ref: '#/components/schemas/Text'}]\n"+
		"    V: {anyOf: [{$ref: '#/components/schemas/Json'}, {$ref: '#/components/schemas/Text'}]}\n"+taggedVariants+
		"    Base: {type: object, properties: {type: {type: string}}, discriminator: {propertyName: type}}\n"+
		"    Sub: {allOf: [{$ref: '#/components/schemas/Base'}, {properties: {type: {const: sub}}}]}\n")
	doc, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{openapitest.SourceOf(src)},
		compilers.Options{FormatOptions: openapi.Options{DiscriminatorInference: openapi.DiscriminatorInference{Disabled: true}}})
	require.NoError(t, err)
	openapitest.RequireNoErrorDiags(t, diags)
	union := taggedUnion(t, doc)
	require.NotNil(t, union.Discriminator)
	assert.Nil(t, union.Discriminator.Mapping)
	irUnion, ok := typeByName(doc, "V").(*ir.Union)
	require.True(t, ok)
	assert.Nil(t, irUnion.Discriminator)
	for _, unionValue := range []*ir.Union{union, irUnion} {
		assert.Empty(t, unionValue.Provenance.Inferred)
	}
	sub, ok := typeByName(doc, "Sub").(*ir.Model)
	require.True(t, ok)
	assert.Equal(t, "Sub", sub.DiscriminatorValue)
	assert.Empty(t, sub.Provenance.Inferred)
	assert.Zero(t, openapitest.CountDiagsAt(diags, diag.InferredDiscriminator, ir.SeverityInfo))
}

// TestDiscriminatorInference_CombinesTheMarksANodeCarries pins that the
// policy's mark adds to the marks other heuristics left on the node it reads
// in, rather than replacing them: a union whose mapping it fills, one whose
// discriminator it reads in, and a subtype whose tag it reads, each deprecated
// by an extension the promotion policy reads.
func TestDiscriminatorInference_CombinesTheMarksANodeCarries(t *testing.T) {
	t.Parallel()
	const deprecated = "      x-stability: deprecated\n"
	const variants = "[{$ref: '#/components/schemas/Json'}, {$ref: '#/components/schemas/Text'}]\n"
	union := "    U:\n" + deprecated + "      discriminator: {propertyName: type}\n      oneOf: " + variants
	rest := taggedVariants + "    V:\n" + deprecated + "      anyOf: " + variants +
		"    Base: {type: object, properties: {type: {type: string}}, discriminator: {propertyName: type}}\n" +
		"    Sub:\n" + deprecated + "      allOf: [{$ref: '#/components/schemas/Base'}, {properties: {type: {const: sub}}}]\n"
	want := ir.JoinInferred(promotion.ExtensionPromotionHeuristic, openapi.DiscriminatorInferenceHeuristic)
	for _, doc := range taggedOrders(t, union, rest) {
		assert.Equal(t, mappingOf(map[string]string{"json": "Json", "text": "Text"}), taggedUnion(t, doc).Discriminator.Mapping)
		assert.Equal(t, want, taggedUnion(t, doc).Provenance.Inferred)
		union, ok := typeByName(doc, "V").(*ir.Union)
		require.True(t, ok, "V lowers to a union; got %T", typeByName(doc, "V"))
		require.NotNil(t, union.Discriminator)
		assert.True(t, union.Discriminator.IsInferred, "V's discriminator is read in")
		assert.Equal(t, want, union.Provenance.Inferred)
		sub, ok := typeByName(doc, "Sub").(*ir.Model)
		require.True(t, ok, "Sub lowers to a model; got %T", typeByName(doc, "Sub"))
		assert.Equal(t, "sub", sub.DiscriminatorValue)
		assert.Equal(t, want, sub.Provenance.Inferred)
	}
}

// TestDiscriminatorInference_ReadsADistributedUnion pins that the reading
// meets a union whose variants compose the body beside it: each variant's tag
// is read across its composition, the branch's pin holding where the body
// redeclares the tag as a string, and the mapping read off them replaces the
// implicit one written out for the composed variants, or tags a union
// declaring no discriminator.
func TestDiscriminatorInference_ReadsADistributedUnion(t *testing.T) {
	t.Parallel()
	const disc = "      discriminator: {propertyName: type}\n"
	cases := []struct {
		name, body, disc string
	}{
		{"declared, the body writing another property", "{note: {type: string}}", disc},
		{"declared, the body redeclaring the tag", "{type: {type: string}, note: {type: string}}", disc},
		{"undeclared, the body redeclaring the tag", "{type: {type: string}, note: {type: string}}", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			union := "    U:\n      type: object\n      properties: " + c.body + "\n" + c.disc +
				"      oneOf: [{$ref: '#/components/schemas/Json'}, {$ref: '#/components/schemas/Text'}]\n"
			for _, doc := range taggedOrders(t, union, taggedVariants) {
				union := taggedUnion(t, doc)
				require.Len(t, union.Variants, 2)
				require.NotNil(t, union.Discriminator)
				assert.Equal(t, c.disc == "", union.Discriminator.IsInferred, "only an undeclared discriminator is inferred")
				assert.Equal(t, "type", union.Discriminator.PropertyName)
				assert.Equal(t, map[string]ir.TypeID{"json": union.Variants[0].Type.Target, "text": union.Variants[1].Type.Target},
					union.Discriminator.Mapping)
				assert.Equal(t, openapi.DiscriminatorInferenceHeuristic, union.Provenance.Inferred)
			}
		})
	}
}

// inlinePin is an object requiring a `type` of the schema tag.
func inlinePin(tag string) string {
	return "{type: object, required: [type], properties: {type: " + tag + "}}"
}

// unionAt is where taggedOrders' union U is written.
const unionAt = "/components/schemas/U"

// taggedOrders compiles union and rest in both declaration orders, requires
// each to validate, drawing a finding of each code drawn names and no other,
// and the two to agree on their types and on what they report, and returns
// both: the reading runs once every node is interned, so a variant lowered
// after the union must read alike.
func taggedOrders(t *testing.T, union, rest string, drawn ...string) []*ir.Document {
	t.Helper()
	docs := make([]*ir.Document, 0, 2)
	for _, src := range []string{union + rest, rest + union} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", src))
		openapitest.RequireNoErrorDiags(t, diags)
		var codes []string
		for _, diagnostic := range routeFindings(t, doc) {
			codes = append(codes, diagnostic.Code)
		}
		assert.Equal(t, drawn, codes, "the document must validate")
		doc.Diagnostics = diags
		docs = append(docs, doc)
	}
	assert.Empty(t, cmp.Diff(docs[0].Types, docs[1].Types, orderInvariantIR()...),
		"declaration order must not change the types")
	assert.Equal(t, reported(docs[0].Diagnostics), reported(docs[1].Diagnostics))
	return docs
}

// taggedUnion returns the union U lowers to.
func taggedUnion(t *testing.T, doc *ir.Document) *ir.Union {
	t.Helper()
	union, ok := typeByName(doc, "U").(*ir.Union)
	require.True(t, ok, "U lowers to a union; got %T", typeByName(doc, "U"))
	return union
}

// mappingOf spells a mapping by the component names, or the positions under
// U, its targets lower from.
func mappingOf(want map[string]string) map[string]ir.TypeID {
	out := make(map[string]ir.TypeID, len(want))
	for tag, target := range want {
		if strings.HasPrefix(target, "U/") {
			out[tag] = ir.TypeID("type/anonymous/components/schemas/" + target)
			continue
		}
		out[tag] = componentID(target)
	}
	return out
}
