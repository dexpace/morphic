// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// IsMetadataJSONField reports whether name is a JSON object member of a [TypeDef]
// encoding that carries placement, naming, documentation, or non-admission
// metadata rather than which values the type admits. A caller scanning JSON
// tokens skips "name" only when its value is a [Naming] object, because
// [Encoding.Name], [ObjectField.Name], and [ConstructorValue.Name] are strings
// carrying meaning.
func IsMetadataJSONField(name string) bool {
	switch name {
	case "id", "name", "namespace", "anonymous", "docs", "tags", "sensitive",
		"access", "deprecation", "availability", "wireNameByFormat",
		"mediaTypeHint", "xml", "examples", "instantiation", "provenance",
		"discriminatorValue", "secret", "visibility", "clientOptional",
		"defaultAdded", "patternMessage", "inferred", "isInferred":
		return true
	default:
		return false
	}
}

// AsBareAlias reports whether typeDef is a non-nil [*Scalar] or [*Model] with
// a non-nil, non-nullable Base and no other admission-bearing fields set,
// returning its Base reference without allocating.
func AsBareAlias(typeDef TypeDef) (TypeRef, bool) {
	switch typed := typeDef.(type) {
	case *Scalar:
		return bareScalarAlias(typed)
	case *Model:
		return bareModelAlias(typed)
	case *Primitive, *Union, *Enum, *List, *Map, *Tuple, *Literal, *External, *Any:
		return TypeRef{}, false
	default:
		return TypeRef{}, false
	}
}

// bareScalarAlias checks whether scalar adds no admission-bearing facts beyond
// a non-nullable Base.
func bareScalarAlias(scalar *Scalar) (TypeRef, bool) {
	if scalar == nil || scalar.Base == nil || scalar.Base.Nullable {
		return TypeRef{}, false
	}
	if len(scalar.Unmodeled) > 0 || !scalar.Constraints.holdsNothing() {
		return TypeRef{}, false
	}
	if scalar.Encoding != nil && *scalar.Encoding != (Encoding{}) {
		return TypeRef{}, false
	}
	return *scalar.Base, true
}

// bareModelAlias checks whether model adds no admission-bearing facts beyond a
// non-nullable Base.
func bareModelAlias(model *Model) (TypeRef, bool) {
	if model == nil || model.Base == nil || model.Base.Nullable {
		return TypeRef{}, false
	}
	if len(model.Unmodeled) > 0 || len(model.Properties) > 0 || len(model.RequiredProperties) > 0 ||
		len(model.Implements) > 0 || len(model.Mixins) > 0 || model.AdditionalProperties != nil ||
		model.AdditionalPropertiesMode != AdditionalUnspecified || !model.Constraints.holdsNothing() ||
		model.Abstract || model.Positional || len(model.ExtensionRanges) > 0 ||
		model.Discriminator != nil || model.InputOnly {
		return TypeRef{}, false
	}
	return *model.Base, true
}
