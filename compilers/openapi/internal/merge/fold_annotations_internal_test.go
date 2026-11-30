// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestFold_ACopyAnnotatedApartIsKeptVerbatim pins the fold of declarations
// whose types the walk shows admit alike (FieldDeclarationContext.AnnotationsCarried),
// in either order: a copy the field's type does not carry, its description
// apart, is reported once and kept verbatim, and so is one a part of a
// composition holds; one whose description the field's type gives, or one
// that does not admit alike, is not.
func TestFold_ACopyAnnotatedApartIsKeptVerbatim(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		targets     []ir.TypeID
		description string
		alike       [][2]ir.TypeID
		kept        ir.TypeID
	}{
		"two copies apart":     {[]ir.TypeID{"type/copy0", "type/copy1"}, "two", [][2]ir.TypeID{{"type/copy0", "type/copy1"}}, "type/copy1"},
		"a copy carried":       {[]ir.TypeID{"type/copy0", "type/copy1"}, "", [][2]ir.TypeID{{"type/copy0", "type/copy1"}}, ""},
		"two copies not alike": {[]ir.TypeID{"type/copy0", "type/copy1"}, "two", nil, ""},
		"a copy of a part": {[]ir.TypeID{"type/Owner", "type/copy1", "type/Addr"}, "two",
			[][2]ir.TypeID{{"type/Owner", "type/copy1"}}, "type/copy1"},
	} {
		for _, order := range permutationsOf(len(tc.targets)) {
			reg := alikeRegistry()
			reg["type/copy0"] = &ir.Scalar{ID: "type/copy0", Anonymous: true, Docs: ir.Docs{Description: "one"},
				Provenance: ptrAt(declaredAt(0)), Base: &ir.TypeRef{Target: "type/primitive/string"}}
			if tc.targets[0] == "type/copy0" {
				reg["type/copy1"] = &ir.Scalar{ID: "type/copy1", Anonymous: true, Docs: ir.Docs{Description: tc.description},
					Provenance: ptrAt(declaredAt(1)), Base: &ir.TypeRef{Target: "type/primitive/string"}}
			} else {
				reg["type/copy1"].Common().Docs.Description = tc.description
			}
			stubbedValue, recorded := stubMerger(reg)
			stubbedValue.walk.alike = map[[2]ir.TypeID]bool{}
			for _, pair := range tc.alike {
				stubbedValue.walk.alike[pair], stubbedValue.walk.alike[[2]ir.TypeID{pair[1], pair[0]}] = true, true
			}
			decls := make([]declaration, len(order))
			for k, at := range order {
				decls[k] = nthDecl(at, tc.targets[at])
			}

			merged := stubbedValue.fold(decls)

			reports := slices.DeleteFunc(slices.Clone(*recorded), func(diagnostic ir.Diagnostic) bool {
				return !strings.Contains(diagnostic.Message, "annotated apart")
			})
			if tc.kept == "" {
				assert.Empty(t, reports, "%s %v", name, order)
				continue
			}
			if assert.Len(t, reports, 1, "%s %v", name, order) {
				assert.Equal(t, declaredAt(slices.Index(tc.targets, tc.kept)), reports[0].Provenance.Pointer, "%s %v", name, order)
			}
			assert.Contains(t, merged.Unmodeled, losingDeclarationKey+string(declaredAt(slices.Index(tc.targets, tc.kept))), "%s %v", name, order)
		}
	}
}

// permutationsOf returns every order of 0..n-1.
func permutationsOf(n int) [][]int {
	if n == 1 {
		return [][]int{{0}}
	}
	var out [][]int
	for _, rest := range permutationsOf(n - 1) {
		for at := range n {
			out = append(out, slices.Insert(slices.Clone(rest), at, n-1))
		}
	}
	return out
}
