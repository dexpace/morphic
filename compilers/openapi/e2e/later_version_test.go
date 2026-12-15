// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// laterVersionCase is the conformance spec writing every construct a later
// minor added, in a document declaring 3.0.3.
const laterVersionCase = "later-version-constructs"

// assertLaterVersionConstructs pins a sample of the case's readings, one per
// kind of object and a schema's keyword, each as a 3.1 or 3.2 document lowers
// it, and that nothing is called undefined. TestLaterVersionConstructs_LowerAsInTheVersionThatAddedThem
// holds the whole document to that.
func assertLaterVersionConstructs(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	require.Len(t, doc.Servers, 1)
	assert.Equal(t, "production", doc.Servers["server/openapi/servers/0"].Name.Source)
	require.NotEmpty(t, doc.TagDefs)
	assert.Equal(t, "catalog", doc.TagDefs[0].Parent)

	search, ok := operationByName(doc, "searchBooks")
	require.True(t, ok)
	assert.Equal(t, "QUERY", search.Bindings.HTTP[0].Method)
	purge, ok := operationByName(doc, "purgeBooks")
	require.True(t, ok)
	assert.Equal(t, "PURGE", purge.Bindings.HTTP[0].Method)
	list, ok := operationByName(doc, "listBooks")
	require.True(t, ok)
	assert.Equal(t, ir.HTTPLocationQuerystring, list.Bindings.HTTP[0].ParamBindings[0].Location)
	assert.Equal(t, "The books.", list.Responses[0].Docs.Summary)
	require.Len(t, list.Errors, 1)
	assert.Equal(t, ir.Docs{Summary: "No such book.", Description: "not found"}, list.Errors[0].Docs,
		"a Reference Object's summary folds over the target's docs, as in 3.1")
	assert.Equal(t, ir.ReasonOutOfScope, doc.Unmodeled["openapi:jsonSchemaDialect"].Reason)

	item, ok := doc.Types[ir.TypeID("type/openapi/components/schemas/Item")].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, item.XML)
	assert.Equal(t, "element", item.XML.NodeType)
	require.NotNil(t, item.Discriminator)
	assert.Equal(t, ir.TypeID("type/openapi/components/schemas/Novel"), item.Discriminator.Default)

	_, ok = doc.Types[ir.TypeID("type/anonymous/components/schemas/Edition/properties/number")].(*ir.Literal)
	assert.True(t, ok, "a const a 3.0 schema writes lowers as in 3.1")
	assert.Contains(t, openapitest.PointersOf(diags, diag.LaterVersionConstruct),
		jsontext.Pointer("/components/schemas/Edition/properties/number/const"), "and is a later minor's construct")

	assert.False(t, slices.ContainsFunc(diags, func(diagnostic ir.Diagnostic) bool { return diagnostic.Code == diag.UnknownObjectKey }),
		"a construct a later minor defines is not an undefined key")
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.LaterVersionConstruct {
			assert.Equal(t, ir.SeverityWarning, diagnostic.Severity)
		}
	}
}

// TestLaterVersionConstructs_LowerAsInTheVersionThatAddedThem is the rule as a
// test: the case declared at each minor the compiler reads lowers to one
// document, and its diagnostics differ only by the warnings naming a construct
// added after the declared minor. 3.1 is owed fewer of them than 3.0, and 3.2
// none.
func TestLaterVersionConstructs_LowerAsInTheVersionThatAddedThem(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join(conformanceDir, laterVersionCase+".yaml"))
	require.NoError(t, err)
	compile := func(version string) (string, []string, []string) {
		t.Helper()
		src := strings.Replace(string(data), "openapi: 3.0.3", "openapi: "+version, 1)
		doc, diags, err := openapi.New().Compile(t.Context(),
			[]compilers.Source{{Path: "spec.yaml", Data: []byte(src)}}, compilers.Options{})
		require.NoError(t, err)
		require.NotNil(t, doc)
		var later, others []string
		for _, diagnostic := range diags {
			line := fmt.Sprintf("%s %s %s", diagnostic.Severity, diagnostic.Code, diagnostic.Provenance.Pointer)
			if diagnostic.Code == diag.LaterVersionConstruct {
				later = append(later, line)
			} else {
				others = append(others, line)
			}
		}
		return encodedWithoutSourcesOrFindings(t, doc), later, others
	}
	body32, later32, others32 := compile("3.2.0")
	assert.Empty(t, later32)
	body31, later31, others31 := compile("3.1.0")
	body30, later30, others30 := compile("3.0.3")

	assert.Equal(t, body32, body31, "a 3.1 document lowers as a 3.2 one")
	assert.Equal(t, body32, body30, "a 3.0 document lowers as a 3.2 one")
	// A rule a minor adds binds a document declaring it, and no older one, whose
	// construct the later-version warning already names.
	until31 := slices.DeleteFunc(slices.Clone(others32), func(line string) bool {
		return strings.Contains(line, "validation-mutually-exclusive-fields")
	})
	assert.Equal(t, until31, others31)
	assert.Equal(t, until31, others30)
	assert.NotEmpty(t, later31)
	assert.Subset(t, later30, later31, "what 3.2 added is owed to 3.0 as to 3.1")
	assert.Greater(t, len(later30), len(later31), "and what 3.1 added to 3.0 alone")
}

// TestXML_NodeTypeIsReadAtEveryVersion pins the 3.2 XML nodeType:
// ir.XMLHints.NodeType already existed and its GoDoc already named the version,
// so this is the wiring. Below 3.2 it reads the same, and load adds that the
// field is a later version's (GitHub #864).
func TestXML_NodeTypeIsReadAtEveryVersion(t *testing.T) {
	t.Parallel()
	const body = `    S:
      type: object
      properties:
        n:
          type: string
          xml: {nodeType: text}
`
	for _, version := range []string{"3.2.0", "3.1.0", "3.0.3"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, "openapi: "+version+
				"\ninfo: {title: T, version: \"1\"}\npaths: {}\ncomponents:\n  schemas:\n"+body)
			openapitest.RequireNoErrorDiags(t, diags)
			model, ok := doc.Types[ir.TypeID("type/openapi/components/schemas/S")].(*ir.Model)
			require.True(t, ok)
			property, ok := openapitest.PropertiesByWire(model.Properties)["n"]
			require.True(t, ok)
			require.NotNil(t, property.XML)
			assert.Equal(t, "text", property.XML.NodeType)
			assert.False(t, openapitest.HasDiag(diags, diag.UnknownObjectKey))
			assert.Equal(t, version != "3.2.0", openapitest.HasDiagCodeAt(diags, diag.LaterVersionConstruct,
				"/components/schemas/S/properties/n/xml/nodeType"))
		})
	}
}
