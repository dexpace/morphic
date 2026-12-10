// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules_test

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/internal/ctxtest"
	"github.com/dexpace/morphic/ir"
)

// paramsMissingIn writes n parameter components, each missing its required
// `in` and its schema, so a check reading all of them finds 2n things wrong.
func paramsMissingIn(n int) string {
	var b strings.Builder
	b.WriteString("openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\ncomponents:\n  parameters:\n")
	for i := range n {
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
			Locate: func(pointer jsontext.Pointer) ir.Provenance { return ir.Provenance{Pointer: pointer} },
			Seen:   func(specrules.Kind, *yaml.Node) { read++ },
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
		return specrules.CheckFormat(ctx, &root, "3.1.0", specrules.Options{})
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
		}, specrules.Options{Start: specrules.Schema, Rows: rulesOf("3.1.0", draft04)}},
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
		{"rules after an extension", func(n int) string {
			return documentHead + "paths:\n  x-e: {a: {b: 1}}\n" +
				writtenTimes(n, "  /p%d/{missing}: {get: {responses: {'200': {description: ok}}}}\n")
		}, document},
		{"many dependencies", func(n int) string { return "{dependencies: {" + writtenTimes(n, "d%d: {type: string}, ") + "}}" },
			specrules.Options{Start: specrules.Schema, Rows: rulesOf("3.1.0", draft07)}},
		{"many dependencies judged where they are written, after a schema", func(n int) string {
			return "{dependencies: {a: {type: string}, " + writtenTimes(n, "l%[1]d: [x, x], s%[1]d: 1, ") + "}}"
		}, specrules.Options{Start: specrules.Schema, Rows: rulesOf("3.1.0", draft07)}},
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

// mostAfterRefusal checks doc once for each ask of its context a whole check
// makes, refused at that ask, and returns the most allocations a check made
// after its refusal.
func mostAfterRefusal(t *testing.T, doc string, opts specrules.Options) uint64 {
	t.Helper()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(doc), &root))
	opts.Locate = func(pointer jsontext.Pointer) ir.Provenance { return ir.Provenance{Pointer: pointer} }

	most, err := ctxtest.MostAllocatedAfterRefusal(t.Context(), func(ctx *ctxtest.Countdown) {
		specrules.NewChecker().Check(ctx, &root, "3.1.0", opts)
	})

	require.NoError(t, err)
	return most
}

// TestCheck_DoesNotReportReferencedOnceRefused pins that a cancel refused
// inside a Reference Object's extensions keeps Options.Referenced silent.
func TestCheck_DoesNotReportReferencedOnceRefused(t *testing.T) {
	t.Parallel()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(documentHead+
		"paths:\n  /a:\n    parameters:\n      - $ref: '#/components/parameters/P'\n        x-e: {a: {b: 1}}\n"), &root))
	whole := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 30}
	live := 0
	specrules.NewChecker().Check(whole, &root, "3.1.0", specrules.Options{
		Referenced: func(specrules.Kind, *yaml.Node) { live++ },
	})
	require.Equal(t, 1, live, "live, the reference is reported")

	for left := range whole.Calls {
		ctx := &ctxtest.Countdown{Context: t.Context(), Left: left}
		after := 0
		specrules.NewChecker().Check(ctx, &root, "3.1.0", specrules.Options{
			Referenced: func(specrules.Kind, *yaml.Node) {
				if ctx.Refused() {
					after++
				}
			},
		})
		assert.Zero(t, after, "ask %d of %d: Referenced called after refusal", left+1, whole.Calls)
	}
}

// TestCheckPending_StopsWalkingOnceRefused pins that CheckPending leaves its
// loop once the context is refused, calling Options.Skip on no remaining
// schema and resetting the path buffer for none.
func TestCheckPending_StopsWalkingOnceRefused(t *testing.T) {
	t.Parallel()
	doc := documentHead + "paths: {}\ncomponents:\n  schemas:\n" + writtenTimes(8, "    S%d: {type: string}\n")
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(doc), &root))
	var pending []specrules.Pending
	specrules.NewChecker().Check(t.Context(), &root, "3.1.0", specrules.Options{
		Later: func(item specrules.Pending) { pending = append(pending, item) },
	})
	require.Len(t, pending, 8)

	whole := &ctxtest.Countdown{Context: t.Context(), Left: 1 << 30}
	specrules.NewChecker().CheckPending(whole, pending, "3.1.0", specrules.Options{})
	require.Positive(t, whole.Calls)

	for left := range whole.Calls {
		ctx := &ctxtest.Countdown{Context: t.Context(), Left: left}
		skippedAfter := 0
		specrules.NewChecker().CheckPending(ctx, pending, "3.1.0", specrules.Options{
			Skip: func(specrules.Kind, *yaml.Node) bool {
				if ctx.Refused() {
					skippedAfter++
				}
				return false
			},
		})
		assert.Zero(t, skippedAfter, "ask %d of %d: Skip called after refusal", left+1, whole.Calls)
	}
}
