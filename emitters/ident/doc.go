// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package ident holds the identifier naming rules every target shares
// (docs/emitters/refine/naming.md, docs/emitters/refine/reserved-names.md):
// where a name's words end, how a convention cases them and marks each break,
// what an identifier its role cannot begin with or hold becomes, how a name too
// long for a path is cut, and how one scope's names are told apart. No
// function keeps state, calls back into a target or changes a value it is
// handed, so calls are safe concurrently while no caller changes what they
// share, such as a CharacterNames map. Casing reads a named Unicode version's
// tables, never the building release's.
package ident
