// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package refmodel_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/load"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/engine/docloader"
)

// TestScope_InDocument_ReadsTheDocumentItNames pins the scope content is read
// in by the document holding it: the source's own, whatever scope it is asked
// from, and another document's as the bindings read it, named by its path.
// The scope it is asked from is left as it was.
func TestScope_InDocument_ReadsTheDocumentItNames(t *testing.T) {
	t.Parallel()
	path := externalDocument(t)
	bound := loadBound(t, path, openapitest.ComponentSpec("    Other: {$ref: 'ext.yaml#/components/schemas/E'}\n"),
		load.Options{Reader: docloader.Default{}})
	foreign := bound.scope
	foreign.IsExternalDocument, foreign.ExternalDocumentName = true, "elsewhere.yaml"

	home := foreign.InDocument(reftable.Source)
	assert.False(t, home.IsExternalDocument, "the source's own content")
	assert.Empty(t, home.ExternalDocumentName)
	assert.True(t, foreign.IsExternalDocument, "the scope it was asked from is left as it was")

	referenceSite, ok := bound.doc.Bindings.ReferenceSiteAt(bound.component(t, "Other"))
	require.True(t, ok && referenceSite.HasReadableTarget(), "Other's $ref lands in ext.yaml")
	there := bound.scope.InDocument(referenceSite.Hop.Target.Doc)
	assert.True(t, there.IsExternalDocument, "ext.yaml holds E")
	assert.Equal(t, filepath.Join(filepath.Dir(path), "ext.yaml"), there.ExternalDocumentName)
	assert.False(t, bound.scope.IsExternalDocument, "the scope it was asked from is left as it was")
}
