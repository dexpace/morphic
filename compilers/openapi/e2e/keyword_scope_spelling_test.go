// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// reachSites are the positions a spelling is held to its flat twin at: a
// component, a property, a parameter and an items, each of which builds or
// carries its node differently.
func reachSites() []conjSite {
	return []conjSite{conjSites[0], conjSites[1], conjSites[2], conjSites[4]}
}

// spelledAt compiles schema at site in version, beside others, and reads it as
// the entry grid does: each entry's pointer under the site read as the site's,
// and a whole entry's key without its index.
func spelledAt(t *testing.T, version string, site conjSite, schema string, others ...string) entryWritten {
	t.Helper()
	doc, diags := compileUnrefused(t, site.write(version, schema, others...))
	relocate := relocater(site.pointer)
	got := entryWritten{doc: relocate(withoutVersion(t, doc))}
	for _, diagnostic := range diags {
		got.diags = append(got.diags, fmt.Sprintf("%s %s %s", diagnostic.Severity, diagnostic.Code,
			relocate(string(diagnostic.Provenance.Pointer))))
	}
	slices.Sort(got.diags)
	return got
}

// flatTwin is a schema written flat, the versions it is written at, and the
// spellings that write its keywords across an allOf and lower as it does.
type flatTwin struct {
	name, flat string
	versions   []string
	spellings  []string
}

// assertLowersAsFlat holds each spelling of each twin, at each site and
// version, to the document and findings its flat twin compiles to there.
func assertLowersAsFlat(t *testing.T, twins []flatTwin, sites []conjSite) {
	t.Helper()
	for _, twin := range twins {
		for _, version := range twin.versions {
			for _, site := range sites {
				want := spelledAt(t, version, site, twin.flat)
				for _, spelling := range twin.spellings {
					got := spelledAt(t, version, site, spelling)
					assert.Empty(t, cmp.Diff(want, got, cmp.AllowUnexported(entryWritten{})),
						"%s at %s in %s: %s lowers as %s", twin.name, site.name, version, spelling, twin.flat)
				}
			}
		}
	}
}

// onlyDialect is the version a twin writing a keyword only JSON Schema 2020-12
// defines is written at; one 3.0 defines too is written at bothVersions.
var onlyDialect = []string{"3.1.0"}

// TestKeywordScope_AKindOnAnEntryLowersAsFlat holds a node keyword (`items`,
// `prefixItems`, `format`, the content vocabulary) written on one conjunct and
// the kind on another to the schema writing both flat: the node a position
// builds reads each keyword off whichever conjunct writes it, at every
// position, with the kind on an entry, the keyword on an entry, or both on
// entries in either order (docs/compilers/openapi.md#allof-refinement).
func TestKeywordScope_AKindOnAnEntryLowersAsFlat(t *testing.T) {
	t.Parallel()
	assertLowersAsFlat(t, []flatTwin{
		{"items", "{type: array, items: {type: string}}", bothVersions, []string{
			"{items: {type: string}, allOf: [{type: array}]}",
			"{type: array, allOf: [{items: {type: string}}]}",
			"{allOf: [{type: array}, {items: {type: string}}]}",
			"{allOf: [{items: {type: string}}, {type: array}]}",
		}},
		{"prefixItems", "{type: array, prefixItems: [{type: string}]}", onlyDialect, []string{
			"{prefixItems: [{type: string}], allOf: [{type: array}]}",
			"{type: array, allOf: [{prefixItems: [{type: string}]}]}",
			"{allOf: [{type: array}, {prefixItems: [{type: string}]}]}",
			"{allOf: [{prefixItems: [{type: string}]}, {type: array}]}",
		}},
		{"a format over a string", "{type: string, format: uuid}", bothVersions, []string{
			"{format: uuid, allOf: [{type: string}]}",
			"{type: string, allOf: [{format: uuid}]}",
			"{allOf: [{type: string}, {format: uuid}]}",
			"{allOf: [{format: uuid}, {type: string}]}",
		}},
		{"a format over an integer", "{type: integer, format: int32}", bothVersions, []string{
			"{format: int32, allOf: [{type: integer}]}",
			"{allOf: [{type: integer}, {format: int32}]}",
			"{allOf: [{format: int32}, {type: integer}]}",
		}},
		{"a 3.0 nullable moving with its type", "{type: string, nullable: true, format: uuid}", []string{"3.0.3"}, []string{
			"{format: uuid, allOf: [{type: string, nullable: true}]}",
		}},
		{"contentMediaType", "{type: string, contentMediaType: text/plain}", onlyDialect, []string{
			"{contentMediaType: text/plain, allOf: [{type: string}]}",
			"{allOf: [{type: string}, {contentMediaType: text/plain}]}",
		}},
	}, reachSites())
}

// TestKeywordScope_AnEntrysContentEncodingIsReadAsWrittenFlat holds GitHub
// #2210's reproduction: a `contentEncoding` an entry writes beside a bound
// reaches the scalar the position builds, as written flat, with nothing kept,
// where the base keeps it under no_ir_home as written on a shape with no
// Encoding field.
func TestKeywordScope_AnEntrysContentEncodingIsReadAsWrittenFlat(t *testing.T) {
	t.Parallel()
	assertLowersAsFlat(t, []flatTwin{
		{"contentEncoding", "{type: string, minLength: 1, contentEncoding: base64}", onlyDialect, []string{
			"{type: string, allOf: [{minLength: 1, contentEncoding: base64}]}",
			"{allOf: [{type: string}, {minLength: 1, contentEncoding: base64}]}",
			"{allOf: [{minLength: 1, contentEncoding: base64}, {type: string}]}",
			"{minLength: 1, contentEncoding: base64, allOf: [{type: string}]}",
		}},
	}, reachSites())
}

// TestKeywordScope_AnEntrysArrayKeywordsAndFormatTypeThePosition holds GitHub
// #2039's reproduction: an `items`, a `prefixItems` or a `format` on an entry
// beside the kind the position declares types the list, the tuple or the
// scalar as written beside it, where the base keeps the entry whole.
func TestKeywordScope_AnEntrysArrayKeywordsAndFormatTypeThePosition(t *testing.T) {
	t.Parallel()
	assertLowersAsFlat(t, []flatTwin{
		{"Entry", "{type: array, items: {type: string}}", onlyDialect, []string{"{type: array, allOf: [{items: {type: string}}]}"}},
		{"EntryPrefix", "{type: array, prefixItems: [{type: string}]}", onlyDialect,
			[]string{"{type: array, allOf: [{prefixItems: [{type: string}]}]}"}},
		{"EntryFormat", "{type: string, format: uuid}", onlyDialect, []string{"{type: string, allOf: [{format: uuid}]}"}},
	}, []conjSite{conjSites[0]})
}

// TestKeywordScope_AnEntrysObjectBoundReachesTheObjectVariant holds GitHub
// #2062's reproduction: an object bound on an entry beside a type list is the
// object variant's, as written beside the list, and a string bound the string
// variant's, with nothing kept on the union.
func TestKeywordScope_AnEntrysObjectBoundReachesTheObjectVariant(t *testing.T) {
	t.Parallel()
	assertLowersAsFlat(t, []flatTwin{
		{"Entry", "{type: [object, string], minProperties: 2, minLength: 2}", onlyDialect, []string{
			"{type: [object, string], allOf: [{minProperties: 2, minLength: 2}]}",
			"{minProperties: 2, minLength: 2, allOf: [{type: [object, string]}]}",
			"{allOf: [{type: [object, string]}, {minProperties: 2, minLength: 2}]}",
			"{allOf: [{minProperties: 2, minLength: 2}, {type: [object, string]}]}",
		}},
	}, reachSites())
}

// TestKeywordScope_ABoundBesideAPrimitivePrincipalReachesTheFlatNode holds
// GitHub #2116's reproduction: a bound the primitive does not take, written
// beside an allOf whose inline principal is that primitive or on another entry,
// reaches the node the flat spelling hoists at a property or a parameter,
// rather than the carrier, as at a component and an items.
func TestKeywordScope_ABoundBesideAPrimitivePrincipalReachesTheFlatNode(t *testing.T) {
	t.Parallel()
	assertLowersAsFlat(t, []flatTwin{
		{"E and B", "{type: string, minimum: 1}", bothVersions, []string{
			"{allOf: [{type: string}, {minimum: 1}]}",
			"{allOf: [{minimum: 1}, {type: string}]}",
			"{allOf: [{type: string}], minimum: 1}",
		}},
		{"a text bound beside an integer", "{type: integer, minLength: 1}", bothVersions, []string{
			"{allOf: [{type: integer}], minLength: 1}",
			"{allOf: [{type: integer}, {minLength: 1}]}",
		}},
	}, reachSites())
}

// TestKeywordScope_ABoundBesideANumberAsTextIsTheTextVariants holds GitHub
// #2117's reproduction: a value bound beside an allOf whose inline principal is
// a type list carrying a number as text, or on another entry, is kept on the
// text variant as written flat, not on the union. Two conjuncts writing one
// bound, the list among them, intersect as the fold intersects any bound's, and
// the variant keeps the value they intersect in, as written flat. A list
// written beside the allOf keeps the bound once, on the variant, the union
// keeping none of it.
func TestKeywordScope_ABoundBesideANumberAsTextIsTheTextVariants(t *testing.T) {
	t.Parallel()
	assertLowersAsFlat(t, []flatTwin{
		{"a list beside the allOf", "{type: [string, object], format: int64, maximum: 9}", onlyDialect, []string{
			"{type: [string, object], format: int64, allOf: [{maximum: 9}]}",
			"{allOf: [{type: [string, object], format: int64}], maximum: 9}",
			"{allOf: [{type: [string, object], format: int64}, {maximum: 9}]}",
		}},
		{"Beside and Entry", "{type: [string, boolean], format: int64, minimum: 31}", onlyDialect, []string{
			"{allOf: [{type: [string, boolean], format: int64}], minimum: 31}",
			"{allOf: [{type: [string, boolean], format: int64}, {minimum: 31}]}",
			"{allOf: [{minimum: 31}, {type: [string, boolean], format: int64}]}",
		}},
		{"two writers", "{type: [string, boolean], format: int64, minimum: 40, maxLength: 5}", onlyDialect, []string{
			"{allOf: [{type: [string, boolean], format: int64}, {minimum: 31, maxLength: 5}, {minimum: 40, maxLength: 9}]}",
			"{allOf: [{type: [string, boolean], format: int64}, {minimum: 40, maxLength: 9}], minimum: 31, maxLength: 5}",
			"{allOf: [{type: [string, boolean], format: int64, minimum: 31, maxLength: 5}, {minimum: 40, maxLength: 9}]}",
		}},
	}, reachSites())
}

// TestKeywordScope_TwoBoundsBesideANumberAsTextNoValueHoldsPart holds two
// conjuncts writing a bound on a type list's variant carrying a number as text
// that intersect in no one value, two patterns, as the fold holds conjuncts
// that part: the variant keeps neither, and each entry is kept whole where the
// position keeps it, with the info that the conjuncts disagree, under
// no_ir_home, as a node carrying a number as text holds none of its bounds.
func TestKeywordScope_TwoBoundsBesideANumberAsTextNoValueHoldsPart(t *testing.T) {
	t.Parallel()
	doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "",
		"P: {allOf: [{type: [string, boolean], format: int64}, {pattern: a}, {pattern: b}]}"))
	union := kindNode(t, doc, componentID("P"))
	assert.Equal(t, map[string]ir.UnmodeledReason{"openapi:allOf/1": ir.ReasonNoIRHome, "openapi:allOf/2": ir.ReasonNoIRHome}, keptOn(union))
	for _, td := range doc.Types {
		if scalar, ok := td.(*ir.Scalar); ok && strings.HasPrefix(string(scalar.ID), "type/anonymous/components/schemas/P/") {
			assert.Empty(t, scalar.Unmodeled, "%s keeps no pattern", scalar.ID)
		}
	}
	for _, at := range []string{"/components/schemas/P/allOf/1", "/components/schemas/P/allOf/2"} {
		message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at)
		assert.Contains(t, message, "disagree", at)
	}
}

// TestKeywordScope_AFormatBesideAnInlinePrincipalEncodesItsScalars holds the
// inline half of GitHub #2107's reproduction: a format beside an allOf whose
// inline principal is a scalar or a type list, or on another entry, gives each
// scalar its Encoding as written flat, where the base keeps it on the node.
func TestKeywordScope_AFormatBesideAnInlinePrincipalEncodesItsScalars(t *testing.T) {
	t.Parallel()
	assertLowersAsFlat(t, []flatTwin{
		{"Beside and Entry", "{type: [string, integer], format: x-fmt}", onlyDialect, []string{
			"{allOf: [{type: [string, integer]}], format: x-fmt}",
			"{allOf: [{type: [string, integer]}, {format: x-fmt}]}",
			"{allOf: [{format: x-fmt}, {type: [string, integer]}]}",
		}},
		{"SBeside", "{type: string, format: x-fmt}", onlyDialect, []string{"{allOf: [{type: string}], format: x-fmt}"}},
	}, reachSites())
}
