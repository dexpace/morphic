// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/service"
	"github.com/dexpace/morphic/compilers/openapi/internal/service/servicetest"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// boundCycleSpec is a cycle of three schemas each reading the other two, the
// last admitting null beside them, so every member's answer changes.
const boundCycleSpec = `    A: {allOf: [{$ref: '#/components/schemas/B'}, {$ref: '#/components/schemas/C'}]}
    B: {anyOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/C'}]}
    C: {anyOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}, {type: 'null'}]}
`

// TestNullCycle_TheFixpointHoldsToItsBound holds the fixpoint settling a cycle
// to fixpointReadLimit: a run settles the dense cycle within it, every member
// admitting the null its last member does; held to a limit of no read, it
// records each member as overrun, and the site of one draws the invariant's
// error rather than a verdict trusted in silence.
func TestNullCycle_TheFixpointHoldsToItsBound(t *testing.T) {
	t.Parallel()
	serviceContext := servicetest.Context(t, openapitest.ComponentSpecVer("3.1.0", boundCycleSpec), service.Policy{})
	members := make([]*statement.Statement, 0, 3)
	for _, name := range []string{"A", "B", "C"} {
		members = append(members, heldAt(serviceContext.Ctx, jsontext.Pointer("/components/schemas/"+name)))
	}
	store := nullVerdictStore(serviceContext.Ctx)
	for _, st := range members {
		assert.True(t, nullVerdictOf(serviceContext.Ctx, st).mayAdmit(serviceContext.Ctx))
	}
	require.Empty(t, store.overran, "a cycle settles within its bound")

	cycle := newNullCycle(serviceContext.Ctx, members)
	assert.Equal(t, len(members)+nullReadingHeight*2, cycle.fixpointReadLimit(), "of the three, A alone reads the others itself; B and C read theirs through their branches")
	cycle.fixpoint(serviceContext.Ctx, store, 0, func(int) nullReading { return nullReadingAlike(nullSilent) }, keepingForbidden)
	for _, st := range members {
		assert.True(t, store.overran[st])
	}
	_, diags := refNullRef(serviceContext.Ctx, "type/x", members[0], siteAt("/components/schemas/A"))
	require.Len(t, diags, 1)
	assert.Equal(t, ir.SeverityError, diags[0].Severity)
	assert.Equal(t, diag.InternalInvariant, diags[0].Code)
	_, unsited := refNullRef(serviceContext.Ctx, "type/x", members[0], nullSite{})
	assert.Empty(t, unsited, "a schema read across a reference reports at its own site")
}

// TestNullLift_ALiftAskedInsideAnotherIsNotTrusted holds a null branch beside
// an object keeping null out, whose null the policy lifts for the whole
// schema when read alone, to no lift where it is asked while another lift's
// union reading is under way, which reads only verdicts already settled: the
// schema is recorded as unlifted, and its site draws the invariant's error.
func TestNullLift_ALiftAskedInsideAnotherIsNotTrusted(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpecVer("3.1.0", `    L: {type: object, properties: {a: {type: string}}, oneOf: [{type: 'null'}]}
`)
	alone := servicetest.Context(t, spec, service.Policy{})
	assert.True(t, nullVerdictOf(alone.Ctx, heldAt(alone.Ctx, "/components/schemas/L")).admits(alone.Ctx), "read alone, the branch's null is lifted")

	nested := servicetest.Context(t, spec, service.Policy{})
	st := heldAt(nested.Ctx, "/components/schemas/L")
	store := nullVerdictStore(nested.Ctx)
	store.lifting = true
	assert.False(t, nullVerdictOf(nested.Ctx, st).admits(nested.Ctx), "asked inside another lift, none is read")
	require.True(t, store.unlifted[st])
	_, diags := refNullRef(nested.Ctx, "type/x", st, siteAt("/components/schemas/L"))
	require.Len(t, diags, 1)
	assert.Equal(t, ir.SeverityError, diags[0].Severity)
	assert.Equal(t, diag.InternalInvariant, diags[0].Code)
	assert.Contains(t, diags[0].Message, "inside another schema's union reading")
}
