// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// choiceBetween is a choice of two variants, each naming one parameter.
func choiceBetween(first, second ir.ParameterID) ir.ParamChoice {
	return ir.ParamChoice{
		Name: ir.Naming{Source: "which", Canonical: "which"},
		Variants: []ir.ParamVariant{
			{Name: ir.Naming{Source: "first", Canonical: "first"}, Params: []ir.ParameterID{first}},
			{Name: ir.Naming{Source: "second", Canonical: "second"}, Params: []ir.ParameterID{second}},
		},
	}
}

// TestValidate_ParamChoiceNamesItsOwnOperation pins that a choice among an
// operation's parameters names parameters of that operation: another
// operation's parameter is a well-formed reference, so only this check can say
// it is the wrong one, at the variant that holds it. The choice naming its
// own operation's parameters draws nothing.
func TestValidate_ParamChoiceNamesItsOwnOperation(t *testing.T) {
	t.Parallel()
	const (
		a, b  = ir.ParameterID("parameter/x/get/a/query"), ir.ParameterID("parameter/x/get/b/query")
		other = ir.ParameterID("parameter/x/post/id/query")
	)
	for _, tc := range []struct {
		name   string
		choice ir.ParamChoice
		want   []string
	}{
		{"its own parameters", choiceBetween(a, b), nil},
		{"the other operation's parameter in the second variant", choiceBetween(a, other),
			[]string{"operation/x/get/paramChoices/0/variants/1"}},
		{"the other operation's parameter in the first variant", choiceBetween(other, b),
			[]string{"operation/x/get/paramChoices/0/variants/0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			get := paramBindingOperation("operation/x/get",
				ir.Parameter{ID: a, Name: ir.Naming{Source: "a"}}, ir.Parameter{ID: b, Name: ir.Naming{Source: "b"}})
			get.ParamChoices = []ir.ParamChoice{tc.choice}
			post := paramBindingOperation("operation/x/post", ir.Parameter{ID: other, Name: ir.Naming{Source: "id"}})

			diags := validated(t, docWithOperations(get, post))
			assert.Equal(t, tc.want, mismatchesAt(diags))
			for _, diagnostic := range withCode(diags, "pass/param-binding-mismatch") {
				assert.Equal(t, ir.SeverityError, diagnostic.Severity, diagnostic.Message)
			}
		})
	}
}

// TestValidate_ParamChoiceNamingNoParameterIsDangling pins that a choice
// naming an ID no operation declares draws the dangling walk's report and not
// this check's, as a binding does.
func TestValidate_ParamChoiceNamingNoParameterIsDangling(t *testing.T) {
	t.Parallel()
	const a = ir.ParameterID("parameter/x/get/a/query")
	get := paramBindingOperation("operation/x/get", ir.Parameter{ID: a, Name: ir.Naming{Source: "a"}})
	get.ParamChoices = []ir.ParamChoice{choiceBetween(a, "parameter/x/get/ghost/query")}

	diags := validated(t, docWithOperation(get))
	require.Equal(t, 1, countCode(t, diags, "ir/dangling-parameter-ref"))
	assert.Empty(t, mismatchesAt(diags), "the dangling walk owns an ID nothing declares")
}
