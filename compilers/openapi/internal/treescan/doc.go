// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package treescan summarizes a decoded source tree in one walk (Build) and,
// from that TreeSummary, refuses a document the parser library cannot decode: a
// YAML alias cycle or fan-out, which overflows its stack or exhausts memory
// (docs/parser-library.md#alias-cycle, docs/parser-library.md#alias-expansion),
// and nesting whose cost per node grows with depth past use
// (docs/parser-library.md#nesting-cost). A $ref is no concern of it: the
// compiler binds every $ref itself (internal/reftable), and reports a loop of
// them (docs/parser-library.md#reference-object-cycle).
package treescan
