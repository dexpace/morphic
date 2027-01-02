// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestLiteralUnion_ATypeAMemberLacksIsKept holds a type beside an enum
// lowering to a union of literals one member of which is no value of it: the
// type says what the union does not, so it is kept verbatim with its info.
func TestLiteralUnion_ATypeAMemberLacksIsKept(t *testing.T) {
	t.Parallel()
	doc, diags := compileUnrefused(t, admissionSpec("3.1.0", "", "Count: {type: integer, enum: [1, two]}"))
	union := openapitest.RequireKind[*ir.Union](t, kindNode(t, doc, componentID("Count")))
	assert.Equal(t, degradedKept("openapi:type"), keptOn(union))
	assert.Contains(t, infoCodesAt(diags, "/components/schemas/Count"), diag.DegradedConstruct)
}

// TestLiteralUnion_ANullableTypeAt30LowersAsItsTypeListAt31 holds a 3.0 type
// beside nullable: true and an enum lowering to a union of literals, a null
// among its members, to its 3.1 twin, the type list naming null: nullable
// admits the null member, so the type restates the union there too and is
// kept nowhere, the union and its nullable use alike in both.
func TestLiteralUnion_ANullableTypeAt30LowersAsItsTypeListAt31(t *testing.T) {
	t.Parallel()
	unions := map[string]*ir.Union{}
	for version, schema := range map[string]string{
		"3.0.3": "{type: array, nullable: true, enum: [[1], null]}",
		"3.1.0": "{type: [array, 'null'], enum: [[1], null]}",
	} {
		doc, _ := compileUnrefused(t, admissionSpec(version, "", "N: "+schema))
		union := openapitest.RequireKind[*ir.Union](t, kindNode(t, doc, componentID("N")), version)
		assert.Empty(t, keptOn(union), "%s keeps no type", version)
		unions[version] = union
	}
	assert.Empty(t, cmp.Diff(unions["3.1.0"], unions["3.0.3"]), "the 3.0 union is its 3.1 twin's (-3.1.0 +3.0.3)")
}
