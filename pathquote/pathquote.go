// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pathquote

import (
	"strconv"
	"unicode/utf8"
)

// MaxRunes bounds the runes of a path Quote quotes whole.
const MaxRunes = 64

// Quote returns path quoted as strconv.Quote does: whole up to MaxRunes runes,
// else an ellipsis and its last MaxRunes-1. It cuts at a byte offset, so a byte
// that is no UTF-8 stays escaped as itself.
func Quote(path string) string {
	if utf8.RuneCountInString(path) <= MaxRunes {
		return strconv.Quote(path)
	}
	start := len(path)
	for range MaxRunes - 1 {
		_, size := utf8.DecodeLastRuneInString(path[:start])
		start -= size
	}
	return strconv.Quote("…" + path[start:])
}
