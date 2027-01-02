// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schemaast_test

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/dialect"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx/servicectxtest"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
)

// everywhere returns the rows table reading every position with rules.
func everywhere(rules specrules.SchemaRules) dialect.Table {
	return dialect.NewBuilder(rules).Build()
}

// rulesAt returns the Schema Object's rows at version in the dialect named.
func rulesAt(t *testing.T, version, named string) specrules.SchemaRules {
	t.Helper()
	schemaRules, unread := specrules.Table().SchemaRules(version, named)
	require.False(t, unread, "%s %s", version, named)
	return schemaRules
}

// document returns an OpenAPI document of version whose components are
// schemas, each a line written in flow style.
func document(version string, schemas ...string) string {
	return openapitest.ComponentSpecVer(version, "    "+strings.Join(schemas, "\n    ")+"\n")
}

// tableOver loads spec and returns a table reading its bindings with rules,
// and the context positions in its document are taken from.
func tableOver(t *testing.T, spec string, rules specrules.SchemaRules) (*schemaast.SchemaCache, schemactx.Context) {
	t.Helper()
	serviceContext := servicectxtest.Context(t, spec, servicectx.Policy{})
	return schemaast.NewSchemaCache(schemaast.Source{Bindings: serviceContext.Bindings(), Rules: everywhere(rules)}), serviceContext.Context
}

// component returns the position of the component schema name.
func component(loweringContext schemactx.Context, name string) reftable.DocumentPointer {
	return loweringContext.DocPointer(jsontext.Pointer("/components/schemas/" + name))
}

// keyNames lists the names of the keys schema writes, in order.
func keyNames(schema *schemaast.Schema) []string {
	out := make([]string, 0, len(schema.Keys))
	for _, key := range schema.Keys {
		out = append(out, key.Name)
	}
	return out
}
