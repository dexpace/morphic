// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// componentsSpec is a 3.1 document with no paths whose component schemas are
// schemas, each line indented under schemas.
func componentsSpec(schemas string) string {
	return "openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n" + schemas
}

// modelNamed returns the component schema name, lowered to a model.
func modelNamed(t *testing.T, doc *ir.Document, name string) *ir.Model {
	t.Helper()
	model, ok := typeByName(doc, name).(*ir.Model)
	require.True(t, ok, "%s lowers to a model", name)
	return model
}

// memberOf returns model's member wire.
func memberOf(t *testing.T, model *ir.Model, wire string) ir.Property {
	t.Helper()
	property, ok := propertyByWire(model, wire)
	require.True(t, ok, "%s declares %s", model.ID, wire)
	return property
}

// manyUsesOfOneChain is n aliases of integer, each with a description of its
// own, and one model per alias folding a field typed by it beside one typed
// number: each fold reads its alias's chain.
func manyUsesOfOneChain(n int) string {
	var b strings.Builder
	b.WriteString("    I0: {type: integer, description: alias 0}\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "    I%d: {$ref: '#/components/schemas/I%d', description: alias %d}\n", i, i-1, i)
	}
	for i := range n {
		fmt.Fprintf(&b, "    W%d: {allOf: [{type: object, properties: {f: {$ref: '#/components/schemas/I%d'}}}, "+
			"{type: object, properties: {f: {type: number}}}]}\n", i, i)
	}
	return componentsSpec(b.String())
}

// TestAliasChains_ManyUsesOfOneChainFoldAlikePastSixtyFour pins a fold over an
// alias chain of any length: each of 70 models keeps the alias its field names
// over number, as those within 63 aliases do, where the 64th and later kept
// number and reported types the merge does not compare.
func TestAliasChains_ManyUsesOfOneChainFoldAlikePastSixtyFour(t *testing.T) {
	t.Parallel()
	doc, diags := parseVerified(t, manyUsesOfOneChain(70))

	assertNoErrorDiags(t, diags)
	for i := range 70 {
		field := memberOf(t, modelNamed(t, doc, fmt.Sprintf("W%d", i)), "f")
		assert.Equal(t, componentID(fmt.Sprintf("I%d", i)), field.Type.Target, "W%d keeps its alias", i)
		assert.Zero(t, countCode(diags, "openapi/degraded-construct", fmt.Sprintf("/components/schemas/W%d/allOf/0/properties/f", i)),
			"W%d reports no types the merge does not compare", i)
	}
}

// multipartThroughRefs is a multipart request body whose schema is a chain of
// hops $refs to an object declaring n, with an encoding entry naming no
// property.
func multipartThroughRefs(hops int) string {
	var b strings.Builder
	b.WriteString(`openapi: 3.1.0
info: {title: t, version: "1"}
paths:
  /u:
    post:
      requestBody:
        content:
          multipart/form-data:
            schema: {$ref: "#/components/schemas/L0"}
            encoding: {ghost: {contentType: text/plain}}
      responses: {"204": {description: ok}}
components:
  schemas:
`)
	for i := range hops {
		fmt.Fprintf(&b, "    L%d: {$ref: \"#/components/schemas/L%d\"}\n", i, i+1)
	}
	fmt.Fprintf(&b, "    L%d:\n      type: object\n      properties:\n        n: {type: string}\n", hops)
	return b.String()
}

// TestAliasChains_AnEncodingKeyNamingNoPartIsFoundThroughAnyChain pins the
// part walk's $ref chain: an encoding key naming no property draws
// openapi/unknown-encoding-key with the body reached through 64 or 200 $refs,
// as through 3, where past 63 the cut walk took the body to declare what it
// did not read.
func TestAliasChains_AnEncodingKeyNamingNoPartIsFoundThroughAnyChain(t *testing.T) {
	t.Parallel()
	for _, hops := range []int{3, 63, 64, 200} {
		_, diags := parseVerified(t, multipartThroughRefs(hops))

		assert.Equal(t, 1, countCode(diags, "openapi/unknown-encoding-key",
			"/paths/~1u/post/requestBody/content/multipart~1form-data/encoding/ghost"), "%d $refs", hops)
	}
}

// lastModifiedThroughAliases is a response header Last-Modified whose schema
// reaches a date-time string through n aliases, each with a description.
func lastModifiedThroughAliases(n int) string {
	var b strings.Builder
	b.WriteString(`openapi: 3.1.0
info: {title: t, version: "1"}
paths:
  /x:
    get:
      operationId: getX
      responses:
        "200":
          description: ok
          headers:
            Last-Modified: {schema: {$ref: '#/components/schemas/C0'}}
components:
  schemas:
`)
	for i := range n {
		fmt.Fprintf(&b, "    C%d: {$ref: '#/components/schemas/C%d', description: d%d}\n", i, i+1, i)
	}
	fmt.Fprintf(&b, "    C%d: {type: string, format: date-time}\n", n)
	return b.String()
}

// TestAliasChains_AnHTTPDateIsInferredThroughAnyChain pins the convention's
// chain: a Last-Modified header reaching a date-time through 63 or 200
// aliases draws openapi/inferred-http-date, as one through 62 does, where the
// walk cut at 64 hops drew none.
func TestAliasChains_AnHTTPDateIsInferredThroughAnyChain(t *testing.T) {
	t.Parallel()
	for _, n := range []int{62, 63, 200} {
		_, diags := parseVerified(t, lastModifiedThroughAliases(n))

		assert.Equal(t, 1, countCode(diags, "openapi/inferred-http-date", "/paths/~1x/get/responses/200/headers/Last-Modified"),
			"%d aliases", n)
	}
}

// defaultOverAFarBound is a field typed by the head of n aliases of a string
// at most 2 long, with a default of 7 characters.
func defaultOverAFarBound(n int) string {
	var b strings.Builder
	b.WriteString("    I0: {type: string, maxLength: 2, description: alias 0}\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "    I%d: {$ref: '#/components/schemas/I%d', description: alias %d}\n", i, i-1, i)
	}
	fmt.Fprintf(&b, "    M: {type: object, properties: {f: {$ref: '#/components/schemas/I%d', default: toolong}}}\n", n-1)
	return componentsSpec(b.String())
}

// TestAliasChains_ADefaultOutsideAFarBoundIsFoundThroughAnyChain pins the
// pass's chain: a default the far alias's bound refuses draws
// pass/invalid-default-value over 70 and 200 aliases, as over 60, where the
// pass's walk cut at 64 hops drew nothing.
func TestAliasChains_ADefaultOutsideAFarBoundIsFoundThroughAnyChain(t *testing.T) {
	t.Parallel()
	for _, n := range []int{60, 70, 200} {
		_, diags := parseVerified(t, defaultOverAFarBound(n))

		assert.Equal(t, 1, countCode(diags, "pass/invalid-default-value", "/components/schemas/M/properties/f"), "%d aliases", n)
	}
}

// sharedAliasPastSixtyFour is a chain of n aliases of integer and, beside its
// head, an alias K of its alias I(far), each a field of W folded against the
// other: the fold reads where the two chains intersect and what each adds
// there.
func sharedAliasPastSixtyFour(n, far int) string {
	var b strings.Builder
	b.WriteString("    I0: {type: integer, description: alias 0}\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "    I%d: {$ref: '#/components/schemas/I%d', description: alias %d}\n", i, i-1, i)
	}
	fmt.Fprintf(&b, "    K: {$ref: '#/components/schemas/I%d', description: k}\n", far)
	fmt.Fprintf(&b, "    W: {allOf: [{type: object, properties: {f: {$ref: '#/components/schemas/I%d'}}}, "+
		"{type: object, properties: {f: {$ref: '#/components/schemas/K'}}}]}\n", n-1)
	return componentsSpec(b.String())
}

// foldReports returns, sorted, the messages of the reports at pointer, each
// spelling head as <head>, so chains of two lengths report comparably.
func foldReports(diags []ir.Diagnostic, pointer string, head ir.TypeID) []string {
	headName := strings.TrimPrefix(string(head), "type/openapi/components/schemas/")
	var out []string
	for _, diagnostic := range diags {
		if string(diagnostic.Provenance.Pointer) == pointer {
			message := strings.ReplaceAll(diagnostic.Message, string(head), "<head>")
			message = strings.ReplaceAll(message, `"`+headName+`"`, `"<head>"`)
			out = append(out, diagnostic.Code+": "+message)
		}
	}
	slices.Sort(out)
	return out
}

// TestAliasChains_ASharedAliasIsReadAtAnyDepth pins sharedAlias and
// relateAliasChainTo on a long chain: the fold of a chain's head beside an
// alias of its far end gives the same field, the head, alike to the alias and
// the least, and the same reports at 70 and 200 aliases as at 60, where past 64
// the cut chain read as no alias of that node, so the fold reported types it
// does not compare.
func TestAliasChains_ASharedAliasIsReadAtAnyDepth(t *testing.T) {
	t.Parallel()
	const at = "/components/schemas/W/allOf/1/properties/f"
	control, controlDiags := parseVerified(t, sharedAliasPastSixtyFour(60, 0))
	want := memberOf(t, modelNamed(t, control, "W"), "f")
	require.Equal(t, componentID("I59"), want.Type.Target, "the head at 60 aliases")
	wantReports := foldReports(controlDiags, at, componentID("I59"))
	require.NotEmpty(t, wantReports, "the fold reports at 60 aliases")
	for _, n := range []int{70, 200} {
		doc, diags := parseVerified(t, sharedAliasPastSixtyFour(n, 0))

		head := componentID(fmt.Sprintf("I%d", n-1))
		assert.Equal(t, head, memberOf(t, modelNamed(t, doc, "W"), "f").Type.Target, "%d aliases take the head, as 60 do", n)
		assert.Equal(t, wantReports, foldReports(diags, at, head), "%d aliases report what 60 do", n)
	}
}
