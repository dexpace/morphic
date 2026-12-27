// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
)

// inferred is a reference whose null only the nullable-inference policy admits.
func inferred(target ir.TypeID) ir.TypeRef {
	return ir.TypeRef{Target: target, Nullable: true, Inferred: schemactx.NullableInferenceHeuristic}
}

// primitive is the shared primitive of kind primitiveKind.
func primitive(primitiveKind ir.PrimitiveKind) ir.TypeID { return ir.PrimitiveTypeID(primitiveKind) }

// compileNullable compiles src, a whole document, with the nullable-inference
// policy on or off. That reach through openapi is why openapitest cannot hold
// it — see that package's doc comment.
func compileNullable(t *testing.T, src string, off bool) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	opts := compilers.Options{FormatOptions: openapi.Options{NullableInference: openapi.NullableInference{Disabled: off}}}
	doc, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{{Path: "spec.yaml", Data: []byte(src)}}, opts)
	require.NoError(t, err)
	require.NotNil(t, doc)
	return doc, diags
}

// holderP is the type of Holder's property p.
func holderP(t *testing.T, doc *ir.Document) ir.TypeRef {
	t.Helper()
	model, ok := typeByName(doc, "Holder").(*ir.Model)
	require.True(t, ok, "Holder lowers to a model")
	return openapitest.PropertiesByWire(model.Properties)["p"].Type
}

// diagMessage returns the message of the first diagnostic of code in diags.
func diagMessage(diags []ir.Diagnostic, code string) string {
	for _, diagnostic := range diags {
		if diagnostic.Code == code {
			return diagnostic.Message
		}
	}
	return ""
}

// TestNullableInference_EachShapeReadsByItsVersion holds every shape of
// `nullable: true` to both readings: declared, as the document's version
// defines the keyword, which the policy turned off gives, and the policy's,
// which marks a reference where only it admits null and reports the keyword
// once, at itself, saying why. A shape both readings admit is neither marked
// nor reported.
func TestNullableInference_EachShapeReadsByItsVersion(t *testing.T) {
	t.Parallel()
	const at = "/components/schemas/Holder/properties/p"
	anonymous := ir.TypeID("type/anonymous/components/schemas/Holder/properties/p")
	stringType := ir.TypeRef{Target: primitive(ir.PrimitiveString)}
	for _, testCase := range []struct {
		name, version, p, rest string
		on, off                ir.TypeRef
		// report is where the policy reports the null it reads in, and why a
		// word of its message; empty where it reports none. also is a second
		// place a case writes two spellings the policy reads.
		report jsontext.Pointer
		why    string
		also   jsontext.Pointer
	}{
		{"3.1 beside a type", "3.1.0", "{type: string, nullable: true}", "",
			inferred(primitive(ir.PrimitiveString)), stringType, at + "/nullable", "no nullable keyword", ""},
		{"3.2 beside a type", "3.2.0", "{type: string, nullable: true}", "",
			inferred(primitive(ir.PrimitiveString)), stringType, at + "/nullable", "no nullable keyword", ""},
		{"3.1 beside a type array admitting null", "3.1.0", `{type: [string, "null"], nullable: true}`, "",
			ir.TypeRef{Target: primitive(ir.PrimitiveString), Nullable: true}, ir.TypeRef{Target: primitive(ir.PrimitiveString), Nullable: true}, "", "", ""},
		{"3.1 false", "3.1.0", "{type: string, nullable: false}", "", stringType, stringType, "", "", ""},
		{"3.0 beside a type", "3.0.3", "{type: string, nullable: true}", "",
			ir.TypeRef{Target: primitive(ir.PrimitiveString), Nullable: true}, ir.TypeRef{Target: primitive(ir.PrimitiveString), Nullable: true}, "", "", ""},
		{"3.0 with no type", "3.0.3", "{nullable: true}", "",
			inferred(primitive(ir.PrimitiveAny)), ir.TypeRef{Target: primitive(ir.PrimitiveAny)}, at + "/nullable", "writes none", ""},
		{"3.0 beside an enum listing no null", "3.0.3", "{type: string, nullable: true, enum: [a, b]}", "",
			inferred(anonymous), ir.TypeRef{Target: anonymous}, at + "/nullable", "enum lists no null", ""},
		{"3.0 beside an enum listing null", "3.0.3", "{type: string, nullable: true, enum: [a, null]}", "",
			ir.TypeRef{Target: anonymous, Nullable: true}, ir.TypeRef{Target: anonymous, Nullable: true}, "", "", ""},
		{"3.0 beside a const", "3.0.3", "{type: string, nullable: true, const: a}", "",
			inferred(anonymous), ir.TypeRef{Target: anonymous}, at + "/nullable", "const is not null", ""},
		// A type naming the one kind the $ref's target admits restates it and
		// says nothing, so the schema is the nullable reference its twin
		// writing no type is, under either policy.
		{"3.0 beside an allOf excluding null, a type restating its $ref", "3.0.3",
			"{type: object, nullable: true, allOf: [{$ref: '#/components/schemas/Pet'}]}", "",
			inferred(componentID("Pet")), ir.TypeRef{Target: anonymous}, at + "/nullable", "allOf entry", ""},
		{"3.0 beside an allOf excluding null, its twin writing no type", "3.0.3",
			"{nullable: true, allOf: [{$ref: '#/components/schemas/Pet'}]}", "",
			inferred(componentID("Pet")), ir.TypeRef{Target: anonymous}, at + "/nullable", "writes none", ""},
		{"3.0 beside a $ref", "3.0.3", "{$ref: '#/components/schemas/Plain', nullable: true}", "",
			inferred(componentID("Plain")), ir.TypeRef{Target: componentID("Plain")}, at + "/nullable", "writes none", ""},
		{"3.1 beside a $ref", "3.1.0", "{$ref: '#/components/schemas/Plain', nullable: true}", "",
			inferred(componentID("Plain")), ir.TypeRef{Target: componentID("Plain")}, at + "/nullable",
			"no nullable keyword", ""},
		{"3.1 on the target a $ref lands on", "3.1.0", "{$ref: '#/components/schemas/N'}",
			"    N: {type: string, nullable: true}\n",
			inferred(componentID("N")), ir.TypeRef{Target: componentID("N")}, "/components/schemas/N/nullable", "no nullable keyword", ""},
		{"3.1 beside an alias's own $ref", "3.1.0", "{$ref: '#/components/schemas/Mid'}",
			"    Mid: {$ref: '#/components/schemas/Plain', nullable: true}\n",
			inferred(componentID("Mid")), ir.TypeRef{Target: componentID("Mid")}, "/components/schemas/Mid/nullable",
			"no nullable keyword", ""},
		{"3.0 on a type an alias reaches", "3.0.3", "{$ref: '#/components/schemas/Mid'}",
			"    Mid: {$ref: '#/components/schemas/Base'}\n    Base: {type: string, nullable: true}\n",
			ir.TypeRef{Target: componentID("Mid"), Nullable: true}, ir.TypeRef{Target: componentID("Mid"), Nullable: true}, "", "", ""},
		{"3.1 a type array beside a $ref", "3.1.0", `{$ref: '#/components/schemas/Plain', type: [string, "null"]}`, "",
			inferred(componentID("Plain")), ir.TypeRef{Target: componentID("Plain")}, at, "keywords beside this $ref", ""},
		{"3.1 a type array beside an alias's own $ref", "3.1.0", "{$ref: '#/components/schemas/Mid'}",
			"    Mid: {$ref: '#/components/schemas/Plain', type: [string, \"null\"]}\n",
			inferred(componentID("Mid")), ir.TypeRef{Target: componentID("Mid")}, "/components/schemas/Mid",
			"keywords beside this $ref", ""},
		{"3.1 a type beside a $ref narrowing a target admitting null", "3.1.0",
			"{$ref: '#/components/schemas/N', type: [string]}", "    N: {type: [string, \"null\"]}\n",
			ir.TypeRef{Target: componentID("N")}, ir.TypeRef{Target: componentID("N")}, "", "", ""},
		{"3.1 a type array and a nullable beside a $ref", "3.1.0",
			`{$ref: '#/components/schemas/Plain', type: [string, "null"], nullable: true}`, "",
			inferred(componentID("Plain")), ir.TypeRef{Target: componentID("Plain")}, at, "keywords beside this $ref",
			at + "/nullable"},
		{"3.1 in an allOf entry", "3.1.0", "{allOf: [{type: string, nullable: true}]}", "",
			inferred(ir.PrimitiveTypeID(ir.PrimitiveString)), ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)},
			at + "/allOf/0/nullable", "no nullable keyword", ""},
		{"3.1 beside a type and an enum listing null", "3.1.0", "{type: string, nullable: true, enum: [a, null]}", "",
			inferred(anonymous), ir.TypeRef{Target: anonymous}, at + "/nullable", "no nullable keyword", ""},
		{"3.1 in a union whose null branch declares it", "3.1.0",
			`{oneOf: [{$ref: '#/components/schemas/N'}, {type: "null"}]}`, "    N: {type: string, nullable: true}\n",
			ir.TypeRef{Target: componentID("N"), Nullable: true}, ir.TypeRef{Target: componentID("N"), Nullable: true},
			"/components/schemas/N/nullable", "no nullable keyword", ""},
		{"3.0 beside a $ref and a type, over an untyped target, which the type decides", "3.0.3",
			"{$ref: '#/components/schemas/Free', type: string, nullable: true}", "    Free: {}\n",
			ir.TypeRef{Target: "type/primitive/string", Nullable: true}, ir.TypeRef{Target: "type/primitive/string", Nullable: true},
			"", "", ""},
		{"3.0 beside a $ref and a type, over a target excluding null", "3.0.3",
			"{$ref: '#/components/schemas/Plain', type: string, nullable: true}", "",
			inferred(componentID("Plain")), ir.TypeRef{Target: componentID("Plain")}, at + "/nullable",
			"lands on excludes null", ""},
		// Two references in one conjunction leave the policy nothing to widen:
		// it reads a null as one reference or null.
		{"3.0 beside a $ref, a type and an allOf excluding null, which compose", "3.0.3",
			"{$ref: '#/components/schemas/Free', type: object, nullable: true, allOf: [{$ref: '#/components/schemas/Pet'}]}",
			"    Free: {}\n",
			ir.TypeRef{Target: anonymous}, ir.TypeRef{Target: anonymous}, "", "", ""},
		{"3.1 in an allOf entry of the target a $ref lands on", "3.1.0", "{$ref: '#/components/schemas/N'}",
			"    N: {allOf: [{type: string, nullable: true}]}\n",
			inferred(componentID("N")), ir.TypeRef{Target: componentID("N")}, "/components/schemas/N/allOf/0/nullable",
			"no nullable keyword", ""},
		{"3.1 a type array beside a $ref to a target admitting null", "3.1.0",
			`{$ref: '#/components/schemas/N', type: [string, "null"]}`, "    N: {type: [string, \"null\"]}\n",
			ir.TypeRef{Target: componentID("N"), Nullable: true}, ir.TypeRef{Target: componentID("N"), Nullable: true}, "", "", ""},
		{"3.1 beside an alias's $ref, over an alias narrowing what it lands on", "3.1.0",
			"{$ref: '#/components/schemas/Outer'}",
			"    Outer: {$ref: '#/components/schemas/Inner', nullable: true}\n" +
				"    Inner: {$ref: '#/components/schemas/End', type: [string]}\n    End: {type: [string, \"null\"]}\n",
			inferred(componentID("Outer")), ir.TypeRef{Target: componentID("Outer")}, "/components/schemas/Outer/nullable",
			"no nullable keyword", ""},
		{"3.1 beside an expanded $dynamicRef", "3.1.0", "{$dynamicRef: '#node', nullable: true}",
			"    Node: {$dynamicAnchor: node, type: string}\n",
			inferred(componentID("Node")), ir.TypeRef{Target: componentID("Node")}, at + "/nullable", "no nullable keyword", ""},
		{"3.1 beside a union", "3.1.0", "{nullable: true, oneOf: [{type: string}, {type: integer}]}", "",
			inferred(anonymous), ir.TypeRef{Target: anonymous}, at + "/nullable", "no nullable keyword", ""},
		{"3.1 on a null branch beside one other", "3.1.0",
			"{oneOf: [{$ref: '#/components/schemas/Plain'}, {type: object, enum: [null], nullable: true}]}", "",
			inferred(componentID("Plain")), ir.TypeRef{Target: anonymous}, at + "/oneOf/1/nullable", "no nullable keyword", ""},
		{"3.1 on a null branch beside one admitting null", "3.1.0",
			`{anyOf: [{type: object, enum: [null], nullable: true}, {type: [string, "null"]}]}`, "",
			ir.TypeRef{Target: primitive(ir.PrimitiveString), Nullable: true}, ir.TypeRef{Target: anonymous},
			at + "/anyOf/0/nullable", "no nullable keyword", ""},
		{"3.1 on a null branch beside two others", "3.1.0",
			"{oneOf: [{$ref: '#/components/schemas/Plain'}, {$ref: '#/components/schemas/Pet'}, " +
				"{type: object, enum: [null], nullable: true}]}", "",
			inferred(anonymous), ir.TypeRef{Target: anonymous}, at + "/oneOf/2/nullable", "no nullable keyword", ""},
		{"3.1 on each branch of a union of null", "3.1.0", "{oneOf: [{type: object, enum: [null], nullable: true}]}", "",
			inferred(anonymous), ir.TypeRef{Target: anonymous}, at + "/oneOf/0/nullable", "no nullable keyword", ""},
		{"3.0 on a null branch, declared", "3.0.3",
			"{oneOf: [{$ref: '#/components/schemas/Plain'}, {type: object, enum: [null], nullable: true}]}", "",
			ir.TypeRef{Target: componentID("Plain"), Nullable: true}, ir.TypeRef{Target: componentID("Plain"), Nullable: true},
			"", "", ""},
		{"3.1 beside a union and the properties it intersects with", "3.1.0",
			"{type: object, nullable: true, properties: {k: {type: string}}, " +
				"oneOf: [{$ref: '#/components/schemas/Pet'}, {type: object}]}", "",
			inferred(anonymous), ir.TypeRef{Target: anonymous}, at + "/nullable", "no nullable keyword", ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			src := openapitest.HolderSpec(testCase.version, testCase.p, testCase.rest)
			for _, off := range []bool{false, true} {
				doc, diags := compileNullable(t, src, off)
				want, reports := testCase.on, openapitest.PointersOf(diags, diag.InferredNullable)
				if off {
					want = testCase.off
				}
				assert.Equal(t, want, holderP(t, doc), "policy off: %v", off)
				if off || testCase.report == "" {
					assert.Empty(t, reports, "policy off: %v", off)
					continue
				}
				wantReports := []jsontext.Pointer{testCase.report}
				if testCase.also != "" {
					wantReports = append(wantReports, testCase.also)
				}
				assert.Equal(t, wantReports, reports)
				assert.Contains(t, diagMessage(diags, diag.InferredNullable), testCase.why)
			}
		})
	}
}

// TestNullableInference_OnlyABooleanStatesNull pins what a `nullable` must hold
// to state a null: the boolean true. At 3.1 and 3.2, which define no keyword,
// the policy reads it as it does at 3.0.3: a string the parser decodes as true,
// a YAML 1.1 truth word quoted or plain, states none, as any other value
// (GitHub #2007).
func TestNullableInference_OnlyABooleanStatesNull(t *testing.T) {
	t.Parallel()
	stated := map[string]bool{"true": true, "True": true}
	written := []string{`"yes"`, `"Yes"`, `"YES"`, `"on"`, `"On"`, `"y"`, `"true"`, `"True"`, `"false"`, `"x"`,
		`"1"`, "!!str true", "1", "0", "null", "[true]", "{a: 1}", "yes", "on", "true", "True", "false"}
	for _, version := range []string{"3.0.3", "3.1.0", "3.2.0"} {
		for _, value := range written {
			doc, diags := compileNullable(t, openapitest.HolderSpec(version, "{type: string, nullable: "+value+"}", ""), false)
			typeRef := holderP(t, doc)
			assert.Equal(t, stated[value], typeRef.Nullable, "%s nullable: %s", version, value)
			inferred := stated[value] && version != "3.0.3"
			assert.Equal(t, inferred, typeRef.Inferred != "", "%s nullable: %s", version, value)
			assert.Equal(t, inferred, openapitest.HasDiagCodeAt(diags, diag.InferredNullable,
				"/components/schemas/Holder/properties/p/nullable"), "%s nullable: %s", version, value)
		}
	}
}

// TestNullableInference_AnEnumsNullMemberFollowsTheReadingInForce pins the one
// lowering besides a reference's bit that asks whether a schema admits null: a
// null member lifts off an enum onto the reference only where the reading the
// policy selects admits null. On, the 3.1 schema below admits it, and its
// reference is nullable; off, its type excludes null, so the member admits
// nothing and is reported where it is written. Either way the null is no member
// (docs/compilers/openapi.md#enum-const).
func TestNullableInference_AnEnumsNullMemberFollowsTheReadingInForce(t *testing.T) {
	t.Parallel()
	src := openapitest.HolderSpec("3.1.0", "{type: string, nullable: true, enum: [a, null]}", "")
	at := ir.TypeID("type/anonymous/components/schemas/Holder/properties/p")
	const member = "/components/schemas/Holder/properties/p/enum/1"

	for _, disabled := range []bool{false, true} {
		doc, diags := compileNullable(t, src, disabled)
		enum, ok := doc.Types[at].(*ir.Enum)
		require.True(t, ok, "the null member is no member, the policy disabled: %v", disabled)
		require.Len(t, enum.Members, 1)
		assert.Equal(t, "a", enum.Members[0].Value.String)
		holder, ok := doc.Types["type/openapi/components/schemas/Holder"].(*ir.Model)
		require.True(t, ok)
		assert.Equal(t, !disabled, holder.Properties[0].Type.Nullable, "the reference admits null only under the policy")
		assert.Equal(t, disabled, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, member),
			"the null is reported as admitting nothing only where the reading excludes it")
	}
}

// chainSpec is a document of the version whose Holder.p reaches end through n
// aliases, each a bare $ref to the one before.
func chainSpec(version, end string, n int) string {
	var builder strings.Builder
	builder.WriteString("    End: " + end + "\n")
	prev := "End"
	for i := range n {
		fmt.Fprintf(&builder, "    A%d: {$ref: '#/components/schemas/%s'}\n", i, prev)
		prev = fmt.Sprintf("A%d", i)
	}
	return openapitest.HolderSpec(version, "{$ref: '#/components/schemas/"+prev+"'}", builder.String())
}

// TestNullableInference_ALongChainOfAliasesReadsAsAShortOne pins how a $ref's
// chain is read: hop by hop, so each alias's keywords count, and at any
// length, so a long chain keeps the null its end admits.
func TestNullableInference_ALongChainOfAliasesReadsAsAShortOne(t *testing.T) {
	t.Parallel()
	for _, n := range []int{1, maxChainProbe} {
		last := componentID(fmt.Sprintf("A%d", n-1))
		doc, _ := compileNullable(t, chainSpec("3.0.3", "{type: string, nullable: true}", n), true)
		assert.Equal(t, ir.TypeRef{Target: last, Nullable: true}, holderP(t, doc), "a 3.0 end through %d aliases", n)
		doc, _ = compileNullable(t, chainSpec("3.1.0", "{type: string, nullable: true}", n), false)
		assert.Equal(t, inferred(last), holderP(t, doc), "a 3.1 end through %d aliases", n)
	}
}

// maxChainProbe is a chain longer than the walk's whole budget.
const maxChainProbe = 300

// TestAllOf_NullabilityFollowsTheConjuncts pins that a composition over a
// null-admitting conjunct reads as nullable at every usage naming it, and that
// the bit is derived from the conjuncts rather than asserted. A composition
// declares no nullability of its own and Model.Base carries no Nullable bit, so
// the null would otherwise be recorded nowhere (GitHub #279).
//
// WrapPlain and WrapBoth keep the rule from being "a conjunction is nullable":
// a conjunct declaring `type: object` forbids null, and one forbidding conjunct
// decides the conjunction however many of its siblings admit it.
func TestAllOf_NullabilityFollowsTheConjuncts(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    NullableName: {type: [string, "null"]}
    NullableModel:
      type: [object, "null"]
      properties: {a: {type: string}}
    PlainModel:
      type: object
      properties: {b: {type: string}}
    WrapScalar: {allOf: [{$ref: '#/components/schemas/NullableName'}]}
    WrapModel: {allOf: [{$ref: '#/components/schemas/NullableModel'}]}
    WrapPlain: {allOf: [{$ref: '#/components/schemas/PlainModel'}]}
    WrapBoth:
      allOf:
        - {$ref: '#/components/schemas/NullableModel'}
        - {$ref: '#/components/schemas/PlainModel'}
    Holder:
      type: object
      properties:
        direct: {$ref: '#/components/schemas/NullableName'}
        viaAllOf: {$ref: '#/components/schemas/WrapScalar'}
        directModel: {$ref: '#/components/schemas/NullableModel'}
        viaAllOfModel: {$ref: '#/components/schemas/WrapModel'}
        viaAllOfPlain: {$ref: '#/components/schemas/WrapPlain'}
        viaAllOfBoth: {$ref: '#/components/schemas/WrapBoth'}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	holder, ok := typeByName(doc, "Holder").(*ir.Model)
	require.True(t, ok, "Holder is a model")
	properties := openapitest.PropertiesByWire(holder.Properties)
	require.Len(t, properties, 6)

	assert.True(t, properties["viaAllOf"].Type.Nullable, "a conjunction over a nullable scalar admits null")
	assert.Equal(t, properties["direct"].Type.Nullable, properties["viaAllOf"].Type.Nullable,
		"wrapping a nullable scalar in an allOf does not change what the position admits")
	assert.True(t, properties["viaAllOfModel"].Type.Nullable, "a conjunction over a nullable model admits null")
	assert.Equal(t, properties["directModel"].Type.Nullable, properties["viaAllOfModel"].Type.Nullable,
		"a model target has no second hop to recover the null from, so the conjunction must carry it")
	assert.False(t, properties["viaAllOfPlain"].Type.Nullable, "a conjunction over an object admits no null")
	assert.False(t, properties["viaAllOfBoth"].Type.Nullable,
		"one conjunct forbidding null decides the conjunction")

	// The bit lives on the usage, not on the conjunct: Base and Mixins name one
	// side of a conjunction, which is the rule conjoinBranch and fillAllOf share.
	// An allOf of one $ref saying nothing is the reference, and a component
	// owns the node over it: over a model admitting null, which no Base
	// carries, the alias whose Base is that use, null and all.
	alias, ok := typeByName(doc, "WrapModel").(*ir.Scalar)
	require.True(t, ok, "WrapModel is a use of NullableModel")
	require.NotNil(t, alias.Base)
	assert.Equal(t, ir.TypeRef{Target: componentID("NullableModel"), Nullable: true}, *alias.Base)
	for _, name := range []string{"WrapPlain"} {
		model, isModel := typeByName(doc, name).(*ir.Model)
		require.True(t, isModel, "%s is a model", name)
		require.NotNil(t, model.Base, "%s composes a sole $ref as its Base", name)
		assert.False(t, model.Base.Nullable, "%s.Base names a conjunct and carries no Nullable bit", name)
	}
	_, isModel := typeByName(doc, "WrapScalar").(*ir.Model)
	assert.False(t, isModel, "a conjunct admitting no object composes nothing")
}

// TestNullableInference_AnEntryWidensTheAllOfHoldingIt pins `nullable: true` on
// an inline entry writing no properties: under the policy it says what the
// keyword beside the allOf says, with one report at the keyword, whichever
// spelling of the entry admits it, its conjuncts disagreeing on another keyword
// or not, and the declared reading stays conjoined.
func TestNullableInference_AnEntryWidensTheAllOfHoldingIt(t *testing.T) {
	t.Parallel()
	const at = "/components/schemas/Holder/properties/p/allOf/1/nullable"
	for name, testCase := range map[string]struct {
		entries string
		version string
		widens  bool
		report  string
	}{
		"no type":   {"[{$ref: '#/components/schemas/Pet'}, {nullable: true}]", "3.0.3", true, "this schema writes none"},
		"a type":    {"[{$ref: '#/components/schemas/Plain'}, {type: string, nullable: true}]", "3.0.3", true, "another conjunct"},
		"an enum":   {"[{$ref: '#/components/schemas/Plain'}, {enum: [a, null], nullable: true}]", "3.0.3", true, "another conjunct"},
		"3.1":       {"[{$ref: '#/components/schemas/Plain'}, {nullable: true}]", "3.1.0", true, "no nullable keyword"},
		"a wrapper": {"[{$ref: '#/components/schemas/Pet'}, {allOf: [{nullable: true}]}]", "3.0.3", true, ""},
		"writing properties": {"[{$ref: '#/components/schemas/Pet'}, {nullable: true, properties: {a: {type: string}}}]",
			"3.0.3", false, ""},
		"disagreeing on another keyword": {"[{$ref: '#/components/schemas/Pet'}, {nullable: true, title: a}, {title: b}]", "3.0.3",
			true, "this schema writes none"},
		"false": {"[{$ref: '#/components/schemas/Pet'}, {nullable: false}]", "3.0.3", false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := openapitest.HolderSpec(testCase.version, "{allOf: "+testCase.entries+"}", "")
			doc, diags := compileNullable(t, src, false)
			got := holderP(t, doc)
			assert.Equal(t, testCase.widens, got.Nullable)
			assert.Equal(t, testCase.widens, got.Inferred != "", "the null is the policy's")
			if testCase.report != "" {
				assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.InferredNullable, ir.SeverityInfo, at), testCase.report)
			}
			off, _ := compileNullable(t, src, true)
			assert.False(t, holderP(t, off).Nullable, "the declared reading stays conjoined")
		})
	}
	src := openapitest.HolderSpec("3.0.3", "{allOf: [{$ref: '#/components/schemas/Pet'}, {nullable: true}]}", "")
	_, diags := compileNullable(t, src, false)
	assert.Len(t, withCode(diags, diag.InferredNullable), 1, "reported once, at the keyword")

	viaRef := openapitest.HolderSpec("3.0.3", "{$ref: '#/components/schemas/Wide'}",
		"    Wide: {allOf: [{$ref: '#/components/schemas/Plain'}, {type: string, nullable: true}]}\n")
	doc, diags := compileNullable(t, viaRef, false)
	assert.True(t, holderP(t, doc).Nullable, "a use reads the widening through its $ref")
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/Wide/allOf/1/nullable"},
		openapitest.PointersOf(diags, diag.InferredNullable), "reported once, where it is written")

	declared := openapitest.HolderSpec("3.0.3", "{allOf: [{type: string, nullable: true}]}", "")
	doc, diags = compileNullable(t, declared, false)
	assert.True(t, holderP(t, doc).Nullable)
	assert.Empty(t, holderP(t, doc).Inferred, "the version admits this null, so nothing reads it in")
	assert.Empty(t, withCode(diags, diag.InferredNullable))

	besideEnum := openapitest.HolderSpec("3.0.3", "{enum: [a], allOf: [{nullable: true}]}", "")
	doc, _ = compileNullable(t, besideEnum, false)
	assert.True(t, holderP(t, doc).Nullable, "an enum beside the allOf is what an entry speaking for it widens")
	assert.NotEmpty(t, holderP(t, doc).Inferred)

	besideType := openapitest.HolderSpec("3.0.3", "{type: string, allOf: [{description: d}, {nullable: true}]}", "")
	doc, diags = compileNullable(t, besideType, false)
	assert.True(t, holderP(t, doc).Nullable, "a type beside the allOf is what an entry speaking for it widens")
	assert.NotEmpty(t, holderP(t, doc).Inferred)
	assert.Len(t, withCode(diags, diag.InferredNullable), 1)
	doc, _ = compileNullable(t, besideType, true)
	assert.False(t, holderP(t, doc).Nullable)
	assert.Contains(t, propertyOf(t, doc, "Holder", "p").Unmodeled, "openapi:nullable", "and with the policy off it stays kept")

	// The `true` beside an entry's $ref is a conjunct of the position, as on an
	// entry of its own: it folds beside an entry writing none, and an entry
	// writing `false`, which at 3.0 equals the keyword left out, writes none.
	// The string beside the allOf excludes null, so the policy widens nothing.
	for name, testCase := range map[string]struct {
		entry, description string
		nullable           bool
	}{
		"nullable false": {"{nullable: false, description: d}", "d", false},
		"none":           {"{description: d}", "d", false},
	} {
		src := openapitest.HolderSpec("3.0.3",
			"{type: string, allOf: [{$ref: '#/components/schemas/Plain', nullable: true}, "+testCase.entry+"]}", "")
		doc, _ = compileNullable(t, src, false)
		assert.Equal(t, testCase.nullable, holderP(t, doc).Nullable, name)
		assert.Equal(t, testCase.description, propertyOf(t, doc, "Holder", "p").Docs.Description, name)
	}

	// A union beside the reference conjoins with it, so the policy widens
	// nothing there, however the union lowers.
	for name, testCase := range map[string]struct{ union, code string }{
		"degraded":    {"oneOf: [{$ref: '#/components/schemas/Pet'}], anyOf: [{$ref: '#/components/schemas/Toy'}]", diag.DegradedConstruct},
		"distributed": {"oneOf: [{$ref: '#/components/schemas/Pet'}, {$ref: '#/components/schemas/Toy'}]", diag.CompositionLowering},
	} {
		besideUnion := openapitest.HolderSpec("3.0.3", "{"+testCase.union+", allOf: [{$ref: '#/components/schemas/Pet'}, {nullable: true}]}",
			"    Toy: {type: object, properties: {kind: {type: string}}}\n")
		doc, diags = compileNullable(t, besideUnion, false)
		require.True(t, openapitest.HasDiagCodeAt(diags, testCase.code, "/components/schemas/Holder/properties/p"), name)
		assert.False(t, holderP(t, doc).Nullable, "%s: a union beside the reference widens nothing", name)
		assert.Empty(t, withCode(diags, diag.InferredNullable), name)
	}

	properties := openapitest.HolderSpec("3.0.3",
		"{allOf: [{$ref: '#/components/schemas/Pet'}, {nullable: true, properties: {a: {type: string}}}]}", "")
	doc, diags = compileNullable(t, properties, false)
	kept, ok := doc0Model(doc)
	require.True(t, ok)
	assert.NotContains(t, kept.Unmodeled, "openapi:nullable", "the policy reads the nullable, which widens nothing past the structure")
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.NullableNotApplied, "/components/schemas/Holder/properties/p/allOf/1/nullable"))

	off, offDiags := compileNullable(t, src, true)
	model, ok := doc0Model(off)
	require.True(t, ok)
	assert.Contains(t, model.Unmodeled, "openapi:nullable", "with the policy off nothing reads the keyword, so it stays")
	assert.Len(t, withCode(offDiags, diag.DegradedConstruct), 1)
}

// doc0Model is the node Holder's property property lowered to, as a model.
func doc0Model(doc *ir.Document) (*ir.Model, bool) {
	model, ok := doc.Types[componentID("Holder")].(*ir.Model)
	if !ok {
		return nil, false
	}
	property, ok := openapitest.PropertiesByWire(model.Properties)["p"]
	if !ok {
		return nil, false
	}
	target, ok := doc.Types[property.Type.Target].(*ir.Model)
	return target, ok
}

// TestConst_FixesWhetherTheValueSpaceHoldsNull pins that `const` decides null
// admission the way a non-empty `enum` does — it is the one-member spelling of
// the same keyword.
//
// `{type: [string, "null"], const: "a"}` is the const form of the enum case
// that used to overstate: the type array puts null in the type space and the
// const takes it back out of the value space, so the position does not admit
// it.
func TestConst_FixesWhetherTheValueSpaceHoldsNull(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    S:
      type: object
      properties:
        justNull: {const: null}
        narrowed: {type: [string, "null"], const: "a"}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := typeByName(doc, "S").(*ir.Model)
	require.True(t, ok, "S is a model")
	properties := openapitest.PropertiesByWire(model.Properties)
	require.Len(t, properties, 2)

	assert.True(t, properties["justNull"].Type.Nullable, "a const of null admits null")
	enum, isEnum := doc.Types[properties["justNull"].Type.Target].(*ir.Enum)
	require.True(t, isEnum, "the const lowers as an enum of null alone does")
	assert.Empty(t, enum.Members, "the null is the reference's")

	assert.False(t, properties["narrowed"].Type.Nullable,
		"a non-null const conjoins with the type array and takes the null back out")
}

func TestSchemaRef_NullableNormalization(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, version, schema string // YAML fragment under components/schemas/S/properties/p
		wantNullable          bool
		wantTarget            ir.TypeID
	}{
		{"3.0 nullable", "3.0.3", "{type: string, nullable: true}", true, "type/primitive/string"},
		{"3.1 type array", "3.1.0", `{type: [string, "null"]}`, true, "type/primitive/string"},
		{"plain", "3.1.0", "{type: string}", false, "type/primitive/string"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			spec := "openapi: " + testCase.version + "\n" +
				"info: {title: T, version: \"1\"}\n" +
				"paths: {}\n" +
				"components:\n" +
				"  schemas:\n" +
				"    S:\n" +
				"      type: object\n" +
				"      properties:\n" +
				"        p: " + testCase.schema + "\n"
			doc, diags := schema.LowerSpec(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)
			model, ok := doc.Types[componentID("S")].(*ir.Model)
			require.True(t, ok)
			require.Len(t, model.Properties, 1)
			assert.Equal(t, testCase.wantTarget, model.Properties[0].Type.Target)
			assert.Equal(t, testCase.wantNullable, model.Properties[0].Type.Nullable)
		})
	}
}

func TestSchema_Ref30NullableSiblings(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.0.3", `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target', nullable: true}
    Target: {type: string}
`)
	doc, diags := schema.LowerSpec(t, spec)
	require.NotNil(t, doc)
	_ = diags
	model := typeByName(doc, "Owner").(*ir.Model)
	assert.True(t, model.Properties[0].Type.Nullable, "3.0 nullable at a $ref site lifts to the ref")
}

// TestSchema_RefNullableAcrossSpellings pins that every spelling of "admits
// null" — 3.0 nullable: true, a 3.1 type array, and a oneOf/anyOf null branch —
// normalizes to the same Nullable bit at a $ref site, across direct refs,
// chained refs, sub-schema refs, array/scalar/union targets, and ref-site
// siblings, with negative controls for each shape (issue #28).
func TestSchema_RefNullableAcrossSpellings(t *testing.T) {
	t.Parallel()
	targetID := componentID("Target")
	midID := componentID("Mid")
	// A hoisted sub-schema lands in the anonymous namespace, not the component
	// one — the ref must resolve to that node, never to a synthesized name.
	subSchemaID := ir.TypeID("type/anonymous/components/schemas/Holder/properties/inner")
	cases := []struct {
		name         string
		version      string
		schemas      string
		wantNullable bool
		wantTarget   ir.TypeID
		message      string
	}{
		{
			name:    "3.0 direct ref to nullable object component",
			version: "3.0.3",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target'}
    Target: {type: object, nullable: true}
`,
			wantNullable: true,
			wantTarget:   targetID,
			message:      "3.0 nullable on the ref target lifts to the ref",
		},
		{
			name:    "3.1 direct ref to nullable object component (type array)",
			version: "3.1.0",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target'}
    Target: {type: [object, "null"]}
`,
			wantNullable: true,
			wantTarget:   targetID,
			message:      "3.1 type-array null on the ref target lifts to the ref",
		},
		{
			name:    "3.0 direct ref to plain component (negative control)",
			version: "3.0.3",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target'}
    Target: {type: object}
`,
			wantNullable: false,
			wantTarget:   targetID,
			message:      "a non-nullable 3.0 ref target stays non-nullable at the ref",
		},
		{
			name:    "3.1 direct ref to plain component (negative control)",
			version: "3.1.0",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target'}
    Target: {type: object}
`,
			wantNullable: false,
			wantTarget:   targetID,
			message:      "a non-nullable 3.1 ref target stays non-nullable at the ref",
		},
		{
			name:    "3.0 chained ref lifts nullability from the base",
			version: "3.0.3",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Mid'}
    Mid: {$ref: '#/components/schemas/Base'}
    Base: {type: object, nullable: true}
`,
			wantNullable: true,
			wantTarget:   midID,
			message:      "3.0 nullable on a chain's base lifts through Mid to the ref",
		},
		{
			name:    "3.1 chained ref lifts nullability from the base (type array)",
			version: "3.1.0",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Mid'}
    Mid: {$ref: '#/components/schemas/Base'}
    Base: {type: [object, "null"]}
`,
			wantNullable: true,
			wantTarget:   midID,
			message:      "3.1 type-array null on a chain's base lifts through Mid to the ref",
		},
		{
			name:    "3.0 ref to a nullable non-component sub-schema",
			version: "3.0.3",
			schemas: `    Holder:
      type: object
      properties:
        inner: {type: object, nullable: true}
    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Holder/properties/inner'}
`,
			wantNullable: true,
			wantTarget:   subSchemaID,
			message:      "3.0 nullable on a non-component sub-schema lifts to a ref at its pointer",
		},
		{
			name:    "3.1 ref to a nullable non-component sub-schema (type array)",
			version: "3.1.0",
			schemas: `    Holder:
      type: object
      properties:
        inner: {type: [object, "null"]}
    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Holder/properties/inner'}
`,
			wantNullable: true,
			wantTarget:   subSchemaID,
			message:      "3.1 type-array null on a non-component sub-schema lifts to a ref at its pointer",
		},
		{
			name:    "3.1 nullable array component via ref",
			version: "3.1.0",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target'}
    Target: {type: [array, "null"], items: {type: string}}
`,
			wantNullable: true,
			wantTarget:   targetID,
			message:      "3.1 type-array null on a nullable array component lifts to the ref",
		},
		{
			name:    "3.1 nullable scalar component via ref",
			version: "3.1.0",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target'}
    Target: {type: [string, "null"]}
`,
			wantNullable: true,
			wantTarget:   targetID,
			message:      "3.1 type-array null on a nullable scalar component lifts to the ref",
		},
		{
			name:    "3.1 ref-site sibling type array widens a target excluding null",
			version: "3.1.0",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target', type: ["null"]}
    Target: {type: string}
`,
			wantNullable: true,
			wantTarget:   targetID,
			message:      "the nullable-inference policy reads a null beside the $ref as a nullable reference",
		},
		{
			name:    "3.1 ref-site sibling type array conjoins with a target admitting null",
			version: "3.1.0",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target', type: [string, "null"]}
    Target: {type: [string, "null"]}
`,
			wantNullable: true,
			wantTarget:   targetID,
			message:      "both conjuncts admit null, so the usage does",
		},
		{
			name:    "3.1 ref-site sibling type narrows a target admitting null",
			version: "3.1.0",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target', type: [string]}
    Target: {type: [string, "null"]}
`,
			wantNullable: false,
			wantTarget:   targetID,
			message:      "a sibling type without null takes it out of what the target admits",
		},
		{
			name:    "3.1 non-null ref-site sibling type array (negative control)",
			version: "3.1.0",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target', type: [string]}
    Target: {type: string}
`,
			wantNullable: false,
			wantTarget:   targetID,
			message:      "a $ref-site type array without null leaves the ref non-nullable",
		},
		{
			name:    "3.1 ref to a collapsed oneOf null component",
			version: "3.1.0",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target'}
    Target:
      oneOf: [{type: string}, {type: "null"}]
`,
			wantNullable: true,
			wantTarget:   targetID,
			message:      "a oneOf null branch that collapses to nullable X lifts to the ref",
		},
		{
			name:    "3.1 ref to a multi-branch union with a null branch",
			version: "3.1.0",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target'}
    Target:
      oneOf: [{type: string}, {type: integer}, {type: "null"}]
`,
			wantNullable: true,
			wantTarget:   targetID,
			message:      "a null branch stripped from a Union lifts to the ref, not into the variants",
		},
		{
			name:    "3.1 ref to an anyOf null component",
			version: "3.1.0",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target'}
    Target:
      anyOf: [{type: object}, {type: "null"}]
`,
			wantNullable: true,
			wantTarget:   targetID,
			message:      "an anyOf null branch lifts to the ref just as a oneOf one does",
		},
		{
			name:    "3.1 ref to a union without a null branch (negative control)",
			version: "3.1.0",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target'}
    Target:
      oneOf: [{type: string}, {type: integer}]
`,
			wantNullable: false,
			wantTarget:   targetID,
			message:      "a union with no null branch stays non-nullable at the ref",
		},
		{
			name:    "3.1 ref to a null branch intersected by structural siblings",
			version: "3.1.0",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target'}
    Target:
      type: object
      properties: {a: {type: string}}
      oneOf: [{type: string}, {type: "null"}]
`,
			wantNullable: true,
			wantTarget:   targetID,
			message: "no branch lives beside the body, and the nullable-inference policy lifts the null branch's null, " +
				"so the position is null alone",
		},
		{
			name:    "3.1 ref to a closed enum with a null branch sibling",
			version: "3.1.0",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target'}
    Target:
      enum: ["open", "closed"]
      oneOf: [{type: string}, {type: "null"}]
`,
			wantNullable: false,
			wantTarget:   targetID,
			message:      "an enum with no null member must not read as nullable through a $ref",
		},
		{
			name:    "3.1 ref to a nullable enum component",
			version: "3.1.0",
			schemas: `    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Target'}
    Target:
      type: [string, "null"]
      enum: [red, green, null]
`,
			wantNullable: true,
			wantTarget:   targetID,
			// The bit comes from the type array, so this row covers the spelling
			// rather than the enum lowering; that the same declaration is also an
			// Enum of its non-null members is TestEnum_NullMemberNormalizesToNullable
			// and the nullable-enum-31 conformance case.
			message: "a nullable enum target reads as nullable at a $ref like every other null spelling",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			spec := openapitest.ComponentSpecVer(testCase.version, testCase.schemas)
			doc, diags := schema.LowerSpec(t, spec)
			openapitest.RequireNoErrorDiags(t, diags)
			model := typeByName(doc, "Owner").(*ir.Model)
			require.Len(t, model.Properties, 1)
			assert.Equal(t, testCase.wantNullable, model.Properties[0].Type.Nullable, testCase.message)
			assert.Equal(t, testCase.wantTarget, model.Properties[0].Type.Target,
				"ref resolves to the expected target")
		})
	}
}

// TestSchema_NullabilityAgreesAcrossEnumSpellings pins that a value set and a
// type keyword conjoin, and that both ways of writing the same conjunction get
// the same answer (GitHub #288).
//
// `{type: [string, "null"], enum: [red, green]}` and
// `{enum: [red, green], oneOf: [{type: string}, {type: "null"}]}` say one
// thing: null is in the type space and out of the value space, so the position
// does not admit it.
//
// Both members of a pair share one document so "the same schema, two spellings"
// is a property of one compile. The admitting pair is there because a predicate
// hardcoded either way fails exactly one of the two.
func TestSchema_NullabilityAgreesAcrossEnumSpellings(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    S:
      type: object
      properties:
        excludedByType: {type: [string, "null"], enum: [red, green]}
        excludedByUnion: {enum: [red, green], oneOf: [{type: string}, {type: "null"}]}
        admittedByType: {type: [string, "null"], enum: [red, green, null]}
        admittedByUnion: {enum: [red, green, null], oneOf: [{type: string}, {type: "null"}]}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := typeByName(doc, "S").(*ir.Model)
	require.True(t, ok, "S is a model")
	properties := openapitest.PropertiesByWire(model.Properties)
	require.Len(t, properties, 4)

	pairs := []struct {
		name, typeSpelling, unionSpelling string
		want                              bool
	}{
		{"an enum listing no null member", "excludedByType", "excludedByUnion", false},
		{"an enum listing one", "admittedByType", "admittedByUnion", true},
	}
	for _, p := range pairs {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			got := properties[p.typeSpelling].Type.Nullable
			assert.Equal(t, p.want, got, "the enum decides whether the position admits null")
			assert.Equal(t, got, properties[p.unionSpelling].Type.Nullable,
				"the type-array and oneOf spellings of one constraint must agree")
		})
	}
}

// TestSchema_RefNullableMatchesInlineForUnionSiblings pins that one schema body
// lowers to the same Nullable bit whether it is written inline or reached
// through a $ref. The $ref site recomputes nullability, so it is the one place
// that can drift from the inline rule for a union carrying structural siblings.
func TestSchema_RefNullableMatchesInlineForUnionSiblings(t *testing.T) {
	t.Parallel()
	// Both positions are built from one body string, so "the same schema" is
	// structural rather than two hand-copied blocks that could drift apart.
	const body = `type: object
properties: {a: {type: string}}
oneOf: [{type: string}, {type: "null"}]`
	indent := func(n int) string {
		pad := strings.Repeat(" ", n)
		return pad + strings.ReplaceAll(body, "\n", "\n"+pad) + "\n"
	}
	spec := openapitest.ComponentSpec("    Target:\n" + indent(6) +
		`    Owner:
      type: object
      properties:
        viaRef: {$ref: '#/components/schemas/Target'}
        inline:
` + indent(10))
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model := typeByName(doc, "Owner").(*ir.Model)
	properties := openapitest.PropertiesByWire(model.Properties)
	require.Len(t, properties, 2)

	assert.Equal(t, properties["inline"].Type.Nullable, properties["viaRef"].Type.Nullable,
		"the same body must not change nullability by being reached through a $ref")
	assert.True(t, properties["viaRef"].Type.Nullable,
		"no branch lives beside the body, so the policy's lift of the null branch leaves null alone in both spellings")
	assert.Equal(t, ir.Inferred("nullable-inference"), properties["viaRef"].Type.Inferred, "the policy's null is marked")
}

// TestSchema_RefNullableAtNonPropertyPosition pins that the lifted bit reaches
// a $ref used as a list element, not just a model property.
func TestSchema_RefNullableAtNonPropertyPosition(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Owner:
      type: object
      properties:
        p:
          type: array
          items: {$ref: '#/components/schemas/Target'}
    Target:
      oneOf: [{type: string}, {type: integer}, {type: "null"}]
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	list, ok := doc.Types["type/anonymous/components/schemas/Owner/properties/p"].(*ir.List)
	require.True(t, ok)
	assert.True(t, list.ElementType.Nullable,
		"a nullable union target lifts to the ref wherever it is used, including a list element")
	assert.Equal(t, componentID("Target"), list.ElementType.Target)
}

// TestNullAlone_ReadsTheSchemasOwnKeywords holds the predicate a schema of null
// alone and a union's null branch are read by
// (docs/compilers/openapi.md#null-alone): own keywords leaving no value but
// null, a type of null alone deciding over an enum beside it, and a null
// admitted as the policy in force reads it. A schema writing a $ref or a
// combinator beside them admits what those do too, so it is none, whatever its
// own keywords say, and so is one writing an empty enum.
func TestNullAlone_ReadsTheSchemasOwnKeywords(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		version, schema string
		on, off         bool // the predicate with the nullable-inference policy on and off
	}{
		{version: "3.1.0", schema: `{type: "null"}`, on: true, off: true},
		{version: "3.1.0", schema: `{type: ["null"]}`, on: true, off: true},
		{version: "3.1.0", schema: `{enum: [null]}`, on: true, off: true},
		{version: "3.0.3", schema: `{enum: [null, null]}`, on: true, off: true},
		{version: "3.1.0", schema: `{const: null}`, on: true, off: true},
		{version: "3.1.0", schema: `{type: "null", enum: [null]}`, on: true, off: true},
		{version: "3.1.0", schema: `{type: [string, "null"], enum: [null]}`, on: true, off: true},
		{version: "3.1.0", schema: `{type: "null", description: d, x-a: 1}`, on: true, off: true},
		{version: "3.0.3", schema: `{type: object, enum: [null], nullable: true}`, on: true, off: true},
		{version: "3.1.0", schema: `{type: object, enum: [null], nullable: true}`, on: true},
		{version: "3.1.0", schema: `{}`},
		{version: "3.0.3", schema: `{nullable: true}`},
		{version: "3.1.0", schema: `{type: [string, "null"]}`},
		{version: "3.1.0", schema: `{type: string, enum: [null]}`},
		{version: "3.1.0", schema: `{type: string, const: null}`},
		{version: "3.1.0", schema: `{type: "null", enum: [null, a]}`, on: true, off: true},
		{version: "3.1.0", schema: `{type: "null", enum: [a]}`},
		{version: "3.1.0", schema: `{type: "null", enum: []}`},
		{version: "3.1.0", schema: `{const: null, enum: [null, a]}`},
		{version: "3.1.0", schema: `{$ref: '#/components/schemas/Nil'}`},
		{version: "3.1.0", schema: `{$ref: '#/components/schemas/Str', type: "null"}`},
		{version: "3.1.0", schema: `{type: "null", allOf: [{description: d}]}`},
		{version: "3.1.0", schema: `{type: "null", oneOf: [{type: string}]}`},
		{version: "3.1.0", schema: `{type: "null", anyOf: [{type: string}]}`},
		{version: "3.1.0", schema: `{type: "null", $dynamicRef: '#node'}`},
	} {
		t.Run(testCase.version+" "+testCase.schema, func(t *testing.T) {
			t.Parallel()
			src := openapitest.ComponentSpecVer(testCase.version, "    Nil: {type: \"null\"}\n    Str: {type: string}\n"+
				"    Node: {$dynamicAnchor: node, type: string}\n    S: "+testCase.schema+"\n")
			for _, off := range []bool{false, true} {
				lowerer, _ := schema.LoweredWith(t, src, schemactx.Policy{NullableInference: schemactx.NullableInference{Disabled: off}})
				jsonSchema, ok := lowerer.Doc.Components.GetSchemas().Get("S")
				require.True(t, ok)
				want := testCase.on
				if off {
					want = testCase.off
				}
				assert.Equal(t, want, schema.NullAlone(lowerer.Ctx, lowerer.Ctx.Statements().Of(jsonSchema).Schema), "policy off: %v", off)
			}
		})
	}
}
