// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// allTypeKinds lists every concrete TypeKind declared by ir.
var allTypeKinds = []ir.TypeKind{
	ir.KindPrimitive, ir.KindScalar, ir.KindModel, ir.KindUnion, ir.KindEnum,
	ir.KindList, ir.KindMap, ir.KindTuple, ir.KindLiteral, ir.KindExternal, ir.KindAny,
}

// jsonMemberNames returns the JSON member names of structType, descending into
// anonymous embedded structs.
func jsonMemberNames(structType reflect.Type) map[string]reflect.Type {
	members := map[string]reflect.Type{}
	for field := range structType.Fields() {
		if field.Anonymous && field.Type.Kind() == reflect.Struct {
			maps.Copy(members, jsonMemberNames(field.Type))
			continue
		}
		tag := field.Tag.Get("json")
		if tag == "" || tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		members[name] = field.Type
	}
	return members
}

// TestTypeDefMembers_AreAllClassified pins every JSON member of TypeCommon,
// every concrete TypeDef kind, and the nested admission-bearing structs
// reachable from a TypeDef as either placing (IsMetadataJSONField) or meaning,
// with zero overlap, zero stale names, and zero unintended collisions.
func TestTypeDefMembers_AreAllClassified(t *testing.T) {
	t.Parallel()
	meaningMembers := map[string]bool{
		"abstract": true, "additionalPropertiesMode": true, "additionalProperties": true, "args": true,
		"base": true, "bool": true, "bytes": true, "closed": true, "constraints": true,
		"constructor": true, "contentType": true, "decodeOnlyRoutes": true, "default": true,
		"discriminator": true, "elementType": true, "elementTypes": true, "encoding": true,
		"envelope": true, "envelopeValueName": true, "event": true, "eventHeader": true,
		"eventPayload": true, "exclusive": true, "exclusiveMax": true, "exclusiveMin": true,
		"extensionOf": true, "extensionRanges": true, "fallbackMember": true, "flags": true,
		"flatten": true, "from": true, "identity": true, "implements": true, "location": true,
		"inputOnly": true, "key": true, "kind": true, "list": true, "mapping": true,
		"max": true, "maxItems": true, "maxLength": true, "maxProperties": true,
		"mediaType": true, "member": true, "members": true, "min": true, "minItems": true,
		"minLength": true, "minProperties": true, "minVersion": true, "mixins": true,
		"multipleOf": true, "nullable": true, "number": true, "object": true, "package": true,
		"pattern": true, "patterns": true, "positional": true, "precision": true,
		"presence": true, "primitiveKind": true, "properties": true, "property": true,
		"propertyName": true, "reason": true, "ref": true, "required": true, "requiredProperties": true,
		"rest": true, "root": true, "scalar": true, "scale": true, "schema": true,
		"segments": true, "string": true, "target": true, "targets": true, "terminal": true,
		"to": true, "tupleElementIndex": true, "type": true, "uniqueItems": true,
		"unmodeled": true, "value": true, "valueFrom": true, "valueType": true,
		"variants": true, "wireID": true, "wireName": true, "wireTagged": true, "wireType": true,
	}

	seenMembers := map[string]bool{}
	inspectStruct := func(structType reflect.Type) {
		for member, fieldType := range jsonMemberNames(structType) {
			seenMembers[member] = true
			if member == "name" && fieldType == reflect.TypeFor[string]() {
				// Encoding.Name, ObjectField.Name, ConstructorValue.Name are string meaning fields;
				// token scanners skip "name" only when its value is a Naming object.
				assert.True(t, ir.IsMetadataJSONField(member), "%s.%s", structType.Name(), member)
				continue
			}
			isPlacing := ir.IsMetadataJSONField(member)
			isMeaning := meaningMembers[member]
			assert.NotEqual(t, isPlacing, isMeaning,
				"%s.%s must be classified as either placing or meaning, not both or neither (placing=%t, meaning=%t)",
				structType.Name(), member, isPlacing, isMeaning)
		}
	}

	for _, kind := range allTypeKinds {
		typeDef, ok := ir.NewTypeDef(kind)
		require.True(t, ok, "kind %s", kind)
		inspectStruct(reflect.TypeOf(typeDef).Elem())
	}
	for _, nested := range []reflect.Type{
		reflect.TypeFor[ir.Property](),
		reflect.TypeFor[ir.Variant](),
		reflect.TypeFor[ir.EnumMember](),
		reflect.TypeFor[ir.TypeRef](),
		reflect.TypeFor[ir.UnmodeledEntry](),
		reflect.TypeFor[ir.Constraints](),
		reflect.TypeFor[ir.Encoding](),
		reflect.TypeFor[ir.Discriminator](),
		reflect.TypeFor[ir.AdditionalProperties](),
		reflect.TypeFor[ir.PatternProperty](),
		reflect.TypeFor[ir.WireIDRange](),
		reflect.TypeFor[ir.EventInfo](),
		reflect.TypeFor[ir.Parameter](),
		reflect.TypeFor[ir.PropertyPath](),
		reflect.TypeFor[ir.Value](),
		reflect.TypeFor[ir.ObjectField](),
		reflect.TypeFor[ir.ConstructorValue](),
		reflect.TypeFor[ir.ValueRef](),
	} {
		inspectStruct(nested)
	}

	// Ensure no stale meaning member remains unclassified.
	for _, member := range slices.Sorted(maps.Keys(meaningMembers)) {
		assert.True(t, seenMembers[member], "meaningMembers lists %q, which no inspected TypeDef struct declares", member)
	}
	assert.False(t, ir.IsMetadataJSONField("nonexistentMember"))
}

// populatedPlacingCommon returns a TypeCommon with every placing field set and
// Unmodeled empty.
func populatedPlacingCommon() ir.TypeCommon {
	return ir.TypeCommon{
		ID:               "type/example",
		Name:             ir.Naming{Source: "Example", Canonical: "Example", Hint: "example", Aliases: []string{"Ex"}},
		Namespace:        []string{"ns"},
		Anonymous:        true,
		Docs:             ir.Docs{Summary: "summary", Description: "desc"},
		Tags:             []string{"tag"},
		Sensitive:        true,
		Access:           "internal",
		Deprecation:      &ir.Deprecation{Message: "old"},
		Availability:     &ir.Availability{Added: []string{"1.0"}},
		WireNameByFormat: map[string]string{"xml": "ex"},
		MediaTypeHint:    "application/json",
		XML:              &ir.XMLHints{Name: "ex"},
		Examples:         []ir.Example{{Name: "one"}},
		Instantiation:    &ir.TemplateInstantiation{Template: "Box"},
		Provenance:       ir.Provenance{Pointer: "/components/schemas/Example"},
	}
}

// TestAsBareAlias_AgreesWithPlacingClassification pins AsBareAlias for Scalar,
// Model, all other TypeDef kinds, nil/typed-nil inputs, every placing field,
// and every non-Base meaning field, verified against reflect field counts.
func TestAsBareAlias_AgreesWithPlacingClassification(t *testing.T) {
	t.Parallel()
	target := ir.TypeRef{Target: "type/target"}

	// Bare scalar and bare model with all placing fields populated are still bare.
	bareScalar := &ir.Scalar{TypeCommon: populatedPlacingCommon(), Base: &target}
	got, ok := ir.AsBareAlias(bareScalar)
	assert.True(t, ok, "scalar with placing fields only")
	assert.Equal(t, target, got)

	bareScalarEmptySub := &ir.Scalar{Base: &target, Constraints: &ir.Constraints{}, Encoding: &ir.Encoding{}}
	got, ok = ir.AsBareAlias(bareScalarEmptySub)
	assert.True(t, ok, "scalar with zero Constraints and zero Encoding")
	assert.Equal(t, target, got)

	bareModel := &ir.Model{TypeCommon: populatedPlacingCommon(), Base: &target, DiscriminatorValue: "dog"}
	got, ok = ir.AsBareAlias(bareModel)
	assert.True(t, ok, "model with placing fields and DiscriminatorValue only")
	assert.Equal(t, target, got)

	// Nil, typed-nil, missing/nullable Base, and non-alias TypeDef kinds are not bare.
	assertNotBare := func(name string, typeDef ir.TypeDef) {
		gotRef, isBare := ir.AsBareAlias(typeDef)
		assert.False(t, isBare, name)
		assert.Zero(t, gotRef, name)
	}
	assertNotBare("untyped nil", nil)
	assertNotBare("typed nil scalar", (*ir.Scalar)(nil))
	assertNotBare("typed nil model", (*ir.Model)(nil))
	assertNotBare("scalar without base", &ir.Scalar{})
	assertNotBare("scalar with nullable base", &ir.Scalar{Base: &ir.TypeRef{Target: "type/target", Nullable: true}})
	assertNotBare("model without base", &ir.Model{})
	assertNotBare("model with nullable base", &ir.Model{Base: &ir.TypeRef{Target: "type/target", Nullable: true}})
	for _, kind := range allTypeKinds {
		if kind == ir.KindScalar || kind == ir.KindModel {
			continue
		}
		typeDef, ok := ir.NewTypeDef(kind)
		require.True(t, ok)
		assertNotBare("kind "+string(kind), typeDef)
	}

	// Every non-Base meaning field on Scalar makes AsBareAlias false.
	scalarMutations := map[string]func(*ir.Scalar){
		"Unmodeled":          func(s *ir.Scalar) { s.Unmodeled = ir.Unmodeled{"k": {Reason: ir.ReasonValidationOnly}} },
		"Constraints":        func(s *ir.Scalar) { s.Constraints = &ir.Constraints{MinLength: new(int64(1))} },
		"Encoding.Name":      func(s *ir.Scalar) { s.Encoding = &ir.Encoding{Name: "base64"} },
		"Encoding.WireType":  func(s *ir.Scalar) { s.Encoding = &ir.Encoding{WireType: &target} },
		"Encoding.MediaType": func(s *ir.Scalar) { s.Encoding = &ir.Encoding{MediaType: "application/json"} },
		"Encoding.Schema":    func(s *ir.Scalar) { s.Encoding = &ir.Encoding{Schema: &target} },
	}
	for name, mutate := range scalarMutations {
		candidate := &ir.Scalar{Base: &target}
		mutate(candidate)
		assertNotBare("scalar."+name, candidate)
	}

	// Every non-Base meaning field on Model makes AsBareAlias false.
	modelMutations := map[string]func(*ir.Model){
		"Unmodeled":                func(m *ir.Model) { m.Unmodeled = ir.Unmodeled{"k": {Reason: ir.ReasonValidationOnly}} },
		"Properties":               func(m *ir.Model) { m.Properties = []ir.Property{{WireName: "a"}} },
		"RequiredProperties":       func(m *ir.Model) { m.RequiredProperties = []string{"a"} },
		"Implements":               func(m *ir.Model) { m.Implements = []ir.TypeRef{target} },
		"Mixins":                   func(m *ir.Model) { m.Mixins = []ir.TypeRef{target} },
		"AdditionalProperties":     func(m *ir.Model) { m.AdditionalProperties = &ir.AdditionalProperties{Value: &target} },
		"AdditionalPropertiesMode": func(m *ir.Model) { m.AdditionalPropertiesMode = ir.AdditionalClosed },
		"Constraints":              func(m *ir.Model) { m.Constraints = &ir.Constraints{MinProperties: new(int64(1))} },
		"Abstract":                 func(m *ir.Model) { m.Abstract = true },
		"Positional":               func(m *ir.Model) { m.Positional = true },
		"ExtensionRanges":          func(m *ir.Model) { m.ExtensionRanges = []ir.WireIDRange{{From: 1, To: 2}} },
		"Discriminator":            func(m *ir.Model) { m.Discriminator = &ir.Discriminator{PropertyName: "kind"} },
		"InputOnly":                func(m *ir.Model) { m.InputOnly = true },
	}
	for name, mutate := range modelMutations {
		candidate := &ir.Model{Base: &target}
		mutate(candidate)
		assertNotBare("model."+name, candidate)
	}

	// Verify that every direct field of Scalar and Model is accounted for.
	for field := range reflect.TypeFor[ir.Scalar]().Fields() {
		if field.Anonymous || field.Name == "Base" {
			continue
		}
		_, testedDirect := scalarMutations[field.Name]
		_, testedSub := scalarMutations[field.Name+".Name"]
		assert.True(t, testedDirect || testedSub, "Scalar.%s must be tested in scalarMutations", field.Name)
	}
	for field := range reflect.TypeFor[ir.Model]().Fields() {
		if field.Anonymous || field.Name == "Base" || field.Name == "DiscriminatorValue" {
			continue
		}
		_, tested := modelMutations[field.Name]
		assert.True(t, tested, "Model.%s must be tested in modelMutations", field.Name)
	}
}

// TestAsBareAlias_AllocatesNothing pins zero allocations for AsBareAlias on
// both Scalar and Model. Not parallel: AllocsPerRun measures global
// allocations.
func TestAsBareAlias_AllocatesNothing(t *testing.T) {
	target := ir.TypeRef{Target: "type/target"}
	scalar := &ir.Scalar{TypeCommon: populatedPlacingCommon(), Base: &target}
	model := &ir.Model{TypeCommon: populatedPlacingCommon(), Base: &target, DiscriminatorValue: "cat"}

	assert.Zero(t, testing.AllocsPerRun(20, func() { _, _ = ir.AsBareAlias(scalar) }), "scalar")
	assert.Zero(t, testing.AllocsPerRun(20, func() { _, _ = ir.AsBareAlias(model) }), "model")
}
