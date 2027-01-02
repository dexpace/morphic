// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irwrite_test

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/engine/irwrite"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// TestWriteDocument_IndentedIsTheGoldenEncoding pins the Indented layout against
// an encoder this package does not share: it is byte for byte what
// irtest.WriteGolden writes for the same document, indentation and trailing
// newline included, once the irVersion member a golden leaves out is taken from
// it. Comparing it with Compact cannot show this, since both go through one
// encoder.
func TestWriteDocument_IndentedIsTheGoldenEncoding(t *testing.T) {
	t.Parallel()
	doc := orderedDoc()
	golden := filepath.Join(t.TempDir(), "doc.golden.json")
	require.NoError(t, irtest.WriteGolden(golden, doc))

	got := string(written(t, doc, irwrite.Indented))

	stamp := fmt.Sprintf("  %q: %q,\n", "irVersion", ir.IRVersion)
	require.True(t, strings.HasPrefix(got, "{\n"+stamp), "the stamp opens the document: %s", got)
	assert.Equal(t, 1, strings.Count(got, stamp), "the stamp is written once")
	assert.Empty(t, cmp.Diff(contentOf(t, golden), strings.Replace(got, stamp, "", 1)),
		"the output must be the golden encoding with the stamp")
}

// TestWriteDocument_BothLayoutsEndInOneNewline pins the terminator: a newline
// after the document, written once. json.MarshalWrite ends no value with one,
// and a second would make a file that is not what the other layout's bytes plus
// a newline are. Compact, whose strings cannot hold a raw newline, is one line.
func TestWriteDocument_BothLayoutsEndInOneNewline(t *testing.T) {
	t.Parallel()
	for _, tt := range layouts {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := string(written(t, orderedDoc(), tt.layout))

			assert.True(t, strings.HasSuffix(got, "}\n"), "the document is followed by a newline: %q", got[len(got)-8:])
			if tt.layout == irwrite.Compact {
				assert.Equal(t, 1, strings.Count(got, "\n"), "compact JSON is one line plus its newline")
			}
		})
	}
}

// TestWriteDocument_CompactIsTheIndentedFormWithoutWhitespace is the
// determinism check the two layouts have to survive: compacting the indented
// output reproduces the compact one byte for byte, so removing whitespace is all
// that differs. It also pins the order itself, members in the document's field
// order, map keys sorted and slices as given, and that a second call agrees with
// the first.
func TestWriteDocument_CompactIsTheIndentedFormWithoutWhitespace(t *testing.T) {
	t.Parallel()
	doc := orderedDoc()
	compact := written(t, doc, irwrite.Compact)
	indented := written(t, doc, irwrite.Indented)

	flattened := jsontext.Value(bytes.TrimSuffix(indented, []byte("\n"))).Clone()
	require.NoError(t, flattened.Compact())

	assert.Empty(t, cmp.Diff(flattened.String()+"\n", string(compact)),
		"compacting the indented output must reproduce the compact one exactly")
	assert.Empty(t, cmp.Diff(string(compact), string(written(t, doc, irwrite.Compact))),
		"two calls over one document must write the same bytes")
	order := []string{`"irVersion"`, `"name"`, `"docs"`, `"types"`, `"type/Alpha"`, `"type/Beta"`, `"type/Zeta"`,
		`"tagDefs"`, `"zebra"`, `"apple"`}
	last := -1
	for _, member := range order {
		at := bytes.Index(compact, []byte(member))
		require.Greater(t, at, last, "%s must follow the member before it", member)
		last = at
	}
}

// TestWriteDocument_BadDocumentWritesNothing pins that the writer gets a whole
// document or nothing. Streamed straight to a writer, the document reaches it in
// part before the encoding fails, as the test checks first, so a WriteDocument
// that wrote as it encoded would leave that part in w.
func TestWriteDocument_BadDocumentWritesNothing(t *testing.T) {
	t.Parallel()
	for _, tt := range layouts {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var streamed, w bytes.Buffer
			require.Error(t, irwrite.Encode(t.Context(), &streamed, bigBadDoc(), tt.layout))
			require.Positive(t, streamed.Len(), "a streamed encode must write part of the document before it fails")

			err := irwrite.WriteDocument(t.Context(), &w, bigBadDoc(), tt.layout)

			require.Error(t, err)
			assert.Regexp(t, `^marshal ir document: "/unmodeled/openapi:x/value": invalid JSON after byte \d+: invalid character`, err.Error())
			assert.Error(t, errors.Unwrap(err), "the encoder's own error stays behind the message")
			assert.Empty(t, w.String(), "a document that will not marshal leaves the writer untouched")
		})
	}
}

// TestWriteDocument_RefusingWriter pins that a writer which refuses the bytes
// is reported as that, with its own error behind it, and not as a document that
// would not marshal.
func TestWriteDocument_RefusingWriter(t *testing.T) {
	t.Parallel()
	for _, tt := range layouts {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := irwrite.WriteDocument(t.Context(), refusingWriter{}, orderedDoc(), tt.layout)

			require.ErrorIs(t, err, errDisk)
			assert.EqualError(t, err, "write ir document: disk gone")
		})
	}
}

// badCalls are the calls both functions refuse before encoding anything: no
// context, no document, and a layout the package does not define. Writing an
// unknown layout as Compact would hide the caller's mistake.
var badCalls = []struct {
	name      string
	noContext bool
	doc       *ir.Document
	layout    irwrite.Layout
	want      string
}{
	{"no context", true, orderedDoc(), irwrite.Compact, "irwrite: no context to write under"},
	{"no document, compact", false, nil, irwrite.Compact, "irwrite: no document to write"},
	{"no document, indented", false, nil, irwrite.Indented, "irwrite: no document to write"},
	{"the layout after the last", false, orderedDoc(), irwrite.Layout(2), "irwrite: unknown layout 2"},
	{"a layout far past the last", false, orderedDoc(), irwrite.Layout(7), "irwrite: unknown layout 7"},
	{"a negative layout", false, orderedDoc(), irwrite.Layout(-1), "irwrite: unknown layout -1"},
}

// contextFor returns the context a bad call is made under: t's, or nil when
// the call is refused for having none.
func contextFor(t *testing.T, noContext bool) context.Context {
	if noContext {
		return nil
	}
	return t.Context()
}

// TestWriteDocument_RefusesAnUnusableCall pins that a refused call writes
// nothing to w. Encoding a nil document would write "null", and an unknown
// layout would write the document as one of the two, so only the empty writer
// shows the refusal came first.
func TestWriteDocument_RefusesAnUnusableCall(t *testing.T) {
	t.Parallel()
	for _, tt := range badCalls {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var w bytes.Buffer

			err := irwrite.WriteDocument(contextFor(t, tt.noContext), &w, tt.doc, tt.layout)

			assert.EqualError(t, err, tt.want)
			assert.Empty(t, w.String())
		})
	}
}

// TestWriteDocumentFile_WritesTheLayoutItIsAsked pins the file's bytes against
// what WriteDocument writes for the same layout, over a stale destination: the
// zero Layout is Compact, so an unset layout writes the artifact format, and
// Indented writes the form a person reads.
func TestWriteDocumentFile_WritesTheLayoutItIsAsked(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		layout irwrite.Layout
		same   irwrite.Layout
	}{
		{"the zero layout", irwrite.Layout(0), irwrite.Compact},
		{"compact", irwrite.Compact, irwrite.Compact},
		{"indented", irwrite.Indented, irwrite.Indented},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dest := filepath.Join(t.TempDir(), "ir.json")
			require.NoError(t, os.WriteFile(dest, []byte("stale\n"), 0o644))
			doc := orderedDoc()

			require.NoError(t, irwrite.WriteDocumentFile(t.Context(), dest, doc, tt.layout))

			assert.Empty(t, cmp.Diff(string(written(t, doc, tt.same)), contentOf(t, dest)))
			assert.Equal(t, []string{"ir.json"}, entriesIn(t, filepath.Dir(dest)),
				"no temporary file may survive a successful replace")
		})
	}
}

// TestWriteDocumentFile_BadDocumentLeavesDestinationUntouched pins both halves of
// encoding into a temporary file instead of marshalling ahead of it: the file
// exists before the document is known to marshal, and a document that does not
// must leave nothing behind and the destination as it was, byte for byte.
func TestWriteDocumentFile_BadDocumentLeavesDestinationUntouched(t *testing.T) {
	t.Parallel()
	const existing = `{"name":"Existing"}` + "\n"
	for _, tt := range layouts {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dest := filepath.Join(t.TempDir(), "ir.json")
			require.NoError(t, os.WriteFile(dest, []byte(existing), 0o644))

			err := irwrite.WriteDocumentFile(t.Context(), dest, bigBadDoc(), tt.layout)

			require.Error(t, err)
			assert.ErrorContains(t, err, fmt.Sprintf("replace output %q: marshal ir document", dest))
			assert.Equal(t, existing, contentOf(t, dest), "a failed marshal must not truncate the destination")
			assert.Equal(t, []string{"ir.json"}, entriesIn(t, filepath.Dir(dest)),
				"a failed encode must leave no temporary file beside the destination")
		})
	}
}

// TestWriteDocumentFile_RefusesAnUnusableCall pins that a refused call touches no
// file: an existing destination keeps its bytes and a missing one is not
// created. Past the refusal the document would encode, as "null" or as one of
// the two layouts, and replace the file.
func TestWriteDocumentFile_RefusesAnUnusableCall(t *testing.T) {
	t.Parallel()
	for _, tt := range badCalls {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			dest := filepath.Join(dir, "ir.json")
			require.NoError(t, os.WriteFile(dest, []byte("PREVIOUS\n"), 0o644))

			ctx := contextFor(t, tt.noContext)
			existingErr := irwrite.WriteDocumentFile(ctx, dest, tt.doc, tt.layout)
			missingErr := irwrite.WriteDocumentFile(ctx, filepath.Join(dir, "missing.json"), tt.doc, tt.layout)

			assert.EqualError(t, existingErr, tt.want)
			assert.EqualError(t, missingErr, tt.want)
			assert.Equal(t, "PREVIOUS\n", contentOf(t, dest))
			assert.Equal(t, []string{"ir.json"}, entriesIn(t, dir))
		})
	}
}

// TestWriteDocumentFile_MissingParentDirectory pins that a destination in a
// directory that is not there fails at creating the temporary file, naming the
// path the caller gave and wrapping the filesystem's error.
func TestWriteDocumentFile_MissingParentDirectory(t *testing.T) {
	t.Parallel()
	dest := filepath.Join(t.TempDir(), "missing-dir", "ir.json")

	err := irwrite.WriteDocumentFile(t.Context(), dest, orderedDoc(), irwrite.Compact)

	require.ErrorIs(t, err, os.ErrNotExist)
	assert.ErrorContains(t, err, fmt.Sprintf("create the temporary file beside output %q", dest))
}

// TestEncode_ErrorPaths pins that both layouts tell a document that will not
// marshal from a destination that refuses the bytes, one refusing them before
// the encoder reaches a malformed value included. json.MarshalWrite reports
// both as one error, so without the writer that records what the destination
// said, a disk failure would be reported as a marshal failure.
func TestEncode_ErrorPaths(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		w         func() io.Writer
		doc       func() *ir.Document
		want      string
		wantCause error
	}{
		{"bad document", func() io.Writer { return io.Discard }, badDoc,
			"marshal ir document", nil},
		{"refusing destination", func() io.Writer { return refusingWriter{} }, orderedDoc,
			"write ir document: disk gone", errDisk},
		{"refusing destination before a bad document", func() io.Writer { return refusingWriter{} }, bigBadDoc,
			"write ir document: disk gone", errDisk},
	}
	for _, tt := range tests {
		for _, l := range layouts {
			t.Run(tt.name+", "+l.name, func(t *testing.T) {
				t.Parallel()

				err := irwrite.Encode(t.Context(), tt.w(), tt.doc(), l.layout)

				require.Error(t, err)
				assert.ErrorContains(t, err, tt.want)
				if tt.wantCause != nil {
					assert.ErrorIs(t, err, tt.wantCause)
					return
				}
				assert.NotContains(t, err.Error(), "write ir document")
			})
		}
	}
}

// TestEncode_ADestinationThatFillsIsAWriteFailure pins a destination that
// takes part of the encoding and refuses the rest. Whether the write it refuses
// is more of the document or the newline encode writes after it, the encoding
// ends there, and the failure is reported as refusing the bytes, with the
// destination's error behind it, and not as a document that would not
// marshal: the first reaches encode through json.MarshalWrite's error, the
// second does not.
func TestEncode_ADestinationThatFillsIsAWriteFailure(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// stopAt is how many bytes of a document n bytes long the destination
		// must hold before it refuses a write.
		stopAt func(n int) int
	}{
		{"the refused write is more of the document", func(int) int { return 1 }},
		{"the refused write is the newline", func(n int) int { return n }},
	}
	for _, tt := range tests {
		for _, l := range layouts {
			t.Run(tt.name+", "+l.name, func(t *testing.T) {
				t.Parallel()
				document := strings.TrimSuffix(string(written(t, manyTypesDoc(), l.layout)), "\n")
				stopAt := tt.stopAt(len(document))
				fillingWriterValue := &fillingWriter{stopAt: stopAt}

				err := irwrite.Encode(t.Context(), fillingWriterValue, manyTypesDoc(), l.layout)

				require.ErrorIs(t, err, errDisk)
				assert.EqualError(t, err, "write ir document: disk gone")
				assert.Equal(t, 1, fillingWriterValue.refusals, "no write starts once the destination has refused one")
				got := fillingWriterValue.buf.String()
				assert.True(t, strings.HasPrefix(document, got), "what was written is the document's start")
				assert.Equal(t, stopAt == len(document), got == document,
					"the destination holds the whole document only when it refuses nothing before the newline")
			})
		}
	}
}

// TestWriteDocument_RefusesNoWriter pins that a call handed no writer is an
// error, rather than a panic inside the write the encoding ends in.
func TestWriteDocument_RefusesNoWriter(t *testing.T) {
	t.Parallel()

	err := irwrite.WriteDocument(t.Context(), nil, orderedDoc(), irwrite.Compact)

	assert.EqualError(t, err, "irwrite: no writer to write to")
}

// TestWriteDocumentFile_RefusesAnEmptyPath pins that a call naming no file is
// refused before anything is created, rather than encoding the document into
// a temporary file in the working directory and failing at the rename.
func TestWriteDocumentFile_RefusesAnEmptyPath(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	err := irwrite.WriteDocumentFile(t.Context(), "", orderedDoc(), irwrite.Compact)

	assert.EqualError(t, err, "replace output: no path to replace")
	assert.Empty(t, entriesIn(t, dir))
}

// TestWriteDocument_ADoneContextWritesNothing pins that a write whose context
// has ended leaves the writer untouched, and says why.
func TestWriteDocument_ADoneContextWritesNothing(t *testing.T) {
	t.Parallel()
	for _, tt := range layouts {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			var w bytes.Buffer

			err := irwrite.WriteDocument(ctx, &w, manyTypesDoc(), tt.layout)

			require.ErrorIs(t, err, context.Canceled)
			assert.EqualError(t, err, "write ir document: context canceled")
			assert.Empty(t, w.String())
		})
	}
}

// TestWriteDocumentFile_ADoneContextLeavesTheDestination pins that a replace
// whose context has ended touches no file: an existing destination keeps its
// bytes, a missing one is not created, and no temporary file is left. It is
// refused before a temporary file is tried, so a directory that is not there
// goes unnoticed.
func TestWriteDocumentFile_ADoneContextLeavesTheDestination(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	dir := t.TempDir()
	dest := filepath.Join(dir, "ir.json")
	require.NoError(t, os.WriteFile(dest, []byte("PREVIOUS\n"), 0o644))

	for _, path := range []string{dest, filepath.Join(dir, "missing.json"), filepath.Join(dir, "no-dir", "ir.json")} {
		err := irwrite.WriteDocumentFile(ctx, path, manyTypesDoc(), irwrite.Compact)

		assert.EqualError(t, err, fmt.Sprintf("replace output %q: context canceled", path))
	}
	assert.Equal(t, "PREVIOUS\n", contentOf(t, dest))
	assert.Equal(t, []string{"ir.json"}, entriesIn(t, dir))
}

// TestEncode_StopsAtTheWriteAfterTheContextEnds pins how far an encoding goes
// once its context ends: any write under way finishes and no other starts,
// whether the next would have been the first, more of the document or its
// newline. A stop is placed by how much of the document the destination holds,
// not by which write brought it there: how many writes a document takes is the
// encoder's to decide, and one fresh from its pool splits a document
// differently from one it has used.
func TestEncode_StopsAtTheWriteAfterTheContextEnds(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// stopAt is how many bytes of a document n bytes long the destination
		// must hold for the context to end.
		stopAt func(n int) int
	}{
		{"the next write is the first", func(int) int { return 0 }},
		{"the next write is more of the document", func(int) int { return 1 }},
		{"the next write is the newline", func(n int) int { return n }},
	}
	for _, tt := range tests {
		for _, l := range layouts {
			t.Run(tt.name+", "+l.name, func(t *testing.T) {
				t.Parallel()
				document := strings.TrimSuffix(string(written(t, manyTypesDoc(), l.layout)), "\n")
				stopAt := tt.stopAt(len(document))
				ctx, cancellingWriter := newCancellingWriter(t, stopAt)

				err := irwrite.Encode(ctx, cancellingWriter, manyTypesDoc(), l.layout)

				require.ErrorIs(t, err, context.Canceled)
				assert.EqualError(t, err, "write ir document: context canceled")
				assert.Zero(t, cancellingWriter.late, "no write starts once the context has ended")
				got := cancellingWriter.buf.String()
				assert.True(t, strings.HasPrefix(document, got), "what was written is the document's start")
				assert.Equal(t, stopAt == len(document), got == document,
					"the destination holds the whole document only when the stop waits for all of it")
			})
		}
	}
}

// TestWriteDocumentFile_ADirectoryIsRefused pins that a directory at the
// destination, reached by its own name or through a symlink, is refused before
// anything is opened or created: renaming a file over it fails, and writing it
// is no stream. A symlink is judged by what it names, so it is kept, where a
// rename would replace it.
func TestWriteDocumentFile_ADirectoryIsRefused(t *testing.T) {
	t.Parallel()
	for _, viaLink := range []bool{false, true} {
		t.Run(fmt.Sprintf("through a symlink %t", viaLink), func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			target := filepath.Join(dir, "ir.json")
			require.NoError(t, os.Mkdir(target, 0o755))
			dest := target
			if viaLink {
				dest = filepath.Join(dir, "link")
				require.NoError(t, os.Symlink(target, dest))
			}
			before := entriesIn(t, dir)

			err := irwrite.WriteDocumentFile(t.Context(), dest, orderedDoc(), irwrite.Compact)

			assert.EqualError(t, err, fmt.Sprintf("output %q is a directory, which holds no document", dest))
			assert.ElementsMatch(t, before, entriesIn(t, dir), "no temporary file is left beside it")
			info, statErr := os.Lstat(dest)
			require.NoError(t, statErr)
			assert.Equal(t, viaLink, info.Mode()&fs.ModeSymlink != 0, "the name stays what it was")
			assert.Empty(t, entriesIn(t, target), "nothing is written into it")
		})
	}
}
