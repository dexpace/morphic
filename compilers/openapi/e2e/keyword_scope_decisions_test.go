// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestKeywordScope_AMissingItemsIsJudgedPerConjunction holds GitHub #2048's
// reproduction to one reading: at 3.0 an array draws one missing-items warning,
// at its position, where no conjunct writes `items`, a $ref's target included,
// and none where any conjunct does, in either order of the entries and of the
// components (docs/compilers/openapi.md#missing-array-items).
func TestKeywordScope_AMissingItemsIsJudgedPerConjunction(t *testing.T) {
	t.Parallel()
	schemas := []string{
		"X: {type: array, items: {type: string}}",
		"Y: {type: array}",
		"Ref: {allOf: [{$ref: '#/components/schemas/X'}, {type: array}]}",
		"RefLast: {allOf: [{type: array}, {$ref: '#/components/schemas/X'}]}",
		"RefY: {allOf: [{$ref: '#/components/schemas/Y'}, {type: array}]}",
		"H: {allOf: [{type: array}, {items: {type: string}}]}",
		"HLast: {allOf: [{items: {type: string}}, {type: array}]}",
		"J: {allOf: [{type: array}, {type: array, items: {type: string}}]}",
		"K: {allOf: [{type: array, items: {type: string}}, {type: array}]}",
		"B: {allOf: [{type: array}, {type: array}]}",
		"A: {allOf: [{type: array}, {type: array}, {items: {type: string}}]}",
		"AFirst: {allOf: [{items: {type: string}}, {type: array}, {type: array}]}",
		"M: {allOf: [{type: array}, {type: array, minItems: 1}]}",
		"MLast: {allOf: [{type: array, minItems: 1}, {type: array}]}",
		"Beside: {type: array, allOf: [{type: array}]}",
		"BesideItems: {type: array, allOf: [{items: {type: string}}]}",
	}
	missing := func(names ...string) []wantFinding {
		out := make([]wantFinding, 0, len(names))
		for _, name := range names {
			out = append(out, wantFinding{code: diag.MissingArrayItems, pointer: "/components/schemas/" + name})
		}
		return out
	}
	inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
		_, diags := compileUnrefused(t, admissionSpec("3.0.3", "", schemas...))
		requireErrorsAndWarnings(t, diags, missing("Y", "RefY", "B", "M", "MLast", "Beside"))
	})
}

// TestKeywordScope_EntriesAgreeingOnAKeywordFoldItApartFromAnother holds GitHub
// #2049's reproduction: a bound every conjunct writing it states alike folds
// onto the node though the conjuncts disagree on a description, and each entry
// writing what they disagree on stays kept whole, with one report, in either
// order of the entries (docs/compilers/openapi.md#allof-inline-residue).
func TestKeywordScope_EntriesAgreeingOnAKeywordFoldItApartFromAnother(t *testing.T) {
	t.Parallel()
	const (
		a = "{type: string, minLength: 2, description: a}"
		b = "{type: string, minLength: 2, description: b}"
	)
	for _, version := range bothVersions {
		for _, swapped := range []bool{false, true} {
			list, _, _ := composeEntries(swapped, a, b)
			schemas := []string{
				"Agree: {allOf: [" + a + ", " + a + "]}",
				"Differ: {allOf: " + list + "}",
				"Beside: {allOf: [" + a + "], description: b}",
				"BesideNone: {allOf: [{type: string, minLength: 2}], description: b}",
			}
			t.Run(fmt.Sprintf("%s/swapped=%t", version, swapped), func(t *testing.T) {
				t.Parallel()
				doc, diags := compileUnrefused(t, admissionSpec(version, "", schemas...))
				requireErrorsAndWarnings(t, diags, nil)
				for name, want := range map[string]struct {
					description string
					kept        []string
				}{
					"Agree":      {"a", nil},
					"Differ":     {"", []string{"openapi:allOf/0", "openapi:allOf/1"}},
					"Beside":     {"b", []string{"openapi:allOf/0"}},
					"BesideNone": {"b", nil},
				} {
					scalar := requireComponentScalar(t, doc, name, ir.PrimitiveTypeID(ir.PrimitiveString))
					require.NotNil(t, scalar.Constraints, "%s: the bound every conjunct states folds", name)
					assert.Equal(t, new(int64(2)), scalar.Constraints.MinLength, name)
					assert.Equal(t, want.description, scalar.Docs.Description, name)
					assert.Equal(t, degradedKept(want.kept...), keptOn(scalar), "%s: an entry is kept whole for what disagreed", name)
					assert.Equal(t, len(want.kept), degradedInfosAt(diags, name), name)
				}
			})
		}
	}
}

// saysNothingNodeShape is what a test of an applicator saying nothing compares of a
// node: its kind and base, what it keeps, under which reason, and the heuristic
// that chose its kind, if any.
type saysNothingNodeShape struct {
	Kind     ir.TypeKind
	Base     ir.TypeID
	Kept     map[string]ir.UnmodeledReason
	Inferred ir.Inferred
	Diags    []string
}

// saysNothingShapeOf compiles schema as the component Use and reads its node.
func saysNothingShapeOf(t *testing.T, schema string) saysNothingNodeShape {
	t.Helper()
	doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "", "Use: "+schema))
	td := kindNode(t, doc, componentID("Use"))
	shape := saysNothingNodeShape{Kind: td.Kind(), Kept: keptOn(td), Inferred: td.Common().Provenance.Inferred}
	if scalar, ok := td.(*ir.Scalar); ok && scalar.Base != nil {
		shape.Base = scalar.Base.Target
	}
	for _, diagnostic := range diags {
		shape.Diags = append(shape.Diags, fmt.Sprintf("%s %s %s", diagnostic.Severity, diagnostic.Code, diagnostic.Provenance.Pointer))
	}
	slices.Sort(shape.Diags)
	return shape
}

// TestKeywordScope_AnApplicatorHoldingOnlyIdentifiersSaysNothing holds GitHub
// #2082's reproduction: `items` or `additionalProperties` holding a schema
// that writes only identifier and meta keywords lowers as it does holding `{}`,
// in the allOf spelling too, while one holding a note, an extension or an
// unevaluated keyword still types its instances
// (docs/compilers/openapi.md#shape-applicator).
func TestKeywordScope_AnApplicatorHoldingOnlyIdentifiersSaysNothing(t *testing.T) {
	t.Parallel()
	for saysNothing, empty := range map[string]string{
		"{items: {$comment: c}}":                          "{items: {}}",
		"{items: {$anchor: a}}":                           "{items: {}}",
		"{items: {$defs: {Z: {type: string}}}}":           "{items: {}}",
		"{items: {$comment: c, $anchor: a}}":              "{items: {}}",
		"{additionalProperties: {$comment: c}}":           "{additionalProperties: {}}",
		"{allOf: [{items: {$comment: c}}]}":               "{allOf: [{items: {}}]}",
		"{allOf: [{additionalProperties: {$anchor: a}}]}": "{allOf: [{additionalProperties: {}}]}",
	} {
		assert.Equal(t, saysNothingShapeOf(t, empty), saysNothingShapeOf(t, saysNothing), "%s lowers as %s", saysNothing, empty)
	}
	for _, typed := range []string{
		"{items: {description: d}}",
		"{items: {title: t}}",
		"{items: {x-a: 1}}",
		"{items: {unevaluatedProperties: false}}",
		"{items: {$comment: c, description: d}}",
	} {
		assert.Equal(t, ir.KindList, saysNothingShapeOf(t, typed).Kind, "%s stays a list", typed)
	}
}

// TestKeywordScope_ACommentStaysInItsOwnObject holds `$comment` to the schema
// object writing it: conjuncts writing different comments, beside the allOf or
// on entries, do not disagree, so no entry is kept and nothing reports one, in
// either declaration order (docs/compilers/openapi.md#allof-inline-residue).
func TestKeywordScope_ACommentStaysInItsOwnObject(t *testing.T) {
	t.Parallel()
	schemas := []string{
		"Entries: {type: string, allOf: [{$comment: c}, {$comment: d}]}",
		"Members: {allOf: [{type: object, properties: {a: {type: string}}, $comment: c}, {type: object, $comment: d}]}",
		"Beside: {$comment: k, allOf: [{type: string, $comment: c}]}",
	}
	inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
		doc, diags := parseVerified(t, admissionSpec("3.1.0", "", schemas...))
		assert.Empty(t, diags, "no comment draws a report")
		for _, name := range []string{"Entries", "Members", "Beside"} {
			assert.Empty(t, keptOn(kindNode(t, doc, componentID(name))), "%s keeps no entry", name)
		}
	})
}

// TestKeywordScope_AnItemsMovesWithItsPrefixItems holds 2020-12's `items` to
// the `prefixItems` its own object writes: written apart from them it holds
// every element, the prefix's too, so it disagrees with an `items` written
// beside them, and a `prefixItems` written apart from an `items` disagrees with
// the group writing both, each entry kept whole with the info saying so, in
// either declaration order (docs/compilers/openapi.md#allof-inline-residue).
func TestKeywordScope_AnItemsMovesWithItsPrefixItems(t *testing.T) {
	t.Parallel()
	schemas := []string{
		"Apart: {type: array, prefixItems: [{type: string}], allOf: [{items: {type: integer}}]}",
		"Group: {allOf: [{type: array, prefixItems: [{type: string}], items: {type: integer}}, {type: array, prefixItems: [{type: string}]}]}",
	}
	inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
		doc, diags := parseVerified(t, admissionSpec("3.1.0", "", schemas...))
		for name, kept := range map[string]string{"Apart": "openapi:allOf/0", "Group": "openapi:allOf/1"} {
			assert.Equal(t, degradedKept(kept), keptOn(kindNode(t, doc, componentID(name))), name)
			assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo,
				"/components/schemas/"+name+"/"+strings.TrimPrefix(kept, "openapi:")), "disagree", name)
		}
	})
}

// TestKeywordScope_ALoneDynamicRefEntryExpandsInPlace holds GitHub #2056's
// reproduction: a $dynamicRef on the only entry of an allOf expands as written
// at the schema, with the same report, while one beside another conjunct is
// still kept with the report saying so.
func TestKeywordScope_ALoneDynamicRefEntryExpandsInPlace(t *testing.T) {
	t.Parallel()
	const anchored = "M: {$dynamicAnchor: m, type: object, properties: {m: {type: string}}}"
	bare := spelledAt(t, "3.1.0", conjSites[0], "{$dynamicRef: '#m'}", anchored)
	lone := spelledAt(t, "3.1.0", conjSites[0], "{allOf: [{$dynamicRef: '#m'}]}", anchored)
	assert.Empty(t, cmp.Diff(bare, lone, cmp.AllowUnexported(entryWritten{})), "a lone entry's $dynamicRef expands as written bare")

	doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "", anchored,
		"Beside: {allOf: [{$ref: '#/components/schemas/M'}, {$dynamicRef: '#m'}]}"))
	beside := requireModelOf(t, doc, "Beside")
	assert.Equal(t, degradedKept("openapi:$dynamicRef"), keptOn(beside))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo,
		"/components/schemas/Beside/allOf/1/$dynamicRef"), "beside another conjunct")
}

// TestKeywordScope_AnEntrysDynamicRefIsReadAsTheCompositionListsIt holds an
// entry's $dynamicRef to the composition listing it, whatever reads it. Beside
// a $ref and a oneOf it is kept and masks no kind, so the union's branches are
// judged against the $ref's array as where the keyword is written beside the
// allOf, and so where the union and the keyword are entries of an entry. On the
// one entry of a lone entry it takes its place twice over and expands as on a
// lone entry, and through such a wrapper beside a $ref it is kept as on an
// entry there, the position composing the $ref.
func TestKeywordScope_AnEntrysDynamicRefIsReadAsTheCompositionListsIt(t *testing.T) {
	t.Parallel()
	const anchored = "M: {$dynamicAnchor: m, type: string}"
	const union = "oneOf: [{type: array, maxItems: 5}, {type: boolean}]"
	doc, _ := compileUnrefused(t, admissionSpec("3.1.0", "", anchored,
		"T: {type: array, items: {type: string}}",
		"O: {type: object, properties: {a: {type: string}}}",
		"OnEntry: {allOf: [{$ref: '#/components/schemas/T'}, {$dynamicRef: '#m'}], "+union+"}",
		"Beside: {allOf: [{$ref: '#/components/schemas/T'}], $dynamicRef: '#m', "+union+"}",
		"Wrapped: {allOf: [{allOf: [{$dynamicRef: '#m'}]}, {$ref: '#/components/schemas/O'}]}",
		"Entry: {allOf: [{$dynamicRef: '#m'}, {$ref: '#/components/schemas/O'}]}",
		"Nested: {allOf: [{allOf: [{"+union+"}, {$dynamicRef: '#m'}, {$ref: '#/components/schemas/T'}]}]}"))
	for _, name := range []string{"OnEntry", "Beside", "Nested"} {
		assert.Equal(t, degradedKept("openapi:$dynamicRef", "openapi:oneOf"), keptOn(kindNode(t, doc, componentID(name))),
			"%s: the union declares shape beside the array", name)
	}
	wrapped, entry := requireModelOf(t, doc, "Wrapped"), requireModelOf(t, doc, "Entry")
	assert.Equal(t, entry.Base, wrapped.Base, "the wrapper's entry is kept beside the $ref, which the model composes")
	assert.Equal(t, keptOn(entry), keptOn(wrapped))

	relocate := relocater(conjSites[0].pointer)
	nested := spelledAt(t, "3.1.0", conjSites[0], "{allOf: [{allOf: [{$dynamicRef: '#m'}]}]}", anchored)
	nested.doc = relocate(nested.doc)
	for i := range nested.diags {
		nested.diags[i] = relocate(nested.diags[i])
	}
	slices.Sort(nested.diags)
	lone := spelledAt(t, "3.1.0", conjSites[0], "{allOf: [{$dynamicRef: '#m'}]}", anchored)
	assert.Empty(t, cmp.Diff(lone, nested, cmp.AllowUnexported(entryWritten{})), "a lone entry of a lone entry expands as one does")
}

// TestKeywordScope_ARefNamingAnEntryReadsTheEntryAlone holds GitHub #2058's
// reproduction: a $ref naming an allOf entry that writes a $dynamicRef reads
// that entry's schema alone, expanded, so a conjunction of it with an object
// shares no value, as the same conjunction naming the anchored string does, in
// either declaration order. The keyword draws one report per fact, each naming
// the context reading it: Q keeps it, read as its entry beside another
// conjunct, and the entry read alone as the $ref's target expands it.
func TestKeywordScope_ARefNamingAnEntryReadsTheEntryAlone(t *testing.T) {
	t.Parallel()
	schemas := []string{
		"M: {$dynamicAnchor: m, type: string}",
		"Q: {allOf: [{type: object, properties: {a: {type: string}}}, {$dynamicRef: '#m'}]}",
		"ViaEntry: {allOf: [{$ref: '#/components/schemas/Q/allOf/1'}, {type: object, properties: {b: {type: string}}}]}",
		"ViaM: {allOf: [{$ref: '#/components/schemas/M'}, {type: object, properties: {b: {type: string}}}]}",
	}
	inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
		doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "", schemas...))
		requireErrorsAndWarnings(t, diags, []wantFinding{disjointFinding("ViaEntry"), disjointFinding("ViaM")})
		viaEntry, viaM := kindNode(t, doc, componentID("ViaEntry")), kindNode(t, doc, componentID("ViaM"))
		assert.Equal(t, viaM.Kind(), viaEntry.Kind())
		assert.Equal(t, keptOn(viaM), keptOn(viaEntry), "the entry reached by the $ref is read as M is")
		var facts []string
		for _, diagnostic := range diags {
			if diagnostic.Provenance.Pointer == "/components/schemas/Q/allOf/1/$dynamicRef" {
				facts = append(facts, diagnostic.Code)
				if diagnostic.Code == diag.DegradedConstruct {
					assert.Contains(t, diagnostic.Message, "read as an entry of this allOf, was not expanded because it is written beside another conjunct",
						"Q keeps the keyword, read as its entry")
				} else {
					assert.Contains(t, diagnostic.Message, `read alone as the target of the $ref at "/components/schemas/ViaEntry/allOf/0", expanded to`,
						"the entry read alone expands it")
				}
			}
		}
		slices.Sort(facts)
		assert.Equal(t, []string{diag.DegradedConstruct, diag.DynamicRefExpanded}, facts,
			"one report that Q keeps the keyword, one that the entry read alone expands it")
	})
}

// TestKeywordScope_AnEntryReadAloneByAMappingNamesNoRef holds the report on an
// allOf entry's $dynamicRef read alone where no $ref lands on the entry, a
// discriminator's mapping naming it: the expansion is read as the target of a
// reference, and the composition's report as its entry, so neither contradicts
// the other (docs/compilers/openapi.md#allof-refinement).
func TestKeywordScope_AnEntryReadAloneByAMappingNamesNoRef(t *testing.T) {
	t.Parallel()
	_, diags := compileUnrefused(t, admissionSpec("3.1.0", "",
		"M: {$dynamicAnchor: m, type: object, properties: {k: {type: string}}}",
		"Q: {allOf: [{type: object, properties: {a: {type: string}}}, {$dynamicRef: '#m'}]}",
		"U: {type: object, properties: {k: {type: string}}, discriminator: {propertyName: k, mapping: {x: '#/components/schemas/Q/allOf/1'}}}"))
	at := "/components/schemas/Q/allOf/1/$dynamicRef"
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DynamicRefExpanded, ir.SeverityInfo, at),
		"read alone as the target of a reference, expanded to")
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at), "read as an entry of this allOf")
}

// entryOfLink relocates an allOf's first entry to the schema writing it, so a
// loop spelt through single-entry allOfs compares with its bare spelling.
var entryOfLink = regexp.MustCompile(`(/components/schemas/[A-Za-z]+)/allOf/0\b`)

// loopWritten compiles schemas, its passes run, and reads them as the loop twins
// compare them: the document without its sources and the findings, by severity, code and
// pointer, each entry's pointer read as its schema's.
func loopWritten(t *testing.T, version string, schemas []string) entryWritten {
	t.Helper()
	doc, diags := parseVerified(t, admissionSpec(version, "", schemas...))
	relocate := func(s string) string { return entryOfLink.ReplaceAllString(s, "$1") }
	got := entryWritten{doc: relocate(withoutVersion(t, doc))}
	for _, diagnostic := range diags {
		got.diags = append(got.diags, fmt.Sprintf("%s %s %s", diagnostic.Severity, diagnostic.Code,
			relocate(string(diagnostic.Provenance.Pointer))))
	}
	slices.Sort(got.diags)
	return got
}

// TestKeywordScope_AClosedChainOfPureHopsIsAReferenceLoop holds GitHub #2042's
// reproduction: an allOf with one entry, a reference, writing nothing else but
// what says nothing of the instance, notes, identifiers, meta keywords,
// extensions and keywords at the value their dialect equates with their
// absence, is a hop of a $ref chain, so a closed chain of such hops, bare $refs
// among them, is the loop a bare $ref chain is, an openapi/cyclic-ref error
// lowering to the top type, in either declaration order
// (docs/compilers/openapi.md#reference-cycles).
func TestKeywordScope_AClosedChainOfPureHopsIsAReferenceLoop(t *testing.T) {
	t.Parallel()
	ref := func(name string) string { return "$ref: '#/components/schemas/" + name + "'" }
	hop := func(name string) string { return "{allOf: [{" + ref(name) + "}]}" }
	for _, tc := range []struct {
		name     string
		versions []string
		links    []string
		bare     []string
	}{
		{"a self-hop", bothVersions, []string{"C: " + hop("C")}, []string{"C: {" + ref("C") + "}"}},
		{"a self-hop beside a note", onlyDialect, []string{"C: {allOf: [{" + ref("C") + "}], description: d}"},
			[]string{"C: {" + ref("C") + ", description: d}"}},
		{"a self-hop beside an anchor, a comment and an extension", onlyDialect,
			[]string{"C: {allOf: [{" + ref("C") + "}], $anchor: c, $comment: k, x-a: 1}"},
			[]string{"C: {" + ref("C") + ", $anchor: c, $comment: k, x-a: 1}"}},
		{"two hops", bothVersions, []string{"A: " + hop("B"), "B: " + hop("A")},
			[]string{"A: {" + ref("B") + "}", "B: {" + ref("A") + "}"}},
		{"a hop and a bare $ref", bothVersions, []string{"A: {" + ref("B") + "}", "B: " + hop("A")},
			[]string{"A: {" + ref("B") + "}", "B: {" + ref("A") + "}"}},
		{"a reference into a self-hop", bothVersions, []string{"R: {" + ref("C") + "}", "C: " + hop("C")},
			[]string{"R: {" + ref("C") + "}", "C: {" + ref("C") + "}"}},
		{"two hops beside keywords at their absent value", onlyDialect,
			[]string{"A: {allOf: [{" + ref("B") + "}], uniqueItems: false}", "B: {allOf: [{" + ref("A") + "}], minLength: 0}"},
			[]string{"A: {" + ref("B") + ", uniqueItems: false}", "B: {" + ref("A") + ", minLength: 0}"}},
		{"a self-hop beside a boolean bound at its absent value", []string{"3.0.3"},
			[]string{"C: {allOf: [{" + ref("C") + "}], exclusiveMinimum: false}"}, []string{"C: {" + ref("C") + "}"}},
		{"a hop nested in a single entry", bothVersions, []string{"A: {allOf: [{allOf: [{" + ref("B") + "}]}]}", "B: " + hop("A")},
			[]string{"A: {" + ref("B") + "}", "B: {" + ref("A") + "}"}},
		{"a hop beside a true entry", onlyDialect, []string{"A: {allOf: [{" + ref("B") + "}, true]}", "B: " + hop("A")},
			[]string{"A: {" + ref("B") + "}", "B: {" + ref("A") + "}"}},
		{"a hop beside a note entry", onlyDialect, []string{"A: {allOf: [{" + ref("B") + "}, {description: d}]}", "B: " + hop("A")},
			[]string{"A: {" + ref("B") + ", description: d}", "B: {" + ref("A") + "}"}},
		{"a hop beside a comment entry", onlyDialect, []string{"A: {allOf: [{" + ref("B") + "}, {$comment: c}]}", "B: " + hop("A")},
			[]string{"A: {" + ref("B") + "}", "B: {" + ref("A") + "}"}},
		{"a hop beside a note entry, as beside the allOf", []string{"3.0.3"},
			[]string{"A: {allOf: [{" + ref("B") + "}, {description: d}]}", "B: " + hop("A")},
			[]string{"A: {allOf: [{" + ref("B") + "}], description: d}", "B: {" + ref("A") + "}"}},
		{"a hop of two entries alike", bothVersions, []string{"A: {allOf: [{" + ref("B") + "}, {" + ref("B") + "}]}", "B: " + hop("A")},
			[]string{"A: {" + ref("B") + "}", "B: {" + ref("A") + "}"}},
		{"a hop of two entries alike beside a note", onlyDialect,
			[]string{"A: {allOf: [{" + ref("B") + "}, {" + ref("B") + "}], description: d}", "B: " + hop("A")},
			[]string{"A: {" + ref("B") + ", description: d}", "B: {" + ref("A") + "}"}},
		{"a hop whose entry writes a keyword at its absent value", onlyDialect,
			[]string{"A: {allOf: [{" + ref("B") + ", minLength: 0}]}", "B: " + hop("A")},
			[]string{"A: {" + ref("B") + ", minLength: 0}", "B: {" + ref("A") + "}"}},
	} {
		for _, version := range tc.versions {
			t.Run(tc.name+"/"+version, func(t *testing.T) {
				t.Parallel()
				inBothOrders(t, tc.links, func(t *testing.T, links []string) {
					bare := slices.Clone(tc.bare)
					if links[0] != tc.links[0] {
						slices.Reverse(bare)
					}
					want := loopWritten(t, version, bare)
					assert.Empty(t, cmp.Diff(want, loopWritten(t, version, links), cmp.AllowUnexported(entryWritten{})),
						"the links lower as the bare loop does")
				})
			})
		}
	}
}

// TestKeywordScope_AnEntryWritingBesideItsRefIsNoHop holds an allOf entry
// writing what says something beside its $ref, as 3.0 applies it too, to the
// reading of the same keyword beside the allOf: no hop of a reference chain, so
// a loop through it is a composition read to its fixpoint, `KA` the `string`
// keeping its $ref and `WA`, `WB` the composition cycle, in either declaration
// order (docs/compilers/openapi.md#reference-cycles).
func TestKeywordScope_AnEntryWritingBesideItsRefIsNoHop(t *testing.T) {
	t.Parallel()
	ref := func(name string) string { return "$ref: '#/components/schemas/" + name + "'" }
	member := "properties: {p: {type: string}}"
	for _, version := range bothVersions {
		for _, spelling := range []struct{ name, kind, member string }{
			{"entry", "KA: {allOf: [{" + ref("KB") + ", type: string}]}", "WA: {allOf: [{" + ref("WB") + ", " + member + "}]}"},
			{"beside", "KA: {allOf: [{" + ref("KB") + "}], type: string}", "WA: {allOf: [{" + ref("WB") + "}], " + member + "}"},
		} {
			t.Run(version+"/"+spelling.name, func(t *testing.T) {
				t.Parallel()
				schemas := []string{spelling.kind, "KB: {allOf: [{" + ref("KA") + "}]}", spelling.member, "WB: {allOf: [{" + ref("WA") + "}]}"}
				inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
					doc, diags := parseVerified(t, admissionSpec(version, "", schemas...))
					var found []string
					for _, diagnostic := range diags {
						if diagnostic.Code != diag.LaterVersionConstruct && diagnostic.Severity != ir.SeverityInfo {
							found = append(found, diagnostic.Code+" "+string(diagnostic.Provenance.Pointer))
						}
					}
					slices.Sort(found)
					assert.Equal(t, []string{"pass/composition-cycle /components/schemas/WA", "pass/composition-cycle /components/schemas/WB"}, found)
					ka := requireComponentScalar(t, doc, "KA", ir.PrimitiveTypeID(ir.PrimitiveString))
					require.Contains(t, ka.Unmodeled, "openapi:$ref")
					assert.Equal(t, ir.ReasonDegradedLowering, ka.Unmodeled["openapi:$ref"].Reason)
					assert.Equal(t, componentID("KA"), requireComponentScalar(t, doc, "KB", componentID("KA")).Base.Target,
						"KB is a use of KA")
					wa := requireModelOf(t, doc, "WA")
					require.NotNil(t, wa.Base)
					assert.Equal(t, componentID("WB"), wa.Base.Target)
					require.Len(t, wa.Properties, 1)
					assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/KA/allOf/0"),
						"so what its other conjuncts say decides", "KA lowers by what it writes")
				})
			})
		}
	}
}

// TestKeywordScope_ABareRefWritingBesideItOnAHopLoopKeepsWhatItWrites holds a
// $ref writing a kind beside it on a loop a pure hop closes, the hop spelt
// alone or beside an entry saying nothing, to its bare twin: the loop is
// reported once, and the member lowers from the keywords beside its $ref,
// keeping the $ref, as the same member on a loop of bare $refs does
// (docs/compilers/openapi.md#reference-cycles).
func TestKeywordScope_ABareRefWritingBesideItOnAHopLoopKeepsWhatItWrites(t *testing.T) {
	t.Parallel()
	ref := func(name string) string { return "$ref: '#/components/schemas/" + name + "'" }
	for _, tc := range []struct {
		version, link string
	}{
		{"3.0.3", "KB: {allOf: [{" + ref("KA") + "}]}"},
		{"3.1.0", "KB: {allOf: [{" + ref("KA") + "}]}"},
		{"3.1.0", "KB: {allOf: [{" + ref("KA") + "}, true]}"},
	} {
		t.Run(tc.version+"/"+tc.link, func(t *testing.T) {
			t.Parallel()
			inBothOrders(t, []string{"KA: {" + ref("KB") + ", type: string}", tc.link}, func(t *testing.T, links []string) {
				bare := []string{"KA: {" + ref("KB") + ", type: string}", "KB: {" + ref("KA") + "}"}
				if links[0] != bare[0] {
					slices.Reverse(bare)
				}
				assert.Empty(t, cmp.Diff(loopWritten(t, tc.version, bare), loopWritten(t, tc.version, links), cmp.AllowUnexported(entryWritten{})),
					"the link lowers as the bare loop does")
				doc, _ := parseVerified(t, admissionSpec(tc.version, "", links...))
				assert.Contains(t, requireComponentScalar(t, doc, "KA", ir.PrimitiveTypeID(ir.PrimitiveString)).Unmodeled, "openapi:$ref")
			})
		})
	}
}

// TestKeywordScope_ALoopThroughAHopIsReadByKind holds a loop closing through a
// hop, spelt alone, beside an entry saying nothing or a note, or nested, while
// the other member writes a kind beside the allOf or on an entry: no pure hop
// loop, so no openapi/cyclic-ref, and read to its greatest fixpoint by kind, NA
// is the string keeping its $ref and NB sits over NA, no kind lost, in either
// declaration order (docs/compilers/openapi.md#reference-cycles).
func TestKeywordScope_ALoopThroughAHopIsReadByKind(t *testing.T) {
	t.Parallel()
	ref := func(name string) string { return "$ref: '#/components/schemas/" + name + "'" }
	kinds := map[string]string{
		"beside":   "NA: {allOf: [{" + ref("NB") + "}], type: string}",
		"on entry": "NA: {allOf: [{" + ref("NB") + "}, {type: string}]}",
	}
	links := []struct {
		name, link string
		versions   []string
	}{
		{"alone", "NB: {allOf: [{" + ref("NA") + "}]}", bothVersions},
		{"beside a note entry", "NB: {allOf: [{" + ref("NA") + "}, {description: d}]}", bothVersions},
		{"beside a note", "NB: {allOf: [{" + ref("NA") + "}], description: d}", bothVersions},
		{"nested", "NB: {allOf: [{allOf: [{" + ref("NA") + "}]}]}", bothVersions},
		{"beside true", "NB: {allOf: [{" + ref("NA") + "}, true]}", onlyDialect},
		{"beside a comment entry", "NB: {allOf: [{" + ref("NA") + "}, {$comment: c}]}", onlyDialect},
	}
	for kindName, kind := range kinds {
		for _, link := range links {
			for _, version := range link.versions {
				t.Run(version+"/"+kindName+"/"+link.name, func(t *testing.T) {
					t.Parallel()
					inBothOrders(t, []string{kind, link.link}, func(t *testing.T, schemas []string) {
						doc, diags := parseVerified(t, admissionSpec(version, "", schemas...))
						requireErrorsAndWarnings(t, diags, nil)
						assert.Equal(t, []jsontext.Pointer{"/components/schemas/NA/allOf/0"}, degradedInfoPointers(diags))
						assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo,
							"/components/schemas/NA/allOf/0"), "which admits every kind there, so what its other conjuncts say decides")
						na := requireComponentScalar(t, doc, "NA", ir.PrimitiveTypeID(ir.PrimitiveString))
						assert.Equal(t, degradedKept("openapi:$ref"), keptOn(na), "NA keeps its $ref")
						assert.Empty(t, keptOn(requireComponentScalar(t, doc, "NB", componentID("NA"))), "NB sits over NA")
					})
				})
			}
		}
	}
}

// TestKeywordScope_AHopEveryEntryOfWhichIsOnTheCycleIsAHop holds the second
// form of a pure hop: an allOf every entry of which lies on the cycle closes it
// as one, so the chain is a reference loop, each member the top type keeping
// none of its $refs and each finding the loop's error, the same in either
// declaration order.
func TestKeywordScope_AHopEveryEntryOfWhichIsOnTheCycleIsAHop(t *testing.T) {
	t.Parallel()
	schemas := []string{
		"A: {allOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}",
		"B: {allOf: [{$ref: '#/components/schemas/A'}]}",
	}
	var sites [][]string
	inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
		doc, diags := parseVerified(t, admissionSpec("3.1.0", "", schemas...))
		var errors []string
		for _, diagnostic := range diags {
			if diagnostic.Severity == ir.SeverityError || diagnostic.Severity == ir.SeverityWarning {
				assert.Equal(t, diag.CyclicRef, diagnostic.Code, "every finding is the loop's: %s", diagnostic.Message)
				errors = append(errors, string(diagnostic.Provenance.Pointer))
			}
		}
		require.NotEmpty(t, errors, "the loop is reported")
		slices.Sort(errors)
		sites = append(sites, errors)
		for _, name := range []string{"A", "B"} {
			assert.Empty(t, requireComponentScalar(t, doc, name, ir.PrimitiveTypeID(ir.PrimitiveAny)).Unmodeled,
				"%s keeps none of its $refs, as a bare $ref on the loop keeps none", name)
		}
	})
	if assert.Len(t, sites, 2) {
		assert.Equal(t, sites[0], sites[1], "the declaration order moves no report")
	}
}

// TestKeywordScope_ACycleComposingAReferenceOffItStaysAComposition holds the
// other half of GitHub #2042's decision: a cycle through a schema composing a
// reference off the cycle, or writing what says something, is no reference loop
// but a composition read to its fixpoint, `A` composing `O`, reported by the
// composition-cycle pass as at the base, in either order of the entries and of
// the components (docs/ir/models.md#composition).
func TestKeywordScope_ACycleComposingAReferenceOffItStaysAComposition(t *testing.T) {
	t.Parallel()
	for _, swapped := range []bool{false, true} {
		list, _, _ := composeEntries(swapped, "{$ref: '#/components/schemas/B'}", "{$ref: '#/components/schemas/O'}")
		schemas := []string{
			"A: {allOf: " + list + "}",
			"B: {allOf: [{$ref: '#/components/schemas/A'}]}",
			"O: {type: object, properties: {o: {type: string}}}",
			"C: {allOf: [{$ref: '#/components/schemas/C'}], properties: {a: {type: string}}}",
		}
		t.Run(fmt.Sprintf("swapped=%t", swapped), func(t *testing.T) {
			t.Parallel()
			inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
				doc, diags := parseVerified(t, admissionSpec("3.1.0", "", schemas...))
				requireErrorsAndWarnings(t, diags, []wantFinding{
					{code: "pass/composition-cycle", pointer: "/components/schemas/A"},
					{code: "pass/composition-cycle", pointer: "/components/schemas/B"},
					{code: "pass/composition-cycle", pointer: "/components/schemas/C"},
				})
				a := requireModelOf(t, doc, "A")
				parents := slices.Clone(a.Mixins)
				if a.Base != nil {
					parents = append(parents, *a.Base)
				}
				assert.True(t, slices.ContainsFunc(parents, func(parent ir.TypeRef) bool {
					return parent.Target == componentID("O")
				}), "A composes O: %v", parents)
				c := requireModelOf(t, doc, "C")
				require.NotNil(t, c.Base)
				assert.Equal(t, componentID("C"), c.Base.Target, "a link writing a member stays a composition")
			})
		})
	}
}

// TestKeywordScope_ATypeListOnAnEntryIsReadAsBesideTheAllOf holds GitHub
// #2039's comment: a type list naming an object, null aside, on an inline
// entry of a composition restates the composed Model as the same list beside
// the allOf does, so neither keeps it, in either declaration order, and the
// null it admits is read alike, a use of either admitting null where every
// conjunct does (docs/compilers/openapi.md#allof-inline-residue).
func TestKeywordScope_ATypeListOnAnEntryIsReadAsBesideTheAllOf(t *testing.T) {
	t.Parallel()
	schemas := []string{
		"T: {type: object, properties: {a: {type: string}}}",
		"Wrap: {allOf: [{$ref: '#/components/schemas/T'}], type: [object, 'null']}",
		"Entry: {allOf: [{$ref: '#/components/schemas/T'}, {type: [object, 'null']}]}",
		"H: {type: object, properties: {n: {allOf: [{properties: {a: {type: string}}}, {type: [object, 'null']}]}, " +
			"w: {allOf: [{properties: {a: {type: string}}}], type: [object, 'null']}}}",
	}
	inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
		doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "", schemas...))
		for _, name := range []string{"Wrap", "Entry"} {
			model := requireModelOf(t, doc, name)
			require.NotNil(t, model.Base, name)
			assert.Equal(t, componentID("T"), model.Base.Target, name)
			assert.Empty(t, keptOn(model), "%s keeps nothing", name)
			assert.Zero(t, degradedInfosAt(diags, name), name)
		}
		holder := requireModelOf(t, doc, "H")
		require.Len(t, holder.Properties, 2)
		for _, property := range holder.Properties {
			assert.True(t, property.Type.Nullable, "%s admits null", property.Name.Source)
		}
	})
}
