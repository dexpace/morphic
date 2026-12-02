// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

func TestProperty_UnquotedDateDefaultPreserved(t *testing.T) {
	t.Parallel()
	// TestEnum_UnquotedDatesStayClosedEnum's default sits at the component
	// level, which nothing lowers by itself; this covers the path that actually
	// surfaces the bug in practice — a date default declared on an object
	// property.
	spec := openapitest.ComponentSpec(`    S:
      type: object
      properties:
        d:
          type: string
          format: date
          default: 2021-01-01
`)
	doc, diags := schema.LowerSpec(t, spec)
	assert.Empty(t, diags, "no diagnostics at all: the date default converts cleanly")
	model, ok := doc.Types[componentID("S")].(*ir.Model)
	require.True(t, ok)
	require.Len(t, model.Properties, 1)
	require.NotNil(t, model.Properties[0].Default)
	assert.Equal(t, ir.Value{Kind: ir.ValueString, String: "2021-01-01"}, *model.Properties[0].Default)
}

func TestLower_PropertyDetailRichSchema(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    D:
      type: object
      externalDocs: {url: 'https://x', description: more}
      properties:
        withXml:
          type: string
          xml: {name: n, namespace: 'urn:x', prefix: p, wrapped: true, attribute: true}
        withExample: {type: string, example: hi, examples: [a, b]}
        withExt: {type: string, x-foo: bar}
        badDefault: {type: number, default: .inf}
`)
	doc, diags := schema.LowerSpec(t, spec)
	model := typeByName(doc, "D").(*ir.Model)
	assert.NotEmpty(t, model.Docs.ExternalDocs)
	byWire := openapitest.PropertiesByWire(model.Properties)
	require.NotNil(t, byWire["withXml"].XML)
	assert.Equal(t, new(true), byWire["withXml"].XML.Attribute)
	assert.Equal(t, "urn:x", byWire["withXml"].XML.Namespace)
	assert.Equal(t, new(true), byWire["withXml"].XML.Wrapped)
	assert.Len(t, byWire["withExample"].Examples, 3)
	assert.NotEmpty(t, byWire["withExt"].Unmodeled)
	var sawDefaultWarn bool
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityWarning && diagnostic.Code == diag.UnloweredConstruct {
			sawDefaultWarn = true
		}
	}
	assert.True(t, sawDefaultWarn, "malformed default warns")
	assert.Nil(t, byWire["badDefault"].Default, "and is dropped with its warning, not kept as a zero value")
}

func TestLower_RefTargetDescriptionFallback(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Owner:
      type: object
      properties:
        ref: {$ref: '#/components/schemas/Target'}
    Target:
      type: string
      description: target-desc
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model := typeByName(doc, "Owner").(*ir.Model)
	assert.Equal(t, "target-desc", model.Properties[0].Docs.Description)
}

func TestModel_DefaultBigLiteral(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    S:
      type: object
      properties:
        n: {type: integer, default: 9007199254740993}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model := doc.Types[componentID("S")].(*ir.Model)
	require.NotNil(t, model.Properties[0].Default)
	assert.Equal(t, ir.ValueNumber, model.Properties[0].Default.Kind)
	assert.Equal(t, ir.BigVal("9007199254740993"), model.Properties[0].Default.Number)
}

func TestFillPropertyDetail_UnconvertibleExampleDiagnosed(t *testing.T) {
	t.Parallel()
	// A custom tag is structurally unconvertible; the example must be skipped
	// (an example is an annotation, not a structural hole) but never silently —
	// the conversion error was previously discarded on the floor.
	spec := openapitest.ComponentSpec("    S:\n      type: object\n      properties:\n        n:\n          type: string\n          example: !foo bar\n")
	doc, diags := schema.LowerSpec(t, spec)
	model, ok := doc.Types[componentID("S")].(*ir.Model)
	require.True(t, ok)
	assert.Empty(t, model.Properties[0].Examples, "the unconvertible example is skipped, not appended")
	require.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.DegradedConstruct, ir.SeverityWarning))
	diagnostic, ok := openapitest.FirstDegradedWarning(diags)
	require.True(t, ok)
	assert.Equal(t, jsontext.Pointer("/components/schemas/S/properties/n/example"), diagnostic.Provenance.Pointer)
	assert.Contains(t, diagnostic.Message, "example:")
}

func TestModel_ReadOnlyWriteOnlyVisibility(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    S:
      type: object
      properties:
        r: {type: string, readOnly: true}
        w: {type: string, writeOnly: true}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model := doc.Types[componentID("S")].(*ir.Model)
	byName := openapitest.PropertiesByWire(model.Properties)
	assert.Equal(t, ir.Visibility{Only: []ir.Lifecycle{ir.LifecycleRead, ir.LifecycleDelete, ir.LifecycleQuery}}, byName["r"].Visibility)
	assert.Equal(t, ir.Visibility{Only: []ir.Lifecycle{ir.LifecycleCreate, ir.LifecycleUpdate}}, byName["w"].Visibility)
}

// TestModel_ReadOnlyAndWriteOnlyTogetherAreVisibleNowhere pins the answer for a
// property whose schema writes both flags: they admit disjoint lifecycle sets,
// so the property is admitted by none. Declaring both used to lower exactly as
// declaring readOnly alone did, in silence, while the same pairing spread over
// two allOf entries already intersected to InvisibleInEveryLifecycle and warned
// (GitHub #276).
func TestModel_ReadOnlyAndWriteOnlyTogetherAreVisibleNowhere(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    S:
      type: object
      properties:
        both: {type: string, readOnly: true, writeOnly: true}
        r: {type: string, readOnly: true}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model := doc.Types[componentID("S")].(*ir.Model)
	byName := openapitest.PropertiesByWire(model.Properties)

	assert.Equal(t, ir.Visibility{InvisibleInEveryLifecycle: true}, byName["both"].Visibility)
	assert.NotEqual(t, byName["r"].Visibility, byName["both"].Visibility,
		"declaring both flags must not lower exactly as declaring readOnly alone does")
	message := openapitest.DiagMessageAt(t, diags, diag.DisjointVisibility, ir.SeverityWarning,
		"/components/schemas/S/properties/both")
	assert.Contains(t, message, "writeOnly", "the report names the keyword that was being dropped")
	assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.DisjointVisibility, ir.SeverityWarning),
		"the property declaring one flag is not reported")
}

func TestModel_PasswordFormatSecret(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    S:
      type: object
      properties:
        pw: {type: string, format: password}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model := doc.Types[componentID("S")].(*ir.Model)
	assert.True(t, model.Properties[0].Secret)
}

func TestModel_PropertyDeprecation(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    S:
      type: object
      properties:
        old: {type: string, deprecated: true}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model := doc.Types[componentID("S")].(*ir.Model)
	assert.NotNil(t, model.Properties[0].Deprecation)
}

func TestModel_PropertyXML(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    S:
      type: object
      properties:
        p: {type: string, xml: {name: n, attribute: true}}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model := doc.Types[componentID("S")].(*ir.Model)
	require.NotNil(t, model.Properties[0].XML)
	assert.Equal(t, "n", model.Properties[0].XML.Name)
	assert.Equal(t, new(true), model.Properties[0].XML.Attribute)
}

func TestModel_RefSiblingDescriptionWins(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Target: {type: string, description: "target desc"}
    S:
      type: object
      properties:
        p:
          $ref: '#/components/schemas/Target'
          description: "sibling desc"
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model := doc.Types[componentID("S")].(*ir.Model)
	assert.Equal(t, "sibling desc", model.Properties[0].Docs.Description)
}

func TestSchema_RefTargetReadOnlyVisibility(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/RO'}
    RO: {type: string, readOnly: true}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model := typeByName(doc, "Owner").(*ir.Model)
	assert.NotEmpty(t, model.Properties[0].Visibility.Only, "readOnly from the ref target applies")
}

// TestPropertyAnnotations_KeptWhenAnOutsideRefNamesTheProperty covers
// TestInlinePosition_OutsideRefDoesNotMoveTheHome's collision at a position
// that has a carrier. A $ref naming a property's schema
// pointer hoists a node there, and the property then read that node as its own
// home and left its annotations to it — on top of the copy it had already
// written when it lowered first, and instead of any copy at all when it lowered
// second.
func TestPropertyAnnotations_KeptWhenAnOutsideRefNamesTheProperty(t *testing.T) {
	t.Parallel()
	owner := "    A: {type: object, properties: {p: " + openapitest.InlineProbeBody + "}}\n"
	outsider := "    Outsider: {$ref: '#/components/schemas/A/properties/p'}\n"
	for _, testCase := range []struct{ name, spec string }{
		{"reference declared first", openapitest.ComponentSpec(outsider + owner)},
		{"reference declared last", openapitest.ComponentSpec(owner + outsider)},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, testCase.spec)
			openapitest.RequireNoErrorDiags(t, diags)

			model, ok := doc.Types[componentID("A")].(*ir.Model)
			require.True(t, ok)
			property, ok := openapitest.PropertiesByWire(model.Properties)["p"]
			require.True(t, ok)
			assert.Equal(t, ir.TypeID("type/primitive/string"), property.Type.Target,
				"the property's own type is unchanged by the outside reference")
			openapitest.AssertProbeDocsKept(t, property.Docs)
			assert.Contains(t, property.Unmodeled, "openapi:x-vendor")
			assert.Contains(t, property.Unmodeled, "openapi:not")

			sc, ok := doc.Types["type/anonymous/components/schemas/A/properties/p"].(*ir.Scalar)
			require.True(t, ok, "and the referenced pointer still names the schema written there")
			assertProbeAnnotationsKept(t, sc)
		})
	}
}

// TestPropertyAnnotations_OneHomeWhenSchemaOwnsANode asserts the settlement of
// the double storage: a property whose schema hoists a node keeps that
// declaration's annotations there and not also on the ir.Property, so the two
// copies can never drift apart.
func TestPropertyAnnotations_OneHomeWhenSchemaOwnsANode(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    A:\n      type: object\n      properties:\n"+
			"        p: {type: object, description: DOC, deprecated: true, xml: {name: X}, x-vendor: V}\n"))
	openapitest.RequireNoErrorDiags(t, diags)

	owner, ok := doc.Types[componentID("A")].(*ir.Model)
	require.True(t, ok)
	property, ok := openapitest.PropertiesByWire(owner.Properties)["p"]
	require.True(t, ok)
	assert.Empty(t, property.Docs.Description, "the node the schema owns is the one home")
	assert.Nil(t, property.Deprecation)
	assert.Nil(t, property.XML)
	assert.Empty(t, property.Unmodeled)

	inner := doc.Types["type/anonymous/components/schemas/A/properties/p"]
	require.NotNil(t, inner)
	typeCommon := inner.Common()
	assert.Equal(t, "DOC", typeCommon.Docs.Description)
	assert.NotNil(t, typeCommon.Deprecation)
	require.NotNil(t, typeCommon.XML)
	assert.Equal(t, "X", typeCommon.XML.Name)
	assert.Contains(t, typeCommon.Unmodeled, "openapi:x-vendor")
}

// TestPropertyAnnotations_CarriedWhenSchemaOwnsNoNode is the other half of that
// rule, and the reason a property never hoists an alias of its own: a scalar
// property's declaration has ir.Property to land on already.
func TestPropertyAnnotations_CarriedWhenSchemaOwnsNoNode(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    A:\n      type: object\n      properties:\n        p: "+openapitest.InlineProbeBody+"\n"))
	openapitest.RequireNoErrorDiags(t, diags)

	owner, ok := doc.Types[componentID("A")].(*ir.Model)
	require.True(t, ok)
	property, ok := openapitest.PropertiesByWire(owner.Properties)["p"]
	require.True(t, ok)
	assert.Equal(t, ir.TypeID("type/primitive/string"), property.Type.Target, "a property keeps resolving to the shared primitive")
	assert.NotContains(t, doc.Types, ir.TypeID("type/anonymous/components/schemas/A/properties/p"))
	openapitest.AssertProbeDocsKept(t, property.Docs)
	assert.NotNil(t, property.Deprecation)
	openapitest.AssertProbeExample(t, property.Examples)
	require.NotNil(t, property.XML)
	assert.Equal(t, "X", property.XML.Name)
	assert.Contains(t, property.Unmodeled, "openapi:x-vendor")
	assert.Contains(t, property.Unmodeled, "openapi:not")
	require.NotNil(t, property.Constraints)
	require.NotNil(t, property.Constraints.MaxLength)
	assert.Equal(t, int64(3), *property.Constraints.MaxLength)
}

// TestPropertyDocs_RefTargetReachesTheCarrier pins the referent half of the
// documentation merge, keyword by keyword: a property that declares nothing but
// a $ref still carries what its referent documents, and the referent's own node
// keeps its copy. The rule docs/compilers/openapi.md#ref-use-site asks for that
// merge uniformly, so the three keywords stand or fall together — a fix that
// inherited only the description would leave the other two behind at every
// carrier.
func TestPropertyDocs_RefTargetReachesTheCarrier(t *testing.T) {
	t.Parallel()
	for _, keyword := range carrierDocKeywords() {
		t.Run(keyword.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec(docTarget()+
				"    Owner: {type: object, properties: {p: {$ref: '#/components/schemas/Target'}}}\n"))
			openapitest.RequireNoErrorDiags(t, diags)

			property := propertyOf(t, doc, "Owner", "p")
			assert.Equal(t, componentID("Target"), property.Type.Target, "a bare $ref needs no alias")
			assert.Equal(t, "REF-"+keyword.name, keyword.read(property.Docs), "the carrier reads the referent's %s", keyword.name)
			assert.Equal(t, "REF-"+keyword.name, keyword.read(doc.Types[componentID("Target")].Common().Docs),
				"and the referent keeps its own %s", keyword.name)
		})
	}
}

// TestPropertyDocs_UseSiteWinsKeywordByKeyword pins the other half: a keyword
// written beside the $ref replaces that field and only that field, the rest
// still arriving from the referent. Taking either schema whole fails every
// subtest.
func TestPropertyDocs_UseSiteWinsKeywordByKeyword(t *testing.T) {
	t.Parallel()
	for _, written := range carrierDocKeywords() {
		t.Run(written.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec(docTarget()+
				"    Owner: {type: object, properties: {p: {$ref: '#/components/schemas/Target', "+
				written.write("SITE")+"}}}\n"))
			openapitest.RequireNoErrorDiags(t, diags)

			property := propertyOf(t, doc, "Owner", "p")
			assert.Equal(t, componentID("Target"), property.Type.Target, "a carrier hoists no alias for its siblings")
			for _, keyword := range carrierDocKeywords() {
				want := "REF-" + keyword.name
				if keyword.name == written.name {
					want = "SITE"
				}
				assert.Equal(t, want, keyword.read(property.Docs), "%s, with %s written at the site", keyword.name, written.name)
			}
		})
	}
}

// TestFillPropertyDetail_SecretFollowsTheReferent pins both sides of the $ref
// read: a property referencing a redaction schema is secret at the use, as it
// is deprecated when its referent is (docs/compilers/openapi.md#password), and
// one referencing a plain string component stays not secret.
func TestFillPropertyDetail_SecretFollowsTheReferent(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Pw: {type: string, format: password}\n"+
			"    Plain: {type: string}\n"+
			"    Login: {type: object, properties: {secret: {$ref: '#/components/schemas/Pw'}, "+
			"plain: {$ref: '#/components/schemas/Plain'}}}\n"))
	openapitest.RequireNoErrorDiags(t, diags)

	assert.True(t, propertyOf(t, doc, "Login", "secret").Secret,
		"the use site reads the referent's format")
	assert.False(t, propertyOf(t, doc, "Login", "plain").Secret,
		"a $ref to a plain component stays not secret")
}

// docTarget is a component writing all three keywords, each valued after itself
// so a carrier reading one of them cannot be confused with a carrier reading
// another.
func docTarget() string {
	parts := make([]string, 0, len(carrierDocKeywords()))
	for _, keyword := range carrierDocKeywords() {
		parts = append(parts, keyword.write("REF-"+keyword.name))
	}
	return "    Target: {type: string, " + strings.Join(parts, ", ") + "}\n"
}

func carrierDocKeywords() []carrierDocKeyword {
	return []carrierDocKeyword{
		{"title",
			func(v string) string { return "title: " + v },
			func(docs ir.Docs) string { return docs.Summary }},
		{"description",
			func(v string) string { return "description: " + v },
			func(docs ir.Docs) string { return docs.Description }},
		{"externalDocs",
			func(v string) string { return "externalDocs: {url: 'https://e.example', description: " + v + "}" },
			func(docs ir.Docs) string {
				if len(docs.ExternalDocs) != 1 {
					return ""
				}
				return docs.ExternalDocs[0].Description
			}},
	}
}

// carrierDocKeyword is one of the three documentation keywords a $ref position
// merges onto its carrier: how to write it with a given value, and which
// ir.Docs field reading it back means the merge kept it.
type carrierDocKeyword struct {
	name  string
	write func(value string) string
	read  func(ir.Docs) string
}

// TestFillPropertyAnnotations_RefSiblingExampleBindsTheSite locks in the
// $ref-sibling-example behaviour at a property position: an example written
// beside a $ref binds the property, not the referent, because a $ref position
// hoists no node, so fillPropertyAnnotations records it on the property.
// Property property's $ref targets a named component (Target), so
// componentlookup.Scope.ComponentRef resolves it directly without ever calling
// hoistSubSchema. TestSchemaSiblings_RefdSubSchemaKeepsThem covers the
// analogous hoistSubSchema path, where the $ref target is an internal
// sub-schema pointer rather than a named component.
func TestFillPropertyAnnotations_RefSiblingExampleBindsTheSite(t *testing.T) {
	t.Parallel()
	lowerer, _ := schema.LoweredFor(t, `openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Target: {type: string}
    Holder:
      type: object
      properties:
        f:
          $ref: '#/components/schemas/Target'
          example: at-reference
`)
	lowerer.Diags.AppendAll(schema.LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas()))

	target := typeByName(lowerer.Document(t), "Target")
	require.NotNil(t, target)
	assert.Empty(t, target.Common().Examples,
		"an example beside a $ref must not attach to the referent")

	holder, ok := typeByName(lowerer.Document(t), "Holder").(*ir.Model)
	require.True(t, ok, "Holder must own a Model node")
	property, ok := openapitest.PropertiesByWire(holder.Properties)["f"]
	require.True(t, ok, "property f must be present")
	require.Len(t, property.Examples, 1, "the example beside the $ref must bind the property")
	require.NotNil(t, property.Examples[0].Value)
	assert.Equal(t, ir.Value{Kind: ir.ValueString, String: "at-reference"}, *property.Examples[0].Value)
}

// TestLoweredToOwnNode_ReadsWhatThePositionLoweredTo holds the reading to what a
// position lowered to, decided before anything is built: a reference naming the
// ID the position's pointer names is its own node whether or not that node is
// interned yet, and one naming any other ID is not, whatever the registry holds
// at the pointer (GitHub #1991).
func TestLoweredToOwnNode_ReadsWhatThePositionLoweredTo(t *testing.T) {
	t.Parallel()
	const src = "    A:\n      type: object\n      properties:\n        p: {type: string, format: byte}\n"
	const at = jsontext.Pointer("/components/schemas/A/properties/p")
	own := ir.TypeID("type/anonymous/components/schemas/A/properties/p")
	tests := []struct {
		name   string
		built  bool
		target ir.TypeID
		want   bool
	}{
		{"its own node, nothing built yet", false, own, true},
		{"its own node, built", true, own, true},
		{"a shared primitive, nothing built", false, "type/primitive/string", false},
		{"a shared primitive, its node built there", true, "type/primitive/string", false},
		{"another position's node", true, componentID("A"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			lowerer, _ := schema.LoweredFor(t, openapitest.ComponentSpec(src))
			if tt.built {
				lowerer.Diags.AppendAll(schema.LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas()))
				_, interned := lowerer.Types.Lookup(lowerer.Ctx.IDs().Coordinate(at))
				require.True(t, interned, "the format hoists a Scalar at the property")
			}
			assert.Equal(t, tt.want, schema.LoweredToOwnNode(lowerer.Ctx, at, ir.TypeRef{Target: tt.target}))
		})
	}
}
