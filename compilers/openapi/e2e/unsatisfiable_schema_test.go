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
		infoAt       []string // where an entry's own finding is an info beside the warning
	}{
		{"conjuncts sharing no value", "{allOf: [{type: string}, {type: integer}]}", []string{""}, nil},
		{"a dead branch beside a live one",
			"{type: object, properties: {k: {type: string}}, oneOf: [{$ref: '#/components/schemas/A'}, {type: string}]}",
			[]string{""}, nil},
		{"every branch dead", "{type: object, properties: {k: {type: string}}, oneOf: [{type: string}, {type: integer}]}",
			[]string{""}, nil},
		{"an enum member outside its type", "{type: string, enum: [a, 1]}", []string{"/enum/1"}, nil},
		{"an enum member null its type excludes", "{type: string, enum: [a, null]}", []string{"/enum/1"}, nil},
		{"a const outside its type", "{type: string, const: 1}", []string{"/const"}, nil},
		{"a const null its type excludes", "{type: string, const: null}", []string{"/const"}, nil},
		// A false entry admits nothing, so the position is a bottom drawing
		// its own warning, beside which each entry's type is an info.
		{"entries declaring a type no object is beside a false entry", "{allOf: [false, {type: string}, {type: integer}]}",
			[]string{""}, []string{"/allOf/1", "/allOf/2"}},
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
			for _, at := range c.infoAt {
				pointer := "/components/schemas/S" + at
				var severities []ir.Severity
				for _, d := range diags {
					if string(d.Provenance.Pointer) == pointer {
						severities = append(severities, d.Severity)
					}
				}
				assert.Equal(t, []ir.Severity{ir.SeverityInfo}, severities, "one info and no warning at %s", pointer)
			}
			for _, d := range diags {
				assert.False(t, d.Code == diag.DegradedConstruct && d.Severity == ir.SeverityWarning,
					"no degraded-construct warning remains: %s", d.Message)
			}
		})
	}
}
