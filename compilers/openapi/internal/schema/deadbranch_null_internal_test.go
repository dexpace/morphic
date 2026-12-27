// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx/servicectxtest"
)

// TestUnreachableBranch_ReadsANullWhereTheIRHoldsIt holds the unreachable-branch
// check to the one reading of null: a branch naming a union admits the null a
// variant of it admits, declared or read in by the nullable-inference policy; a
// rest admits the null all it writes but the union does; and a rest reached
// through a chain of 300 allOf references reads the null at its end, which no
// depth cuts (docs/compilers/openapi.md#union-beside-structure).
func TestUnreachableBranch_ReadsANullWhereTheIRHoldsIt(t *testing.T) {
	t.Parallel()
	serviceContext := servicectxtest.Context(t, openapitest.ComponentSpecVer("3.1.0", deadNullSpec()), servicectx.Policy{})
	for name, dead := range map[string]bool{
		"OnAVariant": false, "OnALenientVariant": false, "BesideNoNull": true,
		"DownAChainToNoNull": true, "KeptOutDownAChain": true, "DownAChainToNull": false,
	} {
		schemaStatement := heldAt(serviceContext.Context, jsontext.Pointer("/components/schemas/"+name))
		assert.Equal(t, []bool{dead, false}, deadBranches(serviceContext.Context, schemaStatement.Schema, schemaStatement.Schema), name)
	}
}

// deadNullSpec declares rests beside a union of a branch admitting strings
// and perhaps null, and an object: over a union of a string and a $ref to
// null, over one whose second branch admits null only by the policy's reading
// of nullable, which 3.1 does not define, and a chain of 300 allOf references
// ending on an object alone, beside no type or one keeping null out, or on an
// object or null.
func deadNullSpec() string {
	ref := func(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }
	var builder strings.Builder
	builder.WriteString("    S0: {type: string}\n    NUL: {type: 'null'}\n    O: {type: object}\n")
	builder.WriteString("    T: {anyOf: [" + ref("S0") + ", " + ref("NUL") + "]}\n")
	builder.WriteString("    L: {anyOf: [" + ref("S0") + ", {type: string, nullable: true}]}\n")
	union := func(t string) string {
		return "properties: {u: {type: string}}, anyOf: [" + ref(t) + ", " + ref("O") + "]"
	}
	fmt.Fprintf(&builder, "    OnAVariant: {type: [object, 'null'], %s}\n", union("T"))
	fmt.Fprintf(&builder, "    OnALenientVariant: {type: [object, 'null'], %s}\n", union("L"))
	fmt.Fprintf(&builder, "    BesideNoNull: {type: object, %s}\n", union("T"))
	fmt.Fprintf(&builder, "    DownAChainToNoNull: {allOf: [%s], %s}\n", ref("B0"), union("T"))
	fmt.Fprintf(&builder, "    KeptOutDownAChain: {type: object, allOf: [%s], %s}\n", ref("B0"), union("T"))
	fmt.Fprintf(&builder, "    DownAChainToNull: {allOf: [%s], %s}\n", ref("N0"), union("T"))
	const hops = 300
	for i := range hops {
		fmt.Fprintf(&builder, "    B%d: {allOf: [%s]}\n", i, ref(fmt.Sprintf("B%d", i+1)))
		fmt.Fprintf(&builder, "    N%d: {allOf: [%s]}\n", i, ref(fmt.Sprintf("N%d", i+1)))
	}
	fmt.Fprintf(&builder, "    B%d: {type: object}\n    N%d: {type: [object, 'null']}\n", hops, hops)
	return builder.String()
}
