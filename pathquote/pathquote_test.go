// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pathquote_test

import (
	"errors"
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
// and counts runes, not bytes, on either side of the bound.
func TestQuote_KeepsAPathWholeUpToTheBound(t *testing.T) {
	t.Parallel()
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

// TestWithoutPath_KeepsTheOperationAndItsCause holds a file system's path or
// link error to its operation and cause, the path or paths it spells left out,
// and any other error, nil among them, to itself.
func TestWithoutPath_KeepsTheOperationAndItsCause(t *testing.T) {
	t.Parallel()
	err := pathquote.WithoutPath(&fs.PathError{Op: "openat", Path: strings.Repeat("a/", 500) + "x", Err: fs.ErrNotExist})
	require.EqualError(t, err, "openat: file does not exist")
	require.ErrorIs(t, err, fs.ErrNotExist)

	linkErr := pathquote.WithoutPath(&os.LinkError{
		Op: "renameat", Old: strings.Repeat("a/", 500) + ".tmp", New: strings.Repeat("b/", 500) + "target", Err: fs.ErrExist,
	})
	require.EqualError(t, linkErr, "renameat: file already exists")
	require.ErrorIs(t, linkErr, fs.ErrExist)

	other := errors.New("the volume is gone")
	assert.Same(t, other, pathquote.WithoutPath(other))
	assert.NoError(t, pathquote.WithoutPath(nil))
}
