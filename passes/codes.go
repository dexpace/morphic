// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes

// Diagnostic codes emitted by passes in this package. Referential integrity and
// structural codes shared with ir/irverify keep their ir/ namespace (GitHub #575).
const (
	// CodeAmbiguousAlias reports a model property alias that resolves to more
	// than one property on the wire.
	CodeAmbiguousAlias = "pass/ambiguous-alias"
	// CodeArgsOutsideGraphQL reports field arguments on a property of a model
	// that no operation with a GraphQL binding reaches.
	CodeArgsOutsideGraphQL = "pass/args-outside-graphql"
	// CodeBudgetExceeded reports that value admission checks exhausted their
	// per-run judgment budget, leaving subsequent values unchecked.
	CodeBudgetExceeded = "pass/budget-exceeded"
	// CodeCompositionCycle reports a type that lies on a cycle of bases and
	// mixins.
	CodeCompositionCycle = "pass/composition-cycle"
	// CodeDiscriminatorMissingVariant reports a discriminator route targeting a
	// type that is not a variant or subtype of the discriminated type.
	CodeDiscriminatorMissingVariant = "pass/discriminator-missing-variant"
	// CodeDiscriminatorTagNotAdmitted reports a union variant that admits no
	// payload carrying the discriminator's tag: a type of its composition,
	// itself included, holds no member of the tag's name and refuses one by
	// its closure.
	CodeDiscriminatorTagNotAdmitted = "pass/discriminator-tag-not-admitted"
	// CodeDiscriminatorUnknownProperty reports a discriminator referencing a
	// property ID not exposed by the discriminated model.
	CodeDiscriminatorUnknownProperty = "pass/discriminator-unknown-property"
	// CodeDiscriminatorUnmappedVariant reports a union's variant or a model's
	// subtype that no mapping entry, decode-only route or default of the
	// discriminator names.
	CodeDiscriminatorUnmappedVariant = "pass/discriminator-unmapped-variant"
	// CodeDuplicateEnumMemberID reports two members of the same enum sharing an
	// ID.
	CodeDuplicateEnumMemberID = "pass/duplicate-enum-member-id"
	// CodeDuplicateWireName reports two properties of the same model sharing a
	// wire name.
	CodeDuplicateWireName = "pass/duplicate-wire-name"
	// CodeEnumValueOutOfBounds reports an enum member whose value violates the
	// enum's declared constraints.
	CodeEnumValueOutOfBounds = "pass/enum-value-out-of-bounds"
	// CodeExclusiveUnionRepeatedVariant reports an exclusive union listing the
	// same target type more than once.
	CodeExclusiveUnionRepeatedVariant = "pass/exclusive-union-repeated-variant"
	// CodeIdempotencyTokenMismatch reports an operation declaring only one half
	// of its idempotency token configuration.
	CodeIdempotencyTokenMismatch = "pass/idempotency-token-mismatch"
	// CodeInclusiveUnionRedundantVariant reports an inclusive union listing the
	// same target type more than once.
	CodeInclusiveUnionRedundantVariant = "pass/inclusive-union-redundant-variant"
	// CodeInvalidDefaultValue reports a default value that its declared type or
	// constraints do not admit.
	CodeInvalidDefaultValue = "pass/invalid-default-value"
	// CodeInvalidExampleValue reports an example value that its declared type or
	// constraints do not admit.
	CodeInvalidExampleValue = "pass/invalid-example-value"
	// CodeMessageNotInChannel reports a messaging operation binding referencing a
	// message not listed on its channel.
	CodeMessageNotInChannel = "pass/message-not-in-channel"
	// CodeNameCollision reports entities in the same scope whose neutral names
	// may collide when rendered by a target.
	CodeNameCollision = "pass/name-collision"
	// CodeNameWithoutWords reports an entity whose name contains no word
	// characters, so targets must render it from character names.
	CodeNameWithoutWords = "pass/name-without-words"
	// CodeOnewayWithResponses reports a one-way operation that also declares
	// responses, a default among them.
	CodeOnewayWithResponses = "pass/oneway-with-responses"
	// CodeParamBindingMismatch reports an operation parameter binding mismatch,
	// duplicate binding, or reference to another operation's parameter.
	CodeParamBindingMismatch = "pass/param-binding-mismatch"
	// CodeParamUnbound reports an operation parameter that its protocol binding
	// places nowhere on the wire.
	CodeParamUnbound = "pass/param-unbound"
	// CodeUninhabitedType reports a type that admits no finite value because
	// every construction requires an infinite cycle of non-nullable types.
	CodeUninhabitedType = "pass/uninhabited-type"
	// CodeUnsatisfiableBounds reports constraints that admit no value of their
	// type.
	CodeUnsatisfiableBounds = "pass/unsatisfiable-bounds"
)
