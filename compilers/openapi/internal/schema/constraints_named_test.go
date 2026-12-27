// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// This file holds the rules for a value or collection bound written beside a
// schema that names another (docs/compilers/openapi.md#constraints): the bound
// is read by the instance types the position admits, its own and those of every
// schema it names through $ref, allOf or a union.

const (
	namedS = "/components/schemas/S"
	namedP = "/components/schemas/Holder/properties/p"
)

// namedTargets are the schemas the rows below name. They follow the subjects in
// a document, so a subject is lowered before its targets.
const namedTargets = `    Str: {type: string}
    Arr: {type: array, items: {type: string}}
    Obj: {type: object, properties: {k: {type: string}}}
    Via: {$ref: '#/components/schemas/Arr'}
    Mid: {allOf: [{$ref: '#/components/schemas/Arr'}]}
    Open: {description: declares no type}
`

// namedTargets31 are the targets only a 3.1 document can write.
const namedTargets31 = `    StrOrInt: {type: [string, integer]}
    TextOrList: {oneOf: [{type: string}, {type: array, items: {type: string}}]}
    Nil: {type: 'null'}
    NilAlias: {allOf: [{$ref: '#/components/schemas/Nil'}]}
    Node: {$dynamicAnchor: node, type: string}
`

// namedSpec writes schema as the component S and as the property p of Holder,
// beside the targets and extra, in a document of the version given. With
// targetsFirst the targets are declared before the subjects.
func namedSpec(version, schema, extra string, targetsFirst bool) string {
	targets := namedTargets
	if version == "3.1.0" {
		targets += namedTargets31
	}
	targets += extra
	subjects := "    S: " + schema + "\n    Holder: {type: object, properties: {p: " + schema + "}}\n"
	if targetsFirst {
		return openapitest.ComponentSpecVer(version, targets+subjects)
	}
	return openapitest.ComponentSpecVer(version, subjects+targets)
}

// refTo is a $ref to the component name.
func refTo(name string) string { return "{$ref: '#/components/schemas/" + name + "'}" }

// namedSite is one position a row's schema is written at: where, the
// Constraints it holds, and what it keeps verbatim.
type namedSite struct {
	at   string
	held *ir.Constraints
	kept ir.Unmodeled
	base ir.TypeID
}

// namedSites returns S and the property property of a namedSpec document,
// property read off the node it owns where it owns one.
func namedSites(t *testing.T, doc *ir.Document) []namedSite {
	t.Helper()
	typeDef := typeByName(doc, "S")
	require.NotNil(t, typeDef)
	property := propertyOf(t, doc, "Holder", "p")
	site := namedSite{at: namedP, held: property.Constraints, kept: property.Unmodeled, base: property.Type.Target}
	if own, ok := doc.Types["type/anonymous"+namedP]; ok && property.Type.Target == own.Common().ID {
		// A property owning its node leaves what it says to the node.
		site.held, site.kept = irtest.ConstraintsOf(own), own.Common().Unmodeled
	}
	return []namedSite{{at: namedS, held: irtest.ConstraintsOf(typeDef), kept: typeDef.Common().Unmodeled, base: baseOf(typeDef)}, site}
}

// baseOf returns the type a scalar or a model is declared over, "" for any
// other node.
func baseOf(typeDef ir.TypeDef) ir.TypeID {
	switch n := typeDef.(type) {
	case *ir.Scalar:
		return n.Base.Target
	case *ir.Model:
		if n.Base != nil {
			return n.Base.Target
		}
	case *ir.Primitive, *ir.Union, *ir.Enum, *ir.List, *ir.Map, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return ""
}

// keptAt is an entry a position keeps under Unmodeled["openapi:"+key]. A key
// naming an allOf entry is reported at the entry, any other at the position.
type keptAt struct {
	key     string
	value   string // the entry's JSON, "" where the row does not say
	message string // a substring of its report, "" for "no home for .*key"
	// entry is the path of the inline allOf entry writing key, "" for a
	// keyword written beside the allOf.
	entry string
}

// pointer returns where the entry sits, beneath the site at.
func (k keptAt) pointer(at string) string {
	if k.entry != "" {
		return at + "/" + k.entry + "/" + k.key
	}
	return at + "/" + k.key
}

// reportAt returns where the report of the entry sits: at the schema object
// writing it.
func (k keptAt) reportAt(at string) string {
	switch {
	case k.entry != "":
		return at + "/" + k.entry
	case strings.HasPrefix(k.key, "allOf/"):
		return k.pointer(at)
	default:
		return at
	}
}

// namedRow is one schema written at S and at p, with what each position holds
// and keeps.
type namedRow struct {
	name, version, schema, extra string
	// held is the Constraints S and p each carry, nil where none.
	held *ir.Constraints
	// kept are the entries each of S and p keeps, each with one info report.
	kept []keptAt
	// base is the type S is declared over, "" where the row does not say.
	base ir.TypeID
	// messages are substrings the report at each position holds.
	messages []string
	// keptOnS are further keys S alone keeps.
	keptOnS []string
	// diags is the number of diagnostics in all, 0 where the row does not say.
	diags int
	// quiet says the row reports nothing and keeps nothing.
	quiet bool
}

// keywordsOf returns the entries of kept that are a keyword's.
func keywordsOf(kept []keptAt) []string {
	var out []string
	for _, keptAt := range kept {
		if keptAt.entry == "" && !strings.HasPrefix(keptAt.key, "allOf/") {
			out = append(out, keptAt.key)
		}
	}
	return out
}

// assertNamedRow compiles the row and holds S and p to its facts.
func assertNamedRow(t *testing.T, testCase namedRow) {
	t.Helper()
	version := testCase.version
	if version == "" {
		version = "3.1.0"
	}
	doc, diags := parseFull(t, namedSpec(version, testCase.schema, testCase.extra, false))
	openapitest.RequireNoErrorDiags(t, diags)
	if testCase.diags != 0 {
		assert.Len(t, diags, testCase.diags, "%+v", diags)
	}
	if testCase.quiet {
		assert.Empty(t, diags)
	}
	sites := namedSites(t, doc)
	if testCase.base != "" {
		assert.Equal(t, testCase.base, sites[0].base, "S")
	}
	for _, key := range testCase.keptOnS {
		assert.Contains(t, sites[0].kept, "openapi:"+key, "S")
	}
	for _, site := range sites {
		assert.Equal(t, testCase.held, site.held, site.at)
		for _, keptAt := range testCase.kept {
			entry, ok := site.kept["openapi:"+keptAt.key]
			if !assert.True(t, ok, "%s keeps %s: got %v", site.at, keptAt.key, unmodeledKeys(site.kept)) {
				continue
			}
			assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason, "%s %s", site.at, keptAt.key)
			assert.Equal(t, keptAt.pointer(site.at), string(entry.Provenance.Pointer), "%s %s", site.at, keptAt.key)
			if keptAt.value != "" {
				assert.JSONEq(t, keptAt.value, string(entry.Value), "%s %s", site.at, keptAt.key)
			}
			message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, keptAt.reportAt(site.at))
			if keptAt.message != "" {
				assert.Contains(t, message, keptAt.message, "%s %s", site.at, keptAt.key)
			} else {
				assert.Regexp(t, "no home for .*"+keptAt.key, message, "%s %s", site.at, keptAt.key)
			}
		}
		if len(keywordsOf(testCase.kept)) > 0 {
			message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, site.at)
			for _, want := range testCase.messages {
				assert.Contains(t, message, want, site.at)
			}
		}
		if testCase.quiet {
			assert.Empty(t, site.kept, site.at)
		}
	}
}

// TestConstraints_ABoundIsReadByTheTypesItsSchemaNames pins a bound written
// beside a schema that names another: it reaches Constraints only where every
// type the position admits takes it, and is otherwise kept verbatim and
// reported, whichever of $ref, allOf or a union names the other schema.
func TestConstraints_ABoundIsReadByTheTypesItsSchemaNames(t *testing.T) {
	t.Parallel()
	for _, testCase := range []namedRow{
		{
			name: "row 1: a refinement of an array", schema: "{allOf: [" + refTo("Arr") + "], minLength: 1}",
			kept: []keptAt{{key: "minLength"}}, base: componentID("Arr"), diags: 2,
		},
		{
			name: "row 2: a $ref site, the conjunction row 1 writes", schema: "{$ref: '#/components/schemas/Arr', minLength: 1}",
			kept: []keptAt{{key: "minLength"}}, base: componentID("Arr"), diags: 2, messages: []string{"a use of one of its conjuncts"},
		},
		{
			name: "row 4: a collapsed nullable union", schema: "{anyOf: [" + refTo("Arr") + ", {enum: [null]}], minLength: 1}",
			kept: []keptAt{{key: "minLength"}}, messages: []string{"a nullable reference to its one non-null branch"},
		},
		{
			name: "row 5: an expanded $dynamicRef", schema: "{$dynamicRef: '#node', minimum: 1, maxLength: 2}",
			held: &ir.Constraints{MaxLength: new(int64(2))}, kept: []keptAt{{key: "minimum"}}, base: componentID("Node"),
		},
		{
			name: "row 6: a refinement of an inline array", schema: "{allOf: [{type: array, items: {type: string}}], minLength: 1}",
			kept: []keptAt{{key: "minLength"}},
		},
		{
			name: "row 7: a refinement of an inline string", schema: "{allOf: [{type: string}], minimum: 1, maxLength: 3}",
			held: &ir.Constraints{MaxLength: new(int64(3))}, kept: []keptAt{{key: "minimum"}}, base: "type/primitive/string",
		},
		{
			name: "row 8: a $ref through an alias", schema: "{$ref: '#/components/schemas/Via', minLength: 1}",
			kept: []keptAt{{key: "minLength"}}, base: componentID("Via"),
		},
		{
			name: "row 9: a refinement through an allOf", schema: "{allOf: [" + refTo("Mid") + "], minLength: 1}",
			kept: []keptAt{{key: "minLength"}}, base: componentID("Mid"),
		},
		{
			name: "row 10: a type array", schema: "{allOf: [" + refTo("StrOrInt") + "], minProperties: 1, minLength: 2, minimum: 3}",
			held: &ir.Constraints{MinLength: new(int64(2)), Min: new(ir.DecimalLiteral("3"))}, kept: []keptAt{{key: "minProperties"}},
		},
		{
			name: "row 11: null alone", schema: "{allOf: [" + refTo("Nil") + "], minimum: 1}",
			kept: []keptAt{{key: "minimum"}},
		},
		{
			name: "row 12: an alias of null alone", schema: "{allOf: [" + refTo("NilAlias") + "], minimum: 1}",
			kept: []keptAt{{key: "minimum"}}, base: componentID("NilAlias"),
		},
		{
			name:    "row 13: a type beside a $ref that contradicts it, which shares no value with it",
			schema:  "{$ref: '#/components/schemas/Arr', type: string, minLength: 1}",
			keptOnS: []string{"$ref", "type", "minLength"},
		},
		{
			name:   "row 14: an allOf beside a oneOf",
			schema: "{allOf: [" + refTo("Arr") + "], oneOf: [{minItems: 1}, {maxItems: 0}], minLength: 1}",
			kept:   []keptAt{{key: "minLength"}}, keptOnS: []string{"oneOf"},
		},
		{
			name: "row 15: an allOf naming a union", schema: "{allOf: [" + refTo("TextOrList") + "], minimum: 1, minLength: 2}",
			held: &ir.Constraints{MinLength: new(int64(2))}, kept: []keptAt{{key: "minimum"}}, base: componentID("TextOrList"),
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			assertNamedRow(t, testCase)
		})
	}
}

// TestConstraints_ABoundBesideARefIn30IsKeptAsIn31 pins row 3: the bound the
// version ignores is read by the types the schema names, as it is in 3.1, and
// is reported as ignored beside it.
func TestConstraints_ABoundBesideARefIn30IsKeptAsIn31(t *testing.T) {
	t.Parallel()
	testCase := namedRow{
		version: "3.0.3", schema: "{$ref: '#/components/schemas/Arr', minLength: 1}",
		kept: []keptAt{{key: "minLength"}},
	}
	assertNamedRow(t, testCase)

	_, diags := parseFull(t, namedSpec(testCase.version, testCase.schema, "", false))
	for _, at := range []string{namedS, namedP} {
		assert.Len(t, diagsAtPointer(diags, diag.LaterVersionConstruct, at+"/minLength"), 1, at)
	}
	assert.Len(t, withCode(diags, diag.LaterVersionConstruct), 2, "%+v", diags)
}

// TestConstraints_ABoundANamedTypeTakesIsRead holds the controls: a bound the
// types the position names take, or one beside a schema that names no type,
// stays held and draws no report.
func TestConstraints_ABoundANamedTypeTakesIsRead(t *testing.T) {
	t.Parallel()
	for _, testCase := range []namedRow{
		{
			name: "row 16: a string takes string bounds", schema: "{allOf: [" + refTo("Str") + "], minLength: 2, pattern: '^a'}",
			held: &ir.Constraints{MinLength: new(int64(2)), Pattern: "^a"}, base: componentID("Str"), quiet: true,
		},
		{
			name:   "row 17: a schema declaring no type excludes none",
			schema: "{$ref: '#/components/schemas/Open', minimum: 1, minLength: 2, minProperties: 3, minItems: 4}",
			held: &ir.Constraints{
				Min: new(ir.DecimalLiteral("1")), MinLength: new(int64(2)), MinProperties: new(int64(3)), MinItems: new(int64(4)),
			},
			quiet: true,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			assertNamedRow(t, testCase)
		})
	}
}

// TestConstraints_ATypeBesideANamedSchemaStillNarrowsTheRead pins row 18: the
// position's own type is read too, so the list it declares holds the bound it
// takes and keeps the one it cannot, and a named schema admitting every kind,
// which says nothing of the kind, is kept beside it, at S and at p alike.
func TestConstraints_ATypeBesideANamedSchemaStillNarrowsTheRead(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, namedSpec("3.1.0", "{type: array, allOf: ["+refTo("Open")+"], minLength: 1, maxItems: 2}", "", false))
	openapitest.RequireNoErrorDiags(t, diags)
	for at, id := range map[string]ir.TypeID{namedS: componentID("S"), namedP: "type/anonymous" + namedP} {
		list, ok := doc.Types[id].(*ir.List)
		require.True(t, ok, "%s: got %T", at, doc.Types[id])
		assert.Equal(t, &ir.Constraints{MaxItems: new(int64(2))}, list.Constraints, at)
		assert.ElementsMatch(t, []string{"openapi:$ref", "openapi:minLength"}, unmodeledKeys(list.Unmodeled), at)
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at+"/allOf/0"),
			"admits every kind", at)
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at),
			"no home for minLength", at)
	}
}

// TestConstraints_AUnionIsReadByWhatItsBranchesAdmit pins a bound beside a union
// that does not collapse: a type is admitted if any branch admits it, so a
// bound no branch takes is held by neither the union nor the property, and one
// a branch takes is held by the union alone.
func TestConstraints_AUnionIsReadByWhatItsBranchesAdmit(t *testing.T) {
	t.Parallel()
	const union = "type/anonymous/components/schemas/Holder/properties/p"
	for _, testCase := range []struct{ name, schema string }{
		{"row 19: an array or an object", "{anyOf: [" + refTo("Arr") + ", " + refTo("Obj") + "], minLength: 1}"},
		{"row 20: an array or null alone", "{anyOf: [" + refTo("Arr") + ", " + refTo("Nil") + "], minLength: 1}"},
		{"an array, an object or a null writing no type",
			"{anyOf: [" + refTo("Arr") + ", " + refTo("Obj") + ", {enum: [null]}], minLength: 1}"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, namedSpec("3.1.0", testCase.schema, "", false))
			openapitest.RequireNoErrorDiags(t, diags)

			property := propertyOf(t, doc, "Holder", "p")
			assert.Equal(t, ir.TypeID(union), property.Type.Target)
			assert.Nil(t, property.Constraints)
			assert.Empty(t, property.Unmodeled)
			irUnion, ok := doc.Types[property.Type.Target].(*ir.Union)
			require.True(t, ok, "got %T", doc.Types[property.Type.Target])
			assert.Nil(t, irUnion.Constraints)
			entry, ok := irUnion.Unmodeled["openapi:minLength"]
			require.True(t, ok, "got %v", unmodeledKeys(irUnion.Unmodeled))
			assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
			assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, namedP),
				`a node of kind "union"`)
		})
	}
	t.Run("row 21: a string or an object", func(t *testing.T) {
		t.Parallel()
		doc, diags := parseFull(t, namedSpec("3.1.0", "{anyOf: ["+refTo("Str")+", "+refTo("Obj")+"], minLength: 1}", "", false))
		openapitest.RequireNoErrorDiags(t, diags)
		want := &ir.Constraints{MinLength: new(int64(1))}
		property := propertyOf(t, doc, "Holder", "p")
		assert.Nil(t, property.Constraints)
		for _, id := range []ir.TypeID{property.Type.Target, componentID("S")} {
			union, ok := doc.Types[id].(*ir.Union)
			require.True(t, ok, "%s: got %T", id, doc.Types[id])
			assert.Equal(t, want, union.Constraints, id)
			assert.Empty(t, union.Unmodeled, id)
		}
	})
}

// TestCollectionBound_IsReadByTheTypesItsSchemaNames pins the collection bounds
// beside a reference: minItems, maxItems and uniqueItems are held by its alias
// or carrier only where the position admits an array, and kept otherwise.
func TestCollectionBound_IsReadByTheTypesItsSchemaNames(t *testing.T) {
	t.Parallel()
	for _, testCase := range []namedRow{
		{
			name: "row 22: a $ref to a string", schema: "{$ref: '#/components/schemas/Str', minItems: 1}",
			kept: []keptAt{{key: "minItems", value: "1"}}, messages: []string{"a use of one of its conjuncts"},
		},
		{
			name: "row 23: a refinement of a string", schema: "{allOf: [" + refTo("Str") + "], minItems: 1, uniqueItems: true}",
			kept: []keptAt{{key: "minItems"}, {key: "uniqueItems"}}, messages: []string{"minItems, uniqueItems"},
		},
		{
			name: "a $ref to an object, the model over it", schema: "{$ref: '#/components/schemas/Obj', minItems: 1}",
			keptOnS: []string{"minItems"},
		},
		{
			name: "a $ref to a tuple", schema: "{$ref: '#/components/schemas/Tup', minItems: 1}",
			extra: "    Tup: {type: array, prefixItems: [{type: string}]}\n",
			held:  &ir.Constraints{MinItems: new(int64(1))}, quiet: true,
		},
		{
			name: "row 24: an entry of a string", schema: "{allOf: [" + refTo("Str") + ", {maxItems: 2}]}",
			kept: []keptAt{{key: "maxItems", entry: "allOf/1", value: "2"}},
		},
		{
			name: "row 25: a $ref to an array", schema: "{$ref: '#/components/schemas/Arr', minItems: 1}",
			held: &ir.Constraints{MinItems: new(int64(1))}, quiet: true,
		},
		{
			name:   "row 26: an entry of an array",
			schema: "{allOf: [" + refTo("Arr") + ", {items: {type: string}, minLength: 1, maxItems: 4}]}",
			held:   &ir.Constraints{MaxItems: new(int64(4))},
			kept:   []keptAt{{key: "minLength", entry: "allOf/1", value: "1"}},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			assertNamedRow(t, testCase)
		})
	}
}

// TestConstraints_AnEntryBoundIsReadByTheTypesItsSchemaNames pins a bound
// written on an inline allOf entry beside an entry naming a type: the bound is
// kept under its own key where the type cannot take it, in either entry order.
func TestConstraints_AnEntryBoundIsReadByTheTypesItsSchemaNames(t *testing.T) {
	t.Parallel()
	for i, order := range [][]string{{refTo("Arr"), "{minLength: 1}"}, {"{minLength: 1}", refTo("Arr")}} {
		at := []int{1, 0}[i]
		t.Run(fmt.Sprintf("row 27: the bound is entry %d", at), func(t *testing.T) {
			t.Parallel()
			assertNamedRow(t, namedRow{
				schema: "{allOf: [" + strings.Join(order, ", ") + "]}", base: componentID("Arr"),
				kept: []keptAt{{key: "minLength", entry: fmt.Sprintf("allOf/%d", at), value: "1"}},
			})
		})
	}
	for n, order := range [][]string{
		{refTo("Str"), "{minLength: 2}", "{minimum: 3}"},
		{refTo("Str"), "{minimum: 3}", "{minLength: 2}"},
		{"{minLength: 2}", "{minimum: 3}", refTo("Str")},
		{"{minimum: 3}", "{minLength: 2}", refTo("Str")},
		{"{minLength: 2}", refTo("Str"), "{minimum: 3}"},
		{"{minimum: 3}", refTo("Str"), "{minLength: 2}"},
	} {
		at := slices.Index(order, "{minimum: 3}")
		t.Run(fmt.Sprintf("row 28: order %d puts the minimum at entry %d", n, at), func(t *testing.T) {
			t.Parallel()
			assertNamedRow(t, namedRow{
				schema: "{allOf: [" + strings.Join(order, ", ") + "]}", held: &ir.Constraints{MinLength: new(int64(2))},
				kept: []keptAt{{key: "minimum", entry: fmt.Sprintf("allOf/%d", at), value: "3"}},
			})
		})
	}
	for i, order := range [][]string{{refTo("Obj"), "{minLength: 1}"}, {"{minLength: 1}", refTo("Obj")}} {
		at := []int{1, 0}[i]
		t.Run(fmt.Sprintf("row 29: the bound is entry %d", at), func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, namedSpec("3.1.0", "{allOf: ["+strings.Join(order, ", ")+"]}", "", false))
			openapitest.RequireNoErrorDiags(t, diags)

			model, ok := typeByName(doc, "S").(*ir.Model)
			require.True(t, ok, "got %T", typeByName(doc, "S"))
			require.NotNil(t, model.Base)
			assert.Equal(t, componentID("Obj"), model.Base.Target)
			assert.Nil(t, model.Constraints)
			entry, ok := model.Unmodeled["openapi:minLength"]
			require.True(t, ok, "got %v", unmodeledKeys(model.Unmodeled))
			assert.JSONEq(t, `1`, string(entry.Value))
			message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo,
				fmt.Sprintf("/components/schemas/S/allOf/%d", at))
			assert.Contains(t, message, "no home for minLength written on this inline entry")
		})
	}
}

// TestAllOf_ACompositionReadsBoundsByTheTypesItComposes pins a bound beside an
// allOf of an object: the model it lowers to holds the bounds an object takes,
// and keeps and reports the others, at the component and at a property.
func TestAllOf_ACompositionReadsBoundsByTheTypesItComposes(t *testing.T) {
	t.Parallel()
	const schema = "{allOf: [{$ref: '#/components/schemas/Obj'}], minLength: 1, minimum: 2, minProperties: 3}"
	doc, diags := parseFull(t, namedSpec("3.1.0", schema, "", false))
	openapitest.RequireNoErrorDiags(t, diags)
	want := &ir.Constraints{MinProperties: new(int64(3))}

	t.Run("row 30: the model holds what an object takes", func(t *testing.T) {
		t.Parallel()
		model, ok := typeByName(doc, "S").(*ir.Model)
		require.True(t, ok, "got %T", typeByName(doc, "S"))
		require.NotNil(t, model.Base)
		assert.Equal(t, componentID("Obj"), model.Base.Target)
		assert.Equal(t, want, model.Constraints)
	})
	t.Run("row 31: the model keeps what it cannot hold", func(t *testing.T) {
		t.Parallel()
		typeDef := typeByName(doc, "S")
		assert.Subset(t, unmodeledKeys(typeDef.Common().Unmodeled), []string{"openapi:minLength", "openapi:minimum"})
		message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, namedS)
		assert.Contains(t, message, "minLength, minimum")
		assert.Contains(t, message, `a node of kind "model"`)
	})
	t.Run("row 32: the node a property owns reads the same, and the property none", func(t *testing.T) {
		t.Parallel()
		property := propertyOf(t, doc, "Holder", "p")
		assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/Holder/properties/p"), property.Type.Target)
		assert.Nil(t, property.Constraints)
		assert.Empty(t, property.Unmodeled)
		node, ok := doc.Types[property.Type.Target].(*ir.Model)
		require.True(t, ok, "got %T", doc.Types[property.Type.Target])
		assert.Equal(t, want, node.Constraints)
		assert.Subset(t, unmodeledKeys(node.Unmodeled), []string{"openapi:minLength", "openapi:minimum"})
	})
}

// TestAllOf_AnEmptyConjunctionKeepsEveryBound pins row 33: the conjuncts of
// the named schema share no kind, so it admits none and none of the bounds is
// read, as it would be were the named schema null alone. Each position that
// admits nothing is a bottom of its own, so S and the property each draw their
// own warning beside the one at ArrAndObj, naming the target that admits no
// value: a reader of S alone learns that S is empty.
func TestAllOf_AnEmptyConjunctionKeepsEveryBound(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, namedSpec("3.1.0", "{allOf: ["+refTo("ArrAndObj")+"], minLength: 1}",
		"    ArrAndObj: {allOf: ["+refTo("Arr")+", "+refTo("Obj")+"]}\n", false))
	openapitest.RequireNoErrorDiags(t, diags)

	model, ok := typeByName(doc, "S").(*ir.Model)
	require.True(t, ok, "got %T", typeByName(doc, "S"))
	assert.Nil(t, model.Constraints)
	assert.Contains(t, model.Unmodeled, "openapi:minLength")
	assert.Nil(t, propertyOf(t, doc, "Holder", "p").Constraints)

	var warnings []string
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityWarning {
			assert.Equal(t, diag.UnsatisfiableSchema, diagnostic.Code, "%+v", diagnostic)
			warnings = append(warnings, string(diagnostic.Provenance.Pointer))
		}
	}
	assert.ElementsMatch(t, []string{"/components/schemas/ArrAndObj", namedP, namedS}, warnings, "%+v", diags)
	for _, at := range []string{namedS, namedP} {
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.UnsatisfiableSchema, ir.SeverityWarning, at),
			"(allOf/0: no value)", "%s names its target as admitting nothing", at)
	}
}

// distributedSpec writes a union beside an allOf and the bounds the variants
// and the union are read for, the allOf naming an object at D, and at E a
// schema declaring no type beside a union admitting a string, which no model
// is and which no union distributes over.
const distributedSpec = `openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    D:
      allOf: [{$ref: '#/components/schemas/Obj'}]
      oneOf:
        - {properties: {a: {type: string}}, required: [a]}
        - {properties: {b: {type: string}}, required: [b]}
      minLength: 1
      minProperties: 2
    Obj: {type: object, properties: {k: {type: string}}}
    E:
      allOf: [{$ref: '#/components/schemas/Open'}]
      oneOf:
        - {properties: {a: {type: string}}, required: [a]}
        - {type: string}
      minLength: 1
      minProperties: 2
    Open: {description: declares no type}
`

// TestUnion_ADistributedBodyReadsBoundsByTheTypesItComposes pins a bound beside
// a union distributed over an allOf naming an object: each variant, a model,
// holds the bounds an object takes, and the union keeps the one no variant
// takes, once, with its report. Beside a schema admitting every kind, which
// says nothing of the kind, a union admitting a string is the Union its flat
// spelling is, holding both bounds and keeping the $ref.
func TestUnion_ADistributedBodyReadsBoundsByTheTypesItComposes(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, distributedSpec)
	openapitest.RequireNoErrorDiags(t, diags)

	t.Run("row 34: each variant holds minProperties", func(t *testing.T) {
		t.Parallel()
		for _, branch := range []string{"0", "1"} {
			id := ir.TypeID("type/composed/components/schemas/D/oneOf/" + branch)
			model, ok := doc.Types[id].(*ir.Model)
			require.True(t, ok, "%s: got %T", id, doc.Types[id])
			assert.Equal(t, &ir.Constraints{MinProperties: new(int64(2))}, model.Constraints, id)
		}
	})
	t.Run("row 35: the union keeps minLength and reports it", func(t *testing.T) {
		t.Parallel()
		union, ok := typeByName(doc, "D").(*ir.Union)
		require.True(t, ok, "got %T", typeByName(doc, "D"))
		assert.Contains(t, union.Unmodeled, "openapi:minLength")
		assert.NotContains(t, union.Unmodeled, "openapi:minProperties")
		message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/D")
		assert.Contains(t, message, "minLength")
		assert.NotContains(t, message, "minProperties")
		assert.NotContains(t, marshalForTest(t, doc), `"openapi:minProperties"`)
	})
	t.Run("the union beside a schema admitting every kind holds both", func(t *testing.T) {
		t.Parallel()
		union, ok := typeByName(doc, "E").(*ir.Union)
		require.True(t, ok, "got %T", typeByName(doc, "E"))
		assert.Equal(t, &ir.Constraints{MinLength: new(int64(1)), MinProperties: new(int64(2))}, union.Constraints)
		assert.Equal(t, []string{"openapi:$ref"}, unmodeledKeys(union.Unmodeled))
		assert.EqualValues(t, "/components/schemas/E/allOf/0", union.Unmodeled["openapi:$ref"].Provenance.Pointer)
	})
}

// budgetSpec writes a position naming a schema of n entries none of which
// declares a type, beside an array, in either order.
func budgetSpec(n int) string {
	var builder strings.Builder
	builder.WriteString("    Wide: {allOf: [" + strings.TrimSuffix(strings.Repeat(refTo("Open")+", ", n), ", ") + "]}\n")
	builder.WriteString("    Open: {description: no type}\n    Arr: {type: array, items: {type: string}}\n")
	builder.WriteString("    H:\n      type: object\n      properties:\n")
	builder.WriteString("        wideFirst: {allOf: [" + refTo("Wide") + ", " + refTo("Arr") + "], minLength: 1}\n")
	builder.WriteString("        arrFirst: {allOf: [" + refTo("Arr") + ", " + refTo("Wide") + "], minLength: 1}\n")
	return openapitest.ComponentSpec(builder.String())
}

// TestConstraints_AReadOfAnySizeKeepsTheBoundInEitherOrder pins that the read
// of the named schemas is decided whatever it takes in, so no answer turns on
// the order an allOf lists its entries in: where the read is cut, the kinds,
// read whole, are an array alone, so each property is a List keeping the
// string bound beside it, with one report at the position.
func TestConstraints_AReadOfAnySizeKeepsTheBoundInEitherOrder(t *testing.T) {
	t.Parallel()
	for _, n := range []int{254, 255} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, budgetSpec(n))
			openapitest.RequireNoErrorDiags(t, diags)
			for _, wire := range []string{"wideFirst", "arrFirst"} {
				property := propertyOf(t, doc, "H", wire)
				assert.Nil(t, property.Constraints, wire)
				node, ok := doc.Types[property.Type.Target].(*ir.List)
				require.True(t, ok, "%s: got %T", wire, doc.Types[property.Type.Target])
				assert.Contains(t, node.Unmodeled, "openapi:minLength", wire)
				assert.Len(t, diagsAtPointer(diags, diag.DegradedConstruct, "/components/schemas/H/properties/"+wire), 1, wire)
			}
		})
	}
}

// recursiveSpec writes a $recursiveRef and a $dynamicRef each beside a bound its
// target cannot take.
const recursiveSpec = `openapi: 3.1.0
jsonSchemaDialect: https://json-schema.org/draft/2019-09/schema
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Tree:
      $id: https://example.com/tree
      $recursiveAnchor: true
      type: array
      items: {$recursiveRef: '#', minLength: 1}
    Dyn:
      $id: https://example.com/dyn
      $dynamicAnchor: node
      type: array
      items: {$dynamicRef: '#node', minLength: 1}
`

// TestConstraints_AnExpandedReferenceIsNamedByItsKeyword pins row 41: the report
// of a bound kept beside an expanded reference names the keyword the schema
// wrote, a $recursiveRef or a $dynamicRef, and the bound is kept.
func TestConstraints_AnExpandedReferenceIsNamedByItsKeyword(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, recursiveSpec)
	openapitest.RequireNoErrorDiags(t, diags)
	for _, testCase := range []struct{ at, has, hasNot string }{
		{"/components/schemas/Tree/items", "its $recursiveRef expands to", "$dynamicRef"},
		{"/components/schemas/Dyn/items", "its $dynamicRef expands to", "$recursiveRef"},
	} {
		message := openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, testCase.at)
		assert.Contains(t, message, testCase.has, testCase.at)
		assert.NotContains(t, message, testCase.hasNot, testCase.at)
		assert.Contains(t, message, "minLength", testCase.at)
	}
	for _, name := range []string{"Tree", "Dyn"} {
		items, ok := doc.Types[ir.TypeID("type/anonymous/components/schemas/"+name+"/items")]
		require.True(t, ok, name)
		assert.Contains(t, items.Common().Unmodeled, "openapi:minLength", name)
		assert.Nil(t, irtest.ConstraintsOf(items), name)
	}
}

// reportedAt renders diags as a sorted multiset of severity, code and pointer,
// what a declaration order must not change.
func reportedAt(diags []ir.Diagnostic) []string {
	out := make([]string, 0, len(diags))
	for _, diagnostic := range diags {
		out = append(out, fmt.Sprintf("%s %s %s", diagnostic.Severity, diagnostic.Code, diagnostic.Provenance.Pointer))
	}
	slices.Sort(out)
	return out
}

// TestConstraints_ABoundIsReadTheSameInEitherDeclarationOrder compiles a row
// with the schemas it names declared after it and before it, and holds the two
// documents equal: the types read are the source's, not the order lowering
// reached them in.
func TestConstraints_ABoundIsReadTheSameInEitherDeclarationOrder(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct{ name, schema string }{
		{"row 1", "{allOf: [" + refTo("Arr") + "], minLength: 1}"},
		{"row 2", "{$ref: '#/components/schemas/Arr', minLength: 1}"},
		{"row 19", "{anyOf: [" + refTo("Arr") + ", " + refTo("Obj") + "], minLength: 1}"},
		{"row 22", "{$ref: '#/components/schemas/Str', minItems: 1}"},
		{"row 27", "{allOf: [" + refTo("Arr") + ", {minLength: 1}]}"},
		{"row 30", "{allOf: [" + refTo("Obj") + "], minLength: 1, minimum: 2, minProperties: 3}"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			after, afterDiags := parseFull(t, namedSpec("3.1.0", testCase.schema, "", false))
			before, beforeDiags := parseFull(t, namedSpec("3.1.0", testCase.schema, "", true))
			assert.Empty(t, cmp.Diff(after.Types, before.Types, orderInvariantIR()...), "(-after +before)")
			assert.Equal(t, reportedAt(afterDiags), reportedAt(beforeDiags))
			assert.NotEmpty(t, afterDiags, "a row that reports nothing compares nothing")
		})
	}
}

// TestConstraints_AReferenceLandingOnAPropertyReadsItsNode pins a $ref naming a
// property's own schema, a union's or an enum's with a bound beside it: the
// bound is on the node the property owns, in the Union's or the Enum's
// Constraints (GitHub #2004), which the property and the landing both reach
// through their references, neither holding a copy, whichever of the two is
// declared first (GitHub #1924, #1988).
func TestConstraints_AReferenceLandingOnAPropertyReadsItsNode(t *testing.T) {
	t.Parallel()
	const holder = "    H: {type: object, properties: {u: {oneOf: [{type: string}, {type: integer}], minLength: 1}, " +
		"e: {type: string, enum: [a, bb], minLength: 1}}}\n"
	const landing = "    A: {type: object, properties: {qu: {$ref: '#/components/schemas/H/properties/u'}, " +
		"qe: {$ref: '#/components/schemas/H/properties/e'}}}\n"
	first, firstDiags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", holder+landing))
	later, laterDiags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", landing+holder))
	openapitest.RequireNoErrorDiags(t, firstDiags)
	assert.Empty(t, cmp.Diff(first.Types, later.Types, orderInvariantIR()...))
	assert.Equal(t, reportedAt(firstDiags), reportedAt(laterDiags))

	want := &ir.Constraints{MinLength: new(int64(1))}
	for _, doc := range []*ir.Document{first, later} {
		union, ok := doc.Types["type/anonymous/components/schemas/H/properties/u"].(*ir.Union)
		require.True(t, ok, "got %T", doc.Types["type/anonymous/components/schemas/H/properties/u"])
		assert.Equal(t, want, union.Constraints)
		assert.Nil(t, propertyOf(t, doc, "H", "u").Constraints)
		enum, ok := doc.Types["type/anonymous/components/schemas/H/properties/e"].(*ir.Enum)
		require.True(t, ok, "got %T", doc.Types["type/anonymous/components/schemas/H/properties/e"])
		assert.Equal(t, want, enum.Constraints)
		assert.NotContains(t, enum.Unmodeled, "openapi:minLength")
		assert.Nil(t, propertyOf(t, doc, "H", "e").Constraints)
		for _, name := range []string{"qu", "qe"} {
			property := propertyOf(t, doc, "A", name)
			assert.Nil(t, property.Constraints, name)
			assert.Empty(t, property.Unmodeled, name)
		}
	}
}

// TestConstraints_ABoundBesideAUnionItsTypeExcludesIsKept pins a type written
// beside a union whose branches admit none of it: the body lowers to a shared
// primitive and keeping its unread keywords hoists an alias over it, which
// holds no bound, since the position admits no kind, and keeps the bound with a
// report, as the union beside it is kept.
func TestConstraints_ABoundBesideAUnionItsTypeExcludesIsKept(t *testing.T) {
	t.Parallel()
	schema := "{type: string, oneOf: [" + refTo("Arr") + ", " + refTo("Obj") + "], minLength: 1}"
	doc, diags := parseFull(t, namedSpec("3.1.0", schema, "", false))
	openapitest.RequireNoErrorDiags(t, diags)

	property := propertyOf(t, doc, "Holder", "p")
	assert.Nil(t, property.Constraints)
	for at, id := range map[string]ir.TypeID{namedS: componentID("S"), namedP: "type/anonymous" + namedP} {
		alias, ok := doc.Types[id].(*ir.Scalar)
		require.True(t, ok, "%s: got %T", at, doc.Types[id])
		assert.Equal(t, ir.TypeID("type/primitive/string"), alias.Base.Target, at)
		assert.Nil(t, alias.Constraints, at)
		entry, kept := alias.Unmodeled["openapi:minLength"]
		require.True(t, kept, "%s: got %v", at, unmodeledKeys(alias.Unmodeled))
		assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason, at)
		assert.Equal(t, at+"/minLength", string(entry.Provenance.Pointer), at)
		assert.Contains(t, alias.Unmodeled, "openapi:oneOf", at)
		var bound []string
		for _, diagnostic := range diagsAtPointer(diags, diag.DegradedConstruct, at) {
			if strings.Contains(diagnostic.Message, "minLength") {
				bound = append(bound, diagnostic.Message)
			}
		}
		require.Len(t, bound, 1, at)
		assert.Contains(t, bound[0], `a node of kind "scalar"`, at)
	}
}

// TestAllOf_ABoundBesideAnEntrysOwnRefIsThePositions pins a bound written
// beside the $ref of an allOf entry: a conjunct of the position, as the same
// bound on an entry of its own is, read by what the position lowers to. One
// its node takes is held there; one it cannot take keeps the entry, with a
// report at it; and no node sits at the entry.
func TestAllOf_ABoundBesideAnEntrysOwnRefIsThePositions(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, schema, kept string
		held               *ir.Constraints
	}{
		{name: "a value bound beside an array", schema: "{allOf: [{$ref: '#/components/schemas/Arr', minLength: 1}]}",
			kept: "minLength"},
		{name: "a collection bound beside a string", schema: "{allOf: [{$ref: '#/components/schemas/Str', minItems: 2}]}",
			kept: "minItems"},
		{name: "a value bound the target takes", held: &ir.Constraints{MinLength: new(int64(1))},
			schema: "{allOf: [{$ref: '#/components/schemas/Str', minLength: 1}]}"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, namedSpec("3.1.0", testCase.schema, "", false))
			openapitest.RequireNoErrorDiags(t, diags)

			at := namedS + "/allOf/0"
			assert.NotContains(t, doc.Types, "type/anonymous"+ir.TypeID(at), "no node at the entry")
			scalar, ok := doc.Types[componentID("S")].(*ir.Scalar)
			require.True(t, ok, "got %T", doc.Types[componentID("S")])
			assert.Equal(t, testCase.held, scalar.Constraints)
			if testCase.held != nil {
				assert.Empty(t, scalar.Unmodeled)
				assert.Empty(t, diags)
				return
			}
			// The bound the entry writes beside its $ref is kept on its own, as
			// an inline entry's is, at the keyword, and reported at the entry.
			assert.Equal(t, []string{"openapi:" + testCase.kept}, unmodeledKeys(scalar.Unmodeled))
			assert.Equal(t, ir.ReasonDegradedLowering, scalar.Unmodeled["openapi:"+testCase.kept].Reason)
			assert.Equal(t, at+"/"+testCase.kept, string(scalar.Unmodeled["openapi:"+testCase.kept].Provenance.Pointer))
			reports := diagsAtPointer(diags, diag.DegradedConstruct, at)
			require.Len(t, reports, 1)
			assert.Equal(t, ir.SeverityInfo, reports[0].Severity)
		})
	}
}

// TestConstraints_ATypeListReadsWhatThePositionAdmits pins a bound written
// beside a type list an allOf narrows: the Union's variants and the keeping of
// unread keywords beside them both read the kinds the position admits, so a
// bound only an excluded variant would take is held by none and kept once,
// whether it is written on an entry or beside the allOf, while the variant the
// position admits holds its own.
func TestConstraints_ATypeListReadsWhatThePositionAdmits(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct{ name, schema, key, value, reportAt string }{
		{name: "a bound on an entry", key: "minimum", value: "1", reportAt: "/allOf/1",
			schema: "{type: [string, integer], allOf: [{type: [string, boolean]}, {minimum: 1}], minLength: 2}"},
		{name: "a bound beside the allOf", key: "minimum", value: "1",
			schema: "{type: [string, integer], allOf: [{type: [string, boolean]}], minimum: 1, minLength: 2}"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, namedSpec("3.1.0", testCase.schema, "", false))
			openapitest.RequireNoErrorDiags(t, diags)

			assert.Nil(t, propertyOf(t, doc, "Holder", "p").Constraints)
			for at, id := range map[string]ir.TypeID{namedS: componentID("S"), namedP: "type/anonymous" + namedP} {
				union, ok := doc.Types[id].(*ir.Union)
				require.True(t, ok, "%s: got %T", at, doc.Types[id])
				var held []*ir.Constraints
				for _, variant := range union.Variants {
					if cons := irtest.ConstraintsOf(doc.Types[variant.Type.Target]); cons != nil {
						held = append(held, cons)
					}
				}
				assert.Equal(t, []*ir.Constraints{{MinLength: new(int64(2))}}, held, at)
				entry, kept := union.Unmodeled["openapi:"+testCase.key]
				require.True(t, kept, "%s: got %v", at, unmodeledKeys(union.Unmodeled))
				assert.JSONEq(t, testCase.value, string(entry.Value), at)
				assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at+testCase.reportAt),
					"minimum", at)
			}
		})
	}
}

// TestConstraints_ANamedSchemasDynamicReferenceIsReadThrough pins a schema a
// position names that writes a dynamic reference of its own: the bound is read
// by what that reference expands to, so beside a $ref or an allOf of it it is
// kept where that is an array and held where it is a string.
func TestConstraints_ANamedSchemasDynamicReferenceIsReadThrough(t *testing.T) {
	t.Parallel()
	const extra = `    DL: {$dynamicRef: '#list'}
    DS: {$dynamicRef: '#node'}
    List: {$dynamicAnchor: list, type: array, items: {type: string}}
`
	for _, row := range []namedRow{
		{
			name: "beside a $ref", schema: "{$ref: '#/components/schemas/DL', minLength: 1}", extra: extra,
			kept: []keptAt{{key: "minLength"}}, messages: []string{"a use of one of its conjuncts"},
		},
		{
			name: "beside a $ref naming a string", schema: "{$ref: '#/components/schemas/DS', minLength: 1}", extra: extra,
			held: &ir.Constraints{MinLength: new(int64(1))},
		},
		{
			name: "beside an allOf naming DL", schema: "{allOf: [" + refTo("DL") + "], minLength: 1}", extra: extra,
			kept: []keptAt{{key: "minLength"}}, messages: []string{"a use of one of its allOf conjuncts"},
		},
		{
			name: "beside an allOf naming DS", schema: "{allOf: [" + refTo("DS") + "], minLength: 1}", extra: extra,
			held: &ir.Constraints{MinLength: new(int64(1))},
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			assertNamedRow(t, row)
		})
	}
}

// TestConstraints_AnInlineEntryIsReadAtItsOwnPointer pins that an inline
// entry is read where it is written: its dynamic reference resolves in its own
// schema resource, so one under an identifier of its own names no anchor of the
// document's, which makes it the $ref it spells, resolving nowhere: it admits
// every kind and cuts nothing, so the top type the position lowers to holds
// the property count. One in the document's resource, the allOf's only entry,
// is in place and expands as written at the schema, so the position is the
// array's use keeping the property count, as the flat spelling does.
func TestConstraints_AnInlineEntryIsReadAtItsOwnPointer(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, entry string
		held        *ir.Constraints
		model       bool
		errs        []string
	}{
		{name: "in the document's resource", entry: "{$dynamicRef: '#list'}"},
		{name: "in a resource of its own", entry: "{$id: 'https://example.com/inner', $dynamicRef: '#list'}",
			held: &ir.Constraints{MinProperties: new(int64(1))},
			errs: []string{"openapi/unresolved-ref at /components/schemas/S/allOf/0"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    S: {allOf: ["+testCase.entry+"], minProperties: 1}\n"+
				"    List: {$dynamicAnchor: list, type: array, items: {type: string}}\n"))
			var errs []string
			for _, diagnostic := range diags {
				if diagnostic.Severity == ir.SeverityError {
					errs = append(errs, diagnostic.Code+" at "+string(diagnostic.Provenance.Pointer))
				}
			}
			assert.Equal(t, testCase.errs, errs, "%+v", diags)
			typeDef := typeByName(doc, "S")
			assert.Equal(t, testCase.model, typeDef.Kind() == ir.KindModel, "got %T", typeDef)
			assert.Equal(t, testCase.held, irtest.ConstraintsOf(typeDef))
			_, kept := typeDef.Common().Unmodeled["openapi:minProperties"]
			assert.Equal(t, testCase.held == nil, kept, "got %v", unmodeledKeys(typeDef.Common().Unmodeled))
		})
	}
}
