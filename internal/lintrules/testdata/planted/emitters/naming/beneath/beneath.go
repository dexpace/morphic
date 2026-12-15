// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package beneath stands for a package beneath emitters/naming, which the
// case-table rules hold as they hold the package itself.
package beneath

import (
	"strings"
	"unicode" // want "import 'unicode' is not allowed from list 'naming-case-tables': ask the case tables, a named Unicode version's, what a character is (depguard)"
)

// plantBeneath asks the building release what a character is.
func plantBeneath(word string) bool {
	return strings.ToLower(word) != word && unicode.IsUpper([]rune(word)[0]) // want "use of `strings.ToLower` forbidden because \"ask the case tables, a named Unicode version's, what a character is\" (forbidigo)"
}
