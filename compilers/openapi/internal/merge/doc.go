// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package merge reconciles properties declared by more than one allOf entry:
// folding declarations into one property, intersecting compatible types and
// bounds, composing named models, settling cyclic composition components via
// ReconcileCompositionCycle, and reporting conflicts once via ReportOnce.
//
// The walk hands each model's declarations and composed entries to a
// ModelPropertyDeclarations, which settles them once the registry is whole
// through a Merger carrying the registry and walk context as values, so the
// conflict lattice can be exercised against a map and stub walk.
package merge
