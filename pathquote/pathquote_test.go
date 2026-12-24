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

// stubLoopError is an error whose Unwrap returns itself.
type stubLoopError struct{}

func (*stubLoopError) Error() string   { return "stub loops" }
func (e *stubLoopError) Unwrap() error { return e }

// stubMultiError is an error whose Unwrap returns a caller-supplied slice.
type stubMultiError struct {
	children []error
}

func (*stubMultiError) Error() string     { return "stub multi" }
func (e *stubMultiError) Unwrap() []error { return e.children }

// TestWithoutPath_KeepsTheOperationAndItsCause holds a file system's path or
// link error to its operation and cause, the path or paths it spells left out,
// and any other error, nil or typed-nil among them, to itself.
func TestWithoutPath_KeepsTheOperationAndItsCause(t *testing.T) {
	t.Parallel()
	pathError := &fs.PathError{Op: "openat", Path: strings.Repeat("a/", 500) + "x", Err: fs.ErrNotExist}
	linkError := &os.LinkError{
		Op: "renameat", Old: strings.Repeat("a/", 500) + ".tmp", New: strings.Repeat("b/", 500) + "target", Err: fs.ErrExist,
	}
	for _, tc := range []struct {
		name     string
		input    error
		wantText string
		wantIs   error
	}{
		{"path error", pathError, "openat: file does not exist", fs.ErrNotExist},
		{"wrapped path error", fmt.Errorf("read: %w", pathError), "openat: file does not exist", fs.ErrNotExist},
		{"link error", linkError, "renameat: file already exists", fs.ErrExist},
		{"wrapped link error", fmt.Errorf("move: %w", linkError), "renameat: file already exists", fs.ErrExist},
		{"joined after typed-nil path error", errors.Join((*fs.PathError)(nil), linkError), "renameat: file already exists", fs.ErrExist},
		{"joined after typed-nil link error", errors.Join((*os.LinkError)(nil), pathError), "openat: file does not exist", fs.ErrNotExist},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := pathquote.WithoutPath(tc.input)
			require.EqualError(t, got, tc.wantText)
			require.ErrorIs(t, got, tc.wantIs)
		})
	}

	wideChildren := make([]error, 0, 1030)
	wideChildren = append(wideChildren, nil)
	for range 1028 {
		wideChildren = append(wideChildren, errors.New("leaf"))
	}
	wideChildren = append(wideChildren, pathError)

	for _, tc := range []struct {
		name  string
		input error
	}{
		{"another error", errors.New("the volume is gone")},
		{"typed-nil path error", (*fs.PathError)(nil)},
		{"wrapped typed-nil path error", fmt.Errorf("read: %w", (*fs.PathError)(nil))},
		{"typed-nil link error", (*os.LinkError)(nil)},
		{"wrapped typed-nil link error", fmt.Errorf("rename: %w", (*os.LinkError)(nil))},
		{"cyclic unwrap error", &stubLoopError{}},
		{"wide multi-error past unwrap bound", &stubMultiError{children: wideChildren}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got error
			require.NotPanics(t, func() { got = pathquote.WithoutPath(tc.input) })
			assert.Same(t, tc.input, got)
		})
	}
	assert.NoError(t, pathquote.WithoutPath(nil))
}
