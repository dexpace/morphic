// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/engine/docloader"
	"github.com/dexpace/morphic/internal/harness"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irverify"
)

// goldenPetstore is the larger real-ish spec seeded alongside the conformance
// corpus, addressed relative to this package.
const goldenPetstore = "../../../testdata/golden/openapi/petstore.yaml"

// amplificationBombFixture is a document whose YAML aliases expand it to many
// times its own size, which no alias budget admits.
const amplificationBombFixture = "../../../testdata/openapi/amplification_alias_bomb.yaml"

// reproducerDir is where the cycle fixtures live. readReproducer,
// TestCycleReproducers_EveryFixtureIsExercised and FuzzCycleDetector's seeds
// all derive their paths from it, so none of them can end up looking somewhere
// the others are not — which matters most for the seed loader, since it
// ignores a read error and a wrong path there would cost the fuzzer its seeds
// in silence.
const reproducerDir = "../../../testdata/openapi"

// corpusRoot is every committed spec directory, addressed relative to this
// package.
const corpusRoot = "../../../testdata"

// parseFull runs the whole public compiler pipeline over src. That reach back
// through openapi is also why openapitest cannot hold it — see that package's
// doc comment.
func parseFull(t *testing.T, src string) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	doc, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{openapitest.SourceOf(src)}, compilers.Options{})
	require.NoError(t, err)
	require.NotNil(t, doc)
	return doc, diags
}

// compileVerified runs src through the engine as `morphic compile --verify`
// runs a spec, with opts and the default passes: each stage's document and
// findings are held to irverify's invariants, and a violation fails the test.
// What src's references name is read from disk beside it. It returns the
// document, nil for a refusal, and every finding of the run, the passes'
// included.
func compileVerified(t *testing.T, src compilers.Source, opts openapi.Options) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	compileEngine, err := engine.New()
	require.NoError(t, err)
	res, err := compileEngine.RunMemorySpec(t.Context(), src, engine.RunOptions{TypedCompilerOptions: opts, Verify: true})
	require.NoError(t, err, "a compiled document breaks no invariant")
	return res.Document, res.Diagnostics
}

// parseVerified is compileVerified over src, held as spec.yaml, with the
// default options.
func parseVerified(t *testing.T, src string) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	return compileVerified(t, openapitest.SourceOf(src), openapi.Options{})
}

// compileAnnotationSpec compiles one in-memory annotation-retention spec.
// Every spec in this suite is well-formed by construction, so compilation is
// required to succeed with no Go error; the caller checks diagnostics
// separately, against what its own cell expects.
func compileAnnotationSpec(t *testing.T, name, spec string) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	doc, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{{Path: name + ".yaml", Data: []byte(spec)}}, compilers.Options{})
	require.NoError(t, err)
	requireVerifies(t, doc, diags)
	return doc, diags
}

// requireVerifies fails t where doc is nil or breaks one of irverify's
// invariants, or a finding of diags does, as compileVerified's run holds each
// stage: a helper returning what the compiler made, findings and all, calls it
// so a test of a lowering cannot pass on a document that does not verify.
func requireVerifies(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	t.Helper()
	require.NotNil(t, doc)
	require.Empty(t, irverify.Verify(doc), "the compiled document breaks no invariant")
	require.Empty(t, irverify.VerifyDiagnostics(diags, doc.Sources), "no finding breaks an invariant")
}

// compileBesideExpectingErrors compiles root, written beside ext, with
// external references allowed, and returns the diagnostics instead of
// requiring none: compileBeside's twin comparisons need a clean compile, and a
// refused external document needs the diagnostic itself.
func compileBesideExpectingErrors(t *testing.T, ext, root string) []ir.Diagnostic {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "other.yaml"), []byte(ext), 0o600))
	_, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{{Path: filepath.Join(dir, "root.yaml"), Data: []byte(root)}},
		compilers.Options{Reader: docloader.Default{}, FormatOptions: openapi.Options{AllowExternalRefs: true}})
	require.NoError(t, err, "a refused external document is a diagnostic, not a Go error")
	return diags
}

// compileOnDisk compiles source, read from path, through docloader.Default with
// external references allowed or not.
func compileOnDisk(t *testing.T, path, source string, allow bool) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	doc, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{{Path: path, Data: []byte(source)}},
		compilers.Options{Reader: docloader.Default{}, FormatOptions: openapi.Options{AllowExternalRefs: allow}})
	require.NoError(t, err)
	requireVerifies(t, doc, diags)
	return doc, diags
}

// layout writes files, named by their slash-separated path under root, creating
// the directories they sit in.
func layout(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
}

// recordingReader reads through inner and records each request it was handed.
type recordingReader struct {
	inner compilers.DocumentReader

	mu   sync.Mutex
	reqs []compilers.DocumentRequest
}

// ReadDocument records req, then answers it as inner does.
func (r *recordingReader) ReadDocument(ctx context.Context, req compilers.DocumentRequest) (compilers.DocumentRead, error) {
	r.mu.Lock()
	r.reqs = append(r.reqs, req)
	r.mu.Unlock()
	return r.inner.ReadDocument(ctx, req)
}

// requests returns the requests recorded so far, in order.
func (r *recordingReader) requests() []compilers.DocumentRequest {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]compilers.DocumentRequest(nil), r.reqs...)
}

// locations returns the document each recorded request named, in order.
func (r *recordingReader) locations() []string {
	reqs := r.requests()
	out := make([]string, 0, len(reqs))
	for _, req := range reqs {
		out = append(out, req.Location)
	}
	return out
}

// readReproducer reads the named fixture from reproducerDir.
func readReproducer(t *testing.T, file string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(reproducerDir, file+".yaml"))
	require.NoError(t, err)
	return data
}

// reversed is src with every mapping's entries in reverse order.
func reversed(t *testing.T, src string) []byte {
	t.Helper()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(src), &root))
	stack := []*yaml.Node{&root}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node.Kind == yaml.MappingNode {
			pairs := slices.Collect(slices.Chunk(node.Content, 2))
			slices.Reverse(pairs)
			node.Content = slices.Concat(pairs...)
		}
		stack = append(stack, node.Content...)
	}
	out, err := yaml.Marshal(&root)
	require.NoError(t, err)
	return out
}

// corpusSpecs lists every committed spec under testdata, as harness.SpecFiles
// lists a directory.
func corpusSpecs(t *testing.T) []string {
	t.Helper()
	out, err := harness.SpecFiles(t.Context(), corpusRoot)
	require.NoError(t, err)
	require.NotEmpty(t, out, "corpus sweep found no specs")
	return out
}

// typeByName returns the named component schema's lowered TypeDef.
func typeByName(doc *ir.Document, name string) ir.TypeDef {
	return doc.Types[componentID(name)]
}

// componentID is the stable TypeID of a components-named schema, or of a
// sub-schema beneath one ("Holder/properties/inner"). It stays a test-file
// copy for the reason openapitest's doc comment gives.
func componentID(name string) ir.TypeID {
	return ir.TypeID("type/openapi/components/schemas/" + name)
}

// allOperations flattens every operation across a document's service groups.
func allOperations(doc *ir.Document) []ir.Operation {
	var out []ir.Operation
	var walk func(gs []ir.OperationGroup)
	walk = func(gs []ir.OperationGroup) {
		for _, operationGroup := range gs {
			out = append(out, operationGroup.Operations...)
			walk(operationGroup.Groups)
		}
	}
	for _, svc := range doc.Services {
		walk(svc.Groups)
	}
	return out
}

// operationByName finds an operation by its source operationId.
func operationByName(doc *ir.Document, source string) (ir.Operation, bool) {
	for _, operation := range allOperations(doc) {
		if operation.Name.Source == source {
			return operation, true
		}
	}
	return ir.Operation{}, false
}

// operationAt finds the operation bound to one HTTP method and URI template.
// Operations reached through a shared path item have no distinguishing name of
// their own, so their binding is what tells them apart. A webhook binding has
// no URI template, so no webhook is found.
func operationAt(t *testing.T, doc *ir.Document, method, uri string) ir.Operation {
	t.Helper()
	for _, operation := range allOperations(doc) {
		for _, hb := range operation.Bindings.HTTP {
			if hb.Method == method && hb.URITemplate == uri {
				return operation
			}
		}
	}
	t.Fatalf("no operation bound to %s %s", method, uri)
	return ir.Operation{}
}

// operationsNamed returns every operation whose source operationId is name, in
// any group of any service, in the order the groups are walked.
func operationsNamed(doc *ir.Document, name string) []ir.Operation {
	groups := make([]ir.OperationGroup, 0, len(doc.Services))
	for _, svc := range doc.Services {
		groups = append(groups, svc.Groups...)
	}
	var operations []ir.Operation
	for len(groups) > 0 {
		operationGroup := groups[0]
		groups = append(groups[1:], operationGroup.Groups...)
		for _, operation := range operationGroup.Operations {
			if operation.Name.Source == name {
				operations = append(operations, operation)
			}
		}
	}
	return operations
}

// propertyByWire returns the property of model with the given wire name.
func propertyByWire(model *ir.Model, wire string) (ir.Property, bool) {
	for _, property := range model.Properties {
		if property.WireName == wire {
			return property, true
		}
	}
	return ir.Property{}, false
}

// headerByWire returns the response header with the given wire name.
func headerByWire(headers []ir.Header, wire string) (ir.Header, bool) {
	for _, header := range headers {
		if header.WireName == wire {
			return header, true
		}
	}
	return ir.Header{}, false
}

// firstContent returns an operation's single success-response content.
func firstContent(t *testing.T, operation ir.Operation) ir.Content {
	t.Helper()
	require.Len(t, operation.Responses, 1)
	require.NotNil(t, operation.Responses[0].Payload)
	require.Len(t, operation.Responses[0].Payload.Contents, 1)
	return operation.Responses[0].Payload.Contents[0]
}

// requestContent returns an operation's single request-body content.
func requestContent(t *testing.T, operation ir.Operation) ir.Content {
	t.Helper()
	require.NotNil(t, operation.Request)
	require.Len(t, operation.Request.Contents, 1)
	return operation.Request.Contents[0]
}

// encodedWithoutSourcesOrFindings encodes doc with its source table and
// diagnostics set aside, so tests comparing compiled structures across versions
// or spellings ignore source hashes and compare diagnostics apart.
func encodedWithoutSourcesOrFindings(t *testing.T, doc *ir.Document) string {
	t.Helper()
	stripped := *doc
	stripped.Sources = nil
	stripped.Diagnostics = nil
	out, err := json.Marshal(&stripped, json.Deterministic(true))
	require.NoError(t, err)
	return string(out)
}

// unmodeledSite is one Unmodeled entry paired with the walk path of the map
// holding it.
type unmodeledSite struct {
	key   string
	path  string
	entry ir.UnmodeledEntry
}

// unmodeledSites returns every Unmodeled entry the document holds. It walks the
// value graph rather than naming carriers so that a test asserting "this is kept
// somewhere sensible" cannot pass by looking only where it expected to.
func unmodeledSites(doc *ir.Document) []unmodeledSite {
	unmodeledType := reflect.TypeFor[ir.Unmodeled]()
	var out []unmodeledSite
	ir.WalkDocument(doc, ir.DocumentPath, ir.VisitFunc(func(v reflect.Value, at ir.WalkPath) bool {
		path := at.String()
		if v.Type() != unmodeledType || !v.CanInterface() {
			return true
		}
		unmodeled, ok := reflect.TypeAssert[ir.Unmodeled](v)
		if !ok {
			return true
		}
		for key, entry := range unmodeled {
			out = append(out, unmodeledSite{key: key, path: path, entry: entry})
		}
		return true
	}))
	return out
}

// findUnmodeled returns the site holding key with the given JSON value. The
// value is part of the match because one key spelling occurs at many carriers —
// "openapi:x-mark" is written on a dozen objects in this fixture — so matching
// on the key alone would find a different object's entry and call it a pass.
func findUnmodeled(sites []unmodeledSite, key, wantJSON string) (unmodeledSite, bool) {
	for _, site := range sites {
		if site.key == key && string(site.entry.Value) == wantJSON {
			return site, true
		}
	}
	return unmodeledSite{}, false
}

// unmodeledEntry returns the Unmodeled entry at key, failing when absent.
func unmodeledEntry(t *testing.T, unmodeled ir.Unmodeled, key string) ir.UnmodeledEntry {
	t.Helper()
	entry, ok := unmodeled[key]
	require.True(t, ok, "%s kept verbatim; got %v", key, unmodeled)
	return entry
}

// assertNoErrorDiags fails when any diagnostic has error severity.
func assertNoErrorDiags(t *testing.T, diags []ir.Diagnostic) {
	t.Helper()
	assertOnlyErrorDiags(t, diags, nil)
}

// diagsAt returns the severities of the diagnostics coded code at pointer.
func diagsAt(diags []ir.Diagnostic, code, pointer string) []ir.Severity {
	var out []ir.Severity
	for _, diagnostic := range diags {
		if diagnostic.Code == code && diagnostic.Provenance.Pointer == jsontext.Pointer(pointer) {
			out = append(out, diagnostic.Severity)
		}
	}
	return out
}

// hasErrorRef reports whether the diagnostics carry an error-severity
// unresolved-ref finding — the signal that an offending entry was dropped.
func hasErrorRef(diags []ir.Diagnostic) bool {
	return slices.ContainsFunc(diags, func(diagnostic ir.Diagnostic) bool {
		return diagnostic.Severity == ir.SeverityError && diagnostic.Code == "openapi/unresolved-ref"
	})
}

// unresolvedRefs returns the unresolved-ref findings among diags.
func unresolvedRefs(diags []ir.Diagnostic) []ir.Diagnostic {
	var out []ir.Diagnostic
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.UnresolvedRef {
			out = append(out, diagnostic)
		}
	}
	return out
}

// compileClean compiles src with opts and requires no error diagnostic.
func compileClean(t *testing.T, src string, opts openapi.Options) *ir.Document {
	t.Helper()
	doc, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{{Path: "spec.yaml", Data: []byte(src)}},
		compilers.Options{FormatOptions: opts})
	require.NoError(t, err)
	requireVerifies(t, doc, diags)
	assertNoErrorDiags(t, diags)
	return doc
}

// assertOnlyErrorDiags fails when a diagnostic has error severity and a code
// outside want, or when a code of want draws no error.
func assertOnlyErrorDiags(t *testing.T, diags []ir.Diagnostic, want []string) {
	t.Helper()
	drawn := map[string]bool{}
	for _, diagnostic := range diags {
		if diagnostic.Severity != ir.SeverityError {
			continue
		}
		drawn[diagnostic.Code] = true
		assert.Contains(t, want, diagnostic.Code, "unexpected error diagnostic: %+v", diagnostic)
	}
	for _, code := range want {
		assert.True(t, drawn[code], "the spec is listed as invalid but draws no %s", code)
	}
}

// countCode counts the diagnostics of code at pointer.
func countCode(diags []ir.Diagnostic, code, pointer string) int {
	return len(diagsAt(diags, code, pointer))
}
