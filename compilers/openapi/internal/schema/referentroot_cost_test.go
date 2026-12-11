// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
)

// referencesTo writes target, a schema named T, and a model whose uses
// properties are each a $ref to T with a default, as a document naming one
// value set or union from many places does.
func referencesTo(target string, uses int, rest ...string) string {
	var builder strings.Builder
	builder.WriteString("    T: " + target + "\n    Holder:\n      type: object\n      properties:\n")
	for i := range uses {
		fmt.Fprintf(&builder, "        p%d: {$ref: '#/components/schemas/T', default: 1}\n", i)
	}
	for _, component := range rest {
		builder.WriteString("    " + component + "\n")
	}
	return openapitest.ComponentSpec(builder.String())
}

// TestSiteRoot_ReadsEachReferentOnceARun pins that what a referenced schema's
// node is, read where it is written, is read once a run however many $refs
// name it, and so is all a reference to it reaches: an enum named from 8 or 64
// properties is read once, and a union of two models with each model once
// more, so a value set's members are not read again at each reference.
func TestSiteRoot_ReadsEachReferentOnceARun(t *testing.T) {
	t.Parallel()
	models := []string{"M0: {type: integer, format: int32}", "M1: {type: integer, format: int64}"}
	union := "{oneOf: [{$ref: '#/components/schemas/M0'}, {$ref: '#/components/schemas/M1'}]}"
	for _, uses := range []int{8, 64} {
		_, diags, sites, reached := schema.LowerSpecCountingReferentReads(t, referencesTo("{type: integer, enum: [1, 2, 3]}", uses))
		openapitest.RequireNoErrorDiags(t, diags)
		assert.Equal(t, 1, sites, "%d references read the enum once", uses)
		assert.Equal(t, 1, reached, "%d references read what the enum reaches once", uses)
		_, diags, sites, reached = schema.LowerSpecCountingReferentReads(t, referencesTo(union, uses, models...))
		openapitest.RequireNoErrorDiags(t, diags)
		assert.Equal(t, 3, sites, "%d references read the union and each model once", uses)
		assert.Equal(t, 3, reached, "%d references read what each of them reaches once", uses)
	}
}
