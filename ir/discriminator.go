// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

// VariantNameRoute returns the tag the discriminator of union routes a variant
// of type td by where its Mapping is empty: the source name of the type
// (docs/ir/models.md#discriminator). It is false where union holds no
// discriminator, its Mapping holds an entry, or td is nil or carries no name,
// so no tag routes the variant by name. Every reader of a variant's name
// route asks it, so validation and the verifier read one rule.
func VariantNameRoute(union *Union, typeDef TypeDef) (string, bool) {
	if union == nil || union.Discriminator == nil || len(union.Discriminator.Mapping) > 0 || IsNilTypeDef(typeDef) {
		return "", false
	}
	name := typeDef.Common().Name.Source
	return name, name != ""
}
