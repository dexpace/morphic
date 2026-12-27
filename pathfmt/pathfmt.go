// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pathfmt

import (
	"fmt"
	"io/fs"
	"os"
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

// StripErrorPath returns err with the path an *fs.PathError spells, or both
// paths an *os.LinkError spells, left out, its operation and cause kept: a
// message quoting a path through Quote would otherwise spell it again, whole.
// Any other error, nil among them, is returned as it is, and so is one wrapping
// such an error, so StripErrorPath is called on what a file system call
// returned.
func StripErrorPath(err error) error {
	// Asked of err itself, not of what it wraps.
	switch matched := err.(type) {
	case *fs.PathError:
		if matched != nil {
			return fmt.Errorf("%s: %w", matched.Op, matched.Err)
		}
	case *os.LinkError:
		if matched != nil {
			return fmt.Errorf("%s: %w", matched.Op, matched.Err)
		}
	default:
	}
	return err
}
