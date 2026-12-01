// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package ir defines Morphic's spec-agnostic intermediate representation: the
// single contract between compilers and emitters.
//
// docs/ir specifies the shapes: field names and struct layouts must match it.
// Named entities live in flat registries on [Document], keyed and
// cross-referenced by ID, and a Document round-trips through JSON
// deterministically. Passes edit documents with an [Editor].
//
// It also owns shared traversals and helpers: [WalkValues], the bounded,
// cycle-guarded, deterministic reflection walk; [IDReferences]; typed
// [ForEachGroup], [ForEachOperation] and [TypeEdges]; [AliasBase],
// [Supertypes], [IsSubtype], [ExposedProperties], [FlattenedProperties] and
// [NarrowedShapes] over composition; [AsMap].
//
// It imports only the standard library and the two packages below it that
// know no morphic concept, stronglyconnected and rfc3339, and does no I/O; its
// plain-data types are safe for concurrent reads.
package ir
