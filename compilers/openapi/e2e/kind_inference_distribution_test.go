// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// closedObjects are two closed objects each requiring a member, which a union
// beside an object keyword names as its branches.
var closedObjects = []string{
	"A: {type: object, properties: {a: {type: string}}, required: [a], additionalProperties: false}",
	"B: {type: object, properties: {b: {type: string}}, required: [b], additionalProperties: false}",
}

// unionOver is a oneOf over $refs to the components named, in that order.
func unionOver(names ...string) string {
	refs := make([]string, 0, len(names))
	for _, n := range names {
		refs = append(refs, "{$ref: '#/components/schemas/"+n+"'}")
	}
	return "oneOf: [" + strings.Join(refs, ", ") + "]"
}

// distributedOver returns the models a union at id composes, each by the
// target its Base names, failing where id is no union of models over a base.
func distributedOver(t *testing.T, doc *ir.Document, id ir.TypeID) map[ir.TypeID]*ir.Model {
	t.Helper()
	union := openapitest.RequireKind[*ir.Union](t, kindNode(t, doc, id), id)
	out := map[ir.TypeID]*ir.Model{}
	for _, variant := range union.Variants {
		model := openapitest.RequireKind[*ir.Model](t, kindNode(t, doc, variant.Type.Target),
			"%s: variant %s", id, variant.Type.Target)
		require.NotNil(t, model.Base, "%s: variant %s", id, variant.Type.Target)
		out[model.Base.Target] = model
	}
	return out
}

// TestKindInference_AClosureRefusingWhatEveryBranchRequiresAdmitsNothing holds
// a closure written beside a union of objects each requiring a member the
// closure's own object does not declare: the closure refuses that member, so
// no branch lives, and the position is the closed model keeping the union,
// with one warning naming each branch's member, as with `type: object` beside
// them, under either kind policy and in both branch orders. A `nullable: true`
// beside it, of no effect at 3.0 beside no type and warned of, the
// nullable-inference policy reads as null for the whole conjunction, which the
// position then admits alone, the refused branches reported at the union.
func TestKindInference_AClosureRefusingWhatEveryBranchRequiresAdmitsNothing(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0"} {
		for _, order := range [][]string{{"A", "B"}, {"B", "A"}} {
			union := unionOver(order...)
			schemas := append(slices.Clone(closedObjects),
				"Closed: {"+union+", additionalProperties: false}",
				"Nullable: {"+union+", additionalProperties: false, nullable: true}",
				"Typed: {"+union+", type: object, additionalProperties: false}")
			t.Run(fmt.Sprintf("%s/%s", version, strings.Join(order, "")), func(t *testing.T) {
				t.Parallel()
				for _, off := range []bool{false, true} {
					inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
						doc, diags := compileKindInference(t, "closure", admissionSpec(version, "", schemas...), off)
						closed := []string{"Closed", "Typed"}
						requirePolicyNullAlone(t, doc)
						var findings []wantFinding
						for _, name := range closed {
							findings = append(findings, wantFinding{code: diag.UnsatisfiableSchema,
								pointer: "/components/schemas/" + name, contains: []string{"a", "b", "additionalProperties"}})
						}
						// The refused branches alone are reported, at the union: the position admits the policy's null.
						findings = append(findings, wantFinding{code: diag.UnsatisfiableSchema, pointer: "/components/schemas/Nullable/oneOf",
							contains: []string{"a", "b", "additionalProperties", "so no instance satisfies them"}})
						if version == "3.0.3" {
							findings = append(findings, wantFinding{code: "openapi/validation/no-effect", pointer: "/components/schemas/Nullable/nullable"})
						}
						requireErrorsAndWarnings(t, diags, findings)
						for _, name := range closed {
							model := openapitest.RequireKind[*ir.Model](t, kindNode(t, doc, componentID(name)), "%s is its closed body", name)
							assert.Equal(t, ir.AdditionalClosed, model.AdditionalPropertiesMode, name)
							assert.Empty(t, model.Properties, name)
							assert.Equal(t, map[string]ir.UnmodeledReason{"openapi:oneOf": ir.ReasonDegradedLowering}, keptOn(model), name)
						}
					})
				}
			})
		}
	}
}

// requirePolicyNullAlone holds Nullable, whose `nullable: true` the policy
// reads as null for the whole conjunction no branch of which lives, to that
// null alone: the closed Enum with no member keeping the union.
func requirePolicyNullAlone(t *testing.T, doc *ir.Document) {
	t.Helper()
	enum := openapitest.RequireKind[*ir.Enum](t, kindNode(t, doc, componentID("Nullable")),
		"Nullable admits the policy's null alone")
	assert.True(t, enum.Closed)
	assert.Empty(t, enum.Members)
	assert.Equal(t, ir.ReasonDegradedLowering, keptOn(enum)["openapi:oneOf"])
}

// TestKindInference_ACatchAllBesideAUnionOfObjectsDistributes holds a catch-all
// beside a union of objects with no type: a union of two models over its
// branches, each holding the catch-all's value type, which also applies to
// the members the branches bring, so it is kept once, with one info.
func TestKindInference_ACatchAllBesideAUnionOfObjectsDistributes(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			schemas := append(slices.Clone(closedObjects),
				"Open: {"+unionOver("A", "B")+", additionalProperties: {type: string}}")
			for _, off := range []bool{false, true} {
				inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
					doc, diags := compileKindInference(t, "catch-all", admissionSpec(version, "", schemas...), off)
					requireErrorsAndWarnings(t, diags, nil)
					variants := distributedOver(t, doc, componentID("Open"))
					require.Len(t, variants, 2)
					for base, model := range variants {
						require.NotNil(t, model.AdditionalProperties, "%s holds the catch-all", base)
						require.NotNil(t, model.AdditionalProperties.Value, base)
						assert.Equal(t, primitive(ir.PrimitiveString), model.AdditionalProperties.Value.Target, base)
					}
					assert.Equal(t, map[jsontext.Pointer]ir.UnmodeledReason{"/components/schemas/Open/additionalProperties": ir.ReasonDegradedLowering},
						keptUnder(doc, "/components/schemas/Open"))
					assert.Equal(t, []jsontext.Pointer{"/components/schemas/Open/additionalProperties"},
						degradedUnder(diags, "/components/schemas/Open"), "one info, at the keyword")
				})
			}
		})
	}
}

// TestKindInference_AClosureBesideAUnionOfOtherKindsIsTheTopType holds a closure
// beside a union naming an object and a string: the branches admit a kind the
// closure does not speak of, so under either policy the schema is the top
// type keeping both.
func TestKindInference_AClosureBesideAUnionOfOtherKindsIsTheTopType(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			schemas := append(slices.Clone(closedObjects),
				"Mixed: {oneOf: [{$ref: '#/components/schemas/A'}, {type: string}], additionalProperties: false}")
			for _, off := range []bool{false, true} {
				inBothOrders(t, schemas, func(t *testing.T, schemas []string) {
					doc, diags := compileKindInference(t, "mixed", admissionSpec(version, "", schemas...), off)
					requireErrorsAndWarnings(t, diags, nil)
					assertUntypedOutcome(t, doc, "Mixed", topKeeping("additionalProperties", "oneOf"))
				})
			}
		})
	}
}

// TestKindInference_AClosedFormBodyBesideAUnionKeysNoPartItsModelsLack holds a
// multipart body writing a closure beside a union of objects: every part its
// content keys an encoding by is a property a model of the document holds.
func TestKindInference_AClosedFormBodyBesideAUnionKeysNoPartItsModelsLack(t *testing.T) {
	t.Parallel()
	body := `paths:
  /f:
    post:
      operationId: f
      requestBody:
        content:
          multipart/form-data:
            schema: {` + unionOver("A", "B") + `, additionalProperties: false}
      responses: {"204": {description: d}}
`
	for _, version := range []string{"3.0.3", "3.1.0"} {
		for _, off := range []bool{false, true} {
			doc, _ := compileKindInference(t, "form", admissionSpec(version, body, closedObjects...), off)
			held := map[ir.PropertyID]bool{}
			for _, td := range doc.Types {
				if model, ok := td.(*ir.Model); ok {
					for _, property := range model.Properties {
						held[property.ID] = true
					}
				}
			}
			content := requestContent(t, operationAt(t, doc, "POST", "/f"))
			for _, part := range slices.Sorted(maps.Keys(content.Encoding)) {
				assert.True(t, held[part], "%s off=%t: the part %s is no property of the document", version, off, part)
			}
		}
	}
}
