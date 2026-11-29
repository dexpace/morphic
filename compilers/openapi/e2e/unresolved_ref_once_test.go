// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
)

// pastMergeBoundSpec is a 3.1 document whose x-m64 is a mapping merging
// through 64 levels of `<<` a $ref to target, which the compiler does not
// expand, beside the schemas given, each one line of YAML.
func pastMergeBoundSpec(target string, schemas ...string) string {
	var b strings.Builder
	b.WriteString("openapi: 3.1.0\ninfo: {title: t, version: \"1\"}\npaths: {}\n")
	fmt.Fprintf(&b, "x-m0: &m0 {$ref: '%s'}\n", target)
	for i := 1; i <= 64; i++ {
		fmt.Fprintf(&b, "x-m%d: &m%d\n  <<: *m%d\n", i, i, i-1)
	}
	b.WriteString("components:\n  schemas:\n    Ok: {type: string}\n")
	for _, schema := range schemas {
		b.WriteString("    " + schema + "\n")
	}
	return b.String()
}

// TestUnresolvedRef_ABranchPastTheMergeBoundIsReportedOnce holds GitHub
// #1570's reproduction to one writer per unresolved $ref: a branch whose $ref
// lies past the merge bound draws one openapi/unresolved-ref, at the branch
// and naming its $ref, however many other $refs name the branch and whichever
// composition holds it.
func TestUnresolvedRef_ABranchPastTheMergeBoundIsReportedOnce(t *testing.T) {
	t.Parallel()
	const ok = "#/components/schemas/Ok"
	for _, tc := range []struct {
		name, target, at string
		schemas          []string
	}{
		{"an allOf entry", ok, "allOf/0", []string{"Y: {allOf: [{<<: *m64}]}"}},
		{"an allOf entry another entry names", ok, "allOf/0",
			[]string{"Y: {allOf: [{<<: *m64}, {$ref: '#/components/schemas/Y/allOf/0'}]}"}},
		{"an allOf entry a property names", ok, "allOf/0",
			[]string{"Y: {allOf: [{<<: *m64}]}", "H: {type: object, properties: {p: {$ref: '#/components/schemas/Y/allOf/0'}}}"}},
		{"an allOf entry a component names", ok, "allOf/0",
			[]string{"Y: {allOf: [{<<: *m64}]}", "Z: {$ref: '#/components/schemas/Y/allOf/0'}"}},
		{"a loop past the bound", "#/components/schemas/Y/allOf/1", "allOf/0",
			[]string{"Y: {allOf: [{<<: *m64}, {$ref: '#/components/schemas/Y/allOf/0'}]}"}},
		{"a oneOf branch beside structure a property names", ok, "oneOf/0",
			[]string{"Y: {type: object, oneOf: [{<<: *m64}], properties: {p: {$ref: '#/components/schemas/Y/oneOf/0'}}}"}},
		{"a oneOf branch beside structure a component names", ok, "oneOf/0",
			[]string{"Y: {type: object, oneOf: [{<<: *m64}]}", "Z: {$ref: '#/components/schemas/Y/oneOf/0'}"}},
		{"an anyOf branch beside structure a property names", ok, "anyOf/0",
			[]string{"Y: {type: object, anyOf: [{<<: *m64}], properties: {p: {$ref: '#/components/schemas/Y/anyOf/0'}}}"}},
		{"a oneOf branch beside structure", ok, "oneOf/0", []string{"Y: {type: object, oneOf: [{<<: *m64}, {type: object}]}"}},
		{"a plain oneOf branch another names", ok, "oneOf/0",
			[]string{"Y: {oneOf: [{<<: *m64}, {$ref: '#/components/schemas/Y/oneOf/0'}]}"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, diags := compileAnnotationSpec(t, "merge", pastMergeBoundSpec(tc.target, tc.schemas...))
			var reports []string
			for _, diagnostic := range diags {
				if diagnostic.Code == diag.UnresolvedRef {
					reports = append(reports, string(diagnostic.Provenance.Pointer)+": "+diagnostic.Message)
				}
			}
			if !assert.Len(t, reports, 1, "one report: %v", reports) {
				return
			}
			assert.True(t, strings.HasPrefix(reports[0], "/components/schemas/Y/"+tc.at+": "), "at the branch: %s", reports[0])
			assert.Contains(t, reports[0], `$ref "`+tc.target+`"`)
		})
	}
}
