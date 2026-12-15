// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming

import (
	"fmt"

	"github.com/dexpace/morphic/pathfold"
)

// Comparison is how a scope compares two names. Its zero names no comparison,
// and the scope constructors refuse it. No function changes one, so it is safe
// for concurrent use.
type Comparison uint8

const (
	// Exact compares names as they are written.
	Exact Comparison = iota + 1
	// Folded compares names as a file system that ignores case compares paths,
	// by the path fold.
	Folded
)

// Scope is one scope's rules as data (docs/emitters/refine/reserved-names.md):
// how its names compare, the names it reserves, held as it compares them, and
// what a reserved name takes. The zero Scope reserves nothing, and Resolve
// refuses it. Nothing changes one once built, so it is safe for concurrent use.
type Scope struct {
	compared         func(name string) string
	reserved         map[string]struct{}
	suffixesReserved bool
}

// NewScope returns a scope whose reserved names take the escape, a trailing
// underscore, repeated while the name stays reserved. It refuses, with
// [ErrScope], a comparison outside the two and an empty reserved name.
func NewScope(comparison Comparison, reserved []string) (Scope, error) {
	return newScope(comparison, reserved, false /* suffixesReserved */)
}

// NewScopeSuffixingReserved returns a scope whose reserved names take the
// collision's numeric suffix whatever they meet, as an import yielding to its
// file's declarations does. It refuses, with [ErrScope], what NewScope refuses.
func NewScopeSuffixingReserved(comparison Comparison, reserved []string) (Scope, error) {
	return newScope(comparison, reserved, true /* suffixesReserved */)
}

// newScope builds a scope comparing by comparison, holding reserved as it
// compares them.
func newScope(comparison Comparison, reserved []string, suffixesReserved bool) (Scope, error) {
	var compared func(string) string
	switch comparison {
	case Exact:
		compared = func(name string) string { return name }
	case Folded:
		compared = pathfold.Fold
	default:
		return Scope{}, fmt.Errorf("comparison %d is neither Exact nor Folded: %w", comparison, ErrScope)
	}
	held := make(map[string]struct{}, len(reserved))
	for _, name := range reserved {
		if name == "" {
			return Scope{}, fmt.Errorf("a scope reserves an empty name: %w", ErrScope)
		}
		held[compared(name)] = struct{}{}
	}
	return Scope{compared: compared, reserved: held, suffixesReserved: suffixesReserved}, nil
}

// Reserves reports whether the scope reserves name, compared as the scope
// compares names, so a target refuses an option naming one before it renders.
func (scope Scope) Reserves(name string) bool {
	if scope.compared == nil {
		return false
	}
	_, reserved := scope.reserved[scope.compared(name)]
	return reserved
}

// escaped returns name escaped against the scope's reserved names, with its
// key: in a scope that escapes them, name with "_" appended while the result is
// reserved. Each "_" lengthens the key, which the fold never shortens, so each
// lands on a different reserved name, and after as many as the scope reserves
// none is left to land on.
func (scope Scope) escaped(name string) (base, key string) {
	key = scope.compared(name)
	if scope.suffixesReserved {
		return name, key
	}
	for range len(scope.reserved) {
		if _, reserved := scope.reserved[key]; !reserved {
			break
		}
		name += "_"
		key = scope.compared(name)
	}
	return name, key
}
