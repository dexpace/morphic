// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package docloader_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/engine/docloader"
)

// recordingReader answers every request with "under" and records it, taking the
// place of the reader beneath an Overlay. Each test reads through its own, in
// turn.
type recordingReader struct {
	reqs []compilers.DocumentRequest
}

func (r *recordingReader) ReadDocument(_ context.Context, req compilers.DocumentRequest) (compilers.DocumentRead, error) {
	r.reqs = append(r.reqs, req)
	return compilers.DocumentRead{Data: []byte("under")}, nil
}

// TestOverlay_ReadsWhatMemoryHoldsAndTheRestFromDisk pins the default Fallback: a
// document Memory holds is served from memory though a file of other content
// sits at its path, named as Memory names it, with or without dot segments or
// as a file URI, while one it does not hold is read from disk, and one neither
// holds is missing as Default reports it.
func TestOverlay_ReadsWhatMemoryHoldsAndTheRestFromDisk(t *testing.T) {
	t.Parallel()
	root := docloader.ResolvedDir(t)
	spec := writeFile(t, root, "specs/spec.yaml", "on disk")
	writeFile(t, root, "specs/common.yaml", "common")
	layered := docloader.Overlay{Memory: newMemory(t, []compilers.Source{{Path: spec, Data: []byte("held")}})}
	tests := []struct {
		name, location string
		want           string
	}{
		{"the held path", spec, "held"},
		{"the held path with dot segments", filepath.Join(root, "specs", ".", "spec.yaml"), "held"},
		{"the held path as a file URI", fileURI(spec), "held"},
		{"a document beside it", filepath.Join(root, "specs", "common.yaml"), "common"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, err := layered.ReadDocument(t.Context(), compilers.DocumentRequest{Location: tc.location})

			require.NoError(t, err)
			assert.Equal(t, tc.want, string(got.Data))
		})
	}

	got, err := layered.ReadDocument(t.Context(), compilers.DocumentRequest{Location: filepath.Join(root, "missing.yaml")})
	require.ErrorIs(t, err, fs.ErrNotExist)
	assert.Nil(t, got.Data)
}

// TestOverlay_EachRequestIsJudgedByTheReaderServingIt pins that holding is
// decided before confinement and limit: a held document is confined and
// limited as Memory judges it, and Fallback never sees the request, while a
// document Memory does not hold reaches Fallback as it was made, confinement and
// limit included, though Memory's lexical test would refuse it.
func TestOverlay_EachRequestIsJudgedByTheReaderServingIt(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		req       compilers.DocumentRequest
		want      string
		wantIs    error
		wantUnder bool
	}{
		{name: "a held document inside", req: compilers.DocumentRequest{Location: "specs/a.yaml", RootDir: "specs"},
			want: "alpha"},
		{name: "a held document outside", req: compilers.DocumentRequest{Location: "specs/a.yaml", RootDir: "other"},
			wantIs: compilers.ErrOutsideRootDir},
		{name: "a held document past the limit", req: compilers.DocumentRequest{Location: "specs/a.yaml", Limit: 2},
			wantIs: compilers.ErrDocumentTooLarge},
		{name: "another document outside", req: compilers.DocumentRequest{Location: "other/b.yaml", RootDir: "specs"},
			want: "under", wantUnder: true},
		{name: "another document past the limit", req: compilers.DocumentRequest{Location: "other/b.yaml", Limit: 2},
			want: "under", wantUnder: true},
		{name: "a URL held nowhere", req: compilers.DocumentRequest{Location: "https://example.com/c.yaml"},
			want: "under", wantUnder: true},
		{name: "a location no source can be named by", req: compilers.DocumentRequest{Location: "file:a.yaml"},
			want: "under", wantUnder: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			under := &recordingReader{}
			layered := docloader.Overlay{Memory: newMemory(t, memorySources()[:1]), Fallback: under}

			got, err := layered.ReadDocument(t.Context(), tc.req)

			if tc.wantIs != nil {
				require.ErrorIs(t, err, tc.wantIs)
				assert.Nil(t, got.Data)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tc.want, string(got.Data))
			}
			var want []compilers.DocumentRequest
			if tc.wantUnder {
				want = []compilers.DocumentRequest{tc.req}
			}
			assert.Equal(t, want, under.reqs)
		})
	}
}

// TestOverlay_NilMemoryHoldsNothing pins the zero Memory: every request reaches
// Fallback, a request for a path no source could have named among them.
func TestOverlay_NilMemoryHoldsNothing(t *testing.T) {
	t.Parallel()
	under := &recordingReader{}
	layered := docloader.Overlay{Fallback: under}

	for _, location := range []string{"specs/a.yaml", "file:a.yaml", ""} {
		got, err := layered.ReadDocument(t.Context(), compilers.DocumentRequest{Location: location})
		require.NoError(t, err, location)
		assert.Equal(t, "under", string(got.Data), location)
	}
	assert.Len(t, under.reqs, 3)
}

// TestOverlay_ACancelledContextStopsEitherRead pins that a cancelled context
// stops a read whichever reader would serve it, so holding the spec does not
// let its read outlive the run.
func TestOverlay_ACancelledContextStopsEitherRead(t *testing.T) {
	t.Parallel()
	root := docloader.ResolvedDir(t)
	beside := writeFile(t, root, "beside.yaml", "beside")
	layered := docloader.Overlay{Memory: newMemory(t, memorySources()[:1])}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	for _, location := range []string{"specs/a.yaml", beside} {
		got, err := layered.ReadDocument(ctx, compilers.DocumentRequest{Location: location})
		require.ErrorIs(t, err, context.Canceled, location)
		assert.Nil(t, got.Data, location)
	}
}

// TestOverlay_LocatesADirectoryAsTheReaderBeneath pins where an Overlay places
// a directory: as Default does, through its links, for a nil Fallback, as a
// Fallback placing directories does, and as spelled for one placing none, since
// every document Memory does not hold is read there. Default keeps a directory
// whose links do not resolve, a missing one among them, as spelled.
func TestOverlay_LocatesADirectoryAsTheReaderBeneath(t *testing.T) {
	t.Parallel()
	target, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(target, link))
	missing := filepath.Join(link, "missing")

	assert.Equal(t, target, docloader.Default{}.LocateDirectory(link))
	assert.Equal(t, missing, docloader.Default{}.LocateDirectory(missing))
	assert.Equal(t, target, docloader.Overlay{}.LocateDirectory(link), "a nil Fallback reads through Default")
	assert.Equal(t, target, docloader.Overlay{Fallback: docloader.Default{}}.LocateDirectory(link))
	assert.Equal(t, link, docloader.Overlay{Fallback: &recordingReader{}}.LocateDirectory(link),
		"a Fallback placing none leaves it as spelled")
}
