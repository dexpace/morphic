// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// keptShape writes the schema X of a document: `top` beside an allOf of n
// entries, entry(i) writing the i-th, so one shape varies how many keywords the
// entries keep and whether they write them alike.
func keptShape(n int, top string, entry func(i int) string) string {
	var builder strings.Builder
	builder.WriteString("openapi: 3.1.0\ninfo: {title: t, version: \"1\"}\npaths: {}\ncomponents:\n  schemas:\n    X:\n")
	builder.WriteString("      type: object\n" + top + "      allOf:\n")
	for i := range n {
		builder.WriteString("        - " + entry(i) + "\n")
	}
	return builder.String()
}

// TestEntryKeeps_KeepsTheSameKeysInEitherOrder pins that what an allOf's
// entries keep does not depend on the order the entries are written in: the
// keys kept apart are the same, and so are the entries kept whole, with the
// keywords they hold. A $ref entry naming nothing conjoins as two conjuncts,
// its reference and what it writes beside it, so each kept conjunct is read
// by the entry it was written in.
func TestEntryKeeps_KeepsTheSameKeysInEitherOrder(t *testing.T) {
	t.Parallel()
	entries := []string{
		"{ka: 1, kb: 1}", "{ka: 2, kc: 3}", "{kd: 4, ke: 5}", "{kb: 1, kf: 6}",
		"{$ref: '#/components/schemas/None', kg: 7, ka: 1}",
	}
	kept := func(order []string) map[string][]string {
		t.Helper()
		lowerer, _ := LoweredFor(t, keptShape(len(order), "      kz: 9\n", func(i int) string { return order[i] }))
		for name, schemaStatement := range lowerer.Schemas() {
			if name != "X" {
				continue
			}
			comp := readAllOf(lowerer.Ctx, schemaStatement.Schema, "/components/schemas/X")
			out := map[string][]string{}
			for _, keptEntry := range comp.kept {
				written, cut := strings.CutPrefix(string(keptEntry.entry.pointer), "/components/schemas/X/allOf/")
				index, err := strconv.Atoi(strings.SplitN(written, "/", 2)[0])
				require.True(t, cut && err == nil && index < len(order), "%s is an entry written", keptEntry.entry.pointer)
				entry := strings.TrimSpace(order[index])
				out[entry] = append(out[entry], fmt.Sprint(keptEntry.own, keptEntry.whole, keptEntry.reason))
				slices.Sort(out[entry])
			}
			return out
		}
		require.Fail(t, "the document declares no schema X")
		return nil
	}
	forward := slices.Clone(entries)
	backward := slices.Clone(entries)
	slices.Reverse(backward)
	assert.Equal(t, kept(forward), kept(backward))
	require.Len(t, kept(forward), len(entries), "each entry is told apart")
}
