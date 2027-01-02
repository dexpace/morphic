// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package servicectxtest

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi/internal/load"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
)

// Context returns the context over spec, loaded as the source spec.yaml at
// index 0, under policy. It fails t where the load returns an error or refuses
// the source; what the load reports is its own tests' to read. A test of the
// schema lowering takes its embedded schemactx.Context.
func Context(t testing.TB, spec string, policy servicectx.Policy) servicectx.Context {
	t.Helper()
	doc, _, err := load.Load(t.Context(), 0, compilers.Source{Path: "spec.yaml", Data: []byte(spec)}, load.Options{})
	require.NoError(t, err)
	require.NotNil(t, doc, "the load refused the source")
	return servicectx.New(0, doc, policy)
}
