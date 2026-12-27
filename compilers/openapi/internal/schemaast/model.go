// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schemaast

import (
	"iter"
	"slices"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
)

// model is the parser's schema value, which this file alone reads.
type model = oas3.JSONSchema[oas3.Referenceable]

// Of returns the statement of js, read on the first ask and remembered: its
// schema object, the reference that object writes beside other keys, and its
// inline allOf entries, flattened. A nil js reads as FormAbsent.
func (t *SchemaCache) Of(js *model) *NormalizedSchema {
	t.lookups++
	if st, ok := t.statements[js]; ok {
		return st
	}
	st := &NormalizedSchema{Schema: t.own(js)}
	if st.PositionRef != nil {
		st.Entries = []AllOfConjunct{{Schema: st.PositionRef}}
	}
	st.of = st
	t.flatten(st)
	t.statements[js] = st
	return st
}

// Parsed returns the parser's schema object schema was read from, nil for a nil
// schema and for a value that is no schema object: what the operation walk
// reads beside the statement (GitHub #1991). For a Truncated schema it is the
// copy fill read, holding only what schema's keys list (listedOnly), so the
// walk reads what the statement holds. It goes once that walk reads none.
func Parsed(schema *Schema) *oas3.Schema {
	if schema == nil {
		return nil
	}
	if schema.Truncated || schema.partial {
		return listedOnly(schema.m.GetSchema(), schema)
	}
	return schema.m.GetSchema()
}

// ParsedAt returns the parser's value st was read from, nil for a nil st: what
// the operation walk reads beside the statement (GitHub #1991). It goes once
// that walk reads none.
func ParsedAt(st *NormalizedSchema) *model {
	if st == nil {
		return nil
	}
	return st.m
}

// read returns the schema object js holds, read on the first ask and
// remembered, which reads no other object: where the bindings read it, its
// node, its truth and, for a stated one, its keys in their slots, its
// reference and each slot's values.
func (t *SchemaCache) read(js *model) *Schema {
	if schema, ok := t.schemas[js]; ok {
		return schema
	}
	t.reads++
	schema := &Schema{m: js, Form: truthOf(js)}
	t.schemas[js] = schema
	if js == nil {
		return schema
	}
	schema.At, _ = t.src.Bindings.Site(js)
	if schema.Form != FormObject {
		schema.Node = yamltree.Deref(js.GetCore().GetRootNode())
		return schema
	}
	oasSchema := js.GetSchema()
	schema.Node = yamltree.Deref(yamltree.DocumentRoot(oasSchema.GetRootNode()))
	schema.Unknown = oasSchema.GetCore().GetUnknownProperties()
	schema.Extensions = listedExtensions(oasSchema.GetExtensions().Len(), oasSchema.GetExtensions().All())
	readKeys(schema, t.src.Rules.RulesAt(schema.At))
	if schema.Truncated {
		dropOutranked(schema, oasSchema)
	}
	if keyword := t.src.Bindings.RefKeyword(js); keyword != "" {
		referenceSite, bound := t.src.Bindings.ReferenceSiteAt(js)
		schema.Ref = &Reference{Keyword: keyword, Text: string(oasSchema.GetRef()), Entry: referenceSite, Bound: bound}
	}
	fill(schema, oasSchema)
	return schema
}

// SchemaValueForm returns what the schema s names states, as
// SchemaCache.Subschema reads it, with no lookup.
func (s Subschema) SchemaValueForm() SchemaValueForm {
	return truthOf(s.m)
}

// HasParsedNode reports whether the parser's model holds a value here, a value written
// as no schema among them, which Form reads FormAbsent as it reads none
// (docs/parser-library.md#null-schema-is-false). It is false for a nil s.
func (s *Schema) HasParsedNode() bool {
	return s != nil && s.m != nil
}

// Property returns the schema s writes for the property name, as the parser's
// model holds it, by one lookup in the model's map: the Subschema
// Object.Properties lists under that name. It is false for a name s does not
// write, for a nil or unstated s, and for a `properties` its keys do not list
// (listedOnly).
func (s *Schema) Property(name string) (Subschema, bool) {
	if s == nil || s.Object == nil || len(s.Object.Properties) == 0 {
		return Subschema{}, false
	}
	property, ok := s.m.GetSchema().GetProperties().Get(name)
	if !ok {
		return Subschema{}, false
	}
	return Subschema{Name: name, m: property}, true
}

// truthOf returns what js states. The parser reads a value written as no
// schema as the `false` schema, which truthOf reads as FormAbsent by its node
// (docs/parser-library.md#null-schema-is-false), and a mapping it fails
// beneath as a boolean, which truthOf reads as FormMalformed
// (docs/parser-library.md#failure-beneath-itself).
func truthOf(js *model) SchemaValueForm {
	if js == nil {
		return FormAbsent
	}
	node := yamltree.Deref(js.GetCore().GetRootNode())
	if node != nil && node.Kind != yaml.MappingNode && (node.Kind != yaml.ScalarNode || node.ShortTag() != "!!bool") {
		return FormAbsent
	}
	switch {
	case !js.IsBool():
		return FormObject
	case node != nil && node.Kind == yaml.MappingNode:
		return FormMalformed
	case js.GetBool() != nil && !*js.GetBool():
		return FormFalse
	default:
		return FormTrue
	}
}

// fill reads each slot's values. A typed value is oasSchema's, the parser's
// model, as the walk reads the model; for a Truncated schema, only where
// schema's keys list its keyword (listedOnly). A value kept as the node it was
// written as is its key's. Each keyword lands in its own slot
// (specrules.ParamKeyOf) whatever the rows say: a policy reads a 3.0 `nullable` in
// a 3.1 schema (docs/compilers/openapi.md#nullable), and the key's Slot carries
// the rows' answer. A listed key whose value is not read opens its slot and
// fills nothing.
func fill(schema *Schema, oasSchema *oas3.Schema) {
	if schema.Truncated {
		oasSchema = listedOnly(oasSchema, schema)
	}
	schema.AllOf = listed(oasSchema.AllOf)
	schema.Kinds = kindsOf(oasSchema)
	schema.Number = numberOf(oasSchema)
	schema.Values = valuesOf(oasSchema)
	schema.Format = formatOf(oasSchema)
	schema.String = textOf(oasSchema)
	schema.Array = arrayOf(oasSchema)
	schema.Object = objectOf(oasSchema, schema.At)
	schema.Choice = choiceOf(oasSchema)
	schema.Logic = logicOf(oasSchema)
	schema.Annotations = notesOf(oasSchema)
	for _, key := range schema.Keys {
		open(schema, specrules.ParamKeyOf(key.Name))
		if key.read() {
			fillNode(schema, key)
		}
	}
}

// fillListed fills the slots of schema, a stated schema the parser read, from
// its model less every keyword its keys do not list (listedOnly).
func fillListed(schema *Schema) {
	fill(schema, listedOnly(schema.m.GetSchema(), schema))
}

// fillNode reads key, a key of a slot open in schema, into the field the
// statement keeps as the node it was written as, which its row of fillKeywords
// sets: a numeric bound, which the model holds as a float, and a keyword the
// model holds no field for. A key of no such field fills nothing.
func fillNode(schema *Schema, key Key) {
	for _, fillKeyword := range fillKeywords {
		if fillKeyword.set != nil && fillKeyword.name == key.Name {
			fillKeyword.set(schema, key.Node)
			return
		}
	}
}

// fillKeyword is one keyword fill reads: from the parser's model, whose field
// clear empties on a copy of it, or from the node its key holds, which set
// keeps, or both. node returns the node the parser read the keyword's value
// from, and is nil for a keyword the parser holds no field for.
type fillKeyword struct {
	name  string
	node  func(*oas3.Schema) *yaml.Node
	clear func(*oas3.Schema)
	set   func(*Schema, *yaml.Node)
}

// fillKeywords are the keywords fill reads, one row each.
var fillKeywords = []fillKeyword{
	{name: "allOf", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().AllOf.ValueNode },
		clear: func(schema *oas3.Schema) { schema.AllOf = nil }},
	{name: "type", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Type.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Type = nil }},
	{name: "nullable", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Nullable.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Nullable = nil }},
	{name: "exclusiveMinimum", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().ExclusiveMinimum.ValueNode },
		clear: func(schema *oas3.Schema) { schema.ExclusiveMinimum = nil },
		set:   func(schema *Schema, node *yaml.Node) { schema.Number.ExclusiveMinimum = node }},
	{name: "exclusiveMaximum", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().ExclusiveMaximum.ValueNode },
		clear: func(schema *oas3.Schema) { schema.ExclusiveMaximum = nil },
		set:   func(schema *Schema, node *yaml.Node) { schema.Number.ExclusiveMaximum = node }},
	{name: "enum", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Enum.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Enum = nil }},
	{name: "const", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Const.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Const = nil }},
	{name: "format", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Format.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Format = nil }},
	{name: "minLength", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().MinLength.ValueNode },
		clear: func(schema *oas3.Schema) { schema.MinLength = nil }},
	{name: "maxLength", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().MaxLength.ValueNode },
		clear: func(schema *oas3.Schema) { schema.MaxLength = nil }},
	{name: "pattern", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Pattern.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Pattern = nil }},
	{name: "contentEncoding", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().ContentEncoding.ValueNode },
		clear: func(schema *oas3.Schema) { schema.ContentEncoding = nil }},
	{name: "contentMediaType", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().ContentMediaType.ValueNode },
		clear: func(schema *oas3.Schema) { schema.ContentMediaType = nil }},
	{name: "contentSchema", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().ContentSchema.ValueNode },
		clear: func(schema *oas3.Schema) { schema.ContentSchema = nil }},
	{name: "items", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Items.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Items = nil }},
	{name: "prefixItems", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().PrefixItems.ValueNode },
		clear: func(schema *oas3.Schema) { schema.PrefixItems = nil }},
	{name: "contains", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Contains.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Contains = nil }},
	{name: "minContains", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().MinContains.ValueNode },
		clear: func(schema *oas3.Schema) { schema.MinContains = nil }},
	{name: "maxContains", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().MaxContains.ValueNode },
		clear: func(schema *oas3.Schema) { schema.MaxContains = nil }},
	{name: "minItems", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().MinItems.ValueNode },
		clear: func(schema *oas3.Schema) { schema.MinItems = nil }},
	{name: "maxItems", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().MaxItems.ValueNode },
		clear: func(schema *oas3.Schema) { schema.MaxItems = nil }},
	{name: "uniqueItems", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().UniqueItems.ValueNode },
		clear: func(schema *oas3.Schema) { schema.UniqueItems = nil }},
	{name: "unevaluatedItems", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().UnevaluatedItems.ValueNode },
		clear: func(schema *oas3.Schema) { schema.UnevaluatedItems = nil }},
	{name: "properties", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Properties.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Properties = nil }},
	{name: "patternProperties", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().PatternProperties.ValueNode },
		clear: func(schema *oas3.Schema) { schema.PatternProperties = nil }},
	{name: "additionalProperties", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().AdditionalProperties.ValueNode },
		clear: func(schema *oas3.Schema) { schema.AdditionalProperties = nil }},
	{name: "propertyNames", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().PropertyNames.ValueNode },
		clear: func(schema *oas3.Schema) { schema.PropertyNames = nil }},
	{name: "unevaluatedProperties", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().UnevaluatedProperties.ValueNode },
		clear: func(schema *oas3.Schema) { schema.UnevaluatedProperties = nil }},
	{name: "required", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Required.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Required = nil }},
	{name: "minProperties", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().MinProperties.ValueNode },
		clear: func(schema *oas3.Schema) { schema.MinProperties = nil }},
	{name: "maxProperties", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().MaxProperties.ValueNode },
		clear: func(schema *oas3.Schema) { schema.MaxProperties = nil }},
	{name: "discriminator", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Discriminator.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Discriminator = nil }},
	{name: "oneOf", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().OneOf.ValueNode },
		clear: func(schema *oas3.Schema) { schema.OneOf = nil }},
	{name: "anyOf", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().AnyOf.ValueNode },
		clear: func(schema *oas3.Schema) { schema.AnyOf = nil }},
	{name: "not", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Not.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Not = nil }},
	{name: "if", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().If.ValueNode },
		clear: func(schema *oas3.Schema) { schema.If = nil }},
	{name: "then", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Then.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Then = nil }},
	{name: "else", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Else.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Else = nil }},
	{name: "dependentSchemas", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().DependentSchemas.ValueNode },
		clear: func(schema *oas3.Schema) { schema.DependentSchemas = nil }},
	{name: "title", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Title.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Title = nil }},
	{name: "description", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Description.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Description = nil }},
	{name: "default", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Default.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Default = nil }},
	{name: "example", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Example.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Example = nil }},
	{name: "examples", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Examples.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Examples = nil }},
	{name: "deprecated", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Deprecated.ValueNode },
		clear: func(schema *oas3.Schema) { schema.Deprecated = nil }},
	{name: "readOnly", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().ReadOnly.ValueNode },
		clear: func(schema *oas3.Schema) { schema.ReadOnly = nil }},
	{name: "writeOnly", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().WriteOnly.ValueNode },
		clear: func(schema *oas3.Schema) { schema.WriteOnly = nil }},
	{name: "xml", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().XML.ValueNode },
		clear: func(schema *oas3.Schema) { schema.XML = nil }},
	{name: "externalDocs", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().ExternalDocs.ValueNode },
		clear: func(schema *oas3.Schema) { schema.ExternalDocs = nil }},
	{name: "minimum", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Minimum.ValueNode },
		set: func(schema *Schema, node *yaml.Node) { schema.Number.Minimum = node }},
	{name: "maximum", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().Maximum.ValueNode },
		set: func(schema *Schema, node *yaml.Node) { schema.Number.Maximum = node }},
	{name: "multipleOf", node: func(schema *oas3.Schema) *yaml.Node { return schema.GetCore().MultipleOf.ValueNode },
		set: func(schema *Schema, node *yaml.Node) { schema.Number.MultipleOf = node }},
	{name: "additionalItems", set: func(schema *Schema, node *yaml.Node) { schema.Array.AdditionalItems = node }},
	{name: "dependentRequired", set: func(schema *Schema, node *yaml.Node) { schema.Object.DependentRequired = node }},
	{name: "dependencies", set: func(schema *Schema, node *yaml.Node) { schema.Logic.Dependencies = node }},
	{name: "$comment", set: func(schema *Schema, node *yaml.Node) { schema.Annotations.Comment = node }},
}

// keywordRow returns the row of fillKeywords naming name, and false for a key
// fill does not read.
func keywordRow(name string) (fillKeyword, bool) {
	for _, fillKeyword := range fillKeywords {
		if fillKeyword.name == name {
			return fillKeyword, true
		}
	}
	return fillKeyword{}, false
}

// dropOutranked takes out of the keys of schema, a Truncated schema whose model
// is oasSchema, each key of a keyword fill reads whose value the parser read
// from another node: a source past yamltree.MergeDepthLimit writes the keyword
// too and comes first, so the key lists the value passed over. A keyword the
// parser holds no node for is kept only where schema writes it itself, as no
// merge outranks that (docs/parser-library.md#merge-keys); one left out leaves
// schema.Unknown too, so that no census reads it.
func dropOutranked(schema *Schema, oasSchema *oas3.Schema) {
	own := yamltree.WrittenChildren(schema.Node)
	kept := make([]Key, 0, len(schema.Keys))
	for _, key := range schema.Keys {
		if !outranked(key, own, oasSchema) {
			kept = append(kept, key)
			continue
		}
		schema.Unknown = slices.DeleteFunc(slices.Clone(schema.Unknown), func(name string) bool { return name == key.Name })
	}
	if len(kept) == len(schema.Keys) {
		return
	}
	schema.Keys = kept
	index(schema)
}

// outranked reports whether the value the parser read for key's keyword is not
// key's: key is no pair the schema writes itself, own, and the parser read the
// keyword from another node, or holds no node to tell. A key fill does not read
// is never outranked.
func outranked(key Key, own map[string]*yaml.Node, schema *oas3.Schema) bool {
	fillKeyword, reads := keywordRow(key.Name)
	if !reads || yamltree.Deref(own[key.Name]) == key.Node {
		return false
	}
	return fillKeyword.node == nil || yamltree.Deref(fillKeyword.node(schema)) != key.Node
}

// listedOnly returns a copy of oasSchema holding no keyword schema's keys do
// not list: schema is Truncated, so the model expands merges its keys stop
// short of, and a schema is read from its keys or not at all, never half from
// each (docs/parser-library.md#merge-keys). dropOutranked has left each keyword
// the keys list only where the parser read it from that key. The model's
// extensions and the keys it holds no field for stay, which the census of
// unknown keys reports.
func listedOnly(oasSchema *oas3.Schema, schema *Schema) *oas3.Schema {
	kept := *oasSchema
	for _, fillKeyword := range fillKeywords {
		if i, _ := schema.find(fillKeyword.name); i < 0 && fillKeyword.clear != nil {
			fillKeyword.clear(&kept)
		}
	}
	return &kept
}

// kindsOf returns what schema's type and nullable say, nil where it holds
// neither.
func kindsOf(schema *oas3.Schema) *Kinds {
	if schema.Type == nil && schema.Nullable == nil {
		return nil
	}
	kinds := &Kinds{Nullable: schema.Nullable}
	for _, typeName := range schema.GetType() {
		kinds.Types = append(kinds.Types, JSONSchemaTypeName(typeName))
	}
	return kinds
}

// numberOf returns the forms of schema's exclusive bounds, nil where it holds
// neither: the bounds themselves are the nodes their keys hold (fillNode).
func numberOf(schema *oas3.Schema) *Number {
	if schema.ExclusiveMinimum == nil && schema.ExclusiveMaximum == nil {
		return nil
	}
	return &Number{ExclusiveMinimumForm: exclusiveOf(schema.ExclusiveMinimum),
		ExclusiveMaximumForm: exclusiveOf(schema.ExclusiveMaximum)}
}

// exclusiveOf returns the arm the model read exclusiveMinimum, either
// exclusive bound, as.
func exclusiveOf(exclusiveMinimum oas3.ExclusiveMinimum) Exclusive {
	switch {
	case exclusiveMinimum == nil:
		return NoExclusive
	case !exclusiveMinimum.IsLeft():
		return ExclusiveBound
	case exclusiveMinimum.GetLeft() != nil && *exclusiveMinimum.GetLeft():
		return ExclusiveTrue
	default:
		return ExclusiveFalse
	}
}

// valuesOf returns what schema's enum and const say, nil where it holds
// neither.
func valuesOf(schema *oas3.Schema) *Values {
	if schema.Enum == nil && schema.Const == nil {
		return nil
	}
	return &Values{Enum: schema.Enum, Const: schema.Const}
}

// formatOf returns the format schema names, nil where it names none.
func formatOf(schema *oas3.Schema) *Format {
	if schema.Format == nil {
		return nil
	}
	return &Format{Name: *schema.Format}
}

// textOf returns what schema's keywords asserting about a string say, nil where
// it holds none of them.
func textOf(schema *oas3.Schema) *String {
	if schema.MinLength == nil && schema.MaxLength == nil && schema.Pattern == nil && schema.ContentEncoding == nil &&
		schema.ContentMediaType == nil && schema.ContentSchema == nil {
		return nil
	}
	return &String{MinLength: schema.MinLength, MaxLength: schema.MaxLength, Pattern: schema.GetPattern(),
		ContentEncoding: schema.GetContentEncoding(), ContentMediaType: schema.GetContentMediaType(),
		ContentSchema: Subschema{m: schema.ContentSchema}}
}

// arrayOf returns what schema's keywords asserting about an array say, nil
// where it holds none of them.
func arrayOf(schema *oas3.Schema) *Array {
	if schema.Items == nil && schema.PrefixItems == nil && schema.Contains == nil && schema.MinContains == nil &&
		schema.MaxContains == nil && schema.MinItems == nil && schema.MaxItems == nil && schema.UniqueItems == nil &&
		schema.UnevaluatedItems == nil {
		return nil
	}
	return &Array{Items: Subschema{m: schema.Items}, PrefixItems: listed(schema.PrefixItems), Contains: Subschema{m: schema.Contains},
		MinContains: schema.MinContains, MaxContains: schema.MaxContains, MinItems: schema.MinItems, MaxItems: schema.MaxItems,
		UniqueItems: schema.UniqueItems, UnevaluatedItems: Subschema{m: schema.UnevaluatedItems}}
}

// objectOf returns what schema's keywords asserting about an object say,
// schema being read at schemaPointer, nil where it holds none of them.
func objectOf(schema *oas3.Schema, schemaPointer reftable.DocumentPointer) *Object {
	if schema.Properties == nil && schema.PatternProperties == nil && schema.AdditionalProperties == nil &&
		schema.PropertyNames == nil && schema.UnevaluatedProperties == nil && schema.Required == nil &&
		schema.MinProperties == nil && schema.MaxProperties == nil && schema.Discriminator == nil {
		return nil
	}
	return &Object{Properties: named(schema.GetProperties().Len(), schema.GetProperties().All()),
		PatternProperties:    named(schema.GetPatternProperties().Len(), schema.GetPatternProperties().All()),
		AdditionalProperties: Subschema{m: schema.AdditionalProperties}, PropertyNames: Subschema{m: schema.PropertyNames},
		UnevaluatedProperties: Subschema{m: schema.UnevaluatedProperties}, Required: schema.Required,
		MinProperties: schema.MinProperties, MaxProperties: schema.MaxProperties, Discriminator: discriminatorOf(schema.Discriminator, schemaPointer)}
}

// discriminatorOf returns what discriminator says, read where the walk reads
// it: under the schema read at schemaPointer, a position the bindings know
// only where schemaPointer is not the zero one.
func discriminatorOf(discriminator *oas3.Discriminator, schemaPointer reftable.DocumentPointer) *Discriminator {
	if discriminator == nil {
		return nil
	}
	out := &Discriminator{PropertyName: discriminator.GetPropertyName(), DefaultMapping: discriminator.GetDefaultMapping(),
		Node: yamltree.Deref(discriminator.GetRootNode()), Unknown: discriminator.GetCore().GetUnknownProperties(),
		Extensions: listedExtensions(discriminator.GetExtensions().Len(), discriminator.GetExtensions().All())}
	if schemaPointer != (reftable.DocumentPointer{}) {
		out.At = reftable.DocumentPointer{Doc: schemaPointer.Doc, Pointer: schemaPointer.Pointer + "/discriminator"}
	}
	if count := discriminator.GetMapping().Len(); count > 0 {
		out.Mapping = make([]MappingEntry, 0, count)
		for value, target := range discriminator.GetMapping().All() {
			out.Mapping = append(out.Mapping, MappingEntry{Value: value, Target: target})
		}
	}
	return out
}

// choiceOf returns what schema's oneOf and anyOf say, nil where it holds
// neither.
func choiceOf(schema *oas3.Schema) *Choice {
	if schema.OneOf == nil && schema.AnyOf == nil {
		return nil
	}
	return &Choice{OneOf: listed(schema.OneOf), AnyOf: listed(schema.AnyOf)}
}

// logicOf returns what schema's in-place applicators say, nil where it holds
// none of them.
func logicOf(schema *oas3.Schema) *Logic {
	if schema.Not == nil && schema.If == nil && schema.Then == nil && schema.Else == nil && schema.DependentSchemas == nil {
		return nil
	}
	return &Logic{Not: Subschema{m: schema.Not}, If: Subschema{m: schema.If}, Then: Subschema{m: schema.Then}, Else: Subschema{m: schema.Else},
		DependentSchemas: named(schema.GetDependentSchemas().Len(), schema.GetDependentSchemas().All())}
}

// notesOf returns what schema says of itself, nil where it holds none of it.
func notesOf(schema *oas3.Schema) *Annotations {
	if schema.Title == nil && schema.Description == nil && schema.Default == nil && schema.Example == nil && schema.Examples == nil &&
		schema.Deprecated == nil && schema.ReadOnly == nil && schema.WriteOnly == nil && schema.XML == nil && schema.ExternalDocs == nil {
		return nil
	}
	return &Annotations{Title: schema.GetTitle(), Description: schema.GetDescription(), Default: schema.Default, Example: schema.Example,
		Examples: schema.Examples, Deprecated: schema.Deprecated, ReadOnly: schema.ReadOnly, WriteOnly: schema.WriteOnly,
		XML: xmlOf(schema.XML), ExternalDocs: externalDocsOf(schema.ExternalDocs)}
}

// xmlOf returns what xml says.
func xmlOf(xml *oas3.XML) *XML {
	if xml == nil {
		return nil
	}
	return &XML{Name: xml.Name, Namespace: xml.Namespace, Prefix: xml.Prefix, Attribute: xml.Attribute, Wrapped: xml.Wrapped,
		Node: yamltree.Deref(xml.GetRootNode()), Unknown: xml.GetCore().GetUnknownProperties(),
		Extensions: listedExtensions(xml.GetExtensions().Len(), xml.GetExtensions().All())}
}

// externalDocsOf returns what externalDocumentation says.
func externalDocsOf(externalDocumentation *oas3.ExternalDocumentation) *ExternalDocs {
	if externalDocumentation == nil {
		return nil
	}
	return &ExternalDocs{Description: externalDocumentation.GetDescription(), URL: externalDocumentation.GetURL(), Node: yamltree.Deref(externalDocumentation.GetRootNode()),
		Unknown:    externalDocumentation.GetCore().GetUnknownProperties(),
		Extensions: listedExtensions(externalDocumentation.GetExtensions().Len(), externalDocumentation.GetExtensions().All())}
}

// listed returns the schemas of a list keyword, each at its index.
func listed(list []*model) []Subschema {
	if len(list) == 0 {
		return nil
	}
	out := make([]Subschema, len(list))
	for i, js := range list {
		out[i] = Subschema{Index: i, m: js}
	}
	return out
}

// listedExtensions returns the extensions all yields, count of them, in its
// order, nil for none. They are the model's past yamltree.MergeDepthLimit too,
// which listedOnly leaves, so the list names a key merged in there, which Keys
// lack.
func listedExtensions(count int, all iter.Seq2[string, *yaml.Node]) []Extension {
	if count == 0 {
		return nil
	}
	out := make([]Extension, 0, count)
	for name, node := range all {
		out = append(out, Extension{Name: name, Node: node})
	}
	return out
}

// named returns the schemas of a mapping keyword all yields, count of them,
// each under its name, in source order.
func named(count int, all iter.Seq2[string, *model]) []Subschema {
	if count == 0 {
		return nil
	}
	out := make([]Subschema, 0, count)
	for name, js := range all {
		out = append(out, Subschema{Name: name, m: js})
	}
	return out
}
