// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package jsonpointer spells the compiler's JSON Pointers (RFC 6901) as the
// encoding/json/jsontext library spells them, byte for byte, in one allocation
// for each pointer, where the library's Pointer.AppendToken makes one to three
// per token (two or three past 32 bytes). Every token the OpenAPI compiler
// appends to a pointer is appended here, as a lint rule in .golangci.yml holds;
// a walk's location is spelled by the parser library that walks. It also holds
// the order a document writes its pointers in (ComparePointers).
package jsonpointer
