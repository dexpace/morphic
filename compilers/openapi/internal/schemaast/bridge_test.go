// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schemaast_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
)

// TestParsed_HandsBackWhatTheStatementWasReadFrom pins the bridges the
// operation walk takes the parser's value back through.
func TestParsed_HandsBackWhatTheStatementWasReadFrom(t *testing.T) {
	t.Parallel()
	table, loweringContext := tableOver(t, document("3.1.0", `A: {type: string}`, `B: {properties: {t: true}}`), rulesAt(t, "3.1.0", ""))
	stated := loweringContext.Bindings().SchemaAt(component(loweringContext, "A"))
	boolean := loweringContext.Bindings().SchemaAt(loweringContext.DocPointer("/components/schemas/B/properties/t"))
	require.NotNil(t, stated.GetSchema())

	assert.Same(t, stated, schemaast.ParsedAt(table.Of(stated)))
	assert.Same(t, stated.GetSchema(), schemaast.Parsed(table.Of(stated).Schema))
	assert.Same(t, boolean, schemaast.ParsedAt(table.Of(boolean)))
	assert.Nil(t, schemaast.Parsed(table.Of(boolean).Schema), "a boolean is no schema object")
	assert.Nil(t, schemaast.ParsedAt(table.Of(nil)))
	assert.Nil(t, schemaast.Parsed(table.Of(nil).Schema))
	assert.Nil(t, schemaast.ParsedAt(nil))
	assert.Nil(t, schemaast.Parsed(nil))
}
