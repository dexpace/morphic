// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/ir"
)

// TestUnsatisfiableSchema_EachFindingOfNoInstanceTakesItsOwnCode holds every
// warning saying no instance satisfies a schema, a branch or a member of it to
// openapi/unsatisfiable-schema, one warning at each site
// (docs/compilers/openapi.md#allof-disjoint-conjuncts,
// docs/compilers/openapi.md#union-beside-structure,
// docs/compilers/openapi.md#enum-const): no such finding stays under
// openapi/degraded-construct.
func TestUnsatisfiableSchema_EachFindingOfNoInstanceTakesItsOwnCode(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, schema string
		at           []string
	}{
		{"conjuncts sharing no value", "{allOf: [{type: string}, {type: integer}]}", []string{""}},
		{"a dead branch beside a live one",
			"{type: object, properties: {k: {type: string}}, oneOf: [{$ref: '#/components/schemas/A'}, {type: string}]}",
			[]string{""}},
		{"every branch dead", "{type: object, properties: {k: {type: string}}, oneOf: [{type: string}, {type: integer}]}",
			[]string{""}},
		{"an enum member outside its type", "{type: string, enum: [a, 1]}", []string{"/enum/1"}},
		{"an enum member null its type excludes", "{type: string, enum: [a, null]}", []string{"/enum/1"}},
		{"a const outside its type", "{type: string, const: 1}", []string{"/const"}},
		{"a const null its type excludes", "{type: string, const: null}", []string{"/const"}},
		// A false entry admits nothing, so the position is the closed model
		// that asserts an object, beside which each entry's type is reported.
		{"entries declaring a type no object is beside a composed model", "{allOf: [false, {type: string}, {type: integer}]}",
			[]string{"/allOf/1", "/allOf/2"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			_, diags := parseVerified(t, fmt.Sprintf(`openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    A: {type: object, properties: {a: {type: string}}}
    S: %s
`, c.schema))
			for _, at := range c.at {
				pointer := "/components/schemas/S" + at
				assert.Equal(t, []ir.Severity{ir.SeverityWarning}, diagsAt(diags, diag.UnsatisfiableSchema, pointer),
					"one warning at %s", pointer)
			}
			for _, d := range diags {
				assert.False(t, d.Code == diag.DegradedConstruct && d.Severity == ir.SeverityWarning,
					"no degraded-construct warning stands: %s", d.Message)
			}
		})
	}
}
