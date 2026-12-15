// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package naming stands for emitters/naming, whose production files ask what a
// character is of its case tables alone, never of the building release.
package naming

import (
	"bytes"
	"regexp" // want "import 'regexp' is not allowed from list 'naming-case-tables': ask the case tables, a named Unicode version's, what a character is (depguard)"
	"strconv"
	"strings"
	"unicode" // want "import 'unicode' is not allowed from list 'naming-case-tables': ask the case tables, a named Unicode version's, what a character is (depguard)"
	"unicode/utf8"

	"golang.org/x/text/width" // want "import 'golang.org/x/text/width' is not allowed from list 'naming-case-tables': ask the case tables, a named Unicode version's, what a character is (depguard)"
)

// plantRelease asks the building release what a character is each way the
// standard library answers, and asks it nothing where a function reads no
// table.
func plantRelease(word string, character rune) bool {
	upper := strings.ToUpper(word)                               // want "use of `strings.ToUpper` forbidden because \"ask the case tables, a named Unicode version's, what a character is\" (forbidigo)"
	lower := bytes.ToLower([]byte(word))                         // want "use of `bytes.ToLower` forbidden because \"ask the case tables, a named Unicode version's, what a character is\" (forbidigo)"
	special := strings.ToUpperSpecial(unicode.TurkishCase, word) // want "use of `strings.ToUpperSpecial` forbidden because \"ask the case tables, a named Unicode version's, what a character is\" (forbidigo)"
	folded := strings.EqualFold(word, upper)                     // want "use of `strings.EqualFold` forbidden because \"ask the case tables, a named Unicode version's, what a character is\" (forbidigo)"
	fields := strings.Fields(word)                               // want "use of `strings.Fields` forbidden because \"ask the case tables, a named Unicode version's, what a character is\" (forbidigo)"
	trimmed := bytes.TrimSpace(lower)                            // want "use of `bytes.TrimSpace` forbidden because \"ask the case tables, a named Unicode version's, what a character is\" (forbidigo)"
	printable := strconv.IsPrint(character)                      // want "use of `strconv.IsPrint` forbidden because \"ask the case tables, a named Unicode version's, what a character is\" (forbidigo)"
	capital := regexp.MustCompile(`\p{Lu}`).MatchString(word)
	narrow := width.Narrow.String(word)
	return folded && printable && capital && len(fields)+len(trimmed) > 0 && special != narrow &&
		strings.Contains(word, "_") && character <= utf8.MaxRune
}
