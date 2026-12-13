// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package plan_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/emitters/plan"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
)

// build plans doc under policy and requires that it reported nothing.
func build(t *testing.T, doc *ir.Document, policy plan.Policy) *plan.Plan {
	t.Helper()
	built, diagnostics := plan.Build(doc, irfacts.New(doc), policy)
	require.Empty(t, diagnostics)
	require.NotNil(t, built)
	return built
}

// property declares the member name of owner, shaped by mutate when it is not
// nil.
func property(owner ir.TypeID, name string, mutate func(*ir.Property)) ir.Property {
	declared := ir.Property{
		ID:   ir.PropertyID(string(owner) + "/" + name),
		Name: ir.NamingFor(name),
		Type: ir.TypeRef{Target: "type/string"},
	}
	if mutate != nil {
		mutate(&declared)
	}
	return declared
}
