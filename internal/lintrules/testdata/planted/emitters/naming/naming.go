// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package naming stands for emitters/naming, whose production files import
// nothing that names the building release's Unicode version.
package naming

import (
	"unicode" // want "import 'unicode' is not allowed from list 'naming-case-tables': ask the case tables, a named Unicode version's, what a character is (depguard)"
	"unicode/utf8"
)

// plantRelease names the building release's Unicode version, which no sweep
// of what the package reads sees, and checks a character's encoding, which
// reads no table.
func plantRelease(character rune) bool {
	return unicode.Version != "" && utf8.ValidRune(character)
}
