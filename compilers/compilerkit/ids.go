// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package compilerkit

import (
	"strings"

	"github.com/dexpace/morphic/ir"
)

// A Space is the namespace an ID's path is addressed in: the format's own name
// for a node some source coordinate denotes ("openapi"), or a space of its own
// for a node a lowering mints ("composed").
//
// It is a named type rather than a string so a call cannot transpose the space
// and the path — two same-typed string parameters being exactly the argument
// order this package cannot check for a caller. A compiler writes one only as a
// literal, which internal/lintrules enforces: a namespace assembled from data
// can carry the path in with it and lose the separator (GitHub #141).
type Space string

// Qualified returns s for the nodes another document of the compile declares,
// named by document: s, an '@', then document as one segment, its '~' and '/'
// escaped as RFC 6901 escapes a pointer token. The escaped document holds no
// separator, so a path glued on keeps its own, and no two documents qualify s
// alike. A source's own nodes take s itself, which no qualified space equals.
func (s Space) Qualified(document string) Space {
	// '~' first, so the '~' an escaped '/' opens with is not escaped again.
	escaped := strings.ReplaceAll(strings.ReplaceAll(document, "~", "~0"), ir.IDSeparator, "~1")
	return s + qualifier + Space(escaped)
}

// qualifier separates a space from the document it is qualified by.
const qualifier = "@"

// UnresolvedSpace is the space a scheme of kind ir.AuthKindUnresolved is minted
// in, whichever format minted it. It is ir's spelling rather than a copy:
// irverify reserves the space, for documents no compiler here wrote as well.
const UnresolvedSpace Space = ir.IDSpaceUnresolved

// The primitive leaves take no Space of their own here. Their ID is
// ir.PrimitiveTypeID, derived in ir beside the PrimitiveKind that is the whole
// of a primitive's identity — the one path no compiler owns, and so the one an
// ir consumer can check for itself (GitHub #73).

// The kind prefix that opens an ID. A consumer switching on a prefix — a
// diagnostic renderer, an IR diff, the structural verifier — reads every
// compiler's IDs, so a compiler with its own vocabulary breaks it (GitHub #162).
//
// They are the ir constants rather than copies: irverify holds every compiler's
// IDs to this shape, and a second spelling here would let the builder and the
// checker drift apart, which is the divergence GitHub #163 fixed for the
// neighbouring naming grammar.
const (
	typeKind       = ir.IDKindType
	operationKind  = ir.IDKindOperation
	propertyKind   = ir.IDKindProperty
	authKind       = ir.IDKindAuth
	serviceKind    = ir.IDKindService
	groupKind      = ir.IDKindGroup
	parameterKind  = ir.IDKindParameter
	enumMemberKind = ir.IDKindEnumMember
	serverKind     = ir.IDKindServer
)

// TypeID returns the ID of the type at path within space.
//
// The path is the compiler's own derivation and stays there: a JSON Pointer, a
// GraphQL structural path and a protobuf fully-qualified name are different
// things, and nothing here can compute them. What the framework fixes is the
// grammar around the path — the kind prefix, the space, and the separator
// between them.
func TypeID(space Space, path string) ir.TypeID { return ir.TypeID(idFor(typeKind, space, path)) }

// OperationID returns the ID of the operation at path within space.
func OperationID(space Space, path string) ir.OperationID {
	return ir.OperationID(idFor(operationKind, space, path))
}

// PropertyID returns the ID of the property at path within space.
func PropertyID(space Space, path string) ir.PropertyID {
	return ir.PropertyID(idFor(propertyKind, space, path))
}

// AuthID returns the ID of the security scheme at path within space.
func AuthID(space Space, path string) ir.AuthID { return ir.AuthID(idFor(authKind, space, path)) }

// ServiceID returns the ID of the service at path within space.
func ServiceID(space Space, path string) ir.ServiceID {
	return ir.ServiceID(idFor(serviceKind, space, path))
}

// GroupID returns the ID of the operation group at path within space.
func GroupID(space Space, path string) ir.GroupID {
	return ir.GroupID(idFor(groupKind, space, path))
}

// ParameterID returns the ID of the parameter at path within space.
func ParameterID(space Space, path string) ir.ParameterID {
	return ir.ParameterID(idFor(parameterKind, space, path))
}

// EnumMemberID returns the ID of the enum member at path within space.
func EnumMemberID(space Space, path string) ir.EnumMemberID {
	return ir.EnumMemberID(idFor(enumMemberKind, space, path))
}

// ServerID returns the ID of the server at path within space.
func ServerID(space Space, path string) ir.ServerID {
	return ir.ServerID(idFor(serverKind, space, path))
}

// idFor joins a kind prefix, a space and a path with single separators.
//
// The path's leading separator is supplied here rather than assumed, so a
// compiler whose paths carry one and a compiler whose paths do not derive the
// same ID, and neither can produce "type/openapicomponents/schemas/User". A space
// with no path is an ID in its own right — the space names one node — and gets no
// trailing separator.
func idFor(kind string, space Space, path string) string {
	trimmed := strings.TrimPrefix(path, ir.IDSeparator)
	if trimmed == "" {
		return kind + ir.IDSeparator + string(space)
	}
	return kind + ir.IDSeparator + string(space) + ir.IDSeparator + trimmed
}

// spaceOf returns the space id is addressed in — the segment after the kind
// prefix — or "" when there is none. Only an ID that was not built here, or one
// built with an empty Space, has none.
func spaceOf(id ir.TypeID) Space {
	parts := strings.SplitN(string(id), ir.IDSeparator, 3)
	if len(parts) < 2 {
		return ""
	}
	return Space(parts[1])
}
