// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/emitters/naming"
)

func TestNewScope_Refuses(t *testing.T) {
	t.Parallel()
	for _, build := range []func(naming.Comparison, []string) (naming.Scope, error){naming.NewScope, naming.NewScopeSuffixingReserved} {
		for _, comparison := range []naming.Comparison{0, naming.Folded + 1, 99} {
			_, err := build(comparison, nil)
			assert.ErrorIs(t, err, naming.ErrScope, "comparison %d", comparison)
		}
		_, err := build(naming.Exact, []string{"ok", ""})
		assert.ErrorIs(t, err, naming.ErrScope, "an empty reserved name")
	}
}

func TestScope_Reserves(t *testing.T) {
	t.Parallel()
	assert.True(t, scopeOf(t, naming.Exact, "shared").Reserves("shared"))
	assert.False(t, scopeOf(t, naming.Exact, "shared").Reserves("Shared"))
	assert.True(t, scopeOf(t, naming.Folded, "shared").Reserves("SHARED"))
	assert.True(t, scopeOf(t, naming.Folded, "straße").Reserves("STRASSE"))
	assert.False(t, naming.Scope{}.Reserves("shared"), "the zero scope reserves nothing")
}
