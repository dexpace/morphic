// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

// freshPartEachLevel is n levels, each A(i) composing A(i-1) and a part X(i)
// of its own that redeclares x with a maximum of its own, A0 declaring x a
// number: each level's fold meets a declaration no level below it brings.
func freshPartEachLevel(n int) string {
	var b strings.Builder
	b.WriteString("    A0: {type: object, properties: {x: {type: number}}}\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "    X%d: {type: object, properties: {x: {type: number, maximum: %d}}}\n", i, 100000-i)
		fmt.Fprintf(&b, "    A%d: {allOf: [{$ref: '#/components/schemas/A%d'}, {$ref: '#/components/schemas/X%d'}]}\n", i, i-1, i)
	}
	return b.String()
}

// TestMembers_ReadsGrowLinearlyWhereEachLevelBringsAFreshPart pins the
// settlement's reads where telling one part's declaration from another's
// asks what each composes: answered from the settlement's reach index, the reads
// grow linearly with the levels, where walking each candidate's composition
// until it met the others read 2n², and the top level holds every level's
// maximum met.
func TestMembers_ReadsGrowLinearlyWhereEachLevelBringsAFreshPart(t *testing.T) {
	t.Parallel()
	var reads [3]int
	for k, n := range []int{100, 200, 400} {
		doc, diags, spent := settledUnder(t, freshPartEachLevel(n), budget.Unbounded())
		openapitest.RequireNoErrorDiags(t, diags)
		top, ok := doc.Types[ir.TypeID(fmt.Sprintf("type/openapi/components/schemas/A%d", n-1))].(*ir.Model)
		require.True(t, ok)
		var held *ir.Constraints
		for _, property := range top.Properties {
			if property.WireName == "x" {
				held = property.Constraints
			}
		}
		require.NotNil(t, held, "at %d levels the top level folds x", n)
		require.NotNil(t, held.Max)
		assert.Equal(t, ir.BigVal(fmt.Sprint(100000-(n-1))), *held.Max, "at %d levels: every level's maximum met", n)
		reads[k] = spent
	}
	assert.LessOrEqual(t, float64(reads[2]-reads[1]), 2.5*float64(reads[1]-reads[0]), "reads at 100, 200, 400 levels: %v", reads)
}

// TestRunAliasChainIndex_IsOneIndexPerRun pins the run's alias index: one
// index for every reader of one run, built over the registry the settlement
// receives and reading it as it stands, and another for another run.
func TestRunAliasChainIndex_IsOneIndexPerRun(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.1.0", "    A: {type: string}\n")
	first, _ := LoweredFor(t, spec)
	second, _ := LoweredFor(t, spec)
	reg := ir.TypeRegistry{
		"type/a": &ir.Scalar{ID: "type/a", Base: &ir.TypeRef{Target: "type/b"}},
		"type/b": &ir.Model{ID: "type/b"},
	}

	index := RunAliasChainIndex(first.Ctx, reg)

	require.NotNil(t, index)
	assert.Same(t, index, RunAliasChainIndex(first.Ctx, reg), "one index per run")
	assert.NotSame(t, index, RunAliasChainIndex(second.Ctx, reg), "another run's")
	end, cyclic := index.End("type/a")
	assert.Equal(t, ir.TypeID("type/b"), end)
	assert.False(t, cyclic)
}

// TestMembers_AModelMintedThisRoundIsComposedOfItsParts pins the reach a fold
// asks of a node another fold of the same round minted, which the round's
// index may not hold, read from its own edges and those of each minted node
// they name: M1 folds f into a model composing A and B; N and M2, composing M1
// and redeclaring f as A and as Z, keep it, as it is composed of A and of Z
// through A; M3, redeclaring it as D, which it is not composed of, folds a
// model composing both; and M4 one composing that and E. Nothing is reported.
func TestMembers_AModelMintedThisRoundIsComposedOfItsParts(t *testing.T) {
	t.Parallel()
	refining := func(name, part, field string) string {
		return fmt.Sprintf("    %s: {allOf: [{$ref: '#/components/schemas/%s'}, {type: object, properties: {f: {$ref: '#/components/schemas/%s'}}}]}\n",
			name, part, field)
	}
	doc, diags, _ := settledUnder(t, `    Z: {type: object, properties: {z: {type: string}}}
    A: {allOf: [{$ref: '#/components/schemas/Z'}], type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    D: {type: object, properties: {d: {type: string}}}
    E: {type: object, properties: {e: {type: string}}}
    M1: {allOf: [{type: object, properties: {f: {$ref: '#/components/schemas/A'}}}, {type: object, properties: {f: {$ref: '#/components/schemas/B'}}}]}
`+refining("N", "M1", "A")+refining("M2", "M1", "Z")+refining("M3", "M2", "D")+refining("M4", "M3", "E"), budget.Unbounded())

	openapitest.RequireNoErrorDiags(t, diags)
	fieldOf := func(name string) ir.TypeID {
		flat := ir.FlattenedProperties(doc.Types, componentType(name))
		member, ok := flatMember(flat, "f")
		require.True(t, ok, name)
		return member.Property.Type.Target
	}
	composes := func(name string, parts ...ir.TypeID) {
		t.Helper()
		model, ok := doc.Types[fieldOf(name)].(*ir.Model)
		require.True(t, ok, "%s's f is a model: %s", name, fieldOf(name))
		for _, part := range parts {
			assert.True(t, irfacts.New(doc).CompositionReaches(model.ID, part), "%s's f composes %s", name, part)
		}
	}
	composes("M1", componentType("A"), componentType("B"))
	assert.Equal(t, fieldOf("M1"), fieldOf("N"), "N keeps M1's, composed of A")
	assert.Equal(t, fieldOf("M1"), fieldOf("M2"), "M2 keeps M1's, composed of Z")
	composes("M3", fieldOf("M1"), componentType("D"))
	composes("M4", fieldOf("M3"), componentType("E"))
	for _, diagnostic := range diags {
		assert.NotContains(t, []string{"N", "M1", "M2", "M3", "M4"}, strings.TrimPrefix(string(diagnostic.Provenance.Pointer), "/components/schemas/"),
			"%+v", diagnostic)
	}
}

// componentType is the ID of the component schema name.
func componentType(name string) ir.TypeID {
	return ir.TypeID("type/openapi/components/schemas/" + name)
}

// TestMembers_ASelfComposingModelIsCutWhereItsReadRunsOut pins the one read a
// model's own composition still costs where it composes itself, a component of
// one: read as it stands, charged its composition, so a run of no reads cuts it
// there, reported at the model.
func TestMembers_ASelfComposingModelIsCutWhereItsReadRunsOut(t *testing.T) {
	t.Parallel()
	_, diags, _ := settledUnder(t, "    A: {allOf: [{$ref: '#/components/schemas/A'}, {type: object, properties: {x: {type: integer}}}], "+
		"properties: {x: {type: number}}}\n", budget.AtMost(0))

	assert.Equal(t, []jsontext.Pointer{"/components/schemas/A"}, openapitest.PointersOf(diags, diag.BudgetExceeded), "%+v", diags)
}

// TestModelFields_ASourceNoDocumentRecordsIsNotPlaced pins a site whose Source
// no document the compile read records: no node stands there, it admits
// nothing, exactly or not, and it takes part in no discriminator hierarchy.
func TestModelFields_ASourceNoDocumentRecordsIsNotPlaced(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", "    A: {type: string}\n"))
	fields := modelFields{c: lowerer.Ctx, ts: lowerer.Types}
	at := ir.Provenance{Source: 7, Pointer: "/components/schemas/A"}

	assert.False(t, fields.Interned(at))
	admits, exact := fields.Admits(at, merge.InstanceString)
	assert.Equal(t, merge.AdmitsSomeOfKind, admits)
	assert.False(t, exact)
	assert.False(t, fields.InDiscriminatorHierarchy(at))
}

// TestModelFields_AdmitsReadsEverySomeOrNoneOfAKind pins what the fold reads
// of a source against the instances of a kind: every one, none, or some, the
// null among them, exactly, a note beside a `not`'s type saying nothing; a
// `not` of a schema saying more than a type, or of a $ref, is read inexactly,
// deciding nothing. An `if` sends a kind its condition admits whole to its
// `then`, one it admits none of to its `else`, and any other to either, as
// each kind a condition read loosely admits, a branch written `false` admitting
// none and one written `true` every one. No row contradicts a validator:
// IfLoose, read as admitting some integers, admits every one.
func TestModelFields_AdmitsReadsEverySomeOrNoneOfAKind(t *testing.T) {
	t.Parallel()
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", "    NotStr: {not: {type: string}}\n"+
		"    Min: {minimum: 5}\n    Loose: {not: {type: string, minLength: 1}}\n"+
		"    NotRef: {not: {$ref: '#/components/schemas/Min'}}\n    NotNoted: {not: {type: string, description: d}}\n"+
		"    IfStr: {if: {type: string}, then: {type: string}, else: {type: integer}}\n"+
		"    IfReq: {if: {required: [k]}, then: {type: object}, else: {type: integer}}\n"+
		"    IfMin: {if: {minimum: 3}, then: {type: object}, else: {type: integer}}\n"+
		"    IfLoose: {if: {not: {minLength: 1}}, then: {type: string}, else: {type: integer}}\n"+
		"    IfFalse: {if: {minimum: 0}, then: false, else: {type: string}}\n"+
		"    IfTrue: {if: {minimum: 0}, then: true, else: {type: string}}\n"))
	fields := modelFields{c: lowerer.Ctx, ts: lowerer.Types}
	for _, tc := range []struct {
		name  string
		kind  merge.JSONInstanceKind
		want  merge.KindAdmission
		exact bool
	}{
		{"NotStr", merge.InstanceString, merge.AdmitsNoneOfKind, true},
		{"NotStr", merge.InstanceInteger, merge.AdmitsEveryOfKind, true},
		{"NotStr", merge.InstanceNull, merge.AdmitsSomeOfKind, true},
		{"Min", merge.InstanceInteger, merge.AdmitsSomeOfKind, true},
		{"Loose", merge.InstanceInteger, merge.AdmitsSomeOfKind, false},
		{"NotRef", merge.InstanceInteger, merge.AdmitsSomeOfKind, false},
		{"NotNoted", merge.InstanceString, merge.AdmitsNoneOfKind, true},
		{"IfStr", merge.InstanceString, merge.AdmitsEveryOfKind, true},
		{"IfStr", merge.InstanceInteger, merge.AdmitsEveryOfKind, true},
		{"IfStr", merge.InstanceNumber, merge.AdmitsSomeOfKind, true},
		{"IfStr", merge.InstanceObject, merge.AdmitsNoneOfKind, true},
		{"IfReq", merge.InstanceInteger, merge.AdmitsNoneOfKind, true},
		{"IfReq", merge.InstanceString, merge.AdmitsNoneOfKind, true},
		{"IfReq", merge.InstanceObject, merge.AdmitsSomeOfKind, true},
		{"IfMin", merge.InstanceInteger, merge.AdmitsSomeOfKind, true},
		{"IfMin", merge.InstanceNumber, merge.AdmitsSomeOfKind, true},
		{"IfMin", merge.InstanceObject, merge.AdmitsEveryOfKind, true},
		{"IfMin", merge.InstanceString, merge.AdmitsNoneOfKind, true},
		{"IfLoose", merge.InstanceString, merge.AdmitsSomeOfKind, true},
		{"IfLoose", merge.InstanceInteger, merge.AdmitsSomeOfKind, true},
		{"IfLoose", merge.InstanceObject, merge.AdmitsNoneOfKind, true},
		{"IfFalse", merge.InstanceInteger, merge.AdmitsNoneOfKind, true},
		{"IfFalse", merge.InstanceString, merge.AdmitsNoneOfKind, true},
		{"IfTrue", merge.InstanceInteger, merge.AdmitsSomeOfKind, true},
		{"IfTrue", merge.InstanceString, merge.AdmitsEveryOfKind, true},
	} {
		admits, exact := fields.Admits(ir.Provenance{Pointer: jsontext.Pointer("/components/schemas/" + tc.name)}, tc.kind)
		assert.Equal(t, tc.want, admits, "%s, kind %d", tc.name, tc.kind)
		assert.Equal(t, tc.exact, exact, "%s, kind %d", tc.name, tc.kind)
	}
}
