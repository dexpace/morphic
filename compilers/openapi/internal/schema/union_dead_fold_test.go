// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestUnion_NoLiveBranchDrawsOneFindingSayingWhatItKeeps pins that a position
// whose conjunction chooses a union no branch of which lives draws one
// finding, the warning at the position that no value satisfies it, which
// names the culprits, says what it lowered as and which unions it keeps by
// their paths, and asks for one to be corrected; no union draws an info of
// its own, wherever it is written, a pair written with nothing beside it among
// them (docs/compilers/openapi.md#union-beside-structure).
func TestUnion_NoLiveBranchDrawsOneFindingSayingWhatItKeeps(t *testing.T) {
	t.Parallel()
	_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Pair: {oneOf: [{type: string}], anyOf: [{type: integer}]}
    AllDead: {type: string, oneOf: [{type: integer}, {type: boolean}]}
    TwoUnions: {type: string, oneOf: [{type: integer}, {type: boolean}], anyOf: [{type: number}, {type: array}]}
    Refused: {type: object, properties: {a: {type: string}}, additionalProperties: false, oneOf: [{required: [b]}, {required: [c]}]}
    Principal: {allOf: [{type: string, oneOf: [{type: integer}, {type: boolean}]}]}
    Entry: {allOf: [{type: object, properties: {a: {type: string}}}, {oneOf: [{type: object}], anyOf: [{type: string}, {type: integer}]}]}
    Undecided: {allOf: [{oneOf: [{type: string}]}, {anyOf: [{type: integer}]}]}
    UndecidedTyped: {type: string, format: uuid, allOf: [{oneOf: [{type: integer}]}], anyOf: [{type: boolean}]}
    UndecidedList: {type: array, items: {type: string}, allOf: [{oneOf: [{type: integer}]}], anyOf: [{type: boolean}]}
`))
	for name, want := range map[string]string{
		"Pair": `no value satisfies both the oneOf and the anyOf (oneOf: string, anyOf: integer); lowered as a node of kind "scalar", ` +
			"its oneOf and anyOf kept verbatim under Unmodeled — remove or correct one of them",
		"AllDead": `no value satisfies both the type and the oneOf (type: string, oneOf: integer or boolean); lowered as a node of ` +
			`kind "scalar", its oneOf kept verbatim under Unmodeled — remove or correct one of them`,
		"TwoUnions": `; lowered as a node of kind "scalar", its oneOf and anyOf kept verbatim under Unmodeled — `,
		"Refused": `no value satisfies this schema: every branch of its oneOf requires a member the additionalProperties beside ` +
			`it refuses (oneOf/0: b; oneOf/1: c); lowered as a node of kind "model", its oneOf kept verbatim under Unmodeled`,
		"Principal": `; lowered as a node of kind "scalar", its allOf/0/oneOf kept verbatim under Unmodeled — `,
		"Entry":     `; lowered as a node of kind "model", its allOf/1/oneOf and allOf/1/anyOf kept verbatim under Unmodeled — `,
		// An allOf choosing no entry is what was built, not the rule.
		"Undecided":      `; lowered as the top type, its allOf/0/oneOf and allOf/1/anyOf kept verbatim under Unmodeled — `,
		"UndecidedTyped": `; lowered as a uuid, its anyOf and allOf/0/oneOf kept verbatim under Unmodeled — `,
		"UndecidedList":  `; lowered as a node of kind "list", its anyOf and allOf/0/oneOf kept verbatim under Unmodeled — `,
	} {
		at := "/components/schemas/" + name
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.UnsatisfiableSchema, ir.SeverityWarning, at), want, name)
		for _, diagnostic := range diags {
			if diagnostic.Severity == ir.SeverityInfo && diagnostic.Code == diag.DegradedConstruct {
				assert.NotContains(t, string(diagnostic.Provenance.Pointer), at+"/", "%s: no union draws an info of its own", name)
				assert.NotEqual(t, at, string(diagnostic.Provenance.Pointer), "%s: no info beside the warning", name)
			}
		}
	}
}

// TestUnion_ABottomKeepingAUnionDrawsOneFindingSayingSo pins that a position
// whose conjuncts share no value and lowers to the bottom, keeping a union it
// writes itself, draws one finding: the warning that no value satisfies it,
// saying it keeps the union, whether the union is kept as validation logic
// or as a degraded lowering, and no info of the union's own at the position,
// at a component and at a property alike
// (docs/compilers/openapi.md#allof-disjoint-conjuncts).
func TestUnion_ABottomKeepingAUnionDrawsOneFindingSayingSo(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Bad: {allOf: [{type: string}, {type: integer}]}
    BesideRef: {$ref: '#/components/schemas/Bad', anyOf: [{type: boolean}]}
    BesideAllOf: {allOf: [{$ref: '#/components/schemas/Bad'}], oneOf: [{type: boolean}]}
    Typed: {type: string, allOf: [{type: integer}], oneOf: [{type: object}, {type: array}]}
    Formats: {type: string, allOf: [{type: integer}], oneOf: [{format: uuid}, {format: date}]}
    Holder: {type: object, properties: {p: {$ref: '#/components/schemas/Bad', anyOf: [{type: boolean}]}}}
`))
	for at, testCase := range map[string]struct {
		keyword string
		reason  ir.UnmodeledReason
	}{
		"/components/schemas/BesideRef":           {"anyOf", ir.ReasonValidationOnly},
		"/components/schemas/BesideAllOf":         {"oneOf", ir.ReasonValidationOnly},
		"/components/schemas/Typed":               {"oneOf", ir.ReasonValidationOnly},
		"/components/schemas/Formats":             {"oneOf", ir.ReasonDegradedLowering},
		"/components/schemas/Holder/properties/p": {"anyOf", ir.ReasonValidationOnly},
	} {
		want := "; lowered as the closed model with no member a false schema lowers to, its " + testCase.keyword + " kept verbatim under Unmodeled — "
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.UnsatisfiableSchema, ir.SeverityWarning, at), want, at)
		for _, diagnostic := range diags {
			if diagnostic.Severity == ir.SeverityInfo {
				assert.NotEqual(t, at, string(diagnostic.Provenance.Pointer), "%s: no info beside the warning: %s", at, diagnostic.Message)
			}
		}
		kept, ok := unmodeledAt(doc, at)["openapi:"+testCase.keyword]
		if assert.True(t, ok, "%s keeps its %s", at, testCase.keyword) {
			assert.Equal(t, testCase.reason, kept.Reason, at)
		}
	}
}

// unmodeledAt returns the Unmodeled of the node doc holds at pointer.
func unmodeledAt(doc *ir.Document, pointer string) ir.Unmodeled {
	for _, typeDef := range doc.Types {
		if string(typeDef.Common().Provenance.Pointer) == pointer {
			return typeDef.Common().Unmodeled
		}
	}
	return nil
}
