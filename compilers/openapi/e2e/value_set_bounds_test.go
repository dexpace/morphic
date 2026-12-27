// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestValueAdmission_AValueSetsTextBoundJudgesItsTextMembers holds a default
// to the length bound a value set writes, a mixed enum as its string twin:
// {enum: [ab, abc, 1], maxLength: 2} refuses the default abc, as
// {type: string, enum: [ab, abc], maxLength: 2} does, and the bound judges no
// member of another kind, so the default 1 is admitted.
func TestValueAdmission_AValueSetsTextBoundJudgesItsTextMembers(t *testing.T) {
	t.Parallel()
	spec := admissionSpec("3.1.0", "", "H: {type: object, properties: {"+strings.Join([]string{
		"mixed: {enum: [ab, abc, 1], maxLength: 2, default: abc}",
		"text: {type: string, enum: [ab, abc], maxLength: 2, default: abc}",
		"mixedNumber: {enum: [ab, abc, 1], maxLength: 2, default: 1}",
		"mixedShort: {enum: [ab, abc, 1], maxLength: 2, default: ab}",
	}, ", ")+"}}")
	_, diags := compiledAndValidated(t, spec)
	var refused []string
	for _, diagnostic := range diags {
		if diagnostic.Code == "pass/invalid-default-value" {
			refused = append(refused, strings.TrimPrefix(diagnostic.Provenance.Node, "property/openapi/components/schemas/H/properties/"))
		}
	}
	slices.Sort(refused)
	assert.Equal(t, []string{"mixed", "text"}, refused)
}
