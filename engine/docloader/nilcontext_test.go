// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package docloader_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/engine/docloader"
)

// TestReader_RefusesANilContext holds each way into the package that takes a
// context, and each reader a MemoryWithFallback hands its own to, to an error
// for a nil one, the caller's mistake, where asking it would panic.
func TestReader_RefusesANilContext(t *testing.T) {
	t.Parallel()
	held, err := docloader.NewMemory([]compilers.Source{{Path: "/specs/held.yaml", Data: []byte("held")}})
	require.NoError(t, err)
	reading := func(documents compilers.DocumentReader, location string) func(context.Context) ([]byte, error) {
		return func(ctx context.Context) ([]byte, error) {
			read, readErr := documents.ReadDocument(ctx, compilers.DocumentRequest{Location: location})
			return read.Data, readErr
		}
	}
	for name, read := range map[string]func(context.Context) ([]byte, error){
		"ReadRegularFile": func(ctx context.Context) ([]byte, error) {
			return docloader.ReadRegularFile(ctx, "/specs/held.yaml", 0)
		},
		"Default, a file":                   reading(docloader.Default{}, "/specs/held.yaml"),
		"Default, a URL":                    reading(docloader.Default{}, "http://127.0.0.1:1/held.yaml"),
		"Memory":                            reading(held, "/specs/held.yaml"),
		"MemoryWithFallback, a held one":    reading(docloader.MemoryWithFallback{Memory: held}, "/specs/held.yaml"),
		"MemoryWithFallback, one from disk": reading(docloader.MemoryWithFallback{Memory: held}, "/specs/other.yaml"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var noContext context.Context
			got, readErr := read(noContext)
			require.EqualError(t, readErr, "nil context")
			assert.Nil(t, got)
		})
	}
}
