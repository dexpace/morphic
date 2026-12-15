// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irverify"
)

// leaf is the well-formed scalar every document below is closed over, so a
// reference that does name a target — the tuple's first element, the clean
// model's property — resolves rather than dangling.
func leaf() *ir.Scalar {
	return &ir.Scalar{
		ID:   "type/x/Leaf",
		Name: ir.Naming{Source: "Leaf", Canonical: "leaf"},
	}
}

// closedDoc returns a document holding tds beside the leaf.
func closedDoc(tds ...ir.TypeDef) *ir.Document {
	scalar := leaf()
	reg := ir.TypeRegistry{scalar.ID: scalar}
	for _, typeDef := range tds {
		reg[typeDef.Common().ID] = typeDef
	}
	return &ir.Document{Types: reg}
}

// operationDoc returns a closed document whose one operation takes parameter.
// It is the fixture outside the type registry: a compiled document holds
// TypeRefs under Services as well as under Types, so a check walking only
// document.Types would miss those while every registry fixture stayed green.
func operationDoc(parameter ir.Parameter) *ir.Document {
	doc := closedDoc()
	doc.Services = []ir.Service{{
		ID:   "service/x/S",
		Name: named("S"),
		Groups: []ir.OperationGroup{{ID: "operation-group/x/S/g", Operations: []ir.Operation{{
			ID:     "operation/x/S/op",
			Name:   named("op"),
			Params: []ir.Parameter{parameter},
		}}}},
	}}
	return doc
}

// credentialsDoc returns a closed document whose one custom scheme declares
// its credential as ref: a TypeRef held under Auth rather than under Types or
// Services.
func credentialsDoc(ref *ir.TypeRef) *ir.Document {
	doc := closedDoc()
	doc.IRVersion = ir.IRVersion
	doc.Auth = map[ir.AuthID]ir.AuthScheme{"auth/x/s": {
		ID: "auth/x/s", Name: named("s"), Kind: ir.AuthKindCustom, Credentials: ref,
	}}
	return doc
}

// typeRefViolations returns the ir/type-ref-no-target violations in doc, so a
// test asserting none is not satisfied by an unrelated violation being absent.
func typeRefViolations(t *testing.T, doc *ir.Document) []irverify.Violation {
	t.Helper()
	var out []irverify.Violation
	for _, violation := range verifyDeclared(doc) {
		if violation.Code == "ir/type-ref-no-target" {
			out = append(out, violation)
		}
	}
	return out
}

// TestVerify_UnionVariantWithNoTargetIsAViolation is the reproducer from GitHub
// #397: a union of one variant passes the arity check, and a target of "" is
// skipped by the reference check, so before this check nothing reported it. The
// dangling code is asserted absent to pin that this is a gap between the two
// checks rather than a defect one of them already covers.
func TestVerify_UnionVariantWithNoTargetIsAViolation(t *testing.T) {
	t.Parallel()
	doc := closedDoc(&ir.Union{
		ID:       "type/x/U",
		Name:     ir.Naming{Source: "U", Canonical: "u"},
		Variants: []ir.Variant{{Type: ir.TypeRef{Target: ""}}},
	})

	all := verifyDeclared(doc)
	assert.NotContains(t, violationCodes(all), "ir/dangling-type-ref", "an empty target is not a dangling one")

	got := typeRefViolations(t, doc)
	require.Len(t, got, 1, "the empty target is reported exactly once")
	assert.Equal(t, "document.Types[type/x/U].Variants[0].Type.Target", got[0].Path,
		"the violation locates the target field, where a dangling one would be reported")
	assert.Contains(t, got[0].Message, "no target")
}

// TestVerify_EmptyTargetIsReportedAtEveryCarrierShape holds the rule to be
// about the TypeRef type rather than the variant position it was noticed at. A
// by-value TypeRef, a slice element, and a non-nil pointer are each reported:
// the IR spells "no type here" as a nil *TypeRef, so a pointer that was
// allocated and then given nothing to name is the same defect as a value. The
// parameter row sits outside document.Types, pinning the walk to the whole
// document.
func TestVerify_EmptyTargetIsReportedAtEveryCarrierShape(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		doc  *ir.Document
		path string
	}{
		{
			name: "a property's type",
			doc: closedDoc(&ir.Model{
				ID:   "type/x/M",
				Name: ir.Naming{Source: "M", Canonical: "m"},
				Properties: []ir.Property{{
					ID:   "property/x/M/f",
					Name: ir.Naming{Source: "f", Canonical: "f"},
					Type: ir.TypeRef{},
				}},
			}),
			path: "document.Types[type/x/M].Properties[0].Type.Target",
		},
		{
			name: "a list's element",
			doc: closedDoc(&ir.List{
				ID:          "type/x/L",
				Name:        ir.Naming{Source: "L", Canonical: "l"},
				ElementType: ir.TypeRef{},
			}),
			path: "document.Types[type/x/L].ElementType.Target",
		},
		{
			name: "a tuple's element",
			doc: closedDoc(&ir.Tuple{
				ID:           "type/x/T",
				Name:         ir.Naming{Source: "T", Canonical: "t"},
				ElementTypes: []ir.TypeRef{{Target: "type/x/Leaf"}, {}},
			}),
			path: "document.Types[type/x/T].ElementTypes[1].Target",
		},
		{
			name: "a tuple's rest, allocated but naming nothing",
			doc: closedDoc(&ir.Tuple{
				ID:   "type/x/T",
				Name: ir.Naming{Source: "T", Canonical: "t"},
				Rest: &ir.TypeRef{},
			}),
			path: "document.Types[type/x/T].Rest.Target",
		},
		{
			name: "a model's base, allocated but naming nothing",
			doc: closedDoc(&ir.Model{
				ID:   "type/x/M",
				Name: ir.Naming{Source: "M", Canonical: "m"},
				Base: &ir.TypeRef{},
			}),
			path: "document.Types[type/x/M].Base.Target",
		},
		{
			name: "a parameter's type, outside the type registry",
			doc:  operationDoc(ir.Parameter{Name: named("p"), Type: ir.TypeRef{}}),
			path: "document.Services[0].Groups[0].Operations[0].Params[0].Type.Target",
		},
		{
			name: "a scheme's credential type, allocated but naming nothing",
			doc:  credentialsDoc(&ir.TypeRef{}),
			path: "document.Auth[auth/x/s].Credentials.Target",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := typeRefViolations(t, tc.doc)
			require.Len(t, got, 1)
			assert.Equal(t, tc.path, got[0].Path)
		})
	}
}

// TestVerify_AbsentOptionalTypeRefIsClean pins the other side of the rule: a nil
// *TypeRef is how the IR says a model declares no base, so it is not a reference
// that names nothing and is not reported. The sibling with a target resolves,
// so the document is clean under every check this file is about.
func TestVerify_AbsentOptionalTypeRefIsClean(t *testing.T) {
	t.Parallel()
	doc := closedDoc(&ir.Model{
		ID:   "type/x/M",
		Name: ir.Naming{Source: "M", Canonical: "m"},
		Base: nil,
		Properties: []ir.Property{{
			ID:   "property/x/M/f",
			Name: ir.Naming{Source: "f", Canonical: "f"},
			Type: ir.TypeRef{Target: "type/x/Leaf"},
		}},
	})
	assert.Empty(t, typeRefViolations(t, doc))
}

// TestVerify_SchemeCredentialsAreReferences holds a scheme's credential type to
// the rules every TypeRef is held to: one naming a registered type is clean,
// and one naming no registered type is dangling, at the field that names it.
func TestVerify_SchemeCredentialsAreReferences(t *testing.T) {
	t.Parallel()
	assert.Empty(t, verifyDeclared(credentialsDoc(&ir.TypeRef{Target: "type/x/Leaf"})))

	got := verifyDeclared(credentialsDoc(&ir.TypeRef{Target: "type/x/Missing"}))
	require.Len(t, got, 1)
	assert.Equal(t, "ir/dangling-type-ref", got[0].Code)
	assert.Equal(t, "document.Auth[auth/x/s].Credentials.Target", got[0].Path)
}

// inferredViolations returns the ir/type-ref-inferred-not-nullable violations
// in doc.
func inferredViolations(t *testing.T, doc *ir.Document) []irverify.Violation {
	t.Helper()
	var out []irverify.Violation
	for _, violation := range verifyDeclared(doc) {
		if violation.Code == "ir/type-ref-inferred-not-nullable" {
			out = append(out, violation)
		}
	}
	return out
}

// TestVerify_AnInferredMarkerOnANonNullableReferenceIsAViolation holds a
// TypeRef's Inferred to the bit it qualifies. A reference that admits null
// carries the marker cleanly, and one that admits none is reported at the
// marker, wherever the reference sits: under Types and under Services alike.
func TestVerify_AnInferredMarkerOnANonNullableReferenceIsAViolation(t *testing.T) {
	t.Parallel()
	model := func(ref ir.TypeRef) *ir.Document {
		return closedDoc(&ir.Model{
			ID:   "type/x/M",
			Name: ir.Naming{Source: "M", Canonical: "m"},
			Properties: []ir.Property{{
				ID: "property/x/M/f", Name: ir.Naming{Source: "f", Canonical: "f"}, Type: ref,
			}},
		})
	}
	param := func(ref ir.TypeRef) *ir.Document {
		return operationDoc(ir.Parameter{ID: "prm/x/S/op/q", Name: named("q"), Type: ref})
	}
	for _, tc := range []struct {
		name string
		doc  *ir.Document
		path string
	}{
		{
			name: "a property's marked reference that admits no null",
			doc:  model(ir.TypeRef{Target: "type/x/Leaf", Inferred: "nullable-inference"}),
			path: "document.Types[type/x/M].Properties[0].Type.Inferred",
		},
		{
			name: "a parameter's marked reference that admits no null",
			doc:  param(ir.TypeRef{Target: "type/x/Leaf", Inferred: "nullable-inference"}),
			path: "document.Services[0].Groups[0].Operations[0].Params[0].Type.Inferred",
		},
		{
			name: "a property's marked reference that admits null",
			doc:  model(ir.TypeRef{Target: "type/x/Leaf", Nullable: true, Inferred: "nullable-inference"}),
		},
		{
			name: "a parameter's unmarked reference that admits no null",
			doc:  param(ir.TypeRef{Target: "type/x/Leaf"}),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := inferredViolations(t, tc.doc)
			if tc.path == "" {
				assert.Empty(t, got)
				return
			}
			require.Len(t, got, 1, "the marker is reported exactly once")
			assert.Equal(t, tc.path, got[0].Path)
			assert.Contains(t, got[0].Message, "nullable-inference")
			assert.Empty(t, typeRefViolations(t, tc.doc), "a marked reference names its target")
		})
	}
}
