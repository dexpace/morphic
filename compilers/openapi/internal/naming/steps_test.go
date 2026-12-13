// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package naming_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/naming"
)

// TestNamer_SyntheticTypeAndAllOfStepsPreserveEnclosingHint pins that synthetic
// type/-/<index> and allOf/-/<index> pointer steps keep their enclosing hint
// rather than producing bare-digit hints, and preserve branch titles beneath
// flattened allOf entries.
func TestNamer_SyntheticTypeAndAllOfStepsPreserveEnclosingHint(t *testing.T) {
	t.Parallel()
	const spec = head + `components:
  schemas:
    SplitAll:
      properties: {a: {type: string}}
      oneOf:
        - title: BranchTitle
          type: [object, array, string]
          properties: {b: {type: integer}}
          items: {type: string}
        - type: [object, string]
          properties: {c: {type: boolean}}
    SplitAllEntry:
      properties: {a: {type: string}}
      allOf:
        - oneOf:
            - title: BranchTitle
              type: [object, array, string]
              properties: {b: {type: integer}}
              items: {type: string}
            - type: [object, string]
              properties: {c: {type: boolean}}
    NestedAllOfEntry:
      properties: {a: {type: string}}
      allOf:
        - allOf:
            - oneOf:
                - title: DeepTitle
                  type: [object, string]
                  properties: {d: {type: integer}}
`
	statements := table(t, spec, nil)
	withTitles := naming.New(statements, true)
	withoutTitles := naming.New(statements, false)

	for _, pointer := range []string{
		"/components/schemas/SplitAll/oneOf/0/type/-/0",
		"/components/schemas/SplitAll/oneOf/0/type/-/1",
		"/components/schemas/SplitAll/oneOf/0/type/-/2",
		"/components/schemas/SplitAllEntry/allOf/-/0/oneOf/0/type/-/0",
		"/components/schemas/SplitAllEntry/allOf/-/0/oneOf/0/type/-/1",
		"/components/schemas/SplitAllEntry/allOf/-/0/oneOf/0/type/-/2",
	} {
		assert.Equal(t, "branch_title", withTitles.At(documentPointerAt(pointer)), pointer)
		assert.Equal(t, "variant_0", withoutTitles.At(documentPointerAt(pointer)), pointer)
	}

	assert.Equal(t, "variant_1", withTitles.At(documentPointerAt("/components/schemas/SplitAll/oneOf/1/type/-/0")))
	assert.Equal(t, "variant_1", withTitles.At(documentPointerAt("/components/schemas/SplitAllEntry/allOf/-/0/oneOf/1/type/-/0")))
	assert.Equal(t, "deep_title", withTitles.At(documentPointerAt("/components/schemas/NestedAllOfEntry/allOf/-/0/allOf/-/0/oneOf/0/type/-/0")))
	assert.Equal(t, "SplitAllEntry", naming.New(nil, false).At(documentPointerAt("/components/schemas/SplitAllEntry/allOf/-/0")))
}
