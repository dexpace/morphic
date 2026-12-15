// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming

import (
	"strings"
	"unicode"
)

// plantSweep asks the building release what a character is, as the tests that
// hold the case tables to it do, which no rule refuses.
func plantSweep(word string, character rune) bool {
	return unicode.IsUpper(character) && strings.ToUpper(word) == word
}
