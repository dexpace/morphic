// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package ids derives IR identifiers and namespaces from an OpenAPI RFC 6901
// JSON Pointer (jsonpointer).
//
// The path is OpenAPI's and stays here — a JSON Pointer is not a GraphQL
// structural path or a protobuf fully-qualified name, and nothing above this
// package can compute one. The grammar wrapped around it belongs to the
// framework (compilers/compilerkit), which is all this package reaches besides ir
// and jsonpointer.
package ids
