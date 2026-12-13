// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/ir/irtest"
)

// TestNamespaces_DeclaredAreExactlyWhatTheCorpusUses holds the compiler's
// declared vocabulary to the namespaces its IDs really live in, in the direction
// irverify cannot see. A namespace used and not declared is irverify's to report
// on every document; one declared and never used is a loophole that would admit
// a glued path spelled the same, and nothing else notices it.
//
// The corpus is every committed spec, compiled under each grouping strategy,
// because the path-prefix and extension groups exist only under their own and
// a vocabulary listing them would otherwise look unused.
func TestNamespaces_DeclaredAreExactlyWhatTheCorpusUses(t *testing.T) {
	t.Parallel()
	specs, err := filepath.Glob("../../../testdata/*/openapi/*.yaml")
	require.NoError(t, err)
	require.NotEmpty(t, specs, "the corpus must exist, or this test holds nothing to anything")

	const shards = 8
	type shardResult struct {
		declared map[string][]string
		used     map[string][]string
	}
	results := make([]shardResult, shards)
	t.Run("shards", func(t *testing.T) {
		for shard := range shards {
			t.Run(fmt.Sprintf("%d", shard), func(t *testing.T) {
				t.Parallel()
				localUsed := map[string][]string{}
				var localDeclared map[string][]string
				for i := shard; i < len(specs); i += shards {
					spec := specs[i]
					data, err := os.ReadFile(spec)
					require.NoError(t, err)
					for _, grouping := range []openapi.GroupingStrategy{
						openapi.GroupByTags, openapi.GroupByPathPrefix, openapi.GroupByExtension,
					} {
						doc, _, err := openapi.New().Compile(t.Context(),
							[]compilers.Source{{Path: filepath.Base(spec), Data: data}},
							compilers.Options{FormatOptions: openapi.Options{Grouping: grouping}})
						require.NoError(t, err, spec)
						if doc == nil {
							continue // a spec refused outright has no IDs to hold anything to
						}
						if localDeclared == nil {
							localDeclared = doc.IDSpaces
						}
						assert.Equal(t, localDeclared, doc.IDSpaces, "%s declares a vocabulary of its own", spec)
						spacesUsed, cut := irtest.SpacesUsed(doc)
						require.False(t, cut, "%s: the walk read the whole document", spec)
						for kind, spaces := range spacesUsed {
							localUsed[kind] = append(localUsed[kind], spaces...)
						}
					}
				}
				results[shard] = shardResult{declared: localDeclared, used: localUsed}
			})
		}
	})

	used := map[string][]string{}
	var declared map[string][]string
	for _, result := range results {
		if result.declared != nil {
			if declared == nil {
				declared = result.declared
			}
			assert.Equal(t, declared, result.declared, "every shard declares one vocabulary")
		}
		for kind, spaces := range result.used {
			used[kind] = append(used[kind], spaces...)
		}
	}
	require.NotEmpty(t, declared, "no compiled document declared a vocabulary")

	for kind, spaces := range used {
		slices.Sort(spaces)
		used[kind] = slices.Compact(spaces)
	}
	assert.Empty(t, cmp.Diff(used, declared),
		"declared and used namespaces differ (-used by the corpus +declared by the compiler)")
}
