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
