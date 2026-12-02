// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestNullVerdict_ACollapsedUnionsNullIsInferredWhereThePolicyAloneReadsIt
// holds the null of a union collapsing to the nullable reference to its one
// non-null branch to the position's verdict in every spelling, on the
// component's Base and on a $ref to it: declared where that branch declares
// null, though another branch is null only by the nullable-inference policy,
// and inferred where only the policy reads it in, as beside an enum keeping
// null out, with the one info at the nullable the policy reads
// (docs/compilers/openapi.md#union-null-variant).
func TestNullVerdict_ACollapsedUnionsNullIsInferredWhereThePolicyAloneReadsIt(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name, version, body, union string
		want                       refNull
	}{
		{"a branch declaring null", "3.1.0", "",
			"anyOf: [{type: object, enum: [null], nullable: true}, {type: [string, 'null']}]", refNull{Nullable: true}},
		{"a set keeping null out", "3.0.3", "type: string, enum: [a], nullable: true",
			"anyOf: [{type: object, enum: [null], nullable: true}, {format: uuid}]", inferredNull},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			spellings := openapitest.Spellings(row.body, row.union)
			names := slices.Sorted(maps.Keys(spellings))
			var schemas, properties strings.Builder
			for _, name := range names {
				schemas.WriteString("    " + name + ": " + spellings[name] + "\n")
				properties.WriteString("        p" + name + ": {$ref: '#/components/schemas/" + name + "'}\n")
			}
			doc, diags := compileNullableVerified(t, openapitest.ComponentSpecVer(row.version,
				schemas.String()+"    Holder:\n      type: object\n      properties:\n"+properties.String()), false)
			holder, ok := doc.Types[componentID("Holder")].(*ir.Model)
			require.True(t, ok)
			references := openapitest.PropertiesByWire(holder.Properties)
			for _, name := range names {
				assert.Equal(t, row.want, nullOf(references["p"+name].Type), "%s: a $ref to it", name)
				scalar, isScalar := doc.Types[componentID(name)].(*ir.Scalar)
				require.True(t, isScalar, "%s is the Scalar over its one non-null branch", name)
				assert.Equal(t, row.want, nullOf(*scalar.Base), "%s: its Base", name)
				assert.Equal(t, 1, countBeneath(diags, diag.InferredNullable, ir.SeverityInfo, "/components/schemas/"+name),
					"%s: the nullable the policy reads is reported once", name)
			}
		})
	}
}

// TestNullVerdict_AUnionOfSeveralVariantsKeepsAVariantsNullOffItsReference
// holds that a variant's declared null stays on the variant: the reference to
// a union of two variants, one admitting null, admits none under either
// policy, and the reference to one lifting a branch only the
// nullable-inference policy reads admits that null inferred, the variant's
// declared null not reaching it (docs/compilers/openapi.md#union-null-variant).
func TestNullVerdict_AUnionOfSeveralVariantsKeepsAVariantsNullOffItsReference(t *testing.T) {
	t.Parallel()
	src := openapitest.ComponentSpecVer("3.1.0", `    Two: {oneOf: [{type: [string, 'null']}, {type: integer}]}
    Lifting: {oneOf: [{type: [string, 'null']}, {type: integer}, {type: object, enum: [null], nullable: true}]}
    Holder: {type: object, properties: {two: {$ref: '#/components/schemas/Two'}, lifting: {$ref: '#/components/schemas/Lifting'}}}
`)
	for _, off := range []bool{false, true} {
		doc, _ := compileNullableVerified(t, src, off)
		holder, ok := doc.Types[componentID("Holder")].(*ir.Model)
		require.True(t, ok)
		references := openapitest.PropertiesByWire(holder.Properties)
		assert.Equal(t, refNull{}, nullOf(references["two"].Type), "policy off %t: the variant holds its null", off)
		lifting := inferredNull
		if off {
			lifting = refNull{}
		}
		assert.Equal(t, lifting, nullOf(references["lifting"].Type), "policy off %t: the lifted null is the policy's", off)
	}
}
