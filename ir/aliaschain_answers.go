// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "slices"

// AliasChainAnswers holds a per-alias answer defined from the next alias's,
// settled once per alias over an [AliasChainIndex]: an alias's answer is a step
// from its own scalar and its Base target's answer, and the type a chain ends
// on answers for itself. Each alias steps once, and each end answers once,
// however many questions reach them. Like its index, it is not safe for
// concurrent use.
type AliasChainAnswers[T any] struct {
	index          *AliasChainIndex
	answerAtEnd    func(TypeID, TypeDef) T
	answerFromNext func(*Scalar, T) T
	// answers holds each entry's answer once settled, by its place in the
	// index.
	answers map[int]T
}

// NewAliasChainAnswers answers answerAtEnd for the type a chain ends on, and
// answerFromNext for an alias from its scalar and its Base target's answer.
// Each answer is held for the life of the answers, so both read only what
// stays as it is while they are asked: a fact of the end that may change
// between questions is the caller's to read when asked.
func NewAliasChainAnswers[T any](index *AliasChainIndex, answerAtEnd func(TypeID, TypeDef) T,
	answerFromNext func(*Scalar, T) T) *AliasChainAnswers[T] {
	return &AliasChainAnswers[T]{index: index, answerAtEnd: answerAtEnd, answerFromNext: answerFromNext, answers: map[int]T{}}
}

// AnswerFor is id's answer, and false where its chain is cyclic or ends on a
// type the registry does not hold, a typed nil among them. An id naming no
// alias answers as an end.
func (answers *AliasChainAnswers[T]) AnswerFor(id TypeID) (T, bool) {
	var none T
	start := answers.index.settled(id)
	entry := &answers.index.entries[start]
	end := start
	if entry.scalar != nil {
		end = entry.end
	}
	if entry.cyclic || answers.index.entries[end].typeDef == nil {
		return none, false
	}
	if answer, settled := answers.answers[start]; settled {
		return answer, true
	}
	var path []int
	at := start
	for at != end {
		if _, settled := answers.answers[at]; settled {
			break
		}
		path = append(path, at)
		at = answers.index.entries[at].jumps[0]
	}
	answer, settled := answers.answers[at]
	if !settled {
		answer = answers.answerAtEnd(answers.index.entries[end].id, answers.index.entries[end].typeDef)
		answers.answers[end] = answer
	}
	for _, at := range slices.Backward(path) {
		answer = answers.answerFromNext(answers.index.entries[at].scalar, answer)
		answers.answers[at] = answer
	}
	return answer, true
}
