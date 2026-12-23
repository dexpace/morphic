// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pathquote

import (
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"unicode/utf8"
)

// maxRunes bounds the runes of a path Quote quotes whole.
const maxRunes = 64

// Quote returns path quoted as strconv.Quote does: whole up to maxRunes runes,
// else an ellipsis and its last maxRunes-1. It cuts at a byte offset, so a byte
// that is no UTF-8 stays escaped as itself.
func Quote(path string) string {
	if utf8.RuneCountInString(path) <= maxRunes {
		return strconv.Quote(path)
	}
	start := len(path)
	for range maxRunes - 1 {
		_, size := utf8.DecodeLastRuneInString(path[:start])
		start -= size
	}
	return strconv.Quote("…" + path[start:])
}

// WithoutPath returns err with the path an *fs.PathError in it spells left
// out, its operation and cause kept: a message quoting the path through Quote
// would otherwise spell it again, whole. Any other error, nil among them, is
// returned as it is. It drops what wraps the *fs.PathError, so it is called on
// the error a file system call returned.
func WithoutPath(err error) error {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		return fmt.Errorf("%s: %w", pathErr.Op, pathErr.Err)
	}
	return err
}
