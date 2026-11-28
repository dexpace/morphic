// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"testing"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	soa "github.com/speakeasy-api/openapi/openapi"

	"github.com/dexpace/morphic/ir"
)

// TestKeepUnreadAcross_NeedsAUnion drives the state its callers cannot
// produce, each handing it the Union its build just made: a node of another
// kind, which has no variants to keep beside.
func TestKeepUnreadAcross_NeedsAUnion(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	built := builtPosition{node: &ir.Scalar{ID: "type/anonymous/scalar"}, id: "type/anonymous/scalar"}
	diags := keepUnreadAcross(lowerer.Ctx, lowerer.Types, StandaloneSchema(&oas3.Schema{}), distributedShape, 0, "/p", stand{}, &built)
	assertInternalInvariant(t, diags)
}
