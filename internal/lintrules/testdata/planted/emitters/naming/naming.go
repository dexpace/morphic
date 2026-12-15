// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package naming stands for emitters/naming, whose production files read a
// character's letter case and categories from its case tables alone.
package naming

import "unicode"

// plantUnicode asks the unicode package of the building release what only the
// case tables answer, each way a call can be written.
func plantUnicode(character rune) bool {
	upper := unicode.ToUpper(character)          // want "use of `unicode.ToUpper` forbidden because \"read a character's case and categories from the case tables, a named Unicode version's\" (forbidigo)"
	isLetter := unicode.IsLetter                 // want "use of `unicode.IsLetter` forbidden because \"read a character's case and categories from the case tables, a named Unicode version's\" (forbidigo)"
	inRange := unicode.In(character, unicode.Mn) // want "use of `unicode.In` forbidden because \"read a character's case and categories from the case tables, a named Unicode version's\" (forbidigo)"
	folded := unicode.SimpleFold(character)      // want "use of `unicode.SimpleFold` forbidden because \"read a character's case and categories from the case tables, a named Unicode version's\" (forbidigo)"
	return upper != character && isLetter(character) && inRange && folded != character && character <= unicode.MaxRune
}
