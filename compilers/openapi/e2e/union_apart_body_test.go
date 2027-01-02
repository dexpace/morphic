// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestChoice_AUnionSharingNoKindWithARestThatIsNoModelLowersAsTheRest
// holds that a oneOf or an anyOf of objects, which shares no kind with a
// string, a string or null, an integer or an array body, lowers as the body
// keeping the union, with the one warning that the conjuncts share no value:
// beside the body's keywords, beside an allOf of it and on an entry in either
// order, at a component, in either order of the components.
func TestChoice_AUnionSharingNoKindWithARestThatIsNoModelLowersAsTheRest(t *testing.T) {
	t.Parallel()
	bodies := []struct {
		body string
		kind ir.TypeKind
	}{
		{"type: string", ir.KindScalar}, {"type: [string, 'null']", ir.KindScalar},
		{"type: integer", ir.KindScalar}, {"type: array, items: {type: string}", ir.KindList},
	}
	const union = "[{type: object, properties: {x: {type: string}}}]"
	for _, b := range bodies {
		for _, keyword := range []string{"oneOf", "anyOf"} {
			spellings := map[string]string{
				"beside the body":              "{" + b.body + ", " + keyword + ": " + union + "}",
				"beside the allOf":             "{allOf: [{" + b.body + "}], " + keyword + ": " + union + "}",
				"on an entry":                  "{allOf: [{" + b.body + "}, {" + keyword + ": " + union + "}]}",
				"on an entry, the union first": "{allOf: [{" + keyword + ": " + union + "}, {" + b.body + "}]}",
			}
			for name, schema := range spellings {
				for _, site := range scalarPairSites[:1] {
					for _, reversed := range []bool{false, true} {
						t.Run(fmt.Sprintf("%s/%s/%s/%s/%t", b.body, keyword, name, site.name, reversed), func(t *testing.T) {
							t.Parallel()
							doc, diags := compileAnnotationSpec(t, "apart", site.doc("3.1.0", schema, reversed))
							td := kindNode(t, doc, entryPositionID(site.at))
							assert.Equal(t, b.kind, td.Kind(), "the position is the body's node")
							assert.Equal(t, map[string]ir.UnmodeledReason{"openapi:" + keyword: ir.ReasonDegradedLowering}, keptOn(td))
							var warned []string
							for _, diagnostic := range diags {
								if diagnostic.Severity == ir.SeverityWarning {
									warned = append(warned, diagnostic.Message)
								}
							}
							require.Len(t, warned, 1)
							assert.Contains(t, warned[0], "no value satisfies")
						})
					}
				}
			}
		}
	}
}

// TestChoice_AUnionRestatingAScalarRestIsKeptByTheRest holds that a oneOf
// of a string beside a string body, a union declaring no shape the body does
// not, is the body's Scalar keeping it as validation logic in every spelling:
// beside the body's keywords, beside an allOf of it and on an entry, with one
// validation-only finding each and none warned (GitHub #2108).
func TestChoice_AUnionRestatingAScalarRestIsKeptByTheRest(t *testing.T) {
	t.Parallel()
	doc, diags := compileAnnotationSpec(t, "shared", bothKeywordsDoc("3.1.0", "", false,
		"Flat: {type: string, oneOf: [{type: string}]}", "Beside: {allOf: [{type: string}], oneOf: [{type: string}]}",
		"Entry: {allOf: [{type: string}, {oneOf: [{type: string}]}]}"))
	requireErrorsAndWarnings(t, diags, nil)
	for _, name := range []string{"Flat", "Beside", "Entry"} {
		td := kindNode(t, doc, componentID(name))
		assert.Equal(t, ir.KindScalar, td.Kind(), name)
		kept := map[string]ir.UnmodeledReason{}
		for key, reason := range keptOn(td) {
			kept[entryNodes.ReplaceAllString(key, "")] = reason
		}
		assert.Equal(t, map[string]ir.UnmodeledReason{"openapi:oneOf": ir.ReasonValidationOnly}, kept, name)
		assert.Equal(t, 1, countBeneath(diags, diag.ValidationOnlyKeyword, ir.SeverityInfo, "/components/schemas/"+name), name)
	}
}

// TestChoice_AnEntryTypeSharingNoKindWithItsUnionLowersAsBesideTheAllOf
// holds that a type and a oneOf sharing no kind, beside a $ref, beside an
// allOf of it and on an inline entry of that allOf, in either order of the
// components, are each a use of the $ref's target keeping both keywords, with
// the one warning that the conjuncts share no value (GitHub #2063).
func TestChoice_AnEntryTypeSharingNoKindWithItsUnionLowersAsBesideTheAllOf(t *testing.T) {
	t.Parallel()
	for _, reversed := range []bool{false, true} {
		t.Run(fmt.Sprint(reversed), func(t *testing.T) {
			t.Parallel()
			doc, diags := compileAnnotationSpec(t, "entry", bothKeywordsDoc("3.1.0", "", reversed,
				"U: {oneOf: [{type: string}, {type: integer}]}",
				"Beside: {$ref: '#/components/schemas/U', type: integer, oneOf: [{type: string}, {type: boolean}]}",
				"Wrap: {allOf: [{$ref: '#/components/schemas/U'}], type: integer, oneOf: [{type: string}, {type: boolean}]}",
				"Entry: {allOf: [{$ref: '#/components/schemas/U'}, {type: integer, oneOf: [{type: string}, {type: boolean}]}]}"))
			for _, name := range []string{"Beside", "Wrap", "Entry"} {
				scalar := openapitest.RequireKind[*ir.Scalar](t, kindNode(t, doc, componentID(name)), "%s is a use of U", name)
				require.NotNil(t, scalar.Base, name)
				assert.Equal(t, componentID("U"), scalar.Base.Target, name)
				assert.Equal(t, map[string]ir.UnmodeledReason{
					"openapi:oneOf": ir.ReasonDegradedLowering, "openapi:type": ir.ReasonDegradedLowering,
				}, keptOn(scalar), name)
				var warned int
				for _, diagnostic := range diags {
					if diagnostic.Severity == ir.SeverityWarning && string(diagnostic.Provenance.Pointer) == "/components/schemas/"+name {
						warned++
					}
				}
				assert.Equal(t, 1, warned, name)
			}
		})
	}
}

// TestChoice_ANullBranchIsDeadWhereTheUnionPassedOverKeepsNullOut holds that
// the anyOf an object or null chooses over a oneOf of an object, its branch a
// $ref to null alone, leaves that branch dead, the oneOf keeping null out: the
// Union of the object branch keeping the null branch, with the one warning,
// beside the body's keywords, beside an allOf of it, on one entry and on two,
// in either order of the components, whether or not the body declares a
// property.
func TestChoice_ANullBranchIsDeadWhereTheUnionPassedOverKeepsNullOut(t *testing.T) {
	t.Parallel()
	const one, anyOf = "oneOf: [{type: object}]", "anyOf: [{type: object, properties: {x: {type: string}}}, {$ref: '#/components/schemas/Null'}]"
	for _, body := range []string{"type: [object, 'null']", "type: [object, 'null'], properties: {a: {type: string}}"} {
		spellings := map[string]string{
			"beside the body":  "{" + body + ", " + one + ", " + anyOf + "}",
			"beside the allOf": "{allOf: [{" + body + "}], " + one + ", " + anyOf + "}",
			"on one entry":     "{allOf: [{" + body + "}, {" + one + ", " + anyOf + "}]}",
			"on two entries":   "{allOf: [{" + body + "}, {" + one + "}, {" + anyOf + "}]}",
		}
		for name, schema := range spellings {
			for _, reversed := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/%t", body, name, reversed), func(t *testing.T) {
					t.Parallel()
					doc, diags := compileAnnotationSpec(t, "dead", bothKeywordsDoc("3.1.0", "", reversed, "Null: {type: 'null'}", "P: "+schema))
					union := openapitest.RequireKind[*ir.Union](t, kindNode(t, doc, componentID("P")), "the position is a Union")
					require.Len(t, union.Variants, 1, "the null branch is no variant")
					assert.Contains(t, union.Unmodeled, "openapi:anyOf/1", "the null branch is kept")
					var warned []string
					for _, diagnostic := range diags {
						if diagnostic.Severity == ir.SeverityWarning {
							warned = append(warned, diagnostic.Message)
						}
					}
					require.Len(t, warned, 1)
					assert.Contains(t, warned[0], "no instance satisfies")
					if strings.HasPrefix(name, "on ") {
						assert.Contains(t, warned[0], "of the anyOf on allOf/", "the report names the entry")
					}
				})
			}
		}
	}
}
