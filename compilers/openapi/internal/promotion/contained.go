// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package promotion

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/ir"
)

// DropContained removes from unmodeled each entry that another entry of
// unmodeled holds whole: its provenance lies in the same source strictly
// beneath the other's, and its value is the value found there inside the
// other's. An entry naming a key promoter reads stays, unscoped or beneath any
// scope, since a promotion reads the kept entries and one inside another's
// value reaches no field (docs/ir/unmodeled.md#promotion). With whole set, only
// those entries are asked whether they hold another.
func DropContained(promoter Promoter, unmodeled *ir.Unmodeled, whole ...string) {
	dropContained(promoter, unmodeled, holdsWhole, whole)
}

// DropContainedWithin is DropContained for the entries written strictly beneath
// within, in its source, alone: the parts of a construct kept whole there,
// such as a discriminator's extensions, which another entry holding the
// construct holds already. An entry written anywhere else stays, whatever holds
// it.
func DropContainedWithin(promoter Promoter, unmodeled *ir.Unmodeled, within ir.Provenance) {
	if unmodeled == nil || len(*unmodeled) < 2 {
		return
	}
	beneath := string(within.Pointer) + "/"
	at := holdersAt(*unmodeled, slices.Collect(maps.Keys(*unmodeled)))
	for key, inner := range *unmodeled {
		if inner.Provenance.Source != within.Source || !strings.HasPrefix(string(inner.Provenance.Pointer), beneath) ||
			namesReadKey(promoter.keys, key) {
			continue
		}
		if heldBy(*unmodeled, at, key, inner, holdsWhole) {
			delete(*unmodeled, key)
		}
	}
}

// dropContained is DropContained asking holds whether one entry holds another,
// of the entries whose provenance lies above the other's only: each entry
// listed as a holder is found by where it is written (holdersAt), and an entry
// is asked of the holders at each prefix of its own pointer.
func dropContained(promoter Promoter, unmodeled *ir.Unmodeled, holds func(outer, inner ir.UnmodeledEntry) bool, whole []string) {
	if unmodeled == nil || len(*unmodeled) < 2 {
		return
	}
	holders := whole
	if len(holders) == 0 {
		holders = slices.Collect(maps.Keys(*unmodeled))
	}
	at := holdersAt(*unmodeled, holders)
	for key, inner := range *unmodeled {
		if namesReadKey(promoter.keys, key) {
			continue
		}
		if heldBy(*unmodeled, at, key, inner, holds) {
			delete(*unmodeled, key)
		}
	}
}

// entryAt is where an entry is written: its source and pointer.
type entryAt struct {
	source  int
	pointer jsontext.Pointer
}

// holdersAt lists the keys of holders that unmodeled holds by where each is
// written.
func holdersAt(unmodeled ir.Unmodeled, holders []string) map[entryAt][]string {
	at := make(map[entryAt][]string, len(holders))
	for _, h := range holders {
		if outer, held := unmodeled[h]; held {
			place := entryAt{outer.Provenance.Source, outer.Provenance.Pointer}
			at[place] = append(at[place], h)
		}
	}
	return at
}

// heldBy reports whether an entry of unmodeled other than key, written above
// inner in the same source, holds it. at lists the holders by where they are
// written (holdersAt); one unmodeled no longer holds is no holder.
func heldBy(unmodeled ir.Unmodeled, at map[entryAt][]string, key string, inner ir.UnmodeledEntry,
	holds func(outer, inner ir.UnmodeledEntry) bool,
) bool {
	pointer := string(inner.Provenance.Pointer)
	for i := strings.LastIndexByte(pointer, '/'); i >= 0; i = strings.LastIndexByte(pointer[:i], '/') {
		for _, h := range at[entryAt{inner.Provenance.Source, jsontext.Pointer(pointer[:i])}] {
			if outer, held := unmodeled[h]; h != key && held && holds(outer, inner) {
				return true
			}
		}
	}
	return false
}

// Reads reports whether key, an Unmodeled key, names one p reads: such an
// entry stays where a promotion finds it, whatever else holds its value.
func (p Promoter) Reads(key string) bool { return namesReadKey(p.keys, key) }

// namesReadKey reports whether key names one of keys, which are sorted:
// "openapi:x-k" and "openapi:<scope>/x-k" both name x-k. It allocates
// nothing.
func namesReadKey(keys []string, key string) bool {
	// Every key this compiler keeps opens with the prefix.
	rest := strings.TrimPrefix(key, extensionKeyPrefix)
	for _, k := range keys {
		if !strings.HasSuffix(rest, k) {
			continue
		}
		if at := len(rest) - len(k); at == 0 || rest[at-1] == '/' {
			return true
		}
	}
	return false
}

// holdsWhole reports whether outer's value holds inner's at the pointer inner
// lies at beneath outer's, in the same source, the two compared as canonical
// JSON. An entry assembled from several positions holds nothing at a pointer
// beneath its own, so it holds no other.
func holdsWhole(outer, inner ir.UnmodeledEntry) bool {
	if outer.Provenance.Source != inner.Provenance.Source {
		return false
	}
	rest, beneath := strings.CutPrefix(string(inner.Provenance.Pointer), string(outer.Provenance.Pointer)+"/")
	if !beneath {
		return false
	}
	at := outer.Value
	for token := range jsontext.Pointer("/" + rest).Tokens() {
		next, ok := heldAt(at, token)
		if !ok {
			return false
		}
		at = next
	}
	found, okFound := canonical(at)
	want, okWant := canonical(inner.Value)
	return okFound && okWant && found == want
}

// heldAt returns what v holds at the pointer token: an object's member it
// names, or a list's element at the index it spells as RFC 6901 does, digits
// with no leading zero. A value that is neither holds nothing beneath it.
func heldAt(v jsontext.Value, token string) (jsontext.Value, bool) {
	switch v.Kind() {
	case '{':
		var members map[string]jsontext.Value
		if json.Unmarshal(v, &members) != nil {
			return nil, false
		}
		next, ok := members[token]
		return next, ok
	case '[':
		var elements []jsontext.Value
		i, err := strconv.Atoi(token)
		if err != nil || i < 0 || strconv.Itoa(i) != token || json.Unmarshal(v, &elements) != nil || i >= len(elements) {
			return nil, false
		}
		return elements[i], true
	default:
		return nil, false
	}
}

// canonical returns v in its canonical form (RFC 8785), and false for v that
// is no JSON value.
func canonical(v jsontext.Value) (string, bool) {
	c := slices.Clone(v)
	if c.Canonicalize() != nil {
		return "", false
	}
	return string(c), true
}
