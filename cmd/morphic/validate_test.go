// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/internal/testspec"
)

// warnSpec lowers cleanly but stamps one info diagnostic, so it separates
// "reached --fail-on" from "produced diagnostics".
const warnSpec = `openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
components:
  schemas:
    S: {type: object, not: {required: [x]}}
`

// errSpec has an unresolvable $ref, so the compiler reports an error
// diagnostic while still producing a document.
const errSpec = `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /x:
    get:
      operationId: getX
      responses:
        "200":
          description: ok
          content:
            application/json: {schema: {$ref: '#/components/schemas/Missing'}}
`

func TestRun_ValidateExitCodes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		spec     string
		args     []string
		wantCode int
		wantDiag string
	}{
		{"clean spec", testspec.OpenAPI31Ping, nil, 0, ""},
		{"info diagnostics below the threshold", warnSpec, nil, 0, "openapi/validation-only-keyword"},
		{"info diagnostics below a lowered threshold", warnSpec,
			[]string{"--fail-on", "warning"}, 0, "openapi/validation-only-keyword"},
		{"error diagnostics", errSpec, nil, 1, "openapi/unresolved-ref"},
		{"error diagnostics with --disable-pass validate", errSpec,
			[]string{"--disable-pass", "validate"}, 1, "openapi/unresolved-ref"},
		{"info diagnostics at --fail-on info", warnSpec,
			[]string{"--fail-on", "info"}, 1, "openapi/validation-only-keyword"},
		{"error diagnostics below --fail-on none", errSpec,
			[]string{"--fail-on", "none"}, 0, "openapi/unresolved-ref"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			spec := writeFile(t, "spec.yaml", tt.spec)
			var stdout, stderr bytes.Buffer

			code := run(t.Context(), append([]string{"validate", spec}, tt.args...), &stdout, &stderr)

			assert.Equal(t, tt.wantCode, code, "stderr: %s", stderr.String())
			assert.Empty(t, stdout.String(), "validate must write nothing to stdout")
			if tt.wantDiag == "" {
				assert.Empty(t, stderr.String(), "a clean spec has nothing to report")
				return
			}
			assert.Contains(t, stderr.String(), tt.wantDiag)
		})
	}
}

// TestRun_ValidateAgreesWithCompile is the acceptance criterion the subcommand
// exists to meet: for the same spec it reports the same diagnostics and returns
// the same exit code as compile, so a gate can swap one for the other and read
// the result the same way. compile writes to a file rather than stdout, since
// the artifact is exactly what validate declines to produce.
func TestRun_ValidateAgreesWithCompile(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		spec string
		args []string
	}{
		{"clean spec", testspec.OpenAPI31Ping, nil},
		{"info diagnostics", warnSpec, nil},
		{"error diagnostics", errSpec, nil},
		{"--fail-on warning", warnSpec, []string{"--fail-on", "warning"}},
		{"--fail-on info", warnSpec, []string{"--fail-on", "info"}},
		{"--fail-on none", errSpec, []string{"--fail-on", "none"}},
		{"--disable-pass validate", warnSpec, []string{"--disable-pass", "validate"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			spec := writeFile(t, "spec.yaml", tt.spec)
			out := filepath.Join(t.TempDir(), "ir.json")

			var compileOut, compileErr bytes.Buffer
			compileCode := run(t.Context(), append([]string{"compile", spec, "-o", out}, tt.args...),
				&compileOut, &compileErr)

			var validateOut, validateErr bytes.Buffer
			validateCode := run(t.Context(), append([]string{"validate", spec}, tt.args...),
				&validateOut, &validateErr)

			assert.Equal(t, compileCode, validateCode, "exit codes must agree")
			assert.Empty(t, cmp.Diff(compileErr.String(), validateErr.String()),
				"diagnostics must agree")
			assert.Empty(t, validateOut.String(), "validate must write nothing to stdout")

			_, err := os.Stat(out)
			require.NoError(t, err, "precondition: compile wrote the artifact validate skips")
		})
	}
}

// TestRun_ValidateWritesNoFile pins the property the subcommand is for: there is
// no argument that makes it produce an artifact, so nothing appears in the
// directory it runs against.
func TestRun_ValidateWritesNoFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	spec := filepath.Join(dir, "spec.yaml")
	require.NoError(t, os.WriteFile(spec, []byte(testspec.OpenAPI31Ping), 0o644))
	var stdout, stderr bytes.Buffer

	require.Equal(t, 0, run(t.Context(), []string{"validate", spec}, &stdout, &stderr),
		"stderr: %s", stderr.String())

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "spec.yaml", entries[0].Name(), "validate must leave nothing behind")
}

func TestRun_ValidateUsageErrors(t *testing.T) {
	t.Parallel()

	spec := writeFile(t, "spec.yaml", testspec.OpenAPI31Ping)
	tests := []struct {
		name   string
		args   []string
		reason string
	}{
		{"no spec file", []string{"validate"}, "validate requires exactly one spec file"},
		{"two spec files", []string{"validate", spec, spec},
			"validate requires exactly one spec file"},
		{"bad fail-on", []string{"validate", spec, "--fail-on", "hint"},
			`invalid argument "hint" for "--fail-on" flag: engine: fail-on "hint" (known: error, warning, info, none)`},
		{"unknown flag", []string{"validate", spec, "--bogus"},
			"unknown flag: --bogus"},
		{"compile's -o is not validate's", []string{"validate", spec, "-o", "ir.json"},
			"unknown shorthand flag: 'o' in -o"},
		{"compile's --explain is not validate's", []string{"validate", spec, "--explain", "/"},
			"unknown flag: --explain"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer

			assert.Equal(t, 2, run(t.Context(), tt.args, &stdout, &stderr))
			assert.Empty(t, stdout.String(), "usage errors must never write to stdout")
			assert.Contains(t, stderr.String(), tt.reason)
			assert.Contains(t, stderr.String(), `Try "morphic validate --help" for usage.`,
				"a misuse of validate must point at validate's own help")
		})
	}
}

func TestRun_ValidateEngineFailures(t *testing.T) {
	t.Parallel()

	// The two rows are different classes and exit differently. A format nothing
	// recognizes is a problem with the spec, so it is a diagnostic and exits 1; a
	// file that cannot be read is a problem with the invocation, so it stays a Go
	// error and exits 2. Nothing about a spec's own contents reaches 2.
	tests := []struct {
		name     string
		spec     string
		wantCode int
		wantErr  string
	}{
		{"unrecognized spec format", "hello: world\n", 1, "engine/unrecognized-format"},
		{"unreadable spec file", "", 2, "morphic:"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "spec.yaml")
			if tt.spec != "" {
				require.NoError(t, os.WriteFile(path, []byte(tt.spec), 0o644))
			}
			var stdout, stderr bytes.Buffer

			assert.Equal(t, tt.wantCode, run(t.Context(), []string{"validate", path}, &stdout, &stderr))
			assert.Empty(t, stdout.String(), "validate must write nothing to stdout")
			assert.Contains(t, stderr.String(), tt.wantErr)
		})
	}
}

// TestRun_ValidateNilDocumentReturnsOne covers the branch a spec cannot reach:
// a compiler that reports an error and lowers nothing at all. validate returns
// 1 rather than compile's 2, because there is no document to fail to write.
func TestRun_ValidateNilDocumentReturnsOne(t *testing.T) {
	orig := newEngine
	t.Cleanup(func() { newEngine = orig })
	newEngine = func(...engine.Option) (*engine.Engine, error) {
		return engine.New(engine.WithCompilers(nilDocCompiler{}))
	}

	spec := writeFile(t, "spec.yaml", testspec.OpenAPI31Ping)
	var stdout, stderr bytes.Buffer

	assert.Equal(t, 1, run(t.Context(), []string{"validate", spec}, &stdout, &stderr))
	assert.Empty(t, stdout.String(), "validate must write nothing to stdout")
	assert.Contains(t, stderr.String(), "openapi/unsupported-version")
}

// TestValidate_CompilerOptionReachesThePipeline pins that validate configures
// the compiler the way compile does. validate is compile's pipeline with the
// document dropped, so a spec needing an option to compile has to be checkable
// under that same option — otherwise what validate checks is not what compile
// would build, and the gate passes a spec the build then rejects.
//
// The overlay targets nothing, so the failure can only be the overlay's doing:
// the same spec validates clean without it, which the first assertion holds.
func TestValidate_CompilerOptionReachesThePipeline(t *testing.T) {
	t.Parallel()
	spec := writeFile(t, "spec.yaml", testspec.OpenAPI31Ping)
	overlay := writeFile(t, "overlay.yaml", "overlay: 1.0.0\n"+
		"info: {title: O, version: \"1\"}\n"+
		"actions:\n  - target: $.nonexistent\n    update: {x: y}\n")

	var cleanOut, cleanErr bytes.Buffer
	require.Equal(t, 0, run(t.Context(), []string{"validate", spec}, &cleanOut, &cleanErr),
		"the spec must validate clean on its own, or the assertion below proves nothing: %s",
		cleanErr.String())

	var stdout, stderr bytes.Buffer
	code := run(t.Context(), []string{"validate", spec, "--compiler-option", "overlay=" + overlay}, &stdout, &stderr)

	assert.Equal(t, 1, code, "stderr: %s", stderr.String())
	assert.Contains(t, stderr.String(), "openapi/overlay-failed",
		"the overlay must have been applied, which only --compiler-option can have done")
	assert.Empty(t, stdout.String(), "validate writes no document")
}

// TestRun_ValidateReportsAStreamDropAsAPositionNotAFragment is the end-to-end
// pin for GitHub #509. A YAML stream's second document used to be reported as
// a URI fragment (spec.yaml#5:1), which reads as a pointer into the first
// document rather than a line and column past it. It now renders as
// path:line:col, the form editors and terminals turn into a link.
func TestRun_ValidateReportsAStreamDropAsAPositionNotAFragment(t *testing.T) {
	t.Parallel()
	spec := writeFile(t, "twodocs.yaml", "openapi: 3.1.0\n"+
		"info: {title: t, version: \"1\"}\n"+
		"paths: {}\n"+
		"---\n"+
		"second: doc\n")
	var stdout, stderr bytes.Buffer

	code := run(t.Context(), []string{"validate", spec}, &stdout, &stderr)

	assert.Equal(t, 1, code, "stderr: %s", stderr.String())
	assert.Contains(t, stderr.String(), "twodocs.yaml:5:1:",
		"the drop is reported as a position, at the line the second document begins")
	assert.NotContains(t, stderr.String(), "#5:1", "not a URI fragment into the first document")
}

// TestRun_ValidateReportsACyclicRefWithItsFile is the end-to-end pin for GitHub
// #527 and #388: a spec Compile refuses returns no Document, so without the
// run's own table the cycle prints as a bare line and column, with nothing to
// say which file it is in.
//
// The column is derived from the fixture rather than counted by hand, so a rewrap
// of this literal cannot silently make the assertion pass against the wrong
// character.
func TestRun_ValidateReportsACyclicRefWithItsFile(t *testing.T) {
	t.Parallel()
	const cyclic = `openapi: 3.1.0
info: {title: t, version: '1'}
paths: {}
x-a: &a [*a]
`
	spec := writeFile(t, "cyclic.yaml", cyclic)
	line := strings.Split(cyclic, "\n")[3]
	col := strings.Index(line, "*a") + 1
	require.Positive(t, col, "the fixture must hold the alias the cycle is reported at")
	want := fmt.Sprintf("%s:4:%d (#/x-a/0):", spec, col)

	var stdout, stderr bytes.Buffer
	code := run(t.Context(), []string{"validate", spec}, &stdout, &stderr)

	assert.Equal(t, 1, code, "stderr: %s", stderr.String())
	assert.Contains(t, stderr.String(), want)
}

// TestRun_ValidateReportsAnOverlayRefusalWithTheOverlaysFile is the end-to-end
// pin for the other half of the same defect: an overlay's own refusal lives in
// a second file, which a bare locator could not name any better than the spec's
// own refusals could.
func TestRun_ValidateReportsAnOverlayRefusalWithTheOverlaysFile(t *testing.T) {
	t.Parallel()
	spec := writeFile(t, "spec.yaml", testspec.OpenAPI31Ping)
	// The same recursive-anchor shape internal/load/overlay_refusals_internal_test.go
	// pins at the loader's level: an alias inside the update names one of its
	// own ancestors, which gives the overlay's copy of it no base case.
	const anchorCycle = "overlay: 1.0.0\ninfo: {title: o, version: \"1\"}\n" +
		"actions:\n  - target: $.info\n    update: {p: &a [*a]}\n"
	overlay := writeFile(t, "bad-overlay.yaml", anchorCycle)
	line := strings.Split(anchorCycle, "\n")[4]
	col := strings.Index(line, "*a") + 1
	require.Positive(t, col, "the fixture must hold the alias that closes the cycle")
	want := fmt.Sprintf("%s:5:%d (#/actions/0/update/p/0):", overlay, col)

	var stdout, stderr bytes.Buffer
	code := run(t.Context(), []string{"validate", spec, "--compiler-option", "overlay=" + overlay}, &stdout, &stderr)

	assert.Equal(t, 1, code, "stderr: %s", stderr.String())
	assert.Contains(t, stderr.String(), want, "the overlay's own file, not the spec's")
	assert.NotContains(t, stderr.String(), spec+":", "the spec is clean; the overlay is what refused")
}

// TestRun_UnknownPassIsMisuse pins that a --disable-pass name no pass carries
// is refused with exit 2 by both commands rather than ignored, and that the
// refusal names the passes there are, which it reads from the engine's list.
func TestRun_UnknownPassIsMisuse(t *testing.T) {
	t.Parallel()
	spec := writeFile(t, "spec.yaml", testspec.OpenAPI31Ping)
	known := make([]string, 0, len(engine.Passes()))
	for _, pass := range engine.Passes() {
		known = append(known, pass.Name())
	}

	for _, cmd := range []string{"compile", "validate"} {
		var stdout, stderr bytes.Buffer
		code := run(t.Context(), []string{cmd, spec, "--disable-pass", "no-such-pass"}, &stdout, &stderr)

		assert.Equal(t, exitFailure, code, cmd)
		assert.Contains(t, stderr.String(), `"no-such-pass" (known: `+strings.Join(known, ", ")+`)`, cmd)
		assert.Empty(t, stdout.String(), cmd)
	}
}
