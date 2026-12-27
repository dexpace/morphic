// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes_test

import (
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
	"github.com/dexpace/morphic/passes"
)

// budgetCode is the warning a value draws where the run's value judgments run
// out at it.
const budgetCode = "pass/budget-exceeded"

// object is an object value holding each name beside the value after it.
func object(namesAndValues ...any) *ir.Value {
	value := &ir.Value{Kind: ir.ValueObject}
	for i := 0; i+1 < len(namesAndValues); i += 2 {
		name, _ := namesAndValues[i].(string)
		member, _ := namesAndValues[i+1].(*ir.Value)
		value.Object = append(value.Object, ir.ObjectField{Name: name, Value: *member})
	}
	return value
}

// admissionTypes are the types the admission rows judge values against:
// unions of primitives, models judged by their composition (B typing every
// member beside a as a string, C composing it, D requiring z, CB closed after
// composition over B), a model composing one that keeps a validation-only
// entry, models whose member is of an alias of the top type, an alias whose
// Base admits null, a list and a map of integers, and a step.
func admissionTypes() []ir.TypeDef {
	text, integer := stringT, intT
	model := func(id ir.TypeID, set func(*ir.Model), properties ...ir.Property) *ir.Model {
		model := &ir.Model{ID: id, Properties: properties, Provenance: provAt(string(id))}
		if set != nil {
			set(model)
		}
		return model
	}
	member := func(owner, name string, typ ir.TypeRef, required bool) ir.Property {
		return ir.Property{ID: ir.PropertyID("property/" + owner + "/" + name), WireName: name, Type: typ, Required: required,
			Provenance: provAt("property/" + owner + "/" + name)}
	}
	union := func(id ir.TypeID, oneOf bool, variants ...ir.TypeRef) *ir.Union {
		union := &ir.Union{ID: id, Exclusive: oneOf, Closed: true, Provenance: provAt(string(id))}
		for _, variant := range variants {
			union.Variants = append(union.Variants, ir.Variant{Type: variant})
		}
		return union
	}
	ref := func(id ir.TypeID) ir.TypeRef { return ir.TypeRef{Target: id} }
	return []ir.TypeDef{
		union("type/oneOfIntString", true, integer, text),
		union("type/anyOfIntString", false, integer, text),
		&ir.Scalar{ID: "type/short", Base: &text, Constraints: lengths(0, 3), Provenance: provAt("type/short")},
		union("type/oneOfOverlap", true, text, ref("type/short")),
		model("type/Bars", nil, member("Bars", "bar", integer, true)),
		model("type/Foos", nil, member("Foos", "foo", text, true)),
		union("type/S", true, ref("type/Bars"), ref("type/Foos")),
		model("type/B", func(model *ir.Model) { model.AdditionalProperties = &ir.AdditionalProperties{Value: &text} }, member("B", "a", integer, false)),
		model("type/C", func(model *ir.Model) { model.Base = new(ref("type/B")) }, member("C", "c", boolT, false)),
		model("type/D", nil, member("D", "z", integer, true)),
		model("type/CB", func(model *ir.Model) {
			model.Base = new(ref("type/B"))
			model.AdditionalPropertiesMode = ir.AdditionalClosedAfterComposition
		}),
		union("type/CorD", true, ref("type/C"), ref("type/D")),
		model("type/NotB", func(model *ir.Model) {
			model.Unmodeled = ir.Unmodeled{"openapi:not": {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`{"required":["b"]}`)}}
		}, member("NotB", "b", integer, false)),
		model("type/OverNotB", func(model *ir.Model) { model.Base = new(ref("type/NotB")) }),
		model("type/RequiresB", nil, member("RequiresB", "b", integer, true)),
		union("type/OverNotBorRequiresB", true, ref("type/OverNotB"), ref("type/RequiresB")),
		&ir.Scalar{ID: "type/P", Base: &anyT, Constraints: lengths(5, 100), Provenance: provAt("type/P")},
		model("type/M1", nil, member("M1", "p", ref("type/P"), true)),
		model("type/M2", nil, member("M2", "p", text, true)),
		union("type/M1orM2", true, ref("type/M1"), ref("type/M2")),
		&ir.Scalar{ID: "type/nullableBase", Base: &ir.TypeRef{Target: text.Target, Nullable: true}, Constraints: lengths(0, 9),
			Provenance: provAt("type/nullableBase")},
		&ir.List{ID: "type/integers", ElementType: integer, Provenance: provAt("type/integers")},
		&ir.Map{ID: "type/integerMap", Value: integer, Provenance: provAt("type/integerMap")},
		&ir.Scalar{ID: "type/threes", Base: &integer, Constraints: withMultiple(&ir.Constraints{}, "3"), Provenance: provAt("type/threes")},
	}
}

// admissionDoc is a document whose one property, typed typ, writes value as
// its default, beside every type admissionTypes holds.
func admissionDoc(typ ir.TypeRef, value *ir.Value) *ir.Document {
	return admissionDocOf(property("property/a/v", typ, defaulted(value)))
}

// admissionDocOf is a document holding properties on one model, beside every
// type admissionTypes holds.
func admissionDocOf(properties ...ir.Property) *ir.Document {
	doc := modelOf(properties...)
	doc.Types[ir.PrimitiveTypeID(ir.PrimitiveString)] = &ir.Primitive{ID: ir.PrimitiveTypeID(ir.PrimitiveString), PrimitiveKind: ir.PrimitiveString}
	for _, typeDef := range admissionTypes() {
		doc.Types[typeDef.Common().ID] = typeDef
	}
	return doc
}

// TestValidate_ADefaultIsJudgedByTheOneValueAdmissionReader holds a default to
// what the one value admission reader says of its type, reported where it says
// no: a union by its variants, a Model by its composition, a list's elements, a
// map's members and a step, and nothing where a fact it cannot read, a
// validation-only Unmodeled entry on a composed model among them, leaves it
// unknown. The message is the reader's to word; the row holds where.
func TestValidate_ADefaultIsJudgedByTheOneValueAdmissionReader(t *testing.T) {
	t.Parallel()
	ref := func(id ir.TypeID) ir.TypeRef { return ir.TypeRef{Target: id} }
	two, abcd := number("2"), text("abcd")
	for _, tc := range []struct {
		name    string
		typ     ir.TypeRef
		value   *ir.Value
		refused bool
	}{
		{"true for oneOf [integer, string]", ref("type/oneOfIntString"), &ir.Value{Kind: ir.ValueBool, Bool: true}, true},
		{"true for anyOf [integer, string]", ref("type/anyOfIntString"), &ir.Value{Kind: ir.ValueBool, Bool: true}, true},
		{"a number one variant admits", ref("type/oneOfIntString"), number("3"), false},
		{"a string two variants of a oneOf admit", ref("type/oneOfOverlap"), text("ab"), true},
		{"a string only one of them admits", ref("type/oneOfOverlap"), abcd, false},
		{"the suite's oneOf complex types, one variant matching", ref("type/S"), object("bar", two), false},
		{"neither matching", ref("type/S"), object(), true},
		{"both matching", ref("type/S"), object("foo", text("x"), "bar", two), true},
		{"a member B's catch-all types as a string, on C", ref("type/C"), object("z", number("1")), true},
		{"C's own member, refused by B's catch-all", ref("type/C"), object("c", &ir.Value{Kind: ir.ValueBool, Bool: true}), true},
		{"that member for oneOf [C, D], which D admits", ref("type/CorD"), object("z", number("1")), false},
		{"a member B's catch-all evaluates, on CB", ref("type/CB"), object("a", number("1"), "z", text("x")), false},
		{"a member a validation-only entry on a composed model could refuse", ref("type/OverNotBorRequiresB"), object("b", number("1")), false},
		{"a member of an alias of the top type, read by its bounds", ref("type/M1orM2"), object("p", text("ab")), false},
		{"one both variants then admit", ref("type/M1orM2"), object("p", text("abcdef")), true},
		{"null on a reference to an alias whose Base admits null", ref("type/nullableBase"), null(), true},
		{"a list holding what is no integer", ref("type/integers"), &ir.Value{Kind: ir.ValueList, List: []ir.Value{*text("a")}}, true},
		{"a list of integers", ref("type/integers"), &ir.Value{Kind: ir.ValueList, List: []ir.Value{*two}}, false},
		{"a map holding what is no integer", ref("type/integerMap"), object("k", text("a")), true},
		{"a number off its step", ref("type/threes"), number("4"), true},
		{"a number on it", ref("type/threes"), number("6"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := found(t, admissionDoc(tc.typ, tc.value), defaultCode)
			if !tc.refused {
				assert.Empty(t, got)
				return
			}
			if assert.Len(t, got, 1) {
				assert.Equal(t, "property/a/v", got[0].Node)
			}
		})
	}
}

// TestValidate_AnExampleIsJudgedByTheOneValueAdmissionReader holds an example
// to the same reader as a default, at a union and at a model's composition.
func TestValidate_AnExampleIsJudgedByTheOneValueAdmissionReader(t *testing.T) {
	t.Parallel()
	doc := admissionDoc(ir.TypeRef{Target: "type/oneOfIntString"}, nil)
	model, ok := doc.Types["type/a"].(*ir.Model)
	if !assert.True(t, ok) {
		return
	}
	exampled(&ir.Value{Kind: ir.ValueBool, Bool: true}, number("3"))(&model.Properties[0])
	got := found(t, doc, exampleCode)
	if assert.Len(t, got, 1, "the bool alone is refused") {
		assert.Equal(t, "property/a/v", got[0].Node)
	}
}

// TestValidate_AValueOnlyAKeptEntryRefusesDrawsNothing pins what pass gives up
// by holding no source format: a bound kept verbatim beside a type it
// does not type is unread, so an over-long instant draws nothing, alone or as
// a variant beside a string, until the bound is typed.
func TestValidate_AValueOnlyAKeptEntryRefusesDrawsNothing(t *testing.T) {
	t.Parallel()
	instant := ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveDatetimeOffset)}
	kept := &ir.Scalar{ID: "type/instant", Base: &instant, Provenance: provAt("type/instant"),
		Unmodeled: ir.Unmodeled{"openapi:maxLength": {Reason: ir.ReasonUnimplemented, Value: ir.RawValue(`5`)}}}
	either := &ir.Union{ID: "type/either", Exclusive: true, Closed: true, Provenance: provAt("type/either"),
		Variants: []ir.Variant{{Type: ir.TypeRef{Target: "type/instant"}}, {Type: stringT}}}
	for _, typ := range []ir.TypeRef{{Target: "type/instant"}, {Target: "type/either"}} {
		doc := admissionDoc(typ, text("2024-01-01T00:00:00Z"))
		doc.Types[instant.Target] = &ir.Primitive{ID: instant.Target, PrimitiveKind: ir.PrimitiveDatetimeOffset}
		doc.Types[kept.ID], doc.Types[either.ID] = kept, either
		assert.Empty(t, found(t, doc, defaultCode), "%s", typ.Target)
	}
}

// TestValidate_AStringBoundJudgesTheTextMembersOfAValueSet holds a member of a
// value set to the bound the set holds of its text: a string enum's and a
// union of literals' maxLength refuses a default too long, as each lowers
// from {type: string, enum: [ab, abc], maxLength: 2} and {enum: [ab, abc, 1],
// maxLength: 2}, and judges no member of another kind, so 1 is admitted.
func TestValidate_AStringBoundJudgesTheTextMembersOfAValueSet(t *testing.T) {
	t.Parallel()
	bound := lengths(0, 2)
	literal := func(id ir.TypeID, value *ir.Value) *ir.Literal {
		return &ir.Literal{ID: id, Value: *value, Provenance: provAt(string(id))}
	}
	enum := &ir.Enum{ID: "type/texts", ValueType: ir.PrimitiveString, Closed: true, Constraints: bound, Provenance: provAt("type/texts"),
		Members: []ir.EnumMember{{ID: "enummember/texts/ab", Value: *text("ab")}, {ID: "enummember/texts/abc", Value: *text("abc")}}}
	literals := []ir.TypeDef{literal("type/ab", text("ab")), literal("type/abc", text("abc")), literal("type/one", number("1"))}
	union := &ir.Union{ID: "type/mixed", Exclusive: true, Closed: true, Constraints: bound, Provenance: provAt("type/mixed")}
	for _, member := range literals {
		union.Variants = append(union.Variants, ir.Variant{Type: ir.TypeRef{Target: member.Common().ID}})
	}
	for _, tc := range []struct {
		name     string
		target   ir.TypeID
		nullable bool
		value    *ir.Value
		refused  bool
	}{
		{"a string enum's member past its maxLength", enum.ID, false, text("abc"), true},
		{"a string enum's member within it", enum.ID, false, text("ab"), false},
		{"null where the reference to the enum admits it", enum.ID, true, null(), false},
		{"a union of literals' text member past its maxLength", union.ID, false, text("abc"), true},
		{"a union of literals' text member within it", union.ID, false, text("ab"), false},
		{"a union of literals' number member, which no length bounds", union.ID, false, number("1"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := admissionDoc(ir.TypeRef{Target: tc.target, Nullable: tc.nullable}, tc.value)
			doc.Types[enum.ID], doc.Types[union.ID] = enum, union
			for _, member := range literals {
				doc.Types[member.Common().ID] = member
			}
			got := found(t, doc, defaultCode)
			if !tc.refused {
				assert.Empty(t, got)
				return
			}
			if assert.Len(t, got, 1) {
				assert.Equal(t, "property/a/v", got[0].Node)
			}
		})
	}
}

// TestValidate_AnExternalTypeIsNotJudged pins that a value of an external type,
// which the IR describes by an identity alone, draws nothing, null included.
func TestValidate_AnExternalTypeIsNotJudged(t *testing.T) {
	t.Parallel()
	for _, value := range []*ir.Value{null(), {Kind: ir.ValueBool, Bool: true}} {
		doc := admissionDoc(ir.TypeRef{Target: "type/external"}, value)
		doc.Types["type/external"] = &ir.External{ID: "type/external", Identity: "erlang:pid", Provenance: provAt("type/external")}
		assert.Empty(t, found(t, doc, defaultCode), "%v", value.Kind)
	}
}

// TestValidate_NullIsJudgedByAUnionsVariants pins null under a union: admitted
// where a variant's reference admits it, though the reference to the union
// does not, and reported where none does.
func TestValidate_NullIsJudgedByAUnionsVariants(t *testing.T) {
	t.Parallel()
	nullableText := ir.TypeRef{Target: stringT.Target, Nullable: true}
	for _, tc := range []struct {
		name    string
		variant ir.TypeRef
		refused bool
	}{
		{"a variant admitting null", nullableText, false},
		{"no variant admitting null", stringT, true},
	} {
		doc := admissionDoc(ir.TypeRef{Target: "type/nullUnion"}, null())
		doc.Types["type/nullUnion"] = &ir.Union{ID: "type/nullUnion", Exclusive: true, Closed: true, Provenance: provAt("type/nullUnion"),
			Variants: []ir.Variant{{Type: tc.variant}, {Type: intT}}}
		got := found(t, doc, defaultCode)
		assert.Equal(t, tc.refused, len(got) == 1, tc.name)
	}
}

// TestValidate_AValueOfAnotherKindThanAHeuristicShapeDrawsNothing pins a
// default of another kind than a model or list a heuristic shaped
// (Provenance.Inferred): the source may admit every kind, so it draws nothing,
// while the same node unmarked refuses it, and one of the node's own kind is
// still judged.
func TestValidate_AValueOfAnotherKindThanAHeuristicShapeDrawsNothing(t *testing.T) {
	t.Parallel()
	shaped := ir.Provenance{Pointer: "/shaped", Inferred: "kind-inference"}
	for _, tc := range []struct {
		name    string
		node    ir.TypeDef
		value   *ir.Value
		refused bool
	}{
		{"a string against a shaped model", &ir.Model{ID: "type/n", Provenance: shaped}, text("s"), false},
		{"a string against a shaped list", &ir.List{ID: "type/n", ElementType: stringT, Provenance: shaped}, text("s"), false},
		{"null against a shaped model", &ir.Model{ID: "type/n", Provenance: shaped}, null(), false},
		{"null against an unmarked model", &ir.Model{ID: "type/n", Provenance: provAt("type/n")}, null(), true},
		{"a string against an unmarked model", &ir.Model{ID: "type/n", Provenance: provAt("type/n")}, text("s"), true},
		{"a list holding no string against a shaped list", &ir.List{ID: "type/n", ElementType: stringT, Provenance: shaped},
			&ir.Value{Kind: ir.ValueList, List: []ir.Value{*number("1")}}, true},
	} {
		doc := admissionDoc(ir.TypeRef{Target: "type/n"}, tc.value)
		doc.Types["type/n"] = tc.node
		got := found(t, doc, defaultCode)
		assert.Equal(t, tc.refused, len(got) == 1, tc.name)
	}
}

// TestValidate_ValuesPastTheJudgmentBudgetGoUnjudged holds the run's value
// judgments to their budget, over three defaults typed by a oneOf of two
// models, the last of which it refuses, at every budget up to the one judging
// them all: the value a budget runs out at draws one pass/budget-exceeded
// warning, the values before it are judged and those after it are not, the
// refused one among them. Validate's own budget judges every one.
func TestValidate_ValuesPastTheJudgmentBudgetGoUnjudged(t *testing.T) {
	t.Parallel()
	union := ir.TypeRef{Target: "type/S"}
	doc := admissionDocOf(property("property/a/1", union, defaulted(object("bar", number("2")))),
		property("property/a/2", union, defaulted(object("foo", text("x")))), property("property/a/3", union, defaulted(object())))
	whole := passes.ValueFindingsWithin(doc, passes.MaxValueJudgments)
	require.Equal(t, []string{defaultCode}, irtest.DiagnosticCodes(whole))
	require.Equal(t, "property/a/3", whole[0].Provenance.Node)
	assert.Equal(t, whole, withCode(validated(t, doc), defaultCode), "Validate judges every value")
	assert.Empty(t, withCode(validated(t, doc), budgetCode))

	var ranOut []string
	for judgments := 0; ; judgments++ {
		require.Less(t, judgments, 64, "three defaults judged in so few judgments")
		findings := passes.ValueFindingsWithin(doc, judgments)
		if cmp.Diff(whole, findings) == "" {
			break
		}
		require.Equal(t, []string{budgetCode}, irtest.DiagnosticCodes(findings), "at %d judgments", judgments)
		finding := findings[0]
		assert.Equal(t, ir.SeverityWarning, finding.Severity)
		assert.Equal(t, ir.Provenance{Pointer: jsontext.Pointer("/" + finding.Provenance.Node), Node: finding.Provenance.Node},
			finding.Provenance, "the finding carries its value's provenance, with the node set")
		assert.Contains(t, finding.Message, strconv.Itoa(passes.MaxValueJudgments))
		assert.Contains(t, finding.Message, "trim large examples")
		ranOut = append(ranOut, finding.Provenance.Node)
	}
	assert.Equal(t, []string{"property/a/1", "property/a/2", "property/a/3"}, slices.Compact(slices.Clone(ranOut)),
		"each budget runs out at a value no earlier than a smaller one does: %v", ranOut)
}

// TestValidate_DiscriminatorTagChecksShareTheValueJudgmentBudget pins that
// checkVariantTags spends from the run's shared value judgment budget: when
// admitsText runs out of budget on a catch-all key or value type, it records
// one pass/budget-exceeded warning at the union's provenance, suppresses any
// false tag refusal, leaves later defaults unjudged, and checkValues emits
// that warning once and never twice.
func TestValidate_DiscriminatorTagChecksShareTheValueJudgmentBudget(t *testing.T) {
	t.Parallel()
	uuidID := ir.PrimitiveTypeID(ir.PrimitiveUUID)
	for _, tc := range []struct {
		name  string
		build func() *ir.Document
	}{
		{"catch-all key type exhausts budget", func() *ir.Document {
			doc := modelOf(property("property/a/bad", intT, defaulted(text("nope"))))
			doc.Types[uuidID] = &ir.Primitive{ID: uuidID, PrimitiveKind: ir.PrimitiveUUID}
			doc.Types["type/v"] = &ir.Map{ID: "type/v", Key: &ir.TypeRef{Target: uuidID}, Value: stringT}
			doc.Types["type/u"] = &ir.Union{
				ID: "type/u", Provenance: ir.Provenance{Source: 2, Pointer: "/components/schemas/U"},
				Variants:      []ir.Variant{{Type: ir.TypeRef{Target: "type/v"}}},
				Discriminator: &ir.Discriminator{PropertyName: "kind", Mapping: map[string]ir.TypeID{"v": "type/v"}},
			}
			return doc
		}},
		{"catch-all value type exhausts budget", func() *ir.Document {
			doc := modelOf(property("property/a/bad", intT, defaulted(text("nope"))))
			doc.Types["type/v"] = &ir.Model{
				ID:                   "type/v",
				AdditionalProperties: &ir.AdditionalProperties{Value: &ir.TypeRef{Target: intT.Target}},
			}
			doc.Types["type/u"] = &ir.Union{
				ID: "type/u", Provenance: ir.Provenance{Source: 2, Pointer: "/components/schemas/U"},
				Variants:      []ir.Variant{{Type: ir.TypeRef{Target: "type/v"}}},
				Discriminator: &ir.Discriminator{PropertyName: "kind", Mapping: map[string]ir.TypeID{"v": "type/v"}},
			}
			return doc
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc := tc.build()
			whole := passes.DiscriminatorAndValueFindingsWithin(doc, passes.MaxValueJudgments)
			require.Equal(t, []string{refusesTag, defaultCode}, irtest.DiagnosticCodes(whole))

			exhausted := passes.DiscriminatorAndValueFindingsWithin(doc, 0)
			require.Equal(t, []string{budgetCode}, irtest.DiagnosticCodes(exhausted),
				"budget exhaustion in admitsText emits one pass/budget-exceeded warning and never twice")
			assert.Equal(t, ir.SeverityWarning, exhausted[0].Severity)
			assert.Equal(t, ir.Provenance{Source: 2, Pointer: "/components/schemas/U", Node: "type/u"}, exhausted[0].Provenance)
		})
	}
}

// TestValidate_ManyDefaultsOverAOneOfOfManyModelsStayWithinTheBudget holds
// the run's value judgments to a bound valid documents do not meet: 1,000
// defaults, each typed by a oneOf of 2,000 models, each model requiring a
// member of its own and each default holding one, are judged whole, every one
// admitted and none past the budget.
func TestValidate_ManyDefaultsOverAOneOfOfManyModelsStayWithinTheBudget(t *testing.T) {
	t.Parallel()
	const models, defaults = 2000, 1000
	union := &ir.Union{ID: "type/U", Exclusive: true, Closed: true, Provenance: provAt("type/U")}
	properties := make([]ir.Property, 0, defaults)
	for j := range defaults {
		member := fmt.Sprintf("k%d", j%models)
		properties = append(properties, property(fmt.Sprintf("property/a/p%d", j), ir.TypeRef{Target: union.ID},
			defaulted(object(member, text("x")))))
	}
	doc := modelOf(properties...)
	doc.Types[ir.PrimitiveTypeID(ir.PrimitiveString)] = &ir.Primitive{ID: ir.PrimitiveTypeID(ir.PrimitiveString), PrimitiveKind: ir.PrimitiveString}
	for i := range models {
		id := ir.TypeID(fmt.Sprintf("type/M%d", i))
		name := fmt.Sprintf("k%d", i)
		doc.Types[id] = &ir.Model{ID: id, Provenance: provAt(string(id)), Properties: []ir.Property{{
			ID: ir.PropertyID("property/M" + strconv.Itoa(i) + "/" + name), WireName: name, Type: stringT, Required: true,
			Provenance: provAt("property/M" + strconv.Itoa(i) + "/" + name)}}}
		union.Variants = append(union.Variants, ir.Variant{Type: ir.TypeRef{Target: id}})
	}
	doc.Types[union.ID] = union
	assert.Empty(t, passes.ValueFindingsWithin(doc, passes.MaxValueJudgments))
}

// TestValidate_EnumMemberChecksShareTheValueJudgmentBudget pins that
// checkMembersOutsideBounds spends from the run's shared value judgment budget:
// exhausting the budget during enum member checking records one
// pass/budget-exceeded warning at the enum's provenance, suppresses partial
// pass/enum-value-out-of-bounds warnings, and leaves later defaults unjudged.
func TestValidate_EnumMemberChecksShareTheValueJudgmentBudget(t *testing.T) {
	t.Parallel()
	doc := modelOf(property("property/a/bad", intT, defaulted(text("nope"))))
	doc.Types["type/e"] = &ir.Enum{
		ID:          "type/e",
		ValueType:   ir.PrimitiveString,
		Closed:      true,
		Constraints: &ir.Constraints{MaxLength: new(int64(2))},
		Provenance:  ir.Provenance{Source: 3, Pointer: "/components/schemas/E"},
		Members: []ir.EnumMember{
			{ID: "enum-member/e/a", Value: *text("a")},
			{ID: "enum-member/e/long", Value: *text("long")},
		},
	}

	whole := passes.EnumAndValueFindingsWithin(doc, passes.MaxValueJudgments)
	require.Equal(t, []string{memberBoundsCode, defaultCode}, irtest.DiagnosticCodes(whole))

	exhausted := passes.EnumAndValueFindingsWithin(doc, 0)
	require.Equal(t, []string{budgetCode}, irtest.DiagnosticCodes(exhausted))
	assert.Equal(t, ir.SeverityWarning, exhausted[0].Severity)
	assert.Equal(t, ir.Provenance{Source: 3, Pointer: "/components/schemas/E", Node: "type/e"}, exhausted[0].Provenance)
}

// TestValidate_BudgetExhaustionDoesNotDependOnDeclarationOrder pins that
// checkValues visits model properties, services, headers, parameters, and
// operations in canonical ID order so budget exhaustion reports the exact same
// site regardless of declaration order.
func TestValidate_BudgetExhaustionDoesNotDependOnDeclarationOrder(t *testing.T) {
	t.Parallel()
	union := ir.TypeRef{Target: "type/S"}
	propA := property("property/a/a", union, defaulted(object("bar", number("2"))))
	propB := property("property/a/b", union, defaulted(object("foo", text("x"))))

	forwardProps := admissionDocOf(propA, propB)
	reversedProps := admissionDocOf(propB, propA)
	for judgments := range 20 {
		assert.Empty(t, cmp.Diff(
			passes.ValueFindingsWithin(forwardProps, judgments),
			passes.ValueFindingsWithin(reversedProps, judgments),
		), "property order at %d judgments (-forward +reversed)", judgments)
	}

	makeOpsDoc := func(reverse bool) *ir.Document {
		doc := admissionDocOf()
		headerA := ir.Header{Property: property("property/h/a", union, defaulted(object("bar", number("2"))))}
		headerB := ir.Header{Property: property("property/h/b", union, defaulted(object("foo", text("x"))))}
		paramA := ir.Parameter{ID: "parameter/op/a", Type: union, Default: object("bar", number("2")), Provenance: provAt("parameter/op/a")}
		paramB := ir.Parameter{ID: "parameter/op/b", Type: union, Default: object("foo", text("x")), Provenance: provAt("parameter/op/b")}
		opA := ir.Operation{
			ID: "operation/a", Provenance: provAt("operation/a"),
			Params:    []ir.Parameter{paramA, paramB},
			Responses: []ir.Response{{Headers: []ir.Header{headerA, headerB}}},
		}
		opB := ir.Operation{
			ID: "operation/b", Provenance: provAt("operation/b"),
			Params:    []ir.Parameter{paramB, paramA},
			Responses: []ir.Response{{Headers: []ir.Header{headerB, headerA}}},
		}
		svcA := ir.Service{ID: "service/a", Groups: []ir.OperationGroup{{ID: "group/a", Operations: []ir.Operation{opA}}}}
		svcB := ir.Service{ID: "service/b", Groups: []ir.OperationGroup{{ID: "group/b", Operations: []ir.Operation{opB}}}}
		if reverse {
			opA.Params = []ir.Parameter{paramB, paramA}
			opA.Responses[0].Headers = []ir.Header{headerB, headerA}
			svcA.Groups[0].Operations = []ir.Operation{opA}
			doc.Services = []ir.Service{svcB, svcA}
		} else {
			doc.Services = []ir.Service{svcA, svcB}
		}
		return doc
	}
	forwardOps, reversedOps := makeOpsDoc(false), makeOpsDoc(true)
	for judgments := range 40 {
		assert.Empty(t, cmp.Diff(
			passes.ValueFindingsWithin(forwardOps, judgments),
			passes.ValueFindingsWithin(reversedOps, judgments),
		), "service/operation/param/header order at %d judgments (-forward +reversed)", judgments)
	}
}
