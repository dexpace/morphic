// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts_test

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
	"github.com/dexpace/morphic/ir/irtest"
)

// derivations holds, for each irfacts.CorrelationVersion, the hash of the keys
// correlationFixtures derive, as derivationGolden lists them. A change to how
// a key is derived moves the hash, and fails here until the version moves with
// it and a row for the new version is appended. -update rewrites the golden,
// never this table.
var derivations = map[int]string{
	1: "f0fa7169f5c829a4dfdcb15118cad84987f0dd4c102868a4fcd4a3d989a2558c",
	2: "5323f633c155c54b465d5a7948acc33423d9e50963b90b9ce1bd5b2217fd581f",
	3: "118d1d1bb955d6da722da0cdc6365ea0a5d104930efc4741aaab2367f9b0eeee",
	4: "c6c94d4f9cb7b8ab547d4c3b477c230369a493d0b0a0b4b834e311497f6b8ac0",
	5: "f6f10cc3302afff3aa7ab13cd7b33a888d28857f7e93cdb96387389fa8f51afa",
}

// derivationGolden lists every key correlationFixtures derive, so a change to
// the derivation reviews as a diff of it.
const derivationGolden = "testdata/correlation.golden.txt"

// TestCorrelationVersion_PinsTheDerivation holds irfacts.CorrelationVersion to
// the keys the derivation gives every entity of correlationFixtures: a key that
// changes at an unmoved version would match a key a consumer stored under the
// same version to another entity (docs/ir/derived-facts.md#correlation-keys).
func TestCorrelationVersion_PinsTheDerivation(t *testing.T) {
	t.Parallel()
	desc := describeDerivation()
	irtest.CompareBytes(t, derivationGolden, []byte(desc))

	sum := sha256.Sum256([]byte(desc))
	assert.Equal(t, derivations[irfacts.CorrelationVersion], hex.EncodeToString(sum[:]),
		"the derivation changed: move irfacts.CorrelationVersion and give derivations a row for it")
	assert.Len(t, derivations, irfacts.CorrelationVersion, "derivations holds a row for every version from 1")
}

// describeDerivation lists, for each fixture by name, each ID it declares and
// the key derived for it, "-" for none, one per line in sorted order.
func describeDerivation() string {
	var b strings.Builder
	for _, name := range slices.Sorted(maps.Keys(correlationFixtures)) {
		doc := correlationFixtures[name]()
		var declared ir.IDDeclarations
		ir.WalkDocument(doc, ir.DocumentPath, &declared)
		ids := make([]string, 0, len(declared.List()))
		for _, idDeclaration := range declared.List() {
			ids = append(ids, idDeclaration.ID)
		}
		facts := irfacts.New(doc)
		for _, id := range slices.Compact(slices.Sorted(slices.Values(ids))) {
			key, ok := facts.CorrelationKey(id)
			if !ok {
				key = "-"
			}
			b.WriteString(name + "\t" + id + "\t" + key + "\n")
		}
	}
	return b.String()
}
