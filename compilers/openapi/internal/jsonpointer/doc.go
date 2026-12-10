// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package jsonpointer spells the compiler's JSON Pointers (RFC 6901) as the
// encoding/json/jsontext library spells them, byte for byte, in one allocation
// for each pointer, where the library's Pointer.AppendToken makes two for each
// token. Every token the compiler's internal packages append to a pointer is
// appended here, as a lint rule in .golangci.yml holds; a walk's location is
// spelled by the parser library that walks.
package jsonpointer
