// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package jsonpointer spells the compiler's JSON Pointers (RFC 6901) as the
// encoding/json/jsontext library spells them, byte for byte, in one allocation
// for each pointer. The library's Pointer.AppendToken makes two, and a compile
// spells a pointer for most of the nodes it reads, so every pointer the
// compiler spells goes through here.
package jsonpointer
