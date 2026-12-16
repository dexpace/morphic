// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package artifacts

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTemporaryNames_RefusesAPathNoTemporaryNameIsBuiltFor holds the
// assertion Plan's checked arguments leave unreached: a write at a path the
// manifest's grammar refuses has no temporary name, and none is invented.
func TestTemporaryNames_RefusesAPathNoTemporaryNameIsBuiltFor(t *testing.T) {
	t.Parallel()
	judged := &judgement{
		view: &snapshot{listings: map[string]listing{}}, fold: func(name string) string { return name },
		held: map[string]heldArtifact{}, listed: map[string]bool{},
	}
	names, err := temporaryNames(judged, []string{"../escape.go"})
	require.Error(t, err)
	assert.Nil(t, names)
}
