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
// names a length, minLength or maxLength, as the fold's source-format
// reader reads one (lengthAdmission): a whole number, at least zero. It is
// false for any other key and for a count that is no such number.
func keptLength(key string, entry ir.UnmodeledEntry) (keyword string, count int64, ok bool) {
	keyword = keptEntryKeyword(key)
	if key != annotation.EntryKey("", keyword) || keyword != "minLength" && keyword != "maxLength" {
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

// keptLengthsHolding is the holding of the lengths two nodes keep verbatim
// (splitKeptLengths), each a bound on their values: a node keeping one the
// other does not says more, and two keeping one keyword at counts apart each
// say what the other lacks, so a node built of both holds the narrowest under
// its key and each other under its declaration's (builder.intersectionEntries).
func keptLengthsHolding(a, b ir.Unmodeled) subsumption {
	out := bothSubsume
	for key, entry := range a {
		other, ok := b[key]
		if !ok {
			out.b = false
			continue
		}
		_, count, _ := keptLength(key, entry)
		_, otherCount, _ := keptLength(key, other)
		if count != otherCount {
			out = subsumption{}
		}
	}
	for key := range b {
		if _, ok := a[key]; !ok {
			out.a = false
		}
	}
	return out
}

// narrowestLength returns, of the nodes holders indexes each keeping a length
// under key apart, the entry giving the narrowest, the first written of those
// giving it, and which of holders give it, and false where key names no length
// every holder keeps as a count (keptLength).
func narrowestLength(key string, holders []int, entriesOf func(int) ir.Unmodeled) (ir.UnmodeledEntry, func(int) bool, bool) {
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
	return kept, func(k int) bool { return counts[k] == best }, true
}

// bindsText reports whether td is a Scalar whose values are text
// (registry.scalarKinds), so a length it keeps verbatim bounds them.
func bindsText(registry registryReader, typeDef ir.TypeDef) bool {
	scalar, ok := typeDef.(*ir.Scalar)
	return ok && registry.scalarKinds(scalar)&typeformat.InstanceString != 0
}
