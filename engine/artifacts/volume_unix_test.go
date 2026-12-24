// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

//go:build unix

package artifacts_test

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/engine/artifacts"
	"github.com/dexpace/morphic/pathquote"
)

// makeFIFO makes a FIFO nobody writes to at path, and holds the test to never
// opening it, which would wait for a writer. One comes after 20 seconds, so a
// test that opens it fails rather than hangs.
func makeFIFO(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, syscall.Mkfifo(path, 0o600))
	opened := make(chan *os.File, 1)
	writer := time.AfterFunc(20*time.Second, func() {
		file, err := os.OpenFile(path, os.O_RDWR, 0)
		assert.NoError(t, err)
		opened <- file
	})
	t.Cleanup(func() {
		if !writer.Stop() {
			assert.NoError(t, (<-opened).Close())
			assert.Fail(t, "opening "+path+" waited for a writer")
		}
	})
}

// TestOpenRoot_OpensADirectoryAlone holds a root that is a FIFO, a socket, a
// device or a file, itself or through a symlink, to an error saying so without
// opening it: opening a FIFO waits for a writer, past any cancel. A path below
// one is refused by the system itself. Not parallel: the working directory it
// changes is the process's.
func TestOpenRoot_OpensADirectoryAlone(t *testing.T) {
	directory := t.TempDir()
	at := func(name string) string { return filepath.Join(directory, name) }
	makeFIFO(t, at("fifo"))
	// A socket's path is at most 103 bytes on macOS and 107 on Linux, which the
	// directory's own, TMPDIR and this test's name in it, can pass: the socket is
	// made by its name alone, from that directory.
	t.Chdir(directory)
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", "s")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, listener.Close()) })
	writeTree(t, directory, map[string]string{"file": "x"})
	require.NoError(t, os.Symlink("fifo", at("link-fifo")))
	require.NoError(t, os.Symlink("file", at("link-file")))

	held := generationHolding(map[string]string{"a.go": "1"})
	const refused, system = "the output root is not a directory", "open: not a directory"
	for root, want := range map[string]string{
		at("fifo"): refused, at("link-fifo"): refused, at("s"): refused, "/dev/null": refused,
		at("file"): refused, at("link-file"): refused, at("fifo/sub"): system, at("file/sub"): system,
	} {
		_, findings, planErr := artifacts.Plan(t.Context(), root, held, inputs)
		assert.EqualError(t, planErr, `plan "go" under `+pathquote.Quote(root)+": "+want)
		assert.Nil(t, findings)
	}

	absent := at("sdk")
	planned, _, err := artifacts.Plan(t.Context(), absent, held, inputs)
	require.NoError(t, err)
	makeFIFO(t, absent)
	assert.EqualError(t, artifacts.Apply(t.Context(), planned), `apply "go" under `+pathquote.Quote(absent)+": "+refused,
		"one put there since the plan")
}

// stubFIFOSwappingVolume is a disk volume that, as name is opened, puts in its
// place a FIFO a writer holds open, as a process racing a run could between
// the listing that judged a file there and the open.
type stubFIFOSwappingVolume struct {
	artifacts.Volume

	testingT   *testing.T
	root, name string
}

func (v *stubFIFOSwappingVolume) Open(name string) (io.ReadCloser, error) {
	if name == v.name {
		v.name = ""
		path := filepath.Join(v.root, name)
		require.NoError(v.testingT, os.Remove(path))
		require.NoError(v.testingT, syscall.Mkfifo(path, 0o600))
		writer, err := os.OpenFile(path, os.O_RDWR, 0)
		require.NoError(v.testingT, err)
		v.testingT.Cleanup(func() { assert.NoError(v.testingT, writer.Close()) })
	}
	return v.Volume.Open(name)
}

// TestPlan_OnDiskRefusesAFIFOSwappedInAtAListedFile holds planning to the
// file it reads being regular by the time it is opened: a FIFO a writer holds
// open, swapped in after the listing, is refused, where reading it would wait
// for bytes that never come.
func TestPlan_OnDiskRefusesAFIFOSwappedInAtAListedFile(t *testing.T) {
	t.Parallel()
	directory := t.TempDir()
	writeTree(t, directory, map[string]string{"a.go": "mine"})
	open := func(root string) (artifacts.Volume, error) {
		opened, err := artifacts.OpenRoot(root)
		if err != nil {
			return nil, err
		}
		return &stubFIFOSwappingVolume{Volume: opened, testingT: t, root: root, name: "a.go"}, nil
	}
	_, findings, err := artifacts.PlanOn(context.Background(), open, directory, generationHolding(map[string]string{"a.go": "1"}), inputs)
	require.ErrorContains(t, err, `"a.go": it is no regular file by the time it is read`)
	assert.Nil(t, findings)
}
