// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package load

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
)

// fakeReader answers every request with the bytes and error it holds, and
// records each request and the value its context carried under ctxKey.
type fakeReader struct {
	data []byte
	err  error

	mu   sync.Mutex
	reqs []compilers.DocumentRequest
	ctxs []any
}

// ctxKey keys the value a test hangs on the context it hands the compiler.
type ctxKey struct{}

// ReadDocument records req and answers it.
func (f *fakeReader) ReadDocument(ctx context.Context, req compilers.DocumentRequest) (compilers.DocumentRead, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reqs = append(f.reqs, req)
	f.ctxs = append(f.ctxs, ctx.Value(ctxKey{}))
	return compilers.DocumentRead{Data: f.data}, f.err
}

// seen returns the requests the reader has answered, in order.
func (f *fakeReader) seen() []compilers.DocumentRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]compilers.DocumentRequest(nil), f.reqs...)
}

// contexts returns what each request's context carried under ctxKey.
func (f *fakeReader) contexts() []any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]any(nil), f.ctxs...)
}

// externalOver returns an external reading through documentReader under opts.
func externalOver(opts Options, documentReader compilers.DocumentReader) *external {
	opts.Reader = documentReader
	return newExternal(opts, newExternalReads(sourceDocument{}, budget.Unbounded()), &aside{})
}

// TestExternal_FetchWithNoReaderIsRefusedUnread pins that a compile handed no
// reader reads nothing: a document asked for as a file or as a URL fails with
// the reason, and no tree is recorded for it.
func TestExternal_FetchWithNoReaderIsRefusedUnread(t *testing.T) {
	t.Parallel()
	const want = "external document %s refused: no reader was supplied to read it"
	tests := []struct {
		name string
		ask  func(ext *external) error
		key  string
	}{
		{"readAs", func(ext *external) error { return ext.readAs(t.Context(), "k", "k", "loc.yaml", "spec.yaml").err }, "k"},
		{"a file", func(ext *external) error { _, err := ext.document(t.Context(), "loc.yaml", "spec.yaml"); return err }, "loc.yaml"},
		{"a URL", func(ext *external) error {
			_, err := ext.document(t.Context(), "http://host/doc.yaml", "spec.yaml")
			return err
		}, "http://host/doc.yaml"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ext := externalOver(Options{}, nil)

			err := tc.ask(ext)

			require.Error(t, err)
			assert.Equal(t, fmt.Sprintf(want, tc.key), err.Error())
			_, recorded := ext.read.preparedFor(tc.key)
			assert.False(t, recorded, "nothing is recorded for a document nothing read")
		})
	}
}

// TestExternal_ReadFailureMapsTheReadersSentinels pins how the compile reports
// what a reader refused: its own two sentinels, found through any wrapping,
// become the refusal that names the budget, the directory a path lies outside
// of, or the network a confined read does not reach, and any other error
// reaches the binder as the reader spoke it, neither wrapped nor reworded.
func TestExternal_ReadFailureMapsTheReadersSentinels(t *testing.T) {
	t.Parallel()
	const (
		tooLarge = "external document %s refused: it is past the 16-byte budget"
		outside  = `external document %s refused: it lies outside the source's directory "/srv/specs", ` +
			"which a read leaves only when external references are allowed"
		network = "external document %s refused: it is on the network, " +
			"which a read reaches only when external references are allowed; a ref-map option maps its URL to a location"
	)
	const url = "http://host/a.yaml"
	tests := []struct {
		name string
		key  string
		err  error
		want string // "" means err itself, passed through
	}{
		{"too large", "k", compilers.ErrDocumentTooLarge, fmt.Sprintf(tooLarge, "k")},
		{"too large, wrapped", "k", fmt.Errorf("read k: %w of 16 bytes", compilers.ErrDocumentTooLarge), fmt.Sprintf(tooLarge, "k")},
		{"too large, a URL", url, compilers.ErrDocumentTooLarge, fmt.Sprintf(tooLarge, url)},
		{"a path outside", "k", compilers.ErrOutsideRootDir, fmt.Sprintf(outside, "k")},
		{"a path outside, wrapped", "k", fmt.Errorf("read k: %w %q", compilers.ErrOutsideRootDir, "/srv/specs"), fmt.Sprintf(outside, "k")},
		{"a URL outside", url, compilers.ErrOutsideRootDir, fmt.Sprintf(network, url)},
		{"a URL outside, wrapped", url, fmt.Errorf("read %s: %w", url, compilers.ErrOutsideRootDir), fmt.Sprintf(network, url)},
		{"another failure", "k", errors.New("the disk is on fire"), ""},
		{"a missing file", "k", fmt.Errorf("read k: %w", fs.ErrNotExist), ""},
		{"another failure at a URL", url, errors.New("the network is on fire"), ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			opts := Options{RootDir: "/srv/specs", MaxSourceBytes: budget.AtMost(16)}
			ext := externalOver(opts, &fakeReader{err: tc.err})

			got := ext.fetch(t.Context(), tc.key, tc.key, tc.key, compilers.AddressSpaceUnset).err

			require.Error(t, got)
			if tc.want == "" {
				assert.Same(t, tc.err, got, "the reader's error, passed through as it is")
			} else {
				assert.Equal(t, tc.want, got.Error())
			}
			_, recorded := ext.read.preparedFor(tc.key)
			assert.False(t, recorded, "nothing is recorded for a document the reader refused")
		})
	}
}

// TestExternal_FetchRefusesBytesPastTheBudgetAReaderReturned pins the backstop:
// a reader that breaks its contract and returns more than the byte budget is
// refused as one that reported the document too large would be, and the budget
// is exact, since a document of exactly that size is prepared. Without it, one
// reader could lift a budget the compile set.
func TestExternal_FetchRefusesBytesPastTheBudgetAReaderReturned(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		size   int
		limit  budget.Limit
		refuse bool
	}{
		{"one byte past", 17, budget.AtMost(16), true},
		{"far past", 4096, budget.AtMost(16), true},
		{"exactly the budget", 16, budget.AtMost(16), false},
		{"under the budget", 8, budget.AtMost(16), false},
		{"no budget", 4096, budget.Unbounded(), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			body := []byte("a: " + strings.Repeat("x", tc.size-len("a: ")-1) + "\n")
			require.Len(t, body, tc.size)
			ext := externalOver(Options{MaxSourceBytes: tc.limit}, &fakeReader{data: body})

			got := ext.fetch(t.Context(), "k", "k", "k", compilers.AddressSpaceUnset)

			_, cached := ext.read.preparedFor("k")
			if tc.refuse {
				require.Error(t, got.err)
				assert.Equal(t, "external document k refused: it is past the 16-byte budget", got.err.Error())
				assert.False(t, cached, "bytes past the budget are never prepared")
				return
			}
			require.NoError(t, got.err)
			assert.Equal(t, body, ext.read.data["k"])
			assert.True(t, cached, "bytes within the budget are prepared")
		})
	}
}

// TestExternal_ReadsAskTheReaderForTheCompilesBounds pins what each door sends
// the reader: the document as that door names it — a file's path cleaned, a
// URL as net/url spells it — with the compile's confinement and byte budget,
// and the context the read runs under. An unconfined compile sends no
// directory. These are the bounds the reader enforces, so a request that
// dropped one would lift it silently.
func TestExternal_ReadsAskTheReaderForTheCompilesBounds(t *testing.T) {
	t.Parallel()
	type door struct {
		name string
		ask  func(ctx context.Context, ext *external)
		want string
	}
	doors := []door{
		{"fetch", func(ctx context.Context, ext *external) {
			ext.fetch(ctx, "k", "k", "dir/./a.yaml", compilers.AddressSpaceUnset)
		}, "dir/./a.yaml"},
		{"a file", func(ctx context.Context, ext *external) { _, _ = ext.document(ctx, "dir/../b/./a.yaml", "spec.yaml") }, "b/a.yaml"},
		{"a URL", func(ctx context.Context, ext *external) {
			_, _ = ext.document(ctx, "http://host:80/a.yaml?v=1", "spec.yaml")
		}, "http://host:80/a.yaml?v=1"},
	}
	for _, door := range doors {
		for _, within := range []string{"/srv/specs", ""} {
			t.Run(fmt.Sprintf("%s within %q", door.name, within), func(t *testing.T) {
				t.Parallel()
				ctx := context.WithValue(t.Context(), ctxKey{}, "the read's context")
				fake := &fakeReader{err: errors.New("stop")}
				ext := externalOver(Options{RootDir: within, MaxSourceBytes: budget.AtMost(123)}, fake)

				door.ask(ctx, ext)

				want := []compilers.DocumentRequest{{Location: door.want, RootDir: within, Limit: 123}}
				assert.Empty(t, cmp.Diff(want, fake.seen()))
				assert.Equal(t, []any{"the read's context"}, fake.contexts(), "the read runs under the caller's context")
			})
		}
	}
}

// TestExternal_DocumentKeepsAnEmptyNameAnError pins that cleaning a name does
// not turn the empty one, which names no file, into the current directory: the
// reader is asked for the empty location, not for ".".
func TestExternal_DocumentKeepsAnEmptyNameAnError(t *testing.T) {
	t.Parallel()
	fake := &fakeReader{err: fs.ErrNotExist}
	ext := externalOver(Options{}, fake)

	_, err := ext.document(t.Context(), "", "spec.yaml")

	assert.ErrorIs(t, err, fs.ErrNotExist, "no file, passed through from the reader")
	assert.Empty(t, cmp.Diff([]compilers.DocumentRequest{{Location: ""}}, fake.seen()))
}

// TestExternal_DocumentServesWhatTheReaderReturned pins the success path with
// no disk in it: the tree prepared from the bytes a reader returns is what the
// binder reads, recorded under the name it was asked for by.
func TestExternal_DocumentServesWhatTheReaderReturned(t *testing.T) {
	t.Parallel()
	fake := &fakeReader{data: []byte("a: 1\n")}
	ext := externalOver(Options{}, fake)

	tree, err := ext.document(t.Context(), "virtual/a.yaml", "spec.yaml")
	require.NoError(t, err)

	assert.Equal(t, "a", yamltree.DocumentRoot(tree).Content[0].Value)
	recorded, ok := ext.read.preparedFor("virtual/a.yaml")
	require.True(t, ok)
	assert.Same(t, tree, recorded)
}

// TestExternal_AReadRefusesByHowItIsNamed pins that a read refuses no key by
// its spelling: a file URI, confined or not, a path that reads like a URL and
// a relative path are each read. A refusal by how the $ref spells its document
// part is the binder's (reftable.Config.Refuse, refusedByName), made before it
// asks, so it depends on no order of reading (GitHub #1886).
func TestExternal_AReadRefusesByHowItIsNamed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, key, within string }{
		{"a file URI", "file:///r/a.yaml", "/r"},
		{"a file URI in capitals", "FILE:///r/a.yaml", "/r"},
		{"a joined path that reads like a URL", "foo:b.yaml", "/r"},
		{"an absolute key", "/r/a.yaml", "/r"},
		{"a relative path", "a.yaml", "/r"},
		{"a file URI, unconfined", "file:///r/a.yaml", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fake := &fakeReader{data: []byte("X: {}\n")}
			ext := externalOver(Options{RootDir: tc.within}, fake)

			a := ext.readAs(t.Context(), tc.key, tc.key, tc.key, "spec.yaml")

			require.NoError(t, a.err)
			assert.Equal(t, "X: {}\n", string(ext.read.data[a.prepared]))
		})
	}
}

// TestDirectoryNamed_SaysTheWorkingDirectory pins how a refusal names the
// source's directory: quoted, and as the working directory where the source
// was named by a bare file name, whose directory is ".".
func TestDirectoryNamed_SaysTheWorkingDirectory(t *testing.T) {
	t.Parallel()
	assert.Equal(t, `"/srv/specs"`, directoryNamed("/srv/specs"))
	assert.Equal(t, `".."`, directoryNamed(".."))
	assert.Equal(t, "(the working directory)", directoryNamed("."))
}

// TestRefusedByName_JudgesADocumentPartByItsSpelling pins what a read refuses
// by a $ref's spelling alone. Confined, an absolute file path and a file URI
// are refused wherever they point, unless they name the source. In either
// mode, a URL whose
// scheme is none of http, https and file is. A relative path, a colon past a
// dot segment among them, is not, and with no reader nothing is.
func TestRefusedByName_JudgesADocumentPartByItsSpelling(t *testing.T) {
	t.Parallel()
	const absolute, scheme = "the $ref names it by an absolute path", "it is named by a URL with the scheme"
	const fileURI = "it is named by a file URI, which a read follows only when external references are allowed"
	for _, tc := range []struct {
		uri                string
		confined, anywhere string
	}{
		{"/r/a.yaml", absolute, ""}, {"/elsewhere/a.yaml", absolute, ""}, {"/r/x/../a.yaml", absolute, ""},
		{"/r/root.yaml", "", ""}, {"/r/./root.yaml", "", ""},
		{"foo:b.yaml", scheme + ` "foo"`, scheme + ` "foo"`},
		{"X-Morphic-Refused:%2Fr%2Fa.yaml", scheme + ` "x-morphic-refused"`, scheme + ` "x-morphic-refused"`},
		{"a.yaml", "", ""}, {"../a.yaml", "", ""}, {"./foo:b.yaml", "", ""},
		{"https://h.test/a.yaml", "", ""}, {"http://h.test/a.yaml", "", ""},
		{"file:///r/a.yaml", fileURI, ""}, {"FILE:///elsewhere/a.yaml", fileURI, ""},
		{"file:///r/root.yaml", "", ""}, {"file:///r/./root.yaml", "", ""},
	} {
		for _, run := range []struct {
			within, want string
		}{{"/r", tc.confined}, {"", tc.anywhere}} {
			err := refusedByName(Options{RootDir: run.within, Reader: &fakeReader{}}, "/r/root.yaml", nil)(tc.uri)
			if run.want == "" {
				assert.NoError(t, err, "%s within %q", tc.uri, run.within)
				continue
			}
			require.Error(t, err, "%s within %q", tc.uri, run.within)
			assert.Contains(t, err.Error(), run.want, "%s within %q", tc.uri, run.within)
		}
	}
	confined := Options{RootDir: "/r", Reader: &fakeReader{}}
	assert.Error(t, refusedByName(confined, "", nil)("/r/root.yaml"), "a source with no path is named by none")
	assert.Nil(t, refusedByName(Options{RootDir: "/r"}, "/r/root.yaml", nil), "no reader reads nothing")
}
