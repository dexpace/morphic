// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestFold_ACopyAnnotatedApartIsKeptVerbatim pins the fold of declarations
// whose types the walk shows admit alike (FieldDeclarationContext.CompareTypeAnnotations),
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
			stubbed, recorded := stubMerger(reg)
			stubbed.walk.alike = map[[2]ir.TypeID]bool{}
			for _, pair := range tc.alike {
				stubbed.walk.alike[pair], stubbed.walk.alike[[2]ir.TypeID{pair[1], pair[0]}] = true, true
			}
			decls := make([]declaration, len(order))
			for k, at := range order {
				decls[k] = nthDecl(at, tc.targets[at])
			}

			merged := stubbed.fold(decls)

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
			assert.Contains(t, merged.Unmodeled, passedOverDeclarationKey+string(declaredAt(slices.Index(tc.targets, tc.kept))), "%s %v", name, order)
		}
	}
}

// permutationsOf returns every order of 0..n-1.
func permutationsOf(count int) [][]int {
	if count == 1 {
		return [][]int{{0}}
	}
	var out [][]int
	for _, rest := range permutationsOf(count - 1) {
		for at := range count {
			out = append(out, slices.Insert(slices.Clone(rest), at, count-1))
		}
	}
	return out
}

// TestAnnotationsHeldApart_TakesTheNotesOnAHeldTypesAnnotations pins what a
// copy annotated apart folds into its one report: each note that it gives the
// docs, deprecation, or examples of a type the field holds otherwise, named once
// and sorted, while a note on any other field of a held type, and any other
// note, stays its own.
func TestAnnotationsHeldApart_TakesTheNotesOnAHeldTypesAnnotations(t *testing.T) {
	t.Parallel()
	holding := func(message, heldField string) note {
		return note{Message: message, heldField: heldField}
	}
	reports := &foldReports{notes: [][]note{{
		holding("docs", "docs"), holding("encoding", "encoding"), holding("examples", "examples"),
		holding("deprecation", "deprecation"), holding("docs again", "docs"), holding("plain", ""),
	}}}

	held := reports.annotationsHeldApart(0)

	assert.Equal(t, []string{"deprecation", "docs", "examples"}, held)
	left := make([]string, 0, len(reports.notes[0]))
	for _, n := range reports.notes[0] {
		left = append(left, n.Message)
	}
	assert.Equal(t, []string{"encoding", "plain"}, left)
}

// TestAnnotationFields_NameTheAnnotationsOfATypeCommon holds annotationFields
// to the names a document spells the TypeCommon fields giving a type's
// annotations with, its Docs, Deprecation, and Examples (jsonName).
func TestAnnotationFields_NameTheAnnotationsOfATypeCommon(t *testing.T) {
	t.Parallel()
	common := reflect.TypeFor[ir.TypeCommon]()
	docs, _ := common.FieldByName("Docs")
	deprecation, _ := common.FieldByName("Deprecation")
	examples, _ := common.FieldByName("Examples")
	assert.ElementsMatch(t, []string{jsonName(docs), jsonName(deprecation), jsonName(examples)}, annotationFields)
}
