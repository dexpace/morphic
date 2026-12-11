// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package typeformat relates the primitive kinds OpenAPI spells and the JSON
// instance kinds a schema or value names.
//
// It holds the table mapping a type or (type, format) pair to an
// ir.PrimitiveKind, the table of encoded pairings written in a text of their
// own, and the relation between kinds from ir.PrimitiveKind.StrictlyWithin
// (docs/ir/primitives.md) and string-format refinement; a narrowing holds of
// every JSON instance, so rounding pairs overlap. It also defines
// JSONInstanceKinds, which kinds a keyword or format constrains
// (InstanceKindsKeywordAppliesTo) and which kind an ir.Value is
// (KindsOfValue).
package typeformat
