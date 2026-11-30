// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
)

// TestRefConjunction_AUnionBesideARefToTheTopTypeStandsAtThePosition holds
// the four spellings of a union beside a $ref to a schema admitting every
// kind to one document, the union the node the position owns
// (docs/compilers/openapi.md#allof-refinement).
func TestRefConjunction_AUnionBesideARefToTheTopTypeStandsAtThePosition(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"T: {}", "T: true", "T: {properties: {a: {type: string}}}"} {
		requireOneDocument(t, conjSites, target, "oneOf: [{type: string}, {type: integer}]", "")
	}
}

// TestRefConjunction_AValueSetBesideAFailedRefLowersAsBesideItsRef holds an
// enum beside a $ref naming no schema to one document in each spelling but an
// entry writing both, which is read whole: on an entry of its own next to the
// $ref, beside the $ref or beside the allOf, the value set is elected by its
// keyword before any read, so the position is the enum keeping the $ref
// (docs/compilers/openapi.md#allof-refinement).
func TestRefConjunction_AValueSetBesideAFailedRefLowersAsBesideItsRef(t *testing.T) {
	t.Parallel()
	const target, k = "Other: {type: string}", "enum: [a]"
	spellings := fourSpellings(k)
	for _, site := range conjSites {
		want := writtenAnyway(t, site, target, spellings["beside the $ref"])
		for _, name := range []string{"beside an allOf", "on an entry next"} {
			got := writtenAnyway(t, site, target, spellings[name])
			assert.Empty(t, cmp.Diff(want, got, cmp.AllowUnexported(entryWritten{})), "%s, %s", site.name, name)
		}
	}
}
