// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules_test

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/internal/costtest"
	"github.com/dexpace/morphic/internal/ctxtest"
	"github.com/dexpace/morphic/ir"
)

// paramsMissingIn writes n parameter components, each missing its required
// `in` and its schema, so a check reading all of them finds 2n things wrong.
func paramsMissingIn(count int) string {
	var b strings.Builder
	b.WriteString("openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\ncomponents:\n  parameters:\n")
	for i := range count {
		fmt.Fprintf(&b, "    P%d: {name: p%d}\n", i, i)
	}
	return b.String()
}

// TestCheck_StopsSilentlyOnceTheContextIsDone pins the check's context, asked
// before each object it reads: cancelled partway, the check reads no further
// object and says nothing of having stopped, since what stopped it is no
// finding about the document, where running out of its budget is.
func TestCheck_StopsSilentlyOnceTheContextIsDone(t *testing.T) {
	t.Parallel()
	const n = 50
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(paramsMissingIn(n)), &root))
	check := func(ctx context.Context) ([]ir.Diagnostic, int) {
		read := 0
		diags := specrules.NewChecker().Check(ctx, &root, "3.1.0", specrules.Options{
			Locate:          func(pointer jsontext.Pointer) ir.Provenance { return ir.Provenance{Pointer: pointer} },
			OnObjectVisited: func(specrules.Kind, *yaml.Node) { read++ },
		})
		return diags, read
	}
	live, readLive := check(t.Context())
	require.Len(t, live, 2*n, "live, every parameter is read and found wanting")

	ctx := &ctxtest.Countdown{Context: t.Context(), Left: 10}
	stopped, read := check(ctx)

	assert.Less(t, read, readLive)
	assert.LessOrEqual(t, read, 10, "no object is read once the context refuses")
	assert.Less(t, len(stopped), 2*n)
	for _, diagnostic := range stopped {
		assert.NotEqual(t, diag.BudgetExceeded, diagnostic.Code, "a stop is no budget crossed")
	}
}

// TestCheckFormat_StopsSilentlyOnceTheContextIsDone pins the format check's
// context: a walk it cuts short, the first or the second, ends the check with
// nothing found, rather than with the report of a budget it did not cross.
func TestCheckFormat_StopsSilentlyOnceTheContextIsDone(t *testing.T) {
	t.Parallel()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("x-e:\n  ? [k]\n  : 1\n"), &root))
	format := func(ctx context.Context) []ir.Diagnostic {
		return specrules.CheckMappingSyntax(ctx, &root, "3.1.0", specrules.Options{})
	}
	whole := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 30}
	require.NotEmpty(t, format(whole), "live, the key that is no string is found")

	for left := range whole.Calls {
		t.Run(fmt.Sprintf("refused from ask %d", left+1), func(t *testing.T) {
			t.Parallel()

			got := format(&ctxtest.Countdown{Context: t.Context(), Left: left})

			assert.Empty(t, got)
		})
	}
}

// TestCheck_DoesNextToNothingOnceItRefusesACancel cancels a check at every ask
// of its context, at two sizes of each document, and requires the most
// allocations it makes after the refusal not to grow with the document. Each
// document is wide or deep where one loop of the walk runs, so a loop whose
// steps build anything once its context refuses grows the count: a pointer, a
// finding or a schema handed back for each entry left, at every depth held
// open.
//
// It runs alone, since the allocation counts are the process's.
func TestCheck_DoesNextToNothingOnceItRefusesACancel(t *testing.T) {
	const size = 16
	document := specrules.Options{}
	schema := specrules.Options{Start: specrules.Schema}
	for _, tc := range []struct {
		name  string
		write func(n int) string
		opts  specrules.Options
	}{
		{"nested schemas", func(n int) string {
			return strings.Repeat("{type: object, description: d, properties: {p: ", n) + "{}" + strings.Repeat("}}", n)
		}, schema},
		{"a keyword a later dialect added, nested", func(n int) string {
			return strings.Repeat("{$defs: {a: ", n) + "{}" + strings.Repeat("}, examples: 5}", n)
		}, specrules.Options{Start: specrules.Schema, DefaultSchemaRules: rulesOf("3.1.0", draft04)}},
		{"many components", paramsMissingIn, document},
		{"many servers", func(n int) string {
			return documentHead + "paths: {}\nservers:\n" + writtenTimes(n, "  - {url: /s%d, description: d}\n")
		}, document},
		{"many paths", func(n int) string { return documentHead + "paths:\n" + writtenTimes(n, "  /p%d: {summary: s}\n") }, document},
		{"a callback whose keys are no expression", func(n int) string {
			return documentHead + "paths: {}\ncomponents:\n  callbacks:\n    C:\n" + writtenTimes(n, "      '{k%d': {summary: s}\n")
		}, document},
		{"many unknown keys", func(n int) string {
			return documentHead + "paths: {}\ncomponents: {schemas: {A: {type: string}}}\n" + writtenTimes(n, "u%d: 1\n")
		}, document},
		{"many extensions", func(n int) string { return documentHead + "paths: {}\n" + writtenTimes(n, "x-e%d: {a: {b: 1}}\n") }, document},
		{"rules after an extension", func(count int) string {
			return documentHead + "paths:\n  x-e: {a: {b: 1}}\n" +
				writtenTimes(count, "  /p%d/{missing}: {get: {responses: {'200': {description: ok}}}}\n")
		}, document},
		{"many dependencies", func(n int) string { return "{dependencies: {" + writtenTimes(n, "d%d: {type: string}, ") + "}}" },
			specrules.Options{Start: specrules.Schema, DefaultSchemaRules: rulesOf("3.1.0", draft07)}},
		{"many dependencies judged where they are written, after a schema", func(n int) string {
			return "{dependencies: {a: {type: string}, " + writtenTimes(n, "l%[1]d: [x, x], s%[1]d: 1, ") + "}}"
		}, specrules.Options{Start: specrules.Schema, DefaultSchemaRules: rulesOf("3.1.0", draft07)}},
		{"a wide value read as none of the table's objects", func(n int) string {
			return "{examples: [{" + writtenTimes(n, "k%d: {a: 1}, ") + "}]}"
		}, schema},
	} {
		t.Run(tc.name, func(t *testing.T) {
			small := mostAfterRefusal(t, tc.write(size), tc.opts)
			large := mostAfterRefusal(t, tc.write(2*size), tc.opts)

			assert.LessOrEqual(t, large, small+allocationNoise,
				"%d allocations after a refusal at size %d, %d at size %d", large, 2*size, small, size)
		})
	}
}

// allocationNoise is how many more allocations a check of the larger document
// may make after a refusal for no growth of its own: two, as ten runs in each
// build the gate and the race job run measured none, where a loop that went on
// through what it has left adds one or more for each of size entries.
const allocationNoise = 2

// documentHead opens an OpenAPI 3.1 document with the fields it requires but
// its paths.
const documentHead = "openapi: 3.1.0\ninfo: {title: t, version: '1'}\n"

// writtenTimes writes format n times, the i-th time with i as its one verb.
func writtenTimes(n int, format string) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, format, i)
	}
	return b.String()
}

// growingExplicitKeys writes count explicit YAML mapping entries whose key
// lengths double across entries so pushing later keys onto the path buffer
// would reallocate repeatedly if a loop kept running after a cancel.
func growingExplicitKeys(indent, prefix, value string, count int) string {
	var builder strings.Builder
	for index := range count {
		key := prefix + strings.Repeat("a", 1<<(index+4))
		fmt.Fprintf(&builder, "%s? %s\n%s: %s\n", indent, key, indent, value)
	}
	return builder.String()
}

// mostAfterRefusal checks doc once for each ask of its context a whole check
// makes, refused at that ask, and returns the most allocations a check made
// after its refusal.
func mostAfterRefusal(t *testing.T, doc string, opts specrules.Options) uint64 {
	t.Helper()
	costtest.UseOneProcessor(t)
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(doc), &root))
	opts.Locate = func(pointer jsontext.Pointer) ir.Provenance { return ir.Provenance{Pointer: pointer} }

	most, err := ctxtest.MaxHeapAllocsAfterCancel(t.Context(), func(ctx *ctxtest.Countdown) {
		specrules.NewChecker().Check(ctx, &root, "3.1.0", opts)
	})

	require.NoError(t, err)
	return most
}

// TestCheck_InvokesNoCallbackOnceRefused sweeps every callback field Options
// declares (verified by reflection) across Check and CheckPending — maps,
// lists, references, rules, deferred schemas (OnDeferredSchema), and skipped objects
// (Skip returning false or true) — refusing each ask from the first
// (pre-cancelled, Left: 0) onward, and requires no callback to fire once the
// context has refused (nor on Left: 0 at all).
func TestCheck_InvokesNoCallbackOnceRefused(t *testing.T) {
	t.Parallel()
	parse := func(source string) *yaml.Node {
		var root yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(source), &root))
		return &root
	}
	nestedSchemaDoc := parse(documentHead + "paths: {}\ncomponents:\n  schemas:\n    Root:\n      type: object\n      properties:\n" +
		writtenTimes(8, "        p%d: {type: string}\n"))
	var nestedPending []specrules.Pending
	specrules.NewChecker().Check(t.Context(), nestedSchemaDoc, "3.1.0", specrules.Options{
		OnDeferredSchema: func(item specrules.Pending) { nestedPending = append(nestedPending, item) },
	})
	require.Len(t, nestedPending, 1)

	flatSchemaDoc := parse(documentHead + "paths: {}\ncomponents:\n  schemas:\n" + writtenTimes(8, "    S%d: {type: string}\n"))
	var flatPending []specrules.Pending
	specrules.NewChecker().Check(t.Context(), flatSchemaDoc, "3.1.0", specrules.Options{
		OnDeferredSchema: func(item specrules.Pending) { flatPending = append(flatPending, item) },
	})
	require.Len(t, flatPending, 8)

	paramMapDoc := parse(documentHead + "paths: {}\ncomponents:\n  parameters:\n" +
		writtenTimes(8, "    P%d: {name: p%d, in: query, schema: {type: string}}\n"))
	serverListDoc := parse(documentHead + "paths: {}\nservers:\n" + writtenTimes(8, "  - {url: /s%d}\n"))
	schemaRootDoc := parse("{type: object, properties: {a: {type: string}, b: {type: string}}}")
	refWithExtDoc := parse(documentHead + "paths:\n  /a:\n    parameters:\n      - $ref: '#/components/parameters/P'\n        x-e: {a: {b: 1}}\n")
	rulesAfterExtDoc := parse(documentHead + "paths:\n  x-e: {a: {b: 1}}\n  /p/{missing}: {get: {responses: {'200': {description: ok}}}}\n")

	type runCase struct {
		name     string
		callback string
		minAsks  int
		run      func(ctx *ctxtest.Countdown, record func())
	}
	cases := []runCase{
		{
			name:     "Locate on rules after an extension",
			callback: "Locate",
			minAsks:  1,
			run: func(ctx *ctxtest.Countdown, record func()) {
				specrules.NewChecker().Check(ctx, rulesAfterExtDoc, "3.1.0", specrules.Options{
					Locate: func(pointer jsontext.Pointer) ir.Provenance { record(); return ir.Provenance{Pointer: pointer} },
				})
			},
		},
		{
			name:     "OnObjectVisited on map entries",
			callback: "OnObjectVisited",
			minAsks:  1,
			run: func(ctx *ctxtest.Countdown, record func()) {
				specrules.NewChecker().Check(ctx, paramMapDoc, "3.1.0", specrules.Options{
					OnObjectVisited: func(specrules.Kind, *yaml.Node) { record() },
				})
			},
		},
		{
			name:     "OnValueValidated on shared map entries",
			callback: "OnValueValidated",
			minAsks:  1,
			run: func(ctx *ctxtest.Countdown, record func()) {
				specrules.NewChecker().Check(ctx, paramMapDoc, "3.1.0", specrules.Options{
					Shared:           true,
					OnValueValidated: func(*yaml.Node, bool) { record() },
				})
			},
		},
		{
			name:     "Referenced after a reference extension",
			callback: "Referenced",
			minAsks:  1,
			run: func(ctx *ctxtest.Countdown, record func()) {
				specrules.NewChecker().Check(ctx, refWithExtDoc, "3.1.0", specrules.Options{
					Referenced: func(specrules.Kind, *yaml.Node) { record() },
				})
			},
		},
		{
			name:     "SchemaRulesAtRoot on nested schemas",
			callback: "SchemaRulesAtRoot",
			minAsks:  1,
			run: func(ctx *ctxtest.Countdown, record func()) {
				specrules.NewChecker().Check(ctx, schemaRootDoc, "3.1.0", specrules.Options{
					Start:             specrules.Schema,
					SchemaRulesAtRoot: func(jsontext.Pointer) (specrules.SchemaRules, bool) { record(); return specrules.SchemaRules{}, false },
				})
			},
		},
		{
			name:     "Skip on map entries",
			callback: "Skip",
			minAsks:  1,
			run: func(ctx *ctxtest.Countdown, record func()) {
				specrules.NewChecker().Check(ctx, paramMapDoc, "3.1.0", specrules.Options{
					Skip: func(specrules.Kind, *yaml.Node) bool { record(); return false },
				})
			},
		},
		{
			name:     "Skip on list entries",
			callback: "Skip",
			minAsks:  1,
			run: func(ctx *ctxtest.Countdown, record func()) {
				specrules.NewChecker().Check(ctx, serverListDoc, "3.1.0", specrules.Options{
					Skip: func(specrules.Kind, *yaml.Node) bool { record(); return false },
				})
			},
		},
		{
			name:     "Skip on CheckPending outer loop",
			callback: "Skip",
			minAsks:  8,
			run: func(ctx *ctxtest.Countdown, record func()) {
				specrules.NewChecker().CheckPending(ctx, flatPending, "3.1.0", specrules.Options{
					Skip: func(specrules.Kind, *yaml.Node) bool { record(); return false },
				})
			},
		},
		{
			name:     "Skip on CheckPending nested properties",
			callback: "Skip",
			minAsks:  1,
			run: func(ctx *ctxtest.Countdown, record func()) {
				specrules.NewChecker().CheckPending(ctx, nestedPending, "3.1.0", specrules.Options{
					Skip: func(specrules.Kind, *yaml.Node) bool { record(); return false },
				})
			},
		},
		{
			name:     "Skip returning true on CheckPending",
			callback: "Skip",
			minAsks:  8,
			run: func(ctx *ctxtest.Countdown, record func()) {
				specrules.NewChecker().CheckPending(ctx, flatPending, "3.1.0", specrules.Options{
					Skip: func(specrules.Kind, *yaml.Node) bool { record(); return true },
				})
			},
		},
		{
			name:     "OnDeferredSchema on Start Schema",
			callback: "OnDeferredSchema",
			minAsks:  1,
			run: func(ctx *ctxtest.Countdown, record func()) {
				specrules.NewChecker().Check(ctx, schemaRootDoc, "3.1.0", specrules.Options{
					Start:            specrules.Schema,
					OnDeferredSchema: func(specrules.Pending) { record() },
				})
			},
		},
		{
			name:     "OnDeferredSchema on components schemas map",
			callback: "OnDeferredSchema",
			minAsks:  10,
			run: func(ctx *ctxtest.Countdown, record func()) {
				specrules.NewChecker().Check(ctx, flatSchemaDoc, "3.1.0", specrules.Options{
					OnDeferredSchema: func(specrules.Pending) { record() },
				})
			},
		},
	}

	var declared []string
	optionsType := reflect.TypeFor[specrules.Options]()
	for field := range optionsType.Fields() {
		if field.Type.Kind() == reflect.Func {
			declared = append(declared, field.Name)
		}
	}
	covered := make([]string, 0, len(cases))
	for _, tc := range cases {
		covered = append(covered, tc.callback)
	}
	slices.Sort(declared)
	slices.Sort(covered)
	require.Equal(t, declared, slices.Compact(covered), "sweep must cover every callback field Options declares")

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			whole := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 30}
			liveCalls := 0
			tc.run(whole, func() { liveCalls++ })
			require.Positive(t, liveCalls, "live run must exercise the callback")
			require.GreaterOrEqual(t, whole.Calls, tc.minAsks, "live run must ask the context")

			for left := range whole.Calls {
				ctx := &ctxtest.Countdown{Context: t.Context(), Left: left}
				totalCalls, callsAfterRefusal := 0, 0
				tc.run(ctx, func() {
					totalCalls++
					if ctx.Canceled() {
						callsAfterRefusal++
					}
				})
				assert.Zero(t, callsAfterRefusal, "ask %d of %d: callback fired after refusal", left+1, whole.Calls)
				assert.Equal(t, left+1, ctx.Calls, "ask %d of %d: context asked again after refusal", left+1, whole.Calls)
				if left == 0 {
					assert.True(t, ctx.Canceled(), "pre-cancelled context must be asked")
					assert.Zero(t, totalCalls, "pre-cancelled context must invoke no callback")
				}
			}
		})
	}
}

// TestCheck_GrowsNoPathBufferOnceRefused pins that loops pushing keys or
// indices onto the walker's path buffer (map fields, extensions, raw mappings
// and raw sequences) leave immediately once cancelled, so remaining entries
// cause zero buffer reallocations. It runs alone, as allocation counts are the
// process's.
func TestCheck_GrowsNoPathBufferOnceRefused(t *testing.T) {
	document := specrules.Options{}
	schema := specrules.Options{Start: specrules.Schema}
	for _, tc := range []struct {
		name string
		doc  string
		opts specrules.Options
	}{
		{
			name: "map field",
			doc:  documentHead + "paths: {}\ncomponents:\n  parameters:\n" + growingExplicitKeys("    ", "P", "{name: p, in: query, schema: {type: string}}", 10),
			opts: document,
		},
		{
			name: "extensions",
			doc:  documentHead + "paths: {}\n" + growingExplicitKeys("", "x-e", "{a: {b: 1}}", 10),
			opts: document,
		},
		{
			name: "raw mapping",
			doc:  "examples:\n  -\n" + growingExplicitKeys("    ", "k", "{a: 1}", 10),
			opts: schema,
		},
		{
			name: "raw sequence",
			doc:  documentHead + "paths: {}\nx-aaaaaaaaaaa: [" + strings.Repeat("{a: 1}, ", 20) + "]\n",
			opts: document,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			most := mostAfterRefusal(t, tc.doc, tc.opts)
			assert.Zero(t, most,
				"%d allocations after a refusal (remaining entries should not reallocate path)", most)
		})
	}
}

// TestCheck_BudgetWithSkipAsksContextOnceAndKeepsOpenFrames pins that
// Options.Skip neither doubles context asks on a live run nor calls Skip or
// asks the context once the work budget stops the walk, so a context cancelled
// after BudgetExceeded does not suppress open-frame diagnostics.
func TestCheck_BudgetWithSkipAsksContextOnceAndKeepsOpenFrames(t *testing.T) {
	t.Parallel()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(documentHead+
		"paths: {}\nunknownKey: 1\ncomponents:\n  parameters:\n"+
		writtenTimes(8, "    P%d: {name: p%d, in: query, schema: {type: string}}\n")), &root))

	liveNoSkip := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 30}
	specrules.NewChecker().Check(liveNoSkip, &root, "3.1.0", specrules.Options{})
	liveWithSkip := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 30}
	specrules.NewChecker().Check(liveWithSkip, &root, "3.1.0", specrules.Options{
		Skip: func(specrules.Kind, *yaml.Node) bool { return false },
	})
	assert.Equal(t, liveNoSkip.Calls, liveWithSkip.Calls, "Options.Skip must not double context asks")

	limit := budget.AtMost(4)
	budgetNoSkip := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 30}
	diagsNoSkip := specrules.NewChecker().Check(budgetNoSkip, &root, "3.1.0", specrules.Options{Budget: limit})
	require.Equal(t, 5, budgetNoSkip.Calls, "budget of 4 asks four objects and stops on the fifth")
	require.Len(t, diagsNoSkip, 2, "open Document frame still reports unknownKey beside BudgetExceeded")

	// Refuse any ask past the five needed to reach BudgetExceeded: a walker
	// that kept asking ctx.Err after BudgetExceeded would flip cancelled=true
	// and drop unknownKey on the open Document frame.
	budgetWithSkip := &ctxtest.Countdown{Context: t.Context(), Left: 5}
	skipCalls := 0
	diagsWithSkip := specrules.NewChecker().Check(budgetWithSkip, &root, "3.1.0", specrules.Options{
		Budget: limit,
		Skip:   func(specrules.Kind, *yaml.Node) bool { skipCalls++; return false },
	})
	assert.Equal(t, budgetNoSkip.Calls, budgetWithSkip.Calls, "no context ask after BudgetExceeded")
	assert.False(t, budgetWithSkip.Canceled(), "context must not be refused after BudgetExceeded")
	assert.LessOrEqual(t, skipCalls, 5, "Skip must not be called on siblings after BudgetExceeded")
	assert.Len(t, diagsWithSkip, len(diagsNoSkip), "open-frame diagnostics must survive BudgetExceeded with Skip")
}

// TestCheck_BudgetWithLaterStopsBeforeLaterAndKeepsOpenFrames pins that once a
// check crosses its work budget, Options.OnDeferredSchema is neither invoked on remaining
// schemas nor bypasses the stopped guard when the context cancels afterwards,
// while open-frame findings still report.
func TestCheck_BudgetWithLaterStopsBeforeLaterAndKeepsOpenFrames(t *testing.T) {
	t.Parallel()
	const document = documentHead + `paths: {}
components:
  requestBodies:
    Body:
      content:
        application/json:
          examples:
            e1: {summary: a}
            e2: {summary: b}
            e3: {summary: c}
          itemSchema: {type: string}
`
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(document), &root))

	// Exhaust budget on e2 (7th object spent, 8th crosses budget) before
	// MediaType's addedLater loop reaches itemSchema.
	limit := budget.AtMost(7)
	ctx := &ctxtest.Countdown{Context: t.Context(), Left: 8}
	var laterCalls int
	diagnostics := specrules.NewChecker().Check(ctx, &root, "3.1.0", specrules.Options{
		Budget:           limit,
		OnDeferredSchema: func(specrules.Pending) { laterCalls++ },
	})
	assert.Equal(t, 8, ctx.Calls, "no context ask after BudgetExceeded")
	assert.False(t, ctx.Canceled(), "context must not be canceled after BudgetExceeded")
	assert.Zero(t, laterCalls, "Options.OnDeferredSchema must not run once the walk stopped at its budget")
	assert.Len(t, diagnostics, 2, "open MediaType frame still reports later-version itemSchema beside BudgetExceeded")
}

// TestCheck_RawValueStopsWithoutReportingOnceTheContextIsDone pins charge's
// context check inside raw values (extensions and examples read as no OpenAPI
// object): a live check asks once per raw container and reports every repeated
// key, whereas cancelling partway stops with fewer findings and no
// BudgetExceeded.
func TestCheck_RawValueStopsWithoutReportingOnceTheContextIsDone(t *testing.T) {
	t.Parallel()
	const containers = 12
	var source strings.Builder
	source.WriteString(documentHead + "paths: {}\nx-raw:\n")
	for index := range containers {
		fmt.Fprintf(&source, "  k%d: {a: 1, a: 2}\n", index)
	}
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(source.String()), &root))

	options := specrules.Options{
		Locate: func(pointer jsontext.Pointer) ir.Provenance { return ir.Provenance{Pointer: pointer} },
	}
	whole := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 30}
	live := specrules.NewChecker().Check(whole, &root, "3.1.0", options)
	require.Len(t, live, containers, "live, every raw mapping reports its repeated key")
	require.GreaterOrEqual(t, whole.Calls, containers+3, "every raw container asks the context")

	// Cancel partway through the raw mappings (after Document, Info, Paths,
	// x-raw, and two of its child mappings).
	stopped := specrules.NewChecker().Check(&ctxtest.Countdown{Context: t.Context(), Left: 6}, &root, "3.1.0", options)
	assert.Less(t, len(stopped), containers, "raw value walk stops once the context refuses")
	for _, diagnostic := range stopped {
		assert.NotEqual(t, diag.BudgetExceeded, diagnostic.Code, "a cancel in a raw value is no budget crossed")
	}
}

// TestCheck_BudgetInRawValueStopsBeforeContextCheckAndKeepsOpenFrames pins
// that charge checks stopped before ctx.Err: once rawRepeats exhausts the
// work budget, remaining raw siblings ask no further context checks, so a
// later cancel does not suppress open-frame rules on the enclosing object.
func TestCheck_BudgetInRawValueStopsBeforeContextCheckAndKeepsOpenFrames(t *testing.T) {
	t.Parallel()
	const document = documentHead + `paths:
  x-raw:
    k0: {a: 1}
    k1: {a: 1}
    k2: {a: 1}
  /p/{missing}:
    get:
      responses:
        '200': {description: ok}
`
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(document), &root))

	// Budget of 8 spends up through x-raw/k0 and crosses budget on x-raw/k1
	// (9th ask); k2 must hit stopped before ctx.Err so Paths' template-param
	// rule still reports the missing path parameter.
	ctx := &ctxtest.Countdown{Context: t.Context(), Left: 9}
	diagnostics := specrules.NewChecker().Check(ctx, &root, "3.1.0", specrules.Options{
		Budget: budget.AtMost(8),
		Locate: func(pointer jsontext.Pointer) ir.Provenance { return ir.Provenance{Pointer: pointer} },
	})
	assert.Equal(t, 9, ctx.Calls, "no context ask on remaining raw siblings after BudgetExceeded")
	assert.False(t, ctx.Canceled(), "context must not be refused after BudgetExceeded in raw value")
	require.Len(t, diagnostics, 2, "open Paths frame still reports missing path parameter beside BudgetExceeded")
	assert.Equal(t, diag.BudgetExceeded, diagnostics[0].Code)
}

// TestCheck_SkipIsAskedOnlyForMappings pins Options.Skip's contract that it is
// invoked only for mapping nodes, never for boolean schemas or scalar values.
func TestCheck_SkipIsAskedOnlyForMappings(t *testing.T) {
	t.Parallel()
	const document = documentHead + `paths: {}
components:
  schemas:
    Bool: true
    Bad: 5
    Obj: {type: string}
`
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(document), &root))

	var nonMappingSkips, mappingSkips int
	specrules.NewChecker().Check(t.Context(), &root, "3.1.0", specrules.Options{
		Skip: func(_ specrules.Kind, node *yaml.Node) bool {
			if node.Kind == yaml.MappingNode {
				mappingSkips++
			} else {
				nonMappingSkips++
			}
			return false
		},
	})
	assert.Positive(t, mappingSkips, "mappings still consult Options.Skip")
	assert.Zero(t, nonMappingSkips, "boolean and scalar schemas must not consult Options.Skip")
}
