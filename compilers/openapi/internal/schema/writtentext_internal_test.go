// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
)

// TestSameText_AStatementPlacedNowhereRestatesNone pins the guard before any
// text is read: a statement holding no schema, or one placed nowhere, is
// written alike with none, whichever side it sits on.
func TestSameText_AStatementPlacedNowhereRestatesNone(t *testing.T) {
	t.Parallel()
	placed := &schemaast.NormalizedSchema{Schema: &schemaast.Schema{At: reftable.DocumentPointer{Pointer: "/components/schemas/A"}}}
	for name, pair := range map[string][2]*schemaast.NormalizedSchema{
		"no schema on either side": {{}, {}},
		"no schema on the first":   {{}, placed},
		"no schema on the second":  {placed, {}},
		"a schema placed nowhere":  {{Schema: &schemaast.Schema{}}, placed},
	} {
		assert.False(t, sameText(schemactx.Context{}, pair[0], pair[1]), name)
	}
}
