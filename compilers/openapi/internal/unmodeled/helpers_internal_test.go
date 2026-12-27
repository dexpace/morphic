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

func pastMergeBound(body string) string {
	return openapitest.NestedMerges(yamltree.MergeDepthLimit+1, body)
}

func schemaFromYAML(t *testing.T, body string) *oas3.Schema {
	t.Helper()
	var js oas3.JSONSchema[oas3.Referenceable]
	valErrs, err := marshaller.Unmarshal(t.Context(), strings.NewReader(body), &js)
	require.NoError(t, err)
	require.Empty(t, valErrs, "the fixture parses cleanly")
	schema := js.GetSchema()
	require.NotNil(t, schema, "the fixture is a schema, not a bare boolean")
	return schema
}

func sourced(index int) provenance.DocLocator { return provenance.DocLocator{Source: index} }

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

func standalone(js *oas3.JSONSchema[oas3.Referenceable]) *schemaast.NormalizedSchema {
	return schemaast.NewSchemaCache(schemaast.Source{}).Of(js)
}

func standaloneSchema(schema *oas3.Schema) *schemaast.Schema {
	if schema == nil {
		return nil
	}
	return standalone(oas3.NewJSONSchemaFromSchema[oas3.Referenceable](schema)).Schema
}

func schemaFromYAMLUnvalidated(t *testing.T, body string) *oas3.Schema {
	t.Helper()
	var js oas3.JSONSchema[oas3.Referenceable]
	_, err := marshaller.Unmarshal(t.Context(), strings.NewReader(body), &js)
	require.NoError(t, err)
	schema := js.GetSchema()
	require.NotNil(t, schema, "the fixture is a schema, not a bare boolean")
	return schema
}
