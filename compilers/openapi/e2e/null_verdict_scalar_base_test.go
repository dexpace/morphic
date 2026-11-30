// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// TestNullVerdict_AScalarsBaseIsWhatItsSchemaAdmitsInEverySpelling pins that
// the Base of the Scalar a component builds admits null where the component's
// schema does: an alias over the node its body lowered to, whatever it keeps
// (a union beside a scalar body, flat or apart across allOf entries, a keyword
// the body does not read), and a restriction its format names, each row's
// spellings alike.
func TestNullVerdict_AScalarsBaseIsWhatItsSchemaAdmitsInEverySpelling(t *testing.T) {
	t.Parallel()
	const branches = "[{type: string, maxLength: 5}, {type: boolean}]"
	for _, tc := range []struct {
		name, version string
		spellings     []string
		want          refNull
	}{
		{"a oneOf a nullable stands beside", "3.0.3", []string{
			"{type: string, nullable: true, oneOf: " + branches + "}",
			"{oneOf: " + branches + ", allOf: [{type: string, nullable: true}]}",
			"{type: string, nullable: true, allOf: [{oneOf: " + branches + "}]}",
		}, inferredNull},
		{"an anyOf a nullable stands beside", "3.0.3", []string{
			"{type: string, nullable: true, anyOf: " + branches + "}",
			"{anyOf: " + branches + ", allOf: [{type: string, nullable: true}]}",
			"{type: string, nullable: true, allOf: [{anyOf: " + branches + "}]}",
		}, inferredNull},
		{"a union admitting null", "3.1.0", []string{
			"{type: [string, 'null'], oneOf: [{type: string, maxLength: 5}, {type: boolean}, {type: 'null'}]}",
			"{allOf: [{type: [string, 'null']}], oneOf: [{type: string, maxLength: 5}, {type: boolean}, {type: 'null'}]}",
		}, refNull{Nullable: true}},
		{"a keyword the body does not read", "3.0.3", []string{
			"{type: string, nullable: true}",
			"{type: string, nullable: true, minItems: 1}",
			"{type: string, nullable: true, items: {type: string}}",
			"{allOf: [{type: string, nullable: true}], minItems: 1}",
		}, refNull{Nullable: true}},
		{"an entry standing for an allOf excluding null", "3.1.0", []string{
			"{type: [string, 'null'], minItems: 1, allOf: [{type: string}]}",
			"{allOf: [{type: [string, 'null'], minItems: 1}, {type: string}]}",
			"{type: [string, 'null'], oneOf: [{maxLength: 3}, {type: boolean}], allOf: [{type: string}]}",
			"{allOf: [{type: [string, 'null'], oneOf: [{maxLength: 3}, {type: boolean}]}, {type: string}]}",
		}, refNull{}},
		{"a restriction its format names", "3.0.3", []string{
			"{type: string, format: byte, nullable: true}",
			"{allOf: [{type: string, format: byte, nullable: true}], description: d}",
			"{type: string, nullable: true, allOf: [{format: byte}]}",
			"{format: byte, allOf: [{type: string, nullable: true}]}",
			"{type: string, format: unknown, nullable: true}",
			"{allOf: [{type: string, format: unknown, nullable: true}], description: d}",
		}, refNull{Nullable: true}},
		{"a restriction a type list admits null beside", "3.1.0", []string{
			"{type: [string, 'null'], format: byte}",
			"{allOf: [{type: [string, 'null'], format: byte}], description: d}",
		}, refNull{Nullable: true}},
		{"a restriction a nullable stands beside a union with", "3.0.3", []string{
			"{type: string, format: byte, nullable: true, oneOf: " + branches + "}",
			"{oneOf: " + branches + ", allOf: [{type: string, format: byte, nullable: true}]}",
			"{type: string, format: byte, nullable: true, allOf: [{oneOf: " + branches + "}]}",
		}, inferredNull},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var schemas strings.Builder
			for i, spelling := range tc.spellings {
				schemas.WriteString("    S" + strconv.Itoa(i) + ": " + spelling + "\n")
			}
			doc, diags := parseVerified(t, openapitest.ComponentSpecVer(tc.version, schemas.String()))
			openapitest.RequireNoErrorDiags(t, diags)
			for i, spelling := range tc.spellings {
				alias, ok := doc.Types[componentID("S"+strconv.Itoa(i))].(*ir.Scalar)
				require.True(t, ok, spelling)
				require.NotNil(t, alias.Base, spelling)
				assert.Equal(t, tc.want, nullOf(*alias.Base), "%s: the Scalar's Base is what its own schema admits", spelling)
			}
		})
	}
}
