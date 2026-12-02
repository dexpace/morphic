// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// emptyConjunct is a schema C composing a conjunct that admits no value, with
// the errors and warnings the document draws. A pointer or message holding
// "{n}" names C's allOf entry written n-th in the case, wherever the order
// puts it.
type emptyConjunct struct {
	name     string
	versions []string
	others   []string
	entries  []string
	want     []wantFinding
}

// emptyConjuncts are the conjuncts admitting no value an allOf may compose:
// inline, where nothing but the allOf's report says so, and through a $ref,
// where the schema says so itself. C draws its own warning wherever it is a
// bottom, which a target's report does not settle: it says nothing of C.
var emptyConjuncts = []emptyConjunct{
	{"an inline type beside a value set of another", bothVersions, nil,
		[]string{"{type: string, enum: [1]}", "{type: object}"},
		[]wantFinding{
			{code: diag.UnsatisfiableSchema, pointer: "/components/schemas/C", contains: []string{disjoint, "/type: string", "/enum: [1]", "object"}},
			{code: diag.UnsatisfiableSchema, pointer: "/components/schemas/C/allOf/{0}/enum/0", contains: []string{"no instance matches"}},
		}},
	{"an inline empty enum", bothVersions, nil,
		[]string{"{enum: []}", "{type: string}", "{type: integer}"},
		[]wantFinding{{code: diag.EmptyEnum, pointer: "/components/schemas/C/allOf/{0}"}}},
	{"a lone inline conjunct", bothVersions, nil,
		[]string{"{type: string, enum: [1]}"},
		[]wantFinding{
			{code: diag.UnsatisfiableSchema, pointer: "/components/schemas/C", contains: []string{disjoint, "allOf/0/type: string", "allOf/0/enum: [1]"}},
			{code: diag.UnsatisfiableSchema, pointer: "/components/schemas/C/allOf/0/enum/0", contains: []string{"no instance matches"}},
		}},
	{"a target its union beside a scalar reports", bothVersions, []string{"X: {type: string, anyOf: [{type: integer}, {type: boolean}]}"},
		[]string{"{$ref: '#/components/schemas/X'}", "{type: string}"},
		[]wantFinding{
			{code: diag.UnsatisfiableSchema, pointer: "/components/schemas/X", contains: []string{"no value satisfies", "anyOf: integer or boolean"}},
			{code: diag.UnsatisfiableSchema, pointer: "/components/schemas/C"},
		}},
	{"a target its dead union reports", bothVersions, []string{"X: {type: object, anyOf: [{type: string}, {type: integer}]}"},
		[]string{"{$ref: '#/components/schemas/X'}", "{type: object}"},
		[]wantFinding{
			{code: diag.UnsatisfiableSchema, pointer: "/components/schemas/X", contains: []string{"no value satisfies", "anyOf: string or integer"}},
			{code: diag.UnsatisfiableSchema, pointer: "/components/schemas/C", contains: []string{disjoint, "allOf/{0}: no value", "object"}},
		}},
	{"a target its value set reports", bothVersions, []string{"S: {type: string, enum: [1]}"},
		[]string{"{$ref: '#/components/schemas/S'}", "{type: object}"},
		[]wantFinding{
			{code: diag.UnsatisfiableSchema, pointer: "/components/schemas/S/enum/0", contains: []string{"no instance matches"}},
			{code: diag.UnsatisfiableSchema, pointer: "/components/schemas/C", contains: []string{disjoint, "allOf/{0}: no value", "object"}},
		}},
	{"an alias of a target its value set reports", bothVersions,
		[]string{"S: {type: string, enum: [1]}", "A: {$ref: '#/components/schemas/S'}"},
		[]string{"{$ref: '#/components/schemas/A'}", "{type: object}"},
		[]wantFinding{
			{code: diag.UnsatisfiableSchema, pointer: "/components/schemas/S/enum/0", contains: []string{"no instance matches"}},
			{code: diag.UnsatisfiableSchema, pointer: "/components/schemas/C", contains: []string{disjoint, "allOf/{0}: no value", "object"}},
		}},
	// The string and the integer share no kind, so C is the bottom, which draws
	// its own warning beside the target's though the target admits nothing.
	{"a target its empty enum reports", bothVersions, []string{"E: {enum: []}"},
		[]string{"{$ref: '#/components/schemas/E'}", "{type: string}", "{type: integer}"},
		[]wantFinding{
			{code: diag.EmptyEnum, pointer: "/components/schemas/E"},
			{code: diag.UnsatisfiableSchema, pointer: "/components/schemas/C"},
		}},
}

// bothVersions is the two versions a case compiles at.
var bothVersions = []string{"3.0.3", "3.1.0"}

// TestCompile_AnEmptyConjunctIsReportedWhereNothingElseSaysSo holds that an
// allOf one of whose conjuncts admits no value is reported once at each schema
// nothing else speaks for: a $ref to a schema whose type and union share
// nothing at the schema, an inline empty enum by its own warning where
// written, and an inline value set outside its own type by a report naming
// both. A `false` entry says so itself. A target's report speaks for the
// target alone, so C, a bottom over it, draws its own warning naming the
// target as admitting no value. Each holds at both versions, in every order.
func TestCompile_AnEmptyConjunctIsReportedWhereNothingElseSaysSo(t *testing.T) {
	t.Parallel()
	for _, tc := range emptyConjuncts {
		for _, version := range tc.versions {
			for _, swapped := range []bool{false, true} {
				order := make([]int, len(tc.entries))
				for i := range order {
					order[i] = i
				}
				if swapped {
					slices.Reverse(order)
				}
				written := make([]string, len(order))
				for at, n := range order {
					written[at] = tc.entries[n]
				}
				want := slices.Clone(tc.want)
				for i := range want {
					want[i].contains = slices.Clone(want[i].contains)
					for at, n := range order {
						entry := strings.NewReplacer(fmt.Sprintf("{%d}", n), fmt.Sprint(at))
						want[i].pointer = entry.Replace(want[i].pointer)
						for w := range want[i].contains {
							want[i].contains[w] = entry.Replace(want[i].contains[w])
						}
					}
				}
				schemas := append([]string{"C: {allOf: [" + strings.Join(written, ", ") + "]}"}, tc.others...)
				t.Run(fmt.Sprintf("%s/%s/entries-swapped-%t", tc.name, version, swapped), func(t *testing.T) {
					t.Parallel()
					inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
						_, diags := compileAnnotationSpec(t, "empty", admissionSpec(version, "", schemas...))
						requireErrorsAndWarnings(t, diags, slices.Clone(want))
					})
				})
			}
		}
	}
}

// TestCompile_AFalseEntryMakesItsSchemaABottomOfItsOwn holds an allOf writing
// a `false` entry beside a string and an integer, in both orders of the
// entries: the entry reports that it matches nothing, and C, which admits
// nothing, draws its own warning at the position beside it.
func TestCompile_AFalseEntryMakesItsSchemaABottomOfItsOwn(t *testing.T) {
	t.Parallel()
	for at, entries := range []string{"false, {type: string}, {type: integer}", "{type: integer}, {type: string}, false"} {
		_, diags := compileAnnotationSpec(t, "empty", admissionSpec("3.1.0", "", "C: {allOf: ["+entries+"]}"))
		falseAt := fmt.Sprintf("/components/schemas/C/allOf/%d", 2*at)
		assert.NotEmpty(t, diagsAt(diags, diag.FalseSchema, falseAt), "the entry reports itself: %+v", diags)
		assert.Equal(t, []ir.Severity{ir.SeverityWarning}, diagsAt(diags, diag.UnsatisfiableSchema, "/components/schemas/C"), "%+v", diags)
	}
}
