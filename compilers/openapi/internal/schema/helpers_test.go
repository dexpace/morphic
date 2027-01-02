// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/engine/docloader"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/passes"
)

// This package's tests come in two halves, and the split is not stylistic.
// Everything reachable through the exported surface lives out here, where the
// whole compiler is importable and a test can drive a spec end to end; the tests
// in package schema are the ones that read an unexported lowering directly, and
// nothing importable from here would let them. Coverage lands on the schema
// package either way: the package under test is the instrumented one, whichever
// side of the boundary the caller sits on.

// validated is what passes.Validate reports about doc under the test's context,
// failing t unless it finishes.
func validated(t *testing.T, doc *ir.Document) []ir.Diagnostic {
	t.Helper()
	diags, err := passes.Validate(t.Context(), doc)
	require.NoError(t, err)
	return diags
}

// routeFindings returns what passes.Validate reports of doc other than a
// variant or subtype no route reaches, a note on what the source routes,
// for a test holding every route a discriminator writes to a variant.
func routeFindings(t *testing.T, doc *ir.Document) []ir.Diagnostic {
	t.Helper()
	var out []ir.Diagnostic
	for _, diagnostic := range validated(t, doc) {
		if diagnostic.Code != "pass/discriminator-unmapped-variant" {
			out = append(out, diagnostic)
		}
	}
	return out
}

// parseFull runs the whole public compiler pipeline over src. It reaches back
// through openapi deliberately: a schema position under a parameter or a request
// body is only hoisted once the operation walk has resolved its way down to it,
// and no amount of driving this package alone produces that. That reach is also
// why openapitest cannot hold it — see that package's doc comment.
func parseFull(t *testing.T, src string) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	doc, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{openapitest.SourceOf(src)}, compilers.Options{})
	require.NoError(t, err)
	require.NotNil(t, doc)
	return doc, diags
}

// parseClean is parseFull of a spec no error diagnostic is drawn on.
func parseClean(t *testing.T, src string) *ir.Document {
	t.Helper()
	doc, diags := parseFull(t, src)
	openapitest.RequireNoErrorDiags(t, diags)
	return doc
}

// lowerSpecOnly is schema.LowerSpec without the load phase's diagnostics
// mixed in. A $ref the lowering cannot follow is reported both by the load
// phase, which binds it, and by the lowering itself, at the same pointer
// (compilers/openapi's withoutRereported drops the second once both reach
// the compiler). A test that wants to pin what the lowering itself reports —
// not what a full compile does with the two reports after deduplication —
// needs the lowering's diagnostics on their own.
func lowerSpecOnly(t *testing.T, src string) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	lowerer, _ := schema.LoweredFor(t, src)
	lowerer.Diags.AppendAll(schema.LowerComponentSchemas(t.Context(), lowerer.Ctx, lowerer.Types, lowerer.Schemas()))
	doc := lowerer.Document(t)
	return doc, lowerer.Diags.List()
}

// componentID is the stable TypeID of a components-named schema, or of a
// sub-schema beneath one ("Holder/properties/inner"). It stays a per-package
// copy for the reason openapitest's doc comment gives: a spelled-out ID belongs
// in a test file, which the idderivations rule does not hold.
func componentID(name string) ir.TypeID {
	return ir.TypeID("type/openapi/components/schemas/" + name)
}

// typeByName returns the named component schema's lowered TypeDef.
func typeByName(doc *ir.Document, name string) ir.TypeDef {
	return doc.Types[componentID(name)]
}

// The readings unionReading returns, besides the reason a kept union names.
const (
	readAlone       = "alone"
	readDistributed = "distributed"
)

// unionReading returns how the component name's oneOf or anyOf, written beside
// keywords of its own, was read (docs/compilers/openapi.md#union-beside-structure):
// readDistributed where its Union's variants are composed models, readAlone
// where it is a Union of the branches themselves, and otherwise the reason the
// union is kept under, oneOf's where both are, "" where there is no such
// component.
func unionReading(doc *ir.Document, name string) string {
	typeDef := typeByName(doc, name)
	if typeDef == nil {
		return ""
	}
	union, isUnion := typeDef.(*ir.Union)
	if isUnion && slices.ContainsFunc(union.Variants, func(variant ir.Variant) bool {
		return strings.HasPrefix(string(variant.Type.Target), "type/composed/")
	}) {
		// A distributed Union keeps the union it passes over.
		return readDistributed
	}
	for _, key := range []string{"openapi:oneOf", "openapi:anyOf"} {
		if kept, ok := typeDef.Common().Unmodeled[key]; ok {
			return string(kept.Reason)
		}
	}
	if !isUnion {
		return ""
	}
	return readAlone
}

// conflictDiags returns every conflicting-redeclaration diagnostic in diags.
func conflictDiags(diags []ir.Diagnostic) []ir.Diagnostic {
	return withCode(diags, diag.ConflictingRedeclaration)
}

// settledSpec is nonBareSpec with the components after the schema composing
// them, so a redeclaration naming one is judged once the registry is whole.
func settledSpec(t *testing.T, extra, schemaA, schemaB string) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	return schema.LowerSpec(t, openapitest.ComponentSpec(
		"    T:\n      allOf:\n"+
			"        - type: object\n          properties: {v: "+schemaA+"}\n"+
			"        - type: object\n          properties: {v: "+schemaB+"}\n"+extra))
}

// reported renders diags as a sorted multiset of what was reported where, since
// diagnostics are appended in the order the walk reaches them.
func reported(diags []ir.Diagnostic) []string {
	out := make([]string, 0, len(diags))
	for _, diagnostic := range diags {
		out = append(out, fmt.Sprintf("%s %s %s: %s", diagnostic.Severity, diagnostic.Code, diagnostic.Provenance.Pointer, diagnostic.Message))
	}
	slices.Sort(out)
	return out
}

// compileBeside compiles root as the root.yaml of a directory holding files,
// with external references allowed, and returns the document, its diagnostics
// and the directory, its links resolved as the compile names the files in it.
// The one document the source reads is Sources[1].
func compileBeside(t *testing.T, files map[string]string, root string) (*ir.Document, []ir.Diagnostic, string) {
	t.Helper()
	doc, diags, dir := compileFiles(t, files, root, openapi.Options{AllowExternalRefs: true})
	require.Len(t, doc.Sources, 2, "the source and the one document it reads")
	return doc, diags, dir
}

// compileFiles compiles root as the root.yaml of a directory holding files,
// reading from disk each document a reference names that opts admits, and
// returns the document, its diagnostics and the directory, its links resolved
// as the compile names the files in it.
func compileFiles(t *testing.T, files map[string]string, root string, opts openapi.Options) (*ir.Document, []ir.Diagnostic, string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	for name, body := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
	}
	doc, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{{Path: filepath.Join(dir, "root.yaml"), Data: []byte(root)}},
		compilers.Options{Reader: docloader.Default{}, FormatOptions: opts})
	require.NoError(t, err)
	require.NotNil(t, doc)
	return doc, diags, dir
}

// onlyBodyTarget returns the type of the one response body of the document's
// one operation.
func onlyBodyTarget(t *testing.T, doc *ir.Document) ir.TypeID {
	t.Helper()
	require.Len(t, doc.Services, 1)
	require.Len(t, doc.Services[0].Groups, 1)
	require.Len(t, doc.Services[0].Groups[0].Operations, 1)
	operation := doc.Services[0].Groups[0].Operations[0]
	require.Len(t, operation.Responses, 1)
	return openapitest.BodyTarget(t, operation.Responses[0].Payload)
}

// withCode returns the diagnostics among diags that carry code.
func withCode(diags []ir.Diagnostic, code string) []ir.Diagnostic {
	var out []ir.Diagnostic
	for _, diagnostic := range diags {
		if diagnostic.Code == code {
			out = append(out, diagnostic)
		}
	}
	return out
}

// assertProbeAnnotationsKept checks every keyword openapitest.InlineProbeBody writes
// survived onto the node the declaration owns.
func assertProbeAnnotationsKept(t *testing.T, sc *ir.Scalar) {
	t.Helper()
	openapitest.AssertProbeDocsKept(t, sc.Docs)
	assert.NotNil(t, sc.Deprecation, "deprecation")
	openapitest.AssertProbeExample(t, sc.Examples)
	if assert.NotNil(t, sc.XML, "xml hints") {
		assert.Equal(t, "X", sc.XML.Name)
	}
	vendor, ok := sc.Unmodeled["openapi:x-vendor"]
	if assert.True(t, ok, "vendor extension: got %v", sc.Unmodeled) {
		assert.JSONEq(t, `"V"`, string(vendor.Value))
		assert.Equal(t, ir.ReasonVendorExtension, vendor.Reason)
	}
	not, ok := sc.Unmodeled["openapi:not"]
	if assert.True(t, ok, "validation-only keyword: got %v", sc.Unmodeled) {
		assert.Equal(t, ir.ReasonValidationOnly, not.Reason)
	}
	if assert.NotNil(t, sc.Constraints, "value constraints") {
		assert.Equal(t, new(int64(3)), sc.Constraints.MaxLength)
	}
}

// stolenPosition is an inline position an outside $ref can name by pointer:
// the component block declaring it, and the node its declaration owns. The
// outside component is spelled around the owner so both declaration orders of
// the same document are available.
type stolenPosition struct {
	name  string
	owner string
	id    ir.TypeID
}

// spec writes the position's owner and an outside $ref naming it, the reference
// declared first or last. Components lower in source order, so the two are the
// two orders in which the pointer's node can be reached.
func (stolen stolenPosition) spec(refFirst bool) string {
	outsider := "    Outsider: {$ref: '#" + strings.TrimPrefix(string(stolen.id), "type/anonymous") + "'}\n"
	if refFirst {
		return openapitest.ComponentSpec(outsider + stolen.owner)
	}
	return openapitest.ComponentSpec(stolen.owner + outsider)
}

// orderInvariantIR compares two whole IR documents, minus what differs by
// construction when the same components are declared in two orders:
// SourceInfo.Hash digests the source bytes, which are what is permuted, and a
// Provenance.Position is a line and column of those bytes.
//
// Naming.Hint is deliberately not excluded. The namers that can reach a pointer
// (the enclosing declaration and an outside $ref's pointer walk) agree at every
// position either can reach (GitHub #181, #281, #353), so the tests permuting
// those positions catch a regression only while nothing here hides the
// difference.
func orderInvariantIR() []cmp.Option {
	return []cmp.Option{
		cmpopts.IgnoreFields(ir.SourceInfo{}, "Hash"),
		cmpopts.IgnoreFields(ir.Provenance{}, "Position"),
	}
}

// propertyOf returns the named component model's property with the given wire
// name.
func propertyOf(t *testing.T, doc *ir.Document, model, wire string) ir.Property {
	t.Helper()
	irModel := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID(model)], model)
	property := openapitest.RequireEntry(t, openapitest.PropertiesByWire(irModel.Properties), wire,
		"%s declares a property %q", model, wire)
	return property
}

// unreadKeywordSpec wraps the two $ref targets every ref-site row aliases in a
// component block, so a row states only what it declares beside its $ref.
func unreadKeywordSpec(schemas string) string {
	return openapitest.ComponentSpec("    BaseStr: {type: string}\n" +
		"    BaseObj: {type: object, properties: {a: {type: string}}}\n" + schemas)
}

// diagsAtPointer returns the diagnostics in diags with the exact code whose
// provenance is pointer.
func diagsAtPointer(diags []ir.Diagnostic, code, pointer string) []ir.Diagnostic {
	var out []ir.Diagnostic
	for _, diagnostic := range diags {
		if diagnostic.Code == code && diagnostic.Provenance.Pointer == jsontext.Pointer(pointer) {
			out = append(out, diagnostic)
		}
	}
	return out
}

// marshalForTest returns doc's canonical JSON, to count entries wherever they
// sit in it.
func marshalForTest(t *testing.T, doc *ir.Document) string {
	t.Helper()
	out, err := json.Marshal(doc)
	require.NoError(t, err)
	return string(out)
}

// allOfConflictSpec builds a component whose two inline allOf entries each
// declare field v with the given flow-style schemas, for exercising per-keyword
// redeclaration conflict detection.
func allOfConflictSpec(schemaA, schemaB string) string {
	return openapitest.ComponentSpec(
		"    T:\n" +
			"      allOf:\n" +
			"        - type: object\n" +
			"          properties: {v: " + schemaA + "}\n" +
			"        - type: object\n" +
			"          properties: {v: " + schemaB + "}\n")
}

const (
	cat = "    Cat: {type: object, properties: {kind: {type: string}, meow: {type: boolean}}}\n"
	dog = "    Dog: {type: object, properties: {kind: {type: string}, bark: {type: boolean}}}\n"

	// subCat and subDog declare Cat and Dog as allOf subtypes of Pet.
	subCat   = "    Cat: {allOf: [{$ref: '#/components/schemas/Pet'}, {type: object, properties: {meow: {type: boolean}}}]}\n"
	subDog   = "    Dog: {allOf: [{$ref: '#/components/schemas/Pet'}, {type: object, properties: {bark: {type: boolean}}}]}\n"
	subtypes = subCat + subDog

	petBranches = "      oneOf:\n        - $ref: '#/components/schemas/Cat'\n        - $ref: '#/components/schemas/Dog'\n"

	// movedPointer is where the diagnostic for a discriminator kept verbatim
	// rather than on Pet is reported.
	movedPointer = "/components/schemas/Pet/discriminator"
)
