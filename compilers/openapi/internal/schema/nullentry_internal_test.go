// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx/servicectxtest"
)

// unionNullSettled is what a run reads of one schema whose union says of null
// beyond its branches: its answer and the union reading's facts the second
// stage reads (settleUnionNull).
type unionNullSettled struct {
	answer                  nullAnswerReadings
	besideRest              unionBesideRest
	lifted                  int
	lifts                   bool
	refusesNull             bool
	askedDuringUnionReading bool
}

// TestNullAnswer_SettlesAlikeFromEveryEntryPoint holds the two stages of a
// answer to one answer whichever entry point a run asks first: the schema's
// answer, its union reading, or the answer of a schema whose $ref lands on it,
// the walk then entering it from outside. Each union here lifts a null branch,
// refuses a null two branches leave in, or intersects its rest as a flat enum
// would, the three readings the second stage reads in.
func TestNullAnswer_SettlesAlikeFromEveryEntryPoint(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.1.0", `    Lift: {type: object, properties: {a: {type: string}}, oneOf: [{type: 'null'}]}
    Refuse: {type: [string, 'null'], oneOf: [{minLength: 1}, {maxLength: 3}]}
    Shared: {type: [string, 'null'], anyOf: [{const: a}, {const: null}]}
    ToLift: {$ref: '#/components/schemas/Lift'}
    ToRefuse: {$ref: '#/components/schemas/Refuse'}
    ToShared: {$ref: '#/components/schemas/Shared'}
`)
	read := func(loweringContext schemactx.Context, name string) unionNullSettled {
		schemaStatement := heldAt(loweringContext, jsontext.Pointer("/components/schemas/"+name))
		reading := readLoweredUnion(loweringContext, schemaStatement.Schema)
		lifted, lifts := reading.liftedBranch()
		return unionNullSettled{answer: nullAnswerReadingsOf(loweringContext, schemaStatement), besideRest: reading.besideRest, lifted: lifted, lifts: lifts,
			refusesNull: reading.refusesNull, askedDuringUnionReading: nullAnswerMemoOf(loweringContext).askedDuringUnionReading[schemaStatement]}
	}
	entries := map[string]func(loweringContext schemactx.Context, name string){
		"answer first": func(loweringContext schemactx.Context, name string) {
			nullAnswerReadingsOf(loweringContext, heldAt(loweringContext, jsontext.Pointer("/components/schemas/"+name)))
		},
		"union reading first": func(loweringContext schemactx.Context, name string) {
			readLoweredUnion(loweringContext, heldAt(loweringContext, jsontext.Pointer("/components/schemas/"+name)).Schema)
		},
		"referrer first": func(loweringContext schemactx.Context, name string) {
			nullAnswerReadingsOf(loweringContext, heldAt(loweringContext, jsontext.Pointer("/components/schemas/To"+name)))
		},
	}
	for _, name := range []string{"Lift", "Refuse", "Shared"} {
		var want unionNullSettled
		for entry, ask := range entries {
			run := servicectxtest.Context(t, spec, servicectx.Policy{})
			ask(run.Context, name)
			got := read(run.Context, name)
			assert.False(t, got.askedDuringUnionReading, "%s, %s", name, entry)
			if want == (unionNullSettled{}) {
				want = got
				continue
			}
			assert.Empty(t, cmp.Diff(want, got, cmp.AllowUnexported(
				unionNullSettled{},
				nullAnswerReadings{},
				unionLeavesNullAlone{},
				unionLiftsNull{},
				unionLeavesNoBranch{},
				unionConjoined{},
				unionMembersFilteredByRest{},
				unionAdmittedMembers{},
				unionMember{},
				unionSaysNothing{},
				unionKeptByRest{},
				unionComposedWithRest{},
			)), "%s, %s (-want +got)", name, entry)
		}
		switch name {
		case "Lift":
			require.True(t, want.lifts && want.answer.admits(servicectxtest.Context(t, spec, servicectx.Policy{}).Context), "the branch's null is lifted")
		case "Refuse":
			require.True(t, want.refusesNull, "the oneOf refuses the null")
		default:
			require.IsType(t, unionMembersFilteredByRest{}, want.besideRest, "the union intersects the rest")
		}
	}
}
