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

	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/passes"
)

func assertAllOfInheritance(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	model, ok := doc.Types[componentID("Derived")].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, model.Base, "sole allOf $ref becomes Base")
	assert.Equal(t, componentID("Base"), model.Base.Target)
	assert.Empty(t, model.Mixins)
	_, ok = propertyByWire(model, "extra")
	assert.True(t, ok, "property declared alongside allOf survives")
	// Model-level detail declared alongside allOf must be captured, not dropped.
	assert.Equal(t, "A Base specialized with one extra field.", model.Docs.Description,
		"composed schema keeps its description")
	assert.NotNil(t, model.Deprecation, "composed schema keeps deprecated")
	assert.Equal(t, ir.AdditionalClosed, model.AdditionalPropertiesMode,
		"composed schema keeps additionalProperties: false")
	assert.Contains(t, model.Unmodeled, "openapi:x-team", "composed schema keeps x-* extensions")

	leaf, ok := doc.Types[componentID("Leaf")].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, leaf.Base, "a $ref to a member of a discriminator hierarchy is the Base")
	assert.Equal(t, componentID("Mid"), leaf.Base.Target)
	assert.Equal(t, []ir.TypeRef{{Target: componentID("Other")}}, leaf.Mixins)
	assert.True(t, ir.IsSubtype(doc, componentID("Leaf"), componentID("Root")))
}

func assertAllOfMixins(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	model, ok := doc.Types[componentID("C")].(*ir.Model)
	require.True(t, ok)
	assert.Nil(t, model.Base, "multiple non-hierarchy refs stay Mixins, none is Base")
	require.Len(t, model.Mixins, 2)
	assert.Equal(t, componentID("A"), model.Mixins[0].Target)
	assert.Equal(t, componentID("B"), model.Mixins[1].Target)
}

func assertAllOfInlineMerge(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	model, ok := doc.Types[componentID("Merged")].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, model.Base)
	assert.Equal(t, componentID("Base"), model.Base.Target)
	_, ok = propertyByWire(model, "name")
	assert.True(t, ok, "inline allOf entry contributes its properties")
}

// assertAllOfNestedInline pins the flattening of
// docs/compilers/openapi.md#allof-classification: a nested spelling classifies
// as the flat one does and keeps each property's own pointer. A wrapper writing
// nothing else is kept nowhere, and one that also writes a closure closes the
// model, the closure also kept, with one info, as it applies to members its
// own object does not declare (docs/compilers/openapi.md#additional-properties).
func assertAllOfNestedInline(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	model, ok := doc.Types[componentID("M")].(*ir.Model)
	require.True(t, ok)
	assert.Nil(t, model.Base, "two refs and no hierarchy: none is Base")
	require.Len(t, model.Mixins, 2)
	assert.Equal(t, componentID("A"), model.Mixins[0].Target)
	assert.Equal(t, componentID("B"), model.Mixins[1].Target)
	assert.Empty(t, model.Unmodeled, "the wrapper is flattened, not kept verbatim")

	irModel, ok := doc.Types[componentID("Nested2")].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, irModel.Base, "the sole ref two wrappers down is the Base")
	assert.Equal(t, componentID("A"), irModel.Base.Target)
	property, ok := propertyByWire(irModel, "c")
	require.True(t, ok)
	assert.Equal(t, jsontext.Pointer("/components/schemas/Nested2/allOf/0/allOf/1/properties/c"),
		property.Provenance.Pointer)

	mixed, ok := doc.Types[componentID("Mixed")].(*ir.Model)
	require.True(t, ok)
	mc, ok := propertyByWire(mixed, "c")
	require.True(t, ok)
	assert.True(t, mc.Required, "the wrapper's required list reaches the property inside it")
	wires := make([]string, 0, len(mixed.Properties))
	for _, irProperty := range mixed.Properties {
		wires = append(wires, irProperty.WireName)
	}
	assert.Equal(t, []string{"c", "w"}, wires, "the wrapper's own property merges after its entries'")

	closed, ok := doc.Types[componentID("Closed")].(*ir.Model)
	require.True(t, ok)
	assert.Equal(t, ir.AdditionalClosed, closed.AdditionalPropertiesMode, "a false inside a wrapper still closes")
	assert.Contains(t, closed.Unmodeled, "openapi:allOf/0/allOf/0")
	assert.NotContains(t, closed.Unmodeled, "openapi:allOf/0")

	described, ok := doc.Types[componentID("Described")].(*ir.Model)
	require.True(t, ok)
	assert.Nil(t, described.Base)
	require.Len(t, described.Mixins, 2, "the wrapper's refs compose despite its description")
	assert.Equal(t, componentID("A"), described.Mixins[0].Target)
	assert.Equal(t, componentID("B"), described.Mixins[1].Target)
	assert.Equal(t, ir.AdditionalClosed, described.AdditionalPropertiesMode, "the wrapper's closure closes the model")
	// The closure applies to a and b, which A and B bring and the wrapper's
	// own object does not declare, so it is also kept, with one info.
	closure := unmodeledEntry(t, described.Unmodeled, "openapi:additionalProperties")
	assert.Equal(t, ir.ReasonDegradedLowering, closure.Reason)
	assert.Equal(t, jsontext.Pointer("/components/schemas/Described/allOf/0/additionalProperties"), closure.Provenance.Pointer)
	assert.Len(t, described.Unmodeled, 1, "nothing else of the wrapper is kept")
	assert.Equal(t, "grouped", described.Docs.Description, "and what it says of the position lands there")

	for _, id := range []ir.TypeID{"type/composed/components/schemas/U/oneOf/0", "type/composed/components/schemas/U/oneOf/1"} {
		variant, ok := doc.Types[id].(*ir.Model)
		require.True(t, ok, "%s should be a composed variant", id)
		assert.Equal(t, ir.AdditionalClosed, variant.AdditionalPropertiesMode, "%s: a false nested beside a oneOf closes every variant", id)
		assert.Contains(t, variant.Unmodeled, "openapi:allOf/0/allOf/2/allOf/0", "%s keeps the false at its path", id)
		a, ok := propertyByWire(variant, "a")
		require.True(t, ok, id)
		assert.True(t, a.Required, "%s: the wrapper's required list reaches the variant's property", id)
	}

	for _, diagnostic := range diags {
		if diagnostic.Provenance.Pointer == "/components/schemas/Described/allOf/0/additionalProperties" {
			assert.Equal(t, ir.SeverityInfo, diagnostic.Severity, "the closure's scope is said once")
			continue
		}
		assert.NotEqual(t, diag.DegradedConstruct, diagnostic.Code, "flattening is exact: %+v", diagnostic)
	}
}

func assertAllOfRequiredOnly(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	model, ok := doc.Types[componentID("Derived")].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, model.Base, "the $ref entry still becomes Base")
	name, ok := propertyByWire(model, "name")
	require.True(t, ok, "the inline entry's own property survives")
	assert.True(t, name.Required,
		"a required-only allOf entry attaches across the whole composition, not just its own properties map (issue #29)")
}

// assertRequiredMembers pins where a `required` name lands when no property of
// the object it is written for declares it
// (docs/ir/models.md#required-members): in Model.RequiredProperties, once, beside the
// Required on the properties it does name. The four shapes are four ways an
// object lowers: a plain object, an allOf making a property its base declares
// required, an object whose catch-all governs the name, which stays a Model
// rather than becoming a map since a map requires no key, and the object
// variant of a multi-typed schema.
func assertRequiredMembers(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	plain, ok := doc.Types[componentID("Plain")].(*ir.Model)
	require.True(t, ok)
	id, ok := propertyByWire(plain, "id")
	require.True(t, ok)
	assert.True(t, id.Required, "a declared name is Required on its property")
	assert.Equal(t, []string{"ghost"}, plain.RequiredProperties, "an undeclared one is listed, and the declared one is not")

	created, ok := doc.Types[componentID("CreatedUser")].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, created.Base)
	assert.Equal(t, componentID("User"), created.Base.Target)
	assert.Empty(t, created.Properties, "the base declares id, so the composed model has no property for it")
	assert.Equal(t, []string{"id"}, created.RequiredProperties, "the inherited property it makes required")
	user, ok := doc.Types[componentID("User")].(*ir.Model)
	require.True(t, ok)
	assert.Empty(t, user.RequiredProperties, "the base is not made to require what only its subtype does")
	userID, ok := propertyByWire(user, "id")
	require.True(t, ok)
	assert.False(t, userID.Required, "and its own property stays optional")

	tagged, ok := doc.Types[componentID("Tagged")].(*ir.Model)
	require.True(t, ok, "a required name beside a catch-all keeps the object a Model, not a map")
	assert.NotNil(t, tagged.AdditionalProperties)
	assert.Empty(t, tagged.Properties)
	assert.Equal(t, []string{"a"}, tagged.RequiredProperties, "required only because the catch-all governs it")
	_, isMap := ir.AsMap(tagged)
	assert.False(t, isMap, "AsMap keeps a model that requires a member a Model")

	either, ok := doc.Types[componentID("Either")].(*ir.Union)
	require.True(t, ok)
	var object *ir.Model
	for _, variant := range either.Variants {
		if model, isModel := doc.Types[variant.Type.Target].(*ir.Model); isModel {
			object = model
		}
	}
	require.NotNil(t, object, "the object variant is a Model")
	variantID, ok := propertyByWire(object, "id")
	require.True(t, ok)
	assert.True(t, variantID.Required)
	assert.Equal(t, []string{"extra"}, object.RequiredProperties, "the variant lists what it declares nowhere")
}

// assertAllOfOneOfCooccurrence pins both halves of the co-declared composition
// rule: docs/ir/models.md#composition-beside-a-union distributes a union whose
// branches all name referents, an inline one by the node at its own pointer,
// and the rule docs/compilers/openapi.md#union-beside-structure keeps one beside
// a body that is no model verbatim. That half is covered over a scalar body,
// which owns no node: the alias hoisted for the union carries what the position
// wrote beside it too. The outside reference to a branch pointer pins
// the third thing: a composed variant is Morphic's own node, so it cannot be
// taken by, or take from, a $ref.
func assertAllOfOneOfCooccurrence(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	combo, ok := doc.Types[componentID("Combo")].(*ir.Union)
	require.True(t, ok, "the union is the value, not a preserved sibling")
	require.Len(t, combo.Variants, 2)
	for i, branch := range []string{"A", "B"} {
		model, ok := doc.Types[combo.Variants[i].Type.Target].(*ir.Model)
		require.True(t, ok, "variant %d composes as a model", i)
		require.NotNil(t, model.Base, "the allOf composition rides on every variant")
		assert.Equal(t, componentID("Base"), model.Base.Target)
		require.Len(t, model.Mixins, 1)
		assert.Equal(t, componentID(branch), model.Mixins[0].Target)
		require.NotNil(t, model.Constraints, "the enclosing schema's own minProperties rides on every variant too (GitHub #407)")
		require.NotNil(t, model.Constraints.MinProperties)
		assert.Equal(t, int64(2), *model.Constraints.MinProperties)
	}

	mixed, ok := doc.Types[componentID("MixedKinds")].(*ir.Union)
	require.True(t, ok, "an inline branch distributes the body as a $ref branch does")
	require.Len(t, mixed.Variants, 2, "no instance of the body is a string")
	bases := []ir.TypeID{componentID("A"), "type/anonymous/components/schemas/MixedKinds/oneOf/1"}
	for i, base := range bases {
		model, ok := doc.Types[mixed.Variants[i].Type.Target].(*ir.Model)
		require.True(t, ok, "variant %d composes as a model", i)
		require.Len(t, model.Properties, 1, "the body rides on every variant")
		require.NotNil(t, model.Base)
		assert.Equal(t, base, model.Base.Target, "an object branch is the variant's base")
	}
	require.Contains(t, mixed.Unmodeled, "openapi:oneOf/2", "the union keeps the string branch")
	assert.JSONEq(t, `{"type":"string"}`, string(mixed.Unmodeled["openapi:oneOf/2"].Value))

	bounded, ok := doc.Types[componentID("BoundedKinds")].(*ir.Scalar)
	require.True(t, ok, "a body that is not a model reduces to a shared primitive and hoists an alias")
	entry, ok := bounded.Unmodeled["openapi:oneOf"]
	require.True(t, ok, "which is the node the kept union sits on")
	assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
	require.NotNil(t, bounded.Constraints, "and the bounds written beside the union sit on it too")
	require.NotNil(t, bounded.Constraints.MinLength)
	assert.Equal(t, int64(3), *bounded.Constraints.MinLength)

	outsider, ok := doc.Types[componentID("Outsider")].(*ir.Model)
	require.True(t, ok)
	require.Len(t, outsider.Properties, 1)
	// The branch pointer owns the node a $ref to it needs: over the object A, the
	// Model composing it.
	assert.Equal(t, componentID("A"), useOf(t, doc.Types[outsider.Properties[0].Type.Target], "the branch"),
		"the reference gets the branch schema, never the variant composed for that branch")

	assertInlineBranchHint(t, doc)
}

// assertInlineBranchHint pins the hint an inline composition branch takes when
// an outside reference names its pointer too. The union reaches that node
// through its composition, and the reference builds it (hoistSubSchema) only
// where nothing else did, under the hint the composition recorded. An inline
// branch has only its position to be named by, and the reference path once used
// the bare ordinal "0" (GitHub #181). The value is asserted because the golden
// records whichever hint won without saying the two agree, and the corpus
// carries the shape so the two-order oracle covers it.
func assertInlineBranchHint(t *testing.T, doc *ir.Document) {
	t.Helper()
	const branchID = ir.TypeID("type/anonymous/components/schemas/InlineHost/oneOf/0")

	host, ok := doc.Types[componentID("InlineHost")].(*ir.Union)
	require.True(t, ok, "the inline union is the value")
	require.Len(t, host.Variants, 2)
	assert.Equal(t, branchID, host.Variants[0].Type.Target,
		"the union's first variant is the node the branch pointer owns")

	branch, ok := doc.Types[branchID]
	require.True(t, ok, "the branch pointer owns a node")
	assert.Equal(t, "variant_0", branch.Common().Name.Hint,
		"named by position, which is all an inline branch has to be named by")

	outsider, ok := doc.Types[componentID("InlineOutsider")].(*ir.Model)
	require.True(t, ok)
	require.Len(t, outsider.Properties, 1)
	assert.Equal(t, branchID, outsider.Properties[0].Type.Target,
		"the outside reference resolves to that same node rather than hoisting a second")
}

// assertAllOfDisjointConjuncts pins
// docs/compilers/openapi.md#allof-disjoint-conjuncts: an allOf whose conjuncts
// share no value draws one warning at the schema however the contradiction is
// spelled, a `type` beside the allOf against a $ref, two $refs, or an inline
// entry against a $ref. The inline entry keeps its kept keywords as an info, so
// one contradiction is one warning; a pair that shares null alone is the null
// type, drawing no such warning; and no lowering changes, since the report is
// all the case adds.
func assertAllOfDisjointConjuncts(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	for _, name := range []string{"OwnType", "TwoRefs", "Inline"} {
		assert.Equal(t, []ir.Severity{ir.SeverityWarning},
			diagsAt(diags, diag.UnsatisfiableSchema, "/components/schemas/"+name),
			"%s: conjuncts sharing no value are reported once, at the schema", name)
	}
	assert.Empty(t, diagsAt(diags, diag.DegradedConstruct, "/components/schemas/Inline/allOf/1"),
		"the bottom keeps the inline entry whole, and the schema's warning is its one report")
	assert.Empty(t, diagsAt(diags, diag.UnsatisfiableSchema, "/components/schemas/SharedNull"),
		"a null both conjuncts admit is a value they share")
	sharedNull, ok := doc.Types[componentID("SharedNull")].(*ir.Enum)
	require.True(t, ok, "null alone together is the null type")
	assert.Empty(t, sharedNull.Members)

	ownType, ok := doc.Types[componentID("OwnType")].(*ir.Model)
	require.True(t, ok, "the conjuncts share no value, so the allOf composes")
	assert.Nil(t, ownType.Base, "a model composes no list")
	assert.Contains(t, ownType.Unmodeled, "openapi:$ref", "the $ref to the list is kept")

	// A $ref to an object beside one to a string share no kind: the closed
	// bottom composes neither and keeps both.
	twoRefs, ok := doc.Types[componentID("TwoRefs")].(*ir.Model)
	require.True(t, ok)
	assert.Nil(t, twoRefs.Base, "the bottom composes nothing")
	assert.Empty(t, twoRefs.Mixins)
	assert.ElementsMatch(t, []string{"openapi:$ref/0", "openapi:$ref/1"}, slices.Collect(maps.Keys(twoRefs.Unmodeled)))

	inline, ok := doc.Types[componentID("Inline")].(*ir.Model)
	require.True(t, ok)
	assert.Nil(t, inline.Base, "the bottom composes nothing")
	assert.ElementsMatch(t, []string{"openapi:$ref", "openapi:allOf/1"}, slices.Collect(maps.Keys(inline.Unmodeled)),
		"the $ref and the inline entry, each under its own key")
}

// assertAllOfPositionConstraints pins GitHub #407: a value constraint written
// beside an allOf composing position reaches the same ir.Model.Constraints
// field a plain object's does, rather than falling to Unmodeled under a
// diagnostic that claims the node has no home for it — the node demonstrably
// does, since ViaModel's sibling proves the field exists and is read.
func assertAllOfPositionConstraints(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	viaModel, ok := doc.Types[componentID("ViaModel")].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, viaModel.Constraints)
	require.NotNil(t, viaModel.Constraints.MinProperties)
	assert.Equal(t, int64(2), *viaModel.Constraints.MinProperties)

	viaAllOf, ok := doc.Types[componentID("ViaAllOf")].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, viaAllOf.Base, "the sole allOf $ref still becomes Base")
	assert.Equal(t, componentID("Base"), viaAllOf.Base.Target)
	require.NotNil(t, viaAllOf.Constraints, "the composing position's own minProperties reaches the model it built, exactly as a plain object's does")
	require.NotNil(t, viaAllOf.Constraints.MinProperties)
	assert.Equal(t, int64(2), *viaAllOf.Constraints.MinProperties)
	assert.NotContains(t, viaAllOf.Unmodeled, "openapi:minProperties",
		"minProperties has a home now, so it is not also kept verbatim")
	assert.Empty(t, diagsAt(diags, diag.DegradedConstruct, "/components/schemas/ViaAllOf"),
		"and no diagnostic claims the node has no home for it")
}

// assertAllOfRefinement pins docs/compilers/openapi.md#allof-refinement: an allOf
// no conjunct can make an object lowers as a use of the conjunct deciding it, at
// every kind of position, and one that can stays a composition.
func assertAllOfRefinement(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	needle, ok := doc.Types[componentID("Needle")].(*ir.Scalar)
	require.True(t, ok, "a union conjunct leaves the intersection, not a model")
	assert.Equal(t, &ir.TypeRef{Target: "type/primitive/string"}, needle.Base)
	require.NotNil(t, needle.Constraints)
	assert.Equal(t, new(int64(1000)), needle.Constraints.MaxLength)
	// Its number and boolean branches share no value with the string, so the
	// anyOf is kept whole, warned of at the keyword.
	assert.Equal(t, ir.ReasonDegradedLowering, unmodeledEntry(t, needle.Unmodeled, "openapi:anyOf").Reason)
	beside, ok := doc.Types[componentID("NeedleBeside")].(*ir.Scalar)
	require.True(t, ok, "a union beside the allOf is a conjunct too; got %T", doc.Types[componentID("NeedleBeside")])
	assert.Equal(t, needle.Base, beside.Base)
	assert.Equal(t, needle.Constraints, beside.Constraints)
	assert.Equal(t, ir.ReasonDegradedLowering, unmodeledEntry(t, beside.Unmodeled, "openapi:anyOf").Reason)

	zone, ok := doc.Types[componentID("Zone")].(*ir.Model)
	require.True(t, ok)
	properties := openapitest.PropertiesByWire(zone.Properties)

	owner := properties["owner"]
	decorator, ok := doc.Types[owner.Type.Target].(*ir.Model)
	require.True(t, ok, "an object target keeps its composition")
	assert.Equal(t, "The owner", decorator.Docs.Description)
	assert.Empty(t, decorator.Unmodeled, "nothing is left of the entry")
	assert.True(t, owner.Type.Nullable)
	assert.NotEmpty(t, owner.Type.Inferred, "the policy reads the null")
	assert.Equal(t, []ir.Lifecycle{ir.LifecycleRead, ir.LifecycleDelete, ir.LifecycleQuery}, owner.Visibility.Only)

	zoneID := properties["zone_id"]
	assert.Equal(t, componentID("Identifier"), zoneID.Type.Target, "the position is a use of the string")
	assert.Equal(t, "The zone", zoneID.Docs.Description)
	assert.Equal(t, "An identifier", zoneID.Docs.Summary, "the target speaks where the use does not")
	require.NotNil(t, zoneID.Constraints)
	assert.Equal(t, new(int64(32)), zoneID.Constraints.MaxLength)
	assert.NotEmpty(t, zoneID.Visibility.Only, "what binds a use comes down from the target")

	assert.Equal(t, componentID("Port"), properties["port"].Type.Target)
	assert.Empty(t, properties["port"].Unmodeled, "a restated type keeps nothing")
	assert.Equal(t, componentID("Identifier"), properties["typed"].Type.Target)
	assert.Len(t, properties["typed"].Examples, 1)

	mode := properties["mode"]
	narrowed, ok := doc.Types[mode.Type.Target].(*ir.Enum)
	require.True(t, ok, "the enum is the value set")
	assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/Zone/properties/mode"), narrowed.ID, "at the property")
	assert.Len(t, narrowed.Members, 1)
	assert.Equal(t, "What to do", narrowed.Docs.Description, "and the $ref it narrows still speaks")
	assert.Empty(t, mode.Unmodeled, "the node the property owns keeps the $ref")
	unmodeledEntry(t, narrowed.Unmodeled, "openapi:$ref")

	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveInt32), properties["width"].Type.Target,
		"a format narrowing the primitive the $ref is rooted at chooses its conjunct")
	unmodeledEntry(t, properties["width"].Unmodeled, "openapi:$ref")

	scan := properties["scan"]
	assert.Equal(t, "A scan", scan.Docs.Description)
	assert.NotEmpty(t, scan.Visibility.Only, "a use reads through a refinement to what it refines")

	assertRefinedOperation(t, doc)
	assertRefinedNodes(t, doc)
	assert.Equal(t, 3, openapitest.CountDiagsAt(diags, diag.UnsatisfiableSchema, ir.SeverityWarning),
		"Disjoint is contradicted, its conjuncts reported once, and each Needle's anyOf has dead branches")
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/Disjoint", "/components/schemas/Needle/allOf/0/anyOf",
		"/components/schemas/NeedleBeside/anyOf", "/components/schemas/Port80/allOf/1/const",
		"/components/schemas/Zone/properties/owner/allOf/1/nullable"}, warningPointers(diags),
		"and each anyOf of a Needle at its branches sharing no value with the string, a const, which 3.1 "+
			"added, and a nullable on an entry writing no type, which 3.0 gives no effect")
}

// assertRefinedOperation covers the positions an operation holds.
func assertRefinedOperation(t *testing.T, doc *ir.Document) {
	t.Helper()
	operation := openapitest.FindOperation(t, doc, "uploadToZone")
	param, ok := openapitest.ParamBySource(operation, "zone_id")
	require.True(t, ok)
	assert.Equal(t, componentID("Identifier"), param.Type.Target)
	assert.Equal(t, "The zone", param.Docs.Description)
	require.NotNil(t, param.Constraints)
	assert.Equal(t, new(int64(32)), param.Constraints.MaxLength)

	require.NotNil(t, operation.Request)
	require.Len(t, operation.Request.Contents, 1)
	assert.NotNil(t, operation.Request.Contents[0].File, "a refinement of a binary string is a file body")

	require.Len(t, operation.Responses, 1)
	require.Len(t, operation.Responses[0].Headers, 1)
	assert.Equal(t, componentID("Port"), operation.Responses[0].Headers[0].Type.Target)
	require.NotNil(t, operation.Responses[0].Payload)
	alias, ok := doc.Types[operation.Responses[0].Payload.Contents[0].Type.Target].(*ir.Scalar)
	require.True(t, ok, "a content has no carrier, so its annotation hoists an alias")
	require.NotNil(t, alias.Base)
	assert.Equal(t, componentID("Identifier"), alias.Base.Target)
	assert.Equal(t, "The new zone", alias.Docs.Description)
}

// assertRefinedNodes covers the components and the positions no carrier holds.
func assertRefinedNodes(t *testing.T, doc *ir.Document) {
	t.Helper()
	scores, ok := doc.Types[componentID("Scores")].(*ir.List)
	require.True(t, ok)
	element, ok := doc.Types[scores.ElementType.Target].(*ir.Scalar)
	require.True(t, ok, "an element's annotation hoists an alias")
	assert.Equal(t, "A score", element.Docs.Description)

	variants, ok := doc.Types[componentID("Variants")].(*ir.Union)
	require.True(t, ok)
	require.Len(t, variants.Variants, 2)
	assert.Equal(t, componentID("Identifier"), variants.Variants[0].Type.Target)
	assert.Equal(t, "identifier", variants.Variants[0].Name.Hint)
	assert.Equal(t, "port", variants.Variants[1].Name.Hint)

	for _, name := range []string{"Prim", "PrimSwapped"} {
		primitive, ok := doc.Types[componentID(name)].(*ir.Scalar)
		require.True(t, ok, "%s is a scalar, not an empty model", name)
		require.NotNil(t, primitive.Base)
		assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveInt32), primitive.Base.Target, name)
	}
	bounded, ok := doc.Types[componentID("Bounded")].(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, bounded.Constraints)
	assert.Equal(t, new(int64(3)), bounded.Constraints.MaxLength)

	disjoint, ok := doc.Types[componentID("Disjoint")].(*ir.Model)
	require.True(t, ok, "no value satisfies it, so nothing refines")
	unmodeledEntry(t, disjoint.Unmodeled, "openapi:allOf/0")
	unmodeledEntry(t, disjoint.Unmodeled, "openapi:allOf/1")
}

// warningPointers returns where each warning is reported, in order.
func warningPointers(diags []ir.Diagnostic) []jsontext.Pointer {
	var out []jsontext.Pointer
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityWarning {
			out = append(out, diagnostic.Provenance.Pointer)
		}
	}
	slices.Sort(out)
	return out
}

func assertOneOfDiscriminated(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	pet, ok := doc.Types[componentID("Pet")].(*ir.Union)
	require.True(t, ok, "oneOf survives as a Union node, never collapsed")
	assert.True(t, pet.Exclusive)
	assert.True(t, pet.WireTagged, "the discriminator's tag names the variant")
	require.Len(t, pet.Variants, 2)
	require.NotNil(t, pet.Discriminator)
	assert.Equal(t, "petType", pet.Discriminator.PropertyName)
	assert.Equal(t, componentID("Cat"), pet.Discriminator.Mapping["cat"])
	assert.Equal(t, componentID("Dog"), pet.Discriminator.Mapping["dog"])

	stored, ok := doc.Types[componentID("StoredPet")].(*ir.Model)
	require.True(t, ok, "a schema composing the union is a model")
	require.NotNil(t, stored.Base)
	assert.Equal(t, componentID("Pet"), stored.Base.Target)
	assert.Empty(t, stored.DiscriminatorValue, "the union routes only what it lists, which is not it")
}

// assertAnyOfDiscriminated pins that the tag mode and Exclusive are independent
// (docs/ir/unions.md): a discriminator on an anyOf tags the union without
// making it exclusive, since a payload may still satisfy both branches.
func assertAnyOfDiscriminated(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	union, ok := doc.Types[componentID("Resource")].(*ir.Union)
	require.True(t, ok, "anyOf survives as a Union node, never collapsed")
	assert.False(t, union.Exclusive, "anyOf admits a payload both branches satisfy")
	assert.True(t, union.WireTagged, "the discriminator's tag names the variant")
	require.Len(t, union.Variants, 2)
	require.NotNil(t, union.Discriminator)
	assert.Equal(t, "kind", union.Discriminator.PropertyName)
	assert.Equal(t, componentID("Named"), union.Discriminator.Mapping["named"])
	assert.Equal(t, componentID("Labelled"), union.Discriminator.Mapping["labelled"])
}

// assertDiscriminatorInheritance covers the model-hierarchy form of a
// discriminator, which the union form (oneof-discriminated) does not reach: the
// tag is declared on the base, each subtype composes the base by $ref, and the
// wire value each subtype answers to is recorded on the subtype.
//
// Both spellings of that value are pinned, because they come from different
// places: a subtype the base's mapping names takes the mapping key, and one the
// mapping omits takes OpenAPI's implicit schema name.
func assertDiscriminatorInheritance(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	pet, ok := doc.Types[componentID("Pet")].(*ir.Model)
	require.True(t, ok, "the base is a Model, not a Union")
	require.NotNil(t, pet.Discriminator)
	tag, ok := propertyByWire(pet, "petType")
	require.True(t, ok, "the base declares the tag property itself")
	assert.Equal(t, tag.ID, pet.Discriminator.Property,
		"a declared tag property binds by identity, not by wire name")
	assert.Empty(t, pet.Discriminator.PropertyName,
		"the name spelling is for a tag no property declares")
	assert.Equal(t, componentID("Cat"), pet.Discriminator.Mapping["cat"])

	for name, value := range map[string]string{"Cat": "cat", "Dog": "Dog"} {
		sub, ok := doc.Types[componentID(name)].(*ir.Model)
		require.True(t, ok, "%s composes as a Model", name)
		require.NotNil(t, sub.Base, "the discriminated base becomes Base, not a Mixin")
		assert.Equal(t, componentID("Pet"), sub.Base.Target)
		assert.Equal(t, value, sub.DiscriminatorValue)
		assert.Nil(t, sub.Discriminator, "a subtype does not restate its base's discriminator")
	}
}

// assertTypeArrayDiscriminator covers a hierarchy whose base is a type array
// (GitHub #853). The base lowers to a union whose object variant nothing can
// name, so no subtype composes it: the discriminator is kept verbatim on the
// union, each subtype composes the union, and each keeps the tag it carries.
func assertTypeArrayDiscriminator(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	pet, ok := doc.Types[componentID("Pet")].(*ir.Union)
	require.True(t, ok, "a type array lowers to a union")
	entry, ok := pet.Unmodeled["openapi:discriminator"]
	require.True(t, ok, "the union keeps the discriminator verbatim")
	assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
	assert.JSONEq(t, `{"propertyName":"kind","mapping":{"cat":"#/components/schemas/Cat"}}`, string(entry.Value))
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/Pet"))
	variant, ok := doc.Types["type/anonymous/components/schemas/Pet/type/0"].(*ir.Model)
	require.True(t, ok, "the object variant is a model")
	assert.Nil(t, variant.Discriminator, "the object variant holds none")

	for name, value := range map[string]string{"Cat": "cat", "Dog": "Dog"} {
		sub, ok := doc.Types[componentID(name)].(*ir.Model)
		require.True(t, ok, "%s composes as a Model", name)
		require.NotNil(t, sub.Base, name)
		assert.Equal(t, variant.ID, sub.Base.Target, "%s composes the union's object variant", name)
		assert.Empty(t, sub.Unmodeled, "%s keeps nothing", name)
		assert.Contains(t, ir.ExposedProperties(doc, sub.ID), variant.Properties[0].ID, "%s inherits the variant's member", name)
		assert.Equal(t, value, sub.DiscriminatorValue)
	}
}

// assertDiscriminatorInlineSubtype covers the subtypes OpenAPI's implicit
// mapping cannot name (GitHub #517). The implicit tag is the name of the
// component schema that declares a subtype, so one declared inline — as a
// property or a union branch — takes no tag, while it still composes the
// discriminated base. Kennel's Dog shares its key with the component Dog on
// purpose: a tag read off the pointer gives both the same value.
func assertDiscriminatorInlineSubtype(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	pet, ok := doc.Types[componentID("Pet")].(*ir.Model)
	require.True(t, ok, "the base is a Model")
	require.NotNil(t, pet.Discriminator)
	assert.Equal(t, map[string]ir.TypeID{"Pet": componentID("Pet"), "Dog": componentID("Dog")}, pet.Discriminator.Mapping,
		"every tag in this document is implicit, and a name routes only a component")

	for _, tc := range []struct {
		id    ir.TypeID
		value string
	}{
		{componentID("Dog"), "Dog"},
		{"type/anonymous/components/schemas/Kennel/properties/Dog", ""},
		{"type/anonymous/components/schemas/Kennel/properties/pet", ""},
		{"type/anonymous/components/schemas/Either/oneOf/0", ""},
	} {
		sub, ok := doc.Types[tc.id].(*ir.Model)
		require.True(t, ok, "%s composes as a Model", tc.id)
		require.NotNil(t, sub.Base, "%s composes the discriminated base", tc.id)
		assert.Equal(t, componentID("Pet"), sub.Base.Target)
		assert.Equal(t, tc.value, sub.DiscriminatorValue,
			"%s: only a component schema has a name to answer to", tc.id)
	}
}

// assertDiscriminatorTransitive covers a hierarchy deeper than the two levels
// discriminator-inheritance reaches: the subtype's own allOf entry names an
// intermediate schema that declares no discriminator, so the tag value can only
// come from an ancestor further up (GitHub #305). What each subtype composes is
// pinned beside its tag, since depth is the point. The undiscriminated chain
// beside them is the boundary: depth alone must not manufacture a value. Puppy
// is named by the mapping, routing a wire value straight onto a grandchild;
// Whelp is named by nothing and answers to its own schema name three hops down.
func assertDiscriminatorTransitive(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	pet, ok := doc.Types[componentID("Pet")].(*ir.Model)
	require.True(t, ok, "the root of the hierarchy is a Model")
	require.NotNil(t, pet.Discriminator)
	assert.Equal(t, componentID("Dog"), pet.Discriminator.Mapping["dog"])
	assert.Equal(t, componentID("Puppy"), pet.Discriminator.Mapping["puppy"],
		"the base maps a wire value straight onto its grandchild")

	// base is the schema each subtype's own allOf entry names, which is the only
	// thing a one-hop reading of the chain could see.
	for _, tc := range []struct{ name, base, value string }{
		{"Dog", "Pet", "dog"},
		{"Puppy", "Dog", "puppy"},
		{"Whelp", "Puppy", "Whelp"},
	} {
		sub, ok := doc.Types[componentID(tc.name)].(*ir.Model)
		require.True(t, ok, "%s composes as a Model", tc.name)
		require.NotNil(t, sub.Base, "%s composes a base", tc.name)
		assert.Equal(t, componentID(tc.base), sub.Base.Target,
			"%s composes %s, not the schema anchoring the hierarchy", tc.name, tc.base)
		assert.Equal(t, tc.value, sub.DiscriminatorValue,
			"%s answers to the tag its ancestor spells for it", tc.name)
		assert.Nil(t, sub.Discriminator, "a subtype does not restate the hierarchy's discriminator")
	}

	for _, name := range []string{"Shrub", "Sapling"} {
		sub, ok := doc.Types[componentID(name)].(*ir.Model)
		require.True(t, ok, "%s composes as a Model", name)
		require.NotNil(t, sub.Base, "%s composes a base", name)
		assert.Empty(t, sub.DiscriminatorValue,
			"%s has no discriminated ancestor, so walking the chain finds no tag", name)
	}
}

// assertDiscriminatorAliasMapping covers a mapping that spells two keys for one
// subtype (GitHub #410). DiscriminatorValue holds one value and a mapping is
// unordered, so the subtype takes the smallest key in byte order whichever was
// written first, while the base's mapping keeps both, the choice reported at
// the subtype as information. A key naming a component that is only a $ref
// routes to what it names, on the base and on a union, a value naming a schema
// by its $id resolving too (docs/compilers/openapi.md#discriminator); such a
// component composes what it names, so the base routes it by its name.
func assertDiscriminatorAliasMapping(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	pet, ok := doc.Types[componentID("Pet")].(*ir.Model)
	require.True(t, ok, "the base is a Model")
	require.NotNil(t, pet.Discriminator)
	dogID, catID := componentID("Dog"), componentID("Cat")
	assert.Equal(t, map[string]ir.TypeID{"alpha": dogID, "zulu": dogID, "cat": catID, "kitten": catID,
		"Pet": componentID("Pet"), "CatAlias": componentID("CatAlias"), "CatNote": componentID("CatNote")},
		pet.Discriminator.Mapping, "the base keeps every key, a component that is a $ref read through, and routes itself "+
			"and each component composing it by its name")
	assert.Equal(t, map[string]ir.TypeID{"Dog": dogID, "Cat": catID}, pet.Discriminator.DecodeOnlyRoutes,
		"the names of the subtypes the keys route are decode-only")

	for name, tag := range map[string]string{"Dog": "alpha", "Cat": "cat"} {
		sub, ok := doc.Types[componentID(name)].(*ir.Model)
		require.True(t, ok, "%s composes as a Model", name)
		assert.Equal(t, tag, sub.DiscriminatorValue, "%s: the smallest key in byte order, not the first written", name)
		assert.True(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/"+name),
			"the choice is reported at the subtype: %+v", diags)
	}

	pets, ok := doc.Types[componentID("Pets")].(*ir.Union)
	require.True(t, ok, "Pets is a union")
	require.NotNil(t, pets.Discriminator)
	assert.Equal(t, map[string]ir.TypeID{"cat": catID, "kitten": catID, "bird": componentID("Bird")},
		pets.Discriminator.Mapping, "each value routes to a variant, and no route by name is written beside them")
}

// assertDiscriminatorDefaultMapping pins Discriminator.Default, whose only source
// is the 3.2 discriminator.defaultMapping — and with it that a 3.2-only schema
// keyword compiles without an error diagnostic (GitHub #146). When that issue was
// filed, the library checked every schema object against the 3.1 meta-schema
// whatever the document said, so the spec below failed to compile and the field
// had no witness.
func assertDiscriminatorDefaultMapping(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	assert.Empty(t, diagsAt(diags, "openapi/validation/validation-invalid-schema",
		"/components/schemas/Pet/discriminator/defaultMapping"),
		"a 3.2 keyword in a 3.2 document is not an invalid schema")

	pet, ok := doc.Types[componentID("Pet")].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, pet.Discriminator)
	assert.Equal(t, componentID("Dog"), pet.Discriminator.Default,
		"defaultMapping names the variant an unrecognized tag falls back to")
	assert.Equal(t, componentID("Cat"), pet.Discriminator.Mapping["cat"],
		"and it is read separately from the mapping")
}

// assertDiscriminatorDecodeOnly covers Discriminator.DecodeOnlyRoutes: each
// route the source gives that Mapping leaves out, a name an entry routes under
// another key, or one a subtype's pinned tag refuses, on a union and on a
// hierarchy alike, so no tag has two routes.
func assertDiscriminatorDecodeOnly(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	require.Len(t, diags, 1, "%+v", diags)
	assert.Equal(t, diag.InferredDiscriminator, diags[0].Code, "the one report reads Hound's tag off its pin")
	pets, ok := doc.Types[componentID("Pets")].(*ir.Union)
	require.True(t, ok, "Pets is a union")
	require.NotNil(t, pets.Discriminator)
	assert.Equal(t, map[string]ir.TypeID{"dog": componentID("Dog"), "Cat": componentID("Cat")}, pets.Discriminator.Mapping)
	assert.Equal(t, map[string]ir.TypeID{"Dog": componentID("Dog")}, pets.Discriminator.DecodeOnlyRoutes,
		"the name an entry routes under another key is decode-only")

	pet, ok := doc.Types[componentID("Pet")].(*ir.Model)
	require.True(t, ok, "Pet is a model")
	require.NotNil(t, pet.Discriminator)
	assert.Equal(t, map[string]ir.TypeID{"Pet": componentID("Pet"), "lab": componentID("Labrador"), "hound": componentID("Hound")},
		pet.Discriminator.Mapping, "the base's whole route table")
	assert.Equal(t, map[string]ir.TypeID{"Labrador": componentID("Labrador"), "Hound": componentID("Hound")},
		pet.Discriminator.DecodeOnlyRoutes, "an entry's subtype and a subtype pinning another tag are routed by their names for a decoder")
}

// assertDiscriminatedUnionBesideModel pins where a discriminator goes when its
// union is kept verbatim beside a model. Pet's branches are no subtypes of it,
// so Pet is their union. Mixed keeps its discriminator, the entry routing to
// Cat, no subtype of it, kept alone verbatim. Vehicle, a type array, lowers to
// the union its one object branch leaves, which the discriminator routes. Shape's and Animal's
// routes are true allOf subtypes, Bird composing its union as a mixin rather
// than distributing it, so each model keeps it, and the document validates
// clean.
func assertDiscriminatedUnionBesideModel(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	found, err := passes.Validate(t.Context(), doc)
	require.NoError(t, err)
	assert.Empty(t, found)

	pet, ok := doc.Types[componentID("Pet")].(*ir.Union)
	require.True(t, ok, "Pet's branches compose no body, so Pet is their union; got %T", doc.Types[componentID("Pet")])
	require.NotNil(t, pet.Discriminator, "which the discriminator routes")
	assert.Equal(t, map[string]ir.TypeID{"cat": componentID("Cat"), "Dog": componentID("Dog")}, pet.Discriminator.Mapping,
		"the mapping holds the route it implies to the variant it leaves out")
	assert.Empty(t, pet.Unmodeled, "the type beside it is said by every branch")
	assert.False(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/Pet"))

	mixed, ok := doc.Types[componentID("Mixed")].(*ir.Model)
	require.True(t, ok, "Kitten composes Mixed, so Mixed stays a model")
	require.NotNil(t, mixed.Discriminator, "Mixed keeps the routes to itself and its subtype")
	assert.Equal(t, map[string]ir.TypeID{"Kitten": componentID("Kitten"), "Mixed": componentID("Mixed")}, mixed.Discriminator.Mapping)
	assert.NotContains(t, mixed.Unmodeled, "openapi:discriminator", "the discriminator is not kept whole")
	assert.Contains(t, mixed.Unmodeled, "openapi:oneOf", "beside the union it routes through")
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnmodeledConstruct, "/components/schemas/Mixed/discriminator/mapping/cat"),
		"the entry routing to Cat, no subtype, is kept alone and reported")
	assert.False(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/Mixed/discriminator"))

	bird, ok := doc.Types[componentID("Bird")].(*ir.Model)
	require.True(t, ok, "Bird writes allOf to Animal, whose route keeps it a subtype")
	require.NotNil(t, bird.Base)
	assert.Equal(t, componentID("Animal"), bird.Base.Target)
	assert.Empty(t, bird.Unmodeled, "it keeps nothing of its union")
	assert.Equal(t, []ir.TypeRef{{Target: "type/composed/components/schemas/Bird/oneOf"}}, bird.Mixins,
		"it composes the union as a mixin")
	animal, ok := doc.Types[componentID("Animal")].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, animal.Discriminator, "its route is a subtype, so it stays")
	assert.Equal(t, componentID("Bird"), animal.Discriminator.Mapping["bird"])

	vehicle, ok := doc.Types[componentID("Vehicle")].(*ir.Union)
	require.True(t, ok, "Vehicle lowers to the union of its oneOf")
	require.Len(t, vehicle.Variants, 1, "no string is a Car, so the oneOf leaves only an object")
	composedCar := ir.TypeID("type/composed/components/schemas/Vehicle/oneOf/0")
	assert.Equal(t, composedCar, vehicle.Variants[0].Type.Target)
	require.NotNil(t, vehicle.Discriminator, "the discriminator stays with the union it was written for")
	assert.Equal(t, composedCar, vehicle.Discriminator.Mapping["car"])
	assert.Empty(t, vehicle.Unmodeled, "it keeps nothing verbatim")

	shape, ok := doc.Types[componentID("Shape")].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, shape.Discriminator, "every target is a subtype, so it stays")
	assert.Equal(t, componentID("Circle"), shape.Discriminator.Mapping["circle"])
	assert.NotContains(t, shape.Unmodeled, "openapi:discriminator")
}

// assertDiscriminatedUnionDistributed pins a discriminated union beside a body
// its branches do not compose: the body distributes across the variants as it
// does with no discriminator, and the discriminator routes the variants, each
// mapping target to the variant composed over the branch naming it, and with
// no mapping each branch's component name, written out. An extension the
// discriminator writes stays on the union.
func assertDiscriminatedUnionDistributed(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	found, err := passes.Validate(t.Context(), doc)
	require.NoError(t, err)
	assert.Empty(t, found)

	for name, keys := range map[string][2]string{"Payment": {"card", "bank"}, "Refund": {"Card", "Bank"}} {
		union, ok := doc.Types[componentID(name)].(*ir.Union)
		require.True(t, ok, "%s distributes; got %T", name, doc.Types[componentID(name)])
		require.Len(t, union.Variants, 2)
		require.NotNil(t, union.Discriminator, name)
		assert.True(t, union.WireTagged, name)
		assert.Equal(t, map[string]ir.TypeID{keys[0]: union.Variants[0].Type.Target, keys[1]: union.Variants[1].Type.Target},
			union.Discriminator.Mapping, "%s routes each tag to the variant composed over its branch", name)
		assert.False(t, union.Discriminator.IsInferred, name)
		for i, branch := range []string{"Card", "Bank"} {
			model, ok := doc.Types[union.Variants[i].Type.Target].(*ir.Model)
			require.True(t, ok)
			require.NotNil(t, model.Base)
			assert.Equal(t, componentID(branch), model.Base.Target, "%s variant %d conjoins %s", name, i, branch)
		}
		assert.True(t, openapitest.HasDiagCodeAt(diags, diag.CompositionLowering, "/components/schemas/"+name))
		assert.False(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/"+name))
	}
	payment := unionNamed(t, doc, "Payment")
	require.Len(t, payment.Unmodeled, 1, "the union keeps the discriminator's extension and nothing else")
	entry, ok := payment.Unmodeled["openapi:discriminator/x-note"]
	require.True(t, ok, "got %v", payment.Unmodeled)
	assert.Equal(t, ir.ReasonVendorExtension, entry.Reason)
	assert.Empty(t, unionNamed(t, doc, "Refund").Unmodeled, "Refund keeps nothing verbatim")
}

// assertDiscriminatorInferred pins the discriminator-inference policy: a
// mapping read off the values each variant pins where the implicit mapping's
// component names are not them, reported and marked inferred, a body beside
// the union redeclaring the tag as a string included; none where the names are
// them; a discriminator for an undeclared union whose variants each require a
// property pinned to a distinct string; and none where a pinned value is no
// string or no variant need carry the property. A union it leaves to the
// document, its inline variants named by nothing, has each noted as unrouted.
func assertDiscriminatorInferred(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	found, err := passes.Validate(t.Context(), doc)
	require.NoError(t, err)
	require.Len(t, found, 2, "%v", found)
	for _, finding := range found {
		assert.Equal(t, "pass/discriminator-unmapped-variant", finding.Code)
		assert.Equal(t, string(componentID("Overlapping")), finding.Provenance.Node)
	}

	format := unionNamed(t, doc, "Format")
	require.NotNil(t, format.Discriminator)
	assert.Equal(t, map[string]ir.TypeID{"json": componentID("JsonFormat"), "text": componentID("TextFormat")},
		format.Discriminator.Mapping)
	assert.False(t, format.Discriminator.IsInferred, "the discriminator is declared")
	assert.Equal(t, openapi.DiscriminatorInferenceHeuristic, format.Provenance.Inferred, "its mapping is not")
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.InferredDiscriminator, ir.SeverityInfo,
		"/components/schemas/Format/discriminator"), `"json" where it routes by "JsonFormat"`)

	named := unionNamed(t, doc, "Named")
	require.NotNil(t, named.Discriminator)
	assert.Nil(t, named.Discriminator.Mapping, "the implicit mapping routes each variant by its pinned value")
	assert.Empty(t, named.Provenance.Inferred)

	untagged := unionNamed(t, doc, "Untagged")
	assert.True(t, untagged.WireTagged)
	assert.Equal(t, &ir.Discriminator{PropertyName: "type", IsInferred: true, Mapping: map[string]ir.TypeID{
		"json": componentID("JsonFormat"), "text": componentID("TextFormat"),
	}}, untagged.Discriminator)
	assert.Equal(t, openapi.DiscriminatorInferenceHeuristic, untagged.Provenance.Inferred)

	styled := unionNamed(t, doc, "Styled")
	require.Len(t, styled.Variants, 2)
	require.NotNil(t, styled.Discriminator)
	assert.Equal(t, map[string]ir.TypeID{"json": styled.Variants[0].Type.Target, "text": styled.Variants[1].Type.Target},
		styled.Discriminator.Mapping, "each branch's pin routes its composed variant, the body's string redeclaring it")
	assert.Equal(t, openapi.DiscriminatorInferenceHeuristic, styled.Provenance.Inferred)

	for _, name := range []string{"Coded", "Optional"} {
		union := unionNamed(t, doc, name)
		assert.Nil(t, union.Discriminator, name)
		assert.False(t, union.WireTagged, name)
		assert.Empty(t, union.Provenance.Inferred, name)
	}
	for name, tag := range map[string]string{"Circle": "circle", "Square": "square", "Polygon": ""} {
		model, ok := doc.Types[componentID(name)].(*ir.Model)
		require.True(t, ok, "%s is a subtype of Shape", name)
		assert.Equal(t, tag, model.DiscriminatorValue, "%s carries the tag it pins, not its name", name)
		assert.Equal(t, openapi.DiscriminatorInferenceHeuristic, model.Provenance.Inferred, name)
	}
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.InferredDiscriminator, ir.SeverityInfo,
		"/components/schemas/Circle"), `it carries "circle" instead`)
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.InferredDiscriminator, ir.SeverityInfo,
		"/components/schemas/Polygon"), `admitting only "hexagon", "triangle"; no tag its instances carry routes to it`)

	assertInferredSets(t, doc, diags)
	assert.Equal(t, 6, openapitest.CountDiagsAt(diags, diag.InferredDiscriminator, ir.SeverityInfo),
		"only the declared discriminators' readings are reported")
}

// assertInferredSets is assertDiscriminatorInferred for the variants pinning
// a tag to several strings: each string mapped to the variant admitting it,
// under a declared discriminator and an inferred one, and nothing read where
// two variants admit one string.
func assertInferredSets(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	t.Helper()
	calc := unionNamed(t, doc, "Calculation")
	require.Len(t, calc.Variants, 2)
	first, second := calc.Variants[0].Type.Target, calc.Variants[1].Type.Target
	assert.Equal(t, map[string]ir.TypeID{"count": first, "COUNT": first, "min": second, "max": second},
		calc.Discriminator.Mapping)
	assert.Equal(t, openapi.DiscriminatorInferenceHeuristic, calc.Provenance.Inferred)
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.InferredDiscriminator, ir.SeverityInfo,
		"/components/schemas/Calculation/discriminator"), `"COUNT", "count" where it names none`)

	overlapping := unionNamed(t, doc, "Overlapping")
	assert.Nil(t, overlapping.Discriminator.Mapping)
	assert.Empty(t, overlapping.Provenance.Inferred)

	operation := unionNamed(t, doc, "Operation")
	require.Len(t, operation.Variants, 2)
	assert.Equal(t, &ir.Discriminator{PropertyName: "status", IsInferred: true, Mapping: map[string]ir.TypeID{
		"pending": operation.Variants[0].Type.Target, "running": operation.Variants[0].Type.Target, "completed": operation.Variants[1].Type.Target,
	}}, operation.Discriminator)
}

// unionNamed returns the union the component name lowers to.
func unionNamed(t *testing.T, doc *ir.Document, name string) *ir.Union {
	t.Helper()
	union, ok := doc.Types[componentID(name)].(*ir.Union)
	require.True(t, ok, "%s lowers to a union; got %T", name, doc.Types[componentID(name)])
	return union
}

// assertNullableUnionDiscriminator pins that a discriminator beside a oneOf or
// anyOf that collapses to nullable X is kept verbatim, with a diagnostic,
// where the collapse leaves no node with a field for it.
func assertNullableUnionDiscriminator(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	maybe, ok := doc.Types[componentID("MaybeCat")].(*ir.Scalar)
	require.True(t, ok, "the component is an alias over the nullable reference")
	assert.Equal(t, ir.TypeRef{Target: componentID("Cat"), Nullable: true}, *maybe.Base)
	assert.Contains(t, maybe.Unmodeled, "openapi:discriminator")
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/MaybeCat"))

	owner, ok := doc.Types[componentID("Owner")].(*ir.Model)
	require.True(t, ok)
	require.Len(t, owner.Properties, 1)
	assert.Equal(t, ir.TypeRef{Target: componentID("Cat"), Nullable: true}, owner.Properties[0].Type)
	assert.Contains(t, owner.Properties[0].Unmodeled, "openapi:discriminator", "the property carries it")
}

func assertAnyOfUntagged(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	union, ok := doc.Types[componentID("StringOrNumber")].(*ir.Union)
	require.True(t, ok)
	assert.False(t, union.Exclusive, "anyOf is a non-exclusive union")
	assert.False(t, union.WireTagged, "with no discriminator, validation infers the variant")
	assert.Nil(t, union.Discriminator)
	assert.Len(t, union.Variants, 2)
}

// assertUnionDecoratedBranch pins a union branch annotated the only way 3.0
// can, by wrapping its $ref (GitHub #1018). The wrapper lowers to a decorator
// over Pet that keeps the description, so no information is lost, and its
// variant is named for Pet while the node keeps the positional hint.
func assertUnionDecoratedBranch(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	union, ok := doc.Types[componentID("U")].(*ir.Union)
	require.True(t, ok)
	require.Len(t, union.Variants, 2)
	assert.Equal(t, "user", union.Variants[0].Name.Hint)
	assert.Equal(t, "pet", union.Variants[1].Name.Hint, "named for the $ref it wraps, as 3.1's sibling spelling is")

	branch, ok := doc.Types[union.Variants[1].Type.Target].(*ir.Model)
	require.True(t, ok, "the wrapped branch is a node of its own")
	base, decorates := ir.UnwrapDecorator(branch)
	require.True(t, decorates, "a description beside the wrapped $ref is an annotation, not a shape")
	assert.Equal(t, componentID("Pet"), base.Target)
	assert.Equal(t, "a pet", branch.Docs.Description, "the annotation is kept")
	assert.Equal(t, "variant_1", branch.Name.Hint, "the node keeps the positional hint")
}

func assertNegationNot(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	model, ok := doc.Types[componentID("NotFoo")].(*ir.Model)
	require.True(t, ok)
	raw, ok := model.Unmodeled["openapi:not"]
	require.True(t, ok, "not-keyword kept verbatim under Unmodeled")
	assert.JSONEq(t, `{"required":["b"]}`, string(raw.Value))
	assert.Equal(t, ir.ReasonValidationOnly, raw.Reason)
	var found bool
	for _, diagnostic := range diags {
		if diagnostic.Code == "openapi/validation-only-keyword" {
			found = true
			assert.Equal(t, ir.SeverityInfo, diagnostic.Severity)
		}
	}
	assert.True(t, found, "expected a validation-only-keyword info diagnostic")
}

// assertUnionRestatedBranches holds a union whose branches repeat the body to
// the one that writes only `required`: one Model with the union kept under
// validation_only, reported as that and not as a degradation. Branches saying
// more than a model body distribute it, and more than one that is no model
// conjoin with it, a format a Union of the encodings, as a bare `items` says
// an array under the kind-inference policy
// (docs/compilers/openapi.md#union-beside-structure).
func assertUnionRestatedBranches(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	for name, keyword := range map[string]string{
		"RenderBare": "openapi:oneOf", "Render": "openapi:oneOf", "RenderDocumented": "openapi:anyOf",
		"RenderExclusive": "openapi:oneOf", "RenderBounded": "openapi:oneOf", "RenderDescribed": "openapi:oneOf",
		"RenderConjoined": "openapi:anyOf", "RenderSelf": "openapi:oneOf",
	} {
		model, ok := doc.Types[componentID(name)].(*ir.Model)
		require.True(t, ok, "%s lowers to its body", name)
		assert.Len(t, model.Properties, 2, "%s", name)
		assert.Equal(t, ir.ReasonValidationOnly, unmodeledEntry(t, model.Unmodeled, keyword).Reason, "%s", name)
	}
	renderJoint, ok := doc.Types[componentID("RenderJoint")].(*ir.Model)
	require.True(t, ok, "RenderJoint lowers to its body")
	assert.Equal(t, ir.ReasonValidationOnly, unmodeledEntry(t, renderJoint.Unmodeled, "openapi:oneOf").Reason)
	composed, ok := doc.Types[componentID("RenderComposed")].(*ir.Model)
	require.True(t, ok, "RenderComposed lowers to its body")
	require.NotNil(t, composed.Base)
	assert.Equal(t, componentID("RenderBase"), composed.Base.Target)
	assert.Equal(t, ir.ReasonValidationOnly, unmodeledEntry(t, composed.Unmodeled, "openapi:oneOf").Reason)
	_, tagged := doc.Types[componentID("RenderTagged")].(*ir.Union)
	assert.True(t, tagged, "RenderTagged distributes its body across its branches")
	assert.True(t, openapitest.HasDiagCodeAt(diags, diag.CompositionLowering, "/components/schemas/RenderTagged"))
	sizes, ok := doc.Types[componentID("RenderSizes")].(*ir.Union)
	require.True(t, ok, "RenderSizes is the union its branches restate")
	for _, variant := range sizes.Variants {
		_, isList := doc.Types[variant.Type.Target].(*ir.List)
		assert.True(t, isList, "each branch is the list its items imply")
	}
	formats, ok := doc.Types[componentID("RenderFormats")].(*ir.Union)
	require.True(t, ok, "RenderFormats' branches conjoin with the string, a Union of the encodings")
	encodings := make([]ir.TypeID, 0, len(formats.Variants))
	for _, variant := range formats.Variants {
		encodings = append(encodings, variant.Type.Target)
	}
	assert.Equal(t, []ir.TypeID{ir.PrimitiveTypeID(ir.PrimitiveDate), ir.PrimitiveTypeID(ir.PrimitiveURL)}, encodings)
	assert.Empty(t, formats.Unmodeled, "nothing of the union is left unread")
	var degraded []string
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.DegradedConstruct {
			degraded = append(degraded, string(diagnostic.Provenance.Pointer))
		}
	}
	assert.Empty(t, degraded, "a self-reference is composed, not kept, and the formats conjoin with the string")
	// The kinds beside a loop of references are read outside every union, so
	// RenderSelf composes itself as it does without its oneOf.
	self, ok := doc.Types[componentID("RenderSelf")].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, self.Base)
	assert.Equal(t, componentID("RenderSelf"), self.Base.Target)
	assert.NotContains(t, self.Unmodeled, "openapi:$ref")
	assert.Equal(t, ir.Inferred("kind-inference"), self.Provenance.Inferred)
}

// assertUnionRestatedType pins a union beside keywords its branches all say,
// which is the union alone, and one beside a `type` a branch does not say,
// which keeps the body (docs/compilers/openapi.md#union-beside-structure). A
// bare `required` beside object branches composes each.
func assertUnionRestatedType(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	for name, variants := range map[string][]ir.TypeID{
		"Address": {componentID("V4"), componentID("V6")},
		"Ttl":     {"type/anonymous/components/schemas/Ttl/anyOf/0", "type/anonymous/components/schemas/Ttl/anyOf/1"},
		"Entry":   {componentID("Item"), "type/anonymous/components/schemas/Entry/oneOf/1"},
	} {
		union, ok := doc.Types[componentID(name)].(*ir.Union)
		require.True(t, ok, "%s is the union alone; got %T", name, doc.Types[componentID(name)])
		require.Len(t, union.Variants, len(variants), name)
		for i, typeID := range variants {
			assert.Equal(t, ir.TypeRef{Target: typeID}, union.Variants[i].Type, "%s variant %d", name, i)
		}
		assert.Empty(t, union.Unmodeled, "%s keeps nothing", name)
		assert.False(t, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/"+name), name)
	}

	maybe, ok := doc.Types[componentID("MaybeAddress")].(*ir.Scalar)
	require.True(t, ok, "the union alone collapses to its other branch")
	assert.Equal(t, &ir.TypeRef{Target: componentID("V4"), Nullable: true}, maybe.Base)

	target, ok := doc.Types[componentID("Target")].(*ir.Union)
	require.True(t, ok)
	require.Len(t, target.Variants, 1)
	composed, ok := doc.Types[target.Variants[0].Type.Target].(*ir.Model)
	require.True(t, ok, "the bare required composes with its branch")
	assert.Equal(t, []string{"name"}, composed.RequiredProperties)
	require.NotNil(t, composed.Base)
	assert.Equal(t, componentID("Item"), composed.Base.Target)

	mixed, ok := doc.Types[componentID("Mixed")].(*ir.Scalar)
	require.True(t, ok, "a branch the type does not say keeps the body")
	assert.Equal(t, ir.ReasonDegradedLowering, unmodeledEntry(t, mixed.Unmodeled, "openapi:oneOf").Reason)
}

// assertUnionInlineBranches pins a union beside a model body distributed
// across inline branches, each conjoined by the node at its own pointer, which
// an outside $ref finds too, and past a bare null branch, which is no variant
// (docs/compilers/openapi.md#union-beside-structure).
func assertUnionInlineBranches(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	found, err := passes.Validate(t.Context(), doc)
	require.NoError(t, err)
	assert.Empty(t, found)

	for _, name := range []string{"Placement", "Check"} {
		union, ok := doc.Types[componentID(name)].(*ir.Union)
		require.True(t, ok, "%s is the union, the body distributed across it", name)
		require.Len(t, union.Variants, 2)
		for i := range union.Variants {
			model, ok := doc.Types[union.Variants[i].Type.Target].(*ir.Model)
			require.True(t, ok, "%s variant %d is a composed model", name, i)
			require.Len(t, model.Properties, 1, "the body rides on %s variant %d", name, i)
			require.NotNil(t, model.Base)
			branch := ir.TypeID(fmt.Sprintf("type/anonymous/components/schemas/%s/oneOf/%d", name, i))
			assert.Equal(t, branch, model.Base.Target, "%s variant %d conjoins its branch's node", name, i)
		}
		assert.True(t, openapitest.HasDiagCodeAt(diags, diag.CompositionLowering, "/components/schemas/"+name))
	}

	assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/Placement/oneOf/0"), useTarget(t, doc, "Region"),
		"the reference gets the branch schema, never the variant composed for it")

	maybe, ok := doc.Types[componentID("MaybePlacement")].(*ir.Union)
	require.True(t, ok, "the union distributes past a bare null branch")
	require.Len(t, maybe.Variants, 1, "the null branch is no variant")
	assert.Empty(t, maybe.Unmodeled)
}

// assertAllOfUnionBranch pins a union written as an allOf entry, distributed
// across the rest of the composition as the same union beside the allOf is,
// and one that only narrows the body or sits on a subtype a route names, which
// stays with its branch (docs/compilers/openapi.md#union-beside-structure).
func assertAllOfUnionBranch(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	found, err := passes.Validate(t.Context(), doc)
	require.NoError(t, err)
	notes := make([]string, 0, len(found))
	for _, finding := range found {
		notes = append(notes, finding.Code+" "+finding.Message)
	}
	// Kennel's resident composes Pet and distributes its union, so each of its
	// variants is a subtype of Pet no route names, which validation notes.
	const residentVariant = "type/composed/components/schemas/Kennel/properties/resident/allOf/-/1/oneOf/"
	require.Len(t, notes, 2, "%v", notes)
	slices.Sort(notes)
	for i, note := range notes {
		assert.True(t, strings.HasPrefix(note, "pass/discriminator-unmapped-variant "), note)
		assert.Contains(t, note, residentVariant+[]string{"0", "1"}[i], note)
	}

	for name, bases := range map[string][]ir.TypeID{
		"Record":     {componentID("WithoutData"), componentID("WithData")},
		"App":        {"type/anonymous/components/schemas/App/allOf/1/oneOf/0", "type/anonymous/components/schemas/App/allOf/1/oneOf/1"},
		"AppRequest": {"type/anonymous/components/schemas/AppRequest/allOf/0/oneOf/0", "type/anonymous/components/schemas/AppRequest/allOf/0/oneOf/1"},
	} {
		union, ok := doc.Types[componentID(name)].(*ir.Union)
		require.True(t, ok, "%s is the union, the composition distributed across it; got %T", name, doc.Types[componentID(name)])
		require.Len(t, union.Variants, len(bases), name)
		for i, base := range bases {
			model, ok := doc.Types[union.Variants[i].Type.Target].(*ir.Model)
			require.True(t, ok, "%s variant %d is a composed model", name, i)
			require.NotNil(t, model.Base, "%s variant %d", name, i)
			assert.Equal(t, base, model.Base.Target, "%s variant %d conjoins its branch", name, i)
			assert.NotEmpty(t, model.Properties, "%s variant %d carries the shared fields", name, i)
		}
		assert.Contains(t,
			openapitest.DiagMessageAt(t, diags, diag.CompositionLowering, ir.SeverityInfo, "/components/schemas/"+name),
			"written on an allOf entry", name)
	}
	request, ok := doc.Types[componentID("AppRequest")].(*ir.Union)
	require.True(t, ok)
	assert.Equal(t, ir.ReasonValidationOnly, unmodeledEntry(t, request.Unmodeled, "openapi:anyOf").Reason,
		"the union that only narrows is kept once, on the Union, as validation logic")
	for _, variant := range request.Variants {
		assert.NotContains(t, doc.Types[variant.Type.Target].Common().Unmodeled, "openapi:anyOf", "no variant keeps it")
	}

	upload := openapitest.FirstOperation(t, doc.Services[0]).Request.Contents[0]
	const file = ir.PropertyID("property/openapi/paths/~1upload/post/requestBody/content/multipart~1form-data/schema/allOf/0/properties/file")
	require.Contains(t, upload.Encoding, file, "the part is keyed by the property every variant holds")
	assert.Equal(t, []string{"image/png"}, upload.Encoding[file].ContentTypes)

	message, ok := doc.Types[componentID("Message")].(*ir.Model)
	require.True(t, ok, "unions that only narrow leave the composition a model")
	assert.Contains(t, message.Unmodeled, "openapi:allOf/0")
	assert.Contains(t, message.Unmodeled, "openapi:allOf/1")

	dog, ok := doc.Types[componentID("Dog")].(*ir.Model)
	require.True(t, ok, "a subtype a route names stays a model")
	require.NotNil(t, dog.Base)
	assert.Equal(t, componentID("Pet"), dog.Base.Target)
	assert.Equal(t, "dog", dog.DiscriminatorValue)
	assert.Empty(t, dog.Unmodeled, "it keeps nothing of its union")
	assert.Equal(t, []ir.TypeRef{{Target: "type/composed/components/schemas/Dog/allOf/1/oneOf"}}, dog.Mixins,
		"it composes the union as a mixin")
	_, ok = doc.Types["type/composed/components/schemas/Dog/allOf/1/oneOf"].(*ir.Union)
	assert.True(t, ok)

	kennel, ok := doc.Types[componentID("Kennel")].(*ir.Model)
	require.True(t, ok)
	resident, ok := propertyByWire(kennel, "resident")
	require.True(t, ok)
	_, ok = doc.Types[resident.Type.Target].(*ir.Union)
	assert.True(t, ok, "an inline schema no route names distributes")
	for _, name := range []string{"Payment", "Refund"} {
		union := unionNamed(t, doc, name)
		require.NotNil(t, union.Discriminator, name)
		assert.True(t, union.WireTagged, name)
		assert.Equal(t, []string{"Bank", "Card"}, slices.Sorted(maps.Keys(union.Discriminator.Mapping)), name)
	}
}

// assertAllOfValueSetBesideEntry holds allof-value-set-beside-entry to
// docs/compilers/openapi.md#competing-keywords: where no value set is chosen
// before the composition, the allOf an inline entry is written on is passed
// over and kept whole, each beside the value set the position lowers as, and a
// $ref written beside them with it. A type every member of the set is a value
// of restates the union of literals, so it is kept nowhere. The sets share a
// member, so the document is no refusal of an empty intersection.
func assertAllOfValueSetBesideEntry(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	entry := `[{"enum":[{"a":1},{"c":3}]}]`
	for name, want := range map[string]map[string]string{
		"Beside":      {"openapi:allOf": entry},
		"BesideTyped": {"openapi:allOf": `[{"enum":[{"a":1},{"c":3}],"type":"object"}]`},
		"BesideTwo":   {"openapi:allOf": `[{"enum":[{"a":1},{"c":3}]},{"required":["a"]}]`},
		"BesideRef":   {"openapi:allOf": entry, "openapi:$ref": `"#/components/schemas/Target"`},
	} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, "%s lowers as the union of the literals its enum lists", name)
		assert.Len(t, union.Variants, 2, name)
		assert.ElementsMatch(t, slices.Collect(maps.Keys(want)), slices.Collect(maps.Keys(union.Unmodeled)), "%s keeps what it passed over", name)
		for key, value := range want {
			assertKeptRaw(t, union.Unmodeled, key, value)
		}
		reported := 0
		for _, diagnostic := range diags {
			if diagnostic.Code == "openapi/degraded-construct" && diagnostic.Provenance.Pointer == jsontext.Pointer("/components/schemas/"+name) &&
				strings.Contains(diagnostic.Message, "beside its enum") {
				reported++
			}
		}
		assert.Equal(t, 1, reported, "%s: the dispatch reports what it passed over once", name)
	}
	assertNoErrorDiags(t, diags)
}
