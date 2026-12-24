// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

//go:build unix

package artifacts_test

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/engine/artifacts"
)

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
