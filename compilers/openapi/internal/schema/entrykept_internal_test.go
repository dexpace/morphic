// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"testing"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
)

// TestKeepEntryDynamicRef_AnEntryWritingNoneKeepsNothing pins that a dynamic
// reference an entry does not write is kept and reported nowhere.
func TestKeepEntryDynamicRef_AnEntryWritingNoneKeepsNothing(t *testing.T) {
	t.Parallel()
	lowerer := NewRawLowerer(&soa.OpenAPI{})
	var unmodeled ir.Unmodeled
	assert.Empty(t, keepEntryDynamicRef(lowerer.Ctx, &unmodeled, StandaloneSchema(&oas3.Schema{}), "$dynamicRef", "/p/allOf/1"))
	assert.Empty(t, unmodeled)
}
