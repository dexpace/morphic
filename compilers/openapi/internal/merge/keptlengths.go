// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/v2"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/typeformat"
	"github.com/dexpace/morphic/ir"
)

// keptLength reads the count the entry under key keeps verbatim where key
// names minLength or maxLength, as lengthAdmission reads one. It is false for
// any other key and for a count that is no whole number at least zero.
func keptLength(key string, entry ir.UnmodeledEntry) (keyword string, count int64, ok bool) {
	keyword, ok = annotation.EntryKeyword(key)
	if !ok || key != annotation.EntryKey("", keyword) || keyword != "minLength" && keyword != "maxLength" {
		return "", 0, false
	}
	if err := json.Unmarshal(entry.Value, &count); err != nil || count < 0 {
		return "", 0, false
	}
	return keyword, count, true
}

// narrower reports whether count is a narrower length of keyword than other:
// a lesser maximum, a greater minimum.
func narrower(keyword string, count, other int64) bool {
	if keyword == "maxLength" {
		return count < other
	}
	return count > other
}

// splitKeptLengths returns the lengths unmodeled keeps verbatim (keptLength)
// and the rest of it, each nil where it holds none. It writes to no map it was
// given.
func splitKeptLengths(unmodeled ir.Unmodeled) (lengths, rest ir.Unmodeled) {
	for key, entry := range unmodeled {
		if _, _, ok := keptLength(key, entry); ok {
			lengths = withEntry(lengths, key, entry)
			continue
		}
		rest = withEntry(rest, key, entry)
	}
	return lengths, rest
}

// withEntry returns unmodeled holding entry under key, a new map where it is
// nil.
func withEntry(unmodeled ir.Unmodeled, key string, entry ir.UnmodeledEntry) ir.Unmodeled {
	if unmodeled == nil {
		unmodeled = ir.Unmodeled{}
	}
	unmodeled[key] = entry
	return unmodeled
}

// keptLengthsHolding is the holding of the lengths two nodes keep verbatim,
// each a bound on their values: a node keeping one the other does not says
// more, and two keeping one keyword at counts apart each say what the other
// lacks.
func keptLengthsHolding(first, second ir.Unmodeled) subsumption {
	out := bothSubsume
	for key, entry := range first {
		other, ok := second[key]
		if !ok {
			out.second = false
			continue
		}
		_, count, _ := keptLength(key, entry)
		_, otherCount, _ := keptLength(key, other)
		if count != otherCount {
			out = subsumption{}
		}
	}
	for key := range second {
		if _, ok := first[key]; !ok {
			out.first = false
		}
	}
	return out
}

// narrowestLength returns, of the nodes holders indexes each keeping a length
// under key, the first written entry giving the narrowest and which of holders
// give it, and false where key names no length every holder keeps as a count.
func narrowestLength(key string, holders []int, entriesOf func(int) ir.Unmodeled) (ir.UnmodeledEntry, memberPredicate, bool) {
	keyword, best, ok := keptLength(key, entriesOf(holders[0])[key])
	if !ok {
		return ir.UnmodeledEntry{}, nil, false
	}
	counts := make(map[int]int64, len(holders))
	for _, k := range holders {
		_, count, read := keptLength(key, entriesOf(k)[key])
		if !read {
			return ir.UnmodeledEntry{}, nil, false
		}
		counts[k] = count
		if narrower(keyword, count, best) {
			best = count
		}
	}
	var kept ir.UnmodeledEntry
	for _, k := range holders {
		if entry := entriesOf(k)[key]; counts[k] == best && (kept.Value == nil || writtenBefore(entry.Provenance, kept.Provenance)) {
			kept = entry
		}
	}
	return kept, func(entryIndex int) bool { return counts[entryIndex] == best }, true
}

// bindsText reports whether typeDef is a Scalar whose values are text, so a
// length it keeps verbatim bounds them.
func bindsText(registry registryReader, typeDef ir.TypeDef) bool {
	scalar, ok := typeDef.(*ir.Scalar)
	return ok && registry.scalarKinds(scalar)&typeformat.InstanceString != 0
}
