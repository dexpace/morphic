// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package docloader

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
)

// TestDefault_FetchRefusesAURLNoRequestCanBeBuiltFor pins fetch's own guard:
// locate has parsed every URL ReadDocument hands it, so only a direct call
// reaches the failure of building the request, which must fail the read
// without sending anything.
func TestDefault_FetchRefusesAURLNoRequestCanBeBuiltFor(t *testing.T) {
	t.Parallel()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	t.Cleanup(srv.Close)

	got, err := Default{Client: srv.Client()}.fetch(t.Context(), "http://[::1", compilers.DocumentRequest{})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "http://[::1")
	assert.Nil(t, got.Data)
	assert.Zero(t, hits.Load())
}
