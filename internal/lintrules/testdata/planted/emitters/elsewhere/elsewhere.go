// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package elsewhere stands for a package outside emitters/ident, which the
// case-table rule does not hold.
package elsewhere

import "unicode"

// plantUpper asks the building release what a character is, which a package
// outside emitters/ident may.
func plantUpper(character rune) bool {
	return unicode.IsUpper(character)
}
