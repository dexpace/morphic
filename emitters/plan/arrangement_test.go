// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
	"github.com/dexpace/morphic/ir/irtest"
)

// arrangementCase is one parameter binding of a parameter of typeID, and
// whether it holds a value no style arranges.
type arrangementCase struct {
	name    string
	typeID  ir.TypeID
	binding ir.HTTPParamBinding
	text    bool
}

// at binds a parameter at location under style, exploded as explode says.
func at(location ir.HTTPLocation, style string, explode *bool) ir.HTTPParamBinding {
	return ir.HTTPParamBinding{Location: location, Style: style, Explode: explode, WireName: "p"}
}

// queryForm binds a parameter in the query under form, Explode unstated.
func queryForm() ir.HTTPParamBinding { return at(ir.HTTPLocationQuery, "form", nil) }

// primitive declares the primitive id of kind.
func primitive(id ir.TypeID, kind ir.PrimitiveKind) *ir.Primitive {
	return &ir.Primitive{ID: id, PrimitiveKind: kind}
}

// listOf declares the list id of element.
func listOf(id, element ir.TypeID) *ir.List {
	return &ir.List{ID: id, ElementType: ir.TypeRef{Target: element}}
}

// mapOf declares the map id of value.
func mapOf(id, value ir.TypeID) *ir.MapT {
	return &ir.MapT{ID: id, Value: ir.TypeRef{Target: value}}
}

// unionOf declares the union id of variants, in order.
func unionOf(id ir.TypeID, variants ...ir.TypeID) *ir.Union {
	return &ir.Union{ID: id, Variants: variantsOf(variants...)}
}

// modelOfMembers declares the model id holding a member of each type, named
// after its index's letter.
func modelOfMembers(id ir.TypeID, types ...ir.TypeID) *ir.Model {
	return irtest.ModelOf(id, func(model *ir.Model) {
		for index, memberType := range types {
			model.Properties = append(model.Properties, property(id, string(rune('a'+index)), func(member *ir.Property) {
				member.Type = ir.TypeRef{Target: memberType}
			}))
		}
	})
}

// restricted declares the scalar id over base, stating a bound of its own so
// it is no decorator.
func restricted(id, base ir.TypeID) *ir.Scalar {
	scalar := irtest.ScalarOf(id, base)
	maxLength := int64(8)
	scalar.Constraints = &ir.Constraints{MaxLength: &maxLength}
	return scalar
}

// decoratorModel declares the anonymous model id over base, which says nothing
// its base does not.
func decoratorModel(id, base ir.TypeID) *ir.Model {
	return irtest.ModelOf(id, func(model *ir.Model) {
		model.Anonymous = true
		model.Base = &ir.TypeRef{Target: base}
	})
}

// arrangementTypes returns a type of every shape the rows read: leaves, lists,
// models, maps and unions of them, and types read through decorators, scalar
// chains, compositions and catch-alls.
func arrangementTypes() []ir.TypeDef {
	return []ir.TypeDef{
		primitive("type/string", ir.PrimitiveString),
		primitive("type/int", ir.PrimitiveInt32),
		&ir.Enum{ID: "type/enum", ValueType: ir.PrimitiveString, Closed: true},
		listOf("type/strings", "type/string"),
		modelOfMembers("type/leaves", "type/string", "type/int"),
		modelOfMembers("type/other-leaves", "type/enum"),
		listOf("type/objects", "type/leaves"),
		listOf("type/lists", "type/strings"),
		unionOf("type/either-object", "type/leaves", "type/other-leaves"),
		listOf("type/union-objects", "type/either-object"),
		modelOfMembers("type/nested", "type/leaves"),
		modelOfMembers("type/with-list", "type/strings"),
		mapOf("type/string-map", "type/string"),
		mapOf("type/other-string-map", "type/string"),
		mapOf("type/list-map", "type/strings"),
		unionOf("type/two-maps", "type/string-map", "type/other-string-map"),
		restricted("type/restricted", "type/string"),
		decorator("type/decorated-once", "type/strings"),
		decorator("type/decorated-twice", "type/decorated-once"),
		decoratorModel("type/decorator-model", "type/leaves"),
		restricted("type/over-decorator-model", "type/decorator-model"),
		decoratorModel("type/loop-model", "type/loop-scalar"),
		restricted("type/loop-scalar", "type/loop-model"),
		listOf("type/loops", "type/loop-model"),
		unionOf("type/either-loop", "type/string", "type/loop-model"),
		listOf("type/missings", "type/missing"),
		irtest.ScalarOf("type/opaque", ""),
		listOf("type/opaques", "type/opaque"),
		unionOf("type/cycle", "type/string", "type/cycle"),
		unionOf("type/inner-structure", "type/string-map", "type/string"),
		unionOf("type/outer-structure", "type/strings", "type/inner-structure"),
		unionOf("type/inner-leaves", "type/string", "type/int"),
		unionOf("type/outer-leaves", "type/strings", "type/inner-leaves"),
		irtest.ModelOf("type/object-catch-all", func(model *ir.Model) {
			model.AdditionalProperties = &ir.AdditionalProperties{Value: &ir.TypeRef{Target: "type/leaves"}}
		}),
		irtest.ModelOf("type/composes-catch-all", func(model *ir.Model) {
			model.Base = &ir.TypeRef{Target: "type/object-catch-all"}
			model.Properties = []ir.Property{property(model.ID, "x", nil)}
		}),
		irtest.ModelOf("type/both-catch-alls", func(model *ir.Model) {
			model.Base = &ir.TypeRef{Target: "type/object-catch-all"}
			model.AdditionalProperties = &ir.AdditionalProperties{Value: &ir.TypeRef{Target: "type/string"}}
		}),
		irtest.ModelOf("type/pattern-catch-all", func(model *ir.Model) {
			model.AdditionalProperties = &ir.AdditionalProperties{Patterns: []ir.PatternProperties{
				{Pattern: "^x-", Value: ir.TypeRef{Target: "type/string"}},
				{Pattern: "^y-", Value: ir.TypeRef{Target: "type/leaves"}},
			}}
		}),
		irtest.ModelOf("type/leaf-catch-all", func(model *ir.Model) {
			model.AdditionalProperties = &ir.AdditionalProperties{
				Value:    &ir.TypeRef{Target: "type/string"},
				Patterns: []ir.PatternProperties{{Pattern: "^x-", Value: ir.TypeRef{Target: "type/int"}}},
			}
		}),
		irtest.ModelOf("type/composes-list", func(model *ir.Model) {
			model.Mixins = []ir.TypeRef{{Target: "type/strings"}}
			model.Properties = []ir.Property{property(model.ID, "x", nil)}
		}),
		&ir.Tuple{ID: "type/leaf-tuple", ElementTypes: []ir.TypeRef{{Target: "type/string"}}, Rest: &ir.TypeRef{Target: "type/int"}},
		&ir.Tuple{ID: "type/object-tuple", ElementTypes: []ir.TypeRef{{Target: "type/string"}}, Rest: &ir.TypeRef{Target: "type/leaves"}},
		&ir.Tuple{ID: "type/object-head-tuple", ElementTypes: []ir.TypeRef{{Target: "type/leaves"}}},
		modelOfMembers("type/holder", "type/nested"),
		&ir.Literal{ID: "type/literal", Value: ir.Value{Kind: ir.ValueString, String: "on"}, ValueType: ir.PrimitiveString},
		&ir.External{ID: "type/external", Identity: "erlang:pid"},
		&ir.Any{ID: "type/any"},
		unionOf("type/literal-external-any", "type/literal", "type/external", "type/any"),
		irtest.ModelOf("type/patterns-only", func(model *ir.Model) {
			model.AdditionalProperties = &ir.AdditionalProperties{Patterns: []ir.PatternProperties{
				{Pattern: "^x-", Value: ir.TypeRef{Target: "type/string"}},
			}}
		}),
	}
}

// arrangedDoc returns a document of arrangementTypes and one operation, its
// HTTP binding GET "/x" binding a parameter of each case's type, in order,
// each parameter named after its case.
func arrangedDoc(cases []arrangementCase) *ir.Document {
	doc := irtest.DocOf(arrangementTypes()...)
	doc.Services = []ir.Service{{ID: "service/one", Groups: []ir.OperationGroup{group("group/one", "", []ir.Operation{
		operation("operation/arranged", func(o *ir.Operation) {
			binding := ir.HTTPBinding{Method: "GET", URITemplate: "/x"}
			for _, tc := range cases {
				id := ir.ParameterID("param/" + tc.name)
				o.Params = append(o.Params, ir.Parameter{ID: id, Type: ir.TypeRef{Target: tc.typeID}})
				paramBinding := tc.binding
				paramBinding.Param = id
				binding.ParamBindings = append(binding.ParamBindings, paramBinding)
			}
			o.Bindings.HTTP = []ir.HTTPBinding{binding}
		}),
	})}}}
	return doc
}

// assertArranged plans arrangedDoc of cases and holds each case's Text, and
// the findings to one warning emitters/plan/unarranged-value for each marked
// case, in order.
func assertArranged(t *testing.T, cases []arrangementCase) {
	t.Helper()
	doc := arrangedDoc(cases)

	built, diagnostics := plan.Build(doc, irfacts.New(doc), plan.Policy{})

	params := built.Ops["operation/arranged"].Bindings.All[0].Params
	require.Len(t, params, len(cases))
	var marked []string
	for index, tc := range cases {
		assert.Equal(t, tc.text, params[index].Text, "%s", tc.name)
		if tc.text {
			marked = append(marked, "param/"+tc.name)
		}
	}
	reported := make([]string, 0, len(diagnostics))
	for _, finding := range diagnostics {
		assert.Equal(t, "emitters/plan/unarranged-value", finding.Code)
		assert.Equal(t, ir.SeverityWarning, finding.Severity)
		reported = append(reported, finding.Provenance.Node)
	}
	require.Len(t, reported, len(marked), "one finding for each marked binding: %v", reported)
	for index, name := range marked {
		assert.Contains(t, diagnostics[index].Message, "parameter "+name+",")
	}
}

// TestBuild_MarksT48sParameters holds each parameter T-48 lists to
// ParamBind.Text and a finding (T-48).
func TestBuild_MarksT48sParameters(t *testing.T) {
	t.Parallel()
	assertArranged(t, []arrangementCase{
		{"query-list-of-objects", "type/objects", queryForm(), true},
		{"query-list-of-lists", "type/lists", queryForm(), true},
		{"query-list-of-union-of-objects", "type/union-objects", queryForm(), true},
		{"form-object-holding-object-exploded", "type/nested", at(ir.HTTPLocationQuery, "form", new(true)), true},
		{"form-object-holding-object", "type/nested", at(ir.HTTPLocationQuery, "form", new(false)), true},
		{"deep-object-with-list-member", "type/with-list", at(ir.HTTPLocationQuery, "deepObject", nil), true},
		{"space-delimited-string", "type/string", at(ir.HTTPLocationQuery, "spaceDelimited", nil), true},
		{"pipe-delimited-list-exploded", "type/strings", at(ir.HTTPLocationQuery, "pipeDelimited", new(true)), true},
		{"cookie-list-of-objects", "type/objects", at(ir.HTTPLocationCookie, "form", nil), true},
		{"header-list-of-objects", "type/objects", at(ir.HTTPLocationHeader, "simple", nil), true},
		{"path-list-of-objects", "type/objects", at(ir.HTTPLocationPath, "simple", nil), true},
		{"host-label-of-object", "type/leaves", at(ir.HTTPLocationHost, "", nil), true},
	})
}

// TestBuild_ArrangesWhatTheStyleTableGivesAText holds the rest of OpenAPI's
// style table to arranging what it gives a text: a deepObject object of leaves
// whatever its Explode (T-48), a leaf under each style giving one a text, a
// list under either delimited style with Explode unstated, which reads as
// false, and a map under deepObject.
func TestBuild_ArrangesWhatTheStyleTableGivesAText(t *testing.T) {
	t.Parallel()
	assertArranged(t, []arrangementCase{
		{"deep-object-not-exploded", "type/leaves", at(ir.HTTPLocationQuery, "deepObject", new(false)), false},
		{"deep-object-explode-unstated", "type/leaves", at(ir.HTTPLocationQuery, "deepObject", nil), false},
		{"deep-object-exploded", "type/leaves", at(ir.HTTPLocationQuery, "deepObject", new(true)), false},
		{"simple-leaf", "type/string", at(ir.HTTPLocationPath, "simple", nil), false},
		{"form-leaf", "type/int", queryForm(), false},
		{"label-leaf", "type/enum", at(ir.HTTPLocationPath, "label", nil), false},
		{"matrix-leaf", "type/string", at(ir.HTTPLocationPath, "matrix", nil), false},
		{"cookie-leaf", "type/string", at(ir.HTTPLocationCookie, "cookie", nil), false},
		{"space-delimited-list", "type/strings", at(ir.HTTPLocationQuery, "spaceDelimited", nil), false},
		{"pipe-delimited-list", "type/strings", at(ir.HTTPLocationQuery, "pipeDelimited", nil), false},
		{"space-delimited-object-not-exploded", "type/leaves", at(ir.HTTPLocationQuery, "spaceDelimited", new(false)), false},
		{"deep-object-map", "type/string-map", at(ir.HTTPLocationQuery, "deepObject", nil), false},
		{"form-object-exploded", "type/leaves", at(ir.HTTPLocationQuery, "form", new(true)), false},
		{"form-list-of-leaf-tuple", "type/leaf-tuple", queryForm(), false},
		{"form-map", "type/string-map", queryForm(), false},
		{"deep-object-list", "type/strings", at(ir.HTTPLocationQuery, "deepObject", nil), true},
		{"space-delimited-list-exploded", "type/strings", at(ir.HTTPLocationQuery, "spaceDelimited", new(true)), true},
	})
}

// TestBuild_ReadsEachPositionsRow holds the rows no style decides: a body's
// bindings are not judged, a ContentType arranges whatever its media type
// serializes but text/plain, which arranges a leaf alone, a Prefix a map of
// leaves alone, a union of maps being none (GitHub #1817 proposes a map of
// lists), a host label a leaf, each whatever Style it states, a style outside
// the table nothing, and an empty Style a leaf.
func TestBuild_ReadsEachPositionsRow(t *testing.T) {
	t.Parallel()
	contentType := func(location ir.HTTPLocation, mediaType string) ir.HTTPParamBinding {
		return ir.HTTPParamBinding{Location: location, WireName: "p", ContentType: mediaType}
	}
	prefix := func(value string) ir.HTTPParamBinding {
		return ir.HTTPParamBinding{Location: ir.HTTPLocationHeader, Style: "simple", Prefix: &value}
	}
	assertArranged(t, []arrangementCase{
		{"body", "type/objects", ir.HTTPParamBinding{Location: ir.HTTPLocationBody}, false},
		{"body-property", "type/objects", ir.HTTPParamBinding{Location: ir.HTTPLocationBodyProperty, Style: "bogus"}, false},
		{"json-list-of-objects", "type/objects", contentType(ir.HTTPLocationQuery, "application/json"), false},
		{"querystring-form-of-nested", "type/nested", contentType(ir.HTTPLocationQuerystring, "application/x-www-form-urlencoded"), false},
		{"text-plain-object", "type/leaves", contentType(ir.HTTPLocationQuery, " Text/Plain; charset=utf-8"), true},
		{"text-plain-string", "type/string", contentType(ir.HTTPLocationQuery, "text/plain"), false},
		{"prefix-map-of-strings", "type/string-map", prefix("x-meta-"), false},
		{"prefix-map-of-lists", "type/list-map", prefix("x-list-"), true},
		{"prefix-union-of-maps", "type/two-maps", prefix(""), true},
		{"prefix-leaf", "type/string", prefix("x-leaf-"), true},
		{"prefix-dangling", "type/missing", prefix("x-none-"), true},
		{"host-label-of-string", "type/string", at(ir.HTTPLocationHost, "simple", nil), false},
		{"host-label-of-list-under-simple", "type/strings", at(ir.HTTPLocationHost, "simple", nil), true},
		{"bogus-style-string", "type/string", at(ir.HTTPLocationQuery, "bogus", nil), true},
		{"no-style-string", "type/string", at(ir.HTTPLocationHeader, "", nil), false},
		{"no-style-list", "type/strings", at(ir.HTTPLocationHeader, "", nil), true},
	})
}

// TestBuild_ReadsATypeThroughThePlan holds the reading of a type to its end
// through TypePlan.Alias and the scalar chain: a scalar restricting a string
// is a leaf, decorators over a list of leaves and a scalar over a decorator
// model of leaves are arranged, while a read returning to a type it passed, an
// opaque scalar and a type the registry does not hold are no leaf; a union
// naming itself beside a string, a literal, an External, an Any and a union of
// those three are leaves.
func TestBuild_ReadsATypeThroughThePlan(t *testing.T) {
	t.Parallel()
	built := build(t, irtest.DocOf(arrangementTypes()...), plan.Policy{})
	require.Equal(t, ir.TypeID("type/strings"), built.Types["type/decorated-twice"].Alias)
	require.Equal(t, ir.TypeID("type/decorator-model"), built.Types["type/over-decorator-model"].Scalar.Root)
	require.Equal(t, ir.TypeID("type/leaves"), built.Types["type/decorator-model"].Alias)
	require.Equal(t, ir.TypeID("type/loop-scalar"), built.Types["type/loop-model"].Alias, "M's alias is S")
	require.Equal(t, ir.TypeID("type/loop-model"), built.Types["type/loop-scalar"].Scalar.Root, "S's root is M")
	require.NotNil(t, built.Types["type/opaque"].Scalar)
	require.Empty(t, built.Types["type/opaque"].Scalar.Root)

	assertArranged(t, []arrangementCase{
		{"restricted-string", "type/restricted", at(ir.HTTPLocationHeader, "simple", nil), false},
		{"decorated-list", "type/decorated-twice", queryForm(), false},
		{"scalar-over-decorator-model", "type/over-decorator-model", queryForm(), false},
		{"model-scalar-loop", "type/loop-model", queryForm(), true},
		{"list-of-model-scalar-loop", "type/loops", queryForm(), true},
		{"union-holding-model-scalar-loop", "type/either-loop", queryForm(), true},
		{"opaque-scalar", "type/opaque", queryForm(), true},
		{"dangling", "type/missing", queryForm(), true},
		{"list-of-dangling", "type/missings", queryForm(), true},
		{"union-cycle", "type/cycle", queryForm(), false},
		{"literal", "type/literal", queryForm(), false},
		{"external", "type/external", queryForm(), false},
		{"any", "type/any", queryForm(), false},
		{"union-of-literal-external-any", "type/literal-external-any", queryForm(), false},
		{"list-of-opaque", "type/opaques", queryForm(), true},
	})
}

// TestBuild_ReadsAUnionVariantHoldingAStructureAsDeeper holds a union variant
// that is a union holding a structure to no arrangement, where one of leaves
// is a leaf: "a union each of whose variants is one of these".
func TestBuild_ReadsAUnionVariantHoldingAStructureAsDeeper(t *testing.T) {
	t.Parallel()
	assertArranged(t, []arrangementCase{
		{"inner-union-holding-map", "type/outer-structure", queryForm(), true},
		{"inner-union-of-leaves", "type/outer-leaves", queryForm(), false},
		{"union-of-objects", "type/either-object", queryForm(), false},
		{"union-of-maps", "type/two-maps", queryForm(), false},
	})
}

// TestBuild_ReadsAModelsCompositionAndCatchAlls holds a model of leaves to its
// whole flattening: a catch-all a composed model holds, beside a catch-all of
// leaves of its own or none, a pattern's value and a composition entry naming
// no model each take its arrangement away, while catch-alls of leaves keep it,
// one of patterns alone among them.
func TestBuild_ReadsAModelsCompositionAndCatchAlls(t *testing.T) {
	t.Parallel()
	built := build(t, irtest.DocOf(arrangementTypes()...), plan.Policy{})
	require.Equal(t, []ir.TypeID{"type/strings"}, built.Types["type/composes-list"].Unflattened)
	require.Nil(t, doctype(t, "type/composes-catch-all").AdditionalProperties, "C declares no catch-all")

	assertArranged(t, []arrangementCase{
		{"composes-object-catch-all", "type/composes-catch-all", queryForm(), true},
		{"leaf-catch-all-beside-a-composed-object-one", "type/both-catch-alls", queryForm(), true},
		{"pattern-catch-all-of-object", "type/pattern-catch-all", queryForm(), true},
		{"catch-all-of-leaves", "type/leaf-catch-all", queryForm(), false},
		{"catch-all-of-patterns-alone", "type/patterns-only", queryForm(), false},
		{"composes-list", "type/composes-list", queryForm(), true},
		{"tuple-rest-object", "type/object-tuple", queryForm(), true},
		{"tuple-element-object", "type/object-head-tuple", queryForm(), true},
	})
}

// doctype returns the model arrangementTypes declares at id.
func doctype(t *testing.T, id ir.TypeID) *ir.Model {
	t.Helper()
	for _, typeDef := range arrangementTypes() {
		if model, isModel := typeDef.(*ir.Model); isModel && model.ID == id {
			return model
		}
	}
	require.Failf(t, "no model", "%s", id)
	return nil
}

// TestBuild_ReadsTheMemberAParamPathNames holds Text to the member a ParamPath
// names, an object holding an object being marked, and to the parameter's own
// type where the path names no member; a binding naming no parameter is not
// judged.
func TestBuild_ReadsTheMemberAParamPathNames(t *testing.T) {
	t.Parallel()
	member := queryForm()
	member.ParamPath = []ir.PropertyID{"type/holder/a"}
	deeper := queryForm()
	deeper.ParamPath = []ir.PropertyID{"type/holder/a", "type/nested/a"}
	missing := queryForm()
	missing.ParamPath = []ir.PropertyID{"type/leaves/missing"}
	throughLeaf := queryForm()
	throughLeaf.ParamPath = []ir.PropertyID{"type/leaves/a", "type/string/x"}
	fromList := queryForm()
	fromList.ParamPath = []ir.PropertyID{"type/objects/a"}
	dangling := queryForm()
	dangling.ParamPath = []ir.PropertyID{"type/missing/a"}
	assertArranged(t, []arrangementCase{
		{"member-object-of-objects", "type/holder", member, true},
		{"member-of-member", "type/holder", deeper, false},
		{"path-naming-no-member", "type/leaves", missing, false},
		{"path-through-a-leaf", "type/leaves", throughLeaf, false},
		{"path-from-a-list", "type/objects", fromList, true},
		{"path-from-dangling", "type/missing", dangling, true},
	})

	doc := arrangedDoc([]arrangementCase{{"objects", "type/objects", queryForm(), true}})
	onlyOperation(doc).Bindings.HTTP[0].ParamBindings[0].Param = "param/none"
	built, diagnostics := plan.Build(doc, irfacts.New(doc), plan.Policy{})
	assert.Empty(t, diagnostics, "a binding naming no parameter is not judged")
	assert.Equal(t, []plan.ParamBind{{}}, built.Ops["operation/arranged"].Bindings.All[0].Params)
}
