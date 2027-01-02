// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// UnwrapDecorator returns the reference typeDef decorates, and false when typeDef is
// no decorator (docs/ir/annotations.md#decorators): an anonymous Model or
// Scalar whose Base is set and which says nothing about a value that its Base
// does not. Beside its identity it may set only the annotations a use site can
// hold, Availability and Unmodeled, so any other field it sets, one the IR
// gains included, keeps it a type of its own.
func UnwrapDecorator(typeDef TypeDef) (TypeRef, bool) {
	var base *TypeRef
	var common *TypeCommon
	switch node := typeDef.(type) {
	case *Model:
		if node == nil || !modelAddsNothing(node) {
			return TypeRef{}, false
		}
		base, common = node.Base, &node.TypeCommon
	case *Scalar:
		if node == nil || node.Constraints != nil || node.Encoding != nil {
			return TypeRef{}, false
		}
		base, common = node.Base, &node.TypeCommon
	case *Primitive, *Union, *Enum, *List, *Map, *Tuple, *Literal, *External, *Any:
	default:
	}
	if base == nil || !common.Anonymous || !annotatesOnly(common) {
		return TypeRef{}, false
	}
	return *base, true
}

// modelAddsNothing reports whether every field of model but its TypeCommon and
// Base is zero: no member, requirement, conformance, mixin, catch-all,
// closure, bound or tag of its own.
func modelAddsNothing(model *Model) bool {
	return len(model.Properties) == 0 && len(model.RequiredProperties) == 0 &&
		len(model.Implements) == 0 && len(model.Mixins) == 0 &&
		model.AdditionalProperties == nil && model.AdditionalPropertiesMode == AdditionalUnspecified && model.Constraints == nil &&
		!model.Abstract && !model.Positional && len(model.ExtensionRanges) == 0 &&
		model.Discriminator == nil && model.DiscriminatorValue == "" && !model.InputOnly
}

// annotatesOnly reports whether typeCommon sets nothing beyond a decorator's
// identity (ID, Name, Namespace, Anonymous, Provenance), the annotations a use
// site can hold (Docs, Deprecation, Examples), Availability, which no emitter
// interprets, and Unmodeled, whose entries an SDK acts on by reason and never
// by changing a type.
func annotatesOnly(typeCommon *TypeCommon) bool {
	return len(typeCommon.Tags) == 0 && !typeCommon.Sensitive && typeCommon.Access == "" &&
		len(typeCommon.WireNameByFormat) == 0 && typeCommon.MediaTypeHint == "" &&
		typeCommon.XML == nil && typeCommon.Instantiation == nil
}
