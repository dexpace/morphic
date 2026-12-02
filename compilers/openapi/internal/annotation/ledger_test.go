// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/internal/decls"
)

// allKeptKeywordSourceKinds is the closed kind set of
// annotation.KeptKeywordSource. Adding a kind without updating this list fails
// TestKeptKeywordSource_HandWrittenListsAreComplete.
var allKeptKeywordSourceKinds = []annotation.KeptKeywordSourceKind{
	annotation.KindKeptByReader, annotation.KindKeptByBuild, annotation.KindKeptByFold, annotation.KindConsumedIntoNode,
}

// allKeptKeywordSources names the sum's members as concrete types, so a type
// that stops satisfying annotation.KeptKeywordSource fails to compile here.
var allKeptKeywordSources = []annotation.KeptKeywordSource{
	annotation.KeptByReader{}, annotation.KeptByBuild{}, annotation.KeptByFold{}, annotation.ConsumedIntoNode{},
}

// TestKeptKeywordSource_KindDispatchIsComplete pins one member per kind: each
// kind is the Kind of exactly one member, so a switch over the kinds reaches
// every member.
func TestKeptKeywordSource_KindDispatchIsComplete(t *testing.T) {
	t.Parallel()
	byKind := map[annotation.KeptKeywordSourceKind]string{}
	for _, source := range allKeptKeywordSources {
		member := reflect.TypeOf(source).Name()
		assert.NotContains(t, byKind, source.Kind(), "%s shares its kind with %s", member, byKind[source.Kind()])
		byKind[source.Kind()] = member
	}
	for _, kind := range allKeptKeywordSourceKinds {
		assert.Contains(t, byKind, kind, "no member reports %q", kind)
	}
	assert.Len(t, byKind, len(allKeptKeywordSourceKinds), "a member reports a kind the list does not name")
}

// TestKeptKeywordSource_HandWrittenListsAreComplete holds both lists above to
// what the package declares: every KeptKeywordSourceKind constant, and every
// type declaring the sum's marker method. A member or a kind left out of a
// list is one the dispatch test never sees.
func TestKeptKeywordSource_HandWrittenListsAreComplete(t *testing.T) {
	t.Parallel()
	pkg, err := decls.Load("github.com/dexpace/morphic/compilers/openapi/internal/annotation")
	require.NoError(t, err)

	consts, err := pkg.StringConsts("KeptKeywordSourceKind")
	require.NoError(t, err)
	declared := make([]string, 0, len(consts))
	for _, declaredConst := range consts {
		declared = append(declared, declaredConst.Value)
	}
	listed := make([]string, 0, len(allKeptKeywordSourceKinds))
	for _, kind := range allKeptKeywordSourceKinds {
		listed = append(listed, string(kind))
	}
	slices.Sort(declared)
	slices.Sort(listed)
	assert.Empty(t, cmp.Diff(declared, listed), "allKeptKeywordSourceKinds names every declared kind once (-declared +listed)")

	named := make([]string, 0, len(allKeptKeywordSources))
	for _, source := range allKeptKeywordSources {
		named = append(named, reflect.TypeOf(source).Name())
	}
	slices.Sort(named)
	assert.Empty(t, cmp.Diff(pkg.TypesDeclaring("keptKeywordSource"), named),
		"allKeptKeywordSources names every type declaring the marker once (-declared +listed)")
}
