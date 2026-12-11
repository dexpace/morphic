// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package schema lowers OpenAPI schemas into IR types: shapes, compositions,
// references, and what the IR has no field for.
//
// Files group by phase:
//   - Reading: admission*, admitted, nullanswer*, nullread, bound*, refchain, refhop, referentroot, use.
//   - Decisions: refinementdecision, decidingconjunct, unionbesidestructure, unionbesiderest, besideref.
//   - Lowering: schema, model, scalar, array, enum, union, allof*, catchallmembers, variant, hoist.
//   - Settlement: pendingkeeps, placementkept, entrykept, refkept, unionkeys, unread, tags*.
//
// Three readings run once per compilation: statement.MemoizingSchemaReader,
// admissionOf, and decisionOf. It exports only entry points and facts carrier
// lowerings share.
package schema
