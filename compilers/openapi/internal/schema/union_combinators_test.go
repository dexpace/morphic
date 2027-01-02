// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

// TestUnionCombinators_CoDeclaredKeepsTheBoundsWrittenBesideIt pins that
// keeping a union verbatim does not cost the position the value constraints
// written beside it. The alias holding the union owns the pointer, so
// homeDeclaration does not hoist the alias that would carry the bounds,
// and this alias must carry them itself (GitHub #343). Both reasons that keep a
// union hoist the same alias, and anyOf takes the same path as oneOf. The last
// case pins that a co-declared bound pair adds nothing beside the union.
func TestUnionCombinators_CoDeclaredKeepsTheBoundsWrittenBesideIt(t *testing.T) {
	t.Parallel()
	three := int64(3)
	ten, five, zero := ir.DecimalLiteral("10"), ir.DecimalLiteral("5"), ir.DecimalLiteral("0")
	cases := []struct {
		name, schemas, unionKey string
		reason                  ir.UnmodeledReason
		want                    ir.Constraints
		wantKept                []string
	}{
		{
			name:     "a validation-only union",
			schemas:  "    A: {type: string, minLength: 3, oneOf: [{minLength: 1}, {minLength: 2}]}\n",
			unionKey: "openapi:oneOf",
			reason:   ir.ReasonValidationOnly,
			want:     ir.Constraints{MinLength: &three},
			wantKept: []string{"openapi:oneOf"},
		},
		{
			name:     "a union kept as a degraded lowering",
			schemas:  "    A: {type: number, minimum: 10, multipleOf: 5, oneOf: [{type: string}, {maximum: 99}]}\n",
			unionKey: "openapi:oneOf",
			reason:   ir.ReasonDegradedLowering,
			want:     ir.Constraints{Min: &ten, MultipleOf: &five},
			wantKept: []string{"openapi:oneOf"},
		},
		{
			name:     "an anyOf kept in place of a oneOf",
			schemas:  "    A: {type: string, minLength: 3, anyOf: [{minLength: 1}, {minLength: 2}]}\n",
			unionKey: "openapi:anyOf",
			reason:   ir.ReasonValidationOnly,
			want:     ir.Constraints{MinLength: &three},
			wantKept: []string{"openapi:anyOf"},
		},
		{
			// Both bound keywords reach a field, so the union is the only
			// entry on the node: a co-declared pair adds nothing beside it.
			name:     "co-declared bounds beside a union",
			schemas:  "    A: {type: number, minimum: 10, exclusiveMinimum: 0, oneOf: [{minLength: 1}, {minLength: 2}]}\n",
			unionKey: "openapi:oneOf",
			reason:   ir.ReasonValidationOnly,
			want:     ir.Constraints{Min: &ten, ExclusiveMin: &zero},
			wantKept: []string{"openapi:oneOf"},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(testCase.schemas))
			openapitest.RequireNoErrorDiags(t, diags)

			sc, ok := typeByName(doc, "A").(*ir.Scalar)
			require.True(t, ok, "the preserved union hoists an alias over the shared primitive")
			entry, ok := sc.Unmodeled[testCase.unionKey]
			require.True(t, ok, "and keeps the union on it")
			assert.Equal(t, testCase.reason, entry.Reason)
			require.NotNil(t, sc.Constraints, "while keeping the bounds written beside it")
			assert.Empty(t, cmp.Diff(testCase.want, *sc.Constraints), "(-want +got)")
			assert.Equal(t, testCase.wantKept, unmodeledKeys(sc.Unmodeled),
				"the union is the only entry kept on the node")
		})
	}
}

// TestUnionCombinators_PassedOverBranchSetIsKept covers the preference nothing
// used to record (GitHub #35). loweredKeyword takes oneOf whenever it is written
// and falls back to anyOf only when it is not, so a schema declaring both lost
// the anyOf outright — no variant, no Unmodeled entry, no diagnostic. The two
// conjoin, and one ir.Union carries one branch set, so the chosen set stays the
// union and the other is kept beside it. Its string branch shares no kind
// with the anyOf, so it is dead and the oneOf is kept too.
func TestUnionCombinators_PassedOverBranchSetIsKept(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    S:
      oneOf: [{type: string}, {type: integer}]
      anyOf: [{type: number}, {type: boolean}]
`))
	openapitest.RequireNoErrorDiags(t, diags)

	union, ok := typeByName(doc, "S").(*ir.Union)
	require.True(t, ok, "the chosen branch set still becomes the union")
	assert.Len(t, union.Variants, 1, "one variant per live oneOf branch")
	assert.Contains(t, union.Unmodeled, "openapi:oneOf", "the oneOf holding a dead branch is kept")
	entry, ok := union.Unmodeled["openapi:anyOf"]
	require.True(t, ok, "the set loweredKeyword passed over is kept; got %v", union.Unmodeled)
	assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
	assert.JSONEq(t, `[{"type":"number"},{"type":"boolean"}]`, string(entry.Value))
	assert.Contains(t,
		openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/S"),
		"lowered as its oneOf, with anyOf kept verbatim under Unmodeled")
}

// TestUnionCombinators_NullBranchDoesNotCollapsePastTheAnyOf covers the second
// site of the same preference. A {X, null} oneOf normally collapses to nullable
// X, which resolves the position straight to X's own node, leaving the
// co-declared anyOf nowhere of its own to sit; it was dropped there too. Here
// the anyOf keeps both the string and the null out, so every branch of the
// oneOf is dead: the position is what nothing else says, keeping both.
func TestUnionCombinators_NullBranchDoesNotCollapsePastTheAnyOf(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    S:
      oneOf: [{type: string}, {type: "null"}]
      anyOf: [{type: number}, {type: boolean}]
`))
	openapitest.RequireNoErrorDiags(t, diags)

	scalar, ok := typeByName(doc, "S").(*ir.Scalar)
	require.True(t, ok, "the collapse is declined; got %v", typeByName(doc, "S"))
	assert.Contains(t, scalar.Unmodeled, "openapi:oneOf")
	assert.Contains(t, scalar.Unmodeled, "openapi:anyOf", "and the node the position owns carries the set passed over")
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/S"))
}

// TestUnionCombinators_AKeptBranchSetDropsAnExtensionNoJSONHolds pins an anyOf
// kept beside the oneOf a union lowers, one of whose branches writes an
// extension that converts to no JSON: the anyOf is kept and reported as
// without the extension, which alone is dropped with its own warning at the
// branch, and a valid document draws no error.
func TestUnionCombinators_AKeptBranchSetDropsAnExtensionNoJSONHolds(t *testing.T) {
	t.Parallel()
	doc := requireKeptWithoutExtension(t, schema.LowerSpec, openapitest.ComponentSpec(`    S:
      oneOf: [{type: string}, {type: integer}]
      anyOf: [{type: number`+unconvertibleExtension+`}]
`), unconvertibleExtension, "/components/schemas/S/anyOf/0")

	union, ok := typeByName(doc, "S").(*ir.Union)
	require.True(t, ok)
	require.Contains(t, union.Unmodeled, "openapi:anyOf", "the branch set is kept")
	assert.JSONEq(t, `[{"type":"number"}]`, string(union.Unmodeled["openapi:anyOf"].Value))
}

// TestUnionCombinators_KeepingIsOrderIndependent states the property over the
// whole document: declining the collapse gives this position a Union of its own
// and makes its branches ordinary union branches, so an outside $ref naming one
// of them must reach the same IR whichever is declared first.
//
// The branch writes a description deliberately. A bare `{type: string}` branch
// resolves through the union to the shared primitive, so the outside $ref alone
// hoists a node at the branch pointer and no hint ever has to agree with
// another. Pinning the union's own variant to that node puts both lowerings on
// the pointer (#181).
func TestUnionCombinators_KeepingIsOrderIndependent(t *testing.T) {
	t.Parallel()
	host := `    S:
      oneOf:
        - {type: string, description: the branch}
        - {type: "null"}
      anyOf: [{type: number}, {type: boolean}]
`
	outsider := "    Outsider: {$ref: '#/components/schemas/S/oneOf/0'}\n"
	first, diags := parseFull(t, openapitest.ComponentSpec(outsider+host))
	openapitest.RequireNoErrorDiags(t, diags)
	last, diags := parseFull(t, openapitest.ComponentSpec(host+outsider))
	openapitest.RequireNoErrorDiags(t, diags)

	for _, doc := range []*ir.Document{first, last} {
		scalar, ok := typeByName(doc, "S").(*ir.Scalar)
		require.True(t, ok, "every branch is dead, so the position keeps both sets")
		assert.Contains(t, scalar.Unmodeled, "openapi:anyOf")
		require.Contains(t, doc.Types, ir.TypeID("type/anonymous/components/schemas/S/oneOf/0"),
			"the $ref lowers the branch at its own node")
	}
	assert.Empty(t, cmp.Diff(first, last, orderInvariantIR()...),
		"declaring the reference before or after the union must not change the IR")
	assert.Empty(t, cmp.Diff(first.Types, last.Types), "nor any name hint in the registry")
}

// TestCollapsedUnion_KeepsItsDiscriminatorAtEveryPosition pins that a
// discriminator beside a oneOf/anyOf that collapses to a nullable reference is
// kept verbatim, whole, by whatever owns the position, with an info diagnostic,
// instead of vanishing (GitHub #595). The reference itself is unchanged. The
// component, the property, an array's items, additionalProperties, a parameter
// and a response body each reach the collapse by their own path.
func TestCollapsedUnion_KeepsItsDiscriminatorAtEveryPosition(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, collapseSpec)
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, validated(t, doc))
	cat := componentID("Cat")

	scalar, ok := typeByName(doc, "W").(*ir.Scalar)
	require.True(t, ok, "the component is an alias over the nullable reference")
	assert.Equal(t, ir.TypeRef{Target: cat, Nullable: true}, *scalar.Base, "the reference is unchanged")
	entry, ok := scalar.Unmodeled["openapi:discriminator"]
	require.True(t, ok, "the component keeps its discriminator")
	assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
	assert.Contains(t, string(entry.Value), "defaultMapping", "the whole object is kept, not just the property name")
	assert.Contains(t, string(entry.Value), `"mapping"`)

	holder, ok := typeByName(doc, "Holder").(*ir.Model)
	require.True(t, ok)
	require.Len(t, holder.Properties, 1)
	assert.Equal(t, ir.TypeRef{Target: cat, Nullable: true}, holder.Properties[0].Type, "the property's reference is unchanged")
	assert.Contains(t, holder.Properties[0].Unmodeled, "openapi:discriminator", "the property carrier keeps it")

	for _, id := range []ir.TypeID{"type/anonymous/components/schemas/L/items", "type/anonymous/components/schemas/M/additionalProperties"} {
		node, ok := doc.Types[id]
		require.True(t, ok, id)
		assert.Contains(t, node.Common().Unmodeled, "openapi:discriminator", "%s keeps it on the node it hoists", id)
	}

	for _, pointer := range []string{
		"/components/schemas/W", "/components/schemas/Holder/properties/w",
		"/components/schemas/L/items", "/components/schemas/M/additionalProperties",
		"/paths/~1p/get/parameters/0/schema", "/paths/~1p/get/responses/200/content/application~1json/schema",
	} {
		assert.Contains(t,
			openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, pointer),
			"lowered to a nullable reference to its one non-null branch, which has no home for discriminator", pointer)
	}
	marshaled := marshalForTest(t, doc)
	assert.Equal(t, 6, strings.Count(marshaled, `"openapi:discriminator"`)+
		strings.Count(marshaled, `"openapi:schema/discriminator"`),
		"one entry per position, including the parameter and the response, none duplicated")
}

// TestCollapsedUnion_KeepsEveryUnreadKeywordItCannotHold pins that the collapse
// keeps unread all a $ref site keeps, not a discriminator rule: a format
// is no more at home on a nullable reference, nor is a collection bound beside
// a reference to an object, which no array bound reads. A null type beside
// the union is a body keeping the object out, so the position is null alone,
// keeping the union (docs/compilers/openapi.md#union-null-only).
func TestCollapsedUnion_KeepsEveryUnreadKeywordItCannotHold(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Cat: {type: object, properties: {kind: {type: string}}}
    Bounded: {` + nullableCat + `, format: uuid, maxItems: 2}
    NullTyped: {` + nullableCat + `, type: 'null'}
`)
	doc, diags := parseFull(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	bounded, ok := typeByName(doc, "Bounded").(*ir.Scalar)
	require.True(t, ok)
	assert.Equal(t, []string{"openapi:format", "openapi:maxItems"}, slices.Sorted(maps.Keys(bounded.Unmodeled)))
	assert.Nil(t, bounded.Constraints)
	assert.Regexp(t, "no home for format, maxItems declared", openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct,
		ir.SeverityInfo, "/components/schemas/Bounded"))

	nullTyped, ok := typeByName(doc, "NullTyped").(*ir.Enum)
	require.True(t, ok, "NullTyped is null alone; got %T", typeByName(doc, "NullTyped"))
	assert.Empty(t, nullTyped.Members)
	assert.Equal(t, []string{"openapi:oneOf"}, slices.Sorted(maps.Keys(nullTyped.Unmodeled)))
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/NullTyped"))
}

// TestCollapsedUnion_ANullTypeKillsEveryOtherBranch holds a type naming null
// alone beside a union of other kinds, flat or beside an allOf, and the 3.0
// null written as a value set, to a body every branch shares no kind with:
// the position is the closed empty Enum, keeping the union once, with one
// warning that no instance satisfies it; at 3.0, whose `nullable: true` the
// nullable-inference policy reads as null for the whole conjunction, that
// warning sits at the union and names the dead branches alone
// (docs/compilers/openapi.md#union-beside-structure).
func TestCollapsedUnion_ANullTypeKillsEveryOtherBranch(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0"} {
		null := "type: 'null'"
		if version == "3.0.3" {
			null = "type: object, enum: [null], nullable: true"
		}
		doc, diags := parseFull(t, openapitest.ComponentSpecVer(version, `    Flat: {`+null+`, anyOf: [{type: string}, {type: integer}]}
    Beside: {allOf: [{`+null+`}], anyOf: [{type: string}, {type: integer}]}
`))
		openapitest.RequireNoErrorDiags(t, diags)
		for _, name := range []string{"Flat", "Beside"} {
			bottom, ok := typeByName(doc, name).(*ir.Enum)
			require.True(t, ok, "%s %s is the closed empty Enum; got %T", version, name, typeByName(doc, name))
			assert.True(t, bottom.Closed, name)
			assert.Empty(t, bottom.Members, name)
			assert.Equal(t, []string{"openapi:anyOf"}, slices.Sorted(maps.Keys(bottom.Unmodeled)), "%s %s", version, name)
			warned := slices.DeleteFunc(diagsUnder(diags, "/components/schemas/"+name), func(diagnostic ir.Diagnostic) bool {
				return diagnostic.Code != diag.UnsatisfiableSchema
			})
			require.Len(t, warned, 1, "%s %s", version, name)
			if version == "3.0.3" {
				// The policy's null is a value of the position: the branches alone are reported.
				assert.Equal(t, jsontext.Pointer("/components/schemas/"+name+"/anyOf"), warned[0].Provenance.Pointer, name)
				assert.Contains(t, warned[0].Message, "so no instance satisfies those branches", name)
			}
		}
	}
}

// TestCollapsedUnion_WithoutAReadDomainKeywordHoistsNothing pins that the same
// positions without one stay as they were: no entry, no diagnostic, and no
// node hoisted for a position that has none.
func TestCollapsedUnion_WithoutAReadDomainKeywordHoistsNothing(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Cat: {type: object, properties: {kind: {type: string}}}
    L: {type: array, items: {` + nullableCat + `}}
`)
	doc, diags := parseFull(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Zero(t, openapitest.CountDiagsAt(diags, diag.DegradedConstruct, ir.SeverityInfo), "%+v", diags)
	assert.NotContains(t, marshalForTest(t, doc), "openapi:discriminator")
	assert.NotContains(t, doc.Types, ir.TypeID("type/anonymous/components/schemas/L/items"), "a bare nullable reference needs no node")
}

// collapseSpec declares a nullable Cat at every position a schema can sit at
// with a discriminator beside it, plus a parameter and a response body.
const collapseSpec = `openapi: 3.2.0
info: {title: T, version: "1"}
paths:
  /p:
    get:
      parameters:
        - name: q
          in: query
          schema:
            ` + nullableCat + `
            discriminator: {propertyName: kind}
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                ` + nullableCat + `
                discriminator: {propertyName: kind}
components:
  schemas:
    Cat: {type: object, properties: {kind: {type: string}}}
    W:
      ` + nullableCat + `
      discriminator: {propertyName: kind, defaultMapping: '#/components/schemas/Cat', mapping: {cat: '#/components/schemas/Cat'}}
    Holder:
      type: object
      properties:
        w:
          anyOf: [{$ref: '#/components/schemas/Cat'}, {type: 'null'}]
          discriminator: {propertyName: kind}
    L:
      type: array
      items:
        ` + nullableCat + `
        discriminator: {propertyName: kind}
    M:
      type: object
      additionalProperties:
        ` + nullableCat + `
        discriminator: {propertyName: kind}
`

const nullableCat = "oneOf: [{$ref: '#/components/schemas/Cat'}, {type: 'null'}]"

// TestCollapsedUnion_AWidenedNullReportsEachUnionsDeadBranches holds a 3.0
// `nullable: true` beside two unions no branch of which lives, which the
// nullable-inference policy reads as null for the whole conjunction: the
// position is that null alone, and each union's dead branches are reported
// once, at its keyword, the position not, as the policy off reports both.
func TestCollapsedUnion_AWidenedNullReportsEachUnionsDeadBranches(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.0.3",
		"    P: {type: object, nullable: true, anyOf: [{type: string}, {type: integer}], oneOf: [{type: boolean}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	_, ok := typeByName(doc, "P").(*ir.Enum)
	require.True(t, ok, "got %T", typeByName(doc, "P"))
	var reported []jsontext.Pointer
	for _, diagnostic := range diagsUnder(diags, "/components/schemas/P") {
		if diagnostic.Code == diag.UnsatisfiableSchema {
			reported = append(reported, diagnostic.Provenance.Pointer)
		}
	}
	assert.ElementsMatch(t, []jsontext.Pointer{"/components/schemas/P/anyOf", "/components/schemas/P/oneOf"}, reported)
}

// TestCollapsedUnion_APassedBranchSayingNothingOfNullSharesIt holds the
// passed-over union of a conjunction the nullable-inference policy reads as
// admitting null to the branches keeping null out: beside its widening, which
// leaves null alone, one saying nothing of null, {required: [a]}, admits it,
// so it is no dead branch and draws no report, where a string beside it does;
// beside a lifted null branch, the object's Model keeps the union, no branch
// of it reported.
func TestCollapsedUnion_APassedBranchSayingNothingOfNullSharesIt(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Lifted: {allOf: [{type: object, properties: {a: {type: string}}}, {oneOf: [{type: 'null'}], anyOf: [{}, {required: [a]}]}]}
    Widened: {type: object, nullable: true, anyOf: [{required: [a]}, {type: string}], oneOf: [{type: boolean}]}
`))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, want := range map[string]struct {
		kind     ir.TypeKind
		reported []string
	}{
		"Lifted":  {kind: ir.KindModel},
		"Widened": {ir.KindEnum, []string{"/components/schemas/Widened/anyOf: 1 of the 2 branches", "/components/schemas/Widened/oneOf: 1 of the 1 branches"}},
	} {
		require.Equal(t, want.kind, typeByName(doc, name).Kind(), name)
		var reported []string
		for _, diagnostic := range diagsUnder(diags, "/components/schemas/"+name) {
			if diagnostic.Code == diag.UnsatisfiableSchema {
				reported = append(reported, string(diagnostic.Provenance.Pointer)+": "+diagnostic.Message[:strings.Index(diagnostic.Message, " branches")+len(" branches")])
			}
		}
		assert.ElementsMatch(t, want.reported, reported, name)
	}
}

// TestCollapsedUnion_AWidenedNullReportsTheBranchesAClosureRefuses holds a
// `nullable: true` the nullable-inference policy reads as null for the whole
// conjunction beside a closure refusing a member every branch of its union
// requires: the position admits that null alone, keeping the union, and the
// one warning sits at the union, naming each branch's refused member, the
// position not.
func TestCollapsedUnion_AWidenedNullReportsTheBranchesAClosureRefuses(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    W: {type: object, nullable: true, properties: {a: {type: string}}, additionalProperties: false, oneOf: [{required: [z]}, {required: [y]}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	enum, ok := typeByName(doc, "W").(*ir.Enum)
	require.True(t, ok, "got %T", typeByName(doc, "W"))
	assert.Empty(t, enum.Members)
	var warned []ir.Diagnostic
	for _, diagnostic := range diagsUnder(diags, "/components/schemas/W") {
		if diagnostic.Code == diag.UnsatisfiableSchema {
			warned = append(warned, diagnostic)
		}
	}
	require.Len(t, warned, 1)
	assert.Equal(t, jsontext.Pointer("/components/schemas/W/oneOf"), warned[0].Provenance.Pointer)
	assert.Contains(t, warned[0].Message, "requires a member the additionalProperties beside it refuses (oneOf/0: z; oneOf/1: y)")
}
