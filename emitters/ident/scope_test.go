// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ident_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/emitters/ident"
)

func TestNewScope_Refuses(t *testing.T) {
	t.Parallel()
	for _, policy := range []ident.ReservedPolicy{ident.EscapeUnderscore, ident.SuffixNumeric} {
		for _, comparison := range []ident.Comparison{0, ident.Folded + 1, 99} {
			_, err := ident.NewScope(comparison, nil, policy)
			assert.ErrorIs(t, err, ident.ErrInvalidScope, "comparison %d, policy %d", comparison, policy)
		}
		_, err := ident.NewScope(ident.Exact, []string{"ok", ""}, policy)
		assert.ErrorIs(t, err, ident.ErrInvalidScope, "an empty reserved name, policy %d", policy)
	}
	for _, policy := range []ident.ReservedPolicy{0, ident.SuffixNumeric + 1, 99} {
		_, err := ident.NewScope(ident.Exact, nil, policy)
		assert.ErrorIs(t, err, ident.ErrInvalidScope, "policy %d", policy)
	}
}

func TestScope_IsReserved(t *testing.T) {
	t.Parallel()
	assert.True(t, scopeOf(t, ident.Exact, "shared").IsReserved("shared"))
	assert.False(t, scopeOf(t, ident.Exact, "shared").IsReserved("Shared"))
	assert.True(t, scopeOf(t, ident.Folded, "shared").IsReserved("SHARED"))
	assert.True(t, scopeOf(t, ident.Folded, "straße").IsReserved("STRASSE"))
	assert.False(t, ident.Scope{}.IsReserved("shared"), "the zero scope reserves nothing")
}
