// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "strings"

// IDs are opaque to consumers but constructed deterministically by compilers
// from the source pointer of the defining occurrence (docs/ir/identity.md).
// They are never derived from display names and never rewritten by renames.

// TypeID identifies a TypeDef in Document.Types,
// e.g. "type/openapi/components/schemas/User".
type TypeID string

// OperationID identifies an Operation, same construction as TypeID.
type OperationID string

// ServiceID identifies a Service.
type ServiceID string

// GroupID identifies an OperationGroup. It is unique across the whole document,
// nested groups and every service included, because a consumer keys a group by
// it alone.
type GroupID string

// ChannelID identifies a Channel in Document.Channels.
type ChannelID string

// MessageID identifies a Message in Document.Messages.
type MessageID string

// AuthID identifies an AuthScheme in Document.Auth.
type AuthID string

// ServerID identifies a Server in Document.Servers. A service, a channel and an
// operation each name the servers that serve it by one, in preference order.
type ServerID string

// PropertyID identifies a Property within the document.
type PropertyID string

// ParameterID identifies a Parameter. It is unique across the whole document:
// an operation's parameters are scoped by the operation they belong to, so two
// operations that declare the same name never share one.
type ParameterID string

// EnumMemberID identifies an EnumMember. It is unique across the whole
// document: it sits in the namespace and beneath the path of its Enum's TypeID,
// keyed there by the value the member holds.
type EnumMemberID string

// The kind prefix that opens every synthetic ID. An ID is
// <kind>/<space>[/<path>]: the kind says what sort of entity it names, the space
// says whose coordinates the path is in, and the path is the compiler's own
// derivation from the defining occurrence.
//
// The vocabulary lives here because every consumer of a Document reads it, so a
// compiler with its own spelling breaks all of them. compilers/compilerkit owns the
// grammar that assembles an ID from these; irverify holds every compiler to the
// shape fixed here (GitHub #141).
const (
	IDKindType       = "type"
	IDKindOperation  = "operation"
	IDKindProperty   = "property"
	IDKindAuth       = "auth"
	IDKindService    = "service"
	IDKindGroup      = "operation-group"
	IDKindParameter  = "parameter"
	IDKindEnumMember = "enum-member"
	IDKindServer     = "server"
	IDKindChannel    = "channel"
	IDKindMessage    = "message"
)

// IDKinds returns every kind prefix a synthetic ID may open with, in a fixed
// order. Document.IDSpaces is keyed by them.
func IDKinds() []string {
	return []string{IDKindType, IDKindOperation, IDKindProperty, IDKindAuth, IDKindService, IDKindGroup, IDKindParameter,
		IDKindEnumMember, IDKindServer, IDKindChannel, IDKindMessage}
}

// IDSeparator separates an ID's kind, space and path segments.
const IDSeparator = "/"

// IDSpacePrimitive is the space the primitive leaves are addressed in.
//
// It is the one space that is not some format's own: every compiler must reach
// the same node for the same PrimitiveKind, or two documents lowered from
// different formats disagree about the identity of the same type. A space
// shared by accident rather than on purpose is what naming it here makes
// visible.
const IDSpacePrimitive = "primitive"

// IDSpaceUnresolved is the space the schemes of kind AuthKindUnresolved are
// addressed in.
//
// It is every format's, like IDSpacePrimitive, and reserved like it, so no
// pointer a reference can spell reaches such a scheme, and irverify can hold
// the kind and the space together whichever format minted it
// (docs/ir/identity.md).
const IDSpaceUnresolved = "unresolved"

// PrimitiveTypeID returns the shared TypeID of the primitive of kind
// primitiveKind.
//
// It is the one ID this package derives from no other, as an enum member's
// extends its enum's ([EnumMemberIDFor]). Every other path is the compiler's own
// — a JSON Pointer, a GraphQL path and a protobuf full name differ, and nothing
// here can compute one — so compilers/compilerkit owns those. A primitive has no
// source position: its identity is its kind, so its derivation is here (#73).
//
// That placement is what lets irverify hold every Document to this ID rather
// than only the ones this repository's compilers produce.
func PrimitiveTypeID(primitiveKind PrimitiveKind) TypeID {
	return TypeID(IDKindType + IDSeparator + IDSpacePrimitive + IDSeparator + string(primitiveKind))
}

// WellFormedID reports whether id has the shape kind requires: the kind prefix,
// a non-empty space, and an optional path, with no empty segment before the
// path. A space alone names one node and is an ID in its own right, so the path
// is optional.
//
// Shape alone cannot catch every malformed ID. One that lost the separator
// between its space and its path ("type/anonaddr") reads as a space named
// "anonaddr" and is indistinguishable from a legitimate one here; irverify
// catches it from the provenance pointer the path was derived from, or from an
// undeclared space.
func WellFormedID(kind, id string) bool {
	rest, ok := strings.CutPrefix(id, kind+IDSeparator)
	if !ok || rest == "" {
		return false
	}
	space, path, hasPath := strings.Cut(rest, IDSeparator)
	if space == "" {
		return false
	}
	return !hasPath || path != ""
}

// IDSpace returns the space segment of a well-formed id — the segment between
// the kind and the path — and whether id is well-formed at all. An ID that is
// not yields no space rather than a guess at one.
func IDSpace(kind, id string) (string, bool) {
	rest, ok := idRest(kind, id)
	if !ok {
		return "", false
	}
	space, _, _ := strings.Cut(rest, IDSeparator)
	return space, true
}

// IDPath returns the path segment of a well-formed id — everything after the
// kind and the space — and whether id carries one at all.
func IDPath(kind, id string) (string, bool) {
	rest, ok := idRest(kind, id)
	if !ok {
		return "", false
	}
	_, path, hasPath := strings.Cut(rest, IDSeparator)
	return path, hasPath
}

// idRest returns everything after a well-formed id's kind prefix.
func idRest(kind, id string) (string, bool) {
	if !WellFormedID(kind, id) {
		return "", false
	}
	return strings.TrimPrefix(id, kind+IDSeparator), true
}
