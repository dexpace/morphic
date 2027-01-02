// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// refinementTargets are what the refinements below name: an object, a string
// saying everything a use can inherit, a port, an enum, and a list.
const refinementTargets = `    Owner: {type: object, properties: {id: {type: string}}}
    Str: {type: string, maxLength: 64, title: A string, description: from the target}
    Port: {type: integer}
    Mode: {type: string, enum: [get, set], description: mode doc}
    Names: {type: array, items: {type: string}}
    Mail: {type: string, format: email}
    MailToo: {allOf: [{type: string, format: email}]}
    Int32: {type: integer, format: int32}
    OneOf: {oneOf: [{type: string}, {type: integer}]}
    AnyOf: {anyOf: [{type: string}, {type: integer}]}
`

// positionsDoc is a 3.0 document of targets, with written, a schema, at every
// position the compiler lowers one at.
func positionsDoc(targets, written string) string {
	return fmt.Sprintf(`openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /p/{id}:
    post:
      operationId: op
      parameters:
        - {name: id, in: path, required: true, schema: %[2]s}
      requestBody:
        content:
          application/json: {schema: %[2]s}
      responses:
        '200':
          description: ok
          headers:
            X-H: {schema: %[2]s}
          content:
            application/json: {schema: %[2]s}
components:
  schemas:
%[1]s    Holder:
      type: object
      properties:
        f: %[2]s
    Bag: {type: object, properties: {k: {type: string}}, additionalProperties: %[2]s}
    Items: {type: array, items: %[2]s}
    Variants: {oneOf: [%[2]s, {type: boolean}]}
    Named: %[2]s
`, targets, written)
}

// positionRefs returns the reference each position of positionsDoc lowered to,
// carriers and the rest apart, since they hold what a position writes in two
// different places.
func positionRefs(t *testing.T, doc *ir.Document) (carriers, nodes map[string]ir.TypeRef) {
	t.Helper()
	operation := openapitest.FindOperation(t, doc, "op")
	param, ok := openapitest.ParamBySource(operation, "id")
	require.True(t, ok, "the operation declares id")
	require.Len(t, operation.Responses, 1)
	require.Len(t, operation.Responses[0].Headers, 1)
	require.NotNil(t, operation.Request)
	require.NotNil(t, operation.Responses[0].Payload)
	items, ok := typeByName(doc, "Items").(*ir.List)
	require.True(t, ok, "Items lowers to a list")
	union, ok := typeByName(doc, "Variants").(*ir.Union)
	require.True(t, ok, "Variants lowers to a union")
	bag, ok := typeByName(doc, "Bag").(*ir.Model)
	require.True(t, ok, "Bag lowers to a model")
	require.NotNil(t, bag.AdditionalProperties)
	require.NotNil(t, bag.AdditionalProperties.Value, "Bag types every key")
	carriers = map[string]ir.TypeRef{
		"property":  propertyOf(t, doc, "Holder", "f").Type,
		"parameter": param.Type,
		"header":    operation.Responses[0].Headers[0].Type,
	}
	nodes = map[string]ir.TypeRef{
		"request":  operation.Request.Contents[0].Type,
		"response": operation.Responses[0].Payload.Contents[0].Type,
		"map":      *bag.AdditionalProperties.Value,
		"items":    items.ElementType,
		"variant":  union.Variants[0].Type,
	}
	return carriers, nodes
}

// aliasAt returns the alias a position's reference names.
func aliasAt(t *testing.T, doc *ir.Document, ref ir.TypeRef) *ir.Scalar {
	t.Helper()
	alias, ok := doc.Types[ref.Target].(*ir.Scalar)
	require.True(t, ok, "%s lowers to an alias, not %T", ref.Target, doc.Types[ref.Target])
	require.NotNil(t, alias.Base)
	return alias
}

// noDegradation requires a compile of a clean refinement to report nothing of
// it being kept.
func noDegradation(t *testing.T, diags []ir.Diagnostic) {
	t.Helper()
	assert.Empty(t, withCode(diags, diag.DegradedConstruct), "nothing is kept verbatim")
	assert.Empty(t, withCode(diags, diag.InferredNullable), "and nothing read in")
}

// TestRefinement_AnAnnotationOnlyEntryLandsTyped is what GitHub #660 asks: the
// entry of an allOf refining a $ref lands where the sibling spelling lands, on
// a model decorator where the target is an object, and on the reference itself
// where it is not.
func TestRefinement_AnAnnotationOnlyEntryLandsTyped(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", refinementTargets+`    Holder:
      type: object
      properties:
        owner:
          allOf:
            - $ref: '#/components/schemas/Owner'
            - {nullable: true, readOnly: true, description: The owner}
        zone_id:
          allOf:
            - $ref: '#/components/schemas/Str'
            - {description: The zone ID, maxLength: 32}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, withCode(diags, diag.DegradedConstruct), "nothing is left to keep verbatim")

	owner := propertyOf(t, doc, "Holder", "owner")
	model, ok := doc.Types[owner.Type.Target].(*ir.Model)
	require.True(t, ok, "an object target keeps its composition")
	require.NotNil(t, model.Base)
	assert.Equal(t, componentID("Owner"), model.Base.Target)
	assert.Equal(t, "The owner", model.Docs.Description)
	assert.Empty(t, model.Unmodeled)
	assert.True(t, owner.Type.Nullable)
	assert.NotEmpty(t, owner.Type.Inferred, "the null is the policy's reading")
	assert.Equal(t, []ir.Lifecycle{ir.LifecycleRead, ir.LifecycleDelete, ir.LifecycleQuery}, owner.Visibility.Only)
	assert.Len(t, withCode(diags, diag.InferredNullable), 1, "reported once")

	zone := propertyOf(t, doc, "Holder", "zone_id")
	assert.Equal(t, componentID("Str"), zone.Type.Target, "the position is a use of the string")
	assert.Equal(t, "The zone ID", zone.Docs.Description, "over the target's")
	assert.Equal(t, "A string", zone.Docs.Summary, "and the target's where it writes none")
	require.NotNil(t, zone.Constraints)
	require.NotNil(t, zone.Constraints.MaxLength)
	assert.Equal(t, int64(32), *zone.Constraints.MaxLength)
	assert.Empty(t, zone.Unmodeled)
}

// TestRefinement_PrimitiveEntriesLowerToTheirIntersection is GitHub #1043:
// every entry a kind, the position is the narrowest of them, in either order.
func TestRefinement_PrimitiveEntriesLowerToTheirIntersection(t *testing.T) {
	t.Parallel()
	for name, entries := range map[string]string{
		"narrowest last":      "[{type: integer}, {type: integer, format: int32}]",
		"narrowest first":     "[{type: integer, format: int32}, {type: integer}]",
		"beside number":       "[{type: number}, {type: integer, format: int32}]",
		"beside the top type": "[{}, {type: integer, format: int32}]",
		"a number's width":    "[{type: integer}, {type: number, format: int32}]",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", "    Prim: {allOf: "+entries+"}\n"))
			assert.Empty(t, diags, "the entries narrow to one kind")
			alias, ok := typeByName(doc, "Prim").(*ir.Scalar)
			require.True(t, ok, "Prim is a named scalar, not %T", typeByName(doc, "Prim"))
			require.NotNil(t, alias.Base)
			primitive, ok := doc.Types[alias.Base.Target].(*ir.Primitive)
			require.True(t, ok)
			assert.Equal(t, ir.PrimitiveInt32, primitive.PrimitiveKind)
		})
	}
}

// TestRefinement_AUnionEntryIsAConjunct pins a oneOf or anyOf written as an
// allOf entry where the conjuncts admit no object, read as
// docs/compilers/openapi.md#allof-refinement reads any conjunct. Beside a
// narrower one it lowers to the intersection, at a property as at a component;
// a branch sharing no kind with that conjunct is dead, so the union holding it
// is kept whole, its dead branches reported; a branch's bound, pattern or
// annotation says more, so it stays with its branch. Where it is the narrowest,
// it is the principal, at the position, and where it shares no value with the
// rest, the allOf composes.
func TestRefinement_AUnionEntryIsAConjunct(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", refinementTargets+`    Value:
      allOf:
        - anyOf: [{type: string}, {type: number}, {type: boolean}]
        - {type: string, maxLength: 1000}
    ValueString: {type: string, maxLength: 1000}
    ByRef: {allOf: [{oneOf: [{type: integer}, {$ref: '#/components/schemas/Owner'}, {type: string}]}, {$ref: '#/components/schemas/Str'}]}
    TwoMatch: {allOf: [{oneOf: [{type: string}, {type: string, maxLength: 3}]}, {type: string, format: uuid}]}
    BothWithin: {allOf: [{oneOf: [{type: string}, {type: string, format: uuid}]}, {type: string, format: uuid}]}
    FormatNotHeld: {allOf: [{anyOf: [{type: string, format: uuid}, {type: integer}]}, {type: string}]}
    Overlapping: {allOf: [{oneOf: [{type: string}, {type: string, format: date}]}, {$ref: '#/components/schemas/Str'}]}
    Disjoint: {allOf: [{anyOf: [{type: string}, {type: integer}]}, {type: boolean}]}
    Widest: {allOf: [{anyOf: [{type: string}, {type: integer}]}, {description: either}]}
    Bounded: {allOf: [{anyOf: [{type: string, maxLength: 5}, {type: integer}]}, {type: string, maxLength: 1000}]}
    BoundedOne: {allOf: [{oneOf: [{type: string, maxLength: 5}, {type: integer}]}, {type: string, maxLength: 1000}]}
    Patterned: {allOf: [{anyOf: [{type: string, pattern: '^a'}, {type: integer}]}, {type: string, maxLength: 1000}]}
    Described: {allOf: [{anyOf: [{type: string, description: a word}, {type: integer}]}, {type: string, maxLength: 1000}]}
    BesideDecides: {type: string, maxLength: 1000, allOf: [{anyOf: [{type: string}, {type: integer}]}]}
    SameText: {allOf: [{oneOf: [{type: string, maxLength: 5}, {type: integer}]}, {type: string, maxLength: 5}]}
    SameRef: {allOf: [{oneOf: [{$ref: '#/components/schemas/Str'}, {type: integer}]}, {$ref: '#/components/schemas/Str'}]}
    Holder:
      type: object
      properties:
        value:
          allOf:
            - anyOf: [{type: string}, {type: number}, {type: boolean}]
            - {type: string, maxLength: 1000}
`))
	openapitest.RequireNoErrorDiags(t, diags)

	value, ok := typeByName(doc, "Value").(*ir.Scalar)
	require.True(t, ok, "Value is a scalar, not %T", typeByName(doc, "Value"))
	want, ok := typeByName(doc, "ValueString").(*ir.Scalar)
	require.True(t, ok)
	assert.Equal(t, want.Base, value.Base, "Value lowers as ValueString does")
	assert.Equal(t, want.Constraints, value.Constraints)
	// Its number and boolean branches share no kind with the string, so the
	// anyOf is kept whole, its dead branches reported at it.
	assert.Equal(t, ir.ReasonDegradedLowering, value.Unmodeled["openapi:anyOf"].Reason)
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/Value/allOf/0/anyOf"))

	field := propertyOf(t, doc, "Holder", "value")
	node, ok := doc.Types[field.Type.Target].(*ir.Scalar)
	require.True(t, ok, "a property names the node keeping the union")
	assert.Equal(t, ir.TypeID("type/primitive/string"), node.Base.Target, "over the intersection")
	assert.Contains(t, node.Unmodeled, "openapi:anyOf")

	beside, ok := typeByName(doc, "BesideDecides").(*ir.Scalar)
	require.True(t, ok, "BesideDecides is a scalar, not %T", typeByName(doc, "BesideDecides"))
	assert.Equal(t, ir.TypeID("type/primitive/string"), beside.Base.Target, "the keywords beside the allOf decide it")
	assert.Equal(t, ir.ReasonDegradedLowering, beside.Unmodeled["openapi:anyOf"].Reason, "its integer branch is dead")

	for _, name := range []string{"SameText", "SameRef"} {
		assert.Equal(t, ir.ReasonDegradedLowering, typeByName(doc, name).Common().Unmodeled["openapi:oneOf"].Reason,
			"%s: its integer branch is dead", name)
	}

	byRef, ok := typeByName(doc, "ByRef").(*ir.Scalar)
	require.True(t, ok, "ByRef is a use of Str, not %T", typeByName(doc, "ByRef"))
	assert.Equal(t, componentID("Str"), byRef.Base.Target)
	assert.Contains(t, byRef.Unmodeled, "openapi:oneOf", "Str lies within one branch and shares no kind with the others")

	// The union is kept under its keyword with the reason it has beside the
	// allOf: validation logic where its branches declare no shape.
	for name, key := range map[string]string{
		"TwoMatch": "openapi:oneOf", "BothWithin": "openapi:oneOf", "FormatNotHeld": "openapi:anyOf",
		"Bounded": "openapi:anyOf", "BoundedOne": "openapi:oneOf",
		"Patterned": "openapi:anyOf", "Described": "openapi:anyOf",
	} {
		reason, code := ir.ReasonDegradedLowering, diag.DegradedConstruct
		if name == "TwoMatch" || name == "BothWithin" {
			reason, code = ir.ReasonValidationOnly, diag.ValidationOnlyKeyword
		}
		at := "/components/schemas/" + name + "/allOf/0"
		if name == "FormatNotHeld" {
			// Its uuid branch is the Union the position lowers to, which
			// keeps the union holding the dead integer, reported at it.
			code, at = diag.UnsatisfiableSchema, at+"/anyOf"
		}
		kept := typeByName(doc, name).Common().Unmodeled[key]
		assert.Equal(t, reason, kept.Reason, "%s keeps the union, which says more", name)
		assert.True(t, openapitest.HasDiagCodeAt(diags, code, at), name)
	}

	// A union beside a body that is one $ref is a Union of its branches, each
	// conjoined with the $ref as their allOf lowers, as beside its inline
	// twin: the restating branch is the $ref's target.
	overlapping, ok := typeByName(doc, "Overlapping").(*ir.Union)
	require.True(t, ok, "Overlapping is the Union its inline twin is, not %T", typeByName(doc, "Overlapping"))
	require.Len(t, overlapping.Variants, 2)
	assert.Equal(t, componentID("Str"), overlapping.Variants[0].Type.Target)
	assert.True(t, overlapping.Exclusive, "a date matching both is refused")

	disjoint, ok := typeByName(doc, "Disjoint").(*ir.Scalar)
	require.True(t, ok, "a union sharing no kind with a boolean leaves the boolean")
	assert.Contains(t, disjoint.Unmodeled, "openapi:anyOf")
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/Disjoint"))

	widest, ok := typeByName(doc, "Widest").(*ir.Union)
	require.True(t, ok, "Widest is its principal, the union, not %T", typeByName(doc, "Widest"))
	assert.Len(t, widest.Variants, 2)
	assert.Equal(t, "either", widest.Docs.Description)
}

// TestRefinement_AUnionBesideTheAllOfIsAConjunct pins that a union written beside
// an allOf is one of its conjuncts, as the same union on an entry is: at a
// component and at a property, in either declaration order, the two spellings
// lower alike, but for the key a union the principal does not say is kept under,
// and none composes a model (GitHub #1685). The union's branch is written first,
// as the choice's tie goes to the keywords beside the allOf before any entry.
func TestRefinement_AUnionBesideTheAllOfIsAConjunct(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		allOf, union string
		kept         string // the key the beside spelling keeps its union under, "" for none
	}{
		"scalars":             {allOf: "{type: string, maxLength: 10}", union: "anyOf: [{type: string}, {type: number}]", kept: "openapi:anyOf"},
		"a union saying more": {allOf: "{type: string, maxLength: 10}", union: "anyOf: [{type: string, minLength: 2}, {type: number}]", kept: "openapi:anyOf"},
		"a $ref principal":    {allOf: "{$ref: '#/components/schemas/Str'}", union: "anyOf: [{type: string}, {type: number}]", kept: "openapi:anyOf"},
		"the union winning":   {allOf: "{type: [string, number]}", union: "anyOf: [{type: string, format: uuid}, {type: integer}]"},
		"a null tie":          {allOf: "{type: [string, 'null']}", union: "anyOf: [{type: string}, {type: 'null'}]"},
		"a oneOf overlapping": {allOf: "{type: string, maxLength: 10}", union: "oneOf: [{type: string}, {type: string, minLength: 2}, {type: number}]", kept: "openapi:oneOf"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			beside, branch := "{allOf: ["+testCase.allOf+"], "+testCase.union+"}", "{allOf: [{"+testCase.union+"}, "+testCase.allOf+"]}"
			positions := "    Beside: " + beside + "\n    Branch: " + branch + "\n    Holder:\n      type: object\n" +
				"      properties:\n        beside: " + beside + "\n        branch: " + branch + "\n"
			for _, doc := range unionConjunctOrders(t, positions) {
				assert.Equal(t, componentConjunct(doc, "Branch"), componentConjunct(doc, "Beside"), "the component")
				assert.Equal(t, propertyConjunct(t, doc, "branch"), propertyConjunct(t, doc, "beside"), "the property")
				_, composes := typeByName(doc, "Beside").(*ir.Model)
				assert.False(t, composes, "no conjunct admits an object")
				for _, kept := range []ir.Unmodeled{typeByName(doc, "Beside").Common().Unmodeled, keptAtProperty(t, doc, "beside")} {
					_, keeps := kept[testCase.kept]
					assert.Equal(t, testCase.kept != "", keeps, "the union is kept under %q", testCase.kept)
				}
			}
		})
	}
}

// TestRefinement_AUnionThePrincipalSaysIsKeptWithItsDeadBranch pins a oneOf
// beside an allOf of a string whose string branch says nothing the principal
// does not and whose other branch shares no kind with it: that branch is dead,
// so the union is kept whole on the alias over the target, the dead branch
// reported at the union, and at a property the node over the target keeps it
// (docs/compilers/openapi.md#union-beside-structure).
func TestRefinement_AUnionThePrincipalSaysIsKeptWithItsDeadBranch(t *testing.T) {
	t.Parallel()
	const written = "{allOf: [{$ref: '#/components/schemas/Str'}], oneOf: [{type: string}, {type: boolean}]}"
	for _, doc := range unionConjunctOrders(t, "    S: "+written+"\n"+
		"    Holder:\n      type: object\n      properties:\n        f: "+written+"\n") {
		scalar, ok := typeByName(doc, "S").(*ir.Scalar)
		require.True(t, ok, "S is an alias over its principal, not %T", typeByName(doc, "S"))
		assert.Equal(t, componentID("Str"), scalar.Base.Target)
		assert.Equal(t, ir.ReasonDegradedLowering, scalar.Unmodeled["openapi:oneOf"].Reason, "the alias keeps the union")
		property := propertyOf(t, doc, "Holder", "f")
		node, ok := doc.Types[property.Type.Target].(*ir.Scalar)
		require.True(t, ok, "the property names the node keeping the union")
		assert.Equal(t, componentID("Str"), node.Base.Target)
		assert.Contains(t, node.Unmodeled, "openapi:oneOf")
		for _, at := range []string{"/components/schemas/S/oneOf", "/components/schemas/Holder/properties/f/oneOf"} {
			assert.True(t, openapitest.HasDiagCodeAt(doc.Diagnostics, diag.UnsatisfiableSchema, at), "the dead branch is reported at %s", at)
		}
	}
}

// TestRefinement_TheKeywordsBesideWithAUnionLowerAsWithNoAllOf pins an allOf
// whose principal is the keywords written beside it, a union among them: the
// position lowers by them as if no allOf were written, a union alone as the
// union, one of formats beside a string as the Union of its branches conjoined
// with it, never as a model (docs/compilers/openapi.md#allof-refinement).
func TestRefinement_TheKeywordsBesideWithAUnionLowerAsWithNoAllOf(t *testing.T) {
	t.Parallel()
	for _, doc := range unionConjunctOrders(t, `    Kind: {type: string, allOf: [{maxLength: 3}], anyOf: [{format: uuid}, {format: email}]}
    KindAlone: {type: string, maxLength: 3, anyOf: [{format: uuid}, {format: email}]}
    Union: {allOf: [{type: [string, number]}], anyOf: [{type: string, format: uuid}, {type: integer}]}
    UnionAlone: {anyOf: [{type: string, format: uuid}, {type: integer}]}
`) {
		for _, name := range []string{"Kind", "Union"} {
			// A variant minted for the position sits under its name.
			alone := strings.ReplaceAll(componentConjunct(doc, name+"Alone"), "/"+name+"Alone/", "/"+name+"/")
			assert.Equal(t, alone, componentConjunct(doc, name), name)
		}
		for _, name := range []string{"Kind", "Union"} {
			_, isUnion := typeByName(doc, name).(*ir.Union)
			assert.True(t, isUnion, "the union decides %s, got %T", name, typeByName(doc, name))
		}
	}
}

// TestRefinement_AShapelessUnionBesideIsValidationLogic pins a union beside an
// allOf that refines to its principal whose branches declare no shape: it narrows
// the use, as beside any body, so it is kept under validation_only and reported
// as such, at a component and at a property, on the node over the target
// sitting there, where on an entry it stays with its entry
// (docs/compilers/openapi.md#allof-refinement).
func TestRefinement_AShapelessUnionBesideIsValidationLogic(t *testing.T) {
	t.Parallel()
	const union = "oneOf: [{minLength: 1}, {maxLength: 2}]"
	for _, doc := range unionConjunctOrders(t, "    S: {allOf: [{$ref: '#/components/schemas/Str'}], "+union+"}\n"+
		"    OnBranch: {allOf: [{$ref: '#/components/schemas/Str'}, {"+union+"}]}\n"+
		"    Holder:\n      type: object\n      properties:\n"+
		"        f: {allOf: [{$ref: '#/components/schemas/Str'}], "+union+"}\n") {
		scalar, ok := typeByName(doc, "S").(*ir.Scalar)
		require.True(t, ok, "S is an alias over its principal, not %T", typeByName(doc, "S"))
		assert.Equal(t, componentID("Str"), scalar.Base.Target)
		property := propertyOf(t, doc, "Holder", "f")
		node, ok := doc.Types[property.Type.Target].(*ir.Scalar)
		require.True(t, ok, "the property names a node of its own")
		assert.Equal(t, componentID("Str"), node.Base.Target)
		for at, kept := range map[string]ir.Unmodeled{"/components/schemas/S": scalar.Unmodeled, "/components/schemas/Holder/properties/f": node.Unmodeled} {
			assert.Equal(t, ir.ReasonValidationOnly, kept["openapi:oneOf"].Reason, at)
			assert.Len(t, diagsAtPointer(doc.Diagnostics, diag.ValidationOnlyKeyword, at), 1, at)
			assert.Empty(t, diagsAtPointer(doc.Diagnostics, diag.DegradedConstruct, at), at)
		}
		assert.Equal(t, ir.ReasonValidationOnly, typeByName(doc, "OnBranch").Common().Unmodeled["openapi:oneOf"].Reason,
			"on an entry, the union is kept as beside the allOf")
	}
}

// unionConjunctOrders compiles positions beside refinementTargets in both
// declaration orders, and requires each to validate with no error and the two
// to agree on their types and on what they report.
func unionConjunctOrders(t *testing.T, positions string) []*ir.Document {
	t.Helper()
	docs := make([]*ir.Document, 0, 2)
	for _, src := range []string{refinementTargets + positions, positions + refinementTargets} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", src))
		openapitest.RequireNoErrorDiags(t, diags)
		assert.Empty(t, validated(t, doc), "the document must validate")
		docs = append(docs, doc)
	}
	assert.Empty(t, cmp.Diff(docs[0].Types, docs[1].Types, orderInvariantIR()...),
		"declaration order must not change the types")
	assert.Equal(t, reported(docs[0].Diagnostics), reported(docs[1].Diagnostics))
	return docs
}

// componentConjunct renders what the component name lowered to, as
// conjunctShape does: an alias by its base, any other node as written there.
func componentConjunct(doc *ir.Document, name string) string {
	if scalar, ok := typeByName(doc, name).(*ir.Scalar); ok && scalar.Base != nil {
		return conjunctShape(doc, *scalar.Base, scalar.Constraints, scalar.Unmodeled)
	}
	return conjunctShape(doc, ir.TypeRef{Target: componentID(name)}, nil, typeByName(doc, name).Common().Unmodeled)
}

// propertyConjunct renders what Holder's property wire lowered to: a node
// at the property by what it is over, as a component is.
func propertyConjunct(t *testing.T, doc *ir.Document, wire string) string {
	t.Helper()
	property := propertyOf(t, doc, "Holder", wire)
	if scalar, ok := doc.Types[property.Type.Target].(*ir.Scalar); ok && scalar.Base != nil && scalar.Anonymous {
		base := *scalar.Base
		base.Nullable = base.Nullable || property.Type.Nullable
		return conjunctShape(doc, base, scalar.Constraints, scalar.Unmodeled)
	}
	return conjunctShape(doc, property.Type, property.Constraints, property.Unmodeled)
}

// keptAtProperty is what Holder's property wire keeps, on itself or on the
// node at it.
func keptAtProperty(t *testing.T, doc *ir.Document, wire string) ir.Unmodeled {
	t.Helper()
	property := propertyOf(t, doc, "Holder", wire)
	if node, ok := doc.Types[property.Type.Target]; ok && node.Common().Anonymous {
		return node.Common().Unmodeled
	}
	return property.Unmodeled
}

// unionKeptKey matches a key a union is kept under, whichever spelling wrote it.
var unionKeptKey = regexp.MustCompile(`^openapi:(oneOf|anyOf|allOf/\d+)$`)

// conjunctShape renders a position that lowered to ref, with the bounds and the
// kept keys a node or carrier holds beside it, for two spellings of one
// conjunction to compare: a union by its variants, wherever its node sits, and
// a key a union is kept under by its reason alone.
func conjunctShape(doc *ir.Document, ref ir.TypeRef, cons *ir.Constraints, kept ir.Unmodeled) string {
	target := []ir.TypeID{ref.Target}
	if union, ok := doc.Types[ref.Target].(*ir.Union); ok {
		target = target[:0]
		for _, variant := range union.Variants {
			target = append(target, variant.Type.Target)
		}
	}
	keys := map[string]ir.UnmodeledReason{}
	for key, entry := range kept {
		keys[unionKeptKey.ReplaceAllString(key, "openapi:union")] = entry.Reason
	}
	bounds, err := json.Marshal(cons)
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("%v nullable=%t bounds=%s kept=%v", target, ref.Nullable, bounds, keys)
}

// TestRefinement_DisjointConjunctsStayAComposition pins what GitHub #1043 keeps:
// no value satisfies both entries, so the warnings sit on the model.
func TestRefinement_DisjointConjunctsStayAComposition(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		schema string
		warns  int
	}{
		"two kinds":        {"{allOf: [{type: integer}, {type: string}]}", 1},
		"an object beside": {"{allOf: [{$ref: '#/components/schemas/Owner'}, {type: string}]}", 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", refinementTargets+"    Disj: "+testCase.schema+"\n"))
			model, ok := typeByName(doc, "Disj").(*ir.Model)
			require.True(t, ok, "no value satisfies it, so nothing refines: got %T", typeByName(doc, "Disj"))
			assert.NotEmpty(t, model.Unmodeled, "each entry is kept")
			assert.Equal(t, testCase.warns, openapitest.CountDiagsAt(diags, diag.UnsatisfiableSchema, ir.SeverityWarning))
		})
	}
}

// TestRefinement_AnInlinePrincipalReportsInOrder pins the order of what an
// allOf lowered from an inline entry reports. The entry's own findings, a
// keyword its node has no home for, come before the position's, the null a 3.0
// nullable infers, whether the nullable is written on another entry or beside
// the allOf. Among the entry's own, what its node's readers keep comes before
// the content vocabulary that node holds none of, and a bound a number written
// as text cannot hold before what the node has no home for; a value set's
// entry reports before the position too, in the settlement's order.
func TestRefinement_AnInlinePrincipalReportsInOrder(t *testing.T) {
	t.Parallel()
	const entry = "/components/schemas/P/allOf/0"
	nullableFindings := func(nullable string) []string {
		return []string{
			"warning openapi/validation/validation-no-effect " + nullable,
			"info " + diag.DegradedConstruct + " " + entry,
			"info " + diag.InferredNullable + " " + nullable,
		}
	}
	for name, testCase := range map[string]struct {
		version, schema string
		want            []string
		// messages, where set, names a phrase of each finding's message, in
		// order, telling apart two findings want spells alike.
		messages []string
	}{
		"a nullable on another entry": {
			version: "3.0.3", schema: "{allOf: [{type: string, maxItems: 2}, {nullable: true}]}",
			want: nullableFindings("/components/schemas/P/allOf/1/nullable"),
		},
		"a nullable beside the allOf": {
			version: "3.0.3", schema: "{nullable: true, allOf: [{type: string, maxItems: 2}]}",
			want: nullableFindings("/components/schemas/P/nullable"),
		},
		"items and contentMediaType on an integer entry": {
			version: "3.1.0", schema: "{allOf: [{type: integer, contentMediaType: text/plain, items: {type: string}, not: {const: 3}}], description: d}",
			want: []string{
				"info " + diag.DegradedConstruct + " " + entry,
				"info " + diag.DegradedConstruct + " " + entry + "/contentMediaType",
				"info " + diag.ValidationOnlyKeyword + " " + entry,
			},
		},
		"a number written as text at items": {
			version: "3.1.0", schema: "{type: array, items: {allOf: [{type: string, format: int64, maxLength: 3, required: [a]}], unknownWord: 4}}",
			want: []string{
				"info " + diag.UnhomedConstruct + " /components/schemas/P/items/allOf/0/maxLength",
				"info " + diag.DegradedConstruct + " /components/schemas/P/items/allOf/0",
				"info " + diag.UnknownSchemaKeyword + " /components/schemas/P/items/unknownWord",
			},
		},
		"a number written as text with content and items": {
			version: "3.1.0", schema: `{allOf: [{type: string, format: int64, maximum: 5, items: {type: string}, contentMediaType: text/plain, not: {const: "3"}}]}`,
			want: []string{
				"info " + diag.UnhomedConstruct + " " + entry + "/maximum",
				"info " + diag.DegradedConstruct + " " + entry,
				"info " + diag.ValidationOnlyKeyword + " " + entry,
			},
		},
		"a value set at items": {
			// An Enum of strings holds a length (GitHub #2004), so the bounds
			// it has no home for are numeric.
			version: "3.1.0", schema: "{type: array, items: {allOf: [{enum: [a, b], maximum: 1, minimum: 1}], maximum: 5}}",
			want: []string{
				"info " + diag.DegradedConstruct + " /components/schemas/P/items/allOf/0",
				"info " + diag.DegradedConstruct + " /components/schemas/P/items/allOf/0",
				"info " + diag.DegradedConstruct + " /components/schemas/P/items",
			},
			messages: []string{"write maximum otherwise", "no home for minimum", "no home for maximum"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, diags := parseFull(t, openapitest.ComponentSpecVer(testCase.version, "    P: "+testCase.schema+"\n"))
			got := make([]string, 0, len(diags))
			for _, diagnostic := range diags {
				got = append(got, fmt.Sprintf("%s %s %s", diagnostic.Severity, diagnostic.Code, diagnostic.Provenance.Pointer))
			}
			assert.Equal(t, testCase.want, got)
			for i, message := range testCase.messages {
				require.Less(t, i, len(diags))
				assert.Contains(t, diags[i].Message, message, "finding %d", i)
			}
		})
	}
}

// TestRefinement_NamesItsTargetAtEveryPosition pins a refinement that writes
// nothing beside its $ref but what the target already says: every position
// names the target, with no node and no diagnostic.
func TestRefinement_NamesItsTargetAtEveryPosition(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		schema string
		target string
	}{
		"bare":              {"{allOf: [{$ref: '#/components/schemas/Str'}]}", "Str"},
		"a restated type":   {"{allOf: [{$ref: '#/components/schemas/Port'}], type: integer}", "Port"},
		"an entry restates": {"{allOf: [{$ref: '#/components/schemas/Str'}, {type: string}]}", "Str"},
		"an enum restates":  {"{allOf: [{$ref: '#/components/schemas/Mode'}, {enum: [get, set]}]}", "Mode"},
		"an enum first":     {"{allOf: [{enum: [get, set]}, {$ref: '#/components/schemas/Mode'}]}", "Mode"},
		"a wider enum":      {"{allOf: [{$ref: '#/components/schemas/Mode'}, {enum: [get, set, put]}]}", "Mode"},
		"a wider type":      {"{allOf: [{$ref: '#/components/schemas/Port'}, {type: number}]}", "Port"},
		"restated items": {
			"{allOf: [{$ref: '#/components/schemas/Names'}, {type: array, items: {type: string}}]}", "Names",
		},
		"a type leaving out null": {"{allOf: [{$ref: '#/components/schemas/Maybe'}, {type: string}]}", "Maybe"},
		"a oneOf of no object":    {"{allOf: [{$ref: '#/components/schemas/OneOf'}]}", "OneOf"},
		"an anyOf of no object":   {"{allOf: [{$ref: '#/components/schemas/AnyOf'}]}", "AnyOf"},
		"a restated format":       {"{allOf: [{$ref: '#/components/schemas/Mail'}, {type: string, format: email}]}", "Mail"},
		"a wider format":          {"{allOf: [{$ref: '#/components/schemas/Int32'}, {type: integer, format: int64}]}", "Int32"},
		"a format a conjunct of the target says": {
			"{allOf: [{$ref: '#/components/schemas/MailToo'}, {format: email}]}", "MailToo",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			targets := refinementTargets + "    Maybe: {type: string, nullable: true}\n"
			doc, diags := parseFull(t, positionsDoc(targets, testCase.schema))
			noDegradation(t, diags)
			carriers, nodes := positionRefs(t, doc)
			for position, ref := range carriers {
				assert.Equal(t, componentID(testCase.target), ref.Target, position)
			}
			for position, ref := range nodes {
				assert.Equal(t, componentID(testCase.target), ref.Target, position)
			}
			named, ok := typeByName(doc, "Named").(*ir.Scalar)
			require.True(t, ok, "a component keeps its name on an alias")
			require.NotNil(t, named.Base)
			assert.Equal(t, componentID(testCase.target), named.Base.Target)
		})
	}
}

// TestRefinement_KeywordsLandAtEveryPosition pins where what a refinement says
// lands: on the carrier that holds the position, else on an alias it hoists,
// whether it is written beside the allOf or in an entry.
func TestRefinement_KeywordsLandAtEveryPosition(t *testing.T) {
	t.Parallel()
	for name, written := range map[string]string{
		"beside": "{allOf: [{$ref: '#/components/schemas/Str'}], description: mine, minLength: 2}",
		"branch": "{allOf: [{$ref: '#/components/schemas/Str'}, {description: mine, minLength: 2}]}",
		"split":  "{allOf: [{$ref: '#/components/schemas/Str'}, {minLength: 2}], description: mine}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, positionsDoc(refinementTargets, written))
			noDegradation(t, diags)
			carriers, nodes := positionRefs(t, doc)
			for position, ref := range carriers {
				assert.Equal(t, componentID("Str"), ref.Target, position)
			}
			for position, ref := range nodes {
				alias := aliasAt(t, doc, ref)
				assert.Equal(t, componentID("Str"), alias.Base.Target, position)
				assert.Equal(t, "mine", alias.Docs.Description, position)
				require.NotNil(t, alias.Constraints, position)
				require.NotNil(t, alias.Constraints.MinLength, position)
				assert.Equal(t, int64(2), *alias.Constraints.MinLength, position)
				assert.Empty(t, alias.Unmodeled, position)
			}
			property := propertyOf(t, doc, "Holder", "f")
			assert.Equal(t, "mine", property.Docs.Description)
			require.NotNil(t, property.Constraints)
			require.NotNil(t, property.Constraints.MinLength)
			assert.Equal(t, int64(2), *property.Constraints.MinLength)
			operation := openapitest.FindOperation(t, doc, "op")
			param, ok := openapitest.ParamBySource(operation, "id")
			require.True(t, ok)
			assert.Equal(t, "mine", param.Docs.Description)
			require.NotNil(t, param.Constraints)
			assert.Equal(t, "mine", operation.Responses[0].Headers[0].Docs.Description)
			named, ok := typeByName(doc, "Named").(*ir.Scalar)
			require.True(t, ok)
			assert.Equal(t, "mine", named.Docs.Description)
			require.NotNil(t, named.Constraints)
		})
	}
}

// TestRefinement_ACollectionBoundLandsAtEveryPosition pins where a refinement's
// collection bound lands, beside the allOf or in an entry: on the carrier that
// holds the position, else on the alias it hoists, as one beside a $ref does.
func TestRefinement_ACollectionBoundLandsAtEveryPosition(t *testing.T) {
	t.Parallel()
	const names = "{$ref: '#/components/schemas/Names'}"
	want := &ir.Constraints{MinItems: new(int64(1)), UniqueItems: true}
	for name, written := range map[string]string{
		"beside": "{allOf: [" + names + "], minItems: 1, uniqueItems: true}",
		"branch": "{allOf: [" + names + ", {minItems: 1, uniqueItems: true}]}",
		"split":  "{allOf: [" + names + ", {minItems: 1}], uniqueItems: true}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, positionsDoc(refinementTargets, written))
			noDegradation(t, diags)
			operation := openapitest.FindOperation(t, doc, "op")
			param, ok := openapitest.ParamBySource(operation, "id")
			require.True(t, ok)
			assert.Equal(t, want, propertyOf(t, doc, "Holder", "f").Constraints, "property")
			assert.Equal(t, want, param.Constraints, "parameter")
			assert.Equal(t, want, operation.Responses[0].Headers[0].Constraints, "header")
			_, nodes := positionRefs(t, doc)
			for position, ref := range nodes {
				alias := aliasAt(t, doc, ref)
				assert.Equal(t, componentID("Names"), alias.Base.Target, position)
				assert.Equal(t, want, alias.Constraints, position)
			}
			named, ok := typeByName(doc, "Named").(*ir.Scalar)
			require.True(t, ok)
			assert.Equal(t, want, named.Constraints)
		})
	}
}

// TestRefinement_AFormatNarrowingTheTargetSaysWhatEachIs pins the report on a
// $ref kept beside a format narrowing what its target is rooted at: the format
// and where it is written, an entry, beside the allOf or beside the $ref, what
// it makes the position, and what the target is, plain or rooted at a
// primitive of its own.
func TestRefinement_AFormatNarrowingTheTargetSaysWhatEachIs(t *testing.T) {
	t.Parallel()
	_, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Id: {type: string}
    Big: {type: integer, format: int64}
    InEntry: {allOf: [{$ref: '#/components/schemas/Id'}, {format: uuid}]}
    BesideAllOf: {allOf: [{$ref: '#/components/schemas/Id'}], format: uuid}
    BesideRef: {$ref: '#/components/schemas/Id', format: uuid}
    Narrower: {allOf: [{$ref: '#/components/schemas/Big'}, {format: int32}]}
    Blob: {allOf: [{$ref: '#/components/schemas/Id'}, {format: binary}]}
    Nested: {allOf: [{allOf: [{$ref: '#/components/schemas/Id'}, {format: date}]}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	const plainString = `the $ref target "#/components/schemas/Id" is a plain string`
	for position, want := range map[string]string{
		"InEntry/allOf/0":        "format: uuid on allOf/1 makes this allOf a uuid, while " + plainString + "; lowered as a uuid",
		"BesideAllOf/allOf/0":    "format: uuid beside the allOf makes this allOf a uuid, while " + plainString + "; lowered as a uuid",
		"BesideRef":              "format: uuid beside its $ref makes this schema a uuid, while " + plainString + "; lowered as a uuid",
		"Blob/allOf/0":           "format: binary on allOf/1 makes this allOf bytes, while " + plainString + "; lowered as bytes",
		"Nested/allOf/0/allOf/0": "format: date on allOf/0/allOf/1 makes this allOf a date, while " + plainString + "; lowered as a date",
		"Narrower/allOf/0": `format: int32 on allOf/1 makes this allOf an int32, while the $ref target "#/components/schemas/Big" ` +
			"is an int64; lowered as an int32",
	} {
		reports := diagsAtPointer(diags, diag.DegradedConstruct, "/components/schemas/"+position)
		if assert.Len(t, reports, 1, position) {
			assert.Equal(t, want+" with the $ref kept under Unmodeled", reports[0].Message, position)
		}
	}
}

// TestRefinement_KeptKeywordsLandAtEveryPosition pins what no reference can
// hold: a narrower keyword beside the allOf or in an entry, kept verbatim under
// its own key where the position keeps what it writes, with one report. A
// format narrowing the primitive a $ref's target is rooted at chooses its
// conjunct, so what no node holds is the $ref, kept so. A keyword saying
// nothing narrows nothing and is kept nowhere
// (TestRefinement_AKeywordSayingNothingLowersAsLeftOut).
func TestRefinement_KeptKeywordsLandAtEveryPosition(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		schema string
		key    string
		report string
		// code and reason are those of a degraded lowering where empty.
		code   string
		reason ir.UnmodeledReason
	}{
		"a narrower type beside": {
			schema: "{allOf: [{$ref: '#/components/schemas/Port'}], type: integer, format: int32}",
			key:    "openapi:$ref", report: `format: int32 beside the allOf makes this allOf an int32, while the $ref target ` +
				`"#/components/schemas/Port" is a plain integer; lowered as an int32 with the $ref kept under Unmodeled`,
		},
		"a format in an entry": {
			schema: "{allOf: [{$ref: '#/components/schemas/Port'}, {type: integer, format: int32}]}",
			key:    "openapi:$ref", report: `format: int32 on allOf/1 makes this allOf an int32, while the $ref target ` +
				`"#/components/schemas/Port" is a plain integer; lowered as an int32 with the $ref kept under Unmodeled`,
		},
		"a type narrowing a number": {
			schema: "{allOf: [{$ref: '#/components/schemas/Num'}, {type: integer}]}",
			key:    "openapi:type", report: "no home for type written on this inline entry",
		},
		"items narrowing a list": {
			schema: "{allOf: [{$ref: '#/components/schemas/Names'}, {type: array, items: {type: string, minLength: 1}}]}",
			key:    "openapi:items", report: "no home for items written on this inline entry",
		},
		"an overlapping enum": {
			schema: "{allOf: [{$ref: '#/components/schemas/Mode'}, {enum: [set, put]}]}",
			key:    "openapi:enum", report: "no home for enum written on this inline entry",
		},
		"an unknown keyword": {
			schema: "{allOf: [{$ref: '#/components/schemas/Str'}, {fancy: 1}]}",
			key:    "openapi:fancy", report: `keyword "fancy" has no field`,
			code: diag.UnknownSchemaKeyword, reason: ir.ReasonOutOfScope,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			targets := refinementTargets + "    Num: {type: number}\n"
			doc, diags := parseFull(t, positionsDoc(targets, testCase.schema))
			openapitest.RequireNoErrorDiags(t, diags)
			code, reason := diag.DegradedConstruct, ir.ReasonDegradedLowering
			if testCase.code != "" {
				code, reason = testCase.code, testCase.reason
			}
			held := func(where string, unmodeled ir.Unmodeled) {
				t.Helper()
				entry, ok := unmodeled[testCase.key]
				if assert.True(t, ok, "%s keeps %s: got %v", where, testCase.key, unmodeled) {
					assert.Equal(t, reason, entry.Reason, where)
				}
			}
			operation := openapitest.FindOperation(t, doc, "op")
			param, ok := openapitest.ParamBySource(operation, "id")
			require.True(t, ok)
			held("a property", propertyOf(t, doc, "Holder", "f").Unmodeled)
			held("a parameter", schemaKept(param.Unmodeled))
			held("a header", schemaKept(operation.Responses[0].Headers[0].Unmodeled))
			_, nodes := positionRefs(t, doc)
			for position, ref := range nodes {
				held(position, aliasAt(t, doc, ref).Unmodeled)
			}
			named, ok := typeByName(doc, "Named").(*ir.Scalar)
			require.True(t, ok)
			held("a component", named.Unmodeled)
			for _, target := range []string{"Port", "Num", "Names", "Mode", "Str"} {
				assert.NotContains(t, typeByName(doc, target).Common().Unmodeled, testCase.key, "%s is shared", target)
			}
			var reports []string
			for _, diagnostic := range withCode(diags, code) {
				reports = append(reports, diagnostic.Message)
				assert.Contains(t, diagnostic.Message, testCase.report)
				assert.Equal(t, ir.SeverityInfo, diagnostic.Severity)
			}
			assert.NotEmpty(t, reports)
			other := diag.UnknownSchemaKeyword
			if code == other {
				other = diag.DegradedConstruct
			}
			assert.Empty(t, withCode(diags, other), "no other report")
		})
	}
}

// TestRefinement_AKeywordSayingNothingLowersAsLeftOut pins an entry writing
// a keyword at the value OpenAPI 3.0 equates with its absence beside a $ref:
// the entry says nothing, so at every position the document lowers, keeps and
// reports as its twin writing an empty entry does.
func TestRefinement_AKeywordSayingNothingLowersAsLeftOut(t *testing.T) {
	t.Parallel()
	const ref = "{$ref: '#/components/schemas/Names'}"
	equivalent := compiledText(t, positionsDoc(refinementTargets, "{allOf: ["+ref+", {}]}"))
	for _, keyword := range []string{
		"nullable: false", "readOnly: false", "writeOnly: false", "deprecated: false", "uniqueItems: false",
		"minLength: 0", "minItems: 0", "minProperties: 0", "exclusiveMinimum: false", "exclusiveMaximum: false",
		"pattern: ''",
	} {
		t.Run(keyword, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, equivalent, compiledText(t, positionsDoc(refinementTargets, "{allOf: ["+ref+", {"+keyword+"}]}")))
		})
	}
}

// compiledText is what src compiles to as text: its types as their JSON
// encodes them, then each finding's severity, code, pointer and message,
// sorted.
func compiledText(t *testing.T, src string) string {
	t.Helper()
	doc, diags := parseFull(t, src)
	raw, err := json.Marshal(doc.Types, json.Deterministic(true))
	require.NoError(t, err)
	findings := make([]string, 0, len(diags))
	for _, diagnostic := range diags {
		findings = append(findings, fmt.Sprintf("%s %s %s %s", diagnostic.Severity, diagnostic.Code,
			diagnostic.Provenance.Pointer, diagnostic.Message))
	}
	slices.Sort(findings)
	return string(raw) + "\n" + strings.Join(findings, "\n")
}

// TestRefinement_SeveralRefsUseTheNarrowest pins two $refs no object can
// satisfy: the position is a use of the one lying within more conjuncts, the
// enum within the string, and keeps the other with one info, in either order
// of the entries; two alike tie to the least reference text.
func TestRefinement_SeveralRefsUseTheNarrowest(t *testing.T) {
	t.Parallel()
	const stringReference, mode = "{$ref: '#/components/schemas/Str'}", "{$ref: '#/components/schemas/Mode'}"
	for _, entries := range [][2]string{{stringReference, mode}, {mode, stringReference}} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", refinementTargets+
			"    Two: {allOf: ["+entries[0]+", "+entries[1]+"]}\n"+
			"    Same: {allOf: [{$ref: '#/components/schemas/Mail'}, {$ref: '#/components/schemas/MailToo'}]}\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		at := "/components/schemas/Two/allOf/0"
		if entries[0] == mode {
			at = "/components/schemas/Two/allOf/1"
		}
		two, ok := typeByName(doc, "Two").(*ir.Scalar)
		require.True(t, ok, "got %T", typeByName(doc, "Two"))
		assert.Equal(t, componentID("Mode"), two.Base.Target, entries)
		assert.Equal(t, []string{"openapi:$ref"}, unmodeledKeys(two.Unmodeled), entries)
		assert.Equal(t, jsontext.Pointer(at), two.Unmodeled["openapi:$ref"].Provenance.Pointer, entries)
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at), "another $ref", entries)
		same, ok := typeByName(doc, "Same").(*ir.Scalar)
		require.True(t, ok, "got %T", typeByName(doc, "Same"))
		assert.Equal(t, componentID("Mail"), same.Base.Target, "the least reference text")
	}
}

// TestRefinement_ReachesNoFurtherThanItCanRead pins each input the reading
// declines, and each whose kinds are an object alone: all of them stay the
// composition they were, with nothing dropped.
func TestRefinement_ReachesNoFurtherThanItCanRead(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		schemas string
		errs    bool
	}{
		"an object target": {schemas: "    S: {allOf: [{$ref: '#/components/schemas/Owner'}]}\n"},
		"a target with properties alone": {
			schemas: "    Bare: {properties: {a: {type: string}}}\n    S: {allOf: [{$ref: '#/components/schemas/Bare'}]}\n",
		},
		"a false target": {
			schemas: "    No: false\n    S: {allOf: [{$ref: '#/components/schemas/No'}, {type: string}]}\n",
		},
		"a false entry": {schemas: "    S: {allOf: [{type: string}, false]}\n"},
		"a target narrowing an object": {
			schemas: "    S: {allOf: [{$ref: '#/components/schemas/Owner'}, {type: object}]}\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", refinementTargets+testCase.schemas))
			_, failed := ir.FirstError(diags)
			assert.Equal(t, testCase.errs, failed, "%+v", diags)
			_, ok := typeByName(doc, "S").(*ir.Model)
			assert.True(t, ok, "got %T", typeByName(doc, "S"))
		})
	}
}

// TestRefinement_AReferenceAdmittingEveryKindLeavesTheOthersToDecide pins a
// $ref beside a string that cuts no read: one leading back to the position, a
// loop, and one naming nothing each admit every kind, so the string decides,
// the reference kept verbatim. A cycle of two hops with nothing beside them is
// a reference loop, reported as one, so it is no Model.
func TestRefinement_AReferenceAdmittingEveryKindLeavesTheOthersToDecide(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		schema string
		errs   bool
	}{
		"a cycle":            {"{allOf: [{$ref: '#/components/schemas/S'}], type: string}", false},
		"an unresolved $ref": {"{allOf: [{$ref: '#/components/schemas/Gone'}, {type: string}]}", true},
	} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", refinementTargets+"    S: "+testCase.schema+"\n"))
		_, failed := ir.FirstError(diags)
		assert.Equal(t, testCase.errs, failed, "%s: %+v", name, diags)
		scalar, ok := typeByName(doc, "S").(*ir.Scalar)
		if assert.True(t, ok, "%s: got %T", name, typeByName(doc, "S")) && assert.NotNil(t, scalar.Base, name) {
			assert.Equal(t, primitive(ir.PrimitiveString), scalar.Base.Target, name)
			assert.Contains(t, scalar.Unmodeled, "openapi:$ref", name)
		}
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", refinementTargets+
		"    S: {allOf: [{$ref: '#/components/schemas/R'}]}\n    R: {allOf: [{$ref: '#/components/schemas/S'}]}\n"))
	_, composed := typeByName(doc, "S").(*ir.Model)
	assert.False(t, composed, "a reference loop is no Model: got %T", typeByName(doc, "S"))
	assert.Equal(t, []string{"/components/schemas/R"}, pointerStrings(openapitest.PointersOf(diags, diag.CyclicRef)),
		"the loop is reported once, at its least member")
}

// TestRefinement_KindsBeyondAnObjectAreAUse pins each allOf whose kinds are
// more than an object, or another kind a keyword only a model holds speaks of:
// none is a model, which would assert an object the source does not, so each
// is a use of what decides it, keeping what it cannot hold.
func TestRefinement_KindsBeyondAnObjectAreAUse(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		schemas string
		base    ir.TypeID
	}{
		"a target saying nothing": {
			schemas: "    Any: {}\n    S: {allOf: [{$ref: '#/components/schemas/Any'}]}\n", base: componentID("Any"),
		},
		"a target that may be an object": {
			schemas: "    Mixed: {type: [string, object]}\n    S: {allOf: [{$ref: '#/components/schemas/Mixed'}]}\n",
			base:    componentID("Mixed"),
		},
		"a union that may be an object": {
			schemas: "    U: {oneOf: [{type: string}, {type: object}]}\n    S: {allOf: [{$ref: '#/components/schemas/U'}]}\n",
			base:    componentID("U"),
		},
		"a true target": {
			schemas: "    Yes: true\n    S: {allOf: [{$ref: '#/components/schemas/Yes'}]}\n", base: componentID("Yes"),
		},
		"properties in an entry": {
			schemas: "    S: {allOf: [{type: string, properties: {a: {type: string}}}]}\n",
			base:    "type/primitive/string",
		},
		"required beside": {
			schemas: "    S: {allOf: [{$ref: '#/components/schemas/Str'}], required: [a]}\n", base: componentID("Str"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", refinementTargets+testCase.schemas))
			openapitest.RequireNoErrorDiags(t, diags)
			scalar, ok := typeByName(doc, "S").(*ir.Scalar)
			require.True(t, ok, "got %T", typeByName(doc, "S"))
			assert.Equal(t, testCase.base, scalar.Base.Target)
		})
	}
}

// TestRefinement_NothingSaidIsTheTopType pins an allOf with no conjunct saying
// what a value is: nothing makes it an object, so it is the top type a schema
// saying as little is, and what its entries do say lands beside it.
func TestRefinement_NothingSaidIsTheTopType(t *testing.T) {
	t.Parallel()
	for name, written := range map[string]string{
		"an annotation":  "{allOf: [{description: mine}]}",
		"a bound":        "{allOf: [{minLength: 1}]}",
		"a true entry":   "{allOf: [true, {description: mine}]}",
		"an empty entry": "{allOf: [{}, {description: mine}]}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+written+"\n"))
			assert.Empty(t, diags)
			alias, ok := typeByName(doc, "S").(*ir.Scalar)
			require.True(t, ok, "got %T", typeByName(doc, "S"))
			require.NotNil(t, alias.Base)
			_, ok = doc.Types[alias.Base.Target].(*ir.Primitive)
			assert.True(t, ok, "over the top type")
		})
	}
}

// TestRefinement_ATypeBesideTheAllOfIsThePosition pins an allOf whose only
// statement of a kind is the type beside it: that type decides what the
// position lowers to, as if no allOf were written, and each entry folds.
func TestRefinement_ATypeBesideTheAllOfIsThePosition(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", `    Holder:
      type: object
      properties:
        plain: {type: string, allOf: [{maxLength: 3}, {description: mine}]}
        hoisted: {type: string, format: email, allOf: [{maxLength: 3}]}
        list: {type: array, minItems: 1, items: {type: string}, allOf: [{maxLength: 3, description: mine}]}
    Own: {type: string, format: email, allOf: [{maxLength: 3}]}
    Bare: {type: array, items: {type: string}, allOf: [{maxLength: 3, description: mine}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	plain := propertyOf(t, doc, "Holder", "plain")
	assert.Equal(t, "mine", plain.Docs.Description)
	require.NotNil(t, plain.Constraints)
	_, ok := doc.Types[plain.Type.Target].(*ir.Primitive)
	assert.True(t, ok, "the shared primitive")

	hoisted := propertyOf(t, doc, "Holder", "hoisted")
	sc, ok := doc.Types[hoisted.Type.Target].(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, sc.Encoding)
	assert.Equal(t, "email", sc.Encoding.Name)
	require.NotNil(t, sc.Constraints, "the bound lands on the scalar the position owns")
	require.NotNil(t, sc.Constraints.MaxLength)

	own, ok := typeByName(doc, "Own").(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, own.Constraints)

	bare, ok := typeByName(doc, "Bare").(*ir.List)
	require.True(t, ok, "got %T", typeByName(doc, "Bare"))
	assert.Equal(t, "mine", bare.Docs.Description)
	_, kept := bare.Unmodeled["openapi:maxLength"]
	assert.True(t, kept, "a list holds no value bound, so the bound is kept: got %v", bare.Unmodeled)
	listed, ok := doc.Types[propertyOf(t, doc, "Holder", "list").Type.Target].(*ir.List)
	require.True(t, ok)
	assert.NotContains(t, listed.Unmodeled, "openapi:minItems", "the list holds what it is written beside")
}

// TestRefinement_AValueSetNarrowsTheRefItIsChosenOver is GitHub #1042's
// position-level half: an entry's enum is the position's value set, and the
// $ref it narrows still speaks for the field and stays verbatim.
func TestRefinement_AValueSetNarrowsTheRefItIsChosenOver(t *testing.T) {
	t.Parallel()
	const targets = `    Op:
      type: string
      enum: [get, set]
      title: Op title
      description: op doc
      default: set
      example: set
      deprecated: true
      readOnly: true
      externalDocs: {url: 'https://example.com/op'}
    Pw: {type: string, format: password, description: pw doc}
`
	for name, written := range map[string]string{
		"in an entry": "{allOf: [{$ref: '#/components/schemas/Op'}, {enum: [set]}]}",
		"typed":       "{allOf: [{$ref: '#/components/schemas/Op'}, {type: string, enum: [set]}]}",
		"beside":      "{allOf: [{$ref: '#/components/schemas/Op'}], type: string, enum: [set]}",
		"a const":     "{allOf: [{$ref: '#/components/schemas/Op'}, {const: set}]}",
		"own const":   "{allOf: [{$ref: '#/components/schemas/Op'}], const: set}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", targets+"    Holder:\n"+
				"      type: object\n      properties:\n        f: "+written+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			property := propertyOf(t, doc, "Holder", "f")
			assert.Equal(t, "op doc", firstDocs(doc, property).Description, "the field keeps what the $ref says of it")
			assert.Equal(t, "Op title", firstDocs(doc, property).Summary)
			assert.Len(t, firstDocs(doc, property).ExternalDocs, 1)
			assert.NotEqual(t, componentID("Op"), property.Type.Target, "the value set is what the field holds")
			assert.True(t, property.Deprecation != nil || doc.Types[property.Type.Target].Common().Deprecation != nil,
				"a deprecated target deprecates the field")
			assert.NotEmpty(t, property.Visibility.Only, "and a read-only one keeps it out of a request")
			require.NotNil(t, property.Default, "a member of the narrowed set is the field's default")
			assert.Equal(t, "set", property.Default.String)
			assert.Empty(t, property.Examples, "a target's example describes the target, never a use of it")
			assert.Empty(t, doc.Types[property.Type.Target].Common().Examples)
			assert.Len(t, doc.Types[componentID("Op")].Common().Examples, 1, "and stays on its node")
		})
	}

	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", targets+`    Holder:
      type: object
      properties:
        sibling: {allOf: [{$ref: '#/components/schemas/Op', description: beside}, {enum: [set]}]}
        off: {allOf: [{$ref: '#/components/schemas/Op'}, {enum: [get]}]}
        ownOff: {allOf: [{$ref: '#/components/schemas/Op'}], enum: [get]}
        secret: {allOf: [{$ref: '#/components/schemas/Pw'}, {enum: [a]}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Equal(t, "beside", firstDocs(doc, propertyOf(t, doc, "Holder", "sibling")).Description,
		"what a lost $ref writes beside itself speaks as its target does")
	assert.Nil(t, propertyOf(t, doc, "Holder", "off").Default, "the narrowed set does not take the target's default")
	assert.Nil(t, propertyOf(t, doc, "Holder", "ownOff").Default)
	secret := propertyOf(t, doc, "Holder", "secret")
	assert.True(t, doc.Types[secret.Type.Target].Common().Sensitive, "a target's redaction outlives the type")
	off := propertyOf(t, doc, "Holder", "off")
	en, ok := doc.Types[off.Type.Target].(*ir.Enum)
	require.True(t, ok, "got %T", doc.Types[off.Type.Target])
	require.Len(t, en.Members, 1)
	assert.Empty(t, off.Unmodeled, "the node the position owns keeps it")
	entry, ok := en.Unmodeled["openapi:$ref"]
	if assert.True(t, ok, "the $ref stays verbatim: got %v", en.Unmodeled) {
		assert.Contains(t, string(entry.Value), "#/components/schemas/Op")
		assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
	}
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo,
		"/components/schemas/Holder/properties/off/allOf/0"), "narrow")
}

// firstDocs is the documentation the field reads: the property's, else its
// node's where the position owns one.
func firstDocs(doc *ir.Document, property ir.Property) ir.Docs {
	if property.Docs.Description != "" {
		return property.Docs
	}
	return doc.Types[property.Type.Target].Common().Docs
}

// TestRefinement_ANarrowingKeepsItsTargetOnANode pins the narrowing at a
// position no carrier holds: the enum at the position holds the
// $ref's verbatim entry and what the $ref says of the position too.
func TestRefinement_ANarrowingKeepsItsTargetOnANode(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, positionsDoc(refinementTargets, "{allOf: [{$ref: '#/components/schemas/Mode'}, {enum: [set]}]}"))
	openapitest.RequireNoErrorDiags(t, diags)
	_, nodes := positionRefs(t, doc)
	for position, ref := range nodes {
		en, ok := doc.Types[ref.Target].(*ir.Enum)
		require.True(t, ok, "%s: got %T", position, doc.Types[ref.Target])
		assert.Equal(t, ref.Target, en.ID, position)
		assert.NotContains(t, string(en.Provenance.Pointer), "/allOf/", position)
		assert.Equal(t, "mode doc", en.Docs.Description, position)
		assert.Contains(t, en.Unmodeled, "openapi:$ref", position)
		assert.Len(t, en.Members, 1, position)
	}
}

// TestRefinement_ANarrowedRefStillLowersItsTarget pins what a kept $ref names: a
// position no component holds is lowered by a reference alone, and a narrowing
// keeps the reference, so the target's node is it does beneath a Base.
func TestRefinement_ANarrowedRefStillLowersItsTarget(t *testing.T) {
	t.Parallel()
	const mode = "{$ref: '#/components/schemas/Host/$defs/Mode'}"
	for name, written := range map[string]string{
		"in an entry":  "{allOf: [" + mode + ", {enum: [a]}]}",
		"beside":       "{enum: [a], allOf: [" + mode + "]}",
		"const beside": "{const: a, allOf: [" + mode + "]}",
	} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Host:
      type: object
      $defs:
        Mode: {type: string, enum: [a, b], example: b}
    Narrow: `+written+"\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		en, ok := doc.Types["type/anonymous/components/schemas/Host/$defs/Mode"].(*ir.Enum)
		require.True(t, ok, "%s: nothing but the kept $ref names the target", name)
		assert.Len(t, en.Members, 2, name)
		assert.NotEmpty(t, en.Examples, "%s: the target's examples stay on its node", name)
	}
}

// TestRefinement_AValueSetIsTypedByEveryConjunct pins GitHub #1641: the value
// set a refinement lowers to takes its ValueType from the type and format every
// conjunct declares, as one schema writing them all gives it, and keeps none of
// them, a format written with no type among them. Two formats neither of which
// narrows the other select no one primitive, so each stays with its entry while
// the type both entries state alike folds; and one the value is not of is kept.
func TestRefinement_AValueSetIsTypedByEveryConjunct(t *testing.T) {
	t.Parallel()
	const uuid = `"0b5c6f4e-6b9e-4a77-9f0f-5b0b8d5c1a11"`
	for name, testCase := range map[string]struct {
		written string
		want    ir.PrimitiveKind
		kept    []string
	}{
		"a type on an entry":   {"{allOf: [{type: integer}, {const: 80.0}]}", ir.PrimitiveInteger, nil},
		"in the other order":   {"{allOf: [{const: 80.0}, {type: integer}]}", ir.PrimitiveInteger, nil},
		"a format on an entry": {"{allOf: [{type: integer, format: int32}, {const: 80}]}", ir.PrimitiveInt32, nil},
		"an enum":              {"{allOf: [{type: string, format: uuid}, {enum: [" + uuid + "]}]}", ir.PrimitiveUUID, nil},
		"a const beside":       {"{const: 80.0, allOf: [{type: integer}]}", ir.PrimitiveInteger, nil},
		"a type beside":        {"{type: integer, format: int32, allOf: [{const: 80}]}", ir.PrimitiveInt32, nil},
		"a wider type beside":  {"{type: number, const: 80, allOf: [{type: integer}]}", ir.PrimitiveInteger, nil},
		"a wider format with the value": {"{allOf: [{type: integer, format: int32}, {type: integer, format: int64, const: 80}]}",
			ir.PrimitiveInt32, nil},
		"a wider format on another entry": {"{allOf: [{type: integer, format: int64}, {type: integer, format: int32}, {const: 80}]}",
			ir.PrimitiveInt32, nil},
		"a wider format beside": {"{type: integer, format: int64, allOf: [{enum: [80]}, {type: integer, format: int32}]}",
			ir.PrimitiveInt32, nil},
		"a $ref": {"{allOf: [{$ref: '#/components/schemas/Int32'}, {enum: [80]}]}", ir.PrimitiveInt32, []string{"openapi:$ref"}},
		"a $ref to a refinement": {"{allOf: [{$ref: '#/components/schemas/Port'}, {enum: [80]}]}", ir.PrimitiveInt32,
			[]string{"openapi:$ref"}},
		"two formats": {"{allOf: [{type: integer, format: int8}, {type: integer, format: uint8}, {const: 80}]}",
			ir.PrimitiveInteger, []string{"openapi:allOf/0", "openapi:allOf/1"}},
		"a format the value is not of": {"{allOf: [{type: integer, format: int8}, {const: 300}]}", ir.PrimitiveInteger,
			[]string{"openapi:format"}},
		"a format a member is not of": {"{allOf: [{type: integer, format: int8}, {enum: [1, 300]}]}", ir.PrimitiveInteger,
			[]string{"openapi:format"}},
		"a format with no type": {"{allOf: [{type: integer}, {format: int32}, {const: 80}]}", ir.PrimitiveInt32, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
				"    Int32: {type: integer, format: int32}\n    Port: {allOf: [{$ref: '#/components/schemas/Int32'}]}\n"+
					"    S: "+testCase.written+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			node := typeByName(doc, "S")
			switch n := node.(type) {
			case *ir.Literal:
				assert.Equal(t, testCase.want, n.ValueType)
			case *ir.Enum:
				assert.Equal(t, testCase.want, n.ValueType)
			case nil, *ir.Primitive, *ir.Scalar, *ir.Model, *ir.Union, *ir.List, *ir.Map, *ir.Tuple, *ir.External, *ir.Any:
				t.Fatalf("lowered to %T", node)
			default:
			}
			assert.Equal(t, testCase.kept, unmodeledKeys(node.Common().Unmodeled), "the value set sits at the position")
		})
	}
}

// TestRefinement_ARefToAPrincipalNamesItsTypedNode pins what a $ref to a
// principal's own pointer names, declared before or after the refinement: the
// entry as a schema of its own, typed by what it writes, beside the node the
// refinement typed at the position, two nodes with two IDs.
func TestRefinement_ARefToAPrincipalNamesItsTypedNode(t *testing.T) {
	t.Parallel()
	const s = "    S: {allOf: [{type: integer, format: int32}, {const: 80}]}\n"
	const raw = "    Raw: {$ref: '#/components/schemas/S/allOf/1'}\n"
	orders := []string{s + raw, raw + s}
	docs := make([]*ir.Document, 0, len(orders))
	for _, order := range orders {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", order))
		openapitest.RequireNoErrorDiags(t, diags)
		lit, ok := doc.Types["type/anonymous/components/schemas/S/allOf/1"].(*ir.Literal)
		require.True(t, ok)
		assert.Equal(t, ir.PrimitiveNumber, lit.ValueType, "the entry alone writes no type")
		at, ok := typeByName(doc, "S").(*ir.Literal)
		require.True(t, ok, "got %T", typeByName(doc, "S"))
		assert.Equal(t, ir.PrimitiveInt32, at.ValueType, "the position's node is typed by every conjunct")
		docs = append(docs, doc)
	}
	assert.Empty(t, cmp.Diff(docs[0].Types, docs[1].Types))
}

// TestRefinement_AValueSetBesideTheAllOfIsAConjunct pins GitHub #1309: an enum or
// a const beside an allOf that refines is one of its conjuncts, not its rival. It
// lowers as if no allOf were written where it is the principal, with what the
// entries say folded as written beside it, and a narrower entry is the
// principal. An entry's bound of the kind the enum lists goes to the Enum's
// Constraints, beside the format its ValueType holds (GitHub #2004). Beside an
// allOf that composes, the enum still wins and keeps the allOf.
func TestRefinement_AValueSetBesideTheAllOfIsAConjunct(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", `    Flat: {type: string, enum: [a], description: the level, deprecated: true}
    Noted: {type: string, enum: [a], allOf: [{description: the level, deprecated: true}]}
    Const: {const: a, allOf: [{description: the level}]}
    Narrowed: {enum: [a, b], allOf: [{enum: [a]}]}
    Bounded: {enum: [1, 2000], allOf: [{type: integer, format: int64, maximum: 10}]}
    Composes: {enum: [x], allOf: [{type: object, properties: {p: {type: string}}}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	flat, noted := typeByName(doc, "Flat"), typeByName(doc, "Noted")
	assert.Equal(t, ir.KindEnum, noted.Kind())
	assert.Equal(t, flat.Common().Docs, noted.Common().Docs)
	assert.Equal(t, flat.Common().Deprecation, noted.Common().Deprecation)
	assert.Empty(t, noted.Common().Unmodeled)
	lit, ok := typeByName(doc, "Const").(*ir.Literal)
	require.True(t, ok, "got %T", typeByName(doc, "Const"))
	assert.Equal(t, "the level", lit.Docs.Description)
	assert.Empty(t, lit.Unmodeled)

	en, ok := typeByName(doc, "Narrowed").(*ir.Enum)
	require.True(t, ok, "the narrower entry is the principal, sitting at the position: got %T", typeByName(doc, "Narrowed"))
	assert.Len(t, en.Members, 1)
	assert.Empty(t, en.Unmodeled, "the wider set beside it says nothing more")
	for _, at := range []string{"/components/schemas/Noted", "/components/schemas/Const", "/components/schemas/Narrowed"} {
		assert.False(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, at), "%s keeps nothing", at)
	}

	bounded, ok := typeByName(doc, "Bounded").(*ir.Enum)
	require.True(t, ok, "got %T", typeByName(doc, "Bounded"))
	assert.Equal(t, ir.PrimitiveInt64, bounded.ValueType)
	assert.Equal(t, &ir.Constraints{Max: new(ir.DecimalLiteral("10"))}, bounded.Constraints)
	assert.Empty(t, bounded.Unmodeled)
	assert.False(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/Bounded/allOf/0"))

	composes, ok := typeByName(doc, "Composes").(*ir.Enum)
	require.True(t, ok)
	assert.Equal(t, []string{"openapi:properties", "openapi:type"}, unmodeledKeys(composes.Unmodeled),
		"the one passed over is kept keyword by keyword")
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo,
		"/components/schemas/Composes/allOf/0"), "no home for type, properties written on this inline entry")
}

// TestRefinement_ACarrierReadsThroughARefinement pins GitHub #1029's sibling: a
// $ref to a component refining another reaches what the second one says, as a
// chain of $refs does, and one hop further where it refines in turn.
func TestRefinement_ACarrierReadsThroughARefinement(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", `    Identifier: {type: string, readOnly: true, description: the identifier, deprecated: true}
    ScanID: {description: a scan, example: x, allOf: [{$ref: '#/components/schemas/Identifier'}]}
    Nested: {allOf: [{$ref: '#/components/schemas/ScanID'}, {title: nested}]}
    Lent: {allOf: [{$ref: '#/components/schemas/Identifier'}, {default: lent, description: lent doc}]}
    Beside: {allOf: [{$ref: '#/components/schemas/Identifier', description: written beside}]}
    Holder:
      type: object
      properties:
        id: {$ref: '#/components/schemas/ScanID'}
        nested: {$ref: '#/components/schemas/Nested'}
        lent: {$ref: '#/components/schemas/Lent'}
        beside: {$ref: '#/components/schemas/Beside'}
        direct: {allOf: [{$ref: '#/components/schemas/ScanID'}], example: y}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	id := propertyOf(t, doc, "Holder", "id")
	assert.Equal(t, []ir.Lifecycle{ir.LifecycleRead, ir.LifecycleDelete, ir.LifecycleQuery}, id.Visibility.Only,
		"readOnly sits one refinement past the $ref")
	assert.Equal(t, "a scan", id.Docs.Description, "the nearer schema wins")
	assert.NotNil(t, id.Deprecation)

	nested := propertyOf(t, doc, "Holder", "nested")
	assert.NotEmpty(t, nested.Visibility.Only, "two refinements past it")
	assert.Equal(t, "nested", nested.Docs.Summary, "a target's entry counts as the target does")
	assert.Equal(t, "a scan", nested.Docs.Description)

	beside := propertyOf(t, doc, "Holder", "beside")
	assert.Equal(t, "written beside", beside.Docs.Description, "what a $ref entry writes speaks too")

	fallbackProperty := propertyOf(t, doc, "Holder", "lent")
	assert.Equal(t, "lent doc", fallbackProperty.Docs.Description)
	require.NotNil(t, fallbackProperty.Default, "what a target's entry writes it lends a use")

	direct := propertyOf(t, doc, "Holder", "direct")
	assert.NotEmpty(t, direct.Visibility.Only)
	assert.Equal(t, "a scan", direct.Docs.Description)
}

// TestRefinement_AHoistingFormatNarrowsItsKind pins the judge in both orders: a
// format a Scalar hoists for is narrower than its bare kind, and so are items
// than none, as a field redeclared the same two ways is
// (docs/compilers/openapi.md#allof-redeclared-property).
func TestRefinement_AHoistingFormatNarrowsItsKind(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		a, b string
		want func(t *testing.T, doc *ir.Document, id ir.TypeID)
	}{
		"email over string": {"{type: string}", "{type: string, format: email}",
			func(t *testing.T, doc *ir.Document, id ir.TypeID) {
				t.Helper()
				sc, ok := doc.Types[id].(*ir.Scalar)
				require.True(t, ok, "%T", doc.Types[id])
				require.NotNil(t, sc.Encoding)
				assert.Equal(t, "email", sc.Encoding.Name)
			}},
		"byte over string": {"{type: string}", "{type: string, format: byte}",
			func(t *testing.T, doc *ir.Document, id ir.TypeID) {
				t.Helper()
				sc, ok := doc.Types[id].(*ir.Scalar)
				require.True(t, ok, "%T", doc.Types[id])
				require.NotNil(t, sc.Encoding)
				assert.Equal(t, "base64", sc.Encoding.Name)
			}},
		"uuid over string": {"{type: string}", "{type: string, format: uuid}",
			func(t *testing.T, doc *ir.Document, id ir.TypeID) {
				t.Helper()
				primitive, ok := doc.Types[id].(*ir.Primitive)
				require.True(t, ok, "%T", doc.Types[id])
				assert.Equal(t, ir.PrimitiveUUID, primitive.PrimitiveKind)
			}},
		"items over none": {"{type: array}", "{type: array, items: {type: string}}",
			func(t *testing.T, doc *ir.Document, id ir.TypeID) {
				t.Helper()
				list, ok := doc.Types[id].(*ir.List)
				require.True(t, ok, "%T", doc.Types[id])
				primitive, ok := doc.Types[list.ElementType.Target].(*ir.Primitive)
				require.True(t, ok)
				assert.Equal(t, ir.PrimitiveString, primitive.PrimitiveKind)
			}},
		"narrower items": {"{type: array, items: {type: string}}", "{type: array, items: {type: string, format: uuid}}",
			func(t *testing.T, doc *ir.Document, id ir.TypeID) {
				t.Helper()
				list, ok := doc.Types[id].(*ir.List)
				require.True(t, ok, "%T", doc.Types[id])
				primitive, ok := doc.Types[list.ElementType.Target].(*ir.Primitive)
				require.True(t, ok)
				assert.Equal(t, ir.PrimitiveUUID, primitive.PrimitiveKind)
			}},
		"a subset of an enum": {"{enum: [a, b]}", "{enum: [a]}",
			func(t *testing.T, doc *ir.Document, id ir.TypeID) {
				t.Helper()
				en, ok := doc.Types[id].(*ir.Enum)
				require.True(t, ok, "%T", doc.Types[id])
				assert.Len(t, en.Members, 1)
			}},
		"a redaction names no shape": {"{type: string, format: password}", "{type: string, format: uuid}",
			func(t *testing.T, doc *ir.Document, id ir.TypeID) {
				t.Helper()
				primitive, ok := doc.Types[id].(*ir.Primitive)
				require.True(t, ok, "%T", doc.Types[id])
				assert.Equal(t, ir.PrimitiveUUID, primitive.PrimitiveKind)
			}},
		"a type array's member": {"{type: [string, integer]}", "{type: string, format: email}",
			func(t *testing.T, doc *ir.Document, id ir.TypeID) {
				t.Helper()
				_, ok := doc.Types[id].(*ir.Scalar)
				assert.True(t, ok, "%T", doc.Types[id])
			}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, entries := range [][2]string{{testCase.a, testCase.b}, {testCase.b, testCase.a}} {
				doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Holder:\n      type: object\n"+
					"      properties:\n        f: {allOf: ["+entries[0]+", "+entries[1]+"]}\n"))
				assert.Empty(t, withCode(diags, diag.DegradedConstruct), entries)
				property := propertyOf(t, doc, "Holder", "f")
				testCase.want(t, doc, property.Type.Target)
				assert.Empty(t, property.Unmodeled, "the wider entry says nothing the narrower does not")
			}
		})
	}
}

// TestRefinement_AValueComparesAsAnEnumEntryDoes pins a value set read by what its
// members are, not how they are spelled: JSON Schema holds 1 and 1.0 to be one
// value, so neither what a set narrows nor a default it takes turns on the
// spelling, and two lists of them share their member.
func TestRefinement_AValueComparesAsAnEnumEntryDoes(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", `    Level: {type: integer, enum: [1, 2], default: 1}
    Whole: {type: number, default: 1.0}
    Narrowed: {allOf: [{$ref: '#/components/schemas/Level'}, {enum: [1.0]}]}
    Overlap: {allOf: [{type: number, enum: [1.0, 2.0]}, {type: integer, enum: [1, 2]}]}
    Lists: {allOf: [{enum: [[1.0, 2]]}, {enum: [[1, 2.0], [3]]}]}
    Exponent: {allOf: [{enum: [15.0e-1]}, {enum: [1.5]}]}
    Holder:
      type: object
      properties:
        level: {allOf: [{$ref: '#/components/schemas/Level'}, {enum: [1.0]}]}
        whole: {allOf: [{$ref: '#/components/schemas/Whole'}, {enum: [1]}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"Narrowed", "Overlap", "Lists", "Exponent"} {
		assert.NotEqual(t, ir.KindModel, typeByName(doc, name).Kind(), name)
	}
	for _, wire := range []string{"level", "whole"} {
		property := propertyOf(t, doc, "Holder", wire)
		assert.IsType(t, &ir.Enum{}, doc.Types[property.Type.Target], wire)
		assert.NotNil(t, property.Default, "%s: the set takes the $ref's default", wire)
	}
}

// TestRefinement_ATieOfKindsNeitherWithinTheOtherChoosesNone pins two
// conjuncts naming kinds neither of which lies within the other, as many
// conjuncts lying within each: no rule ranks them, so neither is the
// principal, and in either order the position is the primitive of the kinds
// they admit together, or the top type where those are an array, keeping both
// with a report at each: whole where they write one keyword apart, else each
// keyword under its own key, but a type naming exactly the primitive, which
// the node restates. Beside the allOf, the keywords there decide, as they do
// wherever no entry is chosen.
func TestRefinement_ATieOfKindsNeitherWithinTheOtherChoosesNone(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		a, b string
		// primitive is what the position is.
		primitive ir.PrimitiveKind
		// keys are what it keeps, both entries whole where nil.
		keys []string
		// reported is the one entry drawing a report, both where "".
		reported string
	}{
		"two hoisting formats": {"{type: string, format: email}", "{type: string, format: hostname}", ir.PrimitiveString, nil, ""},
		"two table formats":    {"{type: string, format: date}", "{type: string, format: uuid}", ir.PrimitiveString, nil, ""},
		"a format and a bare wider one": {"{type: integer, format: int32}", "{type: integer, format: uint32}",
			ir.PrimitiveInteger, nil, ""},
		"two element types": {"{type: array, items: {type: string}}", "{type: array, items: {type: integer}}",
			ir.PrimitiveAny, nil, ""},
		"a value set reaching past a type": {"{type: string}", "{enum: [a, 1]}", ir.PrimitiveString,
			[]string{"openapi:enum"}, "{enum: [a, 1]}"},
		"two type lists": {"{type: [string, boolean]}", "{type: [string, integer]}", ir.PrimitiveString, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, order := range [][]string{{testCase.a, testCase.b}, {testCase.b, testCase.a}} {
				entries := strings.Join(order, ", ")
				doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Holder:\n      type: object\n"+
					"      properties:\n        f: {allOf: ["+entries+"]}\n"))
				openapitest.RequireNoErrorDiags(t, diags)
				property := propertyOf(t, doc, "Holder", "f")
				assert.Equal(t, ir.PrimitiveTypeID(testCase.primitive), property.Type.Target, entries)
				keys := testCase.keys
				if keys == nil {
					keys = []string{"openapi:allOf/0", "openapi:allOf/1"}
				}
				assert.Equal(t, keys, slices.Sorted(maps.Keys(property.Unmodeled)), entries)
				reported := []jsontext.Pointer{"/components/schemas/Holder/properties/f/allOf/0", "/components/schemas/Holder/properties/f/allOf/1"}
				if testCase.reported != "" {
					reported = []jsontext.Pointer{jsontext.Pointer(fmt.Sprintf("/components/schemas/Holder/properties/f/allOf/%d", slices.Index(order, testCase.reported)))}
				}
				assert.Equal(t, reported, openapitest.PointersOf(diags, diag.DegradedConstruct), entries)
			}
		})
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Holder:\n      type: object\n"+
		"      properties:\n        f: {type: string, format: email, allOf: [{type: string, format: hostname}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	irProperty := propertyOf(t, doc, "Holder", "f")
	assert.NotEqual(t, ir.PrimitiveTypeID(ir.PrimitiveAny), irProperty.Type.Target, "beside the allOf, the keywords there decide")
	held := irProperty.Unmodeled
	if owned, ok := doc.Types[irProperty.Type.Target]; ok && len(held) == 0 {
		held = owned.Common().Unmodeled
	}
	assert.Contains(t, held, "openapi:allOf/0")
}

// TestRefinement_AlikeConjunctsPartOnWhatTheirNodeReads pins ties between
// conjuncts admitting alike, in either order: the one writing a keyword its
// node reads from it alone is the principal, keeping nothing; two writing such
// keywords otherwise choose neither, the string both admit taking each from its
// conjunct, the type both write kept once; a union written
// twice is one, kept nowhere; and words beside the allOf tying with an entry
// name the position, the entry folding, so a value set there is the
// position's own node.
func TestRefinement_AlikeConjunctsPartOnWhatTheirNodeReads(t *testing.T) {
	t.Parallel()
	const union = "{oneOf: [{type: string}, {type: integer}]}"
	for name, testCase := range map[string]struct {
		beside, a, b string
		kept         int
		top          bool
		node         ir.TypeID
		// reports is how many reports of a degraded lowering, where not kept.
		reports int
	}{
		"one writes content": {"", "{type: string}", "{type: string, contentEncoding: base64}", 0, false, "", 0},
		// The content vocabulary reaches any conjunct, and the type both write
		// the string node they lower to restates: nothing is kept or reported.
		"each writes other": {"", "{type: string, contentEncoding: base64}", "{type: string, contentMediaType: text/plain}",
			0, false, "type/anonymous/components/schemas/Holder/properties/f", 0},
		"a union written twice":  {"", union, union, 0, false, "", 0},
		"words beside the allOf": {"type: string, ", "{type: string, description: d}", "{type: string, minLength: 1}", 0, false, "", 0},
		"a set beside the allOf": {"enum: [a, b], ", "{enum: [b, a]}", "{enum: [a, b], description: d}", 0, false,
			"type/anonymous/components/schemas/Holder/properties/f", 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, entries := range []string{testCase.a + ", " + testCase.b, testCase.b + ", " + testCase.a} {
				doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Holder:\n      type: object\n"+
					"      properties:\n        f: {"+testCase.beside+"allOf: ["+entries+"]}\n"))
				openapitest.RequireNoErrorDiags(t, diags)
				property := propertyOf(t, doc, "Holder", "f")
				assert.Equal(t, testCase.top, property.Type.Target == ir.PrimitiveTypeID(ir.PrimitiveAny), entries)
				assert.Len(t, property.Unmodeled, testCase.kept, entries)
				assert.Len(t, withCode(diags, diag.DegradedConstruct), max(testCase.kept, testCase.reports), entries)
				if testCase.node != "" {
					assert.Equal(t, testCase.node, property.Type.Target, entries)
				}
			}
		})
	}
}

// TestRefinement_DecidedByTheSetInEveryOrder pins that the entries' order and
// where a target is declared decide nothing, by two whole documents.
func TestRefinement_DecidedByTheSetInEveryOrder(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct{ a, b string }{
		"annotations":              {"{description: mine}", "{$ref: '#/components/schemas/Str'}"},
		"a narrowing":              {"{enum: [a]}", "{$ref: '#/components/schemas/Str'}"},
		"an intersection":          {"{type: integer}", "{type: integer, format: int32}"},
		"two conjuncts":            {"{description: mine}", "{minLength: 1}"},
		"a kept one":               {"{$ref: '#/components/schemas/Port'}", "{format: int32}"},
		"a format with no kind":    {"{type: integer}", "{format: int32}"},
		"items with no kind":       {"{type: array}", "{items: {type: string}}"},
		"a value set with no kind": {"{enum: [a]}", "{format: email}"},
		"an agreement": {
			"{description: same, $ref: '#/components/schemas/Str'}", "{description: same}",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			compile := func(first, second, tail string) (*ir.Document, []string) {
				doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
					"    Holder:\n      type: object\n      properties:\n"+
						"        f: {allOf: ["+first+", "+second+"]}\n"+tail))
				out := reported(diags)
				for i, r := range out {
					out[i] = strings.NewReplacer("allOf/0", "allOf/N", "allOf/1", "allOf/N").Replace(r)
				}
				return doc, out
			}
			after, reportsA := compile(testCase.a, testCase.b, refinementTargets)
			before, reportsB := compile(testCase.b, testCase.a, refinementTargets)
			if diff := cmp.Diff(typeShapes(after), typeShapes(before)); diff != "" {
				t.Errorf("the entries' order decided the node (-a +b):\n%s", diff)
			}
			assert.ElementsMatch(t, reportsA, reportsB)

			first, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", refinementTargets+
				"    Holder:\n      type: object\n      properties:\n        f: {allOf: ["+testCase.a+", "+testCase.b+"]}\n"))
			if diff := cmp.Diff(after.Types, first.Types, orderInvariantIR()...); diff != "" {
				t.Errorf("the declaration order decided the document (-after +before):\n%s", diff)
			}
		})
	}
}

// TestRefinement_ANoKindConjunctIsNeverThePrincipal pins that a conjunct naming
// no kind cannot decide what the position is: its `maxItems` or `items`
// qualifies a kind it does not hold, so it stays beside the conjunct that
// names one, in either order, and the position is no top type. The
// kind-inference policy reads an `items` as an array where nothing declares a
// kind, never against a conjunct that does. A `format` the kind takes is read
// off the conjunct writing it, as written beside the kind
// (TestRefinement_AFormatOnAnEntryTypesTheKindBesideIt).
func TestRefinement_ANoKindConjunctIsNeverThePrincipal(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		kinded, unkinded string
		want             ir.TypeID
	}{
		"maxItems": {"{type: string}", "{maxItems: 2}", "type/primitive/string"},
		"items":    {"{type: string}", "{items: {type: string}}", "type/primitive/string"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, entries := range []string{testCase.kinded + ", " + testCase.unkinded, testCase.unkinded + ", " + testCase.kinded} {
				doc, diags := parseFull(t, openapitest.ComponentSpec("    T: {allOf: ["+entries+"]}\n"))
				alias, ok := doc.Types[componentID("T")].(*ir.Scalar)
				require.True(t, ok, "%s: %#v", entries, doc.Types[componentID("T")])
				assert.Equal(t, testCase.want, alias.Base.Target, entries)
				assert.Len(t, alias.Unmodeled, 1, "the conjunct naming no kind is kept: %s", entries)
				assert.Len(t, diags, 1, "and reported once: %s", entries)
			}
		})
	}
}

// TestRefinement_AFormatOnAnEntryTypesTheKindBesideIt pins a `format` on an
// entry beside one declaring the kind it qualifies: the node reads the format
// off the conjunct writing it, so the position is the primitive the two select
// written flat, with nothing kept or reported, in either order.
func TestRefinement_AFormatOnAnEntryTypesTheKindBesideIt(t *testing.T) {
	t.Parallel()
	for _, entries := range []string{"{type: integer}, {format: int32}", "{format: int32}, {type: integer}"} {
		doc, diags := parseFull(t, openapitest.ComponentSpec("    T: {allOf: ["+entries+"]}\n"))
		alias, ok := doc.Types[componentID("T")].(*ir.Scalar)
		require.True(t, ok, "%s: %#v", entries, doc.Types[componentID("T")])
		require.NotNil(t, alias.Base, entries)
		assert.Equal(t, primitive(ir.PrimitiveInt32), alias.Base.Target, entries)
		assert.Empty(t, alias.Unmodeled, entries)
		assert.Empty(t, diags, entries)
	}
}

// TestRefinement_BooleanItemsReadAsWhatTheyAdmit pins `items: true`, which says
// nothing, so a list saying more is chosen over it, and `items: false`, which
// admits no element, so it is chosen over a list saying less. Each element type
// holds in either order, and the other entry keeps nothing, since nothing it
// says is left unsaid.
func TestRefinement_BooleanItemsReadAsWhatTheyAdmit(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		list, other string
		element     ir.TypeKind
	}{
		"true":            {"{type: array, items: {type: string}}", "{type: array, items: true}", ir.KindPrimitive},
		"false":           {"{type: array, items: {type: string}}", "{type: array, items: false}", ir.KindModel},
		"false, a format": {"{type: array, items: {type: string, format: uuid}}", "{type: array, items: false}", ir.KindModel},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, entries := range []string{testCase.list + ", " + testCase.other, testCase.other + ", " + testCase.list} {
				doc, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    T: {allOf: ["+entries+"]}\n"))
				list, ok := doc.Types[componentID("T")].(*ir.List)
				require.True(t, ok, "%s: %#v", entries, doc.Types[componentID("T")])
				assert.Equal(t, testCase.element, doc.Types[list.ElementType.Target].Kind(), entries)
				assert.NotEqual(t, ir.TypeID("type/primitive/any"), list.ElementType.Target, entries)
				assert.Empty(t, list.Unmodeled, entries)
			}
		})
	}
}

// TestRefinement_NoConjunctNamingAKindLeavesTheTopType pins the same rule where
// nothing names a kind: no conjunct decides, so the position admits what the
// keywords do and the entry's format is kept under its own key.
func TestRefinement_NoConjunctNamingAKindLeavesTheTopType(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, openapitest.ComponentSpec("    T: {allOf: [{format: int32}]}\n"))
	alias, ok := doc.Types[componentID("T")].(*ir.Scalar)
	require.True(t, ok, "%#v", doc.Types[componentID("T")])
	assert.Equal(t, ir.TypeID("type/primitive/any"), alias.Base.Target)
	assert.Contains(t, alias.Unmodeled, "openapi:format")
}

// typeShapes renders what the first property of Holder says and the kind of what
// it refers to, every position of an allOf entry spelled alike, so two orders of
// one list compare equal. Which entry of two orders holds a kept keyword differs
// by its index alone, so only the count of them is compared.
func typeShapes(doc *ir.Document) string {
	model := doc.Types[componentID("Holder")].(*ir.Model)
	property := model.Properties[0]
	typeDef := doc.Types[property.Type.Target]
	rendered, err := json.Marshal(struct {
		Docs        ir.Docs
		Constraints *ir.Constraints
		Nullable    bool
		Visibility  ir.Visibility
		Kept        int
		Kind        string
	}{property.Docs, property.Constraints, property.Type.Nullable, property.Visibility, len(property.Unmodeled), fmt.Sprintf("%T", typeDef)})
	if err != nil {
		return err.Error()
	}
	if _, ok := typeDef.(*ir.Primitive); ok {
		return string(rendered) + string(property.Type.Target)
	}
	return string(rendered)
}

// TestRefinement_TwinsTheRefSpelling holds a 3.0 allOf refining a $ref to the
// 3.1 $ref writing the same keywords beside it: for annotations and value
// bounds the two are one document, at every position. Provenance differs only
// in the pointer a keyword kept in an entry is read at, and a decorator's own
// hint, which no emitter renders, by what docs/compilers/openapi.md#union says.
func TestRefinement_TwinsTheRefSpelling(t *testing.T) {
	t.Parallel()
	keywords := map[string]string{
		"a description":   "description: mine",
		"a title":         "title: mine",
		"an example":      "example: mine",
		"deprecated":      "deprecated: true",
		"a bound":         "maxLength: 3",
		"a pattern":       "pattern: '^a'",
		"an extension":    "x-kept: 1",
		"a redaction":     "format: password",
		"readOnly":        "readOnly: true",
		"writeOnly":       "writeOnly: true",
		"a default":       "default: mine",
		"a negation":      "not: {enum: [x]}",
		"external docs":   "externalDocs: {url: 'https://example.com'}",
		"xml":             "xml: {name: mine}",
		"several at once": "description: mine, maxLength: 3, default: mine",
	}
	options := append(orderInvariantIR(), cmpopts.IgnoreFields(ir.Provenance{}, "Pointer"),
		cmpopts.IgnoreFields(ir.UnmodeledEntry{}, "Provenance"), cmpopts.IgnoreFields(ir.TypeCommon{}, "Name"))
	for name, keyword := range keywords {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			const ref = "$ref: '#/components/schemas/Str'"
			equivalent, equivalentDiags := parseFull(t, strings.Replace(positionsDoc(refinementTargets, "{"+ref+", "+keyword+"}"),
				"openapi: 3.0.3", "openapi: 3.1.0", 1))
			for spelling, written := range map[string]string{
				"beside":   "{allOf: [{" + ref + "}], " + keyword + "}",
				"an entry": "{allOf: [{" + ref + "}, {" + keyword + "}]}",
			} {
				doc, diags := parseFull(t, positionsDoc(refinementTargets, written))
				if diff := cmp.Diff(equivalent.Types, doc.Types, options...); diff != "" {
					t.Errorf("%s: the types differ from the $ref's (-ref +allOf):\n%s", spelling, diff)
				}
				if diff := cmp.Diff(equivalent.Services, doc.Services, options...); diff != "" {
					t.Errorf("%s: the services differ from the $ref's (-ref +allOf):\n%s", spelling, diff)
				}
				assert.Len(t, withCode(diags, diag.DegradedConstruct), len(withCode(equivalentDiags, diag.DegradedConstruct)), spelling)
			}
		})
	}
}

// TestRefinement_StructuralKeywordsPartFromTheRefSpelling pins where the twin
// above stops: a structural keyword the reference already says is consumed
// TestRefinement_StructuralKeywordsBesideARefAreConsumedAsBesideTheAllOf pins
// that a type the reference already says is consumed beside a 3.1 $ref as
// beside an allOf of it: the two are one conjunction.
func TestRefinement_StructuralKeywordsBesideARefAreConsumedAsBesideTheAllOf(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", refinementTargets+`    Holder:
      type: object
      properties:
        allOf: {allOf: [{$ref: '#/components/schemas/Port'}], type: integer}
        beside: {$ref: '#/components/schemas/Port', type: integer}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"allOf", "beside"} {
		property := propertyOf(t, doc, "Holder", name)
		assert.Empty(t, property.Unmodeled, name)
		assert.Equal(t, componentID("Port"), property.Type.Target, name)
	}
}

// TestRefinement_AnEntryHoldsWhatItsNodeDoes pins an inline principal: a value
// set's node sits at the position, holding what the entry writes as any
// conjunct's flattened entry, a keyword nothing reads kept with the entry
// whole, and one that reduces to a shared primitive speaks at the position.
func TestRefinement_AnEntryHoldsWhatItsNodeDoes(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Holder:
      type: object
      properties:
        shared: {allOf: [{type: string, description: mine, x-kept: 1, default: d, readOnly: true}]}
        owned: {allOf: [{type: string, enum: [a], description: mine, x-kept: 1, default: a, readOnly: true, fancy: 1}]}
    Items:
      type: array
      items: {allOf: [{type: string, enum: [a], default: a}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	shared := propertyOf(t, doc, "Holder", "shared")
	assert.Equal(t, "mine", shared.Docs.Description)
	assert.Contains(t, shared.Unmodeled, "openapi:x-kept")
	require.NotNil(t, shared.Default)
	assert.NotEmpty(t, shared.Visibility.Only)

	owned := propertyOf(t, doc, "Holder", "owned")
	assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/Holder/properties/owned"), owned.Type.Target,
		"the node sits at the position, whichever conjunct decides it")
	en, ok := doc.Types[owned.Type.Target].(*ir.Enum)
	require.True(t, ok)
	assert.Equal(t, "mine", en.Docs.Description)
	assert.Contains(t, en.Unmodeled, "openapi:x-kept")
	assert.NotContains(t, owned.Unmodeled, "openapi:x-kept", "one home per declaration")
	assert.Empty(t, owned.Unmodeled, "and its node keeps what the position does")
	assert.Equal(t, []string{"openapi:fancy", "openapi:x-kept"}, unmodeledKeys(en.Unmodeled))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.UnknownSchemaKeyword, ir.SeverityInfo,
		"/components/schemas/Holder/properties/owned/allOf/0/fancy"), `keyword "fancy" has no field`)
	assert.Equal(t, "owned", en.Name.Hint, "named for the position, not the entry's index")
	require.NotNil(t, owned.Default, "what binds a use reaches the carrier all the same")
	assert.NotEmpty(t, owned.Visibility.Only)

	items, ok := typeByName(doc, "Items").(*ir.List)
	require.True(t, ok)
	element, ok := doc.Types[items.ElementType.Target].(*ir.Enum)
	require.True(t, ok, "got %T", doc.Types[items.ElementType.Target])
	assert.Contains(t, element.Unmodeled, "openapi:default", "and with no carrier its node keeps it")
}

// TestRefinement_ARefEntrysSiblingsAreThePositions pins a $ref entry writing
// keywords beside itself: they are conjuncts of the position, as the same
// keywords on an entry of their own are, so the carrier holds them and the
// position is the use of the target, with no node at the entry.
func TestRefinement_ARefEntrysSiblingsAreThePositions(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", refinementTargets+`    Holder:
      type: object
      properties:
        f: {allOf: [{$ref: '#/components/schemas/Str', description: beside, readOnly: true}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	property := propertyOf(t, doc, "Holder", "f")
	assert.Equal(t, componentID("Str"), property.Type.Target)
	assert.Equal(t, "beside", property.Docs.Description)
	assert.NotEmpty(t, property.Visibility.Only)
	assert.NotContains(t, doc.Types, ir.TypeID("type/anonymous/components/schemas/Holder/properties/f/allOf/0"))
}

// TestRefinement_VariantNamedAsItsRef pins a union branch refining a $ref: named
// as the $ref is, in every spelling, and by its position where it holds none.
func TestRefinement_VariantNamedAsItsRef(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", refinementTargets+`    U:
      oneOf:
        - allOf: [{$ref: '#/components/schemas/Str'}]
        - allOf: [{$ref: '#/components/schemas/Port'}, {description: mine}]
        - allOf: [{$ref: '#/components/schemas/Mode'}, {enum: [set]}]
        - allOf: [{type: boolean}]
`))
	openapitest.RequireNoErrorDiags(t, diags)
	union, ok := typeByName(doc, "U").(*ir.Union)
	require.True(t, ok)
	require.Len(t, union.Variants, 4)
	assert.Equal(t, "str", union.Variants[0].Name.Hint)
	assert.Equal(t, "port", union.Variants[1].Name.Hint)
	assert.Equal(t, "mode", union.Variants[2].Name.Hint)
	assert.Equal(t, "variant_3", union.Variants[3].Name.Hint)
}

// TestRefinement_FlattensAsItsFlatSpelling pins that nesting changes nothing: a
// wrapper's entries are conjuncts, and a wrapper writing the type decides as
// one written beside them does.
func TestRefinement_FlattensAsItsFlatSpelling(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", refinementTargets+`    Holder:
      type: object
      properties:
        nested: {allOf: [{allOf: [{$ref: '#/components/schemas/Str'}], description: mine}]}
        typed: {allOf: [{type: string, allOf: [{maxLength: 3}]}, {description: mine}]}
`))
	assert.Empty(t, withCode(diags, diag.DegradedConstruct))
	nested := propertyOf(t, doc, "Holder", "nested")
	assert.Equal(t, componentID("Str"), nested.Type.Target)
	assert.Equal(t, "mine", nested.Docs.Description)

	typed := propertyOf(t, doc, "Holder", "typed")
	primitive, ok := doc.Types[typed.Type.Target].(*ir.Primitive)
	require.True(t, ok, "got %T", doc.Types[typed.Type.Target])
	assert.Equal(t, ir.PrimitiveString, primitive.PrimitiveKind)
	require.NotNil(t, typed.Constraints)
	assert.Equal(t, "mine", typed.Docs.Description)
}

// TestRefinement_ANullOnlyEntryIsTheNull pins `type: "null"` refining a
// nullable string, in either order: the Enum with no member a schema of null
// alone lowers to (docs/compilers/openapi.md#null-alone), nullable, not the
// empty object nor the string.
func TestRefinement_ANullOnlyEntryIsTheNull(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Holder:
      type: object
      properties:
        f: {allOf: [{type: 'null'}, {type: [string, 'null']}]}
        g: {allOf: [{type: [string, 'null']}, {type: 'null'}]}
`))
	assert.Empty(t, diags)
	for _, wire := range []string{"f", "g"} {
		property := propertyOf(t, doc, "Holder", wire)
		assert.True(t, property.Type.Nullable, wire)
		enum, ok := doc.Types[property.Type.Target].(*ir.Enum)
		require.True(t, ok, "%s: got %T", wire, doc.Types[property.Type.Target])
		assert.Empty(t, enum.Members, wire)
		assert.True(t, enum.Closed, wire)
	}
}

// TestRefinement_MissingItemsIsAskedOfTheConjunction pins
// docs/compilers/openapi.md#missing-array-items beside a refinement: the rule
// is asked of the conjunction, so an array no conjunct writes `items` for is
// reported once, at its position, and one whose $ref's target writes them is
// not.
func TestRefinement_MissingItemsIsAskedOfTheConjunction(t *testing.T) {
	t.Parallel()
	_, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", refinementTargets+`    Lowers: {allOf: [{type: array}]}
    Restates: {allOf: [{$ref: '#/components/schemas/Names'}, {type: array}]}
`))
	assert.Equal(t, []string{"/components/schemas/Lowers"}, pointerStrings(openapitest.PointersOf(diags, diag.MissingArrayItems)))
}

// pointerStrings renders pointers for a comparison with literals.
func pointerStrings[P ~string](pointers []P) []string {
	out := make([]string, 0, len(pointers))
	for _, p := range pointers {
		out = append(out, string(p))
	}
	return out
}

// TestRefinement_PastItsBudgetWhatIsLeftDecides pins the bounds on the reading:
// a target it cannot finish reading cuts the comparison of two conjuncts, and
// what the conjuncts say decides, never a Model for a string: beside a type
// saying nothing past its kind the $ref is the position. A format beside it
// reads alike on both sides of a bound: beside the enum the uuid, selecting a
// primitive, is kept on the use, and beside the chain it lowers as its flat
// twin. One read to the
// last step refines, and one $ref weighed alone refines alike on both sides of
// each bound (docs/compilers/openapi.md#allof-refinement).
func TestRefinement_PastItsBudgetWhatIsLeftDecides(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 256, schema.MaxAdmissionReads, "docs/compilers/openapi.md#allof-refinement says so")
	assert.Equal(t, 4096, schema.MaxAdmissionMembers, "docs/compilers/openapi.md#allof-refinement says so")
	assert.Equal(t, 64, schema.MaxRefinedConjuncts, "docs/compilers/openapi.md#allof-refinement says so")
	// S and F weigh two conjuncts, which a read past a bound cannot compare,
	// F's naming no kind; One weighs one $ref alone, which it need not.
	uses := func(target string) string {
		return "    S: {allOf: [{$ref: '#/components/schemas/" + target + "'}, {type: string}]}\n" +
			"    F: {allOf: [{$ref: '#/components/schemas/" + target + "'}, {format: uuid}]}\n" +
			"    One: {allOf: [{$ref: '#/components/schemas/" + target + "'}], maxLength: 3}\n"
	}
	enum := func(members int) string {
		var builder strings.Builder
		builder.WriteString("    Big:\n      type: string\n      enum:\n")
		for i := range members {
			fmt.Fprintf(&builder, "        - m%d\n", i)
		}
		return builder.String() + uses("Big")
	}
	// A hop reads the $ref naming it and the schema it lands on.
	chain := func(hops int) string {
		var builder strings.Builder
		builder.WriteString(uses("C0"))
		for i := range hops - 1 {
			fmt.Fprintf(&builder, "    C%d: {allOf: [{$ref: '#/components/schemas/C%d'}]}\n", i, i+1)
		}
		fmt.Fprintf(&builder, "    C%d: {type: string}\n    FTwin: {type: string, format: uuid}\n", hops-1)
		return builder.String()
	}
	keeps := func(t *testing.T, doc *ir.Document) {
		t.Helper()
		f, ok := typeByName(doc, "F").(*ir.Scalar)
		require.True(t, ok, "F is a use of the reference: got %T", typeByName(doc, "F"))
		require.NotNil(t, f.Base)
		assert.Equal(t, componentID("Big"), f.Base.Target)
		assert.Nil(t, f.Encoding, "no Encoding is named after a recognized format")
		require.Contains(t, f.Unmodeled, "openapi:format")
		assert.Equal(t, ir.ReasonDegradedLowering, f.Unmodeled["openapi:format"].Reason)
	}
	lowersAsItsTwin := func(t *testing.T, doc *ir.Document) {
		t.Helper()
		assertLowersAsItsEquivalent(t, doc, "F", "FTwin")
	}
	for name, testCase := range map[string]struct {
		within, past, target string
		format               func(*testing.T, *ir.Document)
	}{
		"enum members": {enum(schema.MaxAdmissionMembers), enum(schema.MaxAdmissionMembers + 1), "Big", keeps},
		"schemas read": {chain(schema.MaxAdmissionReads / 2), chain(schema.MaxAdmissionReads/2 + 1), "C0", lowersAsItsTwin},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", testCase.within))
			_, ok := typeByName(doc, "S").(*ir.Scalar)
			assert.True(t, ok, "at the bound S refines: got %T", typeByName(doc, "S"))
			testCase.format(t, doc)
			within, ok := typeByName(doc, "One").(*ir.Scalar)
			require.True(t, ok, "at the bound one $ref refines: got %T", typeByName(doc, "One"))
			doc, _ = parseFull(t, openapitest.ComponentSpecVer("3.1.0", testCase.past))
			scalar, ok := typeByName(doc, "S").(*ir.Scalar)
			if assert.True(t, ok, "past it, S is no Model: got %T", typeByName(doc, "S")) && assert.NotNil(t, scalar.Base) {
				assert.Equal(t, componentID(testCase.target), scalar.Base.Target)
			}
			testCase.format(t, doc)
			past, ok := typeByName(doc, "One").(*ir.Scalar)
			require.True(t, ok, "past it, one $ref still refines: got %T", typeByName(doc, "One"))
			assert.Equal(t, within.Base, past.Base)
			assert.Equal(t, within.Constraints, past.Constraints)
		})
	}
}

// assertLowersAsItsEquivalent holds the component name to the node its flat
// twin lowers to: a Scalar over what the twin's is over, keeping its format
// where the twin does.
func assertLowersAsItsEquivalent(t *testing.T, doc *ir.Document, name, equivalent string) {
	t.Helper()
	got, ok := typeByName(doc, name).(*ir.Scalar)
	require.True(t, ok, "%s is a Scalar: got %T", name, typeByName(doc, name))
	want, ok := typeByName(doc, equivalent).(*ir.Scalar)
	require.True(t, ok, "%s is a Scalar: got %T", equivalent, typeByName(doc, equivalent))
	assert.Equal(t, want.Base, got.Base, "%s is over what %s is", name, equivalent)
	_, keeps := want.Unmodeled["openapi:format"]
	_, kept := got.Unmodeled["openapi:format"]
	assert.Equal(t, keeps, kept, "%s keeps its format where %s does", name, equivalent)
}

// TestRefinement_PastItsConjunctBoundTheConjunctsDecide pins the bound on the
// choice, which compares every pair of conjuncts: past it, entries saying
// nothing past their kind leave the string they all name, not a Model.
func TestRefinement_PastItsConjunctBoundTheConjunctsDecide(t *testing.T) {
	t.Parallel()
	entries := func(n int) string {
		return "[" + strings.TrimSuffix(strings.Repeat("{type: string}, ", n), ", ") + "]"
	}
	doc, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {allOf: "+entries(schema.MaxRefinedConjuncts)+"}\n"))
	_, ok := typeByName(doc, "S").(*ir.Scalar)
	assert.True(t, ok, "at the bound it refines: got %T", typeByName(doc, "S"))
	doc, _ = parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {allOf: "+entries(schema.MaxRefinedConjuncts+1)+"}\n"))
	past, ok := typeByName(doc, "S").(*ir.Scalar)
	require.True(t, ok, "past it, it is no Model: got %T", typeByName(doc, "S"))
	require.NotNil(t, past.Base)
	assert.Equal(t, primitive(ir.PrimitiveString), past.Base.Target)
}

// TestRefinement_ACappedEntryIsTheTopType pins a wrapper past the flattening
// depth, whose own allOf the reading does not reach: the position is the top
// type keeping its allOf whole, not a Model.
func TestRefinement_ACappedEntryIsTheTopType(t *testing.T) {
	t.Parallel()
	body := "{type: string}"
	for range statement.MaxFlattenDepth + 2 {
		body = "{allOf: [" + body + "]}"
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+body+"\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	top, ok := typeByName(doc, "S").(*ir.Scalar)
	require.True(t, ok, "got %T", typeByName(doc, "S"))
	require.NotNil(t, top.Base)
	assert.Equal(t, primitive(ir.PrimitiveAny), top.Base.Target)
	assert.Contains(t, top.Unmodeled, "openapi:allOf")
}

// TestRefinement_AKeptEntryTheIRCannotHoldIsNotAnnounced pins the report to what
// was kept: an entry that does not convert is reported as lost, and nothing says it
// was preserved.
func TestRefinement_AKeptEntryTheIRCannotHoldIsNotAnnounced(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", refinementTargets+`    Holder:
      type: object
      properties:
        f: {allOf: [{$ref: '#/components/schemas/Str'}, {fancy: `+unpreservableValue+`}]}
`))
	assert.NotContains(t, propertyOf(t, doc, "Holder", "f").Unmodeled, "openapi:allOf/1")
	assert.True(t, openapitest.HasDiag(diags, diag.UnpreservableConstruct))
	assert.Empty(t, openapitest.MessagesSayingKept(diags))
}

// TestRefinement_RawTextIsComparedWithinADocument pins restated items: a $ref in
// another document's copy resolves elsewhere, so the same text there restates
// nothing.
func TestRefinement_RawTextIsComparedWithinADocument(t *testing.T) {
	t.Parallel()
	doc, diags, _ := compileBeside(t, map[string]string{"other.yaml": `openapi: 3.1.0
info: {title: other, version: "1"}
paths: {}
components:
  schemas:
    Names: {type: array, items: {$ref: '#/components/schemas/Item'}}
    Item: {type: integer}
`}, `openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Item: {type: string}
    Holder:
      type: object
      properties:
        f: {allOf: [{$ref: 'other.yaml#/components/schemas/Names'}, {type: array, items: {$ref: '#/components/schemas/Item'}}]}
        same: {allOf: [{$ref: '#/components/schemas/Local'}, {type: array, items: {$ref: '#/components/schemas/Item'}}]}
    Local: {type: array, items: {$ref: '#/components/schemas/Item'}}
`)
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Contains(t, propertyOf(t, doc, "Holder", "f").Unmodeled, "openapi:items")
	assert.Empty(t, propertyOf(t, doc, "Holder", "same").Unmodeled)
}

// TestRefinement_RawTextIsComparedAgainstOneBase pins restated items within one
// document: under an $id naming another URI, `item.json` names another schema,
// so g's second entry says what h's spells out and is kept as h's is. Text
// writing no $ref reads alike under any base, so k's restates its target's, and
// so does text writing only an absolute $ref, m's.
func TestRefinement_RawTextIsComparedAgainstOneBase(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    A: {$id: 'https://ex.test/a/item.json', type: integer}
    B: {$id: 'https://ex.test/b/item.json', type: string}
    Names: {$id: 'https://ex.test/a/names.json', type: array, items: {$ref: 'item.json'}}
    Holder:
      $id: 'https://ex.test/b/holder.json'
      type: object
      properties:
        g: {allOf: [{$ref: 'https://ex.test/a/names.json'}, {type: array, items: {$ref: 'item.json'}}]}
        h: {allOf: [{$ref: 'https://ex.test/a/names.json'}, {type: array, items: {$ref: 'https://ex.test/b/item.json'}}]}
        k: {allOf: [{$ref: 'https://ex.test/a/words.json'}, {type: array, items: {type: string, minLength: 1}}]}
        m: {allOf: [{$ref: 'https://ex.test/a/absolute.json'}, {type: array, items: {$ref: 'https://ex.test/a/item.json'}}]}
    Words: {$id: 'https://ex.test/a/words.json', type: array, items: {type: string, minLength: 1}}
    Absolute: {$id: 'https://ex.test/a/absolute.json', type: array, items: {$ref: 'https://ex.test/a/item.json'}}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, name := range []string{"g", "h"} {
		assert.Contains(t, propertyOf(t, doc, "Holder", name).Unmodeled, "openapi:items", name)
	}
	for _, name := range []string{"k", "m"} {
		assert.Empty(t, propertyOf(t, doc, "Holder", name).Unmodeled, name)
	}
}

// TestRefinement_ADynamicRefMasksNoKind pins that a $dynamicRef masks no kind:
// one in what a $ref lands on, which that position expands, is read as the
// string it names, so beside a string the allOf is no model, and one on an
// entry, which no position expands, admits every kind, so the object its
// anchor names makes no model of a description beside it.
func TestRefinement_ADynamicRefMasksNoKind(t *testing.T) {
	t.Parallel()
	for name, s := range map[string]string{
		"on an entry": "    S: {allOf: [{$dynamicRef: '#obj'}, {description: d}]}\n",
		"in a target": "    S: {allOf: [{$ref: '#/components/schemas/D'}, {type: string}]}\n    D: {$dynamicRef: '#node'}\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
				"    Node: {$dynamicAnchor: node, type: string}\n    Obj: {$dynamicAnchor: obj, type: object}\n"+s))
			openapitest.RequireNoErrorDiags(t, diags)
			_, ok := typeByName(doc, "S").(*ir.Scalar)
			assert.True(t, ok, "got %T", typeByName(doc, "S"))
		})
	}
}

// TestRefinement_AUnionTargetIsReadByItsBranches pins the reading of a target
// holding a union: a value set each branch fixes is the set, and a branch with no
// value set leaves none.
func TestRefinement_AUnionTargetIsReadByItsBranches(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Holder:
      type: object
      properties:
        anyOfSet: {allOf: [{$ref: '#/components/schemas/Set'}, {enum: [a]}]}
        open: {allOf: [{$ref: '#/components/schemas/Open'}, {enum: [a]}]}
        restated: {allOf: [{$ref: '#/components/schemas/Set'}, {enum: [a, b]}]}
    Set: {anyOf: [{enum: [a]}, {enum: [b]}]}
    Open: {oneOf: [{enum: [a]}, {type: string}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, wire := range []string{"anyOfSet", "open"} {
		_, ok := doc.Types[propertyOf(t, doc, "Holder", wire).Type.Target].(*ir.Enum)
		assert.True(t, ok, wire)
	}
	assert.Equal(t, componentID("Set"), propertyOf(t, doc, "Holder", "restated").Type.Target)
}

// TestRefinement_ValuesCompareAsJSON pins a value set of each kind against the
// type beside it.
func TestRefinement_ValuesCompareAsJSON(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		schema string
		model  bool
	}{
		"booleans":                 {schema: "{allOf: [{type: boolean}, {enum: [true]}]}"},
		"integers":                 {schema: "{allOf: [{type: integer}, {enum: [1, 2]}]}"},
		"a fraction of a number":   {schema: "{allOf: [{type: number}, {enum: [1.5]}]}"},
		"an integer with a point":  {schema: "{allOf: [{type: integer}, {enum: [1.0]}]}"},
		"an exponent":              {schema: "{allOf: [{type: integer}, {enum: [1e3]}]}"},
		"a fraction is no integer": {schema: "{allOf: [{type: integer}, {enum: [1.5]}]}", model: true},
		"a null":                   {schema: "{allOf: [{type: [string, 'null']}, {enum: [a, null]}]}"},
		"a list":                   {schema: "{allOf: [{type: array}, {enum: [[1]]}]}"},
		"a fraction is no string":  {schema: "{allOf: [{type: string}, {enum: [1.5]}]}", model: true},
		"a list is no string":      {schema: "{allOf: [{type: string}, {enum: [[1]]}]}", model: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: "+testCase.schema+"\n"))
			_, isModel := typeByName(doc, "S").(*ir.Model)
			assert.False(t, isModel, "a value set is chosen before a composition: got %T", typeByName(doc, "S"))
			disjoint := openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/S") &&
				openapitest.CountDiagsAt(diags, diag.UnsatisfiableSchema, ir.SeverityWarning) == 1
			assert.Equal(t, testCase.model, disjoint, "the conjuncts share no value exactly where reported: %+v", diags)
		})
	}
}

// TestRefinement_AConstUnreadableIsNoConjunct pins a value set no reading can
// convert: kept and reported as it is, it is no conjunct of the reading, so an
// allOf of it alone is the top type, not a Model.
func TestRefinement_AConstUnreadableIsNoConjunct(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    S: {allOf: [{const: "+unpreservableValue+"}]}\n"))
	top, ok := typeByName(doc, "S").(*ir.Scalar)
	require.True(t, ok, "got %T", typeByName(doc, "S"))
	require.NotNil(t, top.Base)
	assert.Equal(t, primitive(ir.PrimitiveAny), top.Base.Target)
}

// TestRefinement_DecidingSchemaIsAskedOfAWholeChain pins the reader of a body's
// shape through two refinements, one a $ref's and one inline, and past an enum,
// one beside the allOf among them, to the narrower entry it refines to.
func TestRefinement_DecidingSchemaIsAskedOfAWholeChain(t *testing.T) {
	t.Parallel()
	lowerer, _ := schema.LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", `    Blob: {type: string, format: binary}
    Inner: {allOf: [{$ref: '#/components/schemas/Blob'}], description: inner}
    Outer: {allOf: [{$ref: '#/components/schemas/Inner'}, {description: outer}]}
    Inline: {allOf: [{type: string, format: binary}, {description: inline}]}
    Narrowed: {enum: [a, b], allOf: [{type: string, format: binary, enum: [a]}]}
    Bare: {allOf: [{description: says nothing}]}
`))
	schemas := lowerer.Doc.Components.GetSchemas()
	for name, format := range map[string]string{"Outer": "binary", "Inline": "binary", "Narrowed": "binary", "Bare": ""} {
		jsonSchema, ok := schemas.Get(name)
		require.True(t, ok, name)
		assert.Equal(t, format, statement.Parsed(schema.DecidingSchema(lowerer.Ctx, lowerer.Ctx.Statements().Of(jsonSchema).Schema)).GetFormat(), name)
	}
}

// TestRefinement_ItemsItCannotRenderRestateNothing pins the comparison of two
// `items`, one of which holds an extension no JSON renders: in either order the
// list at the position takes the string the two write, no alias taking the
// place of what is kept nowhere, and the extension's finding is drawn once, at
// the items writing it.
func TestRefinement_ItemsItCannotRenderRestateNothing(t *testing.T) {
	t.Parallel()
	bad := "{type: array, items: {type: string, x-t: " + unpreservableValue + "}}"
	good := "{type: array, items: {type: string}}"
	for i, entries := range []string{bad + ", " + good, good + ", " + bad} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {allOf: ["+entries+"]}\n"))
		list, ok := typeByName(doc, "S").(*ir.List)
		require.True(t, ok, "got %T", typeByName(doc, "S"))
		assert.Equal(t, ir.TypeID("type/primitive/string"), list.ElementType.Target, entries)
		badItems := jsontext.Pointer(fmt.Sprintf("/components/schemas/S/allOf/%d/items", i))
		assert.NotContains(t, doc.Types, ir.TypeID("type/anonymous"+badItems), entries)
		assert.Equal(t, []jsontext.Pointer{badItems}, openapitest.PointersOf(diags, diag.DegradedConstruct), entries)
	}
}

// TestRefinement_ANullKeywordRestatesNothingMore pins items restating a $ref's
// but for a keyword written as null, which reads as left out: the entry says
// nothing the $ref does not, so the position keeps no entry.
func TestRefinement_ANullKeywordRestatesNothingMore(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, openapitest.ComponentSpecVer("3.0.3", "    Arr: {type: array, items: {type: string}}\n"+
		"    S: {allOf: [{$ref: '#/components/schemas/Arr'}, {items: {type: string, description: null}}]}\n"))
	typeDef := typeByName(doc, "S")
	require.NotNil(t, typeDef)
	assert.Empty(t, typeDef.Common().Unmodeled)
}

// TestRefinement_ATypeArrayPrincipalKeepsWhatNoVariantHolds pins an inline
// principal that lowers as a type array: what none of its variants holds, a
// bound no listed type takes, is kept on the union it lowers to, at the
// position, as a type array written alone keeps it, whether the keyword sits on
// the entry or beside the allOf, and a bound one takes lands on that variant.
func TestRefinement_ATypeArrayPrincipalKeepsWhatNoVariantHolds(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    OnBranch: {allOf: [{type: [string, integer], minProperties: 1, minLength: 1}]}\n"+
			"    Beside: {type: [string, integer], minProperties: 1, minLength: 1, allOf: [{description: d}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	branch, ok := typeByName(doc, "OnBranch").(*ir.Union)
	require.True(t, ok, "got %T", typeByName(doc, "OnBranch"))
	assert.Equal(t, []string{"openapi:minProperties"}, unmodeledKeys(branch.Unmodeled))
	beside, ok := typeByName(doc, "Beside").(*ir.Union)
	require.True(t, ok, "got %T", typeByName(doc, "Beside"))
	assert.Equal(t, []string{"openapi:minProperties"}, unmodeledKeys(beside.Unmodeled))
	assert.Equal(t, "d", beside.Docs.Description)
	for _, union := range []*ir.Union{branch, beside} {
		stringType, isScalar := doc.Types[union.Variants[0].Type.Target].(*ir.Scalar)
		require.True(t, isScalar, "got %T", doc.Types[union.Variants[0].Type.Target])
		assert.Equal(t, &ir.Constraints{MinLength: new(int64(1))}, stringType.Constraints)
		assert.Equal(t, ir.TypeID("type/primitive/integer"), union.Variants[1].Type.Target)
	}
}

// TestRefinement_AValueBoundOnAnEntryBesideATypeListLandsOnItsVariant pins a
// value bound on an entry of an allOf beside a type list: it folds onto the
// variant whose type takes it, as the same bound beside the allOf does, and the
// entry is consumed, in either entry order and with entries writing bounds of
// different groups. A bound no listed type takes stays with its entry, reported.
// A collection bound there lands on the list variant
// (TestCollectionBound_OnAnEntryLandsAsItsFlatSpelling).
func TestRefinement_AValueBoundOnAnEntryBesideATypeListLandsOnItsVariant(t *testing.T) {
	t.Parallel()
	stringConstraints := &ir.Constraints{MaxLength: new(int64(2))}
	number := &ir.Constraints{Min: new(ir.DecimalLiteral("1"))}
	for _, testCase := range []struct {
		name, allOf string
		held        [2]*ir.Constraints
		kept        []string
	}{
		{"one entry", "[{maxLength: 2}]", [2]*ir.Constraints{stringConstraints, nil}, nil},
		{"after another", "[{description: d}, {maxLength: 2}]", [2]*ir.Constraints{stringConstraints, nil}, nil},
		{"two groups", "[{maxLength: 2}, {minimum: 1}]", [2]*ir.Constraints{stringConstraints, number}, nil},
		{"two groups reversed", "[{minimum: 1}, {maxLength: 2}]", [2]*ir.Constraints{stringConstraints, number}, nil},
		{"no listed type takes it", "[{maxLength: 2}, {minProperties: 1}]", [2]*ir.Constraints{stringConstraints, nil},
			[]string{"openapi:minProperties"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
				"    OnBranch: {type: [string, integer], format: x-mine, allOf: "+testCase.allOf+"}\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			union, ok := typeByName(doc, "OnBranch").(*ir.Union)
			require.True(t, ok, "got %T", typeByName(doc, "OnBranch"))
			assert.Equal(t, testCase.kept, unmodeledKeys(union.Unmodeled))
			for i, want := range testCase.held {
				scalar, isScalar := doc.Types[union.Variants[i].Type.Target].(*ir.Scalar)
				require.True(t, isScalar, "got %T", doc.Types[union.Variants[i].Type.Target])
				assert.Equal(t, want, scalar.Constraints, "variant %d", i)
			}
			if testCase.kept != nil {
				assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo,
					"/components/schemas/OnBranch/allOf/1"), "no home for minProperties written on this inline entry")
				return
			}
			assert.Empty(t, diags)
		})
	}
}

// TestRefinement_AnEntryBoundBesideATypeListIsReadAtTheEntry pins where a type
// array's variant reads what a folding entry writes: at the entry's own
// pointer, so a count past 64 bits the variant keeps is kept and reported where
// the entry writes it, beside the count it states.
func TestRefinement_AnEntryBoundBesideATypeListIsReadAtTheEntry(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    OnBranch: {type: [string, integer], allOf: [{maxLength: 99999999999999999999, minLength: 1}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	union, ok := typeByName(doc, "OnBranch").(*ir.Union)
	require.True(t, ok, "got %T", typeByName(doc, "OnBranch"))
	assert.Empty(t, union.Unmodeled, "the entry folded")
	stringType, ok := doc.Types[union.Variants[0].Type.Target].(*ir.Scalar)
	require.True(t, ok, "got %T", doc.Types[union.Variants[0].Type.Target])
	assert.Equal(t, &ir.Constraints{MinLength: new(int64(1))}, stringType.Constraints)
	kept, ok := stringType.Unmodeled["openapi:maxLength"]
	require.True(t, ok)
	assert.Equal(t, jsontext.Pointer("/components/schemas/OnBranch/allOf/0/maxLength"), kept.Provenance.Pointer)
	require.Len(t, diags, 1, "%+v", diags)
	assert.Equal(t, jsontext.Pointer("/components/schemas/OnBranch/allOf/0"), diags[0].Provenance.Pointer)
}

// TestRefinement_AnEmptyAllOfOnAnEntryIsKept pins an entry writing `allOf: []`:
// nothing flattens it, so its keyword stays, as in a composition.
func TestRefinement_AnEmptyAllOfOnAnEntryIsKept(t *testing.T) {
	t.Parallel()
	doc, _ := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Holder:
      type: object
      properties:
        f: {allOf: [{type: string, allOf: []}]}
`))
	assert.Contains(t, propertyOf(t, doc, "Holder", "f").Unmodeled, "openapi:allOf/0")
}

// TestRefinement_KeywordsBesideARefAreNotConjuncts pins where a refinement stops:
// an allOf beside a $ref, or beside a $dynamicRef, is no refinement, and an entry
// TestRefinement_AnAllOfBesideARefCombinesItsConjunction pins that an allOf
// beside a $ref adds its entries to the conjunction the $ref is one conjunct
// of, so an entry speaks for the position as it would beside no $ref, and that
// a $dynamicRef the position does not expand, kept on its carrier, masks no
// kind: the conjuncts beside it decide, and nothing makes a model of a string.
func TestRefinement_AnAllOfBesideARefCombinesItsConjunction(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", refinementTargets+`    Node: {$dynamicAnchor: node, type: string}
    Holder:
      type: object
      properties:
        beside: {$ref: '#/components/schemas/Str', allOf: [{description: branch, default: b}]}
        dynamic: {$dynamicRef: '#node', allOf: [{description: branch}]}
        dynamicRef: {$dynamicRef: '#node', allOf: [{$ref: '#/components/schemas/Bound'}]}
    Bound: {type: string, readOnly: true}
    Items:
      type: array
      items: {$ref: '#/components/schemas/Str', allOf: [{description: branch}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	beside := propertyOf(t, doc, "Holder", "beside")
	assert.Equal(t, componentID("Str"), beside.Type.Target)
	assert.Equal(t, "branch", beside.Docs.Description, "the entry speaks for the position")
	require.NotNil(t, beside.Default)
	assert.Empty(t, beside.Unmodeled)
	dynamic := propertyOf(t, doc, "Holder", "dynamic")
	assert.Equal(t, "branch", dynamic.Docs.Description)
	assert.Contains(t, dynamic.Unmodeled, "openapi:$dynamicRef")
	dynamicRef := propertyOf(t, doc, "Holder", "dynamicRef")
	assert.Equal(t, componentID("Bound"), dynamicRef.Type.Target, "the $ref beside it decides")
	assert.NotEmpty(t, dynamicRef.Visibility.Only)
	assert.Contains(t, dynamicRef.Unmodeled, "openapi:$dynamicRef")
	items, ok := typeByName(doc, "Items").(*ir.List)
	require.True(t, ok)
	assert.Equal(t, "branch", doc.Types[items.ElementType.Target].Common().Docs.Description, "an items beside a $ref reads its entry too")
}

// TestRefinement_DeclaredBeforeItsTarget pins a use lowered before what it names:
// the reference needs no node to sit yet, which it would to hold anything.
func TestRefinement_DeclaredBeforeItsTarget(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3", `    Items:
      type: array
      items: {allOf: [{$ref: '#/components/schemas/Late'}]}
    Late: {type: string}
`))
	assert.Empty(t, diags)
	items, ok := typeByName(doc, "Items").(*ir.List)
	require.True(t, ok)
	assert.Equal(t, componentID("Late"), items.ElementType.Target)
}

// TestRefinement_ValueSetsNoneWithinEveryOtherIntersection pins the choice past
// a value set within every other: none is here, so, in either order, the
// position is the Enum of the members every set holds, each set kept, though
// one lies within more of the others than another does.
func TestRefinement_ValueSetsNoneWithinEveryOtherIntersection(t *testing.T) {
	t.Parallel()
	for _, entries := range []string{
		"{enum: [a, b, c]}, {enum: [a, b]}, {enum: [b, c, d]}",
		"{enum: [b, c, d]}, {enum: [a, b]}, {enum: [a, b, c]}",
	} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Holder:\n      type: object\n"+
			"      properties:\n        f: {allOf: ["+entries+"]}\n"))
		openapitest.RequireNoErrorDiags(t, diags)
		property := propertyOf(t, doc, "Holder", "f")
		en, ok := doc.Types[property.Type.Target].(*ir.Enum)
		require.True(t, ok, "%s: got %T", entries, doc.Types[property.Type.Target])
		require.Len(t, en.Members, 1, entries)
		assert.Equal(t, "b", en.Members[0].Value.String, entries)
		assert.Empty(t, property.Unmodeled, "%s: the node the position owns keeps what it keeps", entries)
		assert.Equal(t, []string{"openapi:allOf/0", "openapi:allOf/1", "openapi:allOf/2"}, slices.Sorted(maps.Keys(en.Unmodeled)),
			"%s: it keeps every set", entries)
	}
}

// TestRefinement_ANullBothConjunctsAdmitIsAValue pins the reading of OpenAPI 3.0's
// nullable: it adds null to a type, so a value set of null alone shares a value
// with one, where in 3.1 the keyword reads as nothing and no value is shared. A
// value set is chosen before the composition either way, so both lower to it.
func TestRefinement_ANullBothConjunctsAdmitIsAValue(t *testing.T) {
	t.Parallel()
	const s = "    S: {allOf: [{type: string, nullable: true}, {enum: [null]}]}\n"
	for _, version := range []string{"3.0.3", "3.1.0"} {
		doc, _ := parseFull(t, openapitest.ComponentSpecVer(version, s))
		en, ok := typeByName(doc, "S").(*ir.Enum)
		require.True(t, ok, "%s: got %T", version, typeByName(doc, "S"))
		assert.Empty(t, en.Members, version)
	}
}

// TestRefinement_AnEntryDisagreeingStaysWhole pins the fold in a refinement: two
// entries disagreeing keep every keyword whole, on the carrier and on a node, and
// neither reaches a typed field, in either order.
func TestRefinement_AnEntryDisagreeingStaysWhole(t *testing.T) {
	t.Parallel()
	const ref = "{$ref: '#/components/schemas/Str'}"
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", refinementTargets+`    Holder:
      type: object
      properties:
        one: {allOf: [`+ref+`, {description: a}, {description: b}]}
        two: {allOf: [{description: b}, {description: a}, `+ref+`]}
    Items:
      type: array
      items: {allOf: [`+ref+`, {pattern: a}, {pattern: b}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Len(t, withCode(diags, diag.DegradedConstruct), 6)
	for wire, keys := range map[string][]string{
		"one": {"openapi:allOf/1", "openapi:allOf/2"},
		"two": {"openapi:allOf/0", "openapi:allOf/1"},
	} {
		property := propertyOf(t, doc, "Holder", wire)
		assert.Equal(t, "from the target", property.Docs.Description, wire)
		for _, key := range keys {
			assert.Contains(t, property.Unmodeled, key, wire)
		}
	}
	items, ok := typeByName(doc, "Items").(*ir.List)
	require.True(t, ok)
	alias := aliasAt(t, doc, items.ElementType)
	assert.Nil(t, alias.Constraints, "no pattern takes the place of the two")
	assert.Contains(t, alias.Unmodeled, "openapi:allOf/1")
	assert.Contains(t, alias.Unmodeled, "openapi:allOf/2")
}

// TestRefinement_AnEntryReadAgainstAnotherBaseFoldsNothing pins a refinement's
// inline entry under an $id naming another URI: its `not` names A there, so it
// is kept whole, with the reason, rather than folded onto the use.
func TestRefinement_AnEntryReadAgainstAnotherBaseFoldsNothing(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    A: {$id: 'https://ex.test/a/n.json', type: string}
    Str: {type: string}
    Holder:
      type: object
      properties:
        f: {allOf: [{$ref: '#/components/schemas/Str'}, {$id: 'https://ex.test/a/x.json', not: {$ref: 'n.json'}}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	property := propertyOf(t, doc, "Holder", "f")
	assert.Contains(t, property.Unmodeled, "openapi:allOf/1")
	assert.NotContains(t, property.Unmodeled, "openapi:not")
	assert.Contains(t,
		openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/Holder/properties/f/allOf/1"),
		"reads its $refs against another base")
}

// TestRefinement_ALoopBesideAnEntrySayingNothingIsAReferenceLoop pins a
// self-reference beside an inline entry writing only a comment: the entry is
// says nothing, so the allOf is a hop of a reference chain closing on itself,
// the loop its bare twin `{$ref: CY, $comment: c}` is, one openapi/cyclic-ref
// error and the top type keeping nothing, with no report of its own
// (docs/compilers/openapi.md#reference-cycles).
func TestRefinement_ALoopBesideAnEntrySayingNothingIsAReferenceLoop(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    CX: {allOf: [{$ref: '#/components/schemas/CX'}, {$comment: c}]}\n"+
		"    CY: {$ref: '#/components/schemas/CY', $comment: c}\n"))
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/CX", "/components/schemas/CY"}, openapitest.PointersOf(diags, diag.CyclicRef))
	assert.Empty(t, openapitest.PointersOf(diags, diag.DegradedConstruct), "a loop's member draws no report of its own")
	for _, name := range []string{"CX", "CY"} {
		scalar, ok := typeByName(doc, name).(*ir.Scalar)
		require.True(t, ok, "%s: %T", name, typeByName(doc, name))
		require.NotNil(t, scalar.Base)
		assert.Equal(t, primitive(ir.PrimitiveAny), scalar.Base.Target, name)
		assert.Empty(t, scalar.Unmodeled, name)
	}
}

// TestRefinement_ALoopThroughAHopIsReadByKind pins a loop closing through a hop
// beside an entry saying nothing, no pure hop loop while the other member
// writes a kind: read to its greatest fixpoint by kind, the member writing the
// kind is it, keeping its $ref with the info that the loop admits every kind
// there, and the hop sits over it, so no kind is lost and no loop is reported
// (docs/compilers/openapi.md#reference-cycles).
func TestRefinement_ALoopThroughAHopIsReadByKind(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    NA: {allOf: [{$ref: '#/components/schemas/NB'}, {type: string}]}\n"+
		"    NB: {allOf: [{$ref: '#/components/schemas/NA'}, true]}\n"))
	assert.Empty(t, openapitest.PointersOf(diags, diag.CyclicRef), "no reference loop")
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/NA/allOf/0"}, openapitest.PointersOf(diags, diag.DegradedConstruct))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/NA/allOf/0"),
		"which admits every kind there, so what its other conjuncts say decides")
	na, ok := typeByName(doc, "NA").(*ir.Scalar)
	require.True(t, ok, "%T", typeByName(doc, "NA"))
	assert.Equal(t, primitive(ir.PrimitiveString), na.Base.Target)
	assert.Contains(t, na.Unmodeled, "openapi:$ref")
	nb, ok := typeByName(doc, "NB").(*ir.Scalar)
	require.True(t, ok, "%T", typeByName(doc, "NB"))
	assert.Equal(t, componentID("NA"), nb.Base.Target, "the hop sits over NA")
}

// TestRefinement_AnEntryDisagreeingOnADefaultKeepsItsOwn pins an inline entry
// writing a default otherwise than the keywords beside the allOf, beside a
// primitive principal: the position's default is taken, what the entry writes
// alike folds, its bound reaching the node, and its default is kept on the
// node under its entry's key, with one report naming it
// (docs/compilers/openapi.md#allof-inline-residue).
func TestRefinement_AnEntryDisagreeingOnADefaultKeepsItsOwn(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    D: {default: a, allOf: [{type: string}, {default: b, maxLength: 3}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	scalar, ok := typeByName(doc, "D").(*ir.Scalar)
	require.True(t, ok, "%T", typeByName(doc, "D"))
	require.NotNil(t, scalar.Constraints)
	require.NotNil(t, scalar.Constraints.MaxLength)
	assert.EqualValues(t, 3, *scalar.Constraints.MaxLength, "what the entry writes alike folds")
	assert.Contains(t, unmodeledKeys(scalar.Unmodeled), "openapi:allOf/1", "the entry's default is kept under its key")
	assert.NotEmpty(t, openapitest.PointersOf(diags, diag.DegradedConstruct))
}

// TestRefinement_ALoopBesideAnIdentifierIsAReferenceLoop pins a self-reference
// writing an identifier beside its allOf. An identifier says nothing of the
// instance, so the hop is one of a reference chain, as one writing notes is,
// and closes the loop a bare $ref beside the same identifier closes: one
// openapi/cyclic-ref at it, the top type, and nothing it keeps of its own
// (docs/compilers/openapi.md#reference-cycles). It overturns the base's
// reading, where the identifier made the hop a refinement keeping its $ref.
func TestRefinement_ALoopBesideAnIdentifierIsAReferenceLoop(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    CX: {allOf: [{$ref: '#/components/schemas/CX'}], $anchor: cx}\n    BX: {$ref: '#/components/schemas/BX', $anchor: bx}\n"))
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/BX", "/components/schemas/CX"}, openapitest.PointersOf(diags, diag.CyclicRef))
	for _, name := range []string{"CX", "BX"} {
		scalar, ok := typeByName(doc, name).(*ir.Scalar)
		require.True(t, ok, "%s: %T", name, typeByName(doc, name))
		require.NotNil(t, scalar.Base)
		assert.Equal(t, primitive(ir.PrimitiveAny), scalar.Base.Target, name)
		assert.Empty(t, scalar.Unmodeled, name)
	}
	assert.Empty(t, openapitest.PointersOf(diags, diag.DegradedConstruct), "the loop's members report nothing of their own")
}

// TestRefinement_AnIfBranchNarrowingWithinAKindRemovesNone holds an `if`
// whose `then` writes a keyword narrowing within a kind, a maxLength or a
// required, to the kinds its keywords admit, in every spelling and in either
// order: no kind it admits is read as refused, so a union branch writing it
// beside a string, or beside an enum of strings, is no branch sharing no value
// with the rest, and an allOf entry writing it beside a Model's entry leaves
// the position the Model its flat twin is.
func TestRefinement_AnIfBranchNarrowingWithinAKindRemovesNone(t *testing.T) {
	t.Parallel()
	const anyOf = "anyOf: [{if: {type: string}, then: {maxLength: 2}}, {type: integer}]"
	rows := map[string]struct {
		rest, part string
		model      bool
	}{
		"Typed":  {rest: "type: string", part: anyOf},
		"Enum":   {rest: "enum: [abc, x]", part: anyOf},
		"Object": {rest: "type: object, properties: {a: {type: string}}", part: "if: {type: object}, then: {required: [a]}", model: true},
	}
	for name, row := range rows {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spellings := openapitest.Spellings(row.rest, row.part)
			for spelling, schema := range openapitest.Reversed(row.rest, row.part) {
				spellings[spelling+"Reversed"] = schema
			}
			var written strings.Builder
			for spelling, schema := range spellings {
				written.WriteString("    " + spelling + ": " + schema + "\n")
			}
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", written.String()))
			openapitest.RequireNoErrorDiags(t, diags)
			for spelling := range spellings {
				if row.model {
					assert.IsType(t, &ir.Model{}, typeByName(doc, spelling), spelling)
					assert.Empty(t, warningsUnder(diags, spelling), spelling)
					continue
				}
				warned := warningsUnder(diags, spelling)
				require.Len(t, warned, 1, spelling)
				assert.Contains(t, warned[0].Message, "(anyOf/1: integer)", "%s: the integer branch alone is dead", spelling)
			}
		})
	}
}
