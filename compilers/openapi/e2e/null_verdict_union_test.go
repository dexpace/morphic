// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// refNull is what a reference says of null: its bit and the heuristic its
// null rests on, apart from the node it names.
type refNull struct {
	Nullable bool
	Inferred ir.Inferred
}

// nullOf is typeRef's refNull.
func nullOf(typeRef ir.TypeRef) refNull {
	return refNull{Nullable: typeRef.Nullable, Inferred: typeRef.Inferred}
}

// inferredNull is a reference whose null only the nullable-inference policy
// admits.
var inferredNull = refNull{Nullable: true, Inferred: openapi.NullableInferenceHeuristic}

// compileNullableVerified is compileNullable, holding the document and its
// findings to irverify's invariants.
func compileNullableVerified(t *testing.T, src string, off bool) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	doc, diags := compileNullable(t, src, off)
	requireVerifies(t, doc, diags)
	return doc, diags
}

// oneUnionSpec is GitHub #2120's document, with the sites beside it: a type
// list admitting null beside one union none of whose branches does, flat,
// beside an allOf of the list and on an entry (whose node the conjunction
// decision builds; only the reference's null is held here), an anyOf, a pair,
// an allOf and an enum keeping it out, a union of two branches, a $ref
// branch, and a control whose branch admits null.
const oneUnionSpec = `openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    S: {type: string}
    Flat: {type: [string, 'null'], oneOf: [{type: string, minLength: 1}]}
    Beside: {allOf: [{type: [string, 'null']}], oneOf: [{type: string, minLength: 1}]}
    Entry: {allOf: [{type: [string, 'null']}, {oneOf: [{type: string, minLength: 1}]}]}
    Any: {type: [string, 'null'], anyOf: [{type: string, minLength: 1}]}
    Pair: {type: [string, 'null'], oneOf: [{type: string, minLength: 1}], anyOf: [{type: string}]}
    Plain: {type: [string, 'null'], allOf: [{type: string}]}
    En: {type: [string, 'null'], enum: [a, b]}
    Two: {type: [string, 'null'], oneOf: [{type: string, minLength: 1}, {type: string, maxLength: 0}]}
    RefBranch: {type: [string, 'null'], anyOf: [{$ref: '#/components/schemas/S'}]}
    Control: {type: [string, 'null'], oneOf: [{type: [string, 'null'], minLength: 1}]}
    H:
      type: object
      properties:
        f: {$ref: '#/components/schemas/Flat'}
        b: {$ref: '#/components/schemas/Beside'}
        e: {$ref: '#/components/schemas/Entry'}
        an: {$ref: '#/components/schemas/Any'}
        pr: {$ref: '#/components/schemas/Pair'}
        p: {$ref: '#/components/schemas/Plain'}
        en: {$ref: '#/components/schemas/En'}
        two: {$ref: '#/components/schemas/Two'}
        rb: {$ref: '#/components/schemas/RefBranch'}
        ctrl: {$ref: '#/components/schemas/Control'}
`

// TestNullVerdict_OneUnionAdmittingNoNullTakesItAway pins GitHub #2120: a
// union none of whose branches admits null is a conjunct forbidding it, as an
// allOf entry and a pair of unions are, so a type list's null beside it is
// taken away in every spelling, under either policy, with nothing read in;
// a union one of whose branches admits null keeps it.
func TestNullVerdict_OneUnionAdmittingNoNullTakesItAway(t *testing.T) {
	t.Parallel()
	for _, off := range []bool{false, true} {
		doc, diags := compileNullableVerified(t, oneUnionSpec, off)
		model, ok := doc.Types[componentID("H")].(*ir.Model)
		require.True(t, ok)
		properties := openapitest.PropertiesByWire(model.Properties)
		for _, name := range []string{"f", "b", "e", "an", "pr", "p", "en", "two", "rb"} {
			assert.Equal(t, refNull{}, nullOf(properties[name].Type), "policy off %t: %s admits no null", off, name)
		}
		assert.Equal(t, refNull{Nullable: true}, nullOf(properties["ctrl"].Type), "policy off %t: a branch admitting null keeps it", off)
		assert.Empty(t, openapitest.PointersOf(diags, diag.InferredNullable), "policy off %t: nothing is read in", off)
	}
}

// besideUnion30Spec writes OpenAPI 3.0's `nullable: true` beside a type and a
// union none of whose branches admits null, at the positions and in the shapes
// the golden spec writes it: a component of a string, one of an integer over
// two integer branches, an inline property, an object over two $ref branches
// and an inline one, an anyOf on an allOf entry's property, and a parameter
// over one $ref branch; and a control whose branch writes `nullable: true`
// beside its own type.
const besideUnion30Spec = `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /s:
    get:
      parameters:
        - {name: q, in: query, schema: {type: string, nullable: true, oneOf: [{$ref: '#/components/schemas/Kind'}]}}
      responses: {'200': {description: ok}}
components:
  schemas:
    Kind: {type: string, enum: [a, b]}
    Idiom: {type: string, nullable: true, oneOf: [{type: string, minLength: 1}]}
    Bytes: {type: integer, nullable: true, oneOf: [{enum: [0], type: integer}, {maximum: 10, minimum: 5, type: integer}]}
    A: {type: object, properties: {a: {type: string}}}
    B: {type: object, properties: {b: {type: string}}}
    Holder:
      type: object
      properties:
        idiom: {$ref: '#/components/schemas/Idiom'}
        bytes: {$ref: '#/components/schemas/Bytes'}
        inl: {type: string, nullable: true, oneOf: [{type: string, minLength: 1}]}
        config: {type: object, nullable: true, oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}, {type: object, additionalProperties: false}]}
        ctrl: {type: string, nullable: true, oneOf: [{type: string, nullable: true, minLength: 1}]}
    Resp:
      allOf:
        - {type: object, properties: {x: {type: string}}}
        - {type: object, properties: {result: {type: object, anyOf: [{type: object}, {type: string}], nullable: true}}}
`

// besideUnion30Nulls returns what each reference besideUnion30Spec holds says
// of null, by property or parameter name.
func besideUnion30Nulls(t *testing.T, doc *ir.Document) map[string]refNull {
	t.Helper()
	out := map[string]refNull{}
	for name, property := range holderProperties(t, doc) {
		out[name] = nullOf(property.Type)
	}
	resp, ok := doc.Types[componentID("Resp")].(*ir.Model)
	require.True(t, ok, "Resp lowers to a model")
	out["result"] = nullOf(openapitest.PropertiesByWire(resp.Properties)["result"].Type)
	parameter, ok := openapitest.ParamBySource(openapitest.FirstOperation(t, doc.Services[0]), "q")
	require.True(t, ok)
	out["q"] = nullOf(parameter.Type)
	return out
}

// TestNullVerdict_ANullableBesideAUnionAdmittingNoNullIsInferred pins the 3.0
// idiom GitHub #2120 keeps: the union takes the declared null away, and the
// nullable-inference policy keeps the bit, marked inferred, with one info at
// each `nullable` naming the union the schema writes and no allOf, which it
// does not write. The golden spec's eight such sites take the same shapes.
// Policy off, no reference admits null and nothing is reported.
func TestNullVerdict_ANullableBesideAUnionAdmittingNoNullIsInferred(t *testing.T) {
	t.Parallel()
	sites := map[jsontext.Pointer]string{
		"/components/schemas/Idiom/nullable":                          "oneOf",
		"/components/schemas/Bytes/nullable":                          "oneOf",
		"/components/schemas/Holder/properties/inl/nullable":          "oneOf",
		"/components/schemas/Holder/properties/config/nullable":       "oneOf",
		"/components/schemas/Resp/allOf/1/properties/result/nullable": "anyOf",
		"/paths/~1s/get/parameters/0/schema/nullable":                 "oneOf",
	}
	doc, diags := compileNullableVerified(t, besideUnion30Spec, false)
	nulls := besideUnion30Nulls(t, doc)
	for _, name := range []string{"idiom", "bytes", "inl", "config", "result", "q"} {
		assert.Equal(t, inferredNull, nulls[name], "%s: the policy keeps the null the union takes away", name)
	}
	assert.Equal(t, refNull{Nullable: true}, nulls["ctrl"], "a branch admitting null keeps the declared null")

	var reported []jsontext.Pointer
	for _, finding := range byCode(diags, diag.InferredNullable) {
		reported = append(reported, finding.Provenance.Pointer)
		assert.Equal(t, ir.SeverityInfo, finding.Severity)
		union, ok := sites[finding.Provenance.Pointer]
		if !ok {
			continue
		}
		assert.Contains(t, finding.Message, union, "%s names the union it writes", finding.Provenance.Pointer)
		assert.NotContains(t, finding.Message, "allOf", "%s names no allOf, which it does not write", finding.Provenance.Pointer)
	}
	assert.ElementsMatch(t, []jsontext.Pointer{
		"/components/schemas/Idiom/nullable", "/components/schemas/Bytes/nullable",
		"/components/schemas/Holder/properties/inl/nullable", "/components/schemas/Holder/properties/config/nullable",
		"/components/schemas/Resp/allOf/1/properties/result/nullable", "/paths/~1s/get/parameters/0/schema/nullable",
	}, reported, "one info at each nullable the policy reads in")

	off, offDiags := compileNullableVerified(t, besideUnion30Spec, true)
	for name, null := range besideUnion30Nulls(t, off) {
		if name == "ctrl" {
			assert.Equal(t, refNull{Nullable: true}, null, "policy off: the control's branch admits null")
			continue
		}
		assert.False(t, null.Nullable, "policy off: %s admits no null", name)
	}
	assert.Empty(t, openapitest.PointersOf(offDiags, diag.InferredNullable))
}

// unionPairNullSpec is a oneOf whose first branch admits null only by the
// policy's reading of `nullable`, which 3.1 does not define, beside an anyOf
// with a null branch, so the two share null only under that reading. Its
// node is the conjunction decision's; the reference's null is held here.
const unionPairNullSpec = `openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    P1: {oneOf: [{type: object, nullable: true, enum: [null]}, {type: string}], anyOf: [{type: 'null'}, {type: integer}]}
    Holder: {type: object, properties: {p1: {$ref: '#/components/schemas/P1'}}}
`

// TestNullVerdict_AUnionPairCarriesBothHalves pins that a pair of unions
// keeps the declared half of null apart from the lenient one: policy on, the
// reference admits the null the two share only by the policy's reading,
// marked inferred, and the pair is not reported as sharing no value; policy
// off, it admits none, and the pair shares no value.
func TestNullVerdict_AUnionPairCarriesBothHalves(t *testing.T) {
	t.Parallel()
	doc, diags := compileNullableVerified(t, unionPairNullSpec, false)
	assert.Equal(t, inferredNull, nullOf(holderProperties(t, doc)["p1"].Type))
	assert.False(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/P1"),
		"under the policy the pair shares null")

	off, offDiags := compileNullableVerified(t, unionPairNullSpec, true)
	assert.Equal(t, refNull{}, nullOf(holderProperties(t, off)["p1"].Type))
	assert.True(t, openapitest.HasDiagCodeAt(offDiags, diag.UnsatisfiableSchema, "/components/schemas/P1"),
		"as its version reads it the pair shares no value")
}
