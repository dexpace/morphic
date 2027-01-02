// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package schema lowers OpenAPI schemas into IR types: shapes, compositions,
// references, and what the IR has no field for.
//
// Representative files by phase:
//   - Reading: admission*, admitted, null_*, bound*, ref_chain, ref_hop, referentroot, use.
//   - Decisions: refinement_decision, decidingconjunct, union_beside_structure, union_beside_rest, besideref.
//   - Lowering: schema, model, scalar, array, enum, union, allof*, catchallmembers, variant, hoist.
//   - Settlement: pendingkeeps, placementkept, entrykept, ref_kept, union_keys, unread, tag*.
//
// Run-wide memoized readings include schemaast.SchemaCache,
// nullAnswerReadingsOf, admissionOf, readConjunction, and decisionOf. It
// exports only entry points and facts carrier lowerings share.
package schema
