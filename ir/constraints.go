// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// Constraints restricts the admissible values of a scalar, model, list, tuple,
// map or union (docs/ir/constraints.md#constraints). Numeric bounds are
// arbitrary-precision decimal strings, never float64.
//
// A Constraints is position-scoped: it holds only what its position declared,
// and nothing is copied across a TypeRef. Bounds conjoin, so the effective
// restriction is this struct and the Constraints of every node its TypeRef
// reaches; an absent Constraints means no bound was declared, never that the
// value is unbounded (docs/ir/annotations.md#what-a-reference-carries-down).
// Documentation, deprecation, redaction, visibility and Default are the
// opposite: a compiler merges them from a $ref's target onto the referencing
// carrier, with use-site precedence.
type Constraints struct {
	// Min is the inclusive lower numeric bound (JSON Schema minimum): an
	// admissible value is >= it. nil = this position declared none.
	Min *BigVal `json:"min,omitzero"`
	// Max is the inclusive upper numeric bound (JSON Schema maximum): an
	// admissible value is <= it. nil = this position declared none.
	Max *BigVal `json:"max,omitzero"`
	// ExclusiveMin is the exclusive lower numeric bound (JSON Schema
	// exclusiveMinimum): an admissible value is > it. nil = this position
	// declared none.
	//
	// It is a bound of its own rather than a flag on Min, because the two
	// keywords are independent and conjunctive: a schema may declare both, both
	// then apply, and the effective floor is whichever admits fewer values. One
	// slot per side would have to keep that one and lower the other some other
	// way, which is a change to the weaker keyword that a consumer diffing two
	// revisions of a spec could not see at all (GitHub #425).
	ExclusiveMin *BigVal `json:"exclusiveMin,omitzero"`
	// ExclusiveMax is the exclusive upper numeric bound (JSON Schema
	// exclusiveMaximum): an admissible value is < it. nil = this position
	// declared none. It is independent of Max exactly as ExclusiveMin is of Min.
	ExclusiveMax *BigVal `json:"exclusiveMax,omitzero"`
	// MultipleOf constrains the value to a multiple of this number.
	MultipleOf *BigVal `json:"multipleOf,omitzero"`
	// Precision bounds the total decimal digits (Avro decimal, XSD totalDigits,
	// OData Edm.Decimal).
	Precision *int64 `json:"precision,omitzero"`
	// Scale bounds the fractional decimal digits (XSD fractionDigits).
	Scale *int64 `json:"scale,omitzero"`
	// MinLength is the minimum string/bytes length.
	MinLength *int64 `json:"minLength,omitzero"`
	// MaxLength is the maximum string/bytes length.
	MaxLength *int64 `json:"maxLength,omitzero"`
	// Pattern is an ECMA-262 regex as written; emitters translate or drop it with
	// a diagnostic.
	Pattern string `json:"pattern,omitempty"`
	// PatternMessage is a human-readable validation message (TypeSpec @pattern's
	// second argument).
	PatternMessage string `json:"patternMessage,omitempty"`
	// MinItems is the minimum collection length.
	MinItems *int64 `json:"minItems,omitzero"`
	// MaxItems is the maximum collection length.
	MaxItems *int64 `json:"maxItems,omitzero"`
	// UniqueItems requires distinct collection elements.
	UniqueItems bool `json:"uniqueItems"`
	// MinProperties is the minimum number of a model's properties or a map's
	// entries.
	MinProperties *int64 `json:"minProperties,omitzero"`
	// MaxProperties is the maximum number of a model's properties or a map's
	// entries.
	MaxProperties *int64 `json:"maxProperties,omitzero"`
}

// Encoding is the logical-type / encoding-name / wire-type triple that reifies
// TypeSpec @encode and absorbs OpenAPI format and Protobuf wire variants, plus
// the media type and decoded shape of an encoded payload
// (docs/ir/constraints.md#encodings). Property encoding overrides scalar
// encoding.
type Encoding struct {
	// Name is the encoding scheme ("rfc3339", "base64", "zigzag", "packed",
	// "delimited", "string" for a number written as its text, format strings,
	// ...).
	Name string `json:"name,omitempty"`
	// WireType is the on-wire primitive the encoding turns the logical value into
	// (utcDateTime encoded as int32; bytes, or a number, as a string). Over a
	// string it marks text the encoding is applied to, where nil is text already
	// encoded (docs/ir/constraints.md#encodings).
	WireType *TypeRef `json:"wireType,omitzero"`
	// MediaType is the content media type of the value itself (Smithy @mediaType,
	// JSON Schema contentMediaType); "" = none.
	MediaType string `json:"mediaType,omitempty"`
	// Schema is the shape the encoded value has once decoded — what a base64 blob
	// or an application/json-typed string holds (JSON Schema contentSchema); nil =
	// unstated. It is a reference into the type registry like any other schema,
	// never the encoded value's own type.
	Schema *TypeRef `json:"schema,omitzero"`
}

// Encodes reports whether encoding names the scheme a value is written in
// (Name), which makes a value under it, and a chain holding it, encoded
// (docs/ir/constraints.md#encodings). One stating only a MediaType or a Schema
// says what the value holds, not how it is written, so it encodes nothing, and
// neither does a nil encoding.
func (encoding *Encoding) Encodes() bool {
	return encoding != nil && encoding.Name != ""
}

// XMLHints describes an XML wire shape that diverges from the JSON-implied one
// (docs/ir/constraints.md#xml-hints). Hints attach at TypeCommon (root shape)
// and Property, whose hints override the type's field by field: a field the
// property leaves unset takes the type's. NodeType and Attribute spell one
// fact, the node's kind, and override as one.
type XMLHints struct {
	// Name is the element/attribute name override.
	Name string `json:"name,omitempty"`
	// Namespace is the namespace URI.
	Namespace string `json:"namespace,omitempty"`
	// Prefix is the namespace prefix.
	Prefix string `json:"prefix,omitempty"`
	// NodeType is "", "element", "attribute", "text", "cdata", or "none" (OpenAPI
	// 3.2 nodeType; "text" covers Smithy httpPayload text). Set, it decides the
	// node's kind over Attribute.
	NodeType string `json:"nodeType,omitempty"`
	// Attribute reports that the node is an attribute rather than an element, as
	// a flag such as OpenAPI's attribute or Smithy's xmlAttribute says; nil =
	// unstated, so a property's false can override a type's true.
	Attribute *bool `json:"attribute,omitzero"`
	// Wrapped reports that list items are wrapped in a container element; nil =
	// unstated, so a property's false can override a type's true.
	Wrapped *bool `json:"wrapped,omitzero"`
}
