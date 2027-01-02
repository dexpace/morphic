// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package refmodel binds an OpenAPI reference table to the parser's typed
// models and resolves $ref targets across documents.
//
// Bindings maps each parsed schema and reference-or-inline wrapper to its
// document pointer and answers its direct target, resolved chain end, and
// decoded external targets. Scope combines those bindings with the active
// document's path, declared component names, and visited-pointer set to
// classify internal pointers and resolve non-schema Reference Objects.
package refmodel
