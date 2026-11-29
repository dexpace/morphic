// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
)

// TestDialectKeyword_IsMembership holds the predicate a reader outside the
// package asks in place of searching the list: the dialect's keywords are
// members, and another keyword is not.
func TestDialectKeyword_IsMembership(t *testing.T) {
	t.Parallel()
	for keyword, want := range map[string]bool{
		"$id": true, "$schema": true, "$vocabulary": true,
		"$comment": false, "id": false, "": false,
	} {
		assert.Equal(t, want, annotation.DialectKeyword(keyword), "%q", keyword)
	}
}

// TestDecidedKeyword_IsMembership holds the predicate that replaced the
// exported list: the keywords another reader decides are members, and the
// dialect's own and an unknown keyword are not.
func TestDecidedKeyword_IsMembership(t *testing.T) {
	t.Parallel()
	for keyword, want := range map[string]bool{
		"$comment":       true,
		"$dynamicAnchor": true,
		"$dynamicRef":    true,
		"$id":            false,
		"$schema":        false,
		"bogus":          false,
		"":               false,
	} {
		assert.Equal(t, want, annotation.DecidedKeyword(keyword), "%q", keyword)
	}
	assert.ElementsMatch(t, []string{"$comment", "$dynamicAnchor", "$dynamicRef"}, annotation.DecidedKeywordList())
}
