// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package naming holds the naming rules every target shares
// (docs/emitters/refine/naming.md, docs/emitters/refine/reserved-names.md):
// where a name's words end, how a convention cases them and marks each break,
// what an identifier its role cannot begin with or hold becomes, how a name too
// long for a path is cut, and how one scope's names are told apart. A target
// states its roles, scopes and tables as data. No function calls back into a
// target or changes an argument, and nothing changes a value once built, so
// each is safe for concurrent use. Casing reads a named Unicode version's
// tables, never the building release's.
package naming
