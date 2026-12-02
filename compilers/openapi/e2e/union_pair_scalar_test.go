// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// scalarPairSites are a component and a property, each in a document writing
// the component Kstr, a string, beside the others the site writes.
var scalarPairSites = []bothKeywordsSite{
	{"component", "/components/schemas/P", func(version, schema string, reversed bool) string {
		return bothKeywordsDoc(version, "", reversed, "Kstr: {type: string}", "P: "+schema)
	}},
	{"property", "/components/schemas/C/properties/p", func(version, schema string, reversed bool) string {
		return bothKeywordsDoc(version, "", reversed, "Kstr: {type: string}", "C: {type: object, properties: {p: "+schema+"}}")
	}},
}

// stringOrNullBodies are a string or null as each version spells it.
var stringOrNullBodies = map[string]string{
	"3.0.3": "{type: string, nullable: true}",
	"3.1.0": "{type: [string, 'null']}",
	"3.2.0": "{type: [string, 'null']}",
}

// TestElection_TwoUnionsOfNullAloneBesideABodyKeepTheirReasonEverywhere holds
// that a oneOf and an anyOf each of null alone, beside a string or null, lower
// alike beside the allOf, on one entry, on two in either order and one allOf
// deeper, in either order of the components: null alone, keeping both unions
// as degraded_lowering, as beside the allOf (GitHub #2011).
func TestElection_TwoUnionsOfNullAloneBesideABodyKeepTheirReasonEverywhere(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0", "3.2.0"} {
		for _, site := range scalarPairSites {
			t.Run(version+"/"+site.name, func(t *testing.T) {
				t.Parallel()
				null := "[{type: 'null'}]"
				if version == "3.0.3" {
					null = "[{type: object, enum: [null], nullable: true}]"
				}
				doc, _ := compileSpellingsAlike(t, site, version, unionPairSpellings(stringOrNullBodies[version], null, null))
				assert.Equal(t, map[string]ir.UnmodeledReason{
					"openapi:oneOf": ir.ReasonDegradedLowering, "openapi:anyOf": ir.ReasonDegradedLowering,
				}, keptOn(kindNode(t, doc, entryPositionID(site.at))), "the position keeps both unions")
			})
		}
	}
}

// TestElection_APrincipalUnionBesideAPairAndABodyCollapsesAsBesideTheAllOf
// holds that an anyOf of null and a $ref to a string, elected over a oneOf
// declaring no shape, beside a string or null, lowers alike beside the allOf,
// on one entry, on two in either order and one allOf deeper, in either order of
// the branches and the components: the one live branch, the string, is the
// position's node, as beside the allOf, not collapsed to a reference on two
// entries, keeping the oneOf as validation_only (GitHub #2011).
func TestElection_APrincipalUnionBesideAPairAndABodyCollapsesAsBesideTheAllOf(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0", "3.2.0"} {
		for _, site := range scalarPairSites {
			for _, reversed := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/%t", version, site.name, reversed), func(t *testing.T) {
					t.Parallel()
					anyOf := "[{type: 'null'}, {$ref: '#/components/schemas/Kstr'}]"
					if version == "3.0.3" {
						anyOf = "[{type: object, enum: [null], nullable: true}, {$ref: '#/components/schemas/Kstr'}]"
					}
					if reversed {
						anyOf = reversedBranches(t, anyOf)
					}
					spellings := openapitest.Except(unionPairSpellings(stringOrNullBodies[version], "[{required: [a]}]", anyOf),
						"defect: MixedRev, an anyOf of a null and a $ref beside an allOf whose entry holds the oneOf, "+
							"admits null on the position's reference where the other spellings do not",
						"MixedRev")
					doc, _ := compileSpellingsAlike(t, site, version, spellings)
					node, ok := kindNode(t, doc, entryPositionID(site.at)).(*ir.Scalar)
					require.True(t, ok, "the position is its one live branch's node")
					assert.Equal(t, &ir.TypeRef{Target: componentID("Kstr")}, node.Base)
					assert.Equal(t, map[string]ir.UnmodeledReason{"openapi:oneOf": ir.ReasonValidationOnly}, keptOn(node))
				})
			}
		}
	}
}

// TestElection_TwoUnionEntriesElectByCompetingKeywords holds that a oneOf of
// an object and a $ref to a string and an anyOf of that $ref alone, beside a
// string, lower alike beside the allOf, on one entry, on two in either order
// and one allOf deeper, in either order of the branches and the components:
// the oneOf is elected, both declaring shape, though the anyOf's kinds are the
// body's; its object branch, sharing no kind with the rest, is dead, so the
// one live branch, the $ref, is the position's node keeping the oneOf whole,
// and the anyOf is kept as degraded_lowering (GitHub #2011, #2115).
func TestElection_TwoUnionEntriesElectByCompetingKeywords(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0", "3.2.0"} {
		for _, site := range scalarPairSites {
			for _, reversed := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/%t", version, site.name, reversed), func(t *testing.T) {
					t.Parallel()
					one := "[{type: object, properties: {x: {type: string}}}, {$ref: '#/components/schemas/Kstr'}]"
					if reversed {
						one = reversedBranches(t, one)
					}
					doc, diags := compileSpellingsAlike(t, site, version,
						unionPairSpellings("{type: string}", one, "[{$ref: '#/components/schemas/Kstr'}]"))
					node, ok := kindNode(t, doc, entryPositionID(site.at)).(*ir.Scalar)
					require.True(t, ok, "the position is its one live branch's node")
					assert.Equal(t, &ir.TypeRef{Target: componentID("Kstr")}, node.Base)
					assert.Positive(t, countBeneath(diags, diag.UnsatisfiableSchema, ir.SeverityWarning, string(site.at)),
						"the oneOf is elected, its object branch dead")
					assert.Equal(t, map[string]ir.UnmodeledReason{
						"openapi:oneOf": ir.ReasonDegradedLowering, "openapi:anyOf": ir.ReasonDegradedLowering,
					}, keptOn(node))
				})
			}
		}
	}
}

// TestElection_AnEntryWritingBothElectsAgainstThePosition holds that a oneOf
// and an anyOf beside a string or null lower alike beside the allOf, on one
// entry, on two in either order and one allOf deeper, in either order of the
// branches and components, each judged against all the position conjoins
// (GitHub #2011): an anyOf with an object branch is elected over a oneOf
// restating the body; that branch is dead and the other restates the body,
// so the body's node keeps both as degraded_lowering (GitHub #2108, #2115);
// a oneOf of null alone over an anyOf restating the body leaves null alone.
func TestElection_AnEntryWritingBothElectsAgainstThePosition(t *testing.T) {
	t.Parallel()
	anyOfElected := func(t *testing.T, td ir.TypeDef) {
		t.Helper()
		scalar, ok := td.(*ir.Scalar)
		require.True(t, ok, "the body's node stands at the position")
		assert.Equal(t, map[string]ir.UnmodeledReason{
			"openapi:oneOf": ir.ReasonDegradedLowering, "openapi:anyOf": ir.ReasonDegradedLowering,
		}, keptOn(scalar))
	}
	cases := []struct {
		name, oneOf, anyOf string
		want               func(*testing.T, ir.TypeDef)
	}{
		{"an anyOf declaring shape", "[{type: string}]", "[{type: object, properties: {x: {type: string}}}, {type: string}]",
			anyOfElected},
		{"a oneOf with a null branch saying more", "[{type: 'null', title: n}, {type: string}]",
			"[{type: object, properties: {x: {type: string}}}, {type: string}]", anyOfElected},
		{"a oneOf of null alone", "[{type: 'null'}]", "[{type: 'null'}, {type: string}]", func(t *testing.T, td ir.TypeDef) {
			t.Helper()
			_, ok := td.(*ir.Enum)
			require.True(t, ok, "the position is null alone")
			assert.Equal(t, map[string]ir.UnmodeledReason{
				"openapi:oneOf": ir.ReasonDegradedLowering, "openapi:anyOf": ir.ReasonDegradedLowering,
			}, keptOn(td))
		}},
	}
	for _, version := range []string{"3.1.0", "3.2.0"} {
		for _, site := range scalarPairSites {
			for _, tc := range cases {
				for _, reversed := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/%s/%s/%t", version, site.name, tc.name, reversed), func(t *testing.T) {
						t.Parallel()
						oneOf, anyOf := tc.oneOf, tc.anyOf
						if reversed {
							oneOf, anyOf = reversedBranches(t, oneOf), reversedBranches(t, anyOf)
						}
						doc, _ := compileSpellingsAlike(t, site, version, unionPairSpellings(stringOrNullBodies[version], oneOf, anyOf))
						tc.want(t, kindNode(t, doc, entryPositionID(site.at)))
					})
				}
			}
		}
	}
}

// TestElection_TwoUnionsSharingNullAloneBesideABodyAdmittingNullAreKept holds
// that a oneOf of an object and null and an anyOf of a string and null, which
// share null alone, beside a $ref to an object or null, lower alike beside the
// allOf, on one entry, on two in either order and one allOf deeper, in either
// order of the branches and the components: the position admits null alone,
// the closed empty Enum behind a nullable reference keeping both unions as
// degraded_lowering, as null is a value every conjunct admits, the one warning
// naming at the oneOf its object branch, which the rest leaves dead (GitHub
// #2011, #2111).
func TestElection_TwoUnionsSharingNullAloneBesideABodyAdmittingNullAreKept(t *testing.T) {
	t.Parallel()
	const body = "{$ref: '#/components/schemas/TN'}"
	const tn = "TN: {type: [object, 'null'], properties: {a: {type: string}}}"
	sites := []bothKeywordsSite{
		{"component", "/components/schemas/P", func(version, schema string, reversed bool) string {
			return bothKeywordsDoc(version, "", reversed, tn, "P: "+schema)
		}},
		{"property", "/components/schemas/C/properties/p", func(version, schema string, reversed bool) string {
			return bothKeywordsDoc(version, "", reversed, tn, "C: {type: object, properties: {p: "+schema+"}}")
		}},
	}
	for _, version := range []string{"3.1.0", "3.2.0"} {
		for _, site := range sites {
			for _, reversed := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/%t", version, site.name, reversed), func(t *testing.T) {
					t.Parallel()
					one, anyOf := "[{type: object, properties: {x: {type: string}}}, {type: 'null'}]", "[{type: string}, {type: 'null'}]"
					if reversed {
						one, anyOf = reversedBranches(t, one), reversedBranches(t, anyOf)
					}
					doc, diags := compileSpellingsAlike(t, site, version, unionPairSpellings(body, one, anyOf))
					index := map[bool]int{false: 0, true: 1}[reversed]
					requireErrorsAndWarnings(t, diags, []wantFinding{{code: diag.UnsatisfiableSchema,
						pointer: string(site.at) + "/allOf/1/oneOf", contains: []string{fmt.Sprintf("oneOf/%d: object", index)}}})
					requireNullAloneKeepingBoth(t, doc, site)
				})
			}
		}
	}
}
