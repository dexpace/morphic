// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ctxtest_test

import (
	"testing"

	"github.com/dexpace/morphic/internal/leakcheck"
)

// TestMain runs this package's tests through leakcheck.Main.
// TestMostAllocatedAfterRefusal_RunsNoCollectionInARefusedRun starts a
// goroutine to allocate beside the helper.
func TestMain(m *testing.M) {
	leakcheck.Main(m)
}
