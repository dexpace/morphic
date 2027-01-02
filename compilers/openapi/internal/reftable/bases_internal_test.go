// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package reftable

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
)

// basesSpec is a source whose schemas start resources an $id names at several
// depths, relative and absolute, beside an $id naming its own document, a
// property named $id, an $id a merge brings in, raw YAML holding one and a key
// a pointer escapes; o.yaml is a document of schemas holding them too.
const basesSpec = `openapi: 3.1.0
info: {title: t, version: '1'}
paths: {}
x-raw: {$id: 'https://x.test/raw', k: {type: string}}
x-base: &base {$id: 'https://x.test/merged', type: object}
components:
  schemas:
    A:
      $id: 'https://x.test/a/'
      properties:
        b:
          $id: 'b.json'
          properties:
            c: {$id: '/abs.json', items: {type: string}}
            d: {type: string}
        $id: {type: string}
        a~/b: {$id: 'esc.json'}
    Same: {$id: 'spec.yaml', properties: {q: {type: string}}}
    M: {<<: *base, properties: {r: {type: string}}}
    O: {$ref: 'o.yaml#/S'}
    L: {allOf: [{$id: 'https://x.test/l', not: {$ref: '#/$defs/n'}}, {properties: {x: {type: string}}}]}
`

// basesTable binds basesSpec, o.yaml beside it.
func basesTable(t *testing.T) *ReferenceTargetTable {
	t.Helper()
	docs := map[string]string{"o.yaml": "S: {$id: 'https://x.test/o', a: {b: {$id: 'p.json', c: {type: string}}}}\nT: [{$id: u.json}]\n"}
	cfg := Config{Self: "spec.yaml", Open: func(name, _ string) (*yaml.Node, error) {
		src, ok := docs[name]
		if !ok {
			return nil, errors.New("no such document")
		}
		var node yaml.Node
		return &node, yaml.Unmarshal([]byte(src), &node)
	}}
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(basesSpec), &root))
	table := Build(t.Context(), &root, cfg)
	require.Len(t, table.docs, 2, "o.yaml is read")
	return table
}

// positionsOf is every position of document id as a pointer walk reads it,
// merged keys among them, then, for each of the first ones, a position past it
// and its pointer spelled with no leading '/', which is not valid.
func positionsOf(table *ReferenceTargetTable, id DocID) []DocumentPointer {
	view := yamltree.New()
	var out []DocumentPointer
	var walk func(node *yaml.Node, at jsontext.Pointer, depth int)
	walk = func(node *yaml.Node, at jsontext.Pointer, depth int) {
		node = yamltree.Deref(node)
		if node == nil || depth > 12 {
			return
		}
		out = append(out, DocumentPointer{Doc: id, Pointer: at})
		switch node.Kind {
		case yaml.MappingNode:
			for _, pair := range view.MappingPairs(node) {
				walk(pair.Val, jsonpointer.Append(at, pair.Key), depth+1)
			}
		case yaml.SequenceNode:
			for i, child := range node.Content {
				walk(child, jsonpointer.Append(at, strconv.Itoa(i)), depth+1)
			}
		default:
		}
	}
	walk(table.docs[id].Root, "", 0)
	for _, documentPointer := range slices.Clone(out[:min(len(out), 12)]) {
		out = append(out, DocumentPointer{Doc: id, Pointer: jsonpointer.Append(documentPointer.Pointer, "missing", "deeper")},
			DocumentPointer{Doc: id, Pointer: jsontext.Pointer(strings.TrimPrefix(string(documentPointer.Pointer), "/"))})
	}
	return out
}

// draft4ID is the `$schema` value naming JSON Schema draft 4.
const draft4ID = "http://json-schema.org/draft-04/schema#"

// draftDialect reads a schema naming draft 4 as the load phase does: its
// identifier `id`, ignored beside a `$ref`, fragment identifiers, and
// `definitions`, `dependencies` and lists of items holding schemas.
func draftDialect(_, dialect string) DialectRule {
	if dialect == draft4ID {
		return DialectRule{Keyword: "id", Fragments: true, Definitions: true, Dependencies: true, PlainNames: true,
			Tuples: true, IgnoresRefFields: true}
	}
	return DialectRule{}
}

// dialectsTable binds a source whose schemas name dialects: draft 4 roots
// writing `id`, one beside a `$ref`, `definitions` and a tuple, a draft 4
// root a 2020-12 root holds, and a 2020-12 schema a draft 4 root holds.
func dialectsTable(t *testing.T) *ReferenceTargetTable {
	t.Helper()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\n"+
		"components:\n  schemas:\n"+
		"    D: {$schema: '"+draft4ID+"', id: 'https://x.test/d/', definitions: {E: {id: 'e.json', items: [{id: 'f.json'}]}},\n"+
		"      properties: {r: {id: 'https://x.test/elsewhere/', $ref: 'e.json'}, s: {$schema: 'https://json-schema.org/draft/2020-12/schema', $id: 's.json', $ref: 'e.json'},\n"+
		"        t: {$schema: 'https://json-schema.org/draft/2020-12/schema', $id: 't.json', properties: {u: {$id: 'u.json'}}}}}\n"+
		"    N: {$schema: 'https://json-schema.org/draft/2020-12/schema', $id: 'https://x.test/n/',\n"+
		"      properties: {d: {$schema: '"+draft4ID+"', id: 'g.json', properties: {h: {id: 'h.json', $ref: '#'}}}}}\n"), &root))
	return Build(t.Context(), &root, Config{Self: "spec.yaml", Dialect: draftDialect})
}

// reversed is a copy of ps, last first.
func reversed(ps []DocumentPointer) []DocumentPointer {
	out := slices.Clone(ps)
	slices.Reverse(out)
	return out
}

// TestBases_AnswerAsAWalkFromTheRoot holds what a remembered walk answers to a
// walk from the document's root (resources.holding), at every position of each
// fixture and asked in several orders, since what is remembered depends on what
// was asked before: every resource, its root and its URI, and whether it is
// known. The fixtures add, to basesTable's, schemas read in the dialects they
// and their document name, an $id merged past the merge bound, one past the
// pointer segments a walk follows, and a root that is no node.
func TestBases_AnswerAsAWalkFromTheRoot(t *testing.T) {
	t.Parallel()
	for name, fixture := range map[string]func(*testing.T) (*ReferenceTargetTable, []DocumentPointer){
		"resources": func(t *testing.T) (*ReferenceTargetTable, []DocumentPointer) {
			table := basesTable(t)
			return table, append(positionsOf(table, Source), positionsOf(table, 1)...)
		},
		"merged past the bound": func(t *testing.T) (*ReferenceTargetTable, []DocumentPointer) {
			var b strings.Builder
			b.WriteString("x-c0: &c0 {$id: 'https://x.test/m', properties: {q: {type: string}}}\n")
			for i := 1; i <= 70; i++ {
				fmt.Fprintf(&b, "x-c%d: &c%d {<<: *c%d}\n", i, i, i-1)
			}
			b.WriteString("components:\n  schemas:\n    A: {<<: *c70, properties: {q: {type: string}}}\n    B: {<<: *c10}\n")
			table := sourceTable(t, b.String())
			return table, positionsOf(table, Source)
		},
		"past the segment bound": func(t *testing.T) (*ReferenceTargetTable, []DocumentPointer) {
			const levels = yamltree.MaxPointerSegments/2 + 10
			table := sourceTable(t, "components: {schemas: {A: "+strings.Repeat("{properties: {p: ", levels)+
				"{$id: 'deep.json'}"+strings.Repeat("}}", levels)+"}}\n")
			var out []DocumentPointer
			at := jsontext.Pointer("/components/schemas/A")
			for i := range levels {
				if at = jsonpointer.Append(at, "properties", "p"); i%100 == 0 || i == levels-1 {
					out = append(out, DocumentPointer{Pointer: at})
				}
			}
			return table, out
		},
		"dialects": func(t *testing.T) (*ReferenceTargetTable, []DocumentPointer) {
			table := dialectsTable(t)
			return table, positionsOf(table, Source)
		},
		"a document's dialect": func(t *testing.T) (*ReferenceTargetTable, []DocumentPointer) {
			var root yaml.Node
			require.NoError(t, yaml.Unmarshal([]byte("openapi: 3.1.0\ninfo: {title: t, version: '1'}\n"+
				"jsonSchemaDialect: '"+draft4ID+"'\npaths: {}\ncomponents:\n  schemas:\n"+
				"    A: {id: 'https://x.test/a/', definitions: {B: {id: 'b.json'}}, properties: {r: {id: 'x/', $ref: 'b.json'}}}\n"),
				&root))
			table := Build(t.Context(), &root, Config{Self: "spec.yaml", Dialect: draftDialect})
			return table, positionsOf(table, Source)
		},
		"no root": func(t *testing.T) (*ReferenceTargetTable, []DocumentPointer) {
			return Build(t.Context(), &yaml.Node{Kind: yaml.AliasNode}, Config{Self: "spec.yaml"}),
				[]DocumentPointer{{}, {Pointer: "/a"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			probe, all := fixture(t)
			require.NotEmpty(t, probe.docs)
			const shuffles = 4
			orders := make([][]DocumentPointer, 0, 2+shuffles)
			orders = append(orders, all, reversed(all))
			rng := rand.New(rand.NewPCG(1, 2))
			for range shuffles {
				shuffled := slices.Clone(all)
				rng.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
				orders = append(orders, shuffled)
			}
			for _, order := range orders {
				table, _ := fixture(t)
				for _, documentPointer := range order {
					path, _ := table.bases.res.docs.path(documentPointer)
					want, wantKnown := table.bases.res.holding(documentPointer, path, true, table.bases.ids.readsDialects(documentPointer.Doc))
					got, known := table.bases.holding(documentPointer)
					assert.Equal(t, want, got, documentPointer)
					assert.Equal(t, wantKnown, known, documentPointer)
				}
			}
		})
	}
}

// sourceTable binds src, an OpenAPI 3.1 document holding nothing but it.
func sourceTable(t *testing.T, src string) *ReferenceTargetTable {
	t.Helper()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\n"+src), &root))
	return Build(t.Context(), &root, Config{Self: "spec.yaml"})
}

// TestBases_TheFixturesReachWhatTheyName pins that the agreement above compares
// what its fixtures are for: resources an $id starts, one the merge bound leaves
// unknown, and an $id past the segment bound that a walk never reaches.
func TestBases_TheFixturesReachWhatTheyName(t *testing.T) {
	t.Parallel()
	table := basesTable(t)
	var owned int
	for _, documentPointer := range append(positionsOf(table, Source), positionsOf(table, 1)...) {
		if res, _ := table.bases.holding(documentPointer); res.namedByDollarID {
			owned++
		}
	}
	assert.Greater(t, owned, 10, "an $id starts many of the resources compared")

	var b strings.Builder
	b.WriteString("x-c0: &c0 {properties: {q: {type: string}}}\n")
	for i := 1; i <= 70; i++ {
		fmt.Fprintf(&b, "x-c%d: &c%d {<<: *c%d}\n", i, i, i-1)
	}
	b.WriteString("components:\n  schemas:\n    A: {<<: *c70, properties: {q: {type: string}}}\n")
	_, known := sourceTable(t, b.String()).bases.holding(DocumentPointer{Pointer: "/components/schemas/A/properties/q"})
	assert.False(t, known, "below a schema past the merge bound")

	const levels = yamltree.MaxPointerSegments/2 + 10
	deep := sourceTable(t, "components: {schemas: {A: "+strings.Repeat("{properties: {p: ", levels)+
		"{$id: 'deep.json'}"+strings.Repeat("}}", levels)+"}}\n")
	res, _ := deep.bases.holding(DocumentPointer{Pointer: jsontext.Pointer("/components/schemas/A" + strings.Repeat("/properties/p", levels))})
	assert.False(t, res.namedByDollarID, "the $id lies past the tokens a walk follows")
}

// TestBases_WalkEachPositionOnce pins what remembering buys: asking at every
// level of a deep schema walks each position on the way once, in whatever
// order the levels ask, where a walk from the root at each would walk the
// square of the depth.
func TestBases_WalkEachPositionOnce(t *testing.T) {
	t.Parallel()
	const levels = 200
	src := "a: " + strings.Repeat("{p: ", levels) + "{}" + strings.Repeat("}", levels) + "\n"
	spine := make([]DocumentPointer, 0, levels+2)
	at := jsontext.Pointer("/a")
	spine = append(spine, DocumentPointer{}, DocumentPointer{Pointer: at})
	for range levels {
		at = jsonpointer.Append(at, "p")
		spine = append(spine, DocumentPointer{Pointer: at})
	}
	for name, order := range map[string][]DocumentPointer{"down": spine, "up": reversed(spine)} {
		var root yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(src), &root))
		table := Build(t.Context(), &root, Config{Self: "spec.yaml"})
		before := table.bases.res.docs.work.steps.Spent()
		for _, documentPointer := range order {
			_, known := table.bases.holding(documentPointer)
			require.True(t, known)
		}
		assert.Equal(t, len(spine), table.bases.res.docs.work.steps.Spent()-before, name)
	}
}

// TestBases_StopsAtExactMaxPointerSegments pins the exact
// yamltree.MaxPointerSegments boundary: an $id placed at MaxPointerSegments
// tokens from the root is read, and one at MaxPointerSegments+1 tokens is not.
func TestBases_StopsAtExactMaxPointerSegments(t *testing.T) {
	t.Parallel()
	// /components/schemas/A takes 3 tokens; add MaxPointerSegments-3 "/not"
	// steps to land at exact MaxPointerSegments, then one more for +1.
	const extra = yamltree.MaxPointerSegments - 3
	src := "components: {schemas: {A: " + strings.Repeat("{not: ", extra) +
		"{$id: 'at-limit.json', not: {$id: 'past-limit.json'}}" + strings.Repeat("}", extra) + "}}\n"
	table := sourceTable(t, src)
	atLimit := jsontext.Pointer("/components/schemas/A" + strings.Repeat("/not", extra))

	within, knownWithin := table.bases.holding(DocumentPointer{Pointer: atLimit})
	assert.True(t, knownWithin)
	assert.True(t, within.namedByDollarID, "at exact MaxPointerSegments tokens, $id is read")
	assert.Equal(t, "at-limit.json", within.uri)

	past, knownPast := table.bases.holding(DocumentPointer{Pointer: atLimit + "/not"})
	assert.True(t, knownPast)
	assert.Equal(t, "at-limit.json", past.uri, "past MaxPointerSegments tokens, the deeper $id is not read")
}
