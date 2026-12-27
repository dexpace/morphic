// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"iter"
	"testing"

	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/auth"
	"github.com/dexpace/morphic/compilers/openapi/internal/irindex"
	"github.com/dexpace/morphic/compilers/openapi/internal/load"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/servers"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/ir"
)

// The tests in this half read an unexported lowering directly. Everything
// reachable through LowerService lives in package operation_test, which can
// import the compiler and drive a spec end to end; nothing importable from
// there would reach these.

// lowerer is test scaffolding, not a compiler type: every lowering is a
// function of the context and the registry, or the walk holding it (#177), and
// this holds what a single-lowering test wants in one place.
type lowerer struct {
	ctx   servicectx.Context
	types *compilerkit.TypeInterner
	diags compilerkit.Diags
}

// lowererOver is the only place the fixture's fields are initialised. Both
// entry points below build on it, so a field added to lowerer cannot reach one
// of them and miss the other.
func lowererOver(ctx servicectx.Context) *lowerer {
	types := compilerkit.NewTypeInterner()
	return &lowerer{
		ctx:   ctx,
		types: types,
	}
}

// serviceWalk takes the place of the walk LowerService hands the lowerings
// beneath it: l's registry, and a kept set and links of its own. It holds no
// operationId claims, servers or schemes: no lowering a test here hands it to
// reads them.
func (l *lowerer) serviceWalk() operationLoweringState {
	return operationLoweringState{types: l.types, kept: newKeptOnce(), links: &PendingLinks{}}
}

// loweredFor loads src and returns the fixture over it with nothing lowered
// yet, plus the load diagnostics.
func loweredFor(t *testing.T, src string) (*lowerer, []ir.Diagnostic) {
	t.Helper()
	return loweredAt(t, openapitest.SourceOf(src), load.Options{})
}

// loweredAt is loweredFor for a source with a path of its own, loaded under
// opts, which a test needs when the document names another one.
func loweredAt(t *testing.T, src compilers.Source, opts load.Options) (*lowerer, []ir.Diagnostic) {
	t.Helper()
	loadedDoc, diags, err := load.Load(t.Context(), 0, src, opts)
	require.NoError(t, err)
	require.NotNil(t, loadedDoc, "load returned no document: %+v", diags)
	return lowererOver(servicectx.New(0, loadedDoc, servicectx.Policy{Grouping: servicectx.GroupByTags})), diags
}

// newRawLowerer builds a fixture over a hand-constructed document, bypassing
// the parser so nil slice/map entries can be exercised.
func newRawLowerer(doc *soa.OpenAPI) *lowerer {
	return lowererOver(servicectx.New(0, &load.Document{Doc: doc}, servicectx.Policy{}))
}

// lowerServiceSpec loads src and runs the phases the service walk needs beneath
// it — component schemas, then security schemes — before the walk itself, and
// the link resolution after it. It drives LowerService directly rather than the
// compiler, which is what lets a test in this package hold an unexported
// lowering to what the walk did with it.
//
// It returns the service alone: nothing here asks what the compiler would
// have built around it.
func lowerServiceSpec(t *testing.T, src string) (ir.Service, []ir.Diagnostic) {
	t.Helper()
	lowerer, lowered, reg, loadDiags := lowerBeforeLinks(t, src)
	compiledDocumentView := irindex.New(&ir.Document{Types: reg, Services: []ir.Service{lowered.Service}})
	lowerer.diags.AppendAll(lowered.Links.Resolve(lowerer.ctx, compiledDocumentView, servers.CloneRegistry(lowered.Servers)))
	return lowered.Service, append(loadDiags, lowerer.diags.List()...)
}

// lowerBeforeLinks runs what lowerServiceSpec does short of resolving the
// links, which it returns pending in ServiceResult beside the finished registry. The
// diagnostics it returns are load's, and lowerer holds the rest.
func lowerBeforeLinks(t *testing.T, src string) (*lowerer, ServiceResult, ir.TypeRegistry, []ir.Diagnostic) {
	t.Helper()
	lowerer, loadDiags := loweredFor(t, src)
	lowerer.diags.AppendAll(schema.LowerComponentSchemas(t.Context(), lowerer.ctx.Context, lowerer.types, componentStatements(lowerer.ctx)))
	declared, authDiags := auth.LowerSecuritySchemes(lowerer.ctx)
	lowerer.diags.AppendAll(authDiags)

	lowered, svcDiags := LowerService(t.Context(), lowerer.ctx, lowerer.types, declared)
	lowerer.diags.AppendAll(svcDiags)
	reg, finished := lowerer.types.Finish(t.Context())
	lowerer.diags.AppendAll(finished)
	return lowerer, lowered, reg, loadDiags
}

// componentStatements yields each component schema of serviceContext's document
// under its name, as run hands them to schema.LowerComponentSchemas.
func componentStatements(serviceContext servicectx.Context) iter.Seq2[string, *schemaast.NormalizedSchema] {
	return func(yield func(string, *schemaast.NormalizedSchema) bool) {
		for name, js := range serviceContext.Doc.Components.GetSchemas().All() {
			if !yield(name, serviceContext.Statements().Of(js)) {
				return
			}
		}
	}
}
