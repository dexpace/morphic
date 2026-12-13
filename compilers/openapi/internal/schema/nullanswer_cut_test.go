// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
)

// TestLower_AChainEndIsReadOnceWhateverItsWidth pins that what a reference
// site lands on is read once per compile for every later site of its chain,
// however many schemas the end conjoins: two properties naming a chain of two
// aliases read each hop once over an end of a few members and over one of
// more members than a walk on a budget of 256 schemas read, since no reading
// is cut short (docs/compilers/openapi.md#nullable).
func TestLower_AChainEndIsReadOnceWhateverItsWidth(t *testing.T) {
	t.Parallel()
	reads := func(members int) int {
		end := strings.TrimSuffix(strings.Repeat("{type: string}, ", members), ", ")
		src := "openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n" +
			"    B1: {type: object, properties: {p: {$ref: '#/components/schemas/Chain'}}}\n" +
			"    B2: {type: object, properties: {p: {$ref: '#/components/schemas/Chain'}}}\n" +
			"    Chain: {$ref: '#/components/schemas/Mid'}\n" +
			"    Mid: {$ref: '#/components/schemas/End'}\n" +
			"    End: {allOf: [" + end + "]}\n"
		_, _, count := schema.LowerSpecCountingLands(t, src)
		return count
	}

	assert.Equal(t, 3, reads(10), "read once per hop")
	assert.Equal(t, 3, reads(300), "read once per hop, though the end conjoins more schemas than a budget held")
}
