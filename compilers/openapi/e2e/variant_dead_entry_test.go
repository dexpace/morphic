// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/internal/harness"
	"github.com/dexpace/morphic/ir"
)

// TestCompile_AnEntryUnionNoBranchOfWhichLivesIsKeptOnTheEntry holds that a
// union on an allOf entry, a branch of it a $ref, none of whose branches an
// object satisfies, is kept under its keyword on the entry rather than
// distributed: the schema is the Model its other entry gives, and draws the
// warning docs/compilers/openapi.md#allof-disjoint-conjuncts gives, as the
// same union of inline branches does (GitHub #2012), at 3.0.3 and 3.1.0,
// under oneOf and anyOf, in both orders of the branches.
func TestCompile_AnEntryUnionNoBranchOfWhichLivesIsKeptOnTheEntry(t *testing.T) {
	t.Parallel()
	for _, version := range bothVersions {
		for _, keyword := range []string{"oneOf", "anyOf"} {
			for _, branches := range []string{"[{$ref: '#/components/schemas/Str'}, {type: boolean}]",
				"[{type: boolean}, {$ref: '#/components/schemas/Str'}]"} {
				spec := admissionSpec(version, "", "Obj: {type: object, properties: {a: {type: string}}}",
					"Str: {type: string}",
					fmt.Sprintf("P: {allOf: [{$ref: '#/components/schemas/Obj'}, {%s: %s}]}", keyword, branches))
				t.Run(version+"/"+keyword+"/"+branches, func(t *testing.T) {
					t.Parallel()
					res := harness.Check(t.Context(), "spec.yaml", []byte(spec))
					require.Equal(t, harness.OutcomeOK, res.Outcome, res.Detail)
					doc, diags := compileAnnotationSpec(t, "entry", spec)
					requireErrorsAndWarnings(t, diags, []wantFinding{{code: diag.UnsatisfiableSchema,
						pointer: "/components/schemas/P", contains: []string{"no value satisfies"}}})
					model := openapitest.RequireKind[*ir.Model](t, typeByName(doc, "P"), "the schema is the Model its other entry gives")
					require.NotNil(t, model.Base)
					assert.Equal(t, componentID("Obj"), model.Base.Target)
					kept := openapitest.RequireEntry(t, model.Unmodeled, "openapi:"+keyword, "the union is kept on the entry")
					assert.Equal(t, "/components/schemas/P/allOf/1/"+keyword, string(kept.Provenance.Pointer))
					for id := range doc.Types {
						assert.False(t, strings.HasPrefix(string(id), "type/composed/components/schemas/P/"),
							"no variant is composed: %s", id)
					}
				})
			}
		}
	}
}

// TestCompile_ABodyBesideANullBranchAndNoLiveOneAdmitsNull holds that a union
// none of whose branches but its null one an object satisfies, beside a body
// admitting null, leaves the position null alone: the closed empty Enum behind
// a nullable reference, keeping the union, whose report says what is true,
// that null satisfies the schema and that a branch shares no value with it.
func TestCompile_ABodyBesideANullBranchAndNoLiveOneAdmitsNull(t *testing.T) {
	t.Parallel()
	spec := admissionSpec("3.1.0", "",
		"S: {type: [object, 'null'], properties: {p: {type: string}}, oneOf: [{type: 'null'}, {type: integer}]}")
	doc, diags := compileAnnotationSpec(t, "nullbranch", spec)
	requireErrorsAndWarnings(t, diags, nil)
	enum := openapitest.RequireKind[*ir.Enum](t, kindNode(t, doc, componentID("S")), "the position admits null alone")
	assert.Empty(t, enum.Members)
	assert.True(t, enum.Closed)
	assert.Equal(t, ir.ReasonDegradedLowering, keptOn(enum)["openapi:oneOf"])
	var said []string
	for _, diagnostic := range diags {
		if diagnostic.Provenance.Pointer == "/components/schemas/S" && strings.Contains(diagnostic.Message, "oneOf kept") {
			said = append(said, diagnostic.Message)
		}
	}
	require.Len(t, said, 1, "the union's keep is reported once")
	assert.Contains(t, said[0], "no branch shares a value with the rest of this schema but null")
}

// TestCompile_AnEntryUnionBesideARestAdmittingNullIsKeptAndWarns holds that a
// union on an allOf entry, none of whose branches admits an object or null,
// beside a rest admitting both, is kept on its entry as one beside an object
// body is beside it, and draws the one warning that the conjuncts share no
// value: a oneOf or an anyOf no branch of which admits null refuses it, so the
// null the rest admits is no value they share
// (docs/compilers/openapi.md#allof-disjoint-conjuncts). The rest admits null by
// `type: [object, "null"]` at 3.1.0 and by `nullable: true` at 3.0.3, in both
// orders of the branches and of the components.
func TestCompile_AnEntryUnionBesideARestAdmittingNullIsKeptAndWarns(t *testing.T) {
	t.Parallel()
	bodies := map[string]string{"3.0.3": "type: object, nullable: true", "3.1.0": "type: [object, 'null']"}
	for _, version := range bothVersions {
		for _, keyword := range []string{"oneOf", "anyOf"} {
			for _, branches := range []string{"[{$ref: '#/components/schemas/Str'}, {type: boolean}]",
				"[{type: boolean}, {$ref: '#/components/schemas/Str'}]"} {
				schemas := []string{"ON: {" + bodies[version] + ", properties: {a: {type: string}}}",
					"Str: {type: string}",
					fmt.Sprintf("P: {allOf: [{$ref: '#/components/schemas/ON'}, {%s: %s}]}", keyword, branches)}
				t.Run(version+"/"+keyword+"/"+branches, func(t *testing.T) {
					t.Parallel()
					inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
						spec := admissionSpec(version, "", schemas...)
						res := harness.Check(t.Context(), "spec.yaml", []byte(spec))
						require.Equal(t, harness.OutcomeOK, res.Outcome, res.Detail)
						doc, diags := compileAnnotationSpec(t, "entry-null", spec)
						requireErrorsAndWarnings(t, diags, []wantFinding{{code: diag.UnsatisfiableSchema,
							pointer: "/components/schemas/P", contains: []string{
								"no value satisfies every allOf entry (allOf/0: object, allOf/1: string or boolean)",
								"; lowered as "}}})
						model := openapitest.RequireKind[*ir.Model](t, typeByName(doc, "P"),
							"the schema is the Model the rest of its allOf gives")
						require.NotNil(t, model.Base)
						assert.Equal(t, componentID("ON"), model.Base.Target)
						kept := openapitest.RequireEntry(t, model.Unmodeled, "openapi:"+keyword, "the union is kept on the entry")
						assert.Equal(t, "/components/schemas/P/allOf/1/"+keyword, string(kept.Provenance.Pointer))
					})
				})
			}
		}
	}
}

// countMessagesAt counts the findings at pointer whose message holds text.
func countMessagesAt(diags []ir.Diagnostic, pointer jsontext.Pointer, text string) int {
	count := 0
	for _, diagnostic := range diags {
		if diagnostic.Provenance.Pointer == pointer && strings.Contains(diagnostic.Message, text) {
			count++
		}
	}
	return count
}

// TestCompile_AnEntryUnionWhoseNullBranchAloneLivesSaysWhatNullIntersects holds a
// union on an allOf entry whose only branch not dead is its null one to the
// null the rest admits: beside a rest admitting null, null alone satisfies the
// schema, the closed empty Enum behind a nullable reference, saying why;
// beside one keeping it out, the nullable-inference policy lifts that null, so
// the position is null alone too, the dead branch named at the union; where a
// cycle cuts short the read of another conjunct's null, the report of
// conjuncts sharing no value says nothing satisfies it.
func TestCompile_AnEntryUnionWhoseNullBranchAloneLivesSaysWhatNullIntersects(t *testing.T) {
	t.Parallel()
	branches := "{oneOf: [{type: 'null'}, {$ref: '#/components/schemas/Str'}]}"
	spec := admissionSpec("3.1.0", "", "Obj: {type: object, properties: {a: {type: string}}}",
		"ON: {type: [object, 'null'], properties: {a: {type: string}}}", "Str: {type: string}",
		"Cyc: {properties: {n: {$ref: '#/components/schemas/Cyc'}}, allOf: [{$ref: '#/components/schemas/Cyc'}]}",
		"Admits: {allOf: [{$ref: '#/components/schemas/ON'}, "+branches+"]}",
		"Refuses: {allOf: [{$ref: '#/components/schemas/Obj'}, "+branches+"]}",
		"Unknown: {allOf: [{$ref: '#/components/schemas/Obj'}, {$ref: '#/components/schemas/Cyc'}, "+branches+"]}")
	doc, diags := compileAnnotationSpec(t, "entry-null-branch", spec)
	admits := openapitest.RequireKind[*ir.Enum](t, kindNode(t, doc, componentID("Admits")),
		"beside a rest admitting null the position admits null alone")
	assert.Empty(t, admits.Members)
	assert.Equal(t, ir.ReasonDegradedLowering, keptOn(admits)["openapi:oneOf"])
	assert.Equal(t, 1, countMessagesAt(diags, "/components/schemas/Admits/allOf/1",
		"no branch shares a value with the rest of this schema but null"), "and says why, once")
	refuses := openapitest.RequireKind[*ir.Enum](t, kindNode(t, doc, componentID("Refuses")),
		"beside a rest keeping null out the policy leaves the position null alone")
	assert.Empty(t, refuses.Members)
	requireErrorsAndWarnings(t, diags, []wantFinding{
		{code: diag.UnsatisfiableSchema, pointer: "/components/schemas/Refuses/allOf/1/oneOf", contains: []string{
			"1 of the 2 branches of this oneOf shares no value with the rest of the schema (oneOf/1: string)"}},
		{code: diag.UnsatisfiableSchema, pointer: "/components/schemas/Unknown", contains: []string{
			"no value satisfies every allOf entry (allOf/0: object, allOf/2: string)"}},
	})
}
