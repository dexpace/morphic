// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
)

// TestLinkRefOf_ReadsALinkAsAPureLinkIs pins which schemas a loop's reader
// follows as a link (docs/compilers/openapi.md#reference-cycles): an allOf of
// one $ref beside entries and keys saying nothing, nested in place, an
// identifier in a draft's spelling among them, is one; an
// entry `false`, an entry or a key saying something, a second $ref and an allOf
// nested past the flattening depth, whose entries go unread, are not.
func TestLinkRefOf_ReadsALinkAsAPureLinkIs(t *testing.T) {
	t.Parallel()
	ref := "{$ref: '#/components/schemas/T'}"
	capped := "{allOf: [" + ref + ", " + strings.Repeat("{allOf: [", statement.MaxFlattenDepth+2) + "{minLength: 2}" +
		strings.Repeat("]}", statement.MaxFlattenDepth+2) + "]}"
	links := map[string]bool{
		"{allOf: [" + ref + "]}": true,
		"{allOf: [" + ref + ", true, {description: d}], $comment: c}": true,
		"{allOf: [{allOf: [" + ref + "]}], x-a: 1}":                   true,
		"{allOf: [" + ref + "], id: e}":                               true,
		"{allOf: [" + ref + ", false]}":                               false,
		"{allOf: [" + ref + ", {minLength: 2}]}":                      false,
		"{allOf: [" + ref + "], type: string}":                        false,
		"{allOf: [" + ref + ", " + ref + "]}":                         false,
		"{allOf: [{$ref: '#/components/schemas/T', type: string}]}":   false,
		capped:           false,
		"{type: string}": false,
	}
	var spec strings.Builder
	spec.WriteString("    T: {type: string}\n")
	names := map[string]string{}
	for written := range links {
		name := "L" + string(rune('A'+len(names)))
		names[name] = written
		spec.WriteString("    " + name + ": " + written + "\n")
	}
	lowerer, _ := LoweredFor(t, openapitest.ComponentSpecVer("3.1.0", spec.String()))
	for name, written := range names {
		schemaStatement := lowerer.Ctx.Statements().Read(StatedIn(lowerer, componentSchema(t, lowerer, name)))
		link := linkRefOf(lowerer.Ctx, schemaStatement)
		if !links[written] {
			assert.Nil(t, link, written)
			continue
		}
		require.NotNil(t, link, written)
		assert.Equal(t, "#/components/schemas/T", link.Ref.Text, written)
	}
}

// TestKeptWhy_ALoopAloneIsTheTopType pins the report on a $ref leading round a
// loop of references back to a position writing nothing else, which only a
// read the table's budget cut short leaves unreported as a loop: the loop
// admits every kind there, so the position is the top type; beside another
// conjunct, what that conjunct says decides.
func TestKeptWhy_ALoopAloneIsTheTopType(t *testing.T) {
	t.Parallel()
	refEntry := keptRefEntry{keptReason: refAround}
	assert.Contains(t, keptWhy(lowering.Ctx{}, nil, allOfComposition{}, refEntry, true), "nothing beside it says more, so the position is the top type")
	assert.Contains(t, keptWhy(lowering.Ctx{}, nil, allOfComposition{}, refEntry, false), "so what its other conjuncts say decides")
}
