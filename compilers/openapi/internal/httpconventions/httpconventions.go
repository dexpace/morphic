// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package httpconventions

import (
	"github.com/dexpace/morphic/compilers/openapi/internal/irindex"
	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/ir"
)

// Infer fills what documentIndex's names imply, under each policy of
// policy it honours, and returns what the readings report. promoter is the
// run's promoter, whose keys a reading defers to, and documentIndex the
// document its lowerings built, whose service tree and registry are whole.
func Infer(policy Policy, promoter promotion.Promoter, documentIndex *irindex.Index) (diags []ir.Diagnostic) {
	chains := newAliasChainCache(promoter, documentIndex)
	for _, irOperation := range documentIndex.Operations {
		diags = append(diags, applyOperation(policy, promoter, chains, documentIndex, irOperation)...)
	}
	// Each member is read alone and none is reported, so the registry's order,
	// which no sort fixes here, decides nothing.
	for _, td := range documentIndex.Types {
		model, ok := td.(*ir.Model)
		if !ok || model == nil {
			continue
		}
		for i := range model.Properties {
			redact(policy.Secret, promoter, chains, &model.Properties[i])
		}
	}
	return diags
}

// applyOperation fills what irOperation's names imply: its idempotency token,
// the redaction of its parameters and of every header it declares, and the text
// of each of its header parameters and its responses' headers.
func applyOperation(policy Policy, promoter promotion.Promoter, chains *aliasChainCache, documentIndex *irindex.Index,
	irOperation *ir.Operation,
) []ir.Diagnostic {
	diags := idempotency(policy.Idempotency, documentIndex, irOperation)
	for i := range irOperation.Params {
		param := &irOperation.Params[i]
		redactUse(policy.Secret, promoter, chains, param.Name, param.Type, param.Unmodeled, &param.Secret, &param.Provenance)
	}
	diags = append(diags, httpDateParam(policy.HTTPDate, chains, documentIndex, irOperation)...)
	partHeaders := irindex.PartHeaders(irOperation.Request)
	for _, response := range irindex.Responses(irOperation) {
		for i := range response.Headers {
			redact(policy.Secret, promoter, chains, &response.Headers[i].Property)
			diags = append(diags, httpDate(policy.HTTPDate, chains, &response.Headers[i])...)
		}
		partHeaders = append(partHeaders, irindex.PartHeaders(response.Payload)...)
	}
	for _, hs := range partHeaders {
		for i := range hs {
			redact(policy.Secret, promoter, chains, &hs[i].Property)
		}
	}
	return diags
}

// chain is what the scalars from a type lead to: the primitive at the end of
// the chain, and whether a node along it names an encoding, asks for
// redaction, or writes a key the policy reads redaction from.
type chain struct {
	primitive       ir.PrimitiveKind
	encoded         bool
	sensitive       bool
	hasRedactionExt bool
}

// aliasChainCache remembers what each alias chain of a document leads to, once
// for the run, through the document's AliasChains index. Like that index, it
// is not safe for concurrent use.
type aliasChainCache struct {
	values *ir.AliasChainValues[chainAnswer]
}

// chainAnswer is what one chain leads to, and whether it ends at a primitive.
type chainAnswer struct {
	chain
	ok bool
}

// chainAnswerStep implements ir.AliasChainStep for chainAnswer.
type chainAnswerStep struct {
	promoter promotion.Promoter
}

// AtEnd reads the primitive at a chain's end.
func (step chainAnswerStep) AtEnd(_ ir.TypeID, typeDef ir.TypeDef) chainAnswer {
	primitive, ok := typeDef.(*ir.Primitive)
	if !ok {
		return chainAnswer{}
	}
	common := primitive.Common()
	return chainAnswer{primitive: primitive.PrimitiveKind, sensitive: common.Sensitive,
		hasRedactionExt: step.promoter.HasExtension(common.Unmodeled, promotion.TargetRedaction), ok: true}
}

// FromNext accumulates encoding, sensitivity, and redaction flags from scalar.
func (step chainAnswerStep) FromNext(scalar *ir.Scalar, next chainAnswer) chainAnswer {
	if !next.ok {
		return next
	}
	next.encoded = next.encoded || scalar.Encoding.Encodes()
	next.sensitive = next.sensitive || scalar.Sensitive
	next.hasRedactionExt = next.hasRedactionExt || step.promoter.HasExtension(scalar.Unmodeled, promotion.TargetRedaction)
	return next
}

// newAliasChainCache returns the memo of the answers for documentIndex's
// chains, a redaction key read as promoter reads it.
func newAliasChainCache(promoter promotion.Promoter, documentIndex *irindex.Index) *aliasChainCache {
	return &aliasChainCache{values: ir.NewAliasChainValues[chainAnswer](documentIndex.AliasChains(), chainAnswerStep{promoter: promoter})}
}

// read returns what the chain from id leads to, through each scalar's Base
// however many there are, and false where it ends at a type that is no
// primitive, at a type the registry does not hold, or meets a scalar twice.
func (memo *aliasChainCache) read(id ir.TypeID) (chain, bool) {
	answer, read := memo.values.ValueFor(id)
	return answer.chain, read && answer.ok
}
