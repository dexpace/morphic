// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package auth_test

import (
	"testing"

	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/speakeasy-api/openapi/sequencedmap"
	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/auth"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/load"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx/servicectxtest"
	"github.com/dexpace/morphic/ir"
)

// TestRegistrySchemes_SharesNothingWithTheRegistry pins the copy: what a caller
// does to the map it is handed reaches no later reading of the registry.
func TestRegistrySchemes_SharesNothingWithTheRegistry(t *testing.T) {
	t.Parallel()
	doc := &soa.OpenAPI{Components: &soa.Components{
		SecuritySchemes: sequencedmap.New(
			sequencedmap.NewElem("ghost", (*soa.ReferencedSecurityScheme)(nil))),
	}}
	serviceContext := servicectx.New(0, &load.Document{Doc: doc}, servicectx.Policy{})
	declared, _ := auth.LowerSecuritySchemes(serviceContext)
	reg := auth.NewRegistry(serviceContext, declared)

	clear(reg.Schemes())

	assert.Contains(t, reg.Schemes(), ids.UnresolvedAuthByName("ghost"))
}

// TestRegistryOf_SharesNothingWithTheDeclaredSchemes pins NewRegistry's copy:
// what a caller does to the map it handed over reaches no reading of the
// registry, as what a requirement adds to the registry never reaches the map
// (operation.TestLowerService_LeavesTheDeclaredSchemesAsTheyWere).
func TestRegistryOf_SharesNothingWithTheDeclaredSchemes(t *testing.T) {
	t.Parallel()
	id := ids.DeclaredAuth("key")
	declared := map[ir.AuthID]ir.AuthScheme{id: {ID: id}}
	reg := auth.NewRegistry(servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{}), declared)

	clear(declared)

	assert.Contains(t, reg.Schemes(), id)
}
