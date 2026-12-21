// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
	"github.com/dexpace/morphic/engine/artifacts"
)

// cancellingChunks is how many chunks a cancelling file serves before its
// end, enough that reading them all shows a read that did not stop.
const cancellingChunks = 1000

// cancellingVolume is a memory volume each of whose files, opened, cancels
// the run after its first chunk and then serves cancellingChunks more, as a
// stop arriving while a large file is read.
type cancellingVolume struct {
	*memoryVolume
	cancel context.CancelFunc
	reads  int
}

func (v *cancellingVolume) Open(string) (io.ReadCloser, error) {
	return io.NopCloser(&cancellingFile{volume: v}), nil
}

// cancellingFile is a file of a cancellingVolume.
type cancellingFile struct {
	volume *cancellingVolume
}

func (f *cancellingFile) Read(p []byte) (int, error) {
	f.volume.reads++
	if f.volume.reads == 1 {
		f.volume.cancel()
	}
	if f.volume.reads > cancellingChunks {
		return 0, io.EOF
	}
	return copy(p, "x"), nil
}

// TestPlan_StopsReadingAFileWithinAChunkOfACancel holds the stream a file is
// digested through, on planning and on applying's second read, to asking the
// context between chunks: a stop met while a file is read ends the run with
// context.Canceled after one more chunk at most.
func TestPlan_StopsReadingAFileWithinAChunkOfACancel(t *testing.T) {
	t.Parallel()
	held := generation(map[string]string{"a.go": "1"})

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	planning := &cancellingVolume{memoryVolume: newMemoryVolume(false).put("a.go", marked("0")), cancel: cancel}
	open := func(string) (artifacts.Volume, error) { return planning, nil }
	_, _, err := artifacts.PlanOn(ctx, open, root, held, inputs)
	require.ErrorIs(t, err, context.Canceled)
	assert.LessOrEqual(t, planning.reads, 2, "the read stops within a chunk of the cancel")

	memory := newMemoryVolume(false).put("a.go", marked("0")).put(manifest.FileName, manifestOf(t, map[string]string{"a.go": marked("0")}))
	plan := plannedOver(t, memory, map[string]string{"a.go": "1"})
	ctx, cancel = context.WithCancel(context.Background())
	t.Cleanup(cancel)
	applying := &cancellingVolume{memoryVolume: memory, cancel: cancel}
	err = artifacts.ApplyOn(ctx, func(string) (artifacts.Volume, error) { return applying, nil }, refuseToCreate, plan)
	require.ErrorIs(t, err, context.Canceled)
	assert.LessOrEqual(t, applying.reads, 2, "applying's second read stops within a chunk too")
}
