// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness

import (
	"context"
	"encoding/json/v2"
	"fmt"

	gocmp "github.com/google/go-cmp/cmp"
)

// The What of each finding the presence oracle makes, which a record lists.
const (
	whatChangesNothing = "changes nothing"
	whatDiscarded      = "value discarded"
	whatCarried        = "carried"
)

// present is the presence oracle: it holds a case writing a construct to the
// case leaving it out and, for a construct the format carries, to the case
// writing its other value. A carried construct changes the compiled document
// when written and again when its value changes; one nothing carries changes
// nothing, and Reason says why. Documents compare less their diagnostics, which
// a dropped construct can still draw, and their source table, whose hash
// differs with any text, and where the case leaving the construct out is
// written in another spelling, relocated (RelocateAbsent). A construct
// replacing a member its target writes has no case leaving it out, so its two
// values are compared alone.
func present(ctx context.Context, shardValue *shard, at []int, doc CaseDocument) Verdict {
	if doc.Absent == nil {
		return declined(OraclePresence, DeclineNoConstruct)
	}
	if !doc.Carried && doc.Reason == "" {
		panic(fmt.Sprintf("harness: case %v is carried by nothing and says not why", at))
	}
	if doc.Replaces && (!doc.Carried || doc.Other == nil) {
		panic(fmt.Sprintf("harness: case %v replaces a member of its target and names no other value", at))
	}
	if doc.RelocateAbsent && (doc.Replaces || doc.Equal == nil) {
		panic(fmt.Sprintf("harness: case %v relocates a neighbour it does not compare, or names no relocation", at))
	}

	neighbours := [][]int{at}
	if !doc.Replaces {
		neighbours = append(neighbours, doc.Absent)
	}
	if doc.Carried && doc.Other != nil {
		neighbours = append(neighbours, doc.Other)
	}
	texts := make([]string, len(neighbours))
	for i, n := range neighbours {
		text, why := shardValue.encoded(ctx, n)
		if why != "" {
			return declined(OraclePresence, why)
		}
		texts[i] = text
	}
	alike := func(i, j int) bool { return texts[i] == texts[j] }
	if doc.RelocateAbsent {
		trees, why := relocatedTrees(texts, doc.Equal.Relocate)
		if why != "" {
			return declined(OraclePresence, why)
		}
		alike = func(i, j int) bool { return gocmp.Equal(trees[i], trees[j]) }
	}
	return judgePresence(shardValue.axes, doc, len(texts), alike)
}

// relocatedTrees returns each of texts, an encoded document, read with every
// string relocated as the spelling oracle relocates a spelling's
// (relocatedSide), so documents compiled in two spellings compare by what they
// say, not where; and why one cannot be read so. A text that is no JSON is the
// harness's mistake, and a panic.
func relocatedTrees(texts []string, relocate func(string) string) ([]any, Decline) {
	out := make([]any, len(texts))
	for i, text := range texts {
		tree, why, err := relocatedSide([]byte(text), relocate)
		if err != nil {
			panic(fmt.Sprintf("harness: an encoded document does not read back: %v", err))
		}
		if why != "" {
			return nil, why
		}
		out[i] = tree
	}
	return out, ""
}

// judgePresence is the verdict of a case whose count documents compiled alike
// where alike says, by index: the case's, then the case leaving its construct
// out unless doc replaces a member, then the case writing its other value,
// when it names one.
func judgePresence(axes []Axis, doc CaseDocument, count int, alike func(i, j int) bool) Verdict {
	if doc.Replaces {
		if alike(0, 1) {
			return found(OraclePresence, whatDiscarded+"\nequal to "+caseName(axes, doc.Other))
		}
		return passed(OraclePresence)
	}
	absent := caseName(axes, doc.Absent)
	switch {
	case !doc.Carried && !alike(0, 1):
		return found(OraclePresence, whatCarried+"\n"+doc.Reason+"\ndiffers from "+absent)
	case !doc.Carried:
		return passed(OraclePresence)
	case alike(0, 1):
		return found(OraclePresence, whatChangesNothing+"\nequal to "+absent)
	case count == 3 && alike(0, 2):
		return found(OraclePresence, whatDiscarded+"\nequal to "+caseName(axes, doc.Other))
	}
	return passed(OraclePresence)
}

// encoded returns what the case at compiled to as the presence oracle
// compares it, and why it cannot: the case did not compile (uncompiled), so
// it would compare a refusal. A case the cases write nothing for, as the
// neighbour of a document that names it, and a compile's Go error are the
// harness's or the product's mistake, and a panic, as in the other oracles.
func (s *shard) encoded(ctx context.Context, at []int) (string, Decline) {
	got, ok := s.compile(ctx, at)
	if !ok {
		panic(fmt.Sprintf("harness: case %v is named as a neighbour and writes nothing", at))
	}
	if got.err != nil {
		panic(fmt.Sprintf("harness: compile case %v: %v", at, got.err))
	}
	if got.uncompiled() {
		return "", DeclineErrorDiagnostic
	}
	own := *got.doc // a copy: the shard keeps the document for the other oracles
	own.Diagnostics = nil
	own.Sources = nil
	out, err := json.Marshal(&own)
	if err != nil {
		panic(fmt.Sprintf("harness: case %v does not encode: %v", at, err))
	}
	return string(out), ""
}
