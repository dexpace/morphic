// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes_test

import (
	"go/types"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/passes"
)

// TestReusedMaps_AreEmptiedThroughReusedMapAlone holds every map the pass
// empties for another collection to scratchmap.Map, whose limit bounds what
// emptying costs: a bare clear of a map kept across collections makes one huge
// collection tax every later one, and a delete from one leaves it as large as
// it grew, which the map's limit cannot see.
func TestReusedMaps_AreEmptiedThroughReusedMapAlone(t *testing.T) {
	t.Parallel()
	loadedPackage, err := decls.Load(reflect.TypeFor[passes.Validator]().PkgPath())
	require.NoError(t, err)
	assert.Empty(t, loadedPackage.FuncsUsing(types.Universe.Lookup("clear")), "a map is cleared through scratchmap.Map alone")
	assert.Empty(t, loadedPackage.FuncsUsing(types.Universe.Lookup("delete")), "no check deletes from a map it reads again")
}
