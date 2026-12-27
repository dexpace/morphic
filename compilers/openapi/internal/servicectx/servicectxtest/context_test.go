// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package servicectxtest_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx/servicectxtest"
)

// TestContext_LowersWhatTheLoadPhaseRead pins the context the helper hands a
// test: over the document the load phase read and bound, named as the source
// spec.yaml, under the policy it was given.
func TestContext_LowersWhatTheLoadPhaseRead(t *testing.T) {
	t.Parallel()
	const spec = "openapi: 3.1.0\ninfo: {title: T, version: \"1\"}\npaths: {}\n" +
		"components: {schemas: {A: {type: string}}}\n"

	serviceContext := servicectxtest.Context(t, spec, servicectx.Policy{Grouping: servicectx.GroupByPathPrefix})

	require.NotNil(t, serviceContext.Doc)
	assert.Equal(t, "3.1.0", serviceContext.Doc.GetOpenAPI())
	assert.Equal(t, "spec.yaml", serviceContext.Sources()[0].Path)
	assert.Equal(t, 0, serviceContext.SrcIndex)
	assert.True(t, serviceContext.DeclaresSchema("A"))
	assert.NotNil(t, serviceContext.Bindings(), "the load phase bound the source")
	assert.Equal(t, servicectx.GroupByPathPrefix, serviceContext.Grouping)
}
