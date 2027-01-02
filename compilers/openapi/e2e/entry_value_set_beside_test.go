// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestEntryValueSet_AKeywordBesideTheAllOfLandsAsTheWrapLandsIt holds that a
// keyword a position writes beside an allOf whose entry's value set the
// position lowers to lands as it does where the value set is written beside the
// allOf: a bound of the kind the enum lists in the Enum's Constraints (GitHub
// #2004), and any other keyword kept on the node at the position, with the info
// naming that node's kind. No carrier holds a bound of a use owning its node.
func TestEntryValueSet_AKeywordBesideTheAllOfLandsAsTheWrapLandsIt(t *testing.T) {
	t.Parallel()
	held := map[string]*ir.Constraints{"pattern": {Pattern: "^a"}, "maxLength": {MaxLength: new(int64(0))}}
	for _, beside := range []string{"pattern: '^a'", "maxLength: 0", "minItems: 2", "format: date"} {
		keyword, _, _ := strings.Cut(beside, ":")
		for _, version := range []string{"3.0.3", "3.1.0"} {
			t.Run(fmt.Sprintf("%s/%s", version, keyword), func(t *testing.T) {
				t.Parallel()
				entry := "{allOf: [" + entryRef + ", {enum: [a, b]}], " + beside + "}"
				wrap := "{allOf: [" + entryRef + "], enum: [a, b], " + beside + "}"
				entryDoc, _ := compileAnnotationSpec(t, "beside", conjunctionSpec(version, entry, "T: {type: string}"))
				wrapDoc, _ := compileAnnotationSpec(t, "beside", conjunctionSpec(version, wrap, "T: {type: string}"))
				for _, at := range conjunctionPositions {
					node := kindNode(t, entryDoc, usedAt(t, entryDoc, at))
					_, kept := node.Common().Unmodeled["openapi:"+keyword]
					if bounds, isHeld := held[keyword]; isHeld {
						enum := openapitest.RequireKind[*ir.Enum](t, node, "the node at %s is the Enum", at)
						assert.Equal(t, bounds, enum.Constraints, "the Enum at %s holds %s", at, keyword)
						assert.False(t, kept, "the node at %s keeps no %s", at, keyword)
						continue
					}
					require.True(t, kept, "the node at %s keeps %s", at, keyword)
				}
				assert.Equal(t, entryTree(t, wrapDoc), entryTree(t, entryDoc), "the spelling decided the document")
			})
		}
	}
}
