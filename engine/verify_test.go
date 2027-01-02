// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package engine_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/emitters"
	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/engine/project"
	"github.com/dexpace/morphic/internal/testspec"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
	"github.com/dexpace/morphic/ir/irverify"
	"github.com/dexpace/morphic/passes"
)

// tamperer lowers with the OpenAPI compiler and then breaks the document it
// got, so the one thing wrong with what it returns is what the test broke.
type tamperer struct {
	*openapi.Compiler
	tamper func(*ir.Document)
}

func (c tamperer) Compile(ctx context.Context, sources []compilers.Source, opts compilers.Options) (*ir.Document, []ir.Diagnostic, error) {
	doc, diags, err := c.Compiler.Compile(ctx, sources, opts)
	if doc != nil {
		c.tamper(doc)
	}
	return doc, diags, err
}

// runOverACleanDocument is RunDocument over what the shipped compiler lowers the
// tiny spec to, a document that keeps every invariant, which is what a verified
// run needs to start from. keptDocument keeps the duties every run checks and
// not those, having no service.
var runOverACleanDocument = entry{"RunDocument", func(t *testing.T, eng *engine.Engine, opts engine.RunOptions) (*engine.Result, error) {
	t.Helper()
	plain, err := engineOf(t, openapi.New()).RunMemorySources(t.Context(),
		[]compilers.Source{{Path: "spec.yaml", Data: []byte(testspec.OpenAPI31Ping)}}, engine.RunOptions{})
	require.NoError(t, err)
	return eng.RunDocument(t.Context(), plain.Document, opts)
}}

// verifiedEntries are the ways a verified run can start with a pass to hold.
var verifiedEntries = []entry{runFromAFile, runFromABuffer, runFromMemory, runOverACleanDocument}

// violationCodes returns the codes of vs, in order.
func violationCodes(vs []irverify.Violation) []string {
	codes := make([]string, 0, len(vs))
	for _, violation := range vs {
		codes = append(codes, violation.Code)
	}
	return codes
}

// requireVerifyError requires err to be a *VerifyError for stage, wrapping
// sentinel (none when nil), whose violations include each of codes.
func requireVerifyError(t *testing.T, err, sentinel error, stage string, codes ...string) {
	t.Helper()
	verr, ok := errors.AsType[*engine.VerifyError](err)
	require.True(t, ok, "expected a *VerifyError, got %v", err)
	assert.Contains(t, verr.Stage, stage)
	assert.NotContains(t, err.Error(), "\n", "an error is one line")
	if sentinel != nil {
		require.ErrorIs(t, err, sentinel)
		assert.True(t, strings.HasSuffix(err.Error(), sentinel.Error()), "the message ends with the contract it broke: %v", err)
	}
	for _, other := range []error{compilers.ErrContract, passes.ErrContract} {
		if !errors.Is(sentinel, other) {
			assert.NotErrorIs(t, err, other)
		}
	}
	for _, code := range codes {
		assert.Contains(t, violationCodes(verr.Violations), code)
	}
}

// brokenDocuments are the ways a compiler returns a document that keeps the
// duties the engine always holds it to and breaks the invariants irverify
// states, each by the one edit that breaks it.
var brokenDocuments = []struct {
	name    string
	breakIt func(*ir.Document)
	codes   []string
	// reportsNothing is whether the validate pass says nothing of the break. It
	// says nothing of a duplicate ID or a cased name, and remarks on a
	// mismatched key only as a consequence: a reference to the node's own ID
	// resolves to nothing.
	reportsNothing bool
}{
	{"a duplicate operation ID", func(document *ir.Document) {
		group := &document.Services[0].Groups[0]
		group.Operations = append(slices.Clone(group.Operations), group.Operations[0])
	}, []string{"ir/duplicate-operation-id"}, true},
	{"a registry key unequal to its node's ID", func(document *ir.Document) {
		document.Types = ir.TypeRegistry{"type/openapi/a": &ir.Scalar{ID: "type/openapi/b"}}
	}, []string{"ir/type-id-mismatch"}, false},
	{"a cased canonical name", func(document *ir.Document) {
		document.Services[0].Name.Canonical = "Ping"
	}, []string{"ir/naming-cased"}, true},
}

// TestEngine_RunLeavesStructuralBreachesToVerify records the outcome the
// compilers.Compiler docs state for the duties only irverify holds a document
// to: a run returns such a document with no contract error, and where the
// validate pass has nothing to say, with no finding at all; a run asked to
// verify fails with the violations, naming the compile.
func TestEngine_RunLeavesStructuralBreachesToVerify(t *testing.T) {
	t.Parallel()
	for _, tt := range brokenDocuments {
		for _, via := range compileEntries {
			t.Run(tt.name+"/"+via.name, func(t *testing.T) {
				t.Parallel()
				eng := engineOf(t, tamperer{Compiler: openapi.New(), tamper: tt.breakIt}, passes.Validator{})

				res, err := via.run(t, eng, engine.RunOptions{})
				require.NoError(t, err, "no verification is asked for")
				require.NotNil(t, res.Document)
				if tt.reportsNothing {
					assert.Empty(t, res.Diagnostics, "and validate has nothing to say of it")
				}

				// With every pass off, so the verdict is the verifier's alone.
				res, err = via.run(t, eng, engine.RunOptions{Verify: true, DisablePasses: []string{engine.ValidatePass}})

				requireVerifyError(t, err, compilers.ErrContract, "compile", tt.codes...)
				assert.Nil(t, res)
			})
		}
	}
}

// TestEngine_RunVerifiesWhatTheCorpusCompilesTo holds the shipped compiler and
// the default passes to the same invariants over every capability spec, and
// requires verifying to change nothing a run returns.
func TestEngine_RunVerifiesWhatTheCorpusCompilesTo(t *testing.T) {
	t.Parallel()
	eng, err := engine.New()
	require.NoError(t, err)
	specs := corpusSpecs(t)
	for _, spec := range specs {
		t.Run(filepath.Base(spec), func(t *testing.T) {
			t.Parallel()
			plain, err := eng.Run(t.Context(), spec, engine.RunOptions{})
			require.NoError(t, err)

			verified, err := eng.Run(t.Context(), spec, engine.RunOptions{Verify: true})

			require.NoError(t, err)
			assert.Equal(t, plain.Failed, verified.Failed)
			assert.Equal(t, plain.Diagnostics, verified.Diagnostics)
			if plain.Document == nil {
				assert.Nil(t, verified.Document)
				return
			}
			assert.Equal(t, irtest.MarshalJSON(t, plain.Document), irtest.MarshalJSON(t, verified.Document))

			again, err := eng.RunDocument(t.Context(), verified.Document, engine.RunOptions{Verify: true})
			require.NoError(t, err, "a document the engine verified is one it verifies again")
			assert.Equal(t, irtest.MarshalJSON(t, plain.Document), irtest.MarshalJSON(t, again.Document))
		})
	}
}

// TestEngine_RunAcceptsASoundRefusalWhenVerifying is the control for the
// refusals below: a refusal has no document, and findings that keep every
// invariant draw nothing.
func TestEngine_RunAcceptsASoundRefusalWhenVerifying(t *testing.T) {
	t.Parallel()
	eng, err := engine.New()
	require.NoError(t, err)

	res, err := eng.RunMemorySources(t.Context(), []compilers.Source{{Path: "spec.yaml", Data: []byte("openapi: 3.1.0\ninfo: [unterminated\n")}},
		engine.RunOptions{Verify: true})

	require.NoError(t, err)
	assert.Nil(t, res.Document)
	assert.True(t, res.Failed)
}

// malformed is a finding at sev whose pointer has no leading slash, which
// irverify refuses wherever a document holds it.
func malformed(sev ir.Severity) ir.Diagnostic {
	return ir.Diagnostic{Severity: sev, Code: "test/malformed", Message: "a finding",
		Provenance: ir.Provenance{Pointer: "components"}}
}

// besideCompiler is the OpenAPI compiler returning extra beside its document,
// which then holds it on neither channel the compile is verified through.
type besideCompiler struct {
	*openapi.Compiler
	extra ir.Diagnostic
}

func (c besideCompiler) Compile(ctx context.Context, sources []compilers.Source, opts compilers.Options) (*ir.Document, []ir.Diagnostic, error) {
	doc, diags, err := c.Compiler.Compile(ctx, sources, opts)
	return doc, append(slices.Clone(diags), c.extra), err
}

// decliningCompiler declines every source, saying what declined holds.
type decliningCompiler struct {
	stubFront
	declined []ir.Diagnostic
}

func (c decliningCompiler) Detect(context.Context, compilers.Source, compilers.Options) (compilers.Recognition, []ir.Diagnostic, bool) {
	return compilers.Recognition{}, slices.Clone(c.declined), false
}

func (decliningCompiler) Compile(context.Context, []compilers.Source, compilers.Options) (*ir.Document, []ir.Diagnostic, error) {
	panic("a declining compiler compiles nothing")
}

// requireFindingsBroken requires err to be a *VerifyError for stage over its
// findings, wrapping sentinel, with the one malformed pointer at diagnostics[at].
func requireFindingsBroken(t *testing.T, err, sentinel error, stage string, at int) {
	t.Helper()
	requireVerifyError(t, err, sentinel, stage, "ir/provenance-pointer-malformed")
	verr, ok := errors.AsType[*engine.VerifyError](err)
	require.True(t, ok)
	assert.True(t, verr.FromDiagnostics, "the violation is in the findings, not the document")
	require.Len(t, verr.Violations, 1)
	assert.Equal(t, fmt.Sprintf("diagnostics[%d].Provenance", at), verr.Violations[0].Path)
	assert.Contains(t, err.Error(), "its findings break 1 invariants")
}

// TestEngine_RunVerifiesTheFindingsAPassReports holds what a pass reports to
// the invariants its document is held to, naming the pass, however the run
// starts. The finding never sits on a document a stage returns, so only
// holding the findings themselves sees it; without Verify the run returns it.
func TestEngine_RunVerifiesTheFindingsAPassReports(t *testing.T) {
	t.Parallel()
	reports := funcPass{"reports", func(doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
		return doc, []ir.Diagnostic{malformed(ir.SeverityWarning)}
	}}
	for _, via := range verifiedEntries {
		t.Run(via.name, func(t *testing.T) {
			t.Parallel()
			eng := engineOf(t, openapi.New(), reports, unreachedPass{t: t, name: "after"})

			res, err := via.run(t, eng, engine.RunOptions{Verify: true})
			requireFindingsBroken(t, err, passes.ErrContract, `pass "reports"`, 0)
			assert.Nil(t, res)

			plain := engineOf(t, openapi.New(), reports)
			res, err = via.run(t, plain, engine.RunOptions{})
			require.NoError(t, err, "no verification is asked for")
			assert.Contains(t, res.Diagnostics, malformed(ir.SeverityWarning))
		})
	}
}

// TestEngine_RunVerifiesTheFindingsACompileReturns does the same for a finding
// a compiler returns beside its document rather than on it, placed after the
// findings the document holds, and for the findings of a compile that refuses
// the source and of compilers that decline it, which return no document.
func TestEngine_RunVerifiesTheFindingsACompileReturns(t *testing.T) {
	t.Parallel()
	why := ir.Diagnostic{Severity: ir.SeverityError, Code: "test/refused", Message: "refused"}
	warning, failing := malformed(ir.SeverityWarning), malformed(ir.SeverityError)
	for _, tc := range []struct {
		name    string
		comp    compilers.Compiler
		finding ir.Diagnostic
		stage   string
		at      int
	}{
		{"beside a document", besideCompiler{Compiler: openapi.New(), extra: warning}, warning, "compile", 0},
		{"of a refusal", nilDocCompiler{reported: []ir.Diagnostic{why, failing}}, failing, "compile", 1},
		{"of a decline", decliningCompiler{declined: []ir.Diagnostic{failing}}, failing, "detect", 0},
	} {
		for _, via := range compileEntries {
			t.Run(tc.name+"/"+via.name, func(t *testing.T) {
				t.Parallel()
				eng := engineOf(t, tc.comp, unreachedPass{t: t, name: "after"})

				res, err := via.run(t, eng, engine.RunOptions{Verify: true})
				requireFindingsBroken(t, err, compilers.ErrContract, tc.stage, tc.at)
				assert.Nil(t, res)

				res, err = via.run(t, engineOf(t, tc.comp), engine.RunOptions{})
				require.NoError(t, err, "no verification is asked for")
				assert.Contains(t, res.Diagnostics, tc.finding)
			})
		}
	}
}

// invalidated returns a transform that copies its input, breaks the copy and
// returns it, leaving the input as it was.
func invalidated(name string) funcPass {
	return funcPass{name, func(doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
		next := *doc
		next.Services = slices.Clone(doc.Services)
		next.Services[0].Name.Canonical = "Cased"
		return &next, nil
	}}
}

// TestEngine_RunVerifiesWhatAPassReturns holds a transform's output to the
// invariants as the compiler's is held, naming the pass, however the run
// starts.
func TestEngine_RunVerifiesWhatAPassReturns(t *testing.T) {
	t.Parallel()
	for _, via := range verifiedEntries {
		t.Run(via.name, func(t *testing.T) {
			t.Parallel()
			eng := engineOf(t, openapi.New(), invalidated("cases"), unreachedPass{t: t, name: "after"})

			res, err := via.run(t, eng, engine.RunOptions{Verify: true})

			requireVerifyError(t, err, passes.ErrContract, `pass "cases"`, "ir/naming-cased")
			assert.Nil(t, res)
		})
	}
}

// TestEngine_RunAcceptsAPassWhoseOutputIsSound is the control for the test
// above: a transform that returns a changed copy is not refused for being one.
func TestEngine_RunAcceptsAPassWhoseOutputIsSound(t *testing.T) {
	t.Parallel()
	renames := changed(func(document *ir.Document) { document.Name = "Renamed" })
	for _, via := range verifiedEntries {
		t.Run(via.name, func(t *testing.T) {
			t.Parallel()
			eng := engineOf(t, openapi.New(), renames, notePass("after"))

			res, err := via.run(t, eng, engine.RunOptions{Verify: true})

			require.NoError(t, err)
			assert.Equal(t, "Renamed", res.Document.Name)
			assert.Equal(t, []string{"test/after"}, codesOf(res))
		})
	}
}

// TestEngine_RunLeavesAPassChangingItsInputToVerify holds a verified run to the
// duty no walk of one document can check: a pass that edits the document it was
// handed fails the run, naming the pass, whether it returns that document or a
// copy. The next test pins that nothing else notices.
func TestEngine_RunLeavesAPassChangingItsInputToVerify(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		run  func(doc *ir.Document) (*ir.Document, []ir.Diagnostic)
	}{
		{"returning the document", func(doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
			doc.Name = "Mutated"
			return doc, nil
		}},
		{"returning a copy", func(doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
			doc.Name = "Mutated"
			next := *doc
			return &next, nil
		}},
		{"deep in the document", func(doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
			doc.Services[0].Name.Source = "mutated"
			return doc, nil
		}},
		{"through the document an edit returns", func(doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
			out, diags := ir.NewEditor(doc).Finish()
			out.Services[0].Groups[0].Operations[0].Docs.Summary = "changed through Finish's document"
			return out, diags
		}},
		{"into a document that will not encode", func(doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
			doc.Name = "not \xff UTF-8"
			return doc, nil
		}},
	}
	for _, tt := range tests {
		for _, via := range verifiedEntries {
			t.Run(tt.name+"/"+via.name, func(t *testing.T) {
				t.Parallel()
				eng := engineOf(t, openapi.New(), funcPass{"mutator", tt.run}, unreachedPass{t: t, name: "after"})

				res, err := via.run(t, eng, engine.RunOptions{Verify: true})

				require.ErrorIs(t, err, engine.ErrInputChanged)
				require.ErrorIs(t, err, passes.ErrContract)
				assert.Contains(t, err.Error(), `engine: run pass "mutator"`)
				assert.Equal(t, strings.Contains(tt.name, "will not encode"), strings.Contains(err.Error(), "no longer encodes"),
					"the message says when the document no longer encodes, and only then")
				assert.Nil(t, res)
			})
		}
	}
}

func TestEngine_RunDoesNotNoticeAPassChangingItsInputUnlessAsked(t *testing.T) {
	t.Parallel()
	mutator := funcPass{"mutator", func(doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
		doc.Name = "Mutated"
		return doc, nil
	}}
	eng := engineOf(t, openapi.New(), mutator)

	res, err := runFromMemory.run(t, eng, engine.RunOptions{})

	require.NoError(t, err)
	assert.Equal(t, "Mutated", res.Document.Name)
}

// TestEngine_RunDocumentVerifiesTheDocumentItIsHanded holds a document decoded
// from a file to the invariants before any pass reads it, and says so without
// naming a contract: the caller handed it in.
func TestEngine_RunDocumentVerifiesTheDocumentItIsHanded(t *testing.T) {
	t.Parallel()
	doc := keptDocument([]compilers.Source{{Path: "spec.yaml", Data: []byte(testspec.OpenAPI31Ping)}}) // no services
	eng := engineOf(t, openapi.New(), unreachedPass{t: t, name: "after"})

	res, err := eng.RunDocument(t.Context(), doc, engine.RunOptions{Verify: true})

	requireVerifyError(t, err, nil, "input document", "ir/services-absent")
	verr, _ := errors.AsType[*engine.VerifyError](err)
	require.NoError(t, verr.Unwrap())
	assert.Nil(t, res)
	assert.Contains(t, err.Error(), "engine: verify input document: the document breaks")
}

// TestEngine_RunDocumentLeavesTheDocumentItIsHandedUnverifiedByDefault is the
// other half: without Verify the same document runs through the passes.
func TestEngine_RunDocumentLeavesTheDocumentItIsHandedUnverifiedByDefault(t *testing.T) {
	t.Parallel()
	doc := keptDocument([]compilers.Source{{Path: "spec.yaml", Data: []byte(testspec.OpenAPI31Ping)}})
	eng := engineOf(t, openapi.New(), notePass("ran"))

	res, err := eng.RunDocument(t.Context(), doc, engine.RunOptions{})

	require.NoError(t, err)
	assert.Equal(t, []string{"kept/note", "test/ran"}, codesOf(res))
}

// TestEngine_RunVerifiesADocumentThatWillNotEncode pins that a document no
// consumer could serialize fails the run with a violation of its own beside
// the ones irverify reports for it.
func TestEngine_RunVerifiesADocumentThatWillNotEncode(t *testing.T) {
	t.Parallel()
	eng := engineOf(t, tamperer{Compiler: openapi.New(), tamper: func(document *ir.Document) { document.Name = "not \xff UTF-8" }},
		passes.Validator{})

	_, err := runFromMemory.run(t, eng, engine.RunOptions{Verify: true, DisablePasses: []string{engine.ValidatePass}})

	requireVerifyError(t, err, compilers.ErrContract, "compile", "ir/invalid-utf8", "engine/json-marshal-failed")
	verr, _ := errors.AsType[*engine.VerifyError](err)
	last := verr.Violations[len(verr.Violations)-1]
	assert.Equal(t, "engine/json-marshal-failed", last.Code, "the encoding failure follows what irverify found")
	assert.Regexp(t, `/name.*: invalid JSON after byte \d+: invalid UTF-8"$`, last.Message, "worded for a message, alike on every run")
}

// TestVerifyError_NamesTheFirstViolationsOnOneLine pins the message: a bounded
// list on one line whatever the violations are, with the whole list beside it.
func TestVerifyError_NamesTheFirstViolationsOnOneLine(t *testing.T) {
	t.Parallel()
	violation := func(code, path string) irverify.Violation {
		return irverify.Violation{Code: code, Message: "m", Path: path}
	}
	tests := []struct {
		name       string
		violations []irverify.Violation
		want       string
	}{
		{"one", []irverify.Violation{violation("ir/a", "document.A")},
			`engine: verify stage: the document breaks 1 invariants: ir/a at "document.A"`},
		{"three", []irverify.Violation{violation("ir/a", "document.A"), violation("ir/b", "document.B"), violation("ir/c", "document.C")},
			`engine: verify stage: the document breaks 3 invariants: ir/a at "document.A"; ir/b at "document.B"; ir/c at "document.C"`},
		{"four", []irverify.Violation{violation("ir/a", "A"), violation("ir/b", "B"), violation("ir/c", "C"), violation("ir/d", "D")},
			`engine: verify stage: the document breaks 4 invariants: ir/a at "A"; ir/b at "B"; ir/c at "C"; and 1 more`},
		{"a path with a line break and a quote", []irverify.Violation{violation("ir/a", "document.Types[a\n\"b\"]")},
			`engine: verify stage: the document breaks 1 invariants: ir/a at "document.Types[a\n\"b\"]"`},
		{"a path past the bound", []irverify.Violation{violation("ir/a", strings.Repeat("k", 5000))},
			fmt.Sprintf(`engine: verify stage: the document breaks 1 invariants: ir/a at "%s"`, strings.Repeat("k", 200))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := &engine.VerifyError{Stage: "stage", Violations: tt.violations}

			assert.Equal(t, tt.want, err.Error())
			assert.Len(t, err.Violations, len(tt.violations), "and the list is whole")
		})
	}
}

func TestRunOptions_VerifyIsOffAndAbsentFromTheEncodingByDefault(t *testing.T) {
	t.Parallel()
	off, err := json.Marshal(engine.RunOptions{})
	require.NoError(t, err)
	on, err := json.Marshal(engine.RunOptions{Verify: true})
	require.NoError(t, err)

	assert.NotContains(t, string(off), "verify")
	assert.Contains(t, string(on), `"verify":true`)
}

// TestRunOptions_EncodesNothingOfAGeneration holds the options' JSON to leaving
// out the targets with the project that configures them, so no encoding names a
// target read back with nothing to configure it.
func TestRunOptions_EncodesNothingOfAGeneration(t *testing.T) {
	t.Parallel()
	encoded, err := json.Marshal(engine.RunOptions{Targets: []emitters.TargetKey{"go"}, Project: &project.Config{},
		ProjectDiagnostics: []ir.Diagnostic{{Code: project.CodeConfigOutdated}}})
	require.NoError(t, err)
	assert.JSONEq(t, `{}`, string(encoded))
}

// TestEngine_RunWalksADocumentOnlyWhereItChanged pins what a verified run
// costs: the compiler's document is held to the invariants once, and each
// document a pass returns once more, but an analysis hands back the document it
// was given, which was held already, and a second walk of it would double the
// cost of verifying for nothing.
func TestEngine_RunWalksADocumentOnlyWhereItChanged(t *testing.T) {
	t.Parallel()
	rename := changed(func(document *ir.Document) { document.Name = "Renamed" })
	versioned := funcPass{"versioned", func(doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
		next := *doc
		next.Version = "2"
		return &next, nil
	}}
	tests := []struct {
		name   string
		passes []passes.Pass
		verify bool
		want   int
	}{
		{"no pass", nil, true, 1},
		{"analyses only", []passes.Pass{notePass("a"), notePass("b")}, true, 1},
		{"a transform among analyses", []passes.Pass{notePass("a"), rename, notePass("b")}, true, 2},
		{"two transforms", []passes.Pass{rename, versioned}, true, 3},
		{"not asked", []passes.Pass{notePass("a"), rename}, false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			eng := engineOf(t, openapi.New(), tt.passes...)
			var walks int
			engine.OnVerify(eng, func() { walks++ })

			_, err := runFromMemory.run(t, eng, engine.RunOptions{Verify: tt.verify})

			require.NoError(t, err)
			assert.Equal(t, tt.want, walks)
		})
	}
}

// petSpec declares a schema, so the document it compiles to holds a type that a
// test can break.
const petSpec = `openapi: 3.1.0
info: {title: Pets, version: "1"}
paths:
  /pets:
    get:
      operationId: listPets
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema: {$ref: "#/components/schemas/Pet"}
components:
  schemas:
    Pet:
      type: object
      properties:
        name: {type: string}
`

// runPets runs the pets spec from memory through eng.
func runPets(t *testing.T, eng *engine.Engine, opts engine.RunOptions) (*engine.Result, error) {
	t.Helper()
	return eng.RunMemorySources(t.Context(), []compilers.Source{{Path: "pets.yaml", Data: []byte(petSpec)}}, opts)
}

// firstType returns the type of document with the lowest ID, so a test breaks
// the same one on every run.
func firstType(document *ir.Document) ir.TypeDef {
	return document.Types[slices.Sorted(maps.Keys(document.Types))[0]]
}

// TestEngine_RunVerifiesADocumentThatHoldsItself pins what a verified run does
// with a document no encoder can finish: it comes back as violations, the walk's
// and the encoder's, and does not recurse until the stack is gone, which no
// barrier recovers. It holds only while the encoder refuses a cycle.
func TestEngine_RunVerifiesADocumentThatHoldsItself(t *testing.T) {
	t.Parallel()
	list := make([]ir.Value, 1)
	list[0] = ir.Value{Kind: ir.ValueList, List: list}
	example := ir.Value{Kind: ir.ValueList, List: list}
	eng := engineOf(t, tamperer{Compiler: openapi.New(), tamper: func(document *ir.Document) {
		firstType(document).Common().Examples = []ir.Example{{Value: &example}}
	}})

	res, err := runPets(t, eng, engine.RunOptions{Verify: true})

	requireVerifyError(t, err, compilers.ErrContract, "compile", "ir/cyclic-structure", "engine/json-marshal-failed")
	assert.Nil(t, res)
}

// TestEngine_RunVerifiesADocumentNestedPastTheWalkBound is the same for a
// document that is not cyclic and is too deep to walk: the verifier says it did
// not look at all of it, and the run stops there.
func TestEngine_RunVerifiesADocumentNestedPastTheWalkBound(t *testing.T) {
	t.Parallel()
	example := ir.Value{Kind: ir.ValueString}
	for range 2 * ir.MaxWalkDepth {
		example = ir.Value{Kind: ir.ValueList, List: []ir.Value{example}}
	}
	eng := engineOf(t, tamperer{Compiler: openapi.New(), tamper: func(document *ir.Document) {
		firstType(document).Common().Examples = []ir.Example{{Value: &example}}
	}})

	res, err := runPets(t, eng, engine.RunOptions{Verify: true})

	requireVerifyError(t, err, compilers.ErrContract, "compile", "ir/walk-truncated")
	assert.Nil(t, res)
}

// TestEngine_RunAcceptsAnEditorTransformWhenVerifying is the control for the
// transforms above: the way the engine documents a pass to change types, an
// ir.Editor, returns a changed document and leaves its input as it found it.
func TestEngine_RunAcceptsAnEditorTransformWhenVerifying(t *testing.T) {
	t.Parallel()
	edits := funcPass{"edits", func(doc *ir.Document) (*ir.Document, []ir.Diagnostic) {
		editor := ir.NewEditor(doc)
		for id := range doc.Types {
			editor.UpdateType(id, func(td ir.TypeDef) { td.Common().Docs.Summary = "edited" })
		}
		return editor.Finish()
	}}
	eng := engineOf(t, openapi.New(), edits, passes.Validator{})

	res, err := runPets(t, eng, engine.RunOptions{Verify: true})

	require.NoError(t, err)
	require.NotEmpty(t, res.Document.Types)
	for id, td := range res.Document.Types {
		assert.Equal(t, "edited", td.Common().Docs.Summary, "type %s", id)
	}
}
