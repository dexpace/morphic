// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine_test

import (
	"context"
	"errors"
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
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/internal/testspec"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irverify"
)

func writeSpec(t *testing.T, contents string) string {
	t.Helper()
	return writeNamed(t, "spec.yaml", contents)
}

func writeNamed(t *testing.T, name, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(contents), 0o644))
	return path
}

// TestEngine_RunUnrecognizedFormat drives the input three of the five planned
// compilers take. None of it is YAML, and none of it is any concern of the YAML
// parser: what a user needs back is that no registered compiler claims these
// bytes, named in the vocabulary of spec formats.
//
// Running the parser first made the answer an accident of whether the bytes
// happened to parse — a one-line GraphQL document parses and a two-line one does
// not — and when they did not, the message quoted a decoder's complaint about an
// engine-internal type.
func TestEngine_RunUnrecognizedFormat(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, file, src string }{
		{"protobuf", "svc.proto", "syntax = \"proto3\";\npackage demo;\nservice S { rpc Get (Q) returns (A); }\n"},
		{"typespec", "main.tsp", "import \"@typespec/http\";\nnamespace Demo;\nmodel Pet { name: string; }\n"},
		{"graphql", "schema.graphql", "type Query {\n  pet(id: ID!): Pet\n}\n"},
		{"graphql one line", "one.graphql", "type Query { a: String }\n"},
		{"yaml that is no spec", "junk.yaml", "hello: world\n"},
	}
	eng, err := engine.New()
	require.NoError(t, err)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res, err := eng.Run(t.Context(), writeNamed(t, tc.file, tc.src), engine.RunOptions{})

			require.NoError(t, err, "another format's bytes are not a Go error")
			require.NotNil(t, res)
			assert.Nil(t, res.Document)
			require.Len(t, res.Diagnostics, 1)
			assert.Equal(t, "engine/unrecognized-format", res.Diagnostics[0].Code)
			assert.NotContains(t, res.Diagnostics[0].Message, "yaml:",
				"a parser's complaint is not an answer: none of these declares an OpenAPI key")
		})
	}
}

func TestEngine_RunEndToEnd(t *testing.T) {
	t.Parallel()
	eng, err := engine.New()
	require.NoError(t, err)
	res, err := eng.Run(t.Context(), writeSpec(t, testspec.OpenAPI31Ping), engine.RunOptions{})
	require.NoError(t, err)
	require.NotNil(t, res.Document)
	assert.Equal(t, "Tiny", res.Document.Name)
	assert.Equal(t, "3.1", res.Format.Version)
	assert.Equal(t, res.Document.Sources, res.Sources, "the result carries the document's own table")
	for _, diagnostic := range res.Diagnostics {
		assert.NotEqual(t, ir.SeverityError, diagnostic.Severity, "diag: %+v", diagnostic)
	}
}

// annotatedSubtypeSpec is a discriminator hierarchy whose subtype writes a
// description beside the `$ref` that names its base — legal OpenAPI 3.1, and the
// shape where the compiler's lowering and the validate pass have to agree about
// what a composition parent is.
const annotatedSubtypeSpec = `openapi: 3.1.0
info: {title: Pets, version: "1"}
paths: {}
components:
  schemas:
    Pet:
      type: object
      required: [petType]
      properties: {petType: {type: string}}
      discriminator:
        propertyName: petType
        mapping: {cat: '#/components/schemas/Cat'}
    Cat:
      allOf:
        - $ref: '#/components/schemas/Pet'
          description: the base as this subtype narrows it
      type: object
      properties: {meow: {type: boolean}}
`

// TestEngine_AnnotatedSubtypeValidatesClean drives the compiler and the validate
// pass together, which is the only place their disagreement shows. A `$ref`
// entry and the keywords beside it are one conjunction, so the subtype's Base
// names the discriminated base itself and the description is the subtype's.
// When the entry owned a node, the Base named an alias over the base, and a
// subtype check comparing one hop reported the mapping as naming a non-variant.
//
// Neither side's own suite can see this: the compiler corpus never runs the
// pass, and the pass's tests build documents by hand.
func TestEngine_AnnotatedSubtypeValidatesClean(t *testing.T) {
	t.Parallel()
	eng, err := engine.New()
	require.NoError(t, err)
	res, err := eng.Run(t.Context(), writeSpec(t, annotatedSubtypeSpec), engine.RunOptions{})
	require.NoError(t, err)
	require.NotNil(t, res.Document)

	cat, ok := res.Document.Types["type/openapi/components/schemas/Cat"].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, cat.Base)
	assert.Equal(t, ir.TypeID("type/openapi/components/schemas/Pet"), cat.Base.Target,
		"the subtype composes the base its annotated entry names")
	assert.Equal(t, "the base as this subtype narrows it", cat.Docs.Description,
		"the description beside the $ref is the subtype's")
	assert.NotContains(t, res.Document.Types, ir.TypeID("type/anonymous/components/schemas/Cat/allOf/0"),
		"the entry owns no node")
	for _, diagnostic := range res.Diagnostics {
		assert.NotEqual(t, ir.SeverityError, diagnostic.Severity, "diag: %+v", diagnostic)
	}
	assert.False(t, hasDiagCode(res.Diagnostics, "pass/discriminator-missing-variant"),
		"the mapping names a genuine subtype, whatever its Base points through")
}

func TestEngine_RunMissingFile(t *testing.T) {
	t.Parallel()
	eng, err := engine.New()
	require.NoError(t, err)
	_, err = eng.Run(t.Context(), filepath.Join(t.TempDir(), "absent.yaml"), engine.RunOptions{})
	require.Error(t, err)
}

// TestEngine_RunDetectionProblemsAreDiagnostics covers every way a source can
// defeat detection. None is an I/O failure or a programmer error, so none may
// leave Run as a Go error.
//
// The three rows are three different answers. A Swagger document is recognized
// and unserved, so its declared format survives into the Result. Bytes that
// declare no key at all are nobody's, and no compiler has anything to say.
// Bytes that declare an OpenAPI key and will not parse are the OpenAPI
// compiler's own, and it, not the engine, reports the parse error.
func TestEngine_RunDetectionProblemsAreDiagnostics(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, spec, code string
		wantFormat       compilers.SourceFormat
	}{
		{"recognized but unserved", "swagger: \"2.0\"\ninfo: {}\n",
			"engine/no-compiler-for-format", compilers.SourceFormat{Name: "swagger", Version: "2.0"}},
		{"unrecognized", "hello: world\n", "engine/unrecognized-format", compilers.SourceFormat{}},
		{"undecodable", "openapi: 3.1.0\ninfo: [unterminated\n", "openapi/parse-error", compilers.SourceFormat{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			eng, err := engine.New()
			require.NoError(t, err)

			spec := writeSpec(t, tt.spec)
			res, err := eng.Run(t.Context(), spec, engine.RunOptions{})

			require.NoError(t, err, "a spec problem is not a Go error")
			require.NotNil(t, res)
			assert.Nil(t, res.Document, "nothing was lowered")
			require.Len(t, res.Diagnostics, 1)
			assert.Equal(t, tt.code, res.Diagnostics[0].Code)
			assert.Equal(t, ir.SeverityError, res.Diagnostics[0].Severity)
			assert.Equal(t, ir.Provenance{Source: 0}, res.Diagnostics[0].Provenance,
				"the finding is about the file as a whole, and names it")
			assert.Equal(t, []ir.SourceInfo{{Path: spec}}, res.Sources,
				"nothing was lowered, and the table still names the file")
			assert.Equal(t, tt.wantFormat, res.Format)
		})
	}
}

// TestEngine_RunResultSourcesOnARefusedCompile pins the case #388 named and
// #527 reproduced: a compile that refuses returns no Document, so the run's own
// table is the only one a refusal's diagnostics can be resolved against. The
// compiler is the real one — a stub would only prove the plumbing, not that an
// actual refusal reaches it.
func TestEngine_RunResultSourcesOnARefusedCompile(t *testing.T) {
	t.Parallel()
	const cyclic = `openapi: 3.1.0
info: {title: t, version: '1'}
paths: {}
x-a: &a [*a]
`
	eng, err := engine.New()
	require.NoError(t, err)
	spec := writeSpec(t, cyclic)

	res, err := eng.Run(t.Context(), spec, engine.RunOptions{})

	require.NoError(t, err, "a cyclic spec is a document problem, not a Go error")
	require.NotNil(t, res)
	assert.Nil(t, res.Document, "the cycle refuses the compile")
	assert.Equal(t, []ir.SourceInfo{{Path: spec}}, res.Sources,
		"the compiler's own table, not the document's — there is no document")
	require.NotEmpty(t, res.Diagnostics)
	for _, diagnostic := range res.Diagnostics {
		assert.Equal(t, 0, diagnostic.Provenance.Source, "the cycle is in the one source the run read: %+v", diagnostic)
	}
}

// TestEngine_RunResultSourcesOnARefusedOverlay pins the gap #388 left: it
// assumed the engine already knows every path a refusal could name, which
// holds for the spec but not for an overlay, since that name reaches the
// compiler only through RunOptions.TextCompilerOptions (or
// TypedCompilerOptions). The compiler is what reports it, through SourceTable.
func TestEngine_RunResultSourcesOnARefusedOverlay(t *testing.T) {
	t.Parallel()
	// The same recursive-anchor shape TestCompiler_SourceTableOnARefusal pins at
	// the compiler's own level: an alias inside the update names one of its own
	// ancestors, which gives the overlay's copy of it no base case.
	const anchorCycle = "overlay: 1.0.0\ninfo: {title: o, version: \"1\"}\n" +
		"actions:\n  - target: $.info\n    update: {p: &a [*a]}\n"

	eng, err := engine.New()
	require.NoError(t, err)
	spec := writeSpec(t, testspec.OpenAPI31Ping)
	overlay := writeNamed(t, "overlay.yaml", anchorCycle)

	res, err := eng.Run(t.Context(), spec, engine.RunOptions{
		TextCompilerOptions: map[string]string{"overlay": overlay},
	})

	require.NoError(t, err, "a cyclic overlay is a document problem, not a Go error")
	require.NotNil(t, res)
	assert.Nil(t, res.Document, "the overlay's own cycle refuses the compile")
	assert.Equal(t, []ir.SourceInfo{{Path: spec}, {Path: overlay}}, res.Sources,
		"the compiler's table: the spec, then the overlay its options named")
	require.NotEmpty(t, res.Diagnostics)
	assertSourcesInvariant(t, spec, res)
	assert.True(t, slices.ContainsFunc(res.Diagnostics, func(diagnostic ir.Diagnostic) bool {
		return diagnostic.Provenance.Source == 1
	}), "the refusal names the overlay, source 1: %+v", res.Diagnostics)
}

// TestNew_RefusesAnEmptyCompilerSet pins that an engine which can compile
// nothing cannot be built. There is no way to add a compiler to a built engine,
// so the alternative is one that reports every source it is handed as
// unrecognized — blaming the document for a misconfiguration of the caller.
func TestNew_RefusesAnEmptyCompilerSet(t *testing.T) {
	t.Parallel()

	eng, err := engine.New(engine.WithCompilers())

	require.Error(t, err)
	assert.Nil(t, eng, "nothing usable comes back from a refused construction")
	assert.Contains(t, err.Error(), "no compilers")
}

// TestEngine_RunEmptySource pins that an empty file is nobody's spec, without a
// compiler having to be asked about zero bytes.
func TestEngine_RunEmptySource(t *testing.T) {
	t.Parallel()
	eng, err := engine.New()
	require.NoError(t, err)
	res, err := eng.Run(t.Context(), writeSpec(t, ""), engine.RunOptions{})

	require.NoError(t, err, "an empty file is a spec problem, not a Go error")
	require.NotNil(t, res)
	assert.Nil(t, res.Document)
	require.Len(t, res.Diagnostics, 1)
	assert.Equal(t, "engine/unrecognized-format", res.Diagnostics[0].Code)
}

// stubFront answers the two contract questions every stub in this file answers
// the same way: it claims openapi 3.1, recognizes anything as openapi 3.1, and
// takes no options. Embedding it leaves each stub holding only the Compile
// behaviour it exists to model.
type stubFront struct{}

func (stubFront) Formats() []compilers.SourceFormat {
	return []compilers.SourceFormat{{Name: "openapi", Version: "3.1"}}
}

func (stubFront) Detect(context.Context, compilers.Source, compilers.Options) (compilers.Recognition, []ir.Diagnostic, bool) {
	return compilers.Recognition{Format: compilers.SourceFormat{Name: "openapi", Version: "3.1"}}, nil, true
}

func (stubFront) DecodeOptions(compilers.OptionSet) (any, error) { return nil, nil }

func (stubFront) SourceLimit(compilers.Options) int { return 0 }

func (stubFront) SourceTable(sources []compilers.Source, _ compilers.Options) []ir.SourceInfo {
	return tableOf(sources)
}

// tableOf is the table SourceTable gives for sources: each one's path, in order.
func tableOf(sources []compilers.Source) []ir.SourceInfo {
	table := make([]ir.SourceInfo, 0, len(sources))
	for _, src := range sources {
		table = append(table, ir.SourceInfo{Path: src.Path})
	}
	return table
}

// sourcesOf is the table a stub's document carries for sources, as the
// compilers.Compiler contract has it: each read as format and hashed from its
// bytes.
func sourcesOf(format string, sources []compilers.Source) []ir.SourceInfo {
	table := tableOf(sources)
	for i, src := range sources {
		table[i].Format, table[i].Hash = format, ir.SourceHash(src.Data)
	}
	return table
}

// collidingCompiler claims a single fixed format. Two of them registered
// together make the second Register call fail, driving New's error path.
type collidingCompiler struct{ stubFront }

func (collidingCompiler) Compile(context.Context, []compilers.Source, compilers.Options) (*ir.Document, []ir.Diagnostic, error) {
	return nil, nil, nil
}

func TestNew_RegisterError(t *testing.T) {
	t.Parallel()
	eng, err := engine.New(engine.WithCompilers(collidingCompiler{}, collidingCompiler{}))
	require.Error(t, err)
	assert.Nil(t, eng)
	assert.Contains(t, err.Error(), "engine: register compiler 1")
}

// TestNew_NilCompiler passes the nil second so the reported position proves
// the index is the argument's own and not a constant. Reaching the assertions at
// all is the point: a nil compiler must come back as an error the caller can
// handle, not a panic escaping the registry.
func TestNew_NilCompiler(t *testing.T) {
	t.Parallel()
	eng, err := engine.New(engine.WithCompilers(collidingCompiler{}, nil))
	require.Error(t, err)
	assert.Nil(t, eng)
	assert.Contains(t, err.Error(), "engine: register compiler 1")
	assert.Contains(t, err.Error(), "nil compiler")
}

// errCompiler claims openapi 3.1 and always fails Compile, driving Run's
// parse-error branch.
type errCompiler struct{ stubFront }

func (errCompiler) Compile(context.Context, []compilers.Source, compilers.Options) (*ir.Document, []ir.Diagnostic, error) {
	return nil, nil, assert.AnError
}

// TestEngine_RunCompileError pins that a compiler failing its contract fails
// the run with a Go error naming the compile, from a file and from memory.
func TestEngine_RunCompileError(t *testing.T) {
	t.Parallel()
	eng, err := engine.New(engine.WithCompilers(errCompiler{}))
	require.NoError(t, err)

	_, fromFile := eng.Run(t.Context(), writeSpec(t, testspec.OpenAPI31Ping), engine.RunOptions{})
	res, fromMemory := eng.RunMemorySources(t.Context(),
		[]compilers.Source{{Path: "spec.yaml", Data: []byte(testspec.OpenAPI31Ping)}}, engine.RunOptions{})

	require.ErrorIs(t, fromFile, assert.AnError)
	assert.Contains(t, fromFile.Error(), "engine: compile")
	require.ErrorIs(t, fromMemory, assert.AnError)
	assert.Contains(t, fromMemory.Error(), "engine: compile")
	assert.Nil(t, res)
}

// nilDocCompiler claims openapi 3.1 and returns a nil Document with no error,
// reporting what reported holds — a legal outcome that must skip the validate
// pass and surface a nil Document.
//
// It is no substitute for a compiler whose two diagnostic channels disagree: a
// nil Document short-circuits the validate step entirely, so this stub never
// reaches the code that folds the two together. splitDiagCompiler is what
// covers that.
type nilDocCompiler struct {
	stubFront
	reported []ir.Diagnostic
}

func (c nilDocCompiler) Compile(context.Context, []compilers.Source, compilers.Options) (*ir.Document, []ir.Diagnostic, error) {
	return nil, slices.Clone(c.reported), nil
}

func TestEngine_RunNilDocument(t *testing.T) {
	t.Parallel()
	eng, err := engine.New(engine.WithCompilers(nilDocCompiler{
		reported: []ir.Diagnostic{{Severity: ir.SeverityError, Code: "x/none"}},
	}))
	require.NoError(t, err)
	// No pass is disabled, but a nil Document must still short-circuit the passes.
	res, err := eng.Run(t.Context(), writeSpec(t, testspec.OpenAPI31Ping), engine.RunOptions{})
	require.NoError(t, err)
	assert.Nil(t, res.Document)
	assert.True(t, hasDiagCode(res.Diagnostics, "x/none"))
}

// splitDiagCompiler claims openapi 3.1 and lowers to a non-nil Document whose
// stored and returned diagnostics are set independently, so one finding can be
// put on either channel alone.
//
// All three splits the test below builds are conforming compilers: the
// compilers.Compiler contract names the returned slice as what a compiler
// reports through and leaves storing the same values on the document optional.
// The one compiler in the tree happens to do both, which is why nothing else
// here notices when the engine keeps only one of the two lists.
type splitDiagCompiler struct {
	stubFront
	stored, returned []ir.Diagnostic
}

func (c splitDiagCompiler) Compile(_ context.Context, sources []compilers.Source, _ compilers.Options) (*ir.Document, []ir.Diagnostic, error) {
	// A fresh document and fresh slices per call: Run writes the merged list onto
	// the document, so shared ones would carry one run's result into the next.
	return &ir.Document{
		IRVersion:   ir.IRVersion,
		Types:       ir.TypeRegistry{},
		Diagnostics: slices.Clone(c.stored),
		Sources:     sourcesOf("openapi@3.1", sources),
	}, slices.Clone(c.returned), nil
}

// TestEngine_RunKeepsDiagnosticsFromEitherChannel pins that neither diagnostic
// channel is dropped in favour of the other, for each channel layout with and
// without the validate pass.
//
// The returned-only row with validation on, the default, is the worst case and
// the reason the modes are a loop: assigning Document.Diagnostics over the
// returned list would empty the Result the CLI gates its exit code on, so
// enabling validation would remove findings and the tool would exit 0 on a spec
// its compiler had refused outright.
func TestEngine_RunKeepsDiagnosticsFromEitherChannel(t *testing.T) {
	t.Parallel()
	want := ir.Diagnostic{
		Severity: ir.SeverityError,
		Code:     "stub/spec-problem",
		Message:  "the compiler reported this",
	}
	cases := []struct {
		name string
		comp splitDiagCompiler
	}{
		{"mirrored", splitDiagCompiler{stored: []ir.Diagnostic{want}, returned: []ir.Diagnostic{want}}},
		{"returned only", splitDiagCompiler{returned: []ir.Diagnostic{want}}},
		{"stored only", splitDiagCompiler{stored: []ir.Diagnostic{want}}},
	}
	for _, tt := range cases {
		for _, disable := range [][]string{nil, {engine.ValidatePass}} {
			t.Run(fmt.Sprintf("%s/disable=%v", tt.name, disable), func(t *testing.T) {
				t.Parallel()
				eng, err := engine.New(engine.WithCompilers(tt.comp))
				require.NoError(t, err)

				res, err := eng.Run(t.Context(), writeSpec(t, testspec.OpenAPI31Ping),
					engine.RunOptions{DisablePasses: disable})

				require.NoError(t, err)
				require.NotNil(t, res.Document,
					"a non-nil document is the whole point: a nil one skips the fold under test")
				assert.Empty(t, cmp.Diff([]ir.Diagnostic{want}, res.Diagnostics),
					"Result.Diagnostics is what the CLI renders and gates its exit code on")
				assert.Empty(t, cmp.Diff([]ir.Diagnostic{want}, res.Document.Diagnostics),
					"Document.Diagnostics is what the persisted IR JSON carries")
			})
		}
	}
}

// danglingCompiler is a stub that always lowers to a Document containing a
// dangling type reference, so the validate pass — if it runs — reports
// ir/dangling-type-ref. It claims the openapi 3.1 format so a tiny 3.1 spec
// sniffs to it.
type danglingCompiler struct{ stubFront }

func (danglingCompiler) Compile(_ context.Context, sources []compilers.Source, _ compilers.Options) (*ir.Document, []ir.Diagnostic, error) {
	doc := &ir.Document{
		IRVersion: ir.IRVersion,
		Name:      "Dangling",
		Types:     ir.TypeRegistry{},
		Sources:   sourcesOf("openapi@3.1", sources),
		Services: []ir.Service{{
			ID: "service/x",
			Groups: []ir.OperationGroup{{
				Operations: []ir.Operation{{
					ID: "operation/x",
					Errors: []ir.ErrorCase{{
						Payload: &ir.Payload{Contents: []ir.Content{{Type: ir.TypeRef{Target: "type/missing"}}}},
					}},
				}},
			}},
		}},
	}
	return doc, nil, nil
}

func hasDiagCode(diags []ir.Diagnostic, code string) bool {
	return slices.ContainsFunc(diags, func(diagnostic ir.Diagnostic) bool { return diagnostic.Code == code })
}

func TestEngine_ValidateRuns(t *testing.T) {
	t.Parallel()
	// A stub compiler yields a Document with a dangling type ref. The validate
	// pass must surface it when enabled and report nothing when skipped — so
	// removing the passes.Validate call from Run would break this test.
	eng, err := engine.New(engine.WithCompilers(danglingCompiler{}))
	require.NoError(t, err)
	path := writeSpec(t, testspec.OpenAPI31Ping)

	withPass, err := eng.Run(t.Context(), path, engine.RunOptions{})
	require.NoError(t, err)
	assert.True(t, hasDiagCode(withPass.Diagnostics, "ir/dangling-type-ref"),
		"validate pass reports the dangling ref when enabled")

	withoutPass, err := eng.Run(t.Context(), path, engine.RunOptions{DisablePasses: []string{engine.ValidatePass}})
	require.NoError(t, err)
	assert.False(t, hasDiagCode(withoutPass.Diagnostics, "ir/dangling-type-ref"),
		"skipping validation suppresses the diagnostic")
}

// smithyCompiler is a compiler for a format the engine has never heard of. It
// recognizes its own input and names its own options, which is the whole of what
// registering a format takes.
type smithyCompiler struct {
	options compilers.OptionSet
	// reader is the reader its last Compile was handed.
	reader compilers.DocumentReader
}

func (*smithyCompiler) Formats() []compilers.SourceFormat {
	return []compilers.SourceFormat{{Name: "smithy", Version: "2.0"}}
}

func (*smithyCompiler) Detect(_ context.Context, src compilers.Source, _ compilers.Options) (compilers.Recognition, []ir.Diagnostic, bool) {
	if !strings.HasPrefix(string(src.Data), "$version:") {
		return compilers.Recognition{}, nil, false
	}
	return compilers.Recognition{
		Format: compilers.SourceFormat{Name: "smithy", Version: "2.0"},
		Parsed: smithyParse{},
	}, nil, true
}

// smithyParse takes the place of what a compiler parses while recognizing a
// source. Its only job is to be a type of this compiler's own, so a test can
// assert that it reaches this compiler's Compile and no other's.
type smithyParse struct{}

func (s *smithyCompiler) DecodeOptions(set compilers.OptionSet) (any, error) {
	if _, ok := set.Settings["boom"]; ok {
		return nil, errors.New("boom is not an option")
	}
	s.options = set
	return set.Settings["shape"], nil
}

func (*smithyCompiler) SourceLimit(compilers.Options) int { return 0 }

func (*smithyCompiler) SourceTable(sources []compilers.Source, _ compilers.Options) []ir.SourceInfo {
	return tableOf(sources)
}

func (s *smithyCompiler) Compile(_ context.Context, sources []compilers.Source, opts compilers.Options) (*ir.Document, []ir.Diagnostic, error) {
	s.reader = opts.Reader
	name, _ := opts.FormatOptions.(string)
	doc := &ir.Document{IRVersion: ir.IRVersion, Name: name, Types: ir.TypeRegistry{}, Sources: sourcesOf("smithy@2.0", sources)}
	if len(sources) == 1 {
		if _, ok := sources[0].Parsed.(smithyParse); ok {
			doc.Version = "parse-arrived"
		}
	}
	return doc, nil, nil
}

// TestEngine_RunHandsDetectionsParseToCompile pins the engine's half of the
// seam that stops a source being parsed twice: what a compiler made of a
// source while recognizing it arrives on the Source its own Compile is given.
// The compiler records that it arrived, since nothing else about the run can
// show it.
func TestEngine_RunHandsDetectionsParseToCompile(t *testing.T) {
	t.Parallel()
	eng, err := engine.New(engine.WithCompilers(&smithyCompiler{}))
	require.NoError(t, err)
	path := writeNamed(t, "svc.smithy", "$version: \"2.0\"\n")

	res, err := eng.Run(t.Context(), path, engine.RunOptions{DisablePasses: []string{engine.ValidatePass}})

	require.NoError(t, err)
	require.NotNil(t, res.Document)
	assert.Equal(t, "parse-arrived", res.Document.Version,
		"the compile was handed what detection parsed")
}

// TestEngine_RunNewFormatNeedsNoEngineEdit is the acceptance criterion for a
// compiler-owned seam: a format the engine names nowhere is reached by
// registering its compiler and nothing else. Detection, the option vocabulary
// and the version grammar all belong to the compiler, so this file — and every
// other file under engine/ — mentions neither smithy nor its options.
func TestEngine_RunNewFormatNeedsNoEngineEdit(t *testing.T) {
	t.Parallel()
	eng, err := engine.New(engine.WithCompilers(&smithyCompiler{}))
	require.NoError(t, err)

	res, err := eng.Run(t.Context(), writeNamed(t, "model.smithy", "$version: \"2\"\nnamespace demo\n"),
		engine.RunOptions{TextCompilerOptions: map[string]string{"shape": "Widget"}})
	require.NoError(t, err)
	require.NotNil(t, res.Document)
	assert.Equal(t, compilers.SourceFormat{Name: "smithy", Version: "2.0"}, res.Format)
	assert.Equal(t, "Widget", res.Document.Name, "the setting reached the compiler that decoded it")
}

// TestEngine_RunHandsTheCompileAReaderForWhatASettingNames pins the file half
// of the textual channel: a compiler does no I/O of its own, so a file a
// setting names is read in the compile through the reader the engine supplies,
// the one every document beyond the spec is read through.
func TestEngine_RunHandsTheCompileAReaderForWhatASettingNames(t *testing.T) {
	t.Parallel()
	comp := &smithyCompiler{}
	eng, err := engine.New(engine.WithCompilers(comp))
	require.NoError(t, err)
	spec := writeNamed(t, "model.smithy", "$version: \"2\"\n")
	named := writeNamed(t, "shapes.txt", "Widget\n")

	_, err = eng.Run(t.Context(), spec, engine.RunOptions{
		TextCompilerOptions: map[string]string{"shape": named},
	})
	require.NoError(t, err)
	require.NotNil(t, comp.reader, "a compiler must be handed a reader it can use")

	got, err := comp.reader.ReadDocument(t.Context(), compilers.DocumentRequest{Location: comp.options.Settings["shape"]})
	require.NoError(t, err)
	assert.Equal(t, "Widget\n", string(got.Data))
}

// TestEngine_EveryEntryPointRefusesANilContext holds each way into the engine,
// and each file it reads for a caller, to an error where the caller hands it no
// context, rather than a panic where the work first asks it.
func TestEngine_EveryEntryPointRefusesANilContext(t *testing.T) {
	t.Parallel()
	var noContext context.Context
	eng, err := engine.New()
	require.NoError(t, err)
	spec := compilers.Source{Path: writeSpec(t, testspec.OpenAPI31Ping), Data: []byte(testspec.OpenAPI31Ping)}
	for name, call := range map[string]func() (any, error){
		"Run":           func() (any, error) { return eng.Run(noContext, spec.Path, engine.RunOptions{}) },
		"RunMemorySpec": func() (any, error) { return eng.RunMemorySpec(noContext, spec, engine.RunOptions{}) },
		"RunMemorySources": func() (any, error) {
			return eng.RunMemorySources(noContext, []compilers.Source{spec}, engine.RunOptions{})
		},
		"RunDocument": func() (any, error) {
			return eng.RunDocument(noContext, &ir.Document{IRVersion: ir.IRVersion}, engine.RunOptions{})
		},
		"ReadTriage": func() (any, error) { return engine.ReadTriage(noContext, spec.Path) },
		"ReadProject": func() (any, error) {
			configured, _, readErr := engine.ReadProject(noContext, spec.Path)
			return configured, readErr
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, callErr := call()
			require.ErrorContains(t, callErr, "nil context")
			assert.ErrorContains(t, callErr, "engine: ")
			assert.Zero(t, got, "nothing beside the error")
		})
	}
}

// TestEngine_RunRefusesTwoOptionChannelsWhateverTheSource pins that the
// refusal does not wait on detection: a source no compiler recognizes is still
// a run configured two ways.
func TestEngine_RunRefusesTwoOptionChannelsWhateverTheSource(t *testing.T) {
	t.Parallel()
	eng, err := engine.New(engine.WithCompilers(&smithyCompiler{}))
	require.NoError(t, err)

	_, err = eng.Run(t.Context(), writeNamed(t, "notes.txt", "nobody's format\n"), engine.RunOptions{
		TypedCompilerOptions: "programmatic",
		TextCompilerOptions:  map[string]string{"shape": "Widget"},
	})
	require.EqualError(t, err, "engine: set TypedCompilerOptions or TextCompilerOptions, not both")
}

// TestEngine_RunHoldsDetectionToTheCallersByteBudget pins the budget reaching
// detection through the engine: a spec past it is refused as past the budget,
// not reported as a format nothing recognizes. The compile would refuse it in
// the same words, so the format is what shows which one did: detection read
// nothing and so named none.
func TestEngine_RunHoldsDetectionToTheCallersByteBudget(t *testing.T) {
	t.Parallel()
	eng, err := engine.New()
	require.NoError(t, err)
	spec := writeSpec(t, "openapi: 3.1.0\ninfo: {title: T, version: \"1\"}\npaths: {}\n")

	res, err := eng.Run(t.Context(), spec, engine.RunOptions{
		TypedCompilerOptions: openapi.Options{Limits: openapi.Limits{MaxSourceBytes: 8}},
	})

	require.NoError(t, err, "a source past the budget is a spec problem, not a Go error")
	assert.Nil(t, res.Document)
	require.Len(t, res.Diagnostics, 1, "%+v", res.Diagnostics)
	assert.Equal(t, "openapi/budget-exceeded", res.Diagnostics[0].Code)
	assert.Contains(t, res.Diagnostics[0].Message, "past the 8-byte budget")
	assert.Equal(t, compilers.SourceFormat{}, res.Format, "refused before anything read the spec")
}

func TestEngine_RunOptionRefusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		opts    engine.RunOptions
		wantErr string
	}{
		{"both channels", engine.RunOptions{
			TypedCompilerOptions: "programmatic",
			TextCompilerOptions:  map[string]string{"shape": "Widget"},
		}, "engine: set TypedCompilerOptions or TextCompilerOptions, not both"},
		{"undecodable setting", engine.RunOptions{
			TextCompilerOptions: map[string]string{"boom": "yes"},
		}, "options for smithy@2.0: decode: boom is not an option"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			eng, err := engine.New(engine.WithCompilers(&smithyCompiler{}))
			require.NoError(t, err)
			_, err = eng.Run(t.Context(), writeNamed(t, "model.smithy", "$version: \"2\"\n"), tc.opts)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

// TestEngine_RunTextCompilerOptionsReachTheOpenAPICompiler asserts through the
// real compiler what the stubs assert through the seam: the same document
// compiles differently under a setting no engine code understands.
func TestEngine_RunTextCompilerOptionsReachTheOpenAPICompiler(t *testing.T) {
	t.Parallel()
	eng, err := engine.New()
	require.NoError(t, err)
	spec := writeSpec(t, `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /a/b:
    get: {operationId: ab, tags: [zoo], responses: {"200": {description: ok}}}
`)

	byTag, err := eng.Run(t.Context(), spec, engine.RunOptions{})
	require.NoError(t, err)
	byPath, err := eng.Run(t.Context(), spec, engine.RunOptions{
		TextCompilerOptions: map[string]string{"grouping": "path-prefix"},
	})
	require.NoError(t, err)

	assert.Equal(t, "zoo", byTag.Document.Services[0].Groups[0].Name.Source)
	assert.Equal(t, "a", byPath.Document.Services[0].Groups[0].Name.Source)
}

// TestEngine_RunNamesWhatItCanCompile pins that a source the engine will not
// take is told what it would have taken. Naming the failure without naming the
// alternative leaves the next step to guesswork, and this is the whole of what
// separates "morphic cannot read your file" from "morphic reads OpenAPI 3.x".
func TestEngine_RunNamesWhatItCanCompile(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, spec string }{
		{"unrecognized", "hello: world\n"},
		{"recognized but unserved", "swagger: \"2.0\"\ninfo: {}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			eng, err := engine.New()
			require.NoError(t, err)

			res, err := eng.Run(t.Context(), writeSpec(t, tt.spec), engine.RunOptions{})

			require.NoError(t, err)
			require.Len(t, res.Diagnostics, 1)
			for _, format := range []string{"openapi@3.0", "openapi@3.1", "openapi@3.2"} {
				assert.Contains(t, res.Diagnostics[0].Message, format,
					"the refusal must name the formats this build serves")
			}
		})
	}
}

// TestEngine_RunOnAnUnbuiltEngine pins that an Engine which never went through a
// constructor reports the caller's mistake instead of crashing on the nil
// registry it carries. Run reserves its Go error for programmer errors and this
// is one; a panic out of a library is not a report, and the caller cannot tell
// it from a bug in the compiler it was calling.
func TestEngine_RunOnAnUnbuiltEngine(t *testing.T) {
	t.Parallel()
	spec := writeSpec(t, testspec.OpenAPI31Ping)
	tests := []struct {
		name string
		eng  *engine.Engine
	}{
		{"zero value", &engine.Engine{}},
		{"nil receiver", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			res, err := tt.eng.Run(t.Context(), spec, engine.RunOptions{})

			require.Error(t, err, "an unbuilt engine must not panic")
			assert.Nil(t, res)
			assert.Contains(t, err.Error(), "uninitialized")
		})
	}
}

// TestEngine_RunDiagnosticsAreOneLineEach pins the rendering contract of
// docs/cli.md#diagnostics, one diagnostic per line, across the ways a source can fail.
//
// A message carrying a newline splits one report into several, and every line
// after the first has no severity, code or location: a reader takes it for
// another finding, a wrapper parsing stderr for a malformed one. Both libraries
// reported through here write multi-line errors, so the inputs reach the
// detection, parse, overlay and validation paths, where one gets embedded.
func TestEngine_RunDiagnosticsAreOneLineEach(t *testing.T) {
	t.Parallel()
	const okSpec = "openapi: 3.1.0\ninfo: {title: T, version: \"1\"}\npaths: {}\n"
	tests := []struct {
		name, spec string
		// withOverlay applies an overlay that fails validation on two counts,
		// which is the input that made the overlay reporter write two lines.
		withOverlay bool
	}{
		{"unparseable", "openapi: 3.1.0\ninfo: [unterminated\n", false},
		{"unrecognized", "hello: world\n", false},
		{"unsupported version", "openapi: 4.0.0\ninfo: {title: T, version: \"1\"}\npaths: {}\n", false},
		{"invalid overlay", okSpec, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			spec := filepath.Join(dir, "spec.yaml")
			require.NoError(t, os.WriteFile(spec, []byte(tt.spec), 0o600))
			var settings map[string]string
			if tt.withOverlay {
				overlay := filepath.Join(dir, "overlay.yaml")
				require.NoError(t, os.WriteFile(overlay,
					[]byte("overlay: 1.0.0\ninfo: {title: O}\nactions: []\n"), 0o600))
				settings = map[string]string{"overlay": overlay}
			}
			eng, err := engine.New()
			require.NoError(t, err)

			res, err := eng.Run(t.Context(), spec, engine.RunOptions{TextCompilerOptions: settings})

			require.NoError(t, err)
			require.NotNil(t, res)
			require.NotEmpty(t, res.Diagnostics, "the case must produce a diagnostic to be worth checking")
			for _, diagnostic := range res.Diagnostics {
				assert.NotContains(t, diagnostic.Message, "\n",
					"one diagnostic is one line: %s / %s", diagnostic.Code, diagnostic.Message)
			}
		})
	}
}

// TestEngine_RunReadsAVersionKeyPastTheSniffCap drives the whole pipeline over
// the shape that motivated the detection change: a JSON document whose version
// key sits behind an object too large to read on the fast path. Nothing else
// reaches that path from the outside — the largest spec in the corpus is a few
// kilobytes — so without this the scan ships covered only by tests that call
// detection directly, and a break between Detect and a compiled document would
// have nothing to fail.
func TestEngine_RunReadsAVersionKeyPastTheSniffCap(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString(`{"info":{"title":"T","version":"1"},"paths":{},"components":{"schemas":{`)
	for i := 0; b.Len() <= 64<<10; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `"S%d":{"type":"object","description":"a schema"}`, i)
	}
	b.WriteString(`}},"openapi":"3.1.0"}`)
	require.Greater(t, b.Len(), 64<<10, "the version key must sit past the cap to test it")

	eng, err := engine.New()
	require.NoError(t, err)
	res, err := eng.Run(t.Context(), writeNamed(t, "spec3.json", b.String()), engine.RunOptions{})
	require.NoError(t, err)
	assert.Equal(t, compilers.SourceFormat{Name: "openapi", Version: "3.1"}, res.Format)
	require.NotNil(t, res.Document, "a document that declares its version last still compiles")
}

// throwawayCompiler is a second compiler as a new format's author first writes
// one: it claims the spec and lowers it to whatever document shape says.
type throwawayCompiler struct {
	stubFront
	shape func(doc *ir.Document)
}

func (c throwawayCompiler) Compile(_ context.Context, sources []compilers.Source, _ compilers.Options) (*ir.Document, []ir.Diagnostic, error) {
	doc := &ir.Document{
		IRVersion: ir.IRVersion,
		Name:      "Throwaway",
		Services:  []ir.Service{{ID: "service/x/0", Name: ir.Naming{Source: "svc", Canonical: "svc"}}},
		Sources:   sourcesOf("openapi@3.1", sources),
	}
	c.shape(doc)
	if doc.Sources == nil && doc.Services == nil {
		return nil, nil, nil // a refusal that says nothing
	}
	return doc, nil, nil
}

// TestEngine_RunHoldsAThrowawayCompilerToItsContract registers a compiler
// through New whose output breaks one duty at a time, and requires each
// breach to come out named: a Go error wrapping compilers.ErrContract for what
// relates the document to its input, and an irverify violation for what the
// document holds whatever produced it. It is what shows Run compiles through
// compilers.Detection.Compile rather than around it.
func TestEngine_RunHoldsAThrowawayCompilerToItsContract(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		shape     func(*ir.Document)
		violation string
	}{
		{"a document naming no source", func(document *ir.Document) { document.Sources = nil }, ""},
		{"a source read as no format", func(document *ir.Document) { document.Sources[0].Format = "" }, ""},
		{"a source hashed from nothing", func(document *ir.Document) { document.Sources[0].Hash = "" }, ""},
		{"a refusal saying nothing", func(document *ir.Document) { document.Sources, document.Services = nil, nil }, ""},
		{"a document with no service", func(document *ir.Document) { document.Services = nil }, "ir/services-absent"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			eng, err := engine.New(engine.WithCompilers(throwawayCompiler{shape: tc.shape}))
			require.NoError(t, err)

			res, err := eng.Run(t.Context(), writeSpec(t, testspec.OpenAPI31Ping),
				engine.RunOptions{DisablePasses: []string{engine.ValidatePass}})

			if tc.violation == "" {
				require.ErrorIs(t, err, compilers.ErrContract)
				assert.Nil(t, res)
				return
			}
			require.NoError(t, err)
			vs := irverify.Verify(res.Document)
			codes := make([]string, 0, len(vs))
			for _, violation := range vs {
				codes = append(codes, violation.Code)
			}
			assert.Contains(t, codes, tc.violation)
		})
	}
}

// TestEngine_RunASpecNoOneCanLocateIsAGoError fails to place the spec's path,
// as where the working directory cannot be named: what its references name
// would be read against nothing, so the run is refused before anything
// compiles.
func TestEngine_RunASpecNoOneCanLocateIsAGoError(t *testing.T) {
	t.Parallel()
	boom := errors.New("no working directory")
	eng, counter := cachedEngine(t, newMemoryCache(), "b1")
	engine.FailLocate(eng, boom)
	spec := writeSpec(t, testspec.OpenAPI31Ping)

	_, err := eng.Run(t.Context(), spec, engine.RunOptions{})

	require.ErrorIs(t, err, boom)
	assert.ErrorContains(t, err, "engine: locate spec")
	assert.Zero(t, counter.compiles.Load())
}

// TestEngine_RunReadsAFileAlikeThroughALinkToItsDirectory pins that a file is
// one document however a reference spells its directory: the spec and the
// file beside it, named by absolute paths through a link to their directory,
// are the spec itself and the file a relative path names, from a schema and
// from a parameter, so the spec is never read twice, the file is read once and
// declares its identifier once, whether the spec is named through the link or
// not, from either directory. The default refuses only the absolute path
// naming another document.
func TestEngine_RunReadsAFileAlikeThroughALinkToItsDirectory(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	api := filepath.Join(dir, "api")
	require.NoError(t, os.Mkdir(api, 0o755))
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(api, link))
	require.NoError(t, os.WriteFile(filepath.Join(api, "common.yaml"), []byte(
		"components:\n  schemas:\n    A: {type: integer}\n    U: {$id: 'urn:x:u', type: boolean}\n"+
			"  parameters:\n    P: {name: p, in: query, schema: {type: integer}}\n"+
			"    Q: {name: q, in: query, schema: {type: integer}}\n"),
		0o644))
	require.NoError(t, os.WriteFile(filepath.Join(api, "spec.yaml"), []byte(`openapi: 3.1.0
info: {title: t, version: "1"}
paths:
  /x:
    get:
      parameters:
        - {$ref: 'common.yaml#/components/parameters/P'}
        - {$ref: '`+link+`/common.yaml#/components/parameters/Q'}
        - {$ref: '`+link+`/spec.yaml#/components/parameters/Own'}
      responses: {"200": {description: ok}}
components:
  parameters:
    Own: {name: own, in: query, schema: {type: string}}
  schemas:
    T: {type: string}
    Rel: {$ref: 'common.yaml#/components/schemas/A'}
    Linked: {$ref: '`+link+`/common.yaml#/components/schemas/A'}
    Self: {$ref: '`+link+`/spec.yaml#/components/schemas/T'}
    ByID: {$ref: 'urn:x:u'}
`), 0o644))
	eng, err := engine.New()
	require.NoError(t, err)
	namings := []struct{ cwd, path string }{
		{api, "spec.yaml"}, {link, "spec.yaml"}, {dir, filepath.Join("api", "spec.yaml")},
		{t.TempDir(), filepath.Join(api, "spec.yaml")}, {t.TempDir(), filepath.Join(link, "spec.yaml")},
	}

	for _, allow := range []string{"true", "false"} {
		opts := engine.RunOptions{TextCompilerOptions: map[string]string{"allow-external-refs": allow}}
		var first *ir.Document
		for _, n := range namings {
			t.Chdir(n.cwd)
			res, err := eng.Run(t.Context(), n.path, opts)
			require.NoError(t, err)
			require.NotNil(t, res.Document)
			for i := range res.Document.Sources {
				res.Document.Sources[i].Path = ""
			}
			if first == nil {
				first = res.Document
				continue
			}
			assert.Empty(t, cmp.Diff(first, res.Document), "allowed: %s; %s from %s", allow, n.path, n.cwd)
		}
		var unresolved []string
		for _, diagnostic := range first.Diagnostics {
			assert.NotEqual(t, "pass/name-collision", diagnostic.Code, "the spec is read once: %s", diagnostic.Message)
			if diagnostic.Code == "openapi/unresolved-ref" {
				unresolved = append(unresolved, string(diagnostic.Provenance.Pointer))
			}
		}
		if allow == "true" {
			assert.Len(t, first.Sources, 2, "the spec and the file beside it, each once")
			assert.Empty(t, unresolved, "every reference resolves")
			continue
		}
		assert.Equal(t, []string{"/paths/~1x/get/parameters/1", "/components/schemas/Linked"}, unresolved,
			"the default refuses an absolute path naming another document, and no other")
	}
}

// splitAcrossFiles writes, under dir, a spec whose references name the files
// beside it every way a reference can spell a file: relatively and by an
// absolute path, percent-encoded, as a file whose name holds a colon, by a
// file URI, out of the spec's directory, and back into the spec itself by its
// path and by its file URI, from a schema, which the compiler binds, and from
// a parameter, which the parser's resolver follows. It returns the spec's
// path.
func splitAcrossFiles(t *testing.T, dir string) string {
	t.Helper()
	api, shared := filepath.Join(dir, "api"), filepath.Join(dir, "shared")
	for name, body := range map[string]string{
		filepath.Join(api, "common.yaml"): "components:\n  schemas:\n    A: {type: object, properties: {a: {type: string}}}\n" +
			"  parameters:\n    P: {name: p, in: query, schema: {$ref: '#/components/schemas/A'}}\n",
		filepath.Join(api, "sub", "my file.yaml"): "X: {type: integer}\nQ: {name: q, in: query, schema: {type: integer}}\n",
		filepath.Join(api, "file:x.yaml"):         "F: {type: boolean}\nR: {name: r, in: query, schema: {type: boolean}}\n",
		filepath.Join(api, "uri.yaml"):            "U: {type: number}\nV: {name: v, in: query, schema: {type: number}}\n",
		filepath.Join(shared, "abs.yaml"):         "B: {type: string, format: date}\n",
	} {
		require.NoError(t, os.MkdirAll(filepath.Dir(name), 0o755))
		require.NoError(t, os.WriteFile(name, []byte(body), 0o644))
	}
	spec := filepath.Join(api, "spec.yaml")
	require.NoError(t, os.WriteFile(spec, []byte(`openapi: 3.1.0
info: {title: t, version: "1"}
paths:
  /x:
    get:
      parameters:
        - {$ref: 'common.yaml#/components/parameters/P'}
        - {$ref: '`+api+`/sub/../common.yaml#/components/parameters/P'}
        - {$ref: 'sub/my%20file.yaml#/Q'}
        - {$ref: './file:x.yaml#/R'}
        - {$ref: 'file://`+filepath.ToSlash(api)+`/uri.yaml#/V'}
        - {$ref: 'file://`+filepath.ToSlash(spec)+`#/components/parameters/Own'}
      responses: {"200": {description: ok}}
components:
  parameters:
    Own: {name: own, in: query, schema: {type: string}}
  schemas:
    T: {type: string}
    Rel: {$ref: 'common.yaml#/components/schemas/A'}
    Abs: {$ref: '`+api+`/common.yaml#/components/schemas/A'}
    URI: {$ref: 'file://`+filepath.ToSlash(api)+`/uri.yaml#/U'}
    Path: {$ref: 'uri.yaml#/U'}
    Encoded: {$ref: 'sub/my%20file.yaml#/X'}
    Colon: {$ref: './file:x.yaml#/F'}
    Self: {$ref: '`+spec+`#/components/schemas/T'}
    SelfURI: {$ref: 'file://`+filepath.ToSlash(spec)+`#/components/schemas/T'}
    Out: {$ref: '../shared/abs.yaml#/B'}
    OutAbs: {$ref: '`+shared+`/abs.yaml#/B'}
`), 0o644))
	return spec
}

// TestEngine_RunReadsASpecAlikeHoweverItIsNamed pins that what a spec's
// references name, and so every ID and finding its documents lower to, depends
// on where the spec lies and on no spelling of it: named relatively from its
// directory or from above, by an absolute path, from a working directory
// reached through a symbolic link, through the link by an absolute path, each
// file its references name spelled every way a reference can spell it. Only the
// paths Document.Sources records follow how the spec was named. External
// references are allowed or not. Not parallel: it changes directory.
func TestEngine_RunReadsASpecAlikeHoweverItIsNamed(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	spec := splitAcrossFiles(t, dir)
	api := filepath.Dir(spec)
	link := filepath.Join(t.TempDir(), "link")
	require.NoError(t, os.Symlink(api, link))
	eng, err := engine.New()
	require.NoError(t, err)
	namings := []struct{ cwd, path string }{
		{api, "spec.yaml"}, {dir, filepath.Join("api", "spec.yaml")}, {t.TempDir(), spec},
		{link, "spec.yaml"}, {t.TempDir(), filepath.Join(link, "spec.yaml")},
	}

	for _, allow := range []string{"true", "false"} {
		opts := engine.RunOptions{TextCompilerOptions: map[string]string{"allow-external-refs": allow}}
		var first *ir.Document
		for _, n := range namings {
			t.Chdir(n.cwd)
			res, err := eng.Run(t.Context(), n.path, opts)
			require.NoError(t, err)
			require.NotNil(t, res.Document)
			assert.Equal(t, n.path, res.Document.Sources[0].Path, "the spec as it was named")
			for i := range res.Document.Sources {
				res.Document.Sources[i].Path = ""
			}
			if first == nil {
				first = res.Document
				continue
			}
			assert.Empty(t, cmp.Diff(first, res.Document), "allowed: %s; %s from %s", allow, n.path, n.cwd)
		}
		var unresolved []string
		for _, diagnostic := range first.Diagnostics {
			if diagnostic.Code == "openapi/unresolved-ref" {
				unresolved = append(unresolved, string(diagnostic.Provenance.Pointer))
			}
		}
		if allow == "true" {
			assert.Len(t, first.Sources, 6, "the spec and the five files beside it, each once")
			assert.Empty(t, unresolved, "every reference resolves")
			continue
		}
		assert.Equal(t, []string{"/paths/~1x/get/parameters/1", "/paths/~1x/get/parameters/4",
			"/components/schemas/Abs", "/components/schemas/Out", "/components/schemas/OutAbs",
			"/components/schemas/URI"}, unresolved,
			"the default refuses an absolute path naming another document, a file URI, and a file outside")
	}
}
