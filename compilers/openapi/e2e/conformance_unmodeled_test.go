// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// This file holds the conformance assertions whose subject is what the IR keeps
// verbatim rather than what it models: a construct the compiler cannot lower must
// survive under Unmodeled, under the reason that says which kind of gap it is,
// and be announced by a diagnostic. It shares TestConformance's table in
// conformance_test.go; the split is by subject, so the structural cases stay
// readable beside each other there.
package e2e_test // external test package — exercises only the public API

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// assertUnhomedKeywords pins the keywords a position writes that the node its
// lowering produced has nowhere to carry (GitHub #148, #151).
//
// Two source shapes reach it. A contradictory schema takes one half and keeps the
// other beside it, the rule about a degraded lowering in
// docs/ir/boundaries.md#degraded-constructs and
// docs/compilers/openapi.md#shape-applicator. And a keyword with no `type`
// beside it that infers no kind, a `format`, a `required` or a
// `discriminator`, where the position lowers to the top type. An applicator
// with no `type` that types an element infers its kind, which the
// kind-inference policy lowers it as, so it keeps nothing.
func assertUnhomedKeywords(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	for name, kind := range map[string]ir.TypeKind{
		"UntypedItems": ir.KindList, "UntypedPrefixItems": ir.KindTuple,
	} {
		td := doc.Types[componentID(name)]
		require.NotNil(t, td, name)
		assert.Equal(t, kind, td.Kind(), "%s lowers as the kind its keyword speaks of", name)
		assert.Equal(t, openapi.KindInferenceHeuristic, td.Common().Provenance.Inferred, name)
		assert.Empty(t, td.Common().Unmodeled, name)
		assert.Empty(t, diagsAt(diags, "openapi/degraded-construct", "/components/schemas/"+name), name)
	}
	untyped := map[string]struct{ keyword, raw string }{
		"UntypedFormat":        {"format", `"uuid"`},
		"UntypedRequired":      {"required", `["name"]`},
		"UntypedDiscriminator": {"discriminator", `{"propertyName":"kind"}`},
	}
	for name, want := range untyped {
		sc, ok := doc.Types[componentID(name)].(*ir.Scalar)
		require.True(t, ok, "%s owns a node of its own to keep the keyword on", name)
		require.NotNil(t, sc.Base)
		assert.Equal(t, ir.TypeID("type/primitive/any"), sc.Base.Target,
			"%s still lowers to the top type; only the loss is now recorded", name)
		entry := unmodeledEntry(t, sc.Unmodeled, "openapi:"+want.keyword)
		assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
		assert.JSONEq(t, want.raw, string(entry.Value))
		assert.Equal(t, []ir.Severity{ir.SeverityInfo},
			diagsAt(diags, "openapi/degraded-construct", "/components/schemas/"+name))
	}

	enum, ok := doc.Types[componentID("EnumWithProperties")].(*ir.Enum)
	require.True(t, ok, "the enum half is taken")
	assert.JSONEq(t, `{"f":{"type":"integer"}}`,
		string(unmodeledEntry(t, enum.Unmodeled, "openapi:properties").Value),
		"the property set the enum contradicts is kept beside it")

	sc, ok := doc.Types[componentID("ScalarWithProperties")].(*ir.Scalar)
	require.True(t, ok, "the scalar half is taken")
	assert.JSONEq(t, `{"g":{"type":"integer"}}`,
		string(unmodeledEntry(t, sc.Unmodeled, "openapi:properties").Value))

	model, ok := doc.Types[componentID("ObjectWithItems")].(*ir.Model)
	require.True(t, ok)
	assert.JSONEq(t, `{"type":"integer"}`,
		string(unmodeledEntry(t, model.Unmodeled, "openapi:items").Value),
		"a Model has no element type, so the array applicator is kept beside it")
	_, ok = propertyByWire(model, "h")
	assert.True(t, ok, "the half that did lower is untouched")

	// The tuple's control beside the array's: a collection bound beside
	// prefixItems is the Tuple's own, so nothing is kept unread.
	boundTuple, ok := doc.Types[componentID("ItemsBoundOnTuple")].(*ir.Tuple)
	require.True(t, ok)
	assert.Empty(t, boundTuple.Unmodeled, "the bound reached Tuple.Constraints")
	require.NotNil(t, boundTuple.Constraints)
	require.NotNil(t, boundTuple.Constraints.MaxItems)
	assert.Equal(t, int64(2), *boundTuple.Constraints.MaxItems)
	assert.Empty(t, diagsAt(diags, "openapi/degraded-construct", "/components/schemas/ItemsBoundOnTuple"))

	// The union case reaches this through hasUnionSiblings, which used to treat
	// items as not-a-sibling and lower the union over it. Both halves survive:
	// the applicator here, the branches under the union's own keys.
	scalar, ok := doc.Types[componentID("UnionWithItems")].(*ir.Scalar)
	require.True(t, ok, "a union with siblings lowers its structural body and keeps the union")
	assert.JSONEq(t, `{"type":"string"}`,
		string(unmodeledEntry(t, scalar.Unmodeled, "openapi:items").Value))
	assert.JSONEq(t, `[{"type":"string"},{"type":"integer"}]`,
		string(unmodeledEntry(t, scalar.Unmodeled, "openapi:oneOf").Value))

	assertRefSiteKeywords(t, doc, diags)
	assertPickedLoweringKeywords(t, doc, diags)
}

// assertRefSiteKeywords pins the keeping of unread keywords at a $ref site,
// where it did not run at all (GitHub #283). $ref is an ordinary 2020-12
// keyword, so the keywords beside it are a conjunct of the position, lowered as
// they are beside an allOf of the $ref: each typed on the node the position
// lowers to, or kept on it once, with an info where something is kept. A
// format selecting no primitive restricts the reference with its Encoding, at
// a carrier on a node of the position's own.
func assertRefSiteKeywords(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	t.Helper()
	format, ok := doc.Types[componentID("RefFormat")].(*ir.Scalar)
	require.True(t, ok, "a format beside a $ref to a string is a restriction of it")
	require.NotNil(t, format.Base)
	assert.Equal(t, componentID("RefTargetStr"), format.Base.Target)
	assert.Equal(t, &ir.Encoding{Name: "email"}, format.Encoding)
	assert.Empty(t, format.Unmodeled)
	assert.Empty(t, diagsAt(diags, "openapi/degraded-construct", "/components/schemas/RefFormat"))

	for name, kind := range map[string]ir.TypeKind{"RefEnum": ir.KindEnum, "RefConst": ir.KindLiteral} {
		td := kindNode(t, doc, componentID(name))
		assert.Equal(t, kind, td.Kind(), "%s: the value set beside the $ref is the node", name)
		entry := unmodeledEntry(t, td.Common().Unmodeled, "openapi:$ref")
		assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason, name)
		assert.JSONEq(t, `"#/components/schemas/RefTargetStr"`, string(entry.Value), name)
		assert.Len(t, td.Common().Unmodeled, 1, name)
	}
	for _, name := range []string{"RefEnum", "RefConst"} {
		assert.Equal(t, []ir.Severity{ir.SeverityInfo},
			diagsAt(diags, "openapi/degraded-construct", "/components/schemas/"+name), name)
	}

	// Beside a $ref to an object each is the composed model's own.
	required := requireModelNode(t, doc, componentID("RefRequired"))
	assert.Equal(t, []string{"a"}, required.RequiredProperties)
	closed := requireModelNode(t, doc, componentID("RefAdditionalProperties"))
	assert.Equal(t, ir.AdditionalClosed, closed.AdditionalPropertiesMode)
	discriminated := requireModelNode(t, doc, componentID("RefDiscriminator"))
	require.NotNil(t, discriminated.Discriminator)
	assert.Equal(t, "a", discriminated.Discriminator.PropertyName)
	for name, model := range map[string]*ir.Model{"RefRequired": required, "RefAdditionalProperties": closed, "RefDiscriminator": discriminated} {
		require.NotNil(t, model.Base, name)
		assert.Equal(t, componentID("RefTargetObj"), model.Base.Target, name)
		assert.Empty(t, diagsAt(diags, "openapi/degraded-construct", "/components/schemas/"+name), name)
		if name == "RefAdditionalProperties" {
			// The closure applies to the member the target brings, which its
			// own object does not declare, so it is also kept, with one info.
			assert.Equal(t, ir.ReasonDegradedLowering, unmodeledEntry(t, model.Unmodeled, "openapi:additionalProperties").Reason)
			assert.Len(t, model.Unmodeled, 1, name)
			assert.Equal(t, []ir.Severity{ir.SeverityInfo},
				diagsAt(diags, "openapi/degraded-construct", "/components/schemas/"+name+"/additionalProperties"), name)
			continue
		}
		assert.Empty(t, model.Unmodeled, name)
	}

	ctl, ok := doc.Types[componentID("RefConstrained")].(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, ctl.Constraints)
	assert.Equal(t, int64(3), *ctl.Constraints.MinLength, "a bound beside a $ref always had a home")
	assert.Equal(t, "kept", ctl.Docs.Description)
	assert.Empty(t, ctl.Unmodeled, "so it keeps nothing verbatim")

	carrier, ok := doc.Types[componentID("RefCarrier")].(*ir.Model)
	require.True(t, ok)
	property, ok := propertyByWire(carrier, "p")
	require.True(t, ok)
	restricted, ok := doc.Types[property.Type.Target].(*ir.Scalar)
	require.True(t, ok, "the restriction sits on a node of the property's own, as the flat spelling's Scalar does")
	require.NotNil(t, restricted.Base)
	assert.Equal(t, componentID("RefTargetStr"), restricted.Base.Target)
	assert.Equal(t, &ir.Encoding{Name: "email"}, restricted.Encoding)
	assert.Empty(t, property.Unmodeled, "and the carrier keeps nothing")
}

// assertUnionBesideRef pins oneOf/anyOf and allOf co-declared beside a $ref at
// the same level (GitHub #406). Under JSON Schema 2020-12 — and so OpenAPI
// 3.1 — $ref conjoins with its siblings, so the union narrows the referenced
// schema; a $ref-peeling declaration otherwise reaches no field of the
// document, no Unmodeled entry and no diagnostic. The $ref and the keywords
// beside it are one conjunction, the union and the allOf among them, lowered
// as the allOf of the two is (docs/compilers/openapi.md#ref-use-site).
func assertUnionBesideRef(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	// A union or an allOf beside a $ref is added to the conjunction the $ref is
	// one conjunct of: beside a $ref to an object a string or an integer shares
	// no value with it, so each is the model over Base keeping what shares
	// none, with the warning that the conjuncts share no value. A string beside
	// the $ref to an object shares no kind with it, so I is the closed bottom:
	// no Base, its own $ref under its plain key and the entry under its entry
	// key.
	bottom, ok := doc.Types[componentID("I")].(*ir.Model)
	require.True(t, ok, "I")
	assert.Nil(t, bottom.Base, "I composes nothing")
	assert.ElementsMatch(t, []string{"openapi:$ref", "openapi:allOf/0"}, slices.Collect(maps.Keys(bottom.Unmodeled)))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, "openapi/unsatisfiable-schema", ir.SeverityWarning,
		"/components/schemas/I"), "no value satisfies")
	for name, key := range map[string]string{"G": "openapi:oneOf", "H": "openapi:anyOf"} {
		model, ok := doc.Types[componentID(name)].(*ir.Model)
		require.True(t, ok, name)
		require.NotNil(t, model.Base, name)
		assert.Equal(t, componentID("Base"), model.Base.Target, name)
		assert.Equal(t, ir.ReasonDegradedLowering, unmodeledEntry(t, model.Unmodeled, key).Reason, name)
		assert.Len(t, model.Unmodeled, 1, "%s keeps what shares no value once", name)
		assert.Contains(t,
			openapitest.DiagMessageAt(t, diags, "openapi/unsatisfiable-schema", ir.SeverityWarning, "/components/schemas/"+name),
			"no value satisfies", name)
	}
	// At a property the conjunction is a node of the use's own over Base,
	// keeping the oneOf there, once.
	carrier := requireModelNode(t, doc, componentID("Carrier"))
	property, ok := propertyByWire(carrier, "p")
	require.True(t, ok)
	use := requireModelNode(t, doc, property.Type.Target)
	assert.True(t, use.Anonymous)
	require.NotNil(t, use.Base)
	assert.Equal(t, componentID("Base"), use.Base.Target)
	assert.JSONEq(t, `[{"type":"string"},{"type":"integer"}]`, string(unmodeledEntry(t, use.Unmodeled, "openapi:oneOf").Value))
	assert.Len(t, use.Unmodeled, 1)
	assert.Empty(t, property.Unmodeled, "the property keeps nothing the node holds")
	assert.Contains(t,
		openapitest.DiagMessageAt(t, diags, "openapi/unsatisfiable-schema", ir.SeverityWarning,
			"/components/schemas/Carrier/properties/p"), "no value satisfies")
}

// assertPickedLoweringKeywords pins the keywords the *winning* family's
// lowering never reads (GitHub #268). The keeping of unread keywords asks the
// node that was built, which is why the two allOf cases differ: a composed
// Model asserts `object` already and loses nothing, and asserts nothing about
// `string` at all.
func assertPickedLoweringKeywords(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	t.Helper()
	scalarType, ok := doc.Types[componentID("AllOfWithScalarType")].(*ir.Model)
	require.True(t, ok)
	assert.JSONEq(t, `"string"`,
		string(unmodeledEntry(t, scalarType.Unmodeled, "openapi:type").Value))

	objectType, ok := doc.Types[componentID("AllOfWithObjectType")].(*ir.Model)
	require.True(t, ok)
	assert.Empty(t, objectType.Unmodeled, "the composed Model already asserts `object`")
	assert.Empty(t, diagsAt(diags, "openapi/degraded-construct", "/components/schemas/AllOfWithObjectType"))

	format, ok := doc.Types[componentID("ConstWithFormat")].(*ir.Literal)
	require.True(t, ok)
	assert.Equal(t, ir.PrimitiveInt32, format.ValueType, "the value fits the type and format, so ValueType holds both")
	assert.Empty(t, format.Unmodeled, "nothing the literal declares is left without a field")

	bound, ok := doc.Types[componentID("ConstWithBound")].(*ir.Literal)
	require.True(t, ok)
	assert.JSONEq(t, `1`, string(unmodeledEntry(t, bound.Unmodeled, "openapi:maxLength").Value),
		"nor a Constraints field, and it owns its pointer so no alias carries one either")
}

// assertAllOfBooleanBranch pins the lowering of a boolean allOf entry, which
// declares no keywords and so has no kept keywords to rescue (GitHub #154).
//
// The claim is that `false` lowers the same way wherever it appears. The rule
// docs/compilers/openapi.md#whole-schema-fallbacks fixes a bare `false` schema
// as a closed empty Model with an info diagnostic; before this, the same
// construct as an entry composed an *open* empty model — the most permissive
// shape the IR has, for a source that admits nothing.
func assertAllOfBooleanBranch(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	never, ok := doc.Types[componentID("Never")].(*ir.Model)
	require.True(t, ok)
	assert.Equal(t, ir.AdditionalClosed, never.AdditionalPropertiesMode,
		"a false conjunct closes the composition, as a bare false schema closes its own model")
	entry := unmodeledEntry(t, never.Unmodeled, "openapi:allOf/0")
	assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
	assert.JSONEq(t, `false`, string(entry.Value),
		"the entry is kept, so `false` stays distinguishable from additionalProperties: false")
	assert.Equal(t, []ir.Severity{ir.SeverityInfo},
		diagsAt(diags, "openapi/false-schema", "/components/schemas/Never/allOf/0"))
	_, ok = propertyByWire(never, "id")
	assert.True(t, ok, "the other entry still contributes; closing is not emptying")

	always, ok := doc.Types[componentID("Always")].(*ir.Model)
	require.True(t, ok)
	assert.Empty(t, always.AdditionalPropertiesMode, "a true conjunct constrains nothing, so it closes nothing")
	assert.Empty(t, always.Unmodeled, "and there is nothing about it to keep")
	assert.Empty(t, diagsAt(diags, "openapi/false-schema", "/components/schemas/Always/allOf/0"),
		"nor anything to report")

	bare, ok := doc.Types[componentID("BareFalse")].(*ir.Model)
	require.True(t, ok)
	assert.Equal(t, ir.AdditionalClosed, bare.AdditionalPropertiesMode, "the rule the composed case is held to")
	assert.Empty(t, bare.Properties)

	// The whole-schema half keeps itself verbatim for the same reason the entry
	// half does (GitHub #350). A closed empty Model admits {} and the source
	// admits nothing, so the lowered type is one value wider than what was
	// written; the entry is what makes that recoverable.
	bareEntry := unmodeledEntry(t, bare.Unmodeled, "openapi:schema")
	assert.Equal(t, ir.ReasonDegradedLowering, bareEntry.Reason)
	assert.JSONEq(t, `false`, string(bareEntry.Value))
	assert.Equal(t, []ir.Severity{ir.SeverityInfo},
		diagsAt(diags, "openapi/false-schema", "/components/schemas/BareFalse"))

	// And the claim that motivates it: the two shapes are now distinguishable.
	// Both are closed empty models, so nothing but the preserved schema separates
	// them, and asserting the pair is what stops the entry being dropped again.
	closed, ok := doc.Types[componentID("ClosedEmpty")].(*ir.Model)
	require.True(t, ok)
	assert.Equal(t, bare.AdditionalPropertiesMode, closed.AdditionalPropertiesMode, "the two agree on everything else")
	assert.Empty(t, closed.Properties)
	assert.Empty(t, closed.Unmodeled,
		"additionalProperties: false is exactly what the IR says, so it keeps nothing")
	assert.NotEqual(t, bare.Unmodeled, closed.Unmodeled,
		"a false schema and a closed empty model are no longer the same node")
}

// assertAllOfInlineKeptKeywords pins the kept keywords of an inline allOf
// entry: what no reader consumes survives beside the composed model rather than
// vanishing into it (GitHub #123), and what the position reads lands as it
// would beside the allOf (GitHub #660).
//
// The severity split is the point. An entry declaring a type that cannot be an
// object contradicts the ir.Model the composition produced, so it is a warning;
// an entry that only narrows the model further is info.
func assertAllOfInlineKeptKeywords(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	narrowed, ok := doc.Types[componentID("Narrowed")].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, narrowed.Base, "the $ref entry still becomes Base")
	_, ok = propertyByWire(narrowed, "name")
	assert.True(t, ok, "the inline entry still contributes its properties")
	entry := unmodeledEntry(t, narrowed.Unmodeled, "openapi:allOf/1")
	assert.Equal(t, ir.ReasonValidationOnly, entry.Reason, "the reason its unevaluatedProperties has beside the allOf")
	assert.JSONEq(t, `{"type":"object","properties":{"name":{"type":"string"}},"unevaluatedProperties":false,
		"description":"A narrowed base.","maxProperties":3}`,
		string(entry.Value), "the whole allOf entry is kept, not only the unmerged keyword")
	assert.Equal(t, "A narrowed base.", narrowed.Docs.Description, "and the position reads what it can")
	require.NotNil(t, narrowed.Constraints)
	assert.Equal(t, new(int64(3)), narrowed.Constraints.MaxProperties)
	assert.Equal(t, []ir.Severity{ir.SeverityInfo},
		diagsAt(diags, "openapi/validation-only-keyword", "/components/schemas/Narrowed/allOf/1"),
		"an entry that only narrows the model is info")

	contradicted, ok := doc.Types[componentID("Contradicted")].(*ir.Enum)
	require.True(t, ok, "entries sharing only null are the null type")
	entry = unmodeledEntry(t, contradicted.Unmodeled, "openapi:maxLength")
	assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
	assert.Equal(t, []ir.Severity{ir.SeverityInfo},
		diagsAt(diags, "openapi/degraded-construct", "/components/schemas/Contradicted/allOf/1"),
		"what the entry keeps is reported where written")
	assert.Empty(t, diagsAt(diags, "openapi/unsatisfiable-schema", "/components/schemas/Contradicted/allOf/1"))

	rebased, ok := doc.Types[componentID("Rebased")].(*ir.Model)
	require.True(t, ok)
	entry = unmodeledEntry(t, rebased.Unmodeled, "openapi:allOf/0/allOf/0")
	assert.JSONEq(t, `{"type":"object","not":{"$ref":"item.json"}}`, string(entry.Value),
		"an entry read against another base folds nothing")
	assert.JSONEq(t, `{"$ref":"item.json"}`, string(unmodeledEntry(t, rebased.Unmodeled, "openapi:not").Value),
		"the outer entry, read against the position's base, folds its not")
	assert.NotContains(t, rebased.Unmodeled, "openapi:allOf/1", "and so is not kept")
}

// assertAllOfConflictingType pins what an unsatisfiable redeclaration leaves in
// the document. A field one allOf entry types `uri` and another `integer` has
// no IR combinator, so the merge keeps the later declaration and, under
// docs/compilers/openapi.md#allof-redeclared-property, the passed-over
// declaration verbatim (GitHub #424). The entry holds the declaration as
// written, not the dropped IR value, because docs/ir/unmodeled.md defines an
// Unmodeled value as the source construct; that keeps the nullable bit a target
// ID would lose (GitHub #445).
//
// Described is the same event where the types agree but both entries fill the
// fold's one default slot: the first declaration is kept whole and the
// disagreement named.
func assertAllOfConflictingType(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	repo, ok := doc.Types[componentID("Repository")].(*ir.Model)
	require.True(t, ok)
	clone, ok := propertyByWire(repo, "clone_url")
	require.True(t, ok, "the two declarations still reconcile to one property")
	assert.Equal(t, ir.TypeID("type/primitive/integer"), clone.Type.Target, "the later declaration wins the shape")

	const cloneKey = "openapi:conflicting-redeclaration/components/schemas/Repository/allOf/0/properties/clone_url"
	assertKeptRaw(t, clone.Unmodeled, cloneKey, `{"type":"string","format":"uri"}`)
	assert.Equal(t, jsontext.Pointer("/components/schemas/Repository/allOf/0/properties/clone_url"),
		unmodeledEntry(t, clone.Unmodeled, cloneKey).Provenance.Pointer,
		"the entry locates the losing declaration, not the merged property")
	assert.Equal(t, []ir.Severity{ir.SeverityWarning},
		diagsAt(diags, "openapi/conflicting-redeclaration",
			"/components/schemas/Repository/allOf/0/properties/clone_url"),
		"and the conflict is still reported")

	identified, ok := doc.Types[componentID("Identified")].(*ir.Model)
	require.True(t, ok)
	id, ok := propertyByWire(identified, "id")
	require.True(t, ok)
	assert.Equal(t, ir.TypeID("type/primitive/string"), id.Type.Target)
	// Held to the same check as the first: the Reason assertion above was not
	// repeated here, so two cases in one fixture were not equally pinned.
	assertKeptRaw(t, id.Unmodeled,
		"openapi:conflicting-redeclaration/components/schemas/Identified/allOf/0/properties/id",
		`{"type":"integer"}`)

	described, ok := doc.Types[componentID("Described")].(*ir.Model)
	require.True(t, ok)
	did, ok := propertyByWire(described, "id")
	require.True(t, ok)
	assert.Equal(t, &ir.Value{Kind: ir.ValueNumber, Number: "2"}, did.Default, "the later declaration's default is kept")
	assert.Equal(t, "second", did.Docs.Description)
	const describedPtr = "/components/schemas/Described/allOf/0/properties/id"
	assertKeptRaw(t, did.Unmodeled, "openapi:conflicting-redeclaration"+describedPtr,
		`{"type":"integer","default":1,"title":"first title","description":"first",`+
			`"externalDocs":{"url":"https://example.com/first"},"example":1}`)
	assert.Empty(t, diagsAt(diags, "openapi/conflicting-redeclaration", describedPtr),
		"agreeing types are not a conflict")
	assert.Equal(t, []ir.Severity{ir.SeverityInfo, ir.SeverityInfo, ir.SeverityInfo, ir.SeverityInfo, ir.SeverityInfo},
		diagsAt(diags, "openapi/degraded-construct", describedPtr),
		"the title, the description, the external link, the default and the example are each named as differing")

	overlapping, ok := doc.Types[componentID("Overlapping")].(*ir.Model)
	require.True(t, ok)
	property, ok := propertyByWire(overlapping, "n")
	require.True(t, ok)
	assert.Equal(t, ir.TypeID("type/primitive/uint32"), property.Type.Target, "the later declaration is chosen")
	const overlapPtr = "/components/schemas/Overlapping/allOf/0/properties/n"
	assertKeptRaw(t, property.Unmodeled, "openapi:conflicting-redeclaration"+overlapPtr, `{"type":"integer","format":"int32"}`)
	assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, "openapi/degraded-construct", overlapPtr),
		"overlapping widths are reported as info")
	assert.Empty(t, diagsAt(diags, "openapi/conflicting-redeclaration", overlapPtr), "and are no conflict")
}

// assertAllOfRedeclaredModels pins that a field declared as several models names
// one minted model composing each declaration, in either entry order, with
// nothing kept: a value the composition admits is adopted. The
// composition sits at the fold's key, <model>/allOf/properties/<name>, in the
// composed space, and the conjuncts stay the nodes the source wrote.
func assertAllOfRedeclaredModels(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	const schemas = "/components/schemas/"
	meeting, recording := ir.TypeID("type/openapi"+schemas+"Meeting"), ir.TypeID("type/openapi"+schemas+"Recording")
	anonymous := func(model, entry string) ir.TypeID {
		return ir.TypeID("type/anonymous" + schemas + model + "/allOf/" + entry + "/properties/data")
	}
	for _, tc := range []struct {
		model, field string
		base         ir.TypeID
		mixins       []ir.TypeID
		nullable     bool
	}{
		{model: "RefFirst", field: "data", base: meeting, mixins: []ir.TypeID{anonymous("RefFirst", "1")}},
		{model: "InlineFirst", field: "data", base: meeting, mixins: []ir.TypeID{anonymous("InlineFirst", "0")}},
		{model: "TwoInline", field: "data", mixins: []ir.TypeID{anonymous("TwoInline", "0"), anonymous("TwoInline", "2")}},
		{model: "TwoComponents", field: "data", mixins: []ir.TypeID{meeting, recording}, nullable: true},
		{model: "DiscriminatedBase", field: "pet", base: "type/openapi" + schemas + "Pet", mixins: []ir.TypeID{recording}},
		{model: "DiscriminatedFirst", field: "pet", base: "type/openapi" + schemas + "Pet", mixins: []ir.TypeID{recording}},
		// The default beside the first declaration's $ref binds that use, which
		// a property carries, so the declaration is the reference, as one writing
		// nothing beside its $ref is: the field composes the two components.
		{model: "KeptDefault", field: "data", mixins: []ir.TypeID{meeting, recording}},
	} {
		owner, ok := doc.Types[ir.TypeID("type/openapi"+schemas+tc.model)].(*ir.Model)
		require.True(t, ok, tc.model)
		require.Len(t, owner.Properties, 1, tc.model)
		property := owner.Properties[0]
		assert.Equal(t, tc.field, property.WireName, tc.model)
		assert.Equal(t, tc.nullable, property.Type.Nullable, tc.model)
		want := ir.TypeID("type/composed" + schemas + tc.model + "/allOf/properties/" + tc.field)
		require.Equal(t, want, property.Type.Target, tc.model)
		model, ok := doc.Types[want].(*ir.Model)
		require.True(t, ok, tc.model)
		assert.True(t, model.Anonymous, tc.model)
		assert.Empty(t, model.Properties, "%s: the composition stays in source form", tc.model)
		if tc.base == "" {
			assert.Nil(t, model.Base, tc.model)
		} else if assert.NotNil(t, model.Base, tc.model) {
			assert.Equal(t, tc.base, model.Base.Target, tc.model)
		}
		mixins := make([]ir.TypeID, 0, len(model.Mixins))
		for _, typeRef := range model.Mixins {
			assert.False(t, typeRef.Nullable, "%s: a conjunct carries no null bit", tc.model)
			mixins = append(mixins, typeRef.Target)
		}
		assert.Equal(t, tc.mixins, mixins, tc.model)
		if tc.model != "KeptDefault" {
			assert.Empty(t, property.Unmodeled, "%s: nothing is kept", tc.model)
		}
	}

	for model, want := range map[string]ir.TypeID{
		"AliasAndModel":  componentID("MeetingAlias"),
		"SubtypeAndBase": componentID("Dog"),
		"BareAndModel":   meeting,
	} {
		owner, ok := doc.Types[componentID(model)].(*ir.Model)
		require.True(t, ok, model)
		require.Len(t, owner.Properties, 1, model)
		assert.Equal(t, want, owner.Properties[0].Type.Target, "%s: one type holds the other, so nothing composes", model)
		assert.Empty(t, owner.Properties[0].Unmodeled, model)
	}

	owner, ok := doc.Types[componentID("KeptDefault")].(*ir.Model)
	require.True(t, ok)
	kept, ok := propertyByWire(owner, "data")
	require.True(t, ok)
	require.NotNil(t, kept.Default, "a value the composition admits is adopted")
	assert.Equal(t, ir.ValueObject, kept.Default.Kind)
	assert.Empty(t, kept.Unmodeled, "and nothing is kept")
	assert.Empty(t, diags, "or reported")
}

// assertAllOfNarrowingRedeclaration pins that a redeclaration narrowing a bare
// primitive is lossless (GitHub #598, #446): each pair, in both entry orders,
// merges to the narrower target with no diagnostic and nothing kept under
// Unmodeled, and the two orders agree on the type. The Nullable pair adds the
// nullability intersection and the broad entry's adopted minimum, and the
// InadmissibleDefault pair the broad default the narrow kind refuses.
func assertAllOfNarrowingRedeclaration(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	pairs := []struct {
		name   string
		narrow ir.TypeID
	}{
		{"NumberInteger", "type/primitive/integer"},
		{"IntegerInt32", "type/primitive/int32"},
		{"StringDatetime", "type/primitive/datetime_offset"},
		{"Int32Int64", "type/primitive/int32"},
		{"UriString", "type/primitive/url"},
		{"DoubleNumber", "type/primitive/float64"},
		{"UuidString", "type/primitive/uuid"},
		{"Uint8Int16", "type/primitive/uint8"},
		{"Top", "type/primitive/integer"},
	}
	for _, pair := range pairs {
		var types [2]ir.TypeRef
		for i, order := range []string{"BroadFirst", "NarrowFirst"} {
			model := pair.name + order
			property := narrowedProperty(t, doc, model)
			assert.Equal(t, pair.narrow, property.Type.Target, "%s: the narrower target wins", model)
			for key := range property.Unmodeled {
				assert.NotContains(t, key, "openapi:conflicting-redeclaration", "%s: nothing is kept", model)
			}
			assert.Empty(t, diagsUnder(diags, "/components/schemas/"+model+"/"), "%s: a narrowing draws no diagnostic", model)
			types[i] = property.Type
		}
		assert.Empty(t, cmp.Diff(types[0], types[1]), "%s: the merged type does not depend on entry order", pair.name)
	}

	for _, model := range []string{"NullableBroadFirst", "NullableNarrowFirst"} {
		t.Run(model, func(t *testing.T) {
			property := narrowedProperty(t, doc, model)
			assert.Equal(t, ir.TypeID("type/primitive/integer"), property.Type.Target, "%s: the narrower target wins", model)
			assert.False(t, property.Type.Nullable, "null is admitted only where both entries admit it")
			require.NotNil(t, property.Constraints)
			require.NotNil(t, property.Constraints.Min, "the broad entry's minimum is adopted")
			assert.Equal(t, ir.DecimalLiteral("0"), *property.Constraints.Min)
			assert.Empty(t, property.Unmodeled, "%s: nothing is kept", model)
			assert.Empty(t, diagsUnder(diags, "/components/schemas/"+model+"/"), "%s: no diagnostic", model)
		})
	}

	assertInadmissibleDefault(t, doc, diags)
	assertNarrowingChainsAndScalars(t, doc, diags)
	assertRefusedLateDefault(t, doc, diags)
	assertEnumsAndAliasesIntersect(t, doc, diags)
}

// assertEnumsAndAliasesIntersect holds the enums of different value types and
// the aliases beside a node they intersect: each field is the enum or the list
// holding what every declaration says, in either order, with no diagnostic.
func assertEnumsAndAliasesIntersect(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	t.Helper()
	enumOf := func(model string) *ir.Enum {
		property := narrowedProperty(t, doc, model)
		assert.Empty(t, property.Unmodeled, "%s: nothing is kept", model)
		assert.Empty(t, diagsUnder(diags, "/components/schemas/"+model+"/"), "%s: no diagnostic", model)
		target := property.Type.Target
		if list, ok := doc.Types[target].(*ir.List); ok {
			target = list.ElementType.Target
		}
		enum, ok := doc.Types[target].(*ir.Enum)
		require.True(t, ok, "%s: an enum", model)
		return enum
	}
	values := func(enum *ir.Enum) []ir.Value {
		out := make([]ir.Value, len(enum.Members))
		for k, enumMember := range enum.Members {
			out[k] = enumMember.Value
		}
		return out
	}
	one := []ir.Value{{Kind: ir.ValueNumber, Number: "1"}}
	for _, model := range []string{"EnumValueTypeWideFirst", "EnumValueTypeNarrowFirst", "EnumValueTypesMeet"} {
		enum := enumOf(model)
		assert.Equal(t, ir.PrimitiveInteger, enum.ValueType, "%s: of the narrower value type", model)
		assert.Equal(t, one, values(enum), model)
	}
	bc := []ir.Value{{Kind: ir.ValueString, String: "b"}, {Kind: ir.ValueString, String: "c"}}
	for _, model := range []string{"AliasMeetsFirst", "AliasMeetsLast"} {
		enum := enumOf(model)
		assert.Equal(t, bc, values(enum), model)
		assert.Equal(t, "Letters", enum.Docs.Description, "%s: with what the alias adds", model)
	}
	for _, model := range []string{"AliasedListMeetsFirst", "AliasedListMeetsLast"} {
		assert.Equal(t, bc, values(enumOf(model)), model)
	}
}

// assertNarrowingChainsAndScalars pins the three-entry chain with its
// narrowest member in each position, and the unknown-format scalar that wins
// over its bare kind in either order. Each is lossless: no diagnostic names a
// property of these models and nothing is kept.
func assertNarrowingChainsAndScalars(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	t.Helper()
	for _, model := range []string{"ChainNarrowestFirst", "ChainNarrowestMiddle", "ChainNarrowestLast"} {
		property := narrowedProperty(t, doc, model)
		assert.Equal(t, ir.TypeID("type/primitive/int32"), property.Type.Target, "%s: the narrowest member wins", model)
		assert.Empty(t, property.Unmodeled, "%s: nothing is kept", model)
		assert.Empty(t, diagsUnder(diags, "/components/schemas/"+model+"/"), "%s: no diagnostic", model)
	}

	for _, model := range []string{"HexBroadFirst", "HexNarrowFirst"} {
		property := narrowedProperty(t, doc, model)
		scalar, ok := doc.Types[property.Type.Target].(*ir.Scalar)
		require.True(t, ok, "%s: the unknown format stays a scalar", model)
		require.NotNil(t, scalar.Base, "%s: the scalar extends its bare kind", model)
		assert.Equal(t, ir.TypeID("type/primitive/string"), scalar.Base.Target, "%s: over string, in either order", model)
		assert.False(t, property.Type.Nullable, "%s: null is admitted by neither entry", model)
		assert.Empty(t, property.Unmodeled, "%s: nothing is kept", model)
		assert.Empty(t, diagsUnder(diags, "/components/schemas/"+model+"/"), "%s: no diagnostic", model)
	}
}

// assertRefusedLateDefault pins a broad default the winning integer refuses,
// with the integer declaration first, in the middle and last. Declared after
// the integer, the default is refused as it arrives; declared before it, it is
// adopted from a non-first entry and refused when the integer arrives. Either
// way the Unmodeled entry is keyed at the allOf entry that wrote the default,
// with one info.
func assertRefusedLateDefault(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	t.Helper()
	for _, tc := range []struct{ model, entry string }{
		{"RefusedLateDefaultFirst", "2"}, {"RefusedLateDefaultMiddle", "2"}, {"RefusedLateDefaultLast", "1"},
	} {
		t.Run(tc.model, func(t *testing.T) {
			property := narrowedProperty(t, doc, tc.model)
			ptr := "/components/schemas/" + tc.model + "/allOf/" + tc.entry + "/properties/p"
			assert.Equal(t, ir.TypeID("type/primitive/integer"), property.Type.Target, "the integer wins")
			assert.Nil(t, property.Default, "the refused default does not land")
			assertKeptRaw(t, property.Unmodeled, "openapi:conflicting-redeclaration"+ptr, `{"type":"number","default":1.5}`)
			assert.Len(t, property.Unmodeled, 1, "only the declaration that wrote the default is kept")
			assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, "openapi/degraded-construct", ptr),
				"one info at the declaration that wrote the default")
			assert.Empty(t, diagsAt(diags, "openapi/conflicting-redeclaration", ptr), "no warning")
		})
	}
}

// diagsUnder returns the diagnostics whose pointer starts with prefix.
func diagsUnder(diags []ir.Diagnostic, prefix string) []ir.Diagnostic {
	var out []ir.Diagnostic
	for _, diagnostic := range diags {
		if strings.HasPrefix(string(diagnostic.Provenance.Pointer), prefix) {
			out = append(out, diagnostic)
		}
	}
	return out
}

// assertInadmissibleDefault pins that a broad entry's default the narrow kind
// refuses lands nowhere on the merged field: the narrow type wins in either
// order, and the broad entry is kept whole at its own pointer with one info.
func assertInadmissibleDefault(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	t.Helper()
	for model, broadEntry := range map[string]string{"InadmissibleDefaultBroadFirst": "0", "InadmissibleDefaultNarrowFirst": "1"} {
		property := narrowedProperty(t, doc, model)
		ptr := "/components/schemas/" + model + "/allOf/" + broadEntry + "/properties/p"
		assert.Equal(t, ir.TypeID("type/primitive/integer"), property.Type.Target, "%s: the narrow type wins", model)
		assert.Nil(t, property.Default, "%s: the refused default does not land", model)
		assertKeptRaw(t, property.Unmodeled, "openapi:conflicting-redeclaration"+ptr, `{"type":"number","default":1.5}`)
		assert.Len(t, property.Unmodeled, 1, "%s: only the broad entry is kept", model)
		assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, "openapi/degraded-construct", ptr),
			"%s: one info at the broad entry", model)
		assert.Empty(t, diagsAt(diags, "openapi/conflicting-redeclaration", ptr), "%s: no warning", model)
	}
}

// assertAllOfRedeclaredBounds pins what a field keeps of the bounds its
// declarations write, each order a model of its own, since the order oracle never
// swaps a sequence. The fixture declares the looser bound first as well as last:
// the first declaration's bound used to be kept, so a tighter one declared first
// shows nothing. A bound the field implies draws no report and leaves no entry, a
// pattern stays kept and reported, and a default a bound refuses stays off the
// field, whether another declaration wrote the bound or its own did.
func assertAllOfRedeclaredBounds(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	lo, hi, step := new(int64(2)), new(int64(10)), new(ir.DecimalLiteral("12"))
	for _, tc := range []struct {
		model string
		want  *ir.Constraints
	}{
		{"StringBounds", &ir.Constraints{MinLength: lo, MaxLength: hi}},
		{"NumberBounds", &ir.Constraints{Min: new(ir.DecimalLiteral("2")), ExclusiveMax: new(ir.DecimalLiteral("10"))}},
		{"Steps", &ir.Constraints{MultipleOf: step}},
	} {
		for _, order := range []string{"LooserFirst", "TighterFirst"} {
			model := tc.model + order
			property := narrowedProperty(t, doc, model)
			assert.Equal(t, tc.want, property.Constraints, model)
			assert.Empty(t, property.Unmodeled, "%s: nothing is lost", model)
			assert.Empty(t, diagsUnder(diags, "/components/schemas/"+model+"/"), "%s: nothing is reported", model)
		}
	}

	maxFive := new(int64(5))
	for _, tc := range []struct {
		model  string
		want   *ir.Constraints
		minted bool
	}{
		{"BareListFirst", &ir.Constraints{MaxItems: maxFive}, false},
		{"BoundedListFirst", &ir.Constraints{MaxItems: maxFive}, false},
		{"BareScalarFirst", &ir.Constraints{MaxLength: maxFive}, false},
		{"BareMapFirst", &ir.Constraints{MaxProperties: maxFive}, false},
		{"BareTupleFirst", &ir.Constraints{MaxItems: maxFive}, false},
		{"BothListBoundsLowerFirst", &ir.Constraints{MinItems: new(int64(1)), MaxItems: maxFive}, true},
		{"BothListBoundsUpperFirst", &ir.Constraints{MinItems: new(int64(1)), MaxItems: maxFive}, true},
		{"BothMapBounds", &ir.Constraints{MinProperties: new(int64(1)), MaxProperties: maxFive}, true},
		{"BothScalarBounds", &ir.Constraints{MinLength: new(int64(1)), MaxLength: maxFive}, true},
		{"BothTupleBounds", &ir.Constraints{MinItems: new(int64(1)), MaxItems: maxFive}, true},
	} {
		property := narrowedProperty(t, doc, tc.model)
		td, ok := doc.Types[property.Type.Target]
		require.True(t, ok, tc.model)
		assert.Equal(t, tc.want, openapitest.NodeConstraints(t, td), tc.model)
		assert.Equal(t, tc.minted, strings.HasPrefix(string(property.Type.Target), "type/composed/"), "%s: %s", tc.model, property.Type.Target)
		assert.Empty(t, property.Unmodeled, "%s: nothing is lost", tc.model)
		assert.Empty(t, diagsUnder(diags, "/components/schemas/"+tc.model+"/"), "%s: nothing is reported", tc.model)
	}

	for _, tc := range []struct{ model, pattern, lost string }{
		{"PatternsAThenB", "^b", "allOf/0"},
		{"PatternsBThenA", "^a", "allOf/0"},
	} {
		property := narrowedProperty(t, doc, tc.model)
		lost := "/components/schemas/" + tc.model + "/" + tc.lost + "/properties/p"
		assert.Equal(t, tc.pattern, property.Constraints.Pattern, "%s: the later is chosen", tc.model)
		assert.Contains(t, property.Unmodeled, "openapi:conflicting-redeclaration"+lost, tc.model)
		assert.Equal(t, []ir.Severity{ir.SeverityWarning}, diagsAt(diags, "openapi/conflicting-redeclaration", lost), tc.model)
	}

	for _, tc := range []struct {
		model, wrote string
		severity     ir.Severity
	}{
		{"DefaultPastAnotherBoundDefaultFirst", "allOf/0", ir.SeverityInfo},
		{"DefaultPastAnotherBoundBoundFirst", "allOf/1", ir.SeverityInfo},
		{"DefaultPastItsOwnBoundFirst", "allOf/0", ir.SeverityWarning},
		{"DefaultPastItsOwnBoundLast", "allOf/1", ir.SeverityWarning},
	} {
		property := narrowedProperty(t, doc, tc.model)
		wrote := "/components/schemas/" + tc.model + "/" + tc.wrote + "/properties/p"
		assert.Nil(t, property.Default, "%s: the field does not take it", tc.model)
		assert.Contains(t, property.Unmodeled, "openapi:conflicting-redeclaration"+wrote, tc.model)
		assert.Equal(t, []ir.Severity{tc.severity}, diagsAt(diags, "openapi/degraded-construct", wrote), tc.model)
	}
}

// narrowedProperty returns property p of the named component model.
func narrowedProperty(t *testing.T, doc *ir.Document, model string) ir.Property {
	t.Helper()
	irModel, ok := doc.Types[componentID(model)].(*ir.Model)
	require.True(t, ok, "%s is a model", model)
	property, ok := propertyByWire(irModel, "p")
	require.True(t, ok, "%s reconciles to one property", model)
	return property
}

// assertAllOfRefBranchSiblings covers the other entry kind: keywords written
// beside a `$ref` in an allOf entry are a conjunct of the position, as an
// entry of their own would be, so they bind the composition and never the
// shared target's node, and the entry hoists no node of its own. The bare
// entry pins the other half: a `$ref` writing nothing beside itself composes
// straight to the target too.
func assertAllOfRefBranchSiblings(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	annotated, ok := doc.Types[componentID("Annotated")].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, annotated.Base, "the $ref entry still composes as Base")
	assert.Equal(t, componentID("Base"), annotated.Base.Target, "Base names the target")
	assert.NotContains(t, doc.Types, ir.TypeID("type/anonymous/components/schemas/Annotated/allOf/0"),
		"the branch hoists no node")
	assert.Equal(t, "Base as this composition uses it", annotated.Docs.Description)
	require.NotNil(t, annotated.Constraints)
	require.NotNil(t, annotated.Constraints.MinProperties)
	assert.Equal(t, int64(3), *annotated.Constraints.MinProperties)
	entry := unmodeledEntry(t, annotated.Unmodeled, "openapi:x-vendor")
	assert.Equal(t, ir.ReasonVendorExtension, entry.Reason)
	assert.JSONEq(t, `"keepme"`, string(entry.Value))

	assertAllOfRefBranchShapes(t, doc)
	assertAllOfRefBranchUnion(t, doc, diags)
}

// assertAllOfRefBranchUnion pins the third $ref site, an entry's own $ref
// beside a oneOf or a nested allOf (GitHub #406). The keywords beside the $ref
// are conjuncts of the composition, as an inline entry's are: here they share
// no value with Base, so the composition warns that no instance satisfies it,
// still composes Base, and keeps what Base cannot hold, once, under its own
// key, as an inline entry's keyword is kept, which the warning says, the
// entry drawing no info of its own.
func assertAllOfRefBranchUnion(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	t.Helper()
	for name, want := range map[string]struct{ key, raw, at string }{
		"UnionBranch": {"openapi:oneOf", `[{"type":"string"},{"type":"integer"}]`, "/allOf/0"},
	} {
		model := requireModelNode(t, doc, componentID(name))
		require.NotNil(t, model.Base, name)
		assert.Equal(t, componentID("Base"), model.Base.Target, "%s composes Base itself, hoisting no node", name)
		assert.Empty(t, anonymousNodesAt(doc, "/components/schemas/"+name+"/allOf/0"), name)
		entry := unmodeledEntry(t, model.Unmodeled, want.key)
		assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason, name)
		assert.JSONEq(t, want.raw, string(entry.Value), name)
		assert.Len(t, model.Unmodeled, 1, name)
		assert.Contains(t,
			openapitest.DiagMessageAt(t, diags, "openapi/unsatisfiable-schema", ir.SeverityWarning,
				"/components/schemas/"+name), "its allOf/0/oneOf kept verbatim under Unmodeled", name)
		assert.Empty(t, diagsAt(diags, "openapi/degraded-construct", "/components/schemas/"+name+want.at), name)
	}
	// A string nested beside the entry's $ref to an object shares no kind with
	// it: the closed bottom keeps its own type and properties under their plain
	// keys and the entry whole, $ref inside, under its entry key, with the one
	// warning and no report of what has no home.
	nested := requireModelNode(t, doc, componentID("NestedAllOfBranch"))
	assert.Nil(t, nested.Base, "the bottom composes nothing")
	assert.ElementsMatch(t, []string{"openapi:allOf/0", "openapi:properties", "openapi:type"},
		slices.Collect(maps.Keys(nested.Unmodeled)))
	assert.Equal(t, []ir.Severity{ir.SeverityWarning},
		diagsAt(diags, "openapi/unsatisfiable-schema", "/components/schemas/NestedAllOfBranch"))
	for _, d := range diags {
		if strings.HasPrefix(string(d.Provenance.Pointer), "/components/schemas/NestedAllOfBranch") {
			assert.NotContains(t, d.Message, "no home for properties, type")
		}
	}
}

// assertAllOfRefBranchShapes checks the two entry shapes the annotated case
// does not reach: a mixin whose entry writes a note beside its $ref, which is
// the composition's own as any entry's is and hoists no node, and a bare $ref
// that hoists nothing.
func assertAllOfRefBranchShapes(t *testing.T, doc *ir.Document) {
	t.Helper()
	mixed := requireModelNode(t, doc, componentID("Mixed"))
	require.Len(t, mixed.Mixins, 2, "two unqualified refs stay mixins")
	assert.Equal(t, componentID("Base"), mixed.Mixins[0].Target, "the entry writing a note composes its target")
	assert.Equal(t, componentID("Extra"), mixed.Mixins[1].Target)
	assert.Equal(t, "narrowed here", mixed.Docs.Description, "the note is the composition's")
	assert.Empty(t, mixed.Unmodeled)
	assert.Empty(t, anonymousNodesAt(doc, "/components/schemas/Mixed"))

	bare := requireModelNode(t, doc, componentID("Bare"))
	require.NotNil(t, bare.Base)
	assert.Equal(t, componentID("Base"), bare.Base.Target)
	assert.Empty(t, anonymousNodesAt(doc, "/components/schemas/Bare"))
}

// assertParamXMLKeptKeywords pins a parameter schema's xml hints: ir.Parameter
// is the one annotation carrier with no XML field, and the hint says something
// here — a content-style parameter can bind application/xml (GitHub #124). Both
// parameter shapes are covered because they read the schema from different
// places.
func assertParamXMLKeptKeywords(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	operation, ok := operationByName(doc, "findDocs")
	require.True(t, ok)
	require.Len(t, operation.Params, 2)

	tag, ok := openapitest.ParamBySource(operation, "tag")
	require.True(t, ok)
	entry := unmodeledEntry(t, tag.Unmodeled, "openapi:schema/xml")
	assert.Equal(t, ir.ReasonUnimplemented, entry.Reason)
	assert.JSONEq(t, `{"name":"Tag","namespace":"urn:example:docs"}`, string(entry.Value))

	body, ok := openapitest.ParamBySource(operation, "body")
	require.True(t, ok)
	entry = unmodeledEntry(t, body.Unmodeled, "openapi:content/application~1xml/schema/xml")
	assert.Equal(t, ir.ReasonUnimplemented, entry.Reason)
	assert.JSONEq(t, `{"name":"Body","attribute":true}`, string(entry.Value))
	assert.Equal(t, "application/xml", operation.Bindings.HTTP[0].ParamBindings[1].ContentType,
		"the media type the hints are conditioned on is the one the binding records")

	for _, pointer := range []string{
		"/paths/~1docs/get/parameters/0/schema/xml",
		"/paths/~1docs/get/parameters/1/content/application~1xml/schema/xml",
	} {
		assert.Equal(t, []ir.Severity{ir.SeverityInfo},
			diagsAt(diags, "openapi/degraded-construct", pointer))
	}
}

// assertDependentRequired pins dependentRequired as a validation-only keyword.
// The library binds no field for it, which is why it was the one member of that
// family being dropped silently (GitHub #125).
func assertDependentRequired(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	card, ok := doc.Types[componentID("Card")].(*ir.Model)
	require.True(t, ok, "the structural body still lowers")
	assert.Len(t, card.Properties, 2)
	entry := unmodeledEntry(t, card.Unmodeled, "openapi:dependentRequired")
	assert.Equal(t, ir.ReasonValidationOnly, entry.Reason)
	assert.JSONEq(t, `{"number":["cvv"]}`, string(entry.Value))
	assert.Equal(t, []ir.Severity{ir.SeverityInfo},
		diagsAt(diags, "openapi/validation-only-keyword", "/components/schemas/Card"))
}

// assertContentVocabulary pins the 2020-12 content vocabulary: all three
// keywords lower into ir.Encoding — contentEncoding and contentMediaType as
// names, contentSchema as a reference to the type it hoists — and a position
// with no Encoding field at all keeps all three verbatim (GitHub #125,
// GitHub #426).
func assertContentVocabulary(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	thumb, ok := doc.Types[componentID("Thumbnail")].(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, thumb.Encoding)
	assert.Equal(t, "base64", thumb.Encoding.Name)
	assert.Equal(t, "image/png", thumb.Encoding.MediaType)
	assert.Empty(t, thumb.Unmodeled, "a string position lowers both keywords structurally")

	env, ok := doc.Types[componentID("Envelope")].(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, env.Encoding)
	assert.Equal(t, "application/json", env.Encoding.MediaType)
	require.NotNil(t, env.Encoding.Schema, "contentSchema has a home on ir.Encoding")
	assert.Empty(t, env.Unmodeled, "so it is lowered, never also kept raw")
	decoded, ok := doc.Types[env.Encoding.Schema.Target].(*ir.Model)
	require.True(t, ok, "and it reaches the registry as a type rather than a blob")
	require.Len(t, decoded.Properties, 1)
	assert.Equal(t, "id", decoded.Properties[0].WireName)

	bag, ok := doc.Types[componentID("Bag")].(*ir.Model)
	require.True(t, ok)
	for _, key := range []string{"openapi:contentEncoding", "openapi:contentMediaType", "openapi:contentSchema"} {
		assert.Equal(t, ir.ReasonUnimplemented, unmodeledEntry(t, bag.Unmodeled, key).Reason,
			"an object has no Encoding field, so %s is kept", key)
	}

	// The outside $ref reaches the contentSchema position first, and what is
	// under it is still spelled from the declaration: the order-invariance oracle
	// is what proves the two orders agree, and this is what says which spelling
	// won (docs/ir/models.md#composition-beside-a-union).
	feed, ok := doc.Types[componentID("Feed")].(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, feed.Encoding)
	require.NotNil(t, feed.Encoding.Schema)
	const contentItem = ir.TypeID("type/anonymous/components/schemas/Feed/contentSchema/items")
	item, ok := doc.Types[contentItem]
	require.True(t, ok, "the decoded array's item is hoisted at its own pointer")
	assert.Equal(t, "feed_content_item", item.Common().Name.Hint,
		"named from the enclosing declaration, not from the segment the reference offered")
}

// assertDialectKeywords pins the JSON Schema resource and dialect keywords as out
// of scope rather than a gap: the IR identifies types by pointer-derived ID and
// describes one API surface, so it has no axis for these and none is coming.
func assertDialectKeywords(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	res, ok := doc.Types[componentID("Resource")].(*ir.Model)
	require.True(t, ok)
	for _, keyword := range []string{"$id", "$schema", "$vocabulary"} {
		entry := unmodeledEntry(t, res.Unmodeled, "openapi:"+keyword)
		assert.Equal(t, ir.ReasonOutOfScope, entry.Reason)
		assert.Equal(t, []ir.Severity{ir.SeverityInfo},
			diagsAt(diags, "openapi/degraded-construct", "/components/schemas/Resource/"+keyword))
	}
	declared := unmodeledEntry(t, res.Unmodeled, "openapi:$id")
	assert.JSONEq(t, `"https://example.com/schemas/resource"`, string(declared.Value))
	for id := range doc.Types {
		assert.NotContains(t, string(id), "example.com",
			"$id is kept, and read only to resolve references: no type is keyed by the identity it declares")
	}
}

// assertSchemaDialects pins the dialect each schema is read in
// (docs/compilers/openapi.md#dialect-keywords): the document's
// jsonSchemaDialect, draft 4, where a schema names none, so a boolean bound
// modifies the bound beside it; a root's own `$schema` over it, its subschemas
// read alike, with or without the empty fragment; a resource an $id embeds
// naming its own; and a dialect the table has no rows for read as 3.1's own,
// with a warning at the `$schema` naming it.
func assertSchemaDialects(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	scalar := func(name string) *ir.Constraints {
		scalar, ok := doc.Types[componentID(name)].(*ir.Scalar)
		require.True(t, ok, name)
		require.NotNil(t, scalar.Constraints, name)
		return scalar.Constraints
	}
	positive := scalar("Positive")
	assert.Nil(t, positive.Min, "the boolean moved the bound beside it")
	assert.Equal(t, ir.DecimalLiteral("0"), *positive.ExclusiveMin)
	assert.Equal(t, ir.DecimalLiteral("10"), *scalar("Bounded").ExclusiveMax)
	assert.Equal(t, ir.DecimalLiteral("1"), *scalar("Custom").ExclusiveMin)

	legacy, ok := doc.Types[componentID("Legacy")].(*ir.Model)
	require.True(t, ok)
	require.Len(t, legacy.Properties, 1)
	count := legacy.Properties[0].Constraints
	require.NotNil(t, count)
	assert.Nil(t, count.Max)
	assert.Equal(t, ir.DecimalLiteral("100"), *count.ExclusiveMax)

	embedding, ok := doc.Types[componentID("Embedding")].(*ir.Model)
	require.True(t, ok)
	require.Len(t, embedding.Properties, 1)
	inner := embedding.Properties[0].Constraints
	require.NotNil(t, inner)
	assert.Equal(t, ir.DecimalLiteral("3"), *inner.ExclusiveMin, "2020-12's bound, inside a document defaulting to draft 4")

	assert.Equal(t, []ir.Severity{ir.SeverityWarning},
		diagsAt(diags, "openapi/unsupported-schema-dialect", "/components/schemas/Custom/$schema"))
	var unread int
	for _, diagnostic := range diags {
		assert.NotEqual(t, ir.SeverityError, diagnostic.Severity, diagnostic.Message)
		if diagnostic.Code == "openapi/unsupported-schema-dialect" {
			unread++
		}
	}
	assert.Equal(t, 1, unread, "draft 4 and 2020-12 are read")
}

// assertSchemaDrafts pins what the JSON Schema drafts before 2020-12 spell
// otherwise, each read in the draft its schema names
// (docs/compilers/openapi.md#dialect-keywords): a list of items as a tuple
// whose rest is additionalItems (#tuples), as an array's items too, which
// the parser reads as false (#whole-schema-fallbacks), draft 6's dependencies kept as
// validation-only (#validation-only), a keyword beside draft 7's $ref warned of
// and 2019-09's applied silently (#later-version-construct), and draft 4's `id`
// naming a resource whose fragment ids a $ref reads, bar one beside that $ref,
// which draft 4 ignores (#references).
func assertSchemaDrafts(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	tuple := func(name string) *ir.Tuple {
		tp, ok := doc.Types[componentID(name)].(*ir.Tuple)
		require.True(t, ok, "%s lowers to a tuple", name)
		return tp
	}
	pair := tuple("Pair")
	require.Len(t, pair.ElementTypes, 2)
	assert.Equal(t, componentID("Count"), pair.ElementTypes[1].Target, "an entry's $ref is bound")
	assert.Nil(t, pair.Rest, "additionalItems: false admits nothing past them")
	pairs, ok := doc.Types[componentID("Pairs")].(*ir.List)
	require.True(t, ok)
	nested, ok := doc.Types[pairs.ElementType.Target].(*ir.Tuple)
	require.True(t, ok, "a tuple as an array's items, which the parser reads as false")
	assert.Len(t, nested.ElementTypes, 2)
	open := tuple("Open")
	require.Len(t, open.ElementTypes, 1)
	require.NotNil(t, open.Rest, "additionalItems is the rest")
	rest, ok := doc.Types[open.Rest.Target].(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, rest.Constraints)
	assert.Equal(t, ir.DecimalLiteral("0"), *rest.Constraints.ExclusiveMin, "draft 7's exclusive bound is a number")

	paired, ok := doc.Types[componentID("Paired")].(*ir.Model)
	require.True(t, ok)
	assert.Equal(t, ir.ReasonValidationOnly, paired.Unmodeled["openapi:dependencies"].Reason)

	assert.Equal(t, []ir.Severity{ir.SeverityWarning},
		diagsAt(diags, "openapi/later-version-construct", "/components/schemas/Labelled/description"))
	assert.Empty(t, diagsAt(diags, "openapi/later-version-construct", "/components/schemas/Applied/description"))

	named, ok := doc.Types[componentID("Named")].(*ir.Model)
	require.True(t, ok)
	require.Len(t, named.Properties, 2)
	for _, property := range named.Properties {
		assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/Named/definitions/Leaf"), property.Type.Target,
			"#leaf names the definition draft 4's id declares it at, an id beside the $ref aside")
	}
	for _, diagnostic := range diags {
		assert.NotEqual(t, ir.SeverityError, diagnostic.Severity, diagnostic.Message)
	}
}

// assertSchemaIdentifiers pins a $ref naming a schema by an identifier, as JSON
// Schema 2020-12 §8.2 reads one (docs/compilers/openapi.md#references): a plain
// name a $anchor or a $dynamicAnchor declares, every schema under no $id being
// in the document's resource; a URI an $id declares, and one relative to the
// $id above the $ref; and, under an $id, a pointer read from the resource's
// root, "#" naming the schema writing it.
func assertSchemaIdentifiers(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	for _, diagnostic := range diags {
		assert.NotEqual(t, ir.SeverityError, diagnostic.Severity, "every identifier resolves: %s", diagnostic.Message)
	}
	for model, properties := range map[string]map[string]ir.TypeID{
		"Pet": {"owner": componentID("Person"), "tag": componentID("Tag"), "address": componentID("Address")},
		"Address": {"country": componentID("Country"), "next": componentID("Address"),
			"zip": ids.DocNamespace{}.ForPointer("/components/schemas/Address/$defs/zip")},
	} {
		irModel, ok := doc.Types[componentID(model)].(*ir.Model)
		require.True(t, ok, model)
		for wire, want := range properties {
			property, ok := propertyByWire(irModel, wire)
			require.True(t, ok, "%s.%s", model, wire)
			assert.Equal(t, want, property.Type.Target, "%s.%s", model, wire)
		}
	}
	zip, ok := doc.Types[ids.DocNamespace{}.ForPointer("/components/schemas/Address/$defs/zip")].(*ir.Scalar)
	require.True(t, ok, "the definition a pointer under the $id names lowers where it is written")
	require.NotNil(t, zip.Constraints)
	assert.Equal(t, "^[0-9]{5}$", zip.Constraints.Pattern)
}

// assertDynamicRef pins both halves of $dynamicRef lowering (GitHub #125). A name
// declared exactly once in the reference's resource has one possible target
// whatever path evaluation took, so it expands, under $defs or under an $id as
// on a component, and so does 2019-09's $recursiveRef to its resource's root;
// anything else is irreducible and the reference is kept verbatim beside
// whatever did lower.
//
// The escaped spelling is here because the fragment is URI text: RFC 3986 §2.3
// makes '%2D' and '-' one character, so it must reach the same anchor the plain
// spelling would (GitHub #233).
func assertDynamicRef(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	tree, ok := doc.Types[componentID("Tree")].(*ir.Model)
	require.True(t, ok)

	child, ok := propertyByWire(tree, "child")
	require.True(t, ok)
	assert.Equal(t, componentID("Node"), child.Type.Target,
		"the single matching $dynamicAnchor is the property's type")
	assert.Empty(t, child.Unmodeled, "an expanded reference must not also be preserved")
	assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, "openapi/dynamic-ref-expanded",
		"/components/schemas/Tree/properties/child/$dynamicRef"))

	escaped, ok := propertyByWire(tree, "escaped")
	require.True(t, ok)
	assert.Equal(t, componentID("Leaf"), escaped.Type.Target,
		"a percent-encoded fragment names the anchor its decoded spelling names")
	assert.Empty(t, escaped.Unmodeled, "an expanded reference must not also be preserved")
	assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, "openapi/dynamic-ref-expanded",
		"/components/schemas/Tree/properties/escaped/$dynamicRef"))

	ghost, ok := propertyByWire(tree, "ghost")
	require.True(t, ok)
	entry := unmodeledEntry(t, ghost.Unmodeled, "openapi:$dynamicRef")
	assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
	assert.JSONEq(t, `"#twice"`, string(entry.Value))
	assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, "openapi/degraded-construct",
		"/components/schemas/Tree/properties/ghost/$dynamicRef"))

	static, ok := propertyByWire(tree, "static")
	require.True(t, ok)
	assert.Equal(t, componentID("Leaf"), static.Type.Target, "a $dynamicRef naming no anchor is the $ref it spells")
	assert.Empty(t, static.Unmodeled)
	for _, diagnostic := range diags {
		assert.NotContains(t, string(diagnostic.Provenance.Pointer), "/properties/static", "and reports nothing: %+v", diagnostic)
	}

	deep, ok := propertyByWire(tree, "deep")
	require.True(t, ok)
	assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/Holder/$defs/Deep"), deep.Type.Target,
		"an anchor below a component expands to the type a $ref there names")

	linked, ok := doc.Types[componentID("Linked")].(*ir.Model)
	require.True(t, ok)
	next, ok := propertyByWire(linked, "next")
	require.True(t, ok)
	assert.Equal(t, componentID("Linked"), next.Type.Target, "one resource holds both ends")

	children, ok := doc.Types[ir.TypeID("type/anonymous/components/schemas/Recursive/properties/children")].(*ir.List)
	require.True(t, ok)
	assert.Equal(t, componentID("Recursive"), children.ElementType.Target,
		"a $recursiveRef names its resource's root, as a $ref there would, with no alias between")
	assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, "openapi/dynamic-ref-expanded",
		"/components/schemas/Recursive/properties/children/items/$recursiveRef"))

	assertDynamicRefAcrossAnEmptyName(t, doc, diags)
}

// assertDynamicRefAcrossAnEmptyName pins the reference naming the anchor
// declared beside an $id on the component schema keyed "". Its pointer,
// /components/schemas/, ends in an empty reference token, and a walk that
// drops that token reads the components/schemas map instead, which declares no
// $id, so the resource boundary disappears and the reference expands across it
// (GitHub #302). It lives in the corpus because the oracles run here, and none
// drove this construct until a committed spec combined an empty component name
// with $id and $dynamicRef.
func assertDynamicRefAcrossAnEmptyName(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	t.Helper()
	tree, ok := doc.Types[componentID("Tree")].(*ir.Model)
	require.True(t, ok)
	boundary, ok := propertyByWire(tree, "boundary")
	require.True(t, ok)

	entry := unmodeledEntry(t, boundary.Unmodeled, "openapi:$dynamicRef")
	assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
	assert.JSONEq(t, `"https://example.com/empty#edge"`, string(entry.Value),
		"the reference is kept verbatim rather than expanded across the $id")
	assert.Equal(t, ir.TypeID("type/primitive/any"), boundary.Type.Target,
		`an expansion would have made the "" schema's own node the property's type instead`)
	kept := byCode(diags, "openapi/degraded-construct")
	assert.True(t, slices.ContainsFunc(kept, func(diagnostic ir.Diagnostic) bool {
		return diagnostic.Provenance.Pointer == "/components/schemas/Tree/properties/boundary/$dynamicRef" &&
			strings.Contains(diagnostic.Message, "puts the two in different schema resources")
	}), "%+v", kept)
}

// assertInlineKeptKeywords pins the other half of the rule
// docs/compilers/openapi.md#use-bound-annotations: a keyword that binds a *use*
// of a type reaches referencing properties, and an inline position that owns a
// node has no referencing property at all, so what a declaration there wrote
// would otherwise be lost (GitHub #138).
//
// The carrier case is asserted too, because it is what stops the fix from
// double-recording: a property lands all three in its own fields, so neither it
// nor the node its own shape owns may keep them.
func assertInlineKeptKeywords(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	operation, ok := operationByName(doc, "getThing")
	require.True(t, ok)
	bodyID := openapitest.BodyTarget(t, operation.Responses[0].Payload)
	body, ok := doc.Types[bodyID]
	require.True(t, ok, "the response body owns a node")
	assertKeptKeywords(t, body.Common().Unmodeled, map[string]string{
		"openapi:default": `"x"`, "openapi:readOnly": `true`,
	})

	batch, ok := doc.Types[componentID("Batch")].(*ir.List)
	require.True(t, ok)
	element, ok := doc.Types[batch.ElementType.Target]
	require.True(t, ok, "the annotated element owns a node")
	assertKeptKeywords(t, element.Common().Unmodeled, map[string]string{
		"openapi:default": `7`, "openapi:writeOnly": `true`,
	})

	carried, ok := doc.Types[componentID("Carried")].(*ir.Model)
	require.True(t, ok)
	property, ok := propertyByWire(carried, "p")
	require.True(t, ok)
	require.NotNil(t, property.Default)
	require.Len(t, property.Default.List, 1)
	assert.Equal(t, ir.DecimalLiteral("3"), property.Default.List[0].Number,
		"a carrier lands the default in its own field")
	assert.Equal(t, []ir.Lifecycle{ir.LifecycleRead, ir.LifecycleDelete, ir.LifecycleQuery},
		property.Visibility.Only)
	assert.Empty(t, property.Unmodeled, "a carrier keeps no keyword for what it already holds")

	// The carrier's array shape interns a node at the property's own pointer,
	// which is where a recorder that stopped distinguishing the two homes would
	// put them.
	pNode, ok := doc.Types[property.Type.Target].(*ir.List)
	require.True(t, ok, "the carrier's array shape owns a node")
	assert.Empty(t, pNode.Unmodeled, "nor on the node that shape owns")
}

// assertKeptKeywords requires unmodeled to hold exactly the given keys, each under
// ReasonUnimplemented with the given JSON value.
func assertKeptKeywords(t *testing.T, unmodeled ir.Unmodeled, want map[string]string) {
	t.Helper()
	assert.Len(t, unmodeled, len(want))
	for key, value := range want {
		entry := unmodeledEntry(t, unmodeled, key)
		assert.Equal(t, ir.ReasonUnimplemented, entry.Reason)
		assert.JSONEq(t, value, string(entry.Value))
	}
}

// assertResponseLinks pins how a response's links lower
// (docs/compilers/openapi.md#links): onto a success response, an error case and
// a default alike, in source order; each kind of value at the parameter,
// member or header it reads; a $ref'd link at its declaration; the server a
// link names registered; and a link no ir.LinkValue spells kept verbatim,
// whole, with an info. Every link is declared before the operation it leads
// to.
func assertResponseLinks(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	create, get, replace, audit := linkOperation(t, doc, "createOrder"), linkOperation(t, doc, "getOrder"),
		linkOperation(t, doc, "replaceOrder"), linkOperation(t, doc, "audit")
	require.Len(t, create.Responses, 1)
	byName := map[string]ir.OperationLink{}
	order := make([]string, 0, len(create.Responses[0].Links))
	for _, operationLink := range create.Responses[0].Links {
		byName[operationLink.Name.Source] = operationLink
		order = append(order, operationLink.Name.Source)
	}
	assert.Equal(t, []string{"GetOrder", "ByLocation", "Replace", "ByCustomer", "Audit"}, order,
		"in source order, the link kept verbatim left out")

	orderID := linkParam(t, get, "orderId")
	assertLink(t, byName["GetOrder"], get.ID, []ir.LinkParam{
		{Param: orderID, Value: responseMembers("Order/properties/id")},
		{Param: linkParam(t, get, "verbose"), Value: ir.LinkValue{Kind: ir.LinkConstant, Constant: &ir.Value{Kind: ir.ValueBool, Bool: true}}},
		{Param: linkParam(t, get, "X-Request-Id"), Value: requestParam(linkParam(t, create, "X-Request-Id"))},
	}, nil)
	assert.Equal(t, "The order just created.", byName["GetOrder"].Docs.Description)
	assert.Contains(t, byName["GetOrder"].Unmodeled, "openapi:x-follow", "an extension on the link stays on it")

	location := create.Responses[0].Headers[0].ID
	assertLink(t, byName["ByLocation"], get.ID, []ir.LinkParam{
		{Param: orderID, Value: ir.LinkValue{Kind: ir.LinkResponse, Response: &ir.PropertyPath{Location: "header", Segments: []ir.PropertyID{location}}}},
	}, nil)
	assert.Equal(t, jsontext.Pointer("/components/links/ByLocation"), byName["ByLocation"].Provenance.Pointer)

	wholeRequest := ir.LinkValue{Kind: ir.LinkRequest, Request: &ir.InputPath{}}
	assertLink(t, byName["Replace"], replace.ID, []ir.LinkParam{
		{Param: linkParam(t, replace, "orderId"), Value: responseMembers("Order/properties/id")},
	}, &wholeRequest)
	require.NotNil(t, byName["Replace"].Server, "the server the link names")
	assert.Equal(t, "https://write.example.com", doc.Servers[*byName["Replace"].Server].URLTemplate)

	assertLink(t, byName["ByCustomer"], get.ID, []ir.LinkParam{{Param: orderID, Value: ir.LinkValue{
		Kind: ir.LinkRequest, Request: &ir.InputPath{Segments: []ir.PropertyID{
			componentProperty("OrderInput/properties/customer"), componentProperty("Customer/properties/id"),
		}},
	}}}, nil)
	assertLink(t, byName["Audit"], audit.ID, []ir.LinkParam{
		{Param: linkParam(t, audit, "status"), Value: ir.LinkValue{Kind: ir.LinkStatus}},
		{Param: linkParam(t, audit, "method"), Value: ir.LinkValue{Kind: ir.LinkMethod}},
	}, &ir.LinkValue{Kind: ir.LinkURL})

	kept := unmodeledEntry(t, create.Responses[0].Unmodeled, "openapi:links/ByTag")
	assert.Equal(t, ir.ReasonUnimplemented, kept.Reason)
	assert.JSONEq(t, `{"operationId":"getOrder","parameters":{"orderId":"$response.body#/tags/0"}}`, string(kept.Value))
	assert.Equal(t, []ir.Severity{ir.SeverityInfo},
		diagsAt(diags, "openapi/unmodeled-link-expression", "/paths/~1orders/post/responses/201/links/ByTag"))

	require.Len(t, create.Errors, 1)
	require.Len(t, create.Errors[0].Links, 1, "an error response's links lower by the same rule")
	assertLink(t, create.Errors[0].Links[0], get.ID, []ir.LinkParam{
		{Param: orderID, Value: responseMembers("Conflict/properties/existingId")},
	}, nil)
	require.NotNil(t, create.Default)
	require.Len(t, create.Default.Links, 1, "so do the default's")
	assertLink(t, create.Default.Links[0], create.ID, nil, &wholeRequest)
}

// linkOperation returns the operation named name.
func linkOperation(t *testing.T, doc *ir.Document, name string) ir.Operation {
	t.Helper()
	operation, ok := operationByName(doc, name)
	require.True(t, ok, "the document declares %s", name)
	return operation
}

// linkParam returns the ID of operation's parameter named name.
func linkParam(t *testing.T, operation ir.Operation, name string) ir.ParameterID {
	t.Helper()
	for _, parameter := range operation.Params {
		if parameter.Name.Source == name {
			return parameter.ID
		}
	}
	require.Failf(t, "no parameter", "%s declares no parameter %q", operation.ID, name)
	return ""
}

// componentProperty is the ID of the property a component schema declares at
// the path under components/schemas.
func componentProperty(path string) ir.PropertyID {
	return ir.PropertyID("property/openapi/components/schemas/" + path)
}

// responseMembers is a link value reading the response body's member at the
// component property path.
func responseMembers(path string) ir.LinkValue {
	return ir.LinkValue{Kind: ir.LinkResponse, Response: &ir.PropertyPath{Segments: []ir.PropertyID{componentProperty(path)}}}
}

// requestParam is a link value reading the request's parameter id.
func requestParam(id ir.ParameterID) ir.LinkValue {
	return ir.LinkValue{Kind: ir.LinkRequest, Request: &ir.InputPath{Param: &id}}
}

// assertLink holds link to its target, parameters and body.
func assertLink(t *testing.T, link ir.OperationLink, target ir.OperationID, params []ir.LinkParam, body *ir.LinkValue) {
	t.Helper()
	assert.Equal(t, target, link.Operation, "link %s leads to its target", link.Name.Source)
	assert.Equal(t, params, link.Params, "link %s passes its parameters", link.Name.Source)
	assert.Equal(t, body, link.Body, "link %s passes its body", link.Name.Source)
}

// assertCoDeclaredKeywords pins the keywords a schema writes that compete for
// one position (GitHub #35).
//
// The dispatch picks one of them and the rest were dropped outright — a whole
// relationship to a Base, or half a union, gone with no Unmodeled entry and no
// diagnostic at all. Every case here asserts the same three things: the picked
// keyword still lowers, the ones passed over are kept verbatim under
// ReasonDegradedLowering, and the position says so.
func assertCoDeclaredKeywords(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	base := `"#/components/schemas/Base"`
	enum, ok := doc.Types[componentID("NarrowedEnum")].(*ir.Enum)
	require.True(t, ok, "the enum is the value")
	assertKeptRaw(t, enum.Unmodeled, "openapi:$ref", base)

	lit, ok := doc.Types[componentID("NarrowedConst")].(*ir.Literal)
	require.True(t, ok, "const outranks the composition beside it")
	assertKeptRaw(t, lit.Unmodeled, "openapi:$ref", base)

	within, ok := doc.Types[componentID("ConstWithinEnum")].(*ir.Literal)
	require.True(t, ok, "const is the narrower of the two")
	assertKeptRaw(t, within.Unmodeled, "openapi:enum", `["a","b"]`)

	anyOf := `[{"type":"number"},{"type":"boolean"}]`
	both, ok := doc.Types[componentID("BothCombinators")].(*ir.Union)
	require.True(t, ok, "oneOf becomes the union")
	require.Len(t, both.Variants, 1, "a variant per oneOf branch sharing a value with the anyOf")
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveInteger), both.Variants[0].Type.Target)
	assertKeptRaw(t, both.Unmodeled, "openapi:anyOf", anyOf)
	assertKeptRaw(t, both.Unmodeled, "openapi:oneOf", `[{"type":"string"},{"type":"integer"}]`)
	assert.Equal(t, []ir.Severity{ir.SeverityWarning},
		diagsAt(diags, "openapi/unsatisfiable-schema", "/components/schemas/BothCombinators/oneOf"),
		"BothCombinators warns of its string branch at the oneOf")

	// No branch of the oneOf shares a value with the anyOf, so the position
	// is the top type, keeping both unions.
	nullable := doc.Types[componentID("NullableWithCombinators")]
	require.NotNil(t, nullable)
	assertKeptRaw(t, nullable.Common().Unmodeled, "openapi:anyOf", anyOf)
	assertKeptRaw(t, nullable.Common().Unmodeled, "openapi:oneOf", `[{"type":"string"},{"type":"null"}]`)

	for _, at := range []string{
		"NarrowedEnum/allOf/0", "NarrowedConst/allOf/0", "ConstWithinEnum", "BothCombinators",
	} {
		assert.Equal(t, []ir.Severity{ir.SeverityInfo},
			diagsAt(diags, "openapi/degraded-construct", "/components/schemas/"+at),
			"%s announces the keyword it passed over", at)
	}
	// No string or null is a number or a boolean, so no instance satisfies the
	// two unions together, which the position's one warning says, with what it
	// keeps of them, and no announcement beside it.
	assert.Empty(t, diagsAt(diags, "openapi/degraded-construct", "/components/schemas/NullableWithCombinators"),
		"NullableWithCombinators's warning says what it keeps")
	assert.Equal(t, []ir.Severity{ir.SeverityWarning},
		diagsAt(diags, "openapi/unsatisfiable-schema", "/components/schemas/NullableWithCombinators"),
		"NullableWithCombinators says its unions share no value")
}

// assertKeptRaw requires unmodeled to hold key under ReasonDegradedLowering
// with the given JSON payload.
func assertKeptRaw(t *testing.T, unmodeled ir.Unmodeled, key, want string) {
	t.Helper()
	entry := unmodeledEntry(t, unmodeled, key)
	assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
	assert.JSONEq(t, want, string(entry.Value))
}

// assertNullOnlyUnion covers a oneOf/anyOf whose only branches admit null
// alone: one branch, two, either combinator, the other spellings of the null,
// and both combinators declared at once with the chosen one null-only. With no
// other branch to collapse onto, buildUnion would strip every branch and intern
// a Union with no variants, which irverify rejects as ir/union-no-variants
// (GitHub #416). Such a set admits only null, as `{type: null}` does, so it
// lowers the same way: an Enum with no member behind a nullable reference, the
// combinators kept verbatim because the Enum has no field for them.
func assertNullOnlyUnion(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	cases := []struct {
		name string
		key  string
		raw  string
	}{
		{"AnyOfNull", "openapi:anyOf", `[{"type":"null"}]`},
		{"OneOfNull", "openapi:oneOf", `[{"type":"null"}]`},
		{"AnyOfTwoNull", "openapi:anyOf", `[{"type":"null"},{"type":"null"}]`},
		{"OtherSpellings", "openapi:oneOf", `[{"enum":[null]},{"const":null}]`},
	}
	for _, tc := range cases {
		enum := assertNullOnlyEnum(t, doc, tc.name)
		assertKeptRaw(t, enum.Unmodeled, tc.key, tc.raw)
		assert.Equal(t, []ir.Severity{ir.SeverityInfo},
			diagsAt(diags, "openapi/degraded-construct", "/components/schemas/"+tc.name),
			"%s announces the degraded lowering", tc.name)
	}

	// BothNull declares oneOf and anyOf at once, each with its own null-only
	// branch. loweredKeyword chooses oneOf, so lowerNullOnlyUnion is reached
	// the same way as the single-combinator cases above, but buildUnion is
	// never called at all here — which is what sidesteps
	// keepUnusedCombinatorReports, the union path's usual way of keeping a
	// passed-over combinator. Both keywords must therefore come from
	// keepBranchSets's own loop over both, not from that mechanism.
	both := assertNullOnlyEnum(t, doc, "BothNull")
	assertKeptRaw(t, both.Unmodeled, "openapi:oneOf", `[{"type":"null"}]`)
	assertKeptRaw(t, both.Unmodeled, "openapi:anyOf", `[{"type":"null"}]`)
	assert.Equal(t, []ir.Severity{ir.SeverityInfo},
		diagsAt(diags, "openapi/degraded-construct", "/components/schemas/BothNull"),
		"BothNull announces the degraded lowering once, for both kept keywords")

	holder, ok := doc.Types[componentID("Holder")].(*ir.Model)
	require.True(t, ok)
	require.Len(t, holder.Properties, len(cases)+1)
	for _, property := range holder.Properties {
		assert.True(t, property.Type.Nullable, "%s: the null-only branch set lifts onto the reference", property.WireName)
	}
}

// assertNullOnlyEnum requires doc.Types[name] to be the Enum with no member a
// null-only union, and a bare `{type: null}` schema at the same position, both
// lower to (docs/compilers/openapi.md#null-alone).
func assertNullOnlyEnum(t *testing.T, doc *ir.Document, name string) *ir.Enum {
	t.Helper()
	enum, ok := doc.Types[componentID(name)].(*ir.Enum)
	require.True(t, ok, "%s lowers to an Enum, the node a bare `{type: null}` schema at this "+
		"position would, got %T", name, doc.Types[componentID(name)])
	assert.Empty(t, enum.Members, "%s holds no value but the null its references admit", name)
	assert.True(t, enum.Closed, name)
	return enum
}

// assertCoDeclaredSchemaContent covers the choice at the other pair of
// positions: a parameter and a header may state their type as `schema` or as
// `content`, and OpenAPI forbids both. `content` is chosen at both — it names a
// media type the IR models, which the schema spelling has none of — and the
// passed-over schema is kept verbatim rather than dropped, which is what the
// two positions each did in silence, in opposite directions (GitHub #320).
func assertCoDeclaredSchemaContent(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	operation, ok := operationByName(doc, "getX")
	require.True(t, ok)
	require.Len(t, operation.Bindings.HTTP, 1)
	binding := indexByParam(operation.Bindings.HTTP[0].ParamBindings)

	base := "/paths/~1x/get/parameters/"
	for i, name := range []string{"p", "q"} {
		param, found := openapitest.ParamBySource(operation, name)
		require.True(t, found, "parameter %s", name)
		assert.Equal(t, ir.TypeID("type/primitive/string"), param.Type.Target,
			"parameter %s takes its type from the chosen content entry, not from the schema", name)
		assert.Equal(t, "application/json", binding[name].ContentType,
			"and the media type that entry names reaches the binding")
		assertKeptRaw(t, param.Unmodeled, "openapi:schema", `{"type":"integer"}`)
		assert.Equal(t, []ir.Severity{ir.SeverityWarning},
			diagsAt(diags, "openapi/degraded-construct", fmt.Sprintf("%s%d/schema", base, i)),
			"parameter %s announces the spelling it passed over, at that spelling's own node", name)
	}

	require.Len(t, operation.Responses, 1)
	header, ok := headerByWire(operation.Responses[0].Headers, "X-H")
	require.True(t, ok)
	assert.Equal(t, ir.TypeID("type/primitive/string"), header.Type.Target,
		"the header chooses content too: one order, not one per position")
	require.NotNil(t, header.Encoding)
	assert.Equal(t, "application/json", header.Encoding.MediaType)
	assertKeptRaw(t, header.Unmodeled, "openapi:schema", `{"type":"integer"}`)
	assert.Equal(t, []ir.Severity{ir.SeverityWarning},
		diagsAt(diags, "openapi/degraded-construct", "/paths/~1x/get/responses/200/headers/X-H/schema"))
}

// assertContentSeveralEntries pins how a parameter and a header holding several
// content entries lower: each chooses the lowest key, though the spec declares
// it last, keeps every other entry whole on the Document under its own
// coordinate, and names them in one warning at the map, sorted.
func assertContentSeveralEntries(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	operation, ok := operationByName(doc, "getX")
	require.True(t, ok)
	require.Len(t, operation.Bindings.HTTP, 1)

	param, found := openapitest.ParamBySource(operation, "p")
	require.True(t, found)
	assert.Equal(t, ir.TypeID("type/primitive/integer"), param.Type.Target)
	assert.Equal(t, "application/json", indexByParam(operation.Bindings.HTTP[0].ParamBindings)["p"].ContentType)
	assert.Empty(t, param.Unmodeled, "a passed-over entry is the document's")

	require.Len(t, operation.Responses, 1)
	header, ok := headerByWire(operation.Responses[0].Headers, "X-H")
	require.True(t, ok)
	assert.Equal(t, ir.TypeID("type/primitive/integer"), header.Type.Target)
	require.NotNil(t, header.Encoding)
	assert.Equal(t, "application/json", header.Encoding.MediaType)
	assert.Empty(t, header.Unmodeled, "a passed-over entry is the document's")

	const (
		paramMap  = "/paths/~1x/get/parameters/0/content"
		headerMap = "/paths/~1x/get/responses/200/headers/X-H/content"
	)
	assert.Len(t, doc.Unmodeled, 3)
	assertKeptRaw(t, doc.Unmodeled, "openapi:"+paramMap+"/text~1plain", `{"schema":{"type":"string"},"example":"hi"}`)
	assertKeptRaw(t, doc.Unmodeled, "openapi:"+headerMap+"/application~1xml", `{"schema":{"type":"boolean"}}`)
	assertKeptRaw(t, doc.Unmodeled, "openapi:"+headerMap+"/text~1plain", `{"schema":{"type":"string"}}`)

	for _, at := range []string{paramMap, headerMap} {
		assert.Equal(t, []ir.Severity{ir.SeverityWarning}, diagsAt(diags, "openapi/degraded-construct", at), at)
	}
}

// indexByParam indexes HTTP parameter bindings by wire name, the name of the
// logical parameter each one binds.
func indexByParam(bindings []ir.HTTPParamBinding) map[string]ir.HTTPParamBinding {
	out := make(map[string]ir.HTTPParamBinding, len(bindings))
	for _, b := range bindings {
		out[b.WireName] = b
	}
	return out
}

// assertMergeDepthBound holds a schema merging through `<<` past the levels the
// reader expands to what docs/compilers/openapi.md#references says: read from
// the keys within the bound alone, a keyword only the far end of the chain
// writes neither lowered nor kept, and one a source past the bound outranks
// (the description both ends write) not read from the nearer source. Each
// schema draws one warning at its own pointer, and the document one more.
func assertMergeDepthBound(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	const code = "openapi/degraded-construct"
	for _, name := range []string{"Str", "Int", "Arr", "Obj", "Doc", "Enum", "Log", "Disc"} {
		// Log's oneOf, an integer branch of which shares no kind with its
		// string body, is kept by the body's node with an info of its own.
		warnings := slices.DeleteFunc(diagsAt(diags, code, "/components/schemas/"+name), func(severity ir.Severity) bool {
			return severity != ir.SeverityWarning
		})
		assert.Equal(t, []ir.Severity{ir.SeverityWarning}, warnings, "%s: one warning, at the schema", name)
	}
	assert.Len(t, diagsAt(diags, code, ""), 1, "the document's own warning names no position")

	// Str's bytes are written as base64, whose text its bounds bind, so the
	// Scalar keeps them verbatim as written (docs/ir/constraints.md#constraints).
	stringType, ok := typeByName(doc, "Str").(*ir.Scalar)
	require.True(t, ok)
	assert.Nil(t, stringType.Constraints)
	for keyword, want := range map[string]string{"minLength": "1", "maxLength": "9", "pattern": `"^a"`} {
		kept := unmodeledEntry(t, stringType.Unmodeled, "openapi:"+keyword)
		assert.Equal(t, ir.RawValue(want), kept.Value, "a keyword merged in within the bound is read as written")
		assert.Equal(t, ir.ReasonUnimplemented, kept.Reason, keyword)
	}

	literal, ok := typeByName(doc, "Doc").(*ir.Literal)
	require.True(t, ok)
	assert.Equal(t, "T", literal.Docs.Summary, "a title merged in within the bound is read")
	assert.Empty(t, literal.Docs.Description, "a description the far end writes too outranks the near one, and neither is read")

	obj, ok := typeByName(doc, "Obj").(*ir.Model)
	require.True(t, ok)
	assert.Len(t, obj.Properties, 2, "each property merged in is read")

	// The root keeps the anchors' own extensions, the far end's description
	// among them; no type holds it.
	data, err := json.Marshal(doc.Types)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "past the bound", "what only the far end of the chain writes is in no type")
	assertNoErrorDiags(t, diags)
}

// assertYAMLMergeKeys pins that every reader of the source reads a mapping as
// the parser does (GitHub #1089): a field, a stray key or a keyword merged in
// through `<<` is kept and announced as a written one is, by each kind of
// reader that keeps one (GitHub #384, #395), an extension keeps a key YAML
// types as a number or a boolean as its text (GitHub #617), a plain number
// past float64's range stays a number (GitHub #783), and an example's members
// come in the parser's order. The spec writes no alias, so the order oracle
// can permute it; alias keys are the readers' own tests'.
func assertYAMLMergeKeys(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	operation, ok := operationByName(doc, "getMerged")
	require.True(t, ok)
	assert.Equal(t, ir.Docs{Summary: "Shared summary", Description: "Shared description"}, operation.Bindings.HTTP[0].PathDocs,
		"the merged pair documents the path")
	assertKept(t, operation.Unmodeled, []keptEntry{
		{"openapi:pathItem/mergedBogus", `{"responses":{"200":{"description":"MERGED"}}}`, "/paths/~1merged/mergedBogus"},
		{"openapi:x-codes", `{"100":"Continue","200":"OK","true":"T"}`, "/paths/~1merged/get/x-codes"},
		{"openapi:x-big", `1e400`, "/paths/~1merged/get/x-big"},
	})
	// The table places a merged key where it is written, as it places every
	// field: here in a merge source written inline, which no pointer reaches,
	// so at its line and column alone (GitHub #1945).
	var announced []ir.Diagnostic
	for _, diagnostic := range diags {
		if diagnostic.Code == "openapi/unknown-object-key" && strings.HasPrefix(diagnostic.Message, `key "mergedBogus" `) {
			announced = append(announced, diagnostic)
		}
	}
	require.Len(t, announced, 1, "the merged stray key is announced once")
	assert.Equal(t, ir.SeverityWarning, announced[0].Severity)
	assert.Empty(t, announced[0].Provenance.Pointer, "no pointer reaches an inline merge source")
	assert.Equal(t, 10, announced[0].Provenance.Position.Line, "the line the key is written on")
	for _, diagnostic := range diags {
		assert.NotContains(t, diagnostic.Message, "could not be serialized", "every extension converts")
		assert.NotEqual(t, "openapi/unknown-key-unreachable", diagnostic.Code, "every merged key is reached")
	}
	assertMergedReaders(t, doc, operation)
	// Both servers lists are merged in too, and each reaches the registry: the
	// operation's own, which it names, and its path item's, which it overrides.
	assert.Equal(t, []ir.ServerID{"server/openapi/paths/~1merged/get/servers/0"}, operation.Servers)
	assert.Equal(t, "https://operation.example", doc.Servers[operation.Servers[0]].URLTemplate)
	assert.Equal(t, "https://path.example", doc.Servers["server/openapi/paths/~1merged/servers/0"].URLTemplate)

	body, ok := doc.Types["type/anonymous/paths/~1merged/get/responses/200/content/application~1json/schema"]
	require.True(t, ok)
	assertKept(t, body.Common().Unmodeled, []keptEntry{
		{"openapi:not", `{"required":["forbidden"]}`, "/paths/~1merged/get/responses/200/content/application~1json/schema/not"},
	})
	examples := body.Common().Examples
	require.Len(t, examples, 1)
	require.NotNil(t, examples[0].Value)
	members := make([]string, 0, len(examples[0].Value.Object))
	for _, field := range examples[0].Value.Object {
		members = append(members, field.Name)
	}
	assert.Equal(t, []string{"a", "b"}, members, "the merged member first, as the parser reads it")
}

// assertMergedReaders pins the merged constructs read beside the operation: on
// its parameter's binding, its response and that response's header, the other
// operation's encoding, and the security scheme.
func assertMergedReaders(t *testing.T, doc *ir.Document, operation ir.Operation) {
	t.Helper()
	require.Len(t, operation.Params, 1)
	require.Len(t, operation.Bindings.HTTP, 1)
	require.Len(t, operation.Bindings.HTTP[0].ParamBindings, 1)
	assert.True(t, operation.Bindings.HTTP[0].ParamBindings[0].AllowEmptyValue, "the merged allowEmptyValue is read")
	require.Len(t, operation.Responses, 1)
	require.Len(t, operation.Responses[0].Links, 1, "the merged links map is read")
	assert.Equal(t, "self", operation.Responses[0].Links[0].Name.Source)
	assert.Equal(t, operation.ID, operation.Responses[0].Links[0].Operation)
	require.Len(t, operation.Responses[0].Headers, 1)
	assert.Equal(t, "simple", operation.Responses[0].Headers[0].Style, "the merged header style is read")
	post, ok := operationByName(doc, "postMerged")
	require.True(t, ok)
	require.NotNil(t, post.Request)
	require.Len(t, post.Request.Contents, 1)
	require.Len(t, post.Request.Contents[0].Encoding, 1)
	for _, pe := range post.Request.Contents[0].Encoding {
		assert.True(t, pe.AllowReserved, "the merged encoding allowReserved is read")
	}
	scheme, ok := doc.Auth["auth/openapi/components/securitySchemes/key"]
	require.True(t, ok)
	assertKept(t, scheme.Unmodeled, []keptEntry{
		{"openapi:bearerFormat", `"JWT"`, "/components/securitySchemes/key/bearerFormat"},
	})
}

// keptEntry is an Unmodeled entry expected under key, holding value as JSON,
// located at the pointer at.
type keptEntry struct{ key, value, at string }

// assertKept requires each of want in got, with its value and location.
func assertKept(t *testing.T, got ir.Unmodeled, want []keptEntry) {
	t.Helper()
	for _, keptEntry := range want {
		entry := unmodeledEntry(t, got, keptEntry.key)
		assert.Equal(t, keptEntry.value, string(entry.Value), keptEntry.key)
		assert.Equal(t, jsontext.Pointer(keptEntry.at), entry.Provenance.Pointer, keptEntry.key)
	}
}

// assertKeywordsAtEveryOutcome pins that the keeping of unread keywords runs at
// each outcome of a schema, keeping what the outcome has no field for and
// reporting what it lowered to, and that what the outcome consumes is neither
// kept nor reported.
func assertKeywordsAtEveryOutcome(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	kept := []struct {
		name  string
		owner ir.TypeDef
		keys  []string
		shape string
	}{
		{"Bare", typeByName(doc, "Bare"), []string{"format"}, `a node of kind "union"`},
		{"Dist", typeByName(doc, "Dist"), []string{"format", "maxItems"}, "a union of models"},
		{"Dyn", typeByName(doc, "Dyn"), []string{"format"}, `a node of kind "model"`},
		{"NoObjectVariant", typeByName(doc, "NoObjectVariant"), []string{"properties"}, `a node of kind "union"`},
		{"NoArrayVariant", typeByName(doc, "NoArrayVariant"), []string{"items", "maxItems"}, `a node of kind "union"`},
		{"NoRouting", typeByName(doc, "NoRouting"), []string{"discriminator"}, `a node of kind "union"`},
	}
	for _, tc := range kept {
		t.Run(tc.name, func(t *testing.T) {
			want := make([]string, 0, len(tc.keys))
			for _, keyword := range tc.keys {
				want = append(want, "openapi:"+keyword)
				assert.Equal(t, ir.ReasonDegradedLowering, unmodeledEntry(t, tc.owner.Common().Unmodeled, "openapi:"+keyword).Reason)
			}
			assert.ElementsMatch(t, want, slices.Collect(maps.Keys(tc.owner.Common().Unmodeled)),
				"what the outcome consumes is not kept")
			pointer := "/components/schemas/" + tc.name
			assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, "openapi/degraded-construct", pointer))
			i := slices.IndexFunc(diags, func(diagnostic ir.Diagnostic) bool {
				return diagnostic.Code == "openapi/degraded-construct" && string(diagnostic.Provenance.Pointer) == pointer
			})
			require.GreaterOrEqual(t, i, 0)
			assert.Contains(t, diags[i].Message, tc.shape)
			assert.Contains(t, diags[i].Message, strings.Join(tc.keys, ", "))
		})
	}

	bare, ok := typeByName(doc, "Bare").(*ir.Union)
	require.True(t, ok)
	assert.Equal(t, &ir.Constraints{MinLength: new(int64(3))}, bare.Constraints, "a union holds the bound beside it")

	// An empty pattern matches every string, so it says nothing: the union
	// keeps none of it and nothing reports it.
	noBound, ok := typeByName(doc, "NoBound").(*ir.Union)
	require.True(t, ok)
	assert.Empty(t, noBound.Unmodeled, "an empty pattern is the keyword left out")
	assert.Empty(t, diagsAt(diags, "openapi/degraded-construct", "/components/schemas/NoBound"))

	carrier, ok := typeByName(doc, "Carrier").(*ir.Model)
	require.True(t, ok)
	dyn, ok := propertyByWire(carrier, "dyn")
	require.True(t, ok)
	assert.Equal(t, componentID("Node"), dyn.Type.Target, "a carrier keeps the reference, not an alias")
	assert.Nil(t, dyn.Constraints, "the anchor is no array, so no collection bound is held")
	assert.ElementsMatch(t, []string{"openapi:maxItems"}, slices.Collect(maps.Keys(dyn.Unmodeled)),
		"a false uniqueItems says nothing, so only the bound is kept")
	assertKept(t, dyn.Unmodeled, []keptEntry{
		{"openapi:maxItems", "2", "/components/schemas/Carrier/properties/dyn/maxItems"},
	})
	assert.Equal(t, ir.ReasonDegradedLowering, unmodeledEntry(t, dyn.Unmodeled, "openapi:maxItems").Reason)
	said := openapitest.DiagMessageAt(t, diags, "openapi/degraded-construct", ir.SeverityInfo,
		"/components/schemas/Carrier/properties/dyn")
	assert.Contains(t, said, "no home for maxItems declared")
	assert.NotContains(t, said, "uniqueItems")

	beside := typeByName(doc, "BesideAUnion").Common().Unmodeled
	assert.Equal(t, ir.ReasonDegradedLowering, unmodeledEntry(t, beside, "openapi:oneOf").Reason)
	assert.Equal(t, ir.ReasonDegradedLowering, unmodeledEntry(t, beside, "openapi:discriminator").Reason,
		"no variant routes by the discriminator written for the union")

	assert.Empty(t, typeByName(doc, "Homed").Common().Unmodeled, "each keyword reached a variant")
	assert.Empty(t, diagsAt(diags, "openapi/degraded-construct", "/components/schemas/Homed"))
}

// assertUnevaluatedAtEveryOutcome pins where `unevaluatedProperties: false`
// reaches the IR: a model's openness where the position built one closed after
// composition, itself or as a variant of a union it built whose branches
// require disjoint tags, and otherwise verbatim under openapi:unevaluated,
// once, on the node or carrier the position owns, at a component, a property,
// an items schema and a parameter's schema.
// No matrix row: the case is a preservation claim.
func assertUnevaluatedAtEveryOutcome(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	for _, name := range []string{"Closed", "ObjectVariant", "Distributed"} {
		assert.NotContains(t, typeByName(doc, name).Common().Unmodeled, "openapi:unevaluated", "%s holds it as a closure", name)
	}
	kept := map[string]ir.Unmodeled{}
	for _, name := range []string{"Scalar", "Enumerated", "Constant", "Listed", "Paired", "Alias", "PlainUnion",
		"NoObjectVariant", "Anything", "ClosedByABranch", "Overlapping"} {
		kept["/components/schemas/"+name] = typeByName(doc, name).Common().Unmodeled
	}
	holder, ok := typeByName(doc, "Holder").(*ir.Model)
	require.True(t, ok)
	for _, wire := range []string{"scalar", "ref"} {
		property, found := propertyByWire(holder, wire)
		require.True(t, found, wire)
		kept["/components/schemas/Holder/properties/"+wire] = property.Unmodeled
	}
	items, ok := doc.Types["type/anonymous/components/schemas/Holder/properties/list/items"]
	require.True(t, ok, "an items schema keeping it owns a node")
	kept["/components/schemas/Holder/properties/list/items"] = items.Common().Unmodeled
	operation, ok := operationByName(doc, "getThings")
	require.True(t, ok)
	require.Len(t, operation.Params, 1)
	kept["/paths/~1things/get/parameters/0/schema"] = underSchema(operation.Params[0].Unmodeled)
	for at, unmodeled := range kept {
		entry := unmodeledEntry(t, unmodeled, "openapi:unevaluated")
		assert.Equal(t, `{"unevaluatedProperties":false}`, string(entry.Value), at)
		assert.Equal(t, ir.ReasonValidationOnly, entry.Reason, at)
		assert.Equal(t, jsontext.Pointer(at), entry.Provenance.Pointer, at)
		assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, "openapi/validation-only-keyword", at), at)
	}
	closed, ok := typeByName(doc, "ClosedByABranch").(*ir.Model)
	require.True(t, ok)
	assert.Equal(t, ir.AdditionalClosed, closed.AdditionalPropertiesMode, "the false entry closes it outright")
}

// assertUnknownKeywordsAtSharedNodes pins that a keyword no field of the model
// names reaches the IR at a position that lowers to a shared node and has no
// carrier, on an alias hoisted for it, and that a position writing only a
// keyword already decided about hoists none.
func assertUnknownKeywordsAtSharedNodes(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	for at, key := range map[string]string{
		"components/schemas/Items/items":                               "k-items",
		"components/schemas/ItemsRef/items":                            "k-itemsref",
		"components/schemas/Map/additionalProperties":                  "k-map",
		"components/schemas/Union/oneOf/0":                             "k-branch",
		"paths/~1a/get/responses/200/content/application~1json/schema": "k-content",
	} {
		owner, ok := doc.Types[ir.TypeID("type/anonymous/"+at)]
		require.True(t, ok, at)
		assert.Equal(t, `1`, string(unmodeledEntry(t, owner.Common().Unmodeled, "openapi:"+key).Value), at)
		assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, "openapi/unknown-schema-keyword", "/"+at+"/"+key))
	}
	plain, ok := typeByName(doc, "Plain").(*ir.List)
	require.True(t, ok)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), plain.ElementType.Target, "no alias for a keyword no one keeps")
}

// assertNullKeywords pins the reading of a null keyword on the shapes that once
// read it another way. e2e.TestCompile_ANullKeywordLowersAsTheKeywordLeftOut
// sweeps every keyword.
func assertNullKeywords(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	for _, name := range []string{"Described", "Bounded", "Unhomed", "Enumerated", "Identified"} {
		assert.Empty(t, typeByName(doc, name).Common().Unmodeled, name)
	}
	bounded, ok := typeByName(doc, "Bounded").(*ir.Scalar)
	require.True(t, ok)
	assert.Nil(t, bounded.Constraints)
	typed, ok := typeByName(doc, "Typed").(*ir.Scalar)
	require.True(t, ok)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveAny), typed.Base.Target, "type: null declares no type")
	assert.Equal(t, []ir.Severity{ir.SeverityWarning}, diagsAt(diags, "openapi/validation/type-mismatch",
		"/components/schemas/Bounded/maximum"))

	values, ok := typeByName(doc, "Values").(*ir.Model)
	require.True(t, ok)
	property, ok := propertyByWire(values, "c")
	require.True(t, ok)
	enum, ok := doc.Types[property.Type.Target].(*ir.Enum)
	require.True(t, ok, "a null const is an enum of null alone")
	assert.Empty(t, enum.Members)
	assert.True(t, property.Type.Nullable, "the reference holds the null")
	irProperty, ok := propertyByWire(values, "d")
	require.True(t, ok)
	require.NotNil(t, irProperty.Default)
	assert.Equal(t, ir.ValueNull, irProperty.Default.Kind)
}

// assertDiscriminatorAliasedBranch pins that a mapping naming the type a
// variant aliases routes to that variant, by a keyword of any kind beside the
// branch's $ref and by a mapping spelled as a reference or a bare name, and that
// a target naming a variant itself stays on it. A mapping leaving a variant out
// holds the route OpenAPI implies to it, and so does one the source does not
// write where a variant's alias carries no name to route by. A type two
// variants alias routes to the first of them.
func assertDiscriminatorAliasedBranch(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	for name, key := range map[string]string{"Pet": "cat", "Unknown": "cat", "Implied": "Cat"} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, name)
		require.NotNil(t, union.Discriminator, name)
		assert.Equal(t, union.Variants[0].Type.Target, union.Discriminator.Mapping[key], name)
		assert.NotEqual(t, componentID("Cat"), union.Variants[0].Type.Target, "%s: the branch keeps its alias", name)
	}
	for name, key := range map[string]string{"Pet": "dog", "Unknown": "Dog", "Implied": "Dog"} {
		union, ok := typeByName(doc, name).(*ir.Union)
		require.True(t, ok, name)
		assert.Len(t, union.Discriminator.Mapping, 2, name)
		assert.Equal(t, componentID("Dog"), union.Discriminator.Mapping[key], name)
	}
	twins, ok := typeByName(doc, "Twins").(*ir.Union)
	require.True(t, ok)
	require.NotNil(t, twins.Discriminator)
	first := twins.Variants[0].Type.Target
	assert.NotEqual(t, componentID("Cat"), first, "the branch keeps its alias")
	assert.Equal(t, map[string]ir.TypeID{"tom": first, "cat": first, "dog": componentID("Dog")}, twins.Discriminator.Mapping)
}
