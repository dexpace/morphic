// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pathquote_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/pathquote"
)

// TestQuote_KeepsAPathWholeUpToTheBound holds a path of MaxRunes runes to
// strconv.Quote's text, one rune more to an ellipsis and the last MaxRunes-1,
// and counts runes, not bytes, on either side of the bound. It pins the bound
// at the 64 docs/emitters/contract/emitter.md#the-checked-calls states.
func TestQuote_KeepsAPathWholeUpToTheBound(t *testing.T) {
	t.Parallel()
	require.Equal(t, 64, pathquote.MaxRunes)
	atBound := strings.Repeat("é", pathquote.MaxRunes-1) + "/"
	for _, tc := range []struct {
		name string
		path string
		want string
	}{
		{"empty", "", `""`},
		{"at the bound in two-byte runes", atBound, strconv.Quote(atBound)},
		{"one rune past the bound", "x" + atBound, strconv.Quote("…" + atBound[len("é"):])},
		{"far past the bound", strings.Repeat("a/", 500) + "tail.go",
			strconv.Quote("…" + (strings.Repeat("a/", 500) + "tail.go")[1000+len("tail.go")-(pathquote.MaxRunes-1):])},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, pathquote.Quote(tc.path))
		})
	}
}

// TestQuote_TellsApartPathsThatShareAHead holds two long paths that differ in
// their last segment alone to two quotes, which a cut keeping the head would
// make one.
func TestQuote_TellsApartPathsThatShareAHead(t *testing.T) {
	t.Parallel()
	head := "src/main/kotlin/com/example/acme/sdk/models/generated/"
	request, response := pathquote.Quote(head+"AccountSettingsRequest.kt"), pathquote.Quote(head+"AccountSettingsResponse.kt")
	assert.NotEqual(t, request, response)
	assert.True(t, strings.HasSuffix(request, `AccountSettingsRequest.kt"`), request)
}

// TestQuote_EscapesABrokenByteAtTheCut holds a byte that is no UTF-8, met as
// the cut walks back from the end, to its escape rather than a replacement
// rune, and a control character to its escape.
func TestQuote_EscapesABrokenByteAtTheCut(t *testing.T) {
	t.Parallel()
	path := strings.Repeat("a", pathquote.MaxRunes) + "\xff\n" + strings.Repeat("b", pathquote.MaxRunes-3)
	assert.Equal(t, `"…\xff\n`+strings.Repeat("b", pathquote.MaxRunes-3)+`"`, pathquote.Quote(path))
}

// TestWithoutPath_LeavesOutThePathsOfAFileSystemsError holds a path or link
// error to its operation and its cause, which errors.Is still finds, with no
// path it spells left in.
func TestWithoutPath_LeavesOutThePathsOfAFileSystemsError(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a/", 500)
	for _, tc := range []struct {
		name     string
		input    error
		wantText string
		wantIs   error
	}{
		{"path error", &fs.PathError{Op: "openat", Path: long + "x", Err: fs.ErrNotExist},
			"openat: file does not exist", fs.ErrNotExist},
		{"link error", &os.LinkError{Op: "renameat", Old: long + ".tmp", New: long + "target", Err: fs.ErrExist},
			"renameat: file already exists", fs.ErrExist},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := pathquote.WithoutPath(tc.input)
			require.EqualError(t, got, tc.wantText)
			require.ErrorIs(t, got, tc.wantIs)
		})
	}
}

// TestWithoutPath_ReturnsAnyOtherErrorAsItIs holds an error that is no path or
// link error itself, one wrapping such an error and a nil pointer to one among
// them, to coming back the value it was.
func TestWithoutPath_ReturnsAnyOtherErrorAsItIs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		input error
	}{
		{"another error", errors.New("the volume is gone")},
		{"an error wrapping a path error", fmt.Errorf("read: %w", &fs.PathError{Op: "openat", Path: "x", Err: fs.ErrNotExist})},
		{"a nil path error", (*fs.PathError)(nil)},
		{"a nil link error", (*os.LinkError)(nil)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Same(t, tc.input, pathquote.WithoutPath(tc.input))
		})
	}
	assert.NoError(t, pathquote.WithoutPath(nil))
}
