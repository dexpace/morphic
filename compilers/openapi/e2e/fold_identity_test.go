// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/harness"
	"github.com/dexpace/morphic/ir"
)

// requireSequenceOrderPasses holds spec to a sequence-order oracle that asked
// its question and found nothing: every allOf and required reversed, the
// document and its findings compare as the oracle compares them.
func requireSequenceOrderPasses(t *testing.T, spec string) {
	t.Helper()
	result := harness.Check(t.Context(), "spec.yaml", []byte(spec))
	for _, verdict := range result.Verdicts {
		if verdict.Oracle != harness.OracleSequenceOrder {
			continue
		}
		require.True(t, verdict.Asked(), "the oracle asked: %s", verdict.Declined)
		assert.Equal(t, harness.OutcomeOK, verdict.Outcome, verdict.Detail)
		return
	}
	require.Fail(t, "the sequence-order oracle gave no verdict")
}

// TestFoldIdentity_AMintedNodeIsKeyedOnTheSchemaHoldingItsDeclarations holds
// GitHub #1992's reproduction: a node a fold of a model's own declarations
// mints sits at the narrowest schema holding them, then allOf/properties and
// the field's name, and what it settles and what it holds beneath it keep their
// suffixes, so one ID names one node whichever order the entries take.
func TestFoldIdentity_AMintedNodeIsKeyedOnTheSchemaHoldingItsDeclarations(t *testing.T) {
	t.Parallel()
	spec := admissionSpec("3.1.0", "",
		"Meeting: {type: object, properties: {id: {type: string}}}",
		"S: {allOf: [{type: object, properties: {r: {type: object, properties: {a: {type: string}, x: {type: integer}}}}}, "+
			"{type: object, properties: {r: {type: object, properties: {b: {type: string}, x: {type: integer}}}}}]}",
		"L: {allOf: [{type: object, properties: {data: {type: array, items: {$ref: '#/components/schemas/Meeting'}}}}, "+
			"{type: object, properties: {data: {type: array, items: {type: object, properties: {at: {type: string}}}}}}]}")
	inBothAllOfOrders(t, spec, func(t *testing.T, spec string) {
		doc, _ := compiledAndValidated(t, spec)
		const minted = "type/composed/components/schemas/S/allOf/properties/r"
		require.Equal(t, ir.TypeID(minted), componentMemberOf(t, doc, "S", "r").Type.Target)
		model, ok := doc.Types[minted].(*ir.Model)
		require.True(t, ok)
		settled := make([]ir.PropertyID, 0, len(model.Properties))
		for _, property := range model.Properties {
			settled = append(settled, property.ID)
		}
		assert.Equal(t, []ir.PropertyID{"property/composed/components/schemas/S/allOf/properties/r/allOf/allOf/properties/x"}, settled)

		const list = "type/composed/components/schemas/L/allOf/properties/data"
		require.Equal(t, ir.TypeID(list), componentMemberOf(t, doc, "L", "data").Type.Target)
		listNode, ok := doc.Types[list].(*ir.List)
		require.True(t, ok)
		assert.Equal(t, ir.TypeID(list+"/items"), listNode.ElementType.Target)
		for id := range doc.Types {
			assert.NotRegexp(t, `^type/composed/components/schemas/[SL]/allOf/[0-9]`, string(id), "no node carries an entry's index")
		}
	})
	requireSequenceOrderPasses(t, spec)
}

// TestFoldIdentity_AMintedNodeTakesTheFieldsHint holds GitHub #1921's
// reproduction, the conformance case's TitledAndModel: a node for a field's
// declarations takes the field's name as its hint, never a declaration's title,
// and one minted beneath it the field's with its position's suffix, in either
// order of the entries.
func TestFoldIdentity_AMintedNodeTakesTheFieldsHint(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "conformance", "openapi", "allof-redeclared-models.yaml"))
	require.NoError(t, err)
	inBothAllOfOrders(t, string(data), func(t *testing.T, spec string) {
		doc, _ := compiledAndValidated(t, spec)
		for model, hints := range map[string]map[string]string{
			"TitledAndModel": {"": "data"},
			"ListsOfModels":  {"": "data", "/items": "data_item"},
			"MapsOfModels":   {"": "data", "/additionalProperties": "data_value"},
		} {
			field := componentMemberOf(t, doc, model, "data").Type.Target
			for suffix, hint := range hints {
				node := doc.Types[field+ir.TypeID(suffix)]
				require.NotNil(t, node, "%s.data%s", model, suffix)
				assert.Equal(t, hint, node.Common().Name.Hint, "%s.data%s", model, suffix)
			}
		}
	})
}

// TestFoldIdentity_APropertyKeepsAnOrderFreeIdentity holds GitHub #1931's
// reproduction: of a fold's declarations the property keeps the ID of the one
// whose pointer, its allOf indices erased, is shortest, here the declaration
// written directly in an entry, in either order. And it holds #2125's
// reproduction, recorded under #1931, to the sequence-order oracle.
func TestFoldIdentity_APropertyKeepsAnOrderFreeIdentity(t *testing.T) {
	t.Parallel()
	spec := admissionSpec("3.1.0", "",
		"X: {allOf: [{allOf: [{type: object, properties: {z: {type: string}}}, {type: object, properties: {q: {type: string}}}]}, "+
			"{type: object, properties: {q: {type: string}}}]}")
	for spelling, want := range map[string]ir.PropertyID{
		spec:                   "property/openapi/components/schemas/X/allOf/1/properties/q",
		allOfReversed(t, spec): "property/openapi/components/schemas/X/allOf/0/properties/q",
	} {
		doc, diags := compiledAndValidated(t, spelling)
		assert.Equal(t, want, componentMemberOf(t, doc, "X", "q").ID)
		assert.Empty(t, fieldComparisonReports(diags))
	}

	recorded := admissionSpec("3.0.3", "",
		"D0: {type: object, properties: {p: {type: array, maxItems: 5, items: {type: string, maxLength: 3}, deprecated: true}}}",
		"D1: {type: object, properties: {p: {type: array, maxItems: 5, items: {type: string, maxLength: 3}}}}",
		"D3: {type: object, properties: {p: {type: array, minItems: 1, items: {type: string}}}}",
		"D4: {type: object, properties: {p: {type: array, minItems: 1, items: {type: string}, description: da}}}",
		"M0: {allOf: [{$ref: '#/components/schemas/D3'}, {$ref: '#/components/schemas/D4'}, "+
			"{$ref: '#/components/schemas/D1'}, {$ref: '#/components/schemas/D0'}]}")
	var docs []ir.Docs
	inBothAllOfOrders(t, recorded, func(t *testing.T, spec string) {
		doc, _ := compiledAndValidated(t, spec)
		docs = append(docs, doc.Types[componentMemberOf(t, doc, "M0", "p").Type.Target].Common().Docs)
	})
	require.Len(t, docs, 2)
	assert.Equal(t, docs[0], docs[1], "the member's node says the same in either order")
	requireSequenceOrderPasses(t, recorded)
}

// copiesSpec is the generated shape of GitHub #2099's rows: four components
// each declaring p as written, and a model composing them in order.
func copiesSpec(declarations [4]string) string {
	schemas := make([]string, 0, 5)
	refs := make([]string, 0, 4)
	for i, declaration := range declarations {
		name := "D" + string(rune('0'+i))
		schemas = append(schemas, name+": {type: object, properties: {p: "+declaration+"}}")
		refs = append(refs, "{$ref: '#/components/schemas/"+name+"'}")
	}
	schemas = append(schemas, "M0: {allOf: ["+strings.Join(refs, ", ")+"]}")
	return admissionSpec("3.0.3", "", schemas...)
}

// TestFoldSelection_AMemberNamesTheLeastOfItsCopies holds GitHub #2099's
// reproduction and nine generated documents: where the declarations a fold
// keeps are copies written alike, the member names the least target of them,
// and where it intersects them into a node, that node holds the least of the
// copies beneath it, whichever order the entries take.
func TestFoldSelection_AMemberNamesTheLeastOfItsCopies(t *testing.T) {
	t.Parallel()
	issue := admissionSpec("3.0.3", "",
		"M: {allOf: [{$ref: '#/components/schemas/S'}, {$ref: '#/components/schemas/B'}, {$ref: '#/components/schemas/T'}, "+
			"{allOf: [{$ref: '#/components/schemas/S'}, {$ref: '#/components/schemas/A'}]}]}",
		"Name: {type: string}",
		"S: {type: object, properties: {p: {$ref: '#/components/schemas/Name'}}}",
		"T: {type: object, properties: {p: {type: string}}}",
		"A: {type: object, properties: {p: {type: object, properties: {x: {type: string}}}}}",
		"B: {type: object, properties: {p: {type: object, properties: {x: {type: string}}}}}")
	inBothAllOfOrders(t, issue, func(t *testing.T, spec string) {
		doc, _ := compiledAndValidated(t, spec)
		assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/A/properties/p"), componentMemberOf(t, doc, "M", "p").Type.Target)
	})

	const (
		list5     = "{type: array, maxItems: 5, items: {type: string}"
		list5Of3  = "{type: array, maxItems: 5, items: {type: string, maxLength: 3}"
		list1     = "{type: array, minItems: 1, items: {type: string}"
		component = "type/anonymous/components/schemas/"
	)
	for _, tc := range []struct {
		name         string
		declarations [4]string
		member       string
		element      string
	}{
		{"lists of five, write- and read-only, beside strings", [4]string{list5 + ", writeOnly: true}", "{type: string, pattern: '^a', default: ab}", "{type: string, pattern: '^a', description: da}", list5 + ", readOnly: true}"}, "D0", ""},
		{"lists meeting into one", [4]string{list1 + ", default: 3}", list5Of3 + ", writeOnly: true}", list1 + ", deprecated: true}", list5Of3 + ", description: da}"}, "", "D1"},
		{"lists of short strings beside strings", [4]string{list5Of3 + ", writeOnly: true}", "{type: string, maxLength: 3}", "{type: string, minLength: 1, readOnly: true}", list5Of3 + "}"}, "D0", ""},
		{"lists of five beside a deprecated and a uuid", [4]string{list5 + ", writeOnly: true}", "{type: string, maxLength: 3, deprecated: true}", "{type: string, format: uuid, writeOnly: true}", list5 + ", readOnly: true}"}, "D0", ""},
		{"lists of short strings, one defaulted", [4]string{"{type: string, pattern: '^a', deprecated: true}", list5Of3 + ", writeOnly: true}", "{type: string, format: uuid, readOnly: true}", list5Of3 + ", default: 3}"}, "D1", ""},
		{"lists of short strings, one write-only", [4]string{list5Of3 + "}", "{type: string, format: uuid, writeOnly: true}", list5Of3 + ", writeOnly: true}", "{type: string, pattern: '^a', readOnly: true}"}, "D0", ""},
		{"lists of one or more, one defaulted", [4]string{list1 + ", writeOnly: true}", "{type: string, format: uuid, readOnly: true}", list1 + ", default: [a]}", "{type: string, pattern: '^a', readOnly: true}"}, "D0", ""},
		{"lists meeting into one beside a string", [4]string{list5Of3 + "}", "{type: string, minLength: 1, default: 3}", list1 + ", writeOnly: true}", list5Of3 + ", readOnly: true}"}, "", "D0"},
		{"four lists of five", [4]string{list5 + ", writeOnly: true}", list5 + ", description: da}", list5 + ", description: da}", list5 + ", readOnly: true}"}, "D0", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inBothAllOfOrders(t, copiesSpec(tc.declarations), func(t *testing.T, spec string) {
				doc, _ := compiledAndValidated(t, spec)
				member := componentMemberOf(t, doc, "M0", "p").Type.Target
				if tc.member != "" {
					assert.Equal(t, ir.TypeID(component+tc.member+"/properties/p"), member)
					return
				}
				require.Equal(t, ir.TypeID("type/composed/components/schemas/M0/allOf/properties/p"), member)
				list, ok := doc.Types[member].(*ir.List)
				require.True(t, ok)
				assert.Equal(t, ir.TypeID(component+tc.element+"/properties/p/items"), list.ElementType.Target)
			})
		})
	}
}

// TestFoldSelection_AnIntersectionReusesAnyMemberItEquals holds GitHub #1866's
// reproduction: a list of the top type beside a list of a nullable alias
// intersects at the second, which holds everything the first says, so the field
// names that declaration's own list and nothing is minted, in either order.
func TestFoldSelection_AnIntersectionReusesAnyMemberItEquals(t *testing.T) {
	t.Parallel()
	for _, top := range []string{"{}", "{$ref: '#/components/schemas/Top'}"} {
		spec := admissionSpec("3.1.0", "",
			"Top: {}",
			"E1: {type: string, enum: [a, b, c]}",
			"NE1: {anyOf: [{$ref: '#/components/schemas/E1'}, {type: 'null'}]}",
			"TopFirst: {allOf: [{type: object, properties: {v: {type: array, items: "+top+"}}}, "+
				"{type: object, properties: {v: {type: array, items: {$ref: '#/components/schemas/NE1'}}}}]}")
		for spelling, at := range map[string]string{spec: "1", allOfReversed(t, spec): "0"} {
			doc, diags := compiledAndValidated(t, spelling)
			assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/TopFirst/allOf/"+at+"/properties/v"),
				componentMemberOf(t, doc, "TopFirst", "v").Type.Target, "items %s", top)
			for id := range doc.Types {
				assert.NotContains(t, string(id), "type/composed/", "items %s: nothing is minted", top)
			}
			assert.Empty(t, fieldComparisonReports(diags), "items %s", top)
		}
	}
}

// TestFoldSelection_ComposedModelsCompareTheirPartsAsASet holds GitHub #2123's
// reproduction: two models the merge composed of one set of parts are copies
// whatever order they list them in, so a third composing both takes the
// least of their nodes and mints nothing of its own, in either order and
// wherever the member reaches the composed models.
func TestFoldSelection_ComposedModelsCompareTheirPartsAsASet(t *testing.T) {
	t.Parallel()
	for name, reach := range map[string][2]string{
		"items":                {"{type: array, minItems: 1, items: ", "}"},
		"additionalProperties": {"{type: object, additionalProperties: ", "}"},
		"a reference":          {"", ""},
	} {
		at := func(target string) string {
			return reach[0] + "{$ref: '#/components/schemas/" + target + "'}" + reach[1]
		}
		spec := admissionSpec("3.0.3", "",
			"X0: {type: object, properties: {s: {type: integer}}}",
			"X1: {type: object, properties: {s: {type: string}}}",
			"D0: {type: object, properties: {p: "+at("X1")+"}}",
			"D1: {type: object, properties: {p: "+at("X0")+"}}",
			"D2: {type: object, properties: {p: "+at("X0")+"}}",
			"M0: {allOf: [{$ref: '#/components/schemas/D2'}, {$ref: '#/components/schemas/D0'}, {$ref: '#/components/schemas/D1'}]}",
			"M1: {allOf: [{type: object, properties: {p: "+at("X0")+", s: {type: string, writeOnly: true}}}, {$ref: '#/components/schemas/D0'}]}",
			"N: {allOf: [{$ref: '#/components/schemas/M0'}, {$ref: '#/components/schemas/M1'}]}")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inBothAllOfOrders(t, spec, func(t *testing.T, spec string) {
				doc, _ := compiledAndValidated(t, spec)
				assert.Equal(t, ir.TypeID("type/composed/components/schemas/M0/allOf/properties/p"), componentMemberOf(t, doc, "N", "p").Type.Target)
				for id := range doc.Types {
					assert.False(t, strings.HasPrefix(string(id), "type/composed/components/schemas/N/"), "%s: N mints nothing", id)
				}
			})
			requireSequenceOrderPasses(t, spec)
		})
	}
}

// TestSequenceOrder_ForgivesANodeAFoldMintsByItsKey holds GitHub #2124's two
// shapes to the sequence-order oracle: a node a tied member's fold mints by its
// composed key is forgiven wherever it sits relative to the member's pointer,
// whether it exists in one order only or holds in each what a reported tie
// decides, so a document whose differences all follow a reported tie passes.
func TestSequenceOrder_ForgivesANodeAFoldMintsByItsKey(t *testing.T) {
	t.Parallel()
	for name, spec := range map[string]string{
		"a node in one order only": admissionSpec("3.0.3", "",
			"D0: {type: object, properties: {p: {type: string, format: uuid}}}",
			"D2: {type: object, properties: {p: {type: string, format: uuid, deprecated: true}}}",
			"D3: {type: object, properties: {p: {type: string, enum: [a, b, c], example: 7}}}",
			"M0: {allOf: [{$ref: '#/components/schemas/D0'}, {$ref: '#/components/schemas/D2'}, "+
				"{type: object, properties: {p: {type: string, enum: [b, c, d], example: 7}, s: {type: string, minLength: 1}}}, "+
				"{$ref: '#/components/schemas/D3'}], properties: {p: {type: string, maxLength: 4, example: 7}}}"),
		"a node holding what a tie decides": admissionSpec("3.0.3", "",
			"X1: {type: object, required: [s, q, r]}",
			"D0: {type: object, properties: {p: {type: array, minItems: 1, items: {type: object, properties: {q: {type: string, readOnly: true}}}, description: da}}}",
			"M0: {allOf: [{$ref: '#/components/schemas/D0'}, "+
				"{type: object, properties: {p: {type: array, minItems: 1, items: {type: object, properties: {q: {type: string, description: two}}}, title: tb}}}], "+
				"properties: {p: {type: array, minItems: 1, items: {$ref: '#/components/schemas/X1'}}}}"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			requireSequenceOrderPasses(t, spec)
		})
	}
}
