// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// idiomSchemas are the targets and the positions writing a value keyword of
// null beside one reference: a conjunct keeping null out beside it, a target
// already admitting null, and a dynamic reference to a target admitting none.
const idiomSchemas = `    T: {type: integer}
    TN: {type: [integer, 'null']}
    NM: {$dynamicAnchor: nm, type: integer}
    KeptOut: {$ref: '#/components/schemas/T', const: null, allOf: [{type: integer}]}
    KeptOutAllOf: {allOf: [{$ref: '#/components/schemas/T'}, {type: integer}], const: null}
    NarrowsConst: {$ref: '#/components/schemas/TN', const: null}
    NarrowsEnum: {$ref: '#/components/schemas/TN', enum: [null]}
    NarrowsType: {$ref: '#/components/schemas/TN', type: 'null'}
    DynamicType: {$dynamicRef: '#nm', type: 'null'}
    DynamicConst: {$dynamicRef: '#nm', const: null}
    Holder:
      type: object
      properties:
        p: {type: string}
`

// TestNullVerdict_TheIdiomIsTheVerdictsWidening pins the idiom to the reading
// the null verdict widens by, under either policy: a conjunct keeping null out
// beside the one reference leaves a value keyword of null conjoined, the
// closed empty Enum reporting the conjuncts sharing no value; beside a target
// admitting null the keyword narrows it to the null type, keeping the
// reference; and a dynamic reference reads the keyword as a $ref does, with
// the policy the nullable reference, without it not expanded.
func TestNullVerdict_TheIdiomIsTheVerdictsWidening(t *testing.T) {
	t.Parallel()
	for _, off := range []bool{false, true} {
		doc, diags := compileNullableVerified(t, openapitest.ComponentSpecVer("3.1.0", idiomSchemas), off)
		for _, name := range []string{"KeptOut", "KeptOutAllOf"} {
			requireClosedEmptyEnum(t, doc, name, "openapi:$ref")
			assert.NotEmpty(t, byCode(diagsBeneath(diags, "/components/schemas/"+name), diag.UnsatisfiableSchema), "policy off %t: %s", off, name)
		}
		for _, name := range []string{"NarrowsConst", "NarrowsEnum", "NarrowsType"} {
			requireClosedEmptyEnum(t, doc, name, "openapi:$ref")
			assert.Empty(t, byCode(diagsBeneath(diags, "/components/schemas/"+name), diag.UnsatisfiableSchema), "policy off %t: %s", off, name)
		}
		for _, name := range []string{"DynamicType", "DynamicConst"} {
			if off {
				requireClosedEmptyEnum(t, doc, name, "openapi:$dynamicRef")
				continue
			}
			alias, ok := typeByName(doc, name).(*ir.Scalar)
			require.True(t, ok, "%s is the nullable reference to NM; got %T", name, typeByName(doc, name))
			assert.Equal(t, inferred(componentID("NM")), *alias.Base, name)
			assert.Empty(t, alias.Unmodeled, "%s: the reference says the null", name)
		}
	}
}

// requireClosedEmptyEnum holds the component name of doc to the closed Enum
// with no member, keeping kept.
func requireClosedEmptyEnum(t *testing.T, doc *ir.Document, name, kept string) {
	t.Helper()
	enum, ok := typeByName(doc, name).(*ir.Enum)
	require.True(t, ok, "%s is the closed empty Enum; got %T", name, typeByName(doc, name))
	assert.True(t, enum.Closed, name)
	assert.Empty(t, enum.Members, name)
	assert.Contains(t, keptOn(enum), kept, name)
}

// diagsBeneath returns those of diags at pointer or beneath it.
func diagsBeneath(diags []ir.Diagnostic, pointer string) []ir.Diagnostic {
	var out []ir.Diagnostic
	for _, diagnostic := range diags {
		if at := string(diagnostic.Provenance.Pointer); at == pointer || strings.HasPrefix(at, pointer+"/") {
			out = append(out, diagnostic)
		}
	}
	return out
}
