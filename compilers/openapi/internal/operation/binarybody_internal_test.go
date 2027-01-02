// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package operation

import (
	"fmt"
	"strings"
	"testing"

	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx"
	"github.com/dexpace/morphic/compilers/openapi/internal/servicectx/servicectxtest"
)

// TestLeastOf_StopsAtOther holds leastOf to the least of its items and to the
// items it reads: none past the first reading as other, which no later one can
// lower, so a wide union one branch decides is read no further than that
// branch. No items read as the top.
func TestLeastOf_StopsAtOther(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		items []binaryKind
		want  binaryKind
		reads int
	}{
		{"none", nil, schemaBinary, 0},
		{"raw bytes alone", []binaryKind{schemaBinary, schemaBinary}, schemaBinary, 2},
		{"the least of open readings", []binaryKind{schemaUntyped, schemaBinary, schemaPlainString, schemaUntyped}, schemaPlainString, 4},
		{"other first", []binaryKind{schemaNotBinary, schemaBinary, schemaUntyped}, schemaNotBinary, 1},
		{"other among them", []binaryKind{schemaUntyped, schemaNotBinary, schemaPlainString, schemaBinary}, schemaNotBinary, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			reads := 0
			serviceContext := servicectxtest.Context(t, openapitest.EmptySpec, servicectx.Policy{})
			got := leastOf(serviceContext, tc.items, func(_ servicectx.Context, kind binaryKind) binaryKind {
				reads++
				return kind
			})
			assert.Equal(t, tc.want, got, "least")
			assert.Equal(t, tc.reads, reads, "items read")
		})
	}
}

// unionSchemas is a document whose component U is an anyOf of branches, and
// whose components C0 to C<uses-1> each name it through a $ref.
func unionSchemas(branches []string, uses int) string {
	var b strings.Builder
	b.WriteString("openapi: 3.1.0\ninfo: {title: T, version: \"1\"}\npaths: {}\ncomponents:\n  schemas:\n")
	fmt.Fprintf(&b, "    U: {anyOf: [%s]}\n", strings.Join(branches, ", "))
	for i := range uses {
		fmt.Fprintf(&b, "    C%d: {$ref: '#/components/schemas/U'}\n", i)
	}
	return b.String()
}

// readAs reads the component name of the document lowerer holds as a body,
// or as a part when part is set, through the branch reader of that reading,
// counting each branch read in reads.
func readAs(t *testing.T, lowerer *lowerer, name string, part bool, reads *int) binaryKind {
	t.Helper()
	js, ok := lowerer.ctx.Doc.Components.Schemas.Get(name)
	require.True(t, ok, name)
	read := readBranch
	if part {
		read = readPartBranch
	}
	return readSchema(lowerer.ctx, js, branchReading{part: part, read: func(serviceContext servicectx.Context, branch *oas3.JSONSchema[oas3.Referenceable]) binaryKind {
		*reads++
		return read(serviceContext, branch)
	}})
}

// TestReadSchema_ReadsAUnionOncePerRun holds the reads of a union's branches to
// one for each way the union is read, however many schemas name it: W branches
// make W reads whether one content or eight names the union, and W more when
// the union is read as a part, whose branches are read as a part's are. The two
// ways answer differently for a union holding a list of bytes, which a part
// reads through its elements and a body does not, so a reading kept for one way
// must not answer for the other, in either order.
func TestReadSchema_ReadsAUnionOncePerRun(t *testing.T) {
	t.Parallel()
	const width = 6
	stringValues := make([]string, width)
	for i := range stringValues {
		stringValues[i] = "{type: string}"
	}
	for _, uses := range []int{1, 8} {
		t.Run(fmt.Sprintf("%d contents", uses), func(t *testing.T) {
			t.Parallel()
			lowerer, _ := loweredFor(t, unionSchemas(stringValues, uses))
			reads := 0
			for i := range uses {
				readAs(t, lowerer, fmt.Sprintf("C%d", i), false, &reads)
			}
			assert.Equal(t, width, reads, "the union is read once as a body, whoever names it")
			readAs(t, lowerer, "C0", true, &reads)
			assert.Equal(t, 2*width, reads, "and once more as a part")
			readAs(t, lowerer, "C0", true, &reads)
			readAs(t, lowerer, "C0", false, &reads)
			assert.Equal(t, 2*width, reads, "and no more for a way it has been read")
		})
	}

	branches := []string{"{type: string, format: binary}", "{type: array, items: {type: string, format: binary}}"}
	fresh := func(part bool) binaryKind {
		lowerer, _ := loweredFor(t, unionSchemas(branches, 1))
		return readAs(t, lowerer, "C0", part, new(int))
	}
	body, part := fresh(false), fresh(true)
	require.NotEqual(t, body, part, "the union reads differently as a body and as a part")
	for _, order := range [][]bool{{false, true}, {true, false}} {
		lowerer, _ := loweredFor(t, unionSchemas(branches, 1))
		for _, asPart := range order {
			want := body
			if asPart {
				want = part
			}
			assert.Equal(t, want, readAs(t, lowerer, "C0", asPart, new(int)), "as a part: %v, after %v", asPart, order)
		}
	}
}
