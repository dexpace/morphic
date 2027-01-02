// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/load"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/engine/docloader"
	"github.com/dexpace/morphic/ir"
)

// TestRef_InAnotherDocumentsContentIsReadInThatDocument pins how a schema $ref
// in content another document holds is read: in that document, which declares
// nothing at the pointer it spells although the source does (GitHub #762). It
// is reported once, unresolved, at the $ref where that document writes it, and
// lowers as any, naming nothing of the source's.
func TestRef_InAnotherDocumentsContentIsReadInThatDocument(t *testing.T) {
	t.Parallel()
	doc, diags, dir := compileBeside(t, map[string]string{"ext.yaml": `paths:
  /x:
    get:
      responses:
        "200":
          description: ok
          content: {application/json: {schema: {$ref: '#/components/schemas/Thing'}}}
`}, `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /p: {$ref: './ext.yaml#/paths/~1x'}
components:
  schemas:
    Thing: {type: object}
`)

	want := []ir.Diagnostic{{Severity: ir.SeverityError, Code: "openapi/unresolved-ref",
		Message:    `unresolved $ref "#/components/schemas/Thing": it names nothing in the document it points into`,
		Provenance: ir.Provenance{Source: 1, Pointer: "/paths/~1x/get/responses/200/content/application~1json/schema"}}}
	assert.Empty(t, cmp.Diff(want, diags))
	assert.Equal(t, filepath.Join(dir, "ext.yaml"), doc.Sources[1].Path)
	assert.Equal(t, ir.TypeID("type/primitive/any"), onlyBodyTarget(t, doc))
}

// TestUnresolvedRef_InAnotherDocumentsContentIsReportedOnceWhereItIsWritten
// pins the report of a $ref in content another document holds, at an allOf
// branch and at a union branch beside structural keywords. One that document
// does not resolve, because it declares nothing there or the $ref names a
// third document that cannot be read, draws one report, at the $ref in that
// document, in the same words at either position. One it resolves draws none
// and names what that document declares.
func TestUnresolvedRef_InAnotherDocumentsContentIsReportedOnceWhereItIsWritten(t *testing.T) {
	t.Parallel()
	const (
		allOf = "/paths/~1x/get/responses/200/content/application~1json/schema/allOf/0"
		oneOf = "/paths/~1x/get/responses/200/content/application~1json/schema/oneOf/0"
		gone  = "it names nothing in the document it points into"
	)
	// unread is why a $ref in dir's ext.yaml naming its third.yaml is unresolved.
	unread := func(dir string) string {
		return "the document it names could not be read: open " + filepath.Join(dir, "third.yaml") +
			": no such file or directory"
	}
	allOfOf := func(ref string) string { return "{allOf: [{$ref: '" + ref + "'}, {type: object}]}" }
	oneOfOf := func(ref string) string {
		return "{type: object, properties: {x: {type: string}}, oneOf: [{$ref: '" + ref + "'}]}"
	}
	for _, testCase := range []struct {
		name, schema, at, ref string
		why                   func(dir string) string // nil when the $ref resolves
	}{
		{"an allOf entry it declares", allOfOf("#/components/schemas/Thing"), allOf, "", nil},
		{"a union branch it declares", oneOfOf("#/components/schemas/Thing"), oneOf, "", nil},
		{"an allOf entry it lacks", allOfOf("#/components/schemas/Gone"), allOf, "#/components/schemas/Gone",
			func(string) string { return gone }},
		{"a union branch it lacks", oneOfOf("#/components/schemas/Gone"), oneOf, "#/components/schemas/Gone",
			func(string) string { return gone }},
		{"an allOf entry naming a third document", allOfOf("./third.yaml#/Thing"), allOf, "./third.yaml#/Thing", unread},
		{"a union branch naming a third document", oneOfOf("./third.yaml#/Thing"), oneOf, "./third.yaml#/Thing", unread},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags, dir := compileBeside(t, map[string]string{"ext.yaml": `paths:
  /x:
    get:
      responses:
        "200":
          description: ok
          content: {application/json: {schema: ` + testCase.schema + `}}
components:
  schemas:
    Thing: {type: object}
`}, `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /p: {$ref: './ext.yaml#/paths/~1x'}
components:
  schemas:
    Thing: {type: object}
`)

			var want []ir.Diagnostic
			if testCase.why != nil {
				want = []ir.Diagnostic{{Severity: ir.SeverityError, Code: "openapi/unresolved-ref",
					Message:    `unresolved $ref "` + testCase.ref + `": ` + testCase.why(dir),
					Provenance: ir.Provenance{Source: 1, Pointer: jsontext.Pointer(testCase.at)}}}
			}
			assert.Empty(t, cmp.Diff(want, withCode(diags, "openapi/unresolved-ref")), "(-want +got)")
			if testCase.why == nil {
				thing, ok := doc.Types[ids.ForDocument("ext.yaml").NamedType("/components/schemas/Thing")]
				require.True(t, ok, "ext.yaml's Thing is lowered")
				assert.Equal(t, ir.Provenance{Source: 1, Pointer: "/components/schemas/Thing"},
					thing.Common().Provenance)
			}
		})
	}
}

// TestRef_IntoAnotherDocumentNamesTheTypeLoweredThere pins what a schema $ref
// that lands in another document draws: it resolves, so nothing is reported,
// and the schema it lands on is lowered where that document declares it, under
// the label that document is read by, which is the type the $ref names.
func TestRef_IntoAnotherDocumentNamesTheTypeLoweredThere(t *testing.T) {
	t.Parallel()
	doc, diags, dir := compileBeside(t, map[string]string{"other.yaml": "X: {type: string}\n"},
		`openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
components:
  schemas:
    A: {$ref: './other.yaml#/X'}
`)

	assert.Empty(t, diags)
	assert.Equal(t, filepath.Join(dir, "other.yaml"), doc.Sources[1].Path)
	scalar, ok := doc.Types[ids.ForDocument("other.yaml").AnonymousType("/X")].(*ir.Scalar)
	require.True(t, ok, "other.yaml's X is lowered")
	assert.Equal(t, ir.Provenance{Source: 1, Pointer: "/X"}, scalar.Provenance)
	require.NotNil(t, scalar.Base)
	assert.Equal(t, ir.TypeID("type/primitive/string"), scalar.Base.Target)
	a, ok := doc.Types[ids.DocNamespace{}.NamedType("/components/schemas/A")].(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, a.Base)
	assert.Equal(t, scalar.ID, a.Base.Target, "A names the schema other.yaml declares")
}

// TestRef_IntoADocumentTheCompileDoesNotListIsUnresolved pins what a lowering
// does with a $ref the bindings land in a document its load lists no
// Document.Sources entry for: it lowers nothing at that document's
// coordinates, and reports each such $ref, and a discriminator mapping naming
// the same target, unresolved where the source writes it, though the pointer
// it spells is a source component's. Such a mapping tags no subtype, which
// takes its own name, and a union beside a body is not distributed over such
// a branch, which the bindings land but the lowering does not resolve.
func TestRef_IntoADocumentTheCompileDoesNotListIsUnresolved(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "ext.yaml"),
		[]byte("components:\n  schemas:\n    Sub: {type: object, properties: {kind: {type: string}}}\n"), 0o600))
	loaded, diags, err := load.Load(t.Context(), 0, compilers.Source{Path: filepath.Join(dir, "root.yaml"), Data: []byte(`openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
components:
  schemas:
    A: {$ref: './ext.yaml#/components/schemas/Sub'}
    Pet:
      oneOf: [{$ref: './ext.yaml#/components/schemas/Sub'}]
      discriminator: {propertyName: kind, mapping: {x: './ext.yaml#/components/schemas/Sub'}}
    Base:
      type: object
      properties: {kind: {type: string}}
      discriminator: {propertyName: kind, mapping: {x: './ext.yaml#/components/schemas/Sub'}}
    Sub: {allOf: [{$ref: '#/components/schemas/Base'}]}
    Mixed:
      type: object
      properties: {kind: {type: string}}
      oneOf: [{$ref: './ext.yaml#/components/schemas/Sub'}, {type: object}]
`)}, load.Options{Reader: docloader.Default{}})
	require.NoError(t, err)
	require.Empty(t, diags)
	require.Len(t, loaded.ExternalDocuments.List(), 1, "sanity: the load reads ext.yaml")
	unlisted := *loaded
	unlisted.ExternalDocuments = load.ExternalDocuments{}

	lowerer := schema.LowererOver(servicectx.New(0, &unlisted, servicectx.Policy{Grouping: servicectx.GroupByTags}))
	lowerer.Diags.AppendAll(schema.LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas()))
	doc := lowerer.Document(t)

	unresolved := func(pointer jsontext.Pointer, message string) ir.Diagnostic {
		return ir.Diagnostic{Severity: ir.SeverityError, Code: "openapi/unresolved-ref", Message: message,
			Provenance: ir.Provenance{Pointer: pointer}}
	}
	assert.Empty(t, cmp.Diff([]ir.Diagnostic{
		unresolved("/components/schemas/A", `unresolved $ref "./ext.yaml#/components/schemas/Sub"`),
		unresolved("/components/schemas/Pet/oneOf/0", `unresolved $ref "./ext.yaml#/components/schemas/Sub"`),
		unresolved("/components/schemas/Pet/discriminator/mapping/x",
			`discriminator mapping "x" references unresolved schema "./ext.yaml#/components/schemas/Sub"`),
		unresolved("/components/schemas/Base/discriminator/mapping/x",
			`discriminator mapping "x" references unresolved schema "./ext.yaml#/components/schemas/Sub"`),
		unresolved("/components/schemas/Mixed/oneOf/0",
			`union branch $ref "./ext.yaml#/components/schemas/Sub" is unresolved; the branch is kept verbatim`),
	}, withCode(lowerer.Diags.List(), "openapi/unresolved-ref")))
	sub, ok := doc.Types[ids.DocNamespace{}.NamedType("/components/schemas/Sub")].(*ir.Model)
	require.True(t, ok)
	assert.Equal(t, "Sub", sub.DiscriminatorValue, "the mapping tags no subtype, which takes its own name")
	for id := range doc.Types {
		space, _ := ir.IDSpace(ir.IDKindType, string(id))
		assert.NotContains(t, space, "@", "%s is lowered in a document the compile does not list", id)
	}
}

func TestLower_UnresolvedRefDiagnostics(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Owner:
      type: object
      properties:
        ghost: {$ref: '#/components/schemas/Ghost'}
`)
	doc, diags := schema.LowerSpec(t, spec)
	require.NotNil(t, doc)
	assert.True(t, openapitest.HasDiag(diags, diag.UnresolvedRef), "unresolved ref diagnostic emitted")
}

// TestSchemaExamples_RefdSubSchemaKeepsThem pins the examples of a $ref'd
// internal sub-schema whose body reduces to a shared primitive: the alias
// hoisted for the reference is the first node its pointer owns, and the
// examples belong there rather than on the shared primitive every other string
// in the document also uses.
func TestSchemaExamples_RefdSubSchemaKeepsThem(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, `
openapi: 3.1.0
info: {title: t, version: '1'}
paths:
  /x:
    get:
      operationId: x
      parameters:
        - {name: q, in: query, schema: {$ref: '#/components/parameters/P/schema'}}
      responses: {'200': {description: ok}}
components:
  parameters:
    P:
      name: p
      in: query
      schema: {type: string, example: sub-example}
`)
	openapitest.RequireNoErrorDiags(t, diags)
	typeDef, ok := doc.Types["type/anonymous/components/parameters/P/schema"]
	require.True(t, ok, "the referenced sub-schema is hoisted at its own pointer")
	require.Len(t, typeDef.Common().Examples, 1)
	require.NotNil(t, typeDef.Common().Examples[0].Value)
	assert.Equal(t, "sub-example", typeDef.Common().Examples[0].Value.String)
	assert.Empty(t, doc.Types["type/primitive/string"].Common().Examples,
		"the shared primitive carries no per-declaration annotation")
}

// TestSchemaExamples_ComponentRefSiblingKeepsThem pins the examples a component
// writes beside a $ref. They annotate the position they are written at, not the
// referent, so they belong on the alias this component interns — the rule a
// property ($ref plus a sibling example) and a hoisted sub-schema already
// follow. Reading them off the target instead would attribute one component's
// example to every other reference to the same schema.
func TestSchemaExamples_ComponentRefSiblingKeepsThem(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, `
openapi: 3.1.0
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    Base: {type: string}
    Alias:
      $ref: '#/components/schemas/Base'
      example: alias-level
`)
	openapitest.RequireNoErrorDiags(t, diags)
	alias, ok := doc.Types["type/openapi/components/schemas/Alias"]
	require.True(t, ok)
	require.Len(t, alias.Common().Examples, 1)
	require.NotNil(t, alias.Common().Examples[0].Value)
	assert.Equal(t, "alias-level", alias.Common().Examples[0].Value.String)

	base, ok := doc.Types["type/openapi/components/schemas/Base"]
	require.True(t, ok)
	assert.Empty(t, base.Common().Examples,
		"the referent carries no example the alias wrote beside its own $ref")
}

func TestSchema_EmptyFragmentRef(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    Owner:
      type: object
      properties:
        p: {$ref: '#'}
`)
	doc, diags := schema.LowerSpec(t, spec)
	require.NotNil(t, doc)
	assert.True(t, openapitest.HasDiag(diags, diag.UnresolvedRef), "the '#' ref form is unresolved")
}

func TestSchema_EmptyStringRefMirrorBranches(t *testing.T) {
	t.Parallel()
	// An empty-string $ref has IsReference()==false (the ref value is "") yet a
	// non-nil oas3 Ref pointer, exercising that mirror path in schema.LowerTypeRef and a
	// branch named by its position, since a $ref that suggests no name leaves it
	// its own.
	spec := openapitest.ComponentSpec(`    Owner:
      type: object
      properties:
        p: {$ref: ''}
    U:
      oneOf:
        - {$ref: ''}
        - {type: string}
`)
	doc, diags := schema.LowerSpec(t, spec)
	require.NotNil(t, doc)
	assert.GreaterOrEqual(t, openapitest.CountDiagsAt(diags, diag.UnresolvedRef, ir.SeverityError), 2, "both empty refs are unresolved")
	union, ok := typeByName(doc, "U").(*ir.Union)
	require.True(t, ok)
	assert.Contains(t, []string{union.Variants[0].Name.Hint, union.Variants[1].Name.Hint}, "variant_0")
}

// TestSchema_AnEmptyRefBesideKeywordsIsAConjunctAsInAnAllOf pins a schema
// writing an empty $ref beside its keywords, which names the document's root
// and so no schema: the $ref is one conjunct and the keywords another, as in
// the allOf spelling of the same schema, so a use of it, and a composition
// naming it, read what its keywords say alike in both spellings.
func TestSchema_AnEmptyRefBesideKeywordsIsAConjunctAsInAnAllOf(t *testing.T) {
	t.Parallel()
	read := func(empty, base string) (*ir.Property, *ir.Model) {
		doc, _ := schema.LowerSpec(t, openapitest.ComponentSpec(`    Empty: `+empty+`
    Base: `+base+`
    Sub:
      type: object
      allOf: [{$ref: '#/components/schemas/Base'}]
    Owner:
      type: object
      properties:
        p: {$ref: '#/components/schemas/Empty'}
`))
		require.NotNil(t, doc)
		owner, ok := typeByName(doc, "Owner").(*ir.Model)
		require.True(t, ok)
		require.Len(t, owner.Properties, 1)
		sub, ok := typeByName(doc, "Sub").(*ir.Model)
		require.True(t, ok)
		return &owner.Properties[0], sub
	}
	const base = "type: object, properties: {kind: {type: string}}, discriminator: {propertyName: kind}"
	property, sub := read("{$ref: '', description: from-empty, default: e}", "{$ref: '', "+base+"}")
	wp, wsub := read("{allOf: [{$ref: ''}], description: from-empty, default: e}", "{allOf: [{$ref: ''}], "+base+"}")
	assert.Equal(t, "from-empty", property.Docs.Description, "the keywords beside the $ref say what the schema is")
	assert.Equal(t, wp.Docs, property.Docs)
	assert.Equal(t, wp.Default, property.Default)
	assert.Equal(t, wsub.DiscriminatorValue, sub.DiscriminatorValue)
}

// TestComponentConstraints_RefSiblingKeepsThem pins the constraint counterpart
// of TestSchemaExamples_ComponentRefSiblingKeepsThem. A bound written beside a
// $ref constrains the position it is written at, so it belongs on the alias the
// component interns — as a property in the same shape already keeps one. The
// referent must not gain it: every other reference to that schema is unbounded.
func TestComponentConstraints_RefSiblingKeepsThem(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, `
openapi: 3.1.0
info: {title: t, version: '1'}
paths: {}
components:
  schemas:
    Base: {type: integer}
    Bounded:
      $ref: '#/components/schemas/Base'
      minimum: 5
`)
	openapitest.RequireNoErrorDiags(t, diags)
	bounded, ok := doc.Types["type/openapi/components/schemas/Bounded"].(*ir.Scalar)
	require.True(t, ok, "a component aliasing another schema interns as a Scalar")
	require.NotNil(t, bounded.Constraints)
	require.NotNil(t, bounded.Constraints.Min)
	assert.Equal(t, ir.DecimalLiteral("5"), *bounded.Constraints.Min)

	base, ok := doc.Types["type/openapi/components/schemas/Base"]
	require.True(t, ok)
	if scalar, isScalar := base.(*ir.Scalar); isScalar {
		assert.Nil(t, scalar.Constraints, "the referent stays unbounded")
	}
}

// TestSchemaSiblings_RefdSubSchemaKeepsThem is the sub-schema arm of the rule
// TestSchemaExamples_ComponentRefSiblingKeepsThem pins for components: a $ref'd
// internal sub-schema that is itself a $ref carrying siblings keeps them on the
// alias hoisted at its own pointer. Resolving the chain to its end before
// hoisting would read the sub-schema as its target and lose both annotations
// before anything could record them — and would attribute nothing to the
// referent, which every other reference to it shares.
func TestSchemaSiblings_RefdSubSchemaKeepsThem(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, `
openapi: 3.1.0
info: {title: t, version: '1'}
paths:
  /x:
    get:
      operationId: x
      parameters:
        - {name: q, in: query, schema: {$ref: '#/components/schemas/Holder/properties/inner'}}
      responses: {'200': {description: ok}}
components:
  schemas:
    Base: {type: integer}
    Holder:
      type: object
      properties:
        inner:
          $ref: '#/components/schemas/Base'
          minimum: 7
          example: 9
`)
	openapitest.RequireNoErrorDiags(t, diags)
	inner, ok := doc.Types["type/anonymous/components/schemas/Holder/properties/inner"].(*ir.Scalar)
	require.True(t, ok, "the referenced sub-schema hoists an alias at its own pointer")

	require.NotNil(t, inner.Base)
	assert.Equal(t, ir.TypeID("type/openapi/components/schemas/Base"), inner.Base.Target, "the alias points at what it referenced")
	require.NotNil(t, inner.Constraints)
	require.NotNil(t, inner.Constraints.Min)
	assert.Equal(t, ir.DecimalLiteral("7"), *inner.Constraints.Min)
	require.Len(t, inner.Examples, 1)
	require.NotNil(t, inner.Examples[0].Value)
	assert.Equal(t, ir.DecimalLiteral("9"), inner.Examples[0].Value.Number)

	base, ok := doc.Types[ir.TypeID("type/openapi/components/schemas/Base")].(*ir.Scalar)
	require.True(t, ok)
	assert.Nil(t, base.Constraints, "the referent stays unbounded")
	assert.Empty(t, base.Common().Examples, "and unannotated")
}

// TestSchemaSiblings_RefdSubSchemaBareRefAliases is the no-siblings control: a
// sub-schema that is a bare $ref still interns as an alias to its target rather
// than as a second structural copy of it under the sub-schema's own ID.
func TestSchemaSiblings_RefdSubSchemaBareRefAliases(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, `
openapi: 3.1.0
info: {title: t, version: '1'}
paths:
  /x:
    get:
      operationId: x
      parameters:
        - {name: q, in: query, schema: {$ref: '#/components/schemas/Holder/properties/inner'}}
      responses: {'200': {description: ok}}
components:
  schemas:
    Base: {type: object, properties: {n: {type: string}}}
    Holder:
      type: object
      properties:
        inner: {$ref: '#/components/schemas/Base'}
`)
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Equal(t, ir.TypeID("type/openapi/components/schemas/Base"),
		useTargetOf(t, doc.Types["type/anonymous/components/schemas/Holder/properties/inner"]),
		"a bare $ref sub-schema is a use of its target rather than a copy of it")

	_, isModel := doc.Types[ir.TypeID("type/openapi/components/schemas/Base")].(*ir.Model)
	assert.True(t, isModel, "the structure lives at the component it was declared at")
}

// TestCrossPathReference_SubtreeIsNamedByItsDeclaration is the #529
// reproduction. A $ref from one path's schema into another path's body once
// interned the subtree beneath its target when the referencing path lowered
// first, under names composed from the reference's own guess.
//
// For each root the owner can declare its schema at, three documents are
// compiled: the owner alone, the owner with /a's reference declared first, and
// the owner declared first. The registry at the owner's schema pointer must
// come out identical in all three.
func TestCrossPathReference_SubtreeIsNamedByItsDeclaration(t *testing.T) {
	t.Parallel()
	const preamble = "openapi: 3.1.0\ninfo: {title: O, version: \"1.0.0\"}\n"
	const ownerSchema = "{type: array, items: {type: array, items: {type: object, properties: {v: {type: string}}}}}"

	for _, root := range crossPathSchemaRoots() {
		t.Run(root.name, func(t *testing.T) {
			t.Parallel()
			aBlock := "  /a:\n    get:\n      operationId: getA\n      responses:\n" +
				"        \"200\":\n          description: ok\n          content:\n" +
				"            application/json: {schema: {$ref: '#" + root.fragment() + "/items', description: x}}\n"

			pathsAlone := "paths:\n" + root.block(ownerSchema)
			pathsRefFirst := "paths:\n" + aBlock + root.block(ownerSchema)
			pathsOwnerFirst := "paths:\n" + root.block(ownerSchema) + aBlock
			webhooksBlock := ""
			if root.webhook {
				pathsAlone = "paths: {}\n"
				pathsRefFirst = "paths:\n" + aBlock
				pathsOwnerFirst = "paths:\n" + aBlock
				webhooksBlock = "webhooks:\n" + root.block(ownerSchema)
			}

			alone, diags := parseFull(t, preamble+pathsAlone+webhooksBlock)
			openapitest.RequireNoErrorDiags(t, diags)
			refFirst, diags := parseFull(t, preamble+pathsRefFirst+webhooksBlock)
			openapitest.RequireNoErrorDiags(t, diags)
			ownerFirst, diags := parseFull(t, preamble+pathsOwnerFirst+webhooksBlock)
			openapitest.RequireNoErrorDiags(t, diags)

			aloneSub := subtreeAt(alone, root.pointer)
			require.NotEmpty(t, aloneSub, "the owner's own declaration hoists a subtree")
			assert.Empty(t, cmp.Diff(aloneSub, subtreeAt(refFirst, root.pointer)),
				"the reference declared first must not change the owner's own subtree")
			assert.Empty(t, cmp.Diff(aloneSub, subtreeAt(ownerFirst, root.pointer)),
				"nor must declaring the owner first")
		})
	}
}

// TestUndeclaredRegion_TwoReferencesAgreeInBothOrders is #529's second gap: a
// position no declaration lowers, such as one beneath not, if, a $defs entry or
// a dependentSchemas entry (the others kept verbatim in Unmodeled,
// docs/ir/boundaries.md#validation-only-constructs, and a $defs entry nowhere,
// docs/compilers/openapi.md#vocabulary-coverage), is reached only by
// references. Two references into one such region, one aimed at the outer
// position and one beneath it, name the inner position alike in either order,
// because its name is a function of its coordinate (schemactx.NameAt).
func TestUndeclaredRegion_TwoReferencesAgreeInBothOrders(t *testing.T) {
	t.Parallel()
	const preamble = "openapi: 3.1.0\ninfo: {title: O, version: \"1.0.0\"}\npaths:\n"
	const innerSchema = "{type: array, items: {type: array, items: {type: object, properties: {v: {type: string}}}}}"

	for _, testCase := range []struct {
		name string
		wrap func(inner string) string
		// suffix is the RFC 6901 pointer from the schema root to the outer,
		// undeclared position wrap creates.
		suffix string
	}{
		{"not", func(inner string) string { return "{type: object, not: " + inner + "}" }, "not"},
		{"if", func(inner string) string { return "{type: object, if: " + inner + "}" }, "if"},
		{"a $defs entry", func(inner string) string {
			return "{type: object, $defs: {D: " + inner + "}}"
		}, "$defs/D"},
		{"a dependentSchemas entry", func(inner string) string {
			return "{type: object, dependentSchemas: {k: " + inner + "}}"
		}, "dependentSchemas/k"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			bBlock := "  /b:\n    get:\n      operationId: getB\n      responses:\n" +
				"        \"200\":\n          description: ok\n          content:\n" +
				"            application/json: {schema: " + testCase.wrap(innerSchema) + "}\n"
			outer := "/paths/~1b/get/responses/200/content/application~1json/schema/" + testCase.suffix

			aBlock := "  /a:\n    get:\n      operationId: getA\n      responses:\n" +
				"        \"200\":\n          description: ok\n          content:\n" +
				"            application/json: {schema: {$ref: '#" + outer + "/items'}}\n"
			cBlock := "  /c:\n    get:\n      operationId: getC\n      responses:\n" +
				"        \"200\":\n          description: ok\n          content:\n" +
				"            application/json: {schema: {$ref: '#" + outer + "'}}\n"

			// /a's reference is aimed one level beneath /c's — declared first,
			// this is the order that once named it wrong.
			innerFirst, diags := parseFull(t, preamble+bBlock+aBlock+cBlock)
			openapitest.RequireNoErrorDiags(t, diags)
			outerFirst, diags := parseFull(t, preamble+bBlock+cBlock+aBlock)
			openapitest.RequireNoErrorDiags(t, diags)

			assert.NotEmpty(t, innerFirst.Types, "the region is reachable at all")
			assert.Empty(t, cmp.Diff(innerFirst.Types, outerFirst.Types),
				"the undeclared region is named the same whichever reference reaches it first")
		})
	}
}

// TestCrossPathReference_ComposedMultipartKeepsItsEncodingKeys pins that a
// multipart body naming another operation's composed body keys its parts by
// the properties that body's model holds, in either declaration order.
//
// /b's multipart body composes Base through allOf, so the property "file" that
// /a's encoding key names lives on Base. The key is found by flattening the
// composition (partMembers), which needs /b's node, and /a's reference leaves
// building it to /b, so the keys are settled once every node exists (partKeys);
// read earlier, the key would find no property to name.
func TestCrossPathReference_ComposedMultipartKeepsItsEncodingKeys(t *testing.T) {
	t.Parallel()
	const preamble = "openapi: 3.1.0\ninfo: {title: t, version: \"1\"}\npaths:\n"
	const aBlock = `  /a:
    post:
      operationId: postA
      requestBody:
        content:
          multipart/form-data:
            schema:
              $ref: '#/paths/~1b/post/requestBody/content/multipart~1form-data/schema'
            encoding:
              file: {contentType: application/octet-stream}
      responses:
        "204": {description: ok}
`
	const bBlock = `  /b:
    post:
      operationId: postB
      requestBody:
        content:
          multipart/form-data:
            schema:
              allOf:
                - $ref: '#/components/schemas/Base'
              type: object
              properties:
                meta: {type: string}
      responses:
        "204": {description: ok}
`
	const components = "components:\n  schemas:\n    Base:\n      type: object\n      properties:\n" +
		"        file: {type: string, format: binary}\n"

	for _, testCase := range []struct{ name, spec string }{
		{"reference declared first", preamble + aBlock + bBlock + components},
		{"owner declared first", preamble + bBlock + aBlock + components},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, testCase.spec)
			openapitest.RequireNoErrorDiags(t, diags)

			base, ok := typeByName(doc, "Base").(*ir.Model)
			require.True(t, ok, "Base lowers to a model")
			baseFile, ok := openapitest.PropertiesByWire(base.Properties)["file"]
			require.True(t, ok, "Base declares file")

			postA := openapitest.FindOperation(t, doc, "postA")
			require.NotNil(t, postA.Request)
			require.Len(t, postA.Request.Contents, 1)
			enc := postA.Request.Contents[0].Encoding
			require.Len(t, enc, 2, "file's entry, and meta's default content type")
			file, ok := enc[baseFile.ID]
			require.True(t, ok, "the encoding key names the property Base itself declares, not a pointer under /a")
			assert.Equal(t, []string{"application/octet-stream"}, file.ContentTypes)
		})
	}
}

// TestCrossPathReference_ADiagnosticIsReportedOnce pins that a $ref naming a
// position under another operation, declared before it, adds no diagnostic to
// what the position reports lowered alone: the reference leaves lowering it to
// its declaration, so it is lowered, and reports, once. The fixture
// co-declares oneOf and anyOf at the referenced position, which reports a
// message naming only those keywords (keepUnusedCombinatorReports).
func TestCrossPathReference_ADiagnosticIsReportedOnce(t *testing.T) {
	t.Parallel()
	const preamble = "openapi: 3.1.0\ninfo: {title: O, version: \"1.0.0\"}\npaths:\n"
	const ownerSchema = "{type: object, oneOf: [{type: object, properties: {x: {type: string}}}], " +
		"anyOf: [{type: object, properties: {y: {type: string}}}]}"
	const bBlock = "  /b:\n    get:\n      operationId: getB\n      responses:\n" +
		"        \"200\":\n          description: ok\n          content:\n" +
		"            application/json: {schema: " + ownerSchema + "}\n"
	const aBlock = "  /a:\n    get:\n      operationId: getA\n      responses:\n" +
		"        \"200\":\n          description: ok\n          content:\n" +
		"            application/json: {schema: {$ref: " +
		"'#/paths/~1b/get/responses/200/content/application~1json/schema', description: x}}\n"

	_, aloneDiags := parseFull(t, preamble+bBlock)
	openapitest.RequireNoErrorDiags(t, aloneDiags)
	require.NotEmpty(t, aloneDiags, "the fixture is chosen to emit a diagnostic when lowered once")

	_, refFirstDiags := parseFull(t, preamble+aBlock+bBlock)
	openapitest.RequireNoErrorDiags(t, refFirstDiags)

	assert.Equal(t, sortedDiagStrings(aloneDiags), sortedDiagStrings(refFirstDiags),
		"the reference adds no copy of a diagnostic the declaration reports")
}

// TestComponentBody_SubtreeIsNamedByItsDeclaration is #529 for a schema inside
// a component response, parameter, request body or header. Components lower
// before operations, so a schema's $ref into the body always reaches it first;
// it builds nothing, and the component, used from /u, names the subtree
// (GitHub #747).
//
// Each row compiles the owner alone and with a $ref from components/schemas to
// its items, the components declared in both orders. The registry at the
// owner's schema pointer must come out identical.
func TestComponentBody_SubtreeIsNamedByItsDeclaration(t *testing.T) {
	t.Parallel()
	const preamble = "openapi: 3.1.0\ninfo: {title: O, version: \"1.0.0\"}\n"
	const ownerSchema = "{type: array, items: {type: array, items: {type: object, properties: {v: {type: string}}}}}"
	for _, testCase := range []struct{ name, pointer, paths, owner string }{
		{"response", "/components/responses/R/content/application~1json/schema",
			"paths:\n  /u:\n    get:\n      operationId: useR\n      responses:\n        \"200\": {$ref: '#/components/responses/R'}\n",
			"  responses:\n    R: {description: ok, content: {application/json: {schema: " + ownerSchema + "}}}\n"},
		{"parameter", "/components/parameters/P/schema",
			"paths:\n  /u:\n    get:\n      operationId: useP\n      parameters: [{$ref: '#/components/parameters/P'}]\n      responses: {\"204\": {description: ok}}\n",
			"  parameters:\n    P: {name: q, in: query, schema: " + ownerSchema + "}\n"},
		{"request body", "/components/requestBodies/B/content/application~1json/schema",
			"paths:\n  /u:\n    post:\n      operationId: useB\n      requestBody: {$ref: '#/components/requestBodies/B'}\n" +
				"      responses: {\"204\": {description: ok}}\n",
			"  requestBodies:\n    B: {content: {application/json: {schema: " + ownerSchema + "}}}\n"},
		{"header", "/components/headers/H/schema",
			"paths:\n  /u:\n    get:\n      operationId: useH\n      responses:\n        \"200\":\n" +
				"          description: ok\n          headers: {X-H: {$ref: '#/components/headers/H'}}\n",
			"  headers:\n    H: {schema: " + ownerSchema + "}\n"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			refs := "  schemas:\n    Out: {$ref: '#" + testCase.pointer + "/items'}\n"
			alone, diags := parseFull(t, preamble+testCase.paths+"components:\n"+testCase.owner)
			openapitest.RequireNoErrorDiags(t, diags)
			aloneSub := subtreeAt(alone, testCase.pointer)
			require.NotEmpty(t, aloneSub, "the owner's declaration hoists a subtree")

			for _, order := range []struct{ name, comps string }{
				{"owner declared first", testCase.owner + refs},
				{"reference declared first", refs + testCase.owner},
			} {
				doc, diags := parseFull(t, preamble+testCase.paths+"components:\n"+order.comps)
				openapitest.RequireNoErrorDiags(t, diags)
				assert.Empty(t, cmp.Diff(aloneSub, subtreeAt(doc, testCase.pointer)), "%s (-want +got)", order.name)
			}
		})
	}
}

// TestRefSiteKeywords_SiblingsWithATypedHomeAreUntouched is the control the
// keeping of unread keywords has to leave alone. A bound and a description
// written at the identical position always did reach a field — the alias's
// Constraints and the property's own — so neither may acquire an Unmodeled
// entry or a diagnostic now.
func TestRefSiteKeywords_SiblingsWithATypedHomeAreUntouched(t *testing.T) {
	t.Parallel()
	site := "{$ref: '#/components/schemas/BaseStr', minLength: 3, description: kept}"
	doc, diags := schema.LowerSpec(t, unreadKeywordSpec(
		"    Alias: "+site+"\n"+
			"    Holder: {type: object, properties: {p: "+site+"}}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	assert.Zero(t, openapitest.CountDiagsAt(diags, diag.DegradedConstruct, ir.SeverityInfo),
		"nothing was degraded: %+v", diags)

	alias, ok := typeByName(doc, "Alias").(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, alias.Constraints)
	assert.Equal(t, int64(3), *alias.Constraints.MinLength)
	assert.Equal(t, "kept", alias.Docs.Description)
	assert.Empty(t, unmodeledKeys(alias.Unmodeled))

	holder, ok := typeByName(doc, "Holder").(*ir.Model)
	require.True(t, ok)
	property, ok := openapitest.PropertiesByWire(holder.Properties)["p"]
	require.True(t, ok)
	require.NotNil(t, property.Constraints)
	assert.Equal(t, int64(3), *property.Constraints.MinLength)
	assert.Equal(t, "kept", property.Docs.Description)
	assert.Empty(t, unmodeledKeys(property.Unmodeled))
}

// TestRefSiteKeywords_AnEntrysKeywordsBesideItsRefAreConjuncts pins what an
// allOf entry writes beside its $ref: a conjunct of the position, as the same
// keywords on an entry of their own are, never an alias's at the entry. The
// $ref is the Base itself; `required` is read by the composition, a format no
// model holds keeps the entry, and a union no object satisfies draws the
// warning that the conjuncts share no value. An allOf of a string beside the
// object shares no kind with it: the position is the closed bottom, keeping
// the entry whole, $ref inside, under its entry key.
func TestRefSiteKeywords_AnEntrysKeywordsBesideItsRefAreConjuncts(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, sibling, kept, at string
		requires                []string
		disjoint                bool
	}{
		{"format and required", "format: email, required: [a]", "openapi:format", "allOf/0/format", []string{"a"}, false},
		{"oneOf", "oneOf: [{type: string}, {type: integer}]", "openapi:oneOf", "allOf/0/oneOf", nil, true},
		{"anyOf", "anyOf: [{type: string}, {type: integer}]", "openapi:anyOf", "allOf/0/anyOf", nil, true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, unreadKeywordSpec(
				"    S: {allOf: [{$ref: '#/components/schemas/BaseObj', "+testCase.sibling+"}]}\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			model, ok := typeByName(doc, "S").(*ir.Model)
			require.True(t, ok)
			require.NotNil(t, model.Base, "the entry still composes")
			assert.Equal(t, componentID("BaseObj"), model.Base.Target, "its $ref is the Base itself")
			assert.Equal(t, testCase.requires, model.RequiredProperties)
			// Each keyword the entry writes beside its $ref is kept on its own,
			// as an inline entry's is, at the keyword.
			assert.Equal(t, []string{testCase.kept}, unmodeledKeys(model.Unmodeled))
			assert.Equal(t, ir.ReasonDegradedLowering, model.Unmodeled[testCase.kept].Reason)
			assert.Equal(t, jsontext.Pointer("/components/schemas/S/"+testCase.at), model.Unmodeled[testCase.kept].Provenance.Pointer)
			assert.NotContains(t, doc.Types, ir.TypeID("type/anonymous/components/schemas/S/allOf/0"), "no node at the entry")
			assert.Equal(t, testCase.disjoint, openapitest.HasDiagCodeAt(diags, diag.UnsatisfiableSchema, "/components/schemas/S") &&
				openapitest.CountDiagsAt(diags, diag.UnsatisfiableSchema, ir.SeverityWarning) == 1)
		})
	}
}

// TestRefSiteKeywords_AStringBesideAnEntrysObjectRefIsTheBottom pins an entry
// writing an allOf of a string beside its $ref to an object: the two share no
// kind, so the position is the closed Model with no member and no Base,
// keeping the entry whole under its entry key, reported as admitting nothing.
func TestRefSiteKeywords_AStringBesideAnEntrysObjectRefIsTheBottom(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, unreadKeywordSpec(
		"    S: {allOf: [{$ref: '#/components/schemas/BaseObj', allOf: [{type: string}]}]}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := typeByName(doc, "S").(*ir.Model)
	require.True(t, ok)
	assert.Nil(t, model.Base)
	assert.Empty(t, model.Properties)
	assert.Equal(t, ir.AdditionalClosed, model.AdditionalPropertiesMode)
	assert.Equal(t, []string{"openapi:allOf/0"}, unmodeledKeys(model.Unmodeled), "the entry under its entry key, once")
	assert.Contains(t, string(model.Unmodeled["openapi:allOf/0"].Value), "#/components/schemas/BaseObj")
	assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.UnsatisfiableSchema, ir.SeverityWarning))
}

// TestSchemaRef_ToAPointerEndingInSlashNamesAnEmptyKey pins a $ref ending in
// '/' as RFC 6901 reads it (GitHub #770): naming the member whose key is the
// empty string, never the parent. Where there is none it is unresolved; where
// there is one, it lowers that.
func TestSchemaRef_ToAPointerEndingInSlashNamesAnEmptyKey(t *testing.T) {
	t.Parallel()
	_, diags := lowerSpecOnly(t, openapitest.ComponentSpec("    A: {type: object, properties: {p: {$ref: '#/x-lib/T/'}}}\n")+
		"x-lib:\n  T: {type: object, properties: {t: {type: string}}}\n")
	assert.Equal(t, `unresolved $ref "#/x-lib/T/": it names nothing in the document it points into`,
		openapitest.DiagMessageAt(t, diags, diag.UnresolvedRef, ir.SeverityError, "/components/schemas/A/properties/p"))

	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec("    A: {type: object, properties: {p: {$ref: '#/x-lib/T/'}}}\n")+
		"x-lib:\n  T: {'': {type: integer}, type: object}\n")
	openapitest.RequireNoErrorDiags(t, diags)
	empty, ok := doc.Types[ir.TypeID("type/anonymous/x-lib/T/")].(*ir.Scalar)
	require.True(t, ok, "the empty key's schema, not T's object")
	assert.Equal(t, ir.TypeID("type/primitive/integer"), empty.Base.Target)
}

// crossPathSchemaRoot names one shape /paths (or /webhooks) can hold a schema
// at, for TestCrossPathReference_SubtreeIsNamedByItsDeclaration. The pointer
// alone names none of them: each is named for an operationId, a response, a
// parameter or a webhook, which the namer reads from the document.
type crossPathSchemaRoot struct {
	name string
	// block returns /b's (or the webhook's) top-level path-item entry with
	// schema spliced in, indented to sit directly under paths: or webhooks:.
	block func(schema string) string
	// webhook is true when block belongs under webhooks: instead of paths:.
	webhook bool
	// pointer is the RFC 6901 pointer to the schema position block declares.
	pointer string
	// ref spells pointer as a $ref fragment when that needs escaping beyond
	// RFC 6901; empty means pointer is written as it is.
	ref string
}

// fragment returns the pointer as a $ref spells it.
func (r crossPathSchemaRoot) fragment() string {
	if r.ref != "" {
		return r.ref
	}
	return r.pointer
}

func crossPathSchemaRoots() []crossPathSchemaRoot {
	return []crossPathSchemaRoot{
		{
			name: "response",
			block: func(schema string) string {
				return "  /b:\n    get:\n      operationId: getB\n      responses:\n" +
					"        \"200\":\n          description: ok\n          content:\n" +
					"            application/json: {schema: " + schema + "}\n"
			},
			pointer: "/paths/~1b/get/responses/200/content/application~1json/schema",
		},
		{
			name: "request body",
			block: func(schema string) string {
				return "  /b:\n    post:\n      operationId: postB\n      requestBody:\n" +
					"        content:\n          application/json: {schema: " + schema + "}\n" +
					"      responses: {\"204\": {description: ok}}\n"
			},
			pointer: "/paths/~1b/post/requestBody/content/application~1json/schema",
		},
		{
			name: "parameter",
			block: func(schema string) string {
				return "  /b:\n    get:\n      operationId: getB\n      parameters:\n" +
					"        - {name: q, in: query, schema: " + schema + "}\n" +
					"      responses: {\"204\": {description: ok}}\n"
			},
			pointer: "/paths/~1b/get/parameters/0/schema",
		},
		{
			name: "header",
			block: func(schema string) string {
				return "  /b:\n    get:\n      operationId: getB\n      responses:\n" +
					"        \"200\":\n          description: ok\n          headers:\n" +
					"            X-H: {schema: " + schema + "}\n"
			},
			pointer: "/paths/~1b/get/responses/200/headers/X-H/schema",
		},
		{
			name: "webhook",
			block: func(schema string) string {
				return "  hook:\n    post:\n      operationId: hookB\n      requestBody:\n" +
					"        content:\n          application/json: {schema: " + schema + "}\n" +
					"      responses: {\"204\": {description: ok}}\n"
			},
			webhook: true,
			pointer: "/webhooks/hook/post/requestBody/content/application~1json/schema",
		},
		{
			name: "callback",
			block: func(schema string) string {
				return "  /b:\n    post:\n      operationId: postB\n      responses: {\"204\": {description: ok}}\n" +
					"      callbacks:\n        cb:\n          '{$request.body#/url}':\n            post:\n" +
					"              operationId: cbB\n              requestBody:\n                content:\n" +
					"                  application/json: {schema: " + schema + "}\n" +
					"              responses: {\"204\": {description: ok}}\n"
			},
			pointer: "/paths/~1b/post/callbacks/cb/{$request.body#~1url}/post/requestBody/content/application~1json/schema",
			ref:     "/paths/~1b/post/callbacks/cb/%7B$request.body%23~1url%7D/post/requestBody/content/application~1json/schema",
		},
	}
}

// subtreeAt returns the registry entries at or under the node pointer itself
// derives an ID from, so two documents naming the same position under
// different, immaterial surroundings (an unrelated path declared before or
// after it) can be compared on that position alone.
func subtreeAt(doc *ir.Document, pointer string) map[ir.TypeID]ir.TypeDef {
	base := "type/anonymous" + pointer
	out := map[ir.TypeID]ir.TypeDef{}
	for id, typeDef := range doc.Types {
		if s := string(id); s == base || strings.HasPrefix(s, base+"/") {
			out[id] = typeDef
		}
	}
	return out
}

// sortedDiagStrings renders diags as a sorted multiset of their full values, so
// two diagnostic lists can be compared on what they report rather than on the
// order two different lowering walks happened to append it in.
func sortedDiagStrings(diags []ir.Diagnostic) []string {
	out := make([]string, len(diags))
	for i, diagnostic := range diags {
		out[i] = fmt.Sprintf("%s\t%s\t%s\t%+v", diagnostic.Severity, diagnostic.Code, diagnostic.Message, diagnostic.Provenance)
	}
	slices.Sort(out)
	return out
}

// TestRef_ToANullOrTrueValueIsHoisted pins a $ref landing on a property written
// as no schema or as `true`, which the parser's model holds a value for: the
// reference resolves, and the node hoisted where it lands is the top type,
// whether a component or a union's branch names it
// (docs/compilers/openapi.md#null-schema).
func TestRef_ToANullOrTrueValueIsHoisted(t *testing.T) {
	t.Parallel()
	doc, diags := lowerSpecOnly(t, openapitest.ComponentSpecVer("3.1.0", `    H: {type: object, properties: {q: null, t: true}}
    N: {$ref: '#/components/schemas/H/properties/q'}
    A: {$ref: '#/components/schemas/H/properties/t'}
    U: {oneOf: [{$ref: '#/components/schemas/H/properties/q'}, {type: string}]}
`))
	assert.Empty(t, withCode(diags, "openapi/unresolved-ref"))
	top := ir.TypeRef{Target: "type/primitive/any"}
	for name, at := range map[string]string{"N": "H/properties/q", "A": "H/properties/t"} {
		alias, ok := typeByName(doc, name).(*ir.Scalar)
		require.True(t, ok, name)
		require.NotNil(t, alias.Base, name)
		assert.Equal(t, ids.DocNamespace{}.AnonymousType(jsontext.Pointer("/components/schemas/"+at)), alias.Base.Target, name)
		hoisted, ok := doc.Types[alias.Base.Target].(*ir.Scalar)
		require.True(t, ok, "%s: the node hoisted at %s", name, at)
		assert.Equal(t, &top, hoisted.Base, name)
	}
	union, ok := typeByName(doc, "U").(*ir.Union)
	require.True(t, ok, "a branch naming the null value resolves")
	require.Len(t, union.Variants, 2)
	assert.Equal(t, ids.DocNamespace{}.AnonymousType("/components/schemas/H/properties/q"), union.Variants[0].Type.Target)
}
