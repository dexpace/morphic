// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package main

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/internal/testspec"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

func writeFile(t *testing.T, name, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(path, []byte(contents), 0o644))
	return path
}

func TestRun_ParseWritesIRToFile(t *testing.T) {
	t.Parallel()
	spec := writeFile(t, "spec.yaml", testspec.Tiny)
	out := filepath.Join(t.TempDir(), "ir.json")
	var stdout, stderr bytes.Buffer

	code := run(t.Context(), []string{"compile", spec, "-o", out}, &stdout, &stderr)

	require.Equal(t, 0, code, "stderr: %s", stderr.String())
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	var doc ir.Document
	require.NoError(t, json.Unmarshal(raw, &doc))
	assert.Equal(t, "Tiny", doc.Name)
	assert.True(t, bytes.HasSuffix(raw, []byte("\n")))
}

// TestRun_SpecProblemsExitOne covers the classes of bad spec the pipeline
// rejects before a compiler ever runs. Each is a problem with the file the user
// named, so each is exit 1 with a coded diagnostic, as a bad `$ref` inside an
// accepted spec already is, located at that file although no document names it.
//
// Exit 2 is reserved for CLI misuse and failed I/O, so a CI wrapper can tell
// "your spec is broken" from "you invoked morphic wrong".
func TestRun_SpecProblemsExitOne(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, contents, code string
	}{
		{"unrecognized format", "hello: world\n", "engine/unrecognized-format"},
		{"swagger 2.0", "swagger: \"2.0\"\n", "engine/no-compiler-for-format"},
		{"undecodable source", "openapi: 3.1.0\ninfo: [unterminated\n", "openapi/undecodable-source"},
		{"no compiler for version", "openapi: 4.0.0\ninfo: {title: T, version: \"1\"}\npaths: {}\n",
			"engine/no-compiler-for-format"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			spec := writeFile(t, "spec.yaml", tt.contents)
			var stdout, stderr bytes.Buffer

			code := run(t.Context(), []string{"compile", spec}, &stdout, &stderr)

			assert.Equal(t, 1, code, "stderr: %s", stderr.String())
			assert.Contains(t, stderr.String(), tt.code+" "+spec+": ",
				"the bare path: the finding is about the file as a whole")
			assert.Empty(t, stdout.String(), "no IR JSON for a spec that produced no document")
			assert.NotContains(t, stderr.String(), "Try ",
				"a bad spec is not a misuse of the CLI, so no pointer to help")

			stdout.Reset()
			stderr.Reset()
			assert.Equal(t, 1, run(t.Context(), []string{"compile", spec, "--fail-on", "none"}, &stdout, &stderr),
				"--fail-on none still fails a spec that lowered to no document")
		})
	}
}

func TestRun_DiagnosticsGateExitCode(t *testing.T) {
	t.Parallel()
	spec := writeFile(t, "warn.yaml", warnSpec)
	var stdout, stderr bytes.Buffer
	require.Equal(t, 0, run(t.Context(), []string{"compile", spec}, &stdout, &stderr),
		"info diagnostics must not fail the default gate")
	assert.Contains(t, stderr.String(), "openapi/validation-only-keyword")
}

func TestRun_UsageErrors(t *testing.T) {
	t.Parallel()

	spec := writeFile(t, "spec.yaml", testspec.Tiny)
	tests := []struct {
		name   string
		args   []string
		reason string
		help   string // the command the hint points at
	}{
		{"unknown command", []string{"bogus"}, `unknown command "bogus"`, "morphic"},
		{"help of unknown command", []string{"help", "bogus"}, `unknown command "bogus"`, "morphic"},
		{"help with extra args", []string{"help", "compile", "extra"}, "help accepts at most one command", "morphic"},
		{"unknown flag", []string{"compile", spec, "--bogus"}, "unknown flag: --bogus", "morphic compile"},
		{"single-dash long flag", []string{"compile", spec, "-fail-on=error"},
			`long flags take two dashes: write "--fail-on=error", not "-fail-on=error"`, "morphic compile"},
		{"flag without its value", []string{"compile", spec, "--fail-on"},
			"flag needs an argument: --fail-on", "morphic compile"},
		{"no spec file", []string{"compile"}, "compile requires exactly one spec file", "morphic compile"},
		{"two spec files", []string{"compile", spec, spec}, "compile requires exactly one spec file", "morphic compile"},
		{"bad fail-on", []string{"compile", spec, "--fail-on", "hint"},
			`invalid argument "hint" for "--fail-on" flag: engine: fail-on "hint" (known: error, warning, info, none)`,
			"morphic compile"},
		{"empty fail-on", []string{"compile", spec, "--fail-on="},
			`invalid argument "" for "--fail-on" flag`, "morphic compile"},
		{"explain with output", []string{"compile", spec, "--explain", "", "-o", "ir.json"},
			"--explain writes no document, so --output has nothing to write", "morphic compile"},
		{"repeated option", []string{"compile", spec, "--compiler-option", "a=1", "--compiler-option", "a=2"},
			`option "a" set more than once`, "morphic compile"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer

			assert.Equal(t, 2, run(t.Context(), tt.args, &stdout, &stderr))
			assert.Empty(t, stdout.String(), "usage errors must never write to stdout")
			assert.Contains(t, stderr.String(), tt.reason)
			assert.Contains(t, stderr.String(), `Try "`+tt.help+` --help" for usage.`,
				"a misuse must point at the help of the command that was misused")
			assert.Equal(t, 1, strings.Count(stderr.String(), "Try "),
				"exactly one pointer to help per misuse, got:\n%s", stderr.String())
		})
	}
}

// TestRun_ExplainWithOutputWritesNothing pins what the refusal protects: the
// request is rejected before any work, so the destination is neither created nor
// replaced, where it was once accepted and quietly ignored.
func TestRun_ExplainWithOutputWritesNothing(t *testing.T) {
	t.Parallel()

	spec := writeFile(t, "spec.yaml", testspec.Tiny)
	out := filepath.Join(t.TempDir(), "ir.json")
	var stdout, stderr bytes.Buffer

	code := run(t.Context(), []string{"compile", spec, "--explain", "", "--output", out}, &stdout, &stderr)

	assert.Equal(t, 2, code)
	assert.Empty(t, stdout.String())
	assert.NoFileExists(t, out)

	// An empty --output is the default, not a destination, so it does not conflict.
	stdout.Reset()
	stderr.Reset()
	code = run(t.Context(), []string{"compile", spec, "--explain", "", "--output", ""}, &stdout, &stderr)
	assert.Equal(t, 0, code, "stderr: %s", stderr.String())
}

// groupingSpec tags its one operation "zoo" while its path starts with "a", so
// the two grouping strategies name the group differently and the assertion below
// cannot pass by accident.
const groupingSpec = `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /a/b:
    get:
      operationId: ab
      tags: [zoo]
      responses: {"200": {description: ok}}
`

// TestRun_CompilerOptionReachesTheCompiler asserts from the CLI what the Go API
// could already do: a compiler option the user set changes the document. The
// control run pins that the difference is the flag and not the spec.
func TestRun_CompilerOptionReachesTheCompiler(t *testing.T) {
	t.Parallel()
	spec := writeFile(t, "spec.yaml", groupingSpec)

	assert.Equal(t, "zoo", groupNameOf(t, spec), "the default groups by tag")
	assert.Equal(t, "a", groupNameOf(t, spec, "--compiler-option", "grouping=path-prefix"),
		"the compiler option must reach the compiler")
}

// groupNameOf compiles spec with args and returns its first operation group's
// source name.
func groupNameOf(t *testing.T, spec string, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(t.Context(), append([]string{"compile", spec}, args...), &stdout, &stderr)
	require.Equal(t, 0, code, "stderr: %s", stderr.String())

	var doc ir.Document
	require.NoError(t, json.Unmarshal(stdout.Bytes(), &doc))
	require.Len(t, doc.Services, 1)
	require.NotEmpty(t, doc.Services[0].Groups)
	return doc.Services[0].Groups[0].Name.Source
}

// TestRun_OverlayOptionReachesTheCompiler covers the option whose value is a
// file. A compiler reads no files of its own, so the whole chain has to work for
// this to compile anything: the CLI collects the path, the engine loads it, and
// the compiler decodes the bytes into its own overlay type.
func TestRun_OverlayOptionReachesTheCompiler(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	spec := filepath.Join(dir, "spec.yaml")
	require.NoError(t, os.WriteFile(spec, []byte(testspec.Tiny), 0o644))
	overlay := filepath.Join(dir, "patch.yaml")
	require.NoError(t, os.WriteFile(overlay, []byte(`overlay: 1.0.0
info: {title: Patch, version: "1"}
actions:
  - target: $.info
    update: {title: Patched}
`), 0o644))

	var stdout, stderr bytes.Buffer
	code := run(t.Context(), []string{"compile", spec, "--compiler-option", "overlay=" + overlay}, &stdout, &stderr)
	require.Equal(t, 0, code, "stderr: %s", stderr.String())

	var doc ir.Document
	require.NoError(t, json.Unmarshal(stdout.Bytes(), &doc))
	assert.Equal(t, "Patched", doc.Name, "the overlay must have been applied")
	assert.Len(t, doc.Sources, 2, "an applied overlay is a second source")
}

// TestRun_BudgetOptionReachesTheCompiler pins a budget set as text: a byte
// budget below the spec's size refuses it with the compiler's own diagnostic,
// and a negative one compiles it as no budget at all does.
func TestRun_BudgetOptionReachesTheCompiler(t *testing.T) {
	t.Parallel()
	spec := writeFile(t, "spec.yaml", testspec.Tiny)

	var stdout, stderr bytes.Buffer
	code := run(t.Context(), []string{"validate", spec, "--compiler-option", "max-source-bytes=8"}, &stdout, &stderr)
	assert.Equal(t, 1, code)
	assert.Contains(t, stderr.String(), "openapi/budget-exceeded")
	assert.Contains(t, stderr.String(), "past the 8-byte budget")

	stdout.Reset()
	stderr.Reset()
	code = run(t.Context(), []string{"validate", spec, "--compiler-option", "max-source-bytes=-1"}, &stdout, &stderr)
	assert.Equal(t, 0, code, "stderr: %s", stderr.String())
}

func TestRun_BadCompilerOptionIsRefused(t *testing.T) {
	t.Parallel()
	spec := writeFile(t, "spec.yaml", testspec.Tiny)
	tests := []struct {
		name, arg, wantErr string
	}{
		{"malformed pair", "grouping", "want key=value"},
		{"unknown name", "gruoping=tags", `unknown option "gruoping"`},
		{"unusable value", "grouping=alphabetical", `want "tags", "path-prefix" or "extension"`},
		// A fourth class: the pair is well-formed and the name is known, and
		// the value is still unusable. Read as "no overlay" it would exit 0
		// having applied none, which is the one outcome --compiler-option
		// exists to rule out.
		{"empty value", "overlay=", `"overlay": want a file path`},
		{"non-integer budget", "max-source-bytes=lots", `"max-source-bytes": want an integer`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), []string{"compile", spec, "--compiler-option", tc.arg}, &stdout, &stderr)
			assert.Equal(t, 2, code)
			assert.Contains(t, stderr.String(), tc.wantErr)
			assert.Empty(t, stdout.String(), "a refused option must write no document")
		})
	}
}

// unsortedSpec declares its schemas out of alphabetical order and its paths in
// an order of their own, so a document compiled from it exercises both halves
// of the determinism invariant: maps emitted in sorted-key order and slices in
// source order.
const unsortedSpec = `openapi: 3.1.0
info: {title: Ordered, version: "1"}
paths:
  /zebra:
    get: {operationId: getZebra, responses: {"200": {description: ok}}}
  /apple:
    get: {operationId: getApple, responses: {"200": {description: ok}}}
components:
  schemas:
    Zeta: {type: object, properties: {b: {type: string}, a: {type: integer}}}
    Alpha: {type: string}
    Mid: {type: array, items: {type: string}}
`

// compileToFile runs compile over spec with the given extra flags and returns
// the bytes -o wrote.
func compileToFile(t *testing.T, spec string, flags ...string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), "ir.json")
	args := append([]string{"compile", spec, "-o", out}, flags...)
	var stdout, stderr bytes.Buffer

	require.Equal(t, 0, run(t.Context(), args, &stdout, &stderr), "stderr: %s", stderr.String())

	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	return raw
}

// TestRun_FileOutputIsCompact pins the artifact format: -o writes compact JSON,
// which is one line and a trailing newline, since a raw newline cannot appear
// inside a JSON string.
func TestRun_FileOutputIsCompact(t *testing.T) {
	t.Parallel()
	spec := writeFile(t, "spec.yaml", testspec.Tiny)

	raw := compileToFile(t, spec)

	assert.Equal(t, 1, bytes.Count(raw, []byte("\n")),
		"compact JSON is one line plus its trailing newline, got:\n%s", raw)
	var doc ir.Document
	require.NoError(t, json.Unmarshal(raw, &doc))
	assert.Equal(t, "Tiny", doc.Name)
}

// TestRun_PrettyRestoresIndentedFile pins the escape hatch, and pins it against
// the bytes that were there before rather than against "looks indented": -o
// --pretty must write exactly what stdout writes, which is the format -o itself
// used to write.
func TestRun_PrettyRestoresIndentedFile(t *testing.T) {
	t.Parallel()
	spec := writeFile(t, "spec.yaml", testspec.Tiny)

	raw := compileToFile(t, spec, "--pretty")

	var stdout, stderr bytes.Buffer
	require.Equal(t, 0, run(t.Context(), []string{"compile", spec}, &stdout, &stderr), "stderr: %s", stderr.String())
	assert.Empty(t, cmp.Diff(stdout.String(), string(raw)),
		"--pretty must write the bytes stdout gets")
}

// TestRun_StdoutIsTheGoldenEncoding pins output.Indented's claim against an
// encoder it does not share: what compile prints is byte for byte what
// irtest.WriteGolden writes for the same document, indentation and trailing
// newline included, once the irVersion line a golden leaves out is taken from
// it. Comparing --pretty with stdout cannot show this, since both go through
// the engine's writer.
func TestRun_StdoutIsTheGoldenEncoding(t *testing.T) {
	t.Parallel()
	spec := writeFile(t, "spec.yaml", unsortedSpec)

	var stdout, stderr bytes.Buffer
	require.Equal(t, 0, run(t.Context(), []string{"compile", spec}, &stdout, &stderr), "stderr: %s", stderr.String())

	res, _, err := runPipeline(context.Background(), spec, specOptions{}, nil, io.Discard)
	require.NoError(t, err)
	require.NotNil(t, res, "the pipeline must produce a document")
	golden := filepath.Join(t.TempDir(), "doc.golden.json")
	require.NoError(t, irtest.WriteGolden(golden, res.Document))
	want, err := os.ReadFile(golden)
	require.NoError(t, err)

	stamp := fmt.Sprintf("  %q: %q,\n", "irVersion", ir.IRVersion)
	got := stdout.String()
	require.True(t, strings.HasPrefix(got, "{\n"+stamp), "the stamp opens what compile prints: %s", got)
	assert.Equal(t, 1, strings.Count(got, stamp), "compile prints the stamp once")
	assert.Empty(t, cmp.Diff(string(want), strings.Replace(got, stamp, "", 1)),
		"stdout must be the golden encoding with the stamp")
}

// TestRun_CompactOutputKeepsDocumentOrder is the determinism check the format
// change has to survive: compacting the indented artifact must reproduce the
// compact one byte for byte. Whitespace removal cannot reorder anything, so the
// two agreeing means the encoder emitted the same map keys in the same sorted
// order and the same slices in the same source order as the marshaller it
// replaced. Compiling twice pins that a second run agrees with the first.
func TestRun_CompactOutputKeepsDocumentOrder(t *testing.T) {
	t.Parallel()
	spec := writeFile(t, "spec.yaml", unsortedSpec)

	compact := compileToFile(t, spec)
	pretty := compileToFile(t, spec, "--pretty")

	flattened := jsontext.Value(pretty).Clone()
	require.NoError(t, flattened.Compact())
	assert.Empty(t, cmp.Diff(flattened.String()+"\n", string(compact)),
		"compacting the indented artifact must reproduce the compact one exactly")

	assert.Empty(t, cmp.Diff(string(compact), string(compileToFile(t, spec))),
		"two runs over one spec must write the same bytes")

	// The assertion above is only worth something if the spec really does force
	// a reordering, so confirm the emitted key order is not the declared one.
	assert.Less(t, bytes.Index(compact, []byte("Alpha")), bytes.Index(compact, []byte("Zeta")),
		"schemas must be emitted in sorted-key order, not declaration order")
}

// TestSpecOptions_DisabledPasses pins that --skip-validate adds validate to
// whatever --disable-pass named, and that names reach the engine as typed.
func TestSpecOptions_DisabledPasses(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		opts specOptions
		want []string
	}{
		{"neither flag", specOptions{}, nil},
		{"--skip-validate", specOptions{skipValidate: true}, []string{"validate"}},
		{"--disable-pass validate", specOptions{disable: passFlag{"validate"}}, []string{"validate"}},
		{"both", specOptions{skipValidate: true, disable: passFlag{"validate"}},
			[]string{"validate", "validate"}},
		{"another name with --skip-validate", specOptions{skipValidate: true, disable: passFlag{"Nope"}},
			[]string{"Nope", "validate"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, cmp.Diff(tt.want, tt.opts.disabledPasses()))
		})
	}
}

// findingCompiler lowers every spec to a bare document with a finding.
type findingCompiler struct{ nilDocCompiler }

func (findingCompiler) Compile(_ context.Context, sources []compilers.Source, _ compilers.Options) (*ir.Document, []ir.Diagnostic, error) {
	return &ir.Document{
		IRVersion: ir.IRVersion,
		Name:      "Found",
		Sources:   []ir.SourceInfo{{Format: "openapi@3.1", Path: sources[0].Path, Hash: ir.SourceHash(sources[0].Data)}},
	}, []ir.Diagnostic{{Severity: ir.SeverityWarning, Code: "openapi/late-finding", Message: "found"}}, nil
}

// cancellingPass cancels the run it is part of and hands the document back as
// it was, as a pass that never looks at its context does.
type cancellingPass struct{ cancel func() }

func (cancellingPass) Name() string { return "cancelling" }

func (p cancellingPass) Run(_ context.Context, doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
	p.cancel()
	return doc, nil
}

// cancellingDetect cancels the run and then declines the spec in silence, as a
// detection the cancellation cut short does.
type cancellingDetect struct {
	nilDocCompiler
	cancel func()
}

func (c cancellingDetect) Detect(context.Context, compilers.Source, compilers.Options) (compilers.Recognition, []ir.Diagnostic, bool) {
	c.cancel()
	return compilers.Recognition{}, nil, false
}

// cancellingCompile cancels the run and then refuses the spec with a finding,
// as a compile the cancellation cut short can.
type cancellingCompile struct {
	nilDocCompiler
	cancel func()
}

func (c cancellingCompile) Compile(ctx context.Context, sources []compilers.Source, opts compilers.Options) (*ir.Document, []ir.Diagnostic, error) {
	c.cancel()
	return c.nilDocCompiler.Compile(ctx, sources, opts)
}

// TestRunPipeline_ARunCancelledInItsLastStageWritesNothing pins what a run
// cancelled in its last stage leaves, whatever that stage made of it: a
// detection that declined, a compile that refused with a finding, or a pass
// that handed back the document of a compile that found something. No
// diagnostic and no document are written, and the run fails naming what
// cancelled it. The engine fails a run whose stage
// returned once its context had ended, and the CLI reports a stop only for a
// run that failed. Each case names a destination of its own, so one that wrote
// fails alone.
func TestRunPipeline_ARunCancelledInItsLastStageWritesNothing(t *testing.T) {
	orig := newEngine
	t.Cleanup(func() { newEngine = orig })
	spec := writeFile(t, "spec.yaml", testspec.Tiny)
	stages := []struct {
		name    string
		options func(cancel func()) []engine.Option
	}{
		{"detection", func(cancel func()) []engine.Option {
			return []engine.Option{engine.WithCompilers(cancellingDetect{cancel: cancel})}
		}},
		{"the compile", func(cancel func()) []engine.Option {
			return []engine.Option{engine.WithCompilers(cancellingCompile{cancel: cancel})}
		}},
		{"the last pass", func(cancel func()) []engine.Option {
			return []engine.Option{engine.WithCompilers(findingCompiler{}), engine.WithPasses(cancellingPass{cancel: cancel})}
		}},
	}
	tests := []struct {
		name       string
		cause      error
		wantCode   int
		wantStderr string
	}{
		{"by a stop signal", errInterrupted, exitFailure, stoppedByInterrupt},
		{"by its caller", nil, exitFailure, "morphic: stopped: context canceled\n"},
	}
	commands := []func(dest string) []string{
		func(string) []string { return []string{"compile", spec} },
		func(dest string) []string { return []string{"compile", spec, "-o", dest} },
		func(string) []string { return []string{"validate", spec} },
	}
	for _, stage := range stages {
		for _, command := range commands {
			for _, tt := range tests {
				dest := filepath.Join(t.TempDir(), "ir.json")
				args := command(dest)
				ctx, cancel := context.WithCancelCause(t.Context())
				newEngine = func(flagged ...engine.Option) (*engine.Engine, error) {
					return engine.New(append(flagged, stage.options(func() { cancel(tt.cause) })...)...)
				}
				var stdout, stderr bytes.Buffer

				code := run(ctx, args, &stdout, &stderr)

				assert.Equal(t, tt.wantCode, code, "%s: %v %s", stage.name, args, tt.name)
				assert.Equal(t, tt.wantStderr, stderr.String(), "%s: %v %s", stage.name, args, tt.name)
				assert.Empty(t, stdout.String(), "%s: %v %s", stage.name, args, tt.name)
				assert.NoFileExists(t, dest, "%s: %v %s", stage.name, args, tt.name)
			}
		}
	}
}
