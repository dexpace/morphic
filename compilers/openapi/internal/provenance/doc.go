// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package provenance places a finding or a lowered position in the input
// document that supplied it (a pointer through DocLocator, and a node of a decoded
// tree through NodeLocator).
//
// It sits at the bottom of the compiler's import graph, reaching ir, the YAML
// node and jsonpointer alone, so the overlay that records an attribution, the
// scans and checks that place a raw node, and the lowerings that place a
// pointer all reach the one answer without reaching each other.
package provenance
