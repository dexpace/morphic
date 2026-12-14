// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pathfold

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrNotPortable is wrapped by every error [Portable] returns when a path
// segment violates a cross-filesystem portability rule.
var ErrNotPortable = errors.New("path segment is not portable")

// MaxSegmentBytes is the most bytes [Portable] admits in a segment, the
// least any file system takes (docs/emitters/emit/rules.md).
const MaxSegmentBytes = 255

const (
	maxMarkRun                 = 30
	windowsForbiddenCharacters = "<>:\"/\\|?*"
)

// Portable reports whether segment can be written on every target file system,
// returning nil if so or an error wrapping [ErrNotPortable] naming the first
// rule broken (docs/emitters/emit/rules.md). The error quotes no segment, so
// no segment's length sizes it.
//
// Refused segments, in the order checked and per character for character
// rules, are empty, invalid UTF-8, longer than 255 bytes, hold a control
// character below U+0020, a Windows-forbidden character, a code point the
// build's Unicode tables leave unassigned or more than 30 combining marks in a
// row, end in a dot or a space, or name a Windows device before the first dot.
func Portable(segment string) error {
	if segment == "" {
		return fmt.Errorf("is empty: %w", ErrNotPortable)
	}
	if !utf8.ValidString(segment) {
		return fmt.Errorf("is not UTF-8: %w", ErrNotPortable)
	}
	if len(segment) > MaxSegmentBytes {
		return fmt.Errorf("is longer than %d bytes: %w", MaxSegmentBytes, ErrNotPortable)
	}
	for _, r := range segment {
		if r < 0x20 || strings.ContainsRune(windowsForbiddenCharacters, r) {
			return fmt.Errorf("holds %q, which Windows refuses in a name: %w", r, ErrNotPortable)
		}
		if unicode.Is(unicode.Cn, r) {
			return fmt.Errorf("holds %U, which Unicode leaves unassigned: %w", r, ErrNotPortable)
		}
	}
	if longestMarkRun(segment) > maxMarkRun {
		return fmt.Errorf("holds more than %d combining marks in a row: %w", maxMarkRun, ErrNotPortable)
	}
	last := segment[len(segment)-1]
	if last == '.' || last == ' ' {
		return fmt.Errorf("ends in a dot or a space: %w", ErrNotPortable)
	}
	if device, isDevice := windowsDeviceName(segment); isDevice {
		return fmt.Errorf("is the Windows device name %q: %w", device, ErrNotPortable)
	}
	return nil
}

// windowsDeviceName returns the lowercased Windows reserved device name that
// segment names before its first dot (with trailing spaces stripped), if any.
func windowsDeviceName(segment string) (string, bool) {
	const (
		minDeviceBytes = 3
		maxDeviceBytes = 7
	)
	stem, _, _ := strings.Cut(segment, ".")
	stem = strings.TrimRight(stem, " ")
	if len(stem) < minDeviceBytes || len(stem) > maxDeviceBytes {
		return "", false
	}

	var loweredBytes [maxDeviceBytes]byte
	for i := range len(stem) {
		character := stem[i]
		if character >= 'A' && character <= 'Z' {
			character += 'a' - 'A'
		}
		loweredBytes[i] = character
	}
	// The lowered stem stays a byte slice: the switch compares it without
	// allocating, its conversion not escaping, and a string is allocated only
	// to return a device name, so a segment naming none allocates nothing.
	lowered := loweredBytes[:len(stem)]

	switch string(lowered) {
	case "con", "prn", "aux", "nul", "conin$", "conout$":
		return string(lowered), true
	}
	if !bytes.HasPrefix(lowered, []byte("com")) && !bytes.HasPrefix(lowered, []byte("lpt")) {
		return "", false
	}
	suffix := lowered[3:]
	r, size := utf8.DecodeRune(suffix)
	if size == 0 || size != len(suffix) {
		return "", false
	}
	if (r >= '0' && r <= '9') || r == '\u00b9' || r == '\u00b2' || r == '\u00b3' {
		return string(lowered), true
	}
	return "", false
}
