// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package elsewhere stands for a package outside emitters/naming, which the
// case-table rules do not hold.
package elsewhere

import (
	"regexp"
	"strings"
	"unicode"
)

// plantUpper asks the building release what a character is, which a package
// outside emitters/naming may.
func plantUpper(word string, character rune) bool {
	return unicode.IsUpper(character) && strings.ToUpper(word) == word && regexp.MustCompile(`\p{Lu}`).MatchString(word)
}
