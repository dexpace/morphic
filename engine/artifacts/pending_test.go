// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/manifest"
)

// TestPlan_RecordsAPendingManifestNoCutGrows holds the pending manifest of
// a root cut once its pending manifest landed, again and again, to what can
// stand after the cut: per path the digest read there and the one written,
// and per file at most the temporary names a cut left standing and the one
// picked, however many runs were cut, the generation's bytes moving each run
// or not. The run then finished heals the root.
func TestPlan_RecordsAPendingManifestNoCutGrows(t *testing.T) {
	t.Parallel()
	const files, runs = 12, 10
	for _, moving := range []bool{false, true} {
		for _, kind := range volumes {
			name := fmt.Sprintf("%s, bytes moving %v", kind.name, moving)
			memory := newFakeMemoryVolume(kind.joins)
			held := func(run int) map[string]string {
				content := "1"
				if moving {
					content = fmt.Sprint(run)
				}
				generated := make(map[string]string, files)
				for number := range files {
					generated[fmt.Sprintf("d%d/f%02d.go", number%2, number)] = content
				}
				return generated
			}
			for run := range runs {
				plan := plannedOver(t, memory, held(run))
				memory.cut = memory.operations + 3 + run%2
				require.ErrorIs(t, applyOn(context.Background(), memory, plan), errCut, name)
				require.True(t, memory.pendingLanded, name)
				memory.pendingLanded = false
			}
			pending, err := manifest.DecodePending(memory.entries[manifest.PendingName].content)
			require.NoError(t, err, name)
			assert.LessOrEqual(t, len(pending.TemporaryFiles), 2*(files+1), name)
			for listedPath, digests := range pending.Known {
				assert.LessOrEqual(t, len(digests), 2, "%s: %s", name, listedPath)
			}

			memory.cut = 0
			require.NoError(t, applyOn(context.Background(), memory, plannedOver(t, memory, held(runs))), name)
			_, err = memory.resolve(manifest.PendingName)
			require.Error(t, err, "%s: the finished run heals the root", name)
			assert.Len(t, manifestFiles(t, memory.entries[manifest.FileName].content), files, name)
		}
	}
}
