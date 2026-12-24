// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pathquote

import (
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"unicode/utf8"
)

// MaxRunes bounds the runes of a path Quote quotes whole.
const MaxRunes = 64

// maxUnwrap bounds the errors WithoutPath inspects while walking an error's
// unwrap tree, so a cyclic Unwrap never loops without end.
const maxUnwrap = 1024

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

// WithoutPath returns err with the path an *fs.PathError spells, or both paths
// an *os.LinkError spells, left out, its operation and cause kept: a message
// quoting a path through Quote would otherwise spell it again, whole. Any other
// error, nil among them, is returned as it is. It drops what wraps that error,
// so it is called on the error a file system call returned.
func WithoutPath(err error) error {
	if err == nil {
		return nil
	}
	// Match both pointer types before calling Unwrap: a typed-nil *fs.PathError
	// or *os.LinkError implements Unwrap on a pointer receiver that dereferences
	// itself, so calling errors.AsType for the other type on it panics.
	var stack [4]error
	pending := append(stack[:0], err)
	enqueued := 1
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if stripped := stripPath(current); stripped != nil {
			return stripped
		}
		pending, enqueued = appendWrapped(pending, current, enqueued)
	}
	return err
}

// stripPath strips the path or paths from a non-nil *fs.PathError or
// *os.LinkError, returning nil for any other error, a typed-nil among them.
func stripPath(err error) error {
	// Asked of err itself, as WithoutPath walks the unwrap tree.
	switch matched := any(err).(type) {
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
	return nil
}

// appendWrapped appends up to the remaining maxUnwrap budget of non-nil errors
// wrapped by err to pending in reverse order so popping visits them left to
// right. Typed-nil *fs.PathError and *os.LinkError are skipped without calling
// their panicking Unwrap methods.
func appendWrapped(pending []error, err error, enqueued int) ([]error, int) {
	if enqueued >= maxUnwrap {
		return pending, enqueued
	}
	// Asked of err itself, as WithoutPath walks the unwrap tree.
	switch matched := any(err).(type) {
	case *fs.PathError, *os.LinkError:
		return pending, enqueued
	case interface{ Unwrap() error }:
		if inner := matched.Unwrap(); inner != nil {
			return append(pending, inner), enqueued + 1
		}
	case interface{ Unwrap() []error }:
		first := len(pending)
		for _, inner := range matched.Unwrap() {
			if inner == nil {
				continue
			}
			pending = append(pending, inner)
			enqueued++
			if enqueued >= maxUnwrap {
				break
			}
		}
		slices.Reverse(pending[first:])
	default:
	}
	return pending, enqueued
}
