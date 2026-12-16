// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// PresenceKind is the wire-presence discipline of a property where the format
// distinguishes more than required/optional (protobuf) (docs/ir/properties.md).
type PresenceKind string

// Presence disciplines.
const (
	// PresenceDefault is the format default (Required/Nullable say everything in
	// the JSON world).
	PresenceDefault PresenceKind = ""
	// PresenceImplicit means absence equals the default value; unset is
	// unobservable and zero values are not serialized (proto3 no-label, editions
	// IMPLICIT).
	PresenceImplicit PresenceKind = "implicit"
	// PresenceExplicit means unset is distinguishable from default-valued
	// (hazzers/pointers; proto2 optional, proto3 optional, editions EXPLICIT).
	PresenceExplicit PresenceKind = "explicit"
	// PresenceRequired means the property must be present on the wire (proto2
	// required, editions LEGACY_REQUIRED).
	PresenceRequired PresenceKind = "required"
)

// Valid reports whether k is one of the disciplines declared above, the empty
// default included. PresenceKind is a bare string enum, so nothing rejects an
// invented value on the wire; irverify calls this so that one is reported.
func (k PresenceKind) Valid() bool {
	switch k {
	case PresenceDefault, PresenceImplicit, PresenceExplicit, PresenceRequired:
		return true
	default:
		return false
	}
}

// Lifecycle names a visibility lifecycle class. It is an OPEN set; canonical
// values are "create", "read", "update", "delete", and "query". TypeSpec custom
// visibility classes lower as "<class>:<member>" strings so nothing is dropped
// (docs/ir/properties.md#visibility).
type Lifecycle = string

// Canonical lifecycle values.
const (
	// LifecycleCreate is the create lifecycle.
	LifecycleCreate Lifecycle = "create"
	// LifecycleRead is the read lifecycle.
	LifecycleRead Lifecycle = "read"
	// LifecycleUpdate is the update lifecycle.
	LifecycleUpdate Lifecycle = "update"
	// LifecycleDelete is the delete lifecycle.
	LifecycleDelete Lifecycle = "delete"
	// LifecycleQuery is the query lifecycle.
	LifecycleQuery Lifecycle = "query"
)

// Visibility is the set of lifecycles in which a property is visible
// (docs/ir/properties.md#visibility). The zero value is visible in all
// lifecycles.
type Visibility struct {
	// Only lists the lifecycles the property is visible in; empty = visible in
	// all (unless InvisibleInEveryLifecycle). It is a set: no entry is blank or
	// repeated.
	Only []Lifecycle `json:"only,omitempty"`
	// InvisibleInEveryLifecycle marks a property visible in NO lifecycle,
	// excluded from every projection (TypeSpec @invisible); distinct from the
	// zero value.
	InvisibleInEveryLifecycle bool `json:"invisibleInEveryLifecycle"`
}

// Property is one member of a Model (docs/ir/properties.md). Required (wire
// presence) is orthogonal to Type.Nullable (this usage admits null).
type Property struct {
	// ID is the property's stable synthetic identity.
	ID PropertyID `json:"id"`
	// Name is the property's naming.
	Name Naming `json:"name"`
	// WireName is the serialized name; defaults to Name.Source. A Header under
	// a Prefix has none, as it names no field of its own.
	WireName string `json:"wireName,omitempty"`
	// WireNameByFormat carries per-media-type overrides (TypeSpec @encodedName
	// json/xml).
	WireNameByFormat map[string]string `json:"wireNameByFormat,omitempty"`
	// WireID is the protobuf field number / thrift id / tuple element index
	// (1-based when Model.Positional); nil = none (pointer because 0 is a legal
	// ordinal).
	WireID *int `json:"wireID,omitzero"`
	// ExtensionOf is "" for the model's own field, else the fully-qualified
	// declaring scope of a third-party extension field (protobuf extend).
	ExtensionOf string `json:"extensionOf,omitempty"`
	// Type is the property's type.
	Type TypeRef `json:"type"`
	// Required reports wire presence; orthogonal to Type.Nullable.
	Required bool `json:"required"`
	// Presence is the wire-presence discipline where the format distinguishes more
	// than required/optional (protobuf).
	Presence PresenceKind `json:"presence,omitempty"`
	// ClientOptional marks a wire-required property that clients MUST treat as
	// optional (Smithy @clientOptional).
	ClientOptional bool `json:"clientOptional"`
	// DefaultAdded marks a default added post-publication; generators may ignore
	// it for backward compatibility (Smithy @addedDefault).
	DefaultAdded bool `json:"defaultAdded"`
	// Visibility is the lifecycle set; zero value = visible in all.
	Visibility Visibility `json:"visibility"`
	// Default is the property's default value.
	Default *Value `json:"default,omitzero"`
	// Constraints restricts the property's admissible values, and holds only
	// what the property's own position declared. A bound on a $ref'd schema
	// stays on the node Type points at and is never copied here, unlike Docs,
	// Deprecation, Secret and Default, which merge from that target with use-site
	// precedence: bounds conjoin rather than override, so nil means this
	// position declared none, not that the value is unbounded
	// (docs/ir/annotations.md#what-a-reference-carries-down).
	Constraints *Constraints `json:"constraints,omitzero"`
	// Encoding overrides the property's wire encoding.
	Encoding *Encoding `json:"encoding,omitzero"`
	// Args are field arguments for parameterized fields: GraphQL field arguments
	// on any property at any depth; empty elsewhere.
	Args []Parameter `json:"args,omitempty"`
	// Flatten hoists the property's fields into the parent on the wire (Smithy/TCGC
	// flatten; also set on the synthetic property wrapping a hoisted protobuf
	// oneof).
	Flatten bool `json:"flatten"`
	// EventHeader marks an event-stream member that travels in the frame header,
	// not the payload (Smithy @eventHeader).
	EventHeader bool `json:"eventHeader"`
	// EventPayload marks the raw frame payload member (Smithy @eventPayload);
	// mutually exclusive with EventHeader, at most one per model.
	EventPayload bool `json:"eventPayload"`
	// Secret requests that this use's value be redacted in logs and docs
	// (TypeSpec @secret, OpenAPI format:password). A value whose type is
	// TypeCommon.Sensitive is redacted whether or not it is set.
	Secret bool `json:"secret"`
	// XML is the XML wire shape when it diverges from the JSON-implied shape.
	XML *XMLHints `json:"xml,omitzero"`
	// Examples are property-level example values.
	Examples []Example `json:"examples,omitempty"`
	// Docs is the property's documentation.
	Docs Docs `json:"docs"`
	// Deprecation marks the property as deprecated.
	Deprecation *Deprecation `json:"deprecation,omitzero"`
	// Availability records the property's versioning timeline.
	Availability *Availability `json:"availability,omitzero"`
	// Unmodeled holds source constructs the IR does not model, kept verbatim.
	Unmodeled Unmodeled `json:"unmodeled,omitempty"`
	// Provenance records where the property came from.
	Provenance Provenance `json:"provenance"`
}

// EffectiveWireName returns the name p travels under on the wire: its
// WireName, or its source name where it sets none (docs/ir/properties.md). It
// is what tells one member of a model from another, across composition too
// (docs/ir/models.md#the-flattening). A Header under a Prefix travels under no
// one name, so for one it names none of its fields
// (docs/ir/responses.md#prefix-headers).
func (p *Property) EffectiveWireName() string {
	if p.WireName != "" {
		return p.WireName
	}
	return p.Name.Source
}

// Header is one entry of a Response's, an ErrorCase's or a PartEncoding's
// Headers: a Property, which names and types the value, and how it is written
// into its field, or its fields under a prefix, which a property elsewhere has
// no use for. A response header has no binding to hold that, as a parameter's
// HTTPParamBinding does (docs/ir/responses.md).
type Header struct {
	Property
	// Style is how the value is written into the field, in
	// [HTTPParamBinding.Style]'s vocabulary, as declared; "" = none, so simple.
	// Where [Property.Encoding] names a media type, it writes nothing: the media
	// type writes the value, though a producer keeps a style declared there
	// (docs/ir/values.md#values-held-to-their-type).
	Style string `json:"style,omitempty"`
	// Explode is the header's explode, as declared, which
	// HTTPParamBinding.Explode is a parameter's; nil = the style's default.
	// Where [Property.Encoding] names a media type, it writes nothing, as Style
	// writes none.
	Explode *bool `json:"explode,omitzero"`
	// Prefix, when set, makes the header a map of every field whose name starts
	// with it, compared without case, each keyed by the rest of its name, and ""
	// takes every field (Smithy @httpPrefixHeaders). nil = the one field its
	// wire name names (docs/ir/responses.md#prefix-headers).
	Prefix *string `json:"prefix,omitzero"`
}
