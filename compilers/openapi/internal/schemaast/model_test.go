// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schemaast_test

import (
	"encoding/json/jsontext"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	"github.com/speakeasy-api/openapi/marshaller"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/ir/irtest"
)

// text returns the scalar node spells, or "<nil>".
func text(node *yaml.Node) string {
	if node == nil {
		return "<nil>"
	}
	return node.Value
}

// texts returns the scalars ns spell.
func texts(namespace []*yaml.Node) []string {
	out := make([]string, len(namespace))
	for i, node := range namespace {
		out[i] = text(node)
	}
	return out
}

// kinds returns the kinds the schema sub names writes.
func kinds(t *testing.T, table *schemaast.SchemaCache, sub schemaast.Subschema) []schemaast.JSONSchemaTypeName {
	t.Helper()
	st := table.Subschema(sub)
	require.Equal(t, schemaast.FormObject, st.Form, "%+v", sub)
	require.NotNil(t, st.Kinds, "%+v", sub)
	return st.Kinds.Types
}

// int64s returns the counts ps point at, -1 for a nil one.
func int64s(ps ...*int64) []int64 {
	out := make([]int64, len(ps))
	for i, p := range ps {
		out[i] = -1
		if p != nil {
			out[i] = *p
		}
	}
	return out
}

// bools returns the flags ps point at, "unset" for a nil one.
func bools(ps ...*bool) []string {
	out := make([]string, len(ps))
	for i, p := range ps {
		switch {
		case p == nil:
			out[i] = "unset"
		case *p:
			out[i] = "true"
		default:
			out[i] = "false"
		}
	}
	return out
}

// TestRead_FillsEachSlotFromItsKeywords reads one schema per slot writing
// every keyword of it, at 3.1, and at 3.0 and in draft 7 for the keywords
// only those define, and holds each typed field to what was written.
func TestRead_FillsEachSlotFromItsKeywords(t *testing.T) {
	t.Parallel()
	table, loweringContext := tableOver(t, document("3.1.0",
		`Kinds: {type: [string, "null"]}`,
		`Values: {enum: [a, b], const: c}`,
		`Format: {format: int32}`,
		`Number: {minimum: 1, maximum: 9, exclusiveMinimum: 0, exclusiveMaximum: 10, multipleOf: 2}`,
		`Text: {minLength: 1, maxLength: 5, pattern: '^a', contentEncoding: base64, contentMediaType: image/png, `+
			`contentSchema: {type: string}}`,
		`Array: {items: {type: string}, prefixItems: [{type: integer}], contains: {type: boolean}, minContains: 1, `+
			`maxContains: 2, minItems: 3, maxItems: 4, uniqueItems: true, unevaluatedItems: false}`,
		`Object: {properties: {a: {type: string}}, patternProperties: {'^x': {type: integer}}, additionalProperties: false, `+
			`propertyNames: {type: string}, required: [a], dependentRequired: {a: [b]}, minProperties: 1, maxProperties: 4, `+
			`discriminator: {propertyName: a, mapping: {x: '#/components/schemas/Kinds'}}, unevaluatedProperties: true}`,
		`Choice: {oneOf: [{type: string}], anyOf: [{type: integer}, {type: boolean}]}`,
		`Logic: {not: {type: integer}, if: {type: string}, then: {type: number}, else: {type: boolean}, `+
			`dependentSchemas: {a: {type: object}}}`,
		`Notes: {title: T, description: D, default: d, example: e, examples: [x, y], deprecated: true, readOnly: true, `+
			`writeOnly: false, xml: {name: n, namespace: 'https://example.com/ns', prefix: p, attribute: true, wrapped: false}, `+
			`externalDocs: {description: E, url: 'https://example.com'}, $comment: c}`,
		`Flags: {deprecated: true, readOnly: false}`,
		`Conjunction: {allOf: [{type: string}]}`,
		`Reference: {$ref: '#/components/schemas/Kinds'}`,
	), rulesAt(t, "3.1.0", ""))
	at := func(name string) *schemaast.NormalizedSchema {
		st := table.At(component(loweringContext, name))
		require.Equal(t, schemaast.FormObject, st.Form, name)
		return st
	}

	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindString, schemaast.KindNull}, at("Kinds").Kinds.Types)

	values := at("Values").Values
	assert.Equal(t, []string{"a", "b"}, texts(values.Enum))
	assert.Equal(t, "c", text(values.Const))

	assert.Equal(t, "int32", at("Format").Format.Name)

	number := at("Number").Number
	assert.Equal(t, []string{"1", "9", "0", "10", "2"}, texts([]*yaml.Node{number.Minimum, number.Maximum,
		number.ExclusiveMinimum, number.ExclusiveMaximum, number.MultipleOf}))

	textual := at("Text").String
	assert.Equal(t, []int64{1, 5}, int64s(textual.MinLength, textual.MaxLength))
	assert.Equal(t, []string{"^a", "base64", "image/png"}, []string{textual.Pattern, textual.ContentEncoding,
		textual.ContentMediaType})
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindString}, kinds(t, table, textual.ContentSchema))

	array := at("Array").Array
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindString}, kinds(t, table, array.Items))
	require.Len(t, array.PrefixItems, 1)
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindInteger}, kinds(t, table, array.PrefixItems[0]))
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindBoolean}, kinds(t, table, array.Contains))
	assert.Equal(t, []int64{1, 2, 3, 4}, int64s(array.MinContains, array.MaxContains, array.MinItems, array.MaxItems))
	assert.Equal(t, []string{"true"}, bools(array.UniqueItems))
	assert.Equal(t, schemaast.FormFalse, table.Subschema(array.UnevaluatedItems).Form)

	object := at("Object").Object
	require.Len(t, object.Properties, 1)
	assert.Equal(t, "a", object.Properties[0].Name)
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindString}, kinds(t, table, object.Properties[0]))
	require.Len(t, object.PatternProperties, 1)
	assert.Equal(t, "^x", object.PatternProperties[0].Name)
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindInteger}, kinds(t, table, object.PatternProperties[0]))
	assert.Equal(t, schemaast.FormFalse, table.Subschema(object.AdditionalProperties).Form)
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindString}, kinds(t, table, object.PropertyNames))
	assert.Equal(t, schemaast.FormTrue, table.Subschema(object.UnevaluatedProperties).Form)
	assert.Equal(t, []string{"a"}, object.Required)
	require.NotNil(t, object.DependentRequired)
	assert.Equal(t, yaml.MappingNode, object.DependentRequired.Kind)
	assert.Equal(t, []int64{1, 4}, int64s(object.MinProperties, object.MaxProperties))
	require.NotNil(t, object.Discriminator)
	assert.Equal(t, "a", object.Discriminator.PropertyName)
	assert.Equal(t, []schemaast.MappingEntry{{Value: "x", Target: "#/components/schemas/Kinds"}},
		object.Discriminator.Mapping)
	want := component(loweringContext, "Object")
	want.Pointer += "/discriminator"
	assert.Equal(t, want, object.Discriminator.At)
	assert.Equal(t, yaml.MappingNode, object.Discriminator.Node.Kind)

	choice := at("Choice").Choice
	require.Len(t, choice.OneOf, 1)
	require.Len(t, choice.AnyOf, 2)
	assert.Equal(t, []int{0, 1}, []int{choice.AnyOf[0].Index, choice.AnyOf[1].Index})
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindBoolean}, kinds(t, table, choice.AnyOf[1]))

	logic := at("Logic").Logic
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindInteger}, kinds(t, table, logic.Not))
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindString}, kinds(t, table, logic.If))
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindNumber}, kinds(t, table, logic.Then))
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindBoolean}, kinds(t, table, logic.Else))
	require.Len(t, logic.DependentSchemas, 1)
	assert.Equal(t, "a", logic.DependentSchemas[0].Name)
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindObject}, kinds(t, table, logic.DependentSchemas[0]))

	notes := at("Notes").Annotations
	assert.Equal(t, []string{"T", "D"}, []string{notes.Title, notes.Description})
	assert.Equal(t, []string{"d", "e", "c"}, texts([]*yaml.Node{notes.Default, notes.Example, notes.Comment}))
	assert.Equal(t, []string{"x", "y"}, texts(notes.Examples))
	assert.Equal(t, []string{"true", "true", "false"}, bools(notes.Deprecated, notes.ReadOnly, notes.WriteOnly))
	flags := at("Flags").Annotations
	assert.Equal(t, []string{"true", "false"}, bools(flags.Deprecated, flags.ReadOnly), "each flag from its own key")
	require.NotNil(t, notes.XML)
	assert.Equal(t, []string{"n", "https://example.com/ns", "p"}, []string{*notes.XML.Name, *notes.XML.Namespace,
		*notes.XML.Prefix})
	assert.Equal(t, []string{"true", "false"}, bools(notes.XML.Attribute, notes.XML.Wrapped))
	require.NotNil(t, notes.ExternalDocs)
	assert.Equal(t, []string{"E", "https://example.com"}, []string{notes.ExternalDocs.Description, notes.ExternalDocs.URL})
	assert.Equal(t, yaml.MappingNode, notes.ExternalDocs.Node.Kind)
	assert.Equal(t, yaml.MappingNode, notes.XML.Node.Kind)

	conjunction := at("Conjunction")
	require.Len(t, conjunction.AllOf, 1)
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindString}, kinds(t, table, conjunction.AllOf[0]))

	ref := at("Reference").Ref
	require.NotNil(t, ref)
	assert.Equal(t, "$ref", ref.Keyword)
	assert.True(t, ref.Bound)
	assert.Equal(t, component(loweringContext, "Kinds"), ref.Entry.Hop.Target)

	at30, c30 := tableOver(t, document("3.0.3", `Nullable: {type: string, nullable: true}`), rulesAt(t, "3.0.3", ""))
	assert.Equal(t, []string{"true"}, bools(at30.At(component(c30, "Nullable")).Kinds.Nullable))

	const draft07 = "http://json-schema.org/draft-07/schema#"
	d7, c7 := tableOver(t, "jsonSchemaDialect: '"+draft07+"'\n"+document("3.1.0",
		`Drafted: {additionalItems: false, dependencies: {a: [b]}}`), rulesAt(t, "3.1.0", draft07))
	drafted := d7.At(component(c7, "Drafted"))
	assert.Equal(t, "false", text(drafted.Array.AdditionalItems))
	require.NotNil(t, drafted.Logic.Dependencies)
	assert.Equal(t, yaml.MappingNode, drafted.Logic.Dependencies.Kind)
}

// TestRead_AKeyTheDialectDoesNotDefineIsUnknown pins that a key's slot is the
// rows', not its name's: a keyword they do not define is unknown, as an
// extension is, and one they define later is read in its slot. The value of
// each is read into its keyword's slot all the same, since a policy reads a
// 3.0 `nullable` in a 3.1 schema (docs/compilers/openapi.md#nullable), and an
// extension fills none.
func TestRead_AKeyTheDialectDoesNotDefineIsUnknown(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		version, key, value string
		slot                specrules.Slot
		later               bool
		read                func(*schemaast.NormalizedSchema) bool
	}{
		{"3.1.0", "nullable", "true", specrules.SlotUnknown, false, func(st *schemaast.NormalizedSchema) bool {
			return st.Kinds != nil && st.Kinds.Nullable != nil && *st.Kinds.Nullable
		}},
		{"3.1.0", "additionalItems", "false", specrules.SlotUnknown, false, func(st *schemaast.NormalizedSchema) bool {
			return st.Array != nil && text(st.Array.AdditionalItems) == "false"
		}},
		{"3.1.0", "x-a", "1", specrules.SlotUnknown, false, func(st *schemaast.NormalizedSchema) bool {
			return st.Kinds == nil && st.Values == nil && st.Format == nil && st.Number == nil && st.String == nil &&
				st.Array == nil && st.Object == nil && st.Choice == nil && st.Logic == nil && st.Annotations == nil
		}},
		{"3.0.3", "prefixItems", "[{}]", specrules.SlotArray, true, func(st *schemaast.NormalizedSchema) bool {
			return st.Array != nil && len(st.Array.PrefixItems) == 1
		}},
	} {
		table, loweringContext := tableOver(t, document(tc.version, "A: {"+tc.key+": "+tc.value+"}"), rulesAt(t, tc.version, ""))
		st := table.At(component(loweringContext, "A"))
		key, read := st.Key(tc.key)
		require.True(t, read, tc.key)
		assert.Equal(t, tc.slot, key.Slot, tc.key)
		assert.Equal(t, tc.later, key.DefinedOnlyInLaterMinor, tc.key)
		assert.True(t, tc.read(st), "%s: what the slots hold", tc.key)
	}
}

// TestRead_ANullKeywordIsWrittenAndLeftOut reads the schemas of the
// null-keywords case: each null keyword is written and its key left out, bar
// `const`, whose null is the instance it holds
// (docs/compilers/openapi.md#null-keywords), and its slot holds what the
// parser's model reads of it, which is nothing but for `type`.
func TestRead_ANullKeywordIsWrittenAndLeftOut(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile(filepath.Join(irtest.RepoRoot(t), "testdata", "conformance", "openapi", "null-keywords.yaml"))
	require.NoError(t, err)
	table, loweringContext := tableOver(t, string(src), rulesAt(t, "3.1.0", ""))
	at := func(pointer string) *schemaast.NormalizedSchema {
		st := table.At(loweringContext.DocPointer(jsontext.Pointer(pointer)))
		require.Equal(t, schemaast.FormObject, st.Form, pointer)
		return st
	}
	leftOut := func(st *schemaast.NormalizedSchema, key string) {
		t.Helper()
		readKey, read := st.Key(key)
		assert.False(t, read, key)
		assert.True(t, readKey.WritesNull(), key)
	}

	described := at("/components/schemas/Described")
	leftOut(described, "description")
	assert.Empty(t, described.Annotations.Description)

	bounded := at("/components/schemas/Bounded")
	leftOut(bounded, "maximum")
	assert.Nil(t, bounded.Number.Maximum)

	enumerated := at("/components/schemas/Enumerated")
	leftOut(enumerated, "enum")
	require.NotNil(t, enumerated.Values, "a null enum is written")
	assert.Nil(t, enumerated.Values.Enum, "and read as left out")

	kinded := at("/components/schemas/Typed")
	leftOut(kinded, "type")
	assert.Equal(t, []schemaast.JSONSchemaTypeName{""}, kinded.Kinds.Types,
		"the model's reading of a null type (docs/parser-library.md#null-type-is-empty)")

	identified := at("/components/schemas/Identified")
	leftOut(identified, "$id")
	leftOut(identified, "discriminator")
	leftOut(identified, "readOnly")
	assert.Nil(t, identified.Object.Discriminator)
	assert.Nil(t, identified.Annotations.ReadOnly)

	constant := at("/components/schemas/Values/properties/c")
	otherKey, read := constant.Key("const")
	assert.True(t, read, "a null const is the instance it holds")
	assert.True(t, otherKey.WritesNull())
	require.NotNil(t, constant.Values)
}

// TestRead_AKeywordMergedPastTheBoundHasNoKeyAndNoValue reads schemas whose
// `<<` chains run past yamltree.MergeDepthLimit, as a list of sources and as
// a source within the bound beneath one past it: each is Truncated, its keys
// list only what reaches it within the bound, and no keyword merged past it,
// one of each slot, has a typed value, though the parser's model holds one.
// The model's list of keys it holds no field for stays. An anchor merged in
// both past the bound and within it is read whole, its schema Truncated all
// the same, and a mapping whose merges stay within the bound is not.
func TestRead_AKeywordMergedPastTheBoundHasNoKeyAndNoValue(t *testing.T) {
	t.Parallel()
	var spec strings.Builder
	spec.WriteString("openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\n" +
		"x-c0: &c0 {allOf: [{}], type: object, enum: [{}], format: f, minLength: 1, minItems: 2, maximum: 9, " +
		"exclusiveMinimum: 1, properties: {x: {}}, discriminator: {propertyName: k, x: 1}, oneOf: [{}], not: {}, " +
		"description: d, foo: 1}\nx-s: &s {title: S}\n")
	for i := 1; i <= yamltree.MergeDepthLimit; i++ {
		fmt.Fprintf(&spec, "x-c%d: &c%d {<<: *c%d}\n", i, i, i-1)
	}
	last := yamltree.MergeDepthLimit
	fmt.Fprintf(&spec, "components:\n  schemas:\n    P: {<<: *c%d, title: P}\n    L: {<<: [*c%d, *s]}\n"+
		"    N: {<<: {<<: [*c%d, *s]}}\n    W: {<<: *c%d}\n    R: {<<: [*c%d, *c1]}\n", last, last, last-1, last-1, last)
	table, loweringContext := tableOver(t, spec.String(), rulesAt(t, "3.1.0", ""))
	schemaStatement := table.At(component(loweringContext, "P"))
	require.Equal(t, schemaast.FormObject, schemaStatement.Form)
	assert.True(t, schemaStatement.Truncated)

	names := make([]string, len(schemaStatement.Keys))
	for i, key := range schemaStatement.Keys {
		names[i] = key.Name
	}
	assert.Equal(t, []string{"title"}, names, "the raw mapping lists nothing past the bound")
	assert.NotNil(t, loweringContext.Bindings().SchemaAt(component(loweringContext, "P")).GetSchema().Discriminator, "though the model holds it")
	assert.Equal(t, []string{"foo"}, schemaStatement.Unknown, "the model's list names a key it holds no field for")
	assert.Nil(t, schemaStatement.AllOf)
	assert.Nil(t, schemaStatement.Entries)
	for name, slot := range map[string]bool{"Kinds": schemaStatement.Kinds == nil, "Values": schemaStatement.Values == nil, "Format": schemaStatement.Format == nil,
		"Number": schemaStatement.Number == nil, "Text": schemaStatement.String == nil, "Array": schemaStatement.Array == nil, "Object": schemaStatement.Object == nil,
		"Choice": schemaStatement.Choice == nil, "Logic": schemaStatement.Logic == nil} {
		assert.True(t, slot, "%s holds nothing merged past the bound", name)
	}
	require.NotNil(t, schemaStatement.Annotations)
	assert.Equal(t, []string{"P", ""}, []string{schemaStatement.Annotations.Title, schemaStatement.Annotations.Description})
	_, found := schemaStatement.Property("x")
	assert.False(t, found, "a property merged past the bound is no property")

	for _, name := range []string{"L", "N"} {
		schemaStatement := table.At(component(loweringContext, name))
		assert.True(t, schemaStatement.Truncated, name)
		require.NotNil(t, schemaStatement.Annotations, name)
		assert.Equal(t, "S", schemaStatement.Annotations.Title, "%s: a source within the bound is read", name)
		assert.Nil(t, schemaStatement.Kinds, name)
	}
	twice := table.At(component(loweringContext, "R"))
	assert.True(t, twice.Truncated, "one path to the anchor runs past the bound")
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindObject}, twice.Kinds.Types, "the other reads it within")
	assert.Equal(t, []int64{1, 2}, int64s(twice.String.MinLength, twice.Array.MinItems))
	within := table.At(component(loweringContext, "W"))
	assert.False(t, within.Truncated)
	assert.Equal(t, []schemaast.JSONSchemaTypeName{schemaast.KindObject}, within.Kinds.Types)
	assert.Equal(t, []int64{1, 2}, int64s(within.String.MinLength, within.Array.MinItems))
	_, found = within.Property("x")
	assert.True(t, found)
}

// TestRead_ReadsWhatAValueStates pins each truth a value reads as, a value
// the bindings do not know, which is read with no position, and a keyword
// whose value the parser's model does not hold.
func TestRead_ReadsWhatAValueStates(t *testing.T) {
	t.Parallel()
	const draft07 = "http://json-schema.org/draft-07/schema#"
	chain := strings.Repeat("{type: array, items: ", refmodel.MaxRepairDepth+2) + "[{}]" + strings.Repeat("}", refmodel.MaxRepairDepth+2)
	table, loweringContext := tableOver(t, "jsonSchemaDialect: '"+draft07+"'\n"+document("3.1.0",
		`Truths: {allOf: [true, false], properties: {none: null}}`,
		`Empty: {properties: {}, $comment: c, x-a: 1}`,
		`Nulls: {nullable: null, format: null, maxLength: null, anyOf: null}`,
		`Bare: {}`,
		`Disc: {discriminator: {propertyName: a}}`,
		"Chain: "+chain,
	), rulesAt(t, "3.1.0", draft07))

	truths := table.At(component(loweringContext, "Truths"))
	require.Len(t, truths.AllOf, 2)
	assert.Equal(t, schemaast.FormTrue, table.Subschema(truths.AllOf[0]).Form)
	assert.Equal(t, schemaast.FormFalse, table.Subschema(truths.AllOf[1]).Form)
	none := table.Subschema(truths.Object.Properties[0])
	assert.Equal(t, schemaast.FormAbsent, none.Form, "a null schema is written as none")
	assert.Empty(t, none.Keys)
	assert.Equal(t, yaml.ScalarNode, none.Node.Kind)

	past := loweringContext.DocPointer(jsontext.Pointer("/components/schemas/Chain" + strings.Repeat("/items", refmodel.MaxRepairDepth+1)))
	unread := table.At(past)
	assert.Equal(t, schemaast.FormMalformed, unread.Form)
	assert.Empty(t, unread.Keys)
	assert.Equal(t, yaml.MappingNode, unread.Node.Kind)

	absent := table.At(component(loweringContext, "Nothing"))
	assert.Equal(t, schemaast.FormAbsent, absent.Form)
	assert.Equal(t, reftable.DocumentPointer{}, absent.At)
	assert.Same(t, absent, table.Read(nil))

	empty := table.At(component(loweringContext, "Empty"))
	assert.Nil(t, empty.Object.Properties)
	nulls := table.At(component(loweringContext, "Nulls"))
	require.NotNil(t, nulls.Kinds, "a key the model holds nothing for opens its slot")
	assert.Nil(t, nulls.Kinds.Nullable)
	require.NotNil(t, nulls.Format)
	assert.Empty(t, nulls.Format.Name)
	require.NotNil(t, nulls.String)
	assert.Nil(t, nulls.String.MaxLength)
	require.NotNil(t, nulls.Choice)
	assert.Nil(t, nulls.Choice.AnyOf)
	bare := table.At(component(loweringContext, "Bare"))
	assert.Equal(t, schemaast.FormObject, bare.Form)
	assert.Empty(t, bare.Keys)

	var misshapen yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(`{xml: a, externalDocs: a, discriminator: a}`), &misshapen))
	decoded := &oas3.JSONSchema[oas3.Referenceable]{}
	_, err := marshaller.UnmarshalNode(t.Context(), "", misshapen.Content[0], decoded)
	require.NoError(t, err)
	unchecked := schemaast.NewSchemaCache(schemaast.Source{Rules: everywhere(rulesAt(t, "3.1.0", ""))}).Of(decoded)
	require.Len(t, unchecked.Keys, 3, "a schema no load checked, decoded alone")
	assert.Nil(t, unchecked.Annotations.XML, "a value the parser's model does not hold opens its slot and fills nothing")
	assert.Nil(t, unchecked.Annotations.ExternalDocs)
	assert.Nil(t, unchecked.Object.Discriminator)
	comment, _ := empty.Key("$comment")
	extension, _ := empty.Key("x-a")
	assert.False(t, comment.Modeled, "the parser's model holds no $comment")
	assert.True(t, extension.Modeled, "the parser's model holds extensions")
	_, read := empty.Key("absent")
	assert.False(t, read)
	_, read = (*schemaast.Schema)(nil).Key("type")
	assert.False(t, read, "a nil schema writes nothing")

	js := loweringContext.Bindings().SchemaAt(component(loweringContext, "Disc"))
	unknown := schemaast.NewSchemaCache(schemaast.Source{Rules: everywhere(rulesAt(t, "3.1.0", ""))}).Of(js)
	assert.Equal(t, reftable.DocumentPointer{}, unknown.At, "a value the bindings do not know has no position")
	require.NotNil(t, unknown.Object.Discriminator)
	assert.Equal(t, "a", unknown.Object.Discriminator.PropertyName)
	assert.Nil(t, unknown.Object.Discriminator.Mapping)
	assert.Equal(t, reftable.DocumentPointer{}, unknown.Object.Discriminator.At, "nor has its discriminator")

	unruled := schemaast.NewSchemaCache(schemaast.Source{Bindings: loweringContext.Bindings()}).Of(js)
	key, _ := unruled.Key("discriminator")
	assert.Equal(t, specrules.SlotUnknown, key.Slot, "no rows place a key")
	require.NotNil(t, unruled.Object, "its value is read all the same")
	assert.Equal(t, "a", unruled.Object.Discriminator.PropertyName)
}

// extensionNames returns the names list holds, in its order.
func extensionNames(list []schemaast.Extension) []string {
	out := make([]string, len(list))
	for i, extension := range list {
		out[i] = extension.Name
	}
	return out
}

// TestRead_ListsExtensionsAsTheModelHoldsThem holds a schema's extensions, and
// those of its xml, discriminator and externalDocs objects, to the parser's
// model: in the order they are written, and one merged in through `<<` from
// past yamltree.MergeDepthLimit, whose pair the schema's keys, and the xml
// object's node as the compiler reads it, do not reach.
func TestRead_ListsExtensionsAsTheModelHoldsThem(t *testing.T) {
	t.Parallel()
	var spec strings.Builder
	spec.WriteString("openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\n" +
		"x-c0: &c0 {x-a: 1}\nx-d0: &d0 {x-x: 2}\n")
	for i := 1; i <= yamltree.MergeDepthLimit; i++ {
		fmt.Fprintf(&spec, "x-c%d: &c%d {<<: *c%d}\nx-d%d: &d%d {<<: *d%d}\n", i, i, i-1, i, i, i-1)
	}
	fmt.Fprintf(&spec, "components:\n  schemas:\n    P: {<<: *c%d, title: P, xml: {<<: *d%d, name: n}}\n",
		yamltree.MergeDepthLimit, yamltree.MergeDepthLimit)
	spec.WriteString("    O: {x-b: 1, x-a: 2, type: object, xml: {x-y: 1, x-w: 2}, discriminator: {propertyName: k, x-d: 1}, " +
		"externalDocs: {url: 'https://d.example', x-e: 1}}\n")
	table, loweringContext := tableOver(t, spec.String(), rulesAt(t, "3.1.0", ""))

	schemaStatement := table.At(component(loweringContext, "P"))
	require.Equal(t, schemaast.FormObject, schemaStatement.Form)
	assert.Equal(t, []string{"x-a"}, extensionNames(schemaStatement.Extensions), "the model's, past the bound")
	_, read := schemaStatement.Key("x-a")
	assert.False(t, read, "the keys do not reach it")
	require.NotNil(t, schemaStatement.Annotations.XML)
	assert.Equal(t, []string{"x-x"}, extensionNames(schemaStatement.Annotations.XML.Extensions), "an xml object's, past the bound")
	assert.Nil(t, yamltree.Child(schemaStatement.Annotations.XML.Node, "x-x"), "which its node does not reach")

	lowered := table.At(component(loweringContext, "O"))
	assert.Equal(t, []string{"x-b", "x-a"}, extensionNames(lowered.Extensions), "in source order")
	assert.Equal(t, "2", text(lowered.Extensions[1].Node))
	assert.Equal(t, []string{"x-y", "x-w"}, extensionNames(lowered.Annotations.XML.Extensions))
	assert.Equal(t, []string{"x-d"}, extensionNames(lowered.Object.Discriminator.Extensions))
	assert.Equal(t, []string{"x-e"}, extensionNames(lowered.Annotations.ExternalDocs.Extensions))
	assert.Nil(t, table.At(component(loweringContext, "Absent")).Extensions)
}

// TestSubschema_TruthTellsNoSchemaFromFalse pins what a value written where a
// schema belongs states, read from its Subschema and from its statement alike.
// The parser decodes a null, a string, a number or a list as the `false` schema
// (docs/parser-library.md#null-schema-is-false), which admits no value where
// these state nothing, so only the node tells them apart, through an alias too;
// and it decodes a mapping it fails beneath as a boolean
// (docs/parser-library.md#failure-beneath-itself). Only a written `false`, and
// such a mapping, read as the false schema, and the model holds every value
// written, so HasParsedNode tells any of them from a keyword left out.
func TestSubschema_TruthTellsNoSchemaFromFalse(t *testing.T) {
	t.Parallel()
	rows := []struct {
		name, value string
		want        schemaast.SchemaValueForm
	}{
		{"the word null", "null", schemaast.FormAbsent},
		{"a tilde", "~", schemaast.FormAbsent},
		{"an empty value", "", schemaast.FormAbsent},
		{"a null that is anchored", "&n null", schemaast.FormAbsent},
		{"an alias to an anchored null", "*n", schemaast.FormAbsent},
		{"false", "false", schemaast.FormFalse},
		{"a false that is anchored", "&f false", schemaast.FormFalse},
		{"an alias to an anchored false", "*f", schemaast.FormFalse},
		{"true", "true", schemaast.FormTrue},
		{"an object", "{type: string}", schemaast.FormObject},
		{"an empty object", "{}", schemaast.FormObject},
		{"a string", "hello", schemaast.FormAbsent},
		{"a quoted false", `"false"`, schemaast.FormAbsent},
		{"a number", "7", schemaast.FormAbsent},
		{"a list", "[a]", schemaast.FormAbsent},
		{"a string tagged as one", "!!str true", schemaast.FormAbsent},
		{"a boolean tagged outside the ruleset", "!local true", schemaast.FormAbsent},
		{"a list that is anchored", "&l [a]", schemaast.FormAbsent},
		{"an alias to an anchored list", "*l", schemaast.FormAbsent},
		{"a tagged boolean", "!!bool false", schemaast.FormFalse},
	}
	var properties strings.Builder
	for i, row := range rows {
		fmt.Fprintf(&properties, "        p%d: %s\n", i, row.value)
	}
	depth := refmodel.MaxRepairDepth + 2
	chain := strings.Repeat("{type: array, items: ", depth) + "[{}]" + strings.Repeat("}", depth)
	table, loweringContext := tableOver(t, openapitest.ComponentSpecVer("3.1.0",
		"    A:\n      properties:\n"+properties.String()+"    Chain: "+chain+"\n"), rulesAt(t, "3.1.0", ""))

	a := table.At(component(loweringContext, "A"))
	require.Len(t, a.Object.Properties, len(rows))
	for i, row := range rows {
		sub := a.Object.Properties[i]
		require.Equal(t, fmt.Sprintf("p%d", i), sub.Name)
		assert.Equal(t, row.want, sub.SchemaValueForm(), "%s: the Sub", row.name)
		assert.Equal(t, row.want, table.Subschema(sub).Form, "%s: its statement", row.name)
		assert.Equal(t, row.want == schemaast.FormFalse, sub.SchemaValueForm().IsFalseSchema(), "%s: read as false", row.name)
		assert.True(t, table.Subschema(sub).HasParsedNode(), "%s: the model holds a value, its statement says", row.name)
	}
	assert.False(t, table.At(component(loweringContext, "Absent")).HasParsedNode(), "none is held where nothing is written")
	assert.False(t, (*schemaast.Schema)(nil).HasParsedNode())

	above := table.At(loweringContext.DocPointer(jsontext.Pointer("/components/schemas/Chain" + strings.Repeat("/items", depth-2))))
	require.Equal(t, schemaast.FormObject, above.Form)
	items := above.Array.Items
	assert.Equal(t, schemaast.FormMalformed, items.SchemaValueForm(), "a mapping read as a boolean")
	assert.Equal(t, schemaast.FormMalformed, table.Subschema(items).Form)
	assert.True(t, items.SchemaValueForm().IsFalseSchema(), "the parser reads it as false")

	assert.Equal(t, schemaast.FormAbsent, schemaast.Subschema{}.SchemaValueForm(), "no value at all")
	assert.False(t, schemaast.NewSchemaCache(schemaast.Source{}).Subschema(schemaast.Subschema{}).HasParsedNode(), "which the model holds none of")
	built := schemaast.NewSchemaCache(schemaast.Source{}).Of(oas3.NewJSONSchemaFromBool(false))
	assert.Equal(t, schemaast.FormFalse, built.Form, "a false schema built in memory, which has no node")
}

// TestRead_AReferenceHoldsTheModelsText pins Reference.String to the $ref the
// parser's model holds, which the bindings' entry does not say: empty for an
// empty $ref and for a $dynamicRef the bindings read as a $ref, so that
// annotation.At reads either as a declaration, and the $ref itself for one
// naming a schema.
func TestRead_AReferenceHoldsTheModelsText(t *testing.T) {
	t.Parallel()
	table, loweringContext := tableOver(t, document("3.1.0",
		`E: {$ref: ''}`, `D: {$dynamicRef: '#a'}`, `R: {$ref: '#/components/schemas/E'}`,
	), rulesAt(t, "3.1.0", ""))
	for _, tc := range []struct {
		name, keyword, text string
		kind                annotation.Kind
	}{
		{"E", "$ref", "", annotation.Declaration},
		{"D", "$dynamicRef", "", annotation.Declaration},
		{"R", "$ref", "#/components/schemas/E", annotation.Reference},
	} {
		st := table.At(component(loweringContext, tc.name))
		require.NotNil(t, st.Ref, tc.name)
		assert.Equal(t, tc.keyword, st.Ref.Keyword, tc.name)
		assert.True(t, st.Ref.Bound, "%s: the bindings read it", tc.name)
		assert.Equal(t, tc.text, st.Ref.Text, tc.name)
		assert.Equal(t, tc.kind, annotation.At(st).Kind, tc.name)
	}
}

// TestRead_AnExclusiveBoundHoldsTheArmTheModelRead pins Number's forms to the
// arm the parser's model read each exclusive bound as: a flag, true where the
// model reads a string such as `yes` as true and false where it holds a
// value in neither arm, or a bound.
func TestRead_AnExclusiveBoundHoldsTheArmTheModelRead(t *testing.T) {
	t.Parallel()
	flags, fc := tableOver(t, document("3.0.3",
		`F: {type: number, minimum: 5, exclusiveMinimum: yes, maximum: 9, exclusiveMaximum: false}`,
		`M: {type: number, minimum: 5}`,
	), rulesAt(t, "3.0.3", ""))
	schemaStatement := flags.At(component(fc, "F"))
	require.NotNil(t, schemaStatement.Number)
	assert.Equal(t, schemaast.ExclusiveTrue, schemaStatement.Number.ExclusiveMinimumForm)
	assert.Equal(t, schemaast.ExclusiveFalse, schemaStatement.Number.ExclusiveMaximumForm)
	assert.Equal(t, "5", text(schemaStatement.Number.Minimum))
	lowered := flags.At(component(fc, "M"))
	require.NotNil(t, lowered.Number, "a key opens the slot")
	assert.Equal(t, schemaast.NoExclusive, lowered.Number.ExclusiveMinimumForm)

	bounds, bc := tableOver(t, document("3.1.0", `B: {exclusiveMinimum: 5}`), rulesAt(t, "3.1.0", ""))
	b := bounds.At(component(bc, "B"))
	require.NotNil(t, b.Number)
	assert.Equal(t, schemaast.ExclusiveBound, b.Number.ExclusiveMinimumForm)
	assert.Equal(t, schemaast.NoExclusive, b.Number.ExclusiveMaximumForm)
	assert.Equal(t, "5", text(b.Number.ExclusiveMinimum))

	neither := oas3.NewExclusiveMaximumFromBool(true)
	neither.Left = nil
	built := schemaast.NewSchemaCache(schemaast.Source{}).Of(
		oas3.NewJSONSchemaFromSchema[oas3.Referenceable](&oas3.Schema{ExclusiveMaximum: neither}))
	require.NotNil(t, built.Number, "the model's value opens the slot")
	assert.Equal(t, schemaast.ExclusiveFalse, built.Number.ExclusiveMaximumForm, "a flag holding no value")
	assert.Equal(t, schemaast.NoExclusive, built.Number.ExclusiveMinimumForm)
}

// TestSchema_PropertyIsTheSubPropertiesLists pins Property to the parser's
// model: on a schema writing forty properties, one of them written twice, once
// through a merge, each name finds the Subschema Object.Properties lists under
// it, and a name the schema does not write, or any name on no schema object,
// finds none.
func TestSchema_PropertyIsTheSubPropertiesLists(t *testing.T) {
	t.Parallel()
	var properties strings.Builder
	for i := range 40 {
		fmt.Fprintf(&properties, ", p%d: {title: t%d}", i, i)
	}
	table, loweringContext := tableOver(t, document("3.1.0",
		"W: {properties: {<<: {p7: {title: merged}}"+properties.String()+"}}",
		"B: true",
	), rulesAt(t, "3.1.0", ""))
	schemaStatement := table.At(component(loweringContext, "W"))
	require.Len(t, schemaStatement.Object.Properties, 40)
	for i, listed := range schemaStatement.Object.Properties {
		name := fmt.Sprintf("p%d", i)
		got, ok := schemaStatement.Property(name)
		require.True(t, ok, name)
		assert.Equal(t, name, got.Name)
		assert.Same(t, table.Subschema(listed), table.Subschema(got), "%s: the Sub the list holds", name)
	}
	p7, _ := schemaStatement.Property("p7")
	assert.Equal(t, "t7", table.Subschema(p7).Annotations.Title, "a key written beside a merge is its own")

	_, ok := schemaStatement.Property("q")
	assert.False(t, ok, "a name not written")
	for name, schema := range map[string]*schemaast.Schema{
		"a boolean schema": table.At(component(loweringContext, "B")).Schema,
		"no schema":        table.At(component(loweringContext, "Absent")).Schema,
		"a nil schema":     nil,
	} {
		_, ok := schema.Property("p0")
		assert.False(t, ok, name)
	}
}
