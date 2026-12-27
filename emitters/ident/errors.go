// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident

import "errors"

// The errors ident's functions wrap, one per kind of input, so a caller tells
// a target's own data from a name it was handed.
var (
	// ErrInvalidRole is data a target states for a role outside its vocabulary:
	// a convention, a start rule, a leading word, a rune set or a byte limit.
	ErrInvalidRole = errors.New("naming role cannot be rendered")
	// ErrInvalidTables is naming tables that cannot be read: a Unicode version
	// or a text no case tables are built from, a table entry no rule can use,
	// or tables that are no tables at all.
	ErrInvalidTables = errors.New("naming tables cannot be read")
	// ErrUnrenderableName is a name a function was handed outside its
	// vocabulary: a Naming with no name, words no rule renders, or a prefix its
	// role cannot begin with.
	ErrUnrenderableName = errors.New("name cannot be rendered")
	// ErrInvalidScope is a scope that cannot be built, or a list of members no
	// scope can name.
	ErrInvalidScope = errors.New("naming scope cannot be resolved")
)
