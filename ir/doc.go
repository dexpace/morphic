// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package ir defines Morphic's spec-agnostic intermediate representation: the
// contract between compilers and emitters.
//
// docs/ir specifies the shapes. Named entities live in flat ID-keyed registries
// on [Document], which round-trips deterministically through JSON; passes edit
// through an [Editor].
//
// Shared traversals and semantic readers live here so compilers, passes and
// emitters share one reading without importing each other: [WalkValues],
// [IDReferences], [ForEachGroup], [ForEachOperation], [ForEachOperationAt],
// [TypeEdges], [AliasBase], [Supertypes], [IsSubtype], [ExposedProperties],
// [FlattenedProperties], [NarrowedShapes], [AsMap], [AliasChainIndex],
// [AliasChainValues], [PropertyCountBounds], [ConstraintIntersection],
// [PatternCache] and [ValueAdmissionReader]/[Admission].
//
// It imports the standard library, stronglyconnected and rfc3339 alone, does no
// I/O, and keeps its plain-data types safe for concurrent reads.
package ir
