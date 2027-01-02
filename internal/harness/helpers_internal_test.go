// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package harness

import (
	"bytes"
	"context"
	"testing"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/engine"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/passes"
)

// emptySHA256 is the SHA-256 of zero bytes in lowercase hex, the digest a
// source table entry carries.
const emptySHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

// tables returns the source table and service every compiled document carries,
// and the namespaces their IDs and the fixtures' types live in, so a stub
// document reaches the oracle it is named for rather than the checks of the
// tables.
func tables() ([]ir.SourceInfo, []ir.Service, map[string][]string) {
	return []ir.SourceInfo{{Format: "openapi@3.1", Path: "api.yaml", Hash: emptySHA256}},
		[]ir.Service{{ID: "service/x/S", Name: ir.Naming{Source: "svc", Canonical: "svc"}}},
		map[string][]string{ir.IDKindType: {"x"}, ir.IDKindService: {"x"}}
}

// stubFormat is the format stubCompiler serves, one the engine does not carry.
var stubFormat = compilers.SourceFormat{Name: "stub", Version: "1.0"}

// stubCompiler is a compiler the engine does not register. It takes any source
// that mentions its marker, and lower names its lowering.
type stubCompiler struct {
	lower func(sources []compilers.Source) (*ir.Document, []ir.Diagnostic, error)
}

func (stubCompiler) Formats() []compilers.SourceFormat {
	return []compilers.SourceFormat{stubFormat}
}

func (stubCompiler) Detect(_ context.Context, src compilers.Source, _ compilers.Options) (compilers.Recognition, []ir.Diagnostic, bool) {
	if !bytes.Contains(src.Data, []byte("stub:")) {
		return compilers.Recognition{}, nil, false
	}
	return compilers.Recognition{Format: stubFormat}, nil, true
}

func (stubCompiler) DecodeOptions(compilers.OptionSet) (any, error) { return nil, nil }

func (stubCompiler) SourceLimit(compilers.Options) int { return 0 }

func (stubCompiler) SourceTable(sources []compilers.Source, _ compilers.Options) []ir.SourceInfo {
	return []ir.SourceInfo{{Path: sources[0].Path}}
}

func (c stubCompiler) Compile(_ context.Context, sources []compilers.Source, _ compilers.Options) (*ir.Document, []ir.Diagnostic, error) {
	return c.lower(sources)
}

// withCompilers makes sweeps compile with the engine's built-ins and extra for
// the rest of the test.
func withCompilers(t *testing.T, extra ...compilers.Compiler) {
	t.Helper()
	replaceRegistered(t, func() []compilers.Compiler { return append(engine.Compilers(), extra...) })
}

// replaceRegistered makes sweeps compile with the set f gives, for the rest of
// the test.
func replaceRegistered(t *testing.T, f func() []compilers.Compiler) {
	t.Helper()
	orig := registered
	t.Cleanup(func() { registered = orig })
	registered = f
}

// compileFunc is a compile of one spec, as Check makes one.
type compileFunc func(ctx context.Context, spec string, data []byte, ps []passes.Pass) (*ir.Document, []ir.Diagnostic, error)

// swapCompile makes each compile of the rest of the test run compileFuncValue
// over its first source, the spec, and returns the compile it replaced, for
// compileFuncValue to wrap.
func swapCompile(t *testing.T, compileFuncValue compileFunc) compileFunc {
	t.Helper()
	orig := compileSources
	t.Cleanup(func() { compileSources = orig })
	compileSources = func(ctx context.Context, sources []compilers.Source, _ map[string]string,
		ps []passes.Pass,
	) (*ir.Document, []ir.Diagnostic, error) {
		return compileFuncValue(ctx, sources[0].Path, sources[0].Data, ps)
	}
	return func(ctx context.Context, spec string, data []byte, ps []passes.Pass) (*ir.Document, []ir.Diagnostic, error) {
		return orig(ctx, []compilers.Source{{Path: spec, Data: data}}, nil, ps)
	}
}

// withPasses makes sweeps run ps as their passes for the rest of the test.
func withPasses(t *testing.T, ps ...passes.Pass) {
	t.Helper()
	orig := defaultPasses
	t.Cleanup(func() { defaultPasses = orig })
	defaultPasses = func() []passes.Pass { return ps }
}
