// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir

import "slices"

// AliasChainAnswers holds a per-alias answer defined from the next link's,
// settled once per alias over an [AliasChainIndex]: an alias's answer is a
// step from its own scalar and its Base target's answer, and the type a chain
// ends on answers for itself. Each alias steps once, and each end answers
// once, however many questions reach them. Like its index, it is not safe for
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

// AliasChainSegmentJoins holds, for each jump link of an [AliasChainIndex],
// the join of what its segment's aliases add, so the join over the aliases
// between two costs O(log n) joins. joinSummaries must be associative; it
// takes the nearer summary first. Each alias is summarized once. Like its
// index, it is not safe for concurrent use.
type AliasChainSegmentJoins[T any] struct {
	index         *AliasChainIndex
	linkSummary   func(*Scalar) T
	joinSummaries func(T, T) T
	// segments holds, for each alias summarized, by its place in the index,
	// the join of the 2^k aliases from it up its chain at k, for each jump
	// link it has.
	segments map[int][]T
}

// NewAliasChainSegmentJoins summarizes each alias by linkSummary and joins two
// adjacent runs of aliases by joinSummaries, the nearer first.
func NewAliasChainSegmentJoins[T any](index *AliasChainIndex, linkSummary func(*Scalar) T,
	joinSummaries func(T, T) T) *AliasChainSegmentJoins[T] {
	return &AliasChainSegmentJoins[T]{index: index, linkSummary: linkSummary, joinSummaries: joinSummaries, segments: map[int][]T{}}
}

// JoinBetween is the join over the aliases from from itself through the alias
// whose Base names to, both included, nearest first; false where to is no link
// of from's chain or the chain is cyclic.
func (joins *AliasChainSegmentJoins[T]) JoinBetween(from, to TypeID) (T, bool) {
	var joined T
	distance, reaches := joins.index.linkDistance(from, to)
	if !reaches {
		return joined, false
	}
	at, first := joins.index.at[from], true
	for k := 0; distance > 0; k++ {
		if distance&1 != 0 {
			segment := joins.segment(at, k)
			if first {
				joined, first = segment, false
			} else {
				joined = joins.joinSummaries(joined, segment)
			}
			at = joins.index.entries[at].jumps[k]
		}
		distance >>= 1
	}
	return joined, true
}

// segment returns the join of the 2^k aliases from the acyclic alias at up its
// chain, summarizing first every alias between it and the nearest alias above
// it already summarized, from the top: an alias's segments join its own with
// those of aliases above it, so each is built once.
func (joins *AliasChainSegmentJoins[T]) segment(at, k int) T {
	if segments, built := joins.segments[at]; built {
		return segments[k]
	}
	var path []int
	for cursor := at; joins.index.entries[cursor].scalar != nil; cursor = joins.index.entries[cursor].jumps[0] {
		if _, built := joins.segments[cursor]; built {
			break
		}
		path = append(path, cursor)
	}
	for _, alias := range slices.Backward(path) {
		joins.summarize(alias)
	}
	return joins.segments[at][k]
}

// summarize builds the segments of the alias at, every alias above it
// summarized already.
func (joins *AliasChainSegmentJoins[T]) summarize(at int) {
	entry := &joins.index.entries[at]
	segments := make([]T, len(entry.jumps))
	segments[0] = joins.linkSummary(entry.scalar)
	for k := 1; k < len(entry.jumps); k++ {
		segments[k] = joins.joinSummaries(segments[k-1], joins.segments[entry.jumps[k-1]][k-1])
	}
	joins.segments[at] = segments
}
