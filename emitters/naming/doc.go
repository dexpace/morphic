// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package naming holds the naming rules every target shares
// (docs/emitters/refine/naming.md, docs/emitters/refine/reserved-names.md):
// where a name's words end, how a convention cases them and marks each break,
// what an identifier its role cannot begin with or hold becomes, how a name too
// long for a path is cut, and how the names one scope shares are told apart.
// A target states its roles, scopes and tables as data and calls these
// functions, which call back into no target and keep no state between calls.
// The letter case and categories casing reads are a named Unicode version's,
// never the building Go release's.
package naming
