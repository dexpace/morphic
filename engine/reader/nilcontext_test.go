// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reader_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/engine/reader"
)

// TestReader_RefusesANilContext holds each way into the package that takes a
// context, and each reader a Layered hands its own to, to an error for a nil
// one, the caller's mistake, where asking it would panic.
func TestReader_RefusesANilContext(t *testing.T) {
	t.Parallel()
	held, err := reader.NewMemory([]compilers.Source{{Path: "/specs/held.yaml", Data: []byte("held")}})
	require.NoError(t, err)
	reading := func(documents compilers.DocumentReader, location string) func(context.Context) ([]byte, error) {
		return func(ctx context.Context) ([]byte, error) {
			read, readErr := documents.ReadDocument(ctx, compilers.DocumentRequest{Location: location})
			return read.Data, readErr
		}
	}
	for name, read := range map[string]func(context.Context) ([]byte, error){
		"ReadSource":             func(ctx context.Context) ([]byte, error) { return reader.ReadSource(ctx, "/specs/held.yaml", 0) },
		"Disk, a file":           reading(reader.Disk{}, "/specs/held.yaml"),
		"Disk, a URL":            reading(reader.Disk{}, "http://127.0.0.1:1/held.yaml"),
		"Memory":                 reading(held, "/specs/held.yaml"),
		"Layered, a held one":    reading(reader.Layered{Held: held}, "/specs/held.yaml"),
		"Layered, one from disk": reading(reader.Layered{Held: held}, "/specs/other.yaml"),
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
