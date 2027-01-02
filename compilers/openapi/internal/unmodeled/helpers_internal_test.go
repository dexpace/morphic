// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package unmodeled

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	"github.com/speakeasy-api/openapi/marshaller"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
)

// The helpers below are written here as well as in annotation's tests: they
// build what yamltree, provenance and schemaast serve, which openapitest does
// not import, and no package's tests can import another's.

// pastMergeBound nests body under merges of `<<` one level deeper than
// yamltree.MergeDepthLimit, which the parser reads and the compiler's view does
// not reach.
func pastMergeBound(body string) string {
	return openapitest.NestedMerges(yamltree.MergeDepthLimit+1, body)
}

// schemaFromYAML is openapitest.SchemaFromYAML for a body that is a schema
// object.
func schemaFromYAML(t *testing.T, body string) *oas3.Schema {
	t.Helper()
	schema := openapitest.SchemaFromYAML(t.Context(), t, body).GetSchema()
	require.NotNil(t, schema, "the fixture is a schema, not a bare boolean")
	return schema
}

// sourced places a compile whose every position is in the source at index.
func sourced(index int) provenance.DocLocator { return provenance.DocLocator{Source: index} }

// overlaid places a compile where an overlay at source 1 touched exactly
// pointers, and every other position in source 0, the base document.
func overlaid(pointers ...jsontext.Pointer) provenance.DocLocator {
	touched := provenance.NewOverlayTrie()
	for _, pointer := range pointers {
		at := touched.Root()
		for token := range pointer.Tokens() {
			at = touched.Child(at, token)
		}
		at.Write()
	}
	return provenance.DocLocator{Overlay: provenance.Attributed(1, touched)}
}

// standalone returns js read alone, by a cache that knows no bindings and reads
// no rows.
func standalone(js *oas3.JSONSchema[oas3.Referenceable]) *schemaast.NormalizedSchema {
	return schemaast.NewSchemaCache(schemaast.Source{}).Of(js)
}

// standaloneSchema is standalone for a schema object, nil for a nil schema.
func standaloneSchema(schema *oas3.Schema) *schemaast.Schema {
	if schema == nil {
		return nil
	}
	return standalone(oas3.NewJSONSchemaFromSchema[oas3.Referenceable](schema)).Schema
}

// schemaFromYAMLUnvalidated is schemaFromYAML for a body the library's own
// validation reports, which it discards.
func schemaFromYAMLUnvalidated(t *testing.T, body string) *oas3.Schema {
	t.Helper()
	var js oas3.JSONSchema[oas3.Referenceable]
	_, err := marshaller.Unmarshal(t.Context(), strings.NewReader(body), &js)
	require.NoError(t, err)
	schema := js.GetSchema()
	require.NotNil(t, schema, "the fixture is a schema, not a bare boolean")
	return schema
}
