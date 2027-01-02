// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package irfacts derives what an ir.Document implies and does not state:
// subtypes, exposed properties, composition reach, usage, recursion, each
// entity's name across revisions and the names of an anonymous type's owner
// path (docs/ir/derived-facts.md). A [DocumentFacts]
// builds each index the first time a fact needs it, walking a relation instead
// while that costs less, and writes nothing back, so no pass orders the
// derivations and none goes stale after a transform.
//
// The relations it indexes are defined in ir: [DocumentFacts.IsSubtype] and
// [DocumentFacts.Exposes] answer what ir.IsSubtype and ir.ExposedProperties
// answer, for many questions at once. It imports only ir and
// stronglyconnected.
package irfacts
