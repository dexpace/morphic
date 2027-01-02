// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"fmt"
	"go/ast"
	"go/constant"
	"go/types"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/ir"
)

// gateDialect is a dialect a schema is read in: a minor's own where dialect is
// "", and otherwise the one its document's jsonSchemaDialect names.
type gateDialect struct{ version, dialect string }

// gateDialects are each minor's own dialect and each the dialect table has rows
// for (specrules' schemaDialects), named in a document of the minor naming it.
// TestGateDialects_AreTheDeclaredOnes holds the list to both.
var gateDialects = []gateDialect{
	{"3.0.3", ""}, {"3.1.0", ""}, {"3.2.0", ""},
	{"3.1.0", "https://spec.openapis.org/oas/3.1/dialect/base"},
	{"3.1.0", "https://spec.openapis.org/oas/3.1/dialect/2024-10-25"},
	{"3.1.0", "https://spec.openapis.org/oas/3.1/dialect/2024-11-10"},
	{"3.2.0", "https://spec.openapis.org/oas/3.2/dialect/2025-09-17"},
	{"3.2.0", "https://spec.openapis.org/oas/3.2/dialect/2026-02-26"},
	{"3.1.0", "https://json-schema.org/draft/2020-12/schema"},
	{"3.1.0", "https://json-schema.org/draft/2019-09/schema"},
	{"3.1.0", "http://json-schema.org/draft-07/schema#"},
	{"3.1.0", "http://json-schema.org/draft-06/schema#"},
	{"3.1.0", "http://json-schema.org/draft-04/schema#"},
}

// TestGateDialects_AreTheDeclaredOnes holds gateDialects to what specrules
// declares: a minor's own dialect for each Minor constant, and a named one for
// each id schemaDialects lists, so a dialect added there is written here too.
func TestGateDialects_AreTheDeclaredOnes(t *testing.T) {
	t.Parallel()
	loadedPackage, err := decls.Load("github.com/dexpace/morphic/compilers/openapi/internal/specrules")
	require.NoError(t, err)
	minorType, err := loadedPackage.Named("Minor")
	require.NoError(t, err)
	var declaredMinors, declaredIDs []string
	for declared := range loadedPackage.Objects[*types.Const]() {
		if !types.Identical(declared.Type(), minorType) {
			continue
		}
		value, exact := constant.Uint64Val(declared.Val())
		require.True(t, exact, declared.Name())
		declaredMinors = append(declaredMinors, specrules.Minor(value).String())
	}
	for _, file := range loadedPackage.Syntax {
		for _, declaration := range file.Decls {
			if function, ok := declaration.(*ast.FuncDecl); ok && function.Name.Name == "schemaDialects" {
				declaredIDs = append(declaredIDs, dialectIDs(t, loadedPackage.Info, function.Body)...)
			}
		}
	}
	require.NotEmpty(t, declaredMinors, "specrules declares its minors")
	require.NotEmpty(t, declaredIDs, "schemaDialects declares the dialects")

	var minors, ids []string
	for _, dialect := range gateDialects {
		if dialect.dialect != "" {
			ids = append(ids, dialect.dialect)
			continue
		}
		minor, ok := specrules.ParseMinor(dialect.version)
		require.True(t, ok, dialect.version)
		minors = append(minors, minor.String())
	}
	assert.ElementsMatch(t, declaredMinors, minors, "a minor's own dialect for each Minor")
	assert.ElementsMatch(t, declaredIDs, ids, "a named dialect for each schemaDialects lists")
}

// dialectIDs returns the value of each id field body writes, as the compiler
// reads the constant.
func dialectIDs(t *testing.T, info *types.Info, body *ast.BlockStmt) []string {
	t.Helper()
	var ids []string
	ast.Inspect(body, func(node ast.Node) bool {
		field, ok := node.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		if key, named := field.Key.(*ast.Ident); named && key.Name == "id" {
			value := info.Types[field.Value].Value
			require.True(t, value != nil && value.Kind() == constant.String, "an id is a string constant")
			ids = append(ids, constant.StringVal(value))
		}
		return true
	})
	return ids
}

// gatePosition is a position a $ref can be written at: in the component S, S
// itself among them, or as the request body, each spelt around %s.
type gatePosition struct {
	name, component, body string
	at                    jsontext.Pointer
}

// gatePositions are the positions the alias gate decides for.
var gatePositions = []gatePosition{
	{"items", "{type: array, items: %s}", "", "/components/schemas/S/items"},
	{"prefixItems", "{type: array, prefixItems: [%s]}", "", "/components/schemas/S/prefixItems/0"},
	{"an allOf entry", "{allOf: [%s, {description: d}]}", "", "/components/schemas/S/allOf/0"},
	{"additionalProperties", "{type: object, additionalProperties: %s}", "", "/components/schemas/S/additionalProperties"},
	{"a oneOf branch", "{oneOf: [%s, {type: integer}]}", "", "/components/schemas/S/oneOf/0"},
	{"a request body", "{type: integer}", "%s", "/paths/~1p/post/requestBody/content/application~1json/schema"},
	{"the component", "%s", "", "/components/schemas/S"},
}

// The targets a gate test's $ref names: a string, which a position lowered to
// a use of it holds an alias over, and an object, which it holds a Model over.
const (
	stringTarget = "{type: string}"
	objectTarget = "{type: object, properties: {t: {type: string}}}"
)

// gateDocument is a document of dialect writing written at position, beside
// the component T, written as target, its $ref names.
func gateDocument(target string, dialect gateDialect, position gatePosition, written string) string {
	component, body := position.component, "{type: integer}"
	if position.body != "" {
		body = fmt.Sprintf(position.body, written)
	} else {
		component = fmt.Sprintf(position.component, written)
	}
	var named string
	if dialect.dialect != "" {
		named = "jsonSchemaDialect: '" + dialect.dialect + "'\n"
	}
	return "openapi: " + dialect.version + "\ninfo: {title: T, version: \"1\"}\n" + named +
		"paths:\n  /p:\n    post:\n      requestBody: {content: {application/json: {schema: " + body + "}}}\n" +
		"      responses: {'204': {description: d}}\n" +
		"components:\n  schemas:\n    T: " + target + "\n    S: " + component + "\n"
}

// takenSpellings writes each key unknownTaken can return beside a $ref, with
// what it needs beside it: additionalItems is taken only beside a list of items.
var takenSpellings = map[string][]string{
	"additionalItems":  {"items: [{type: string}], additionalItems: false"},
	"definitions":      {"definitions: {X: {type: string}}"},
	"$recursiveAnchor": {"$recursiveAnchor: true", "$recursiveAnchor: false"},
	"$recursiveRef":    {"$recursiveRef: '#'"},
}

// TestAliasGate_AgreesWithTheUnknownKeywordKeeper holds the alias gate's
// reading of KeepUnknownKeywords to what KeepUnknownKeywords stores, for each
// key unknownTaken returns in each dialect, written beside a $ref at each
// position (holdGateToKeeper). The keys are read off unknownTaken at a schema
// meeting each of its conditions the dialect admits, so a key it comes to
// return is written too, and one takenSpellings cannot write fails here.
func TestAliasGate_AgreesWithTheUnknownKeywordKeeper(t *testing.T) {
	t.Parallel()
	var written int
	for _, dialect := range gateDialects {
		for _, key := range takenKeys(t, dialect) {
			written++
			spellings, ok := takenSpellings[key]
			require.True(t, ok, "takenSpellings writes %s", key)
			for _, spelling := range spellings {
				for _, position := range gatePositions {
					name := strings.Join([]string{dialect.version, dialect.dialect, spelling, position.name}, " ")
					t.Run(name, func(t *testing.T) {
						t.Parallel()
						holdGateToKeeper(t, stringTarget, dialect, position, key, spelling)
					})
				}
			}
		}
	}
	require.Positive(t, written, "some dialect's unknownTaken returned a key")
}

// takenKeys returns the keys unknownTaken returns in dialect at a schema
// beside a $ref writing every key it can, a list of items only where the
// dialect reads one, as the drafts do: elsewhere the list is refused.
func takenKeys(t *testing.T, dialect gateDialect) []string {
	t.Helper()
	const every = "{$ref: '#/components/schemas/T', definitions: {X: {type: string}}, $recursiveAnchor: true, $recursiveRef: '#'"
	at := gatePositions[0].at
	lowerer, _ := schema.LoweredFor(t, gateDocument(stringTarget, dialect, gatePositions[0], every+"}"))
	if lowerer.Ctx.Rules().RulesAt(lowerer.Ctx.DocPointer(at)).Takes("items", specrules.List) {
		lowerer, _ = schema.LoweredFor(t, gateDocument(stringTarget, dialect, gatePositions[0], every+", items: [{type: string}], additionalItems: false}"))
	}
	statementValue := lowerer.Ctx.Statements().At(reftable.DocumentPointer{Doc: reftable.Source, Pointer: at})
	return schema.UnknownTaken(lowerer.Ctx, statementValue.Schema, at)
}

// TestAliasGate_ATakenKeyLowersToTheTarget names the spellings whose gate once
// read a key unknown-keyword keeping takes as one it keeps, hoisting an alias
// holding nothing: a draft's definitions and 2019-09's $recursiveAnchor beside
// a $ref, over a string and over an object, whose component S once lowered to
// an alias where its bare $ref lowers to the Model.
func TestAliasGate_ATakenKeyLowersToTheTarget(t *testing.T) {
	t.Parallel()
	draft04 := gateDialect{"3.1.0", "http://json-schema.org/draft-04/schema#"}
	draft07 := gateDialect{"3.1.0", "http://json-schema.org/draft-07/schema#"}
	draft2019 := gateDialect{"3.1.0", "https://json-schema.org/draft/2019-09/schema"}
	for _, testCase := range []struct {
		name     string
		dialect  gateDialect
		key      string
		spelling string
	}{
		{"draft-04 definitions", draft04, "definitions", "definitions: {X: {type: string}}"},
		{"draft-07 definitions", draft07, "definitions", "definitions: {X: {type: string}}"},
		{"2019-09 $recursiveAnchor true", draft2019, "$recursiveAnchor", "$recursiveAnchor: true"},
		{"2019-09 $recursiveAnchor false", draft2019, "$recursiveAnchor", "$recursiveAnchor: false"},
	} {
		for _, position := range []gatePosition{gatePositions[0], gatePositions[2], gatePositions[3], gatePositions[6]} {
			for _, target := range []string{stringTarget, objectTarget} {
				t.Run(testCase.name+" at "+position.name+" over "+target, func(t *testing.T) {
					t.Parallel()
					holdGateToKeeper(t, target, testCase.dialect, position, testCase.key, testCase.spelling)
					doc, _ := parseFull(t, gateDocument(target, testCase.dialect, position, "{$ref: '#/components/schemas/T', "+testCase.spelling+"}"))
					assert.False(t, keptFrom(doc, jsonpointer.Append(position.at, testCase.key)), "nothing keeps %s", testCase.key)
				})
			}
		}
	}
}

// holdGateToKeeper compiles spelling, which writes key, beside a $ref to
// target at position and holds the gate to what is kept: keepsUnknownKeywords
// says what KeepUnknownKeywords keeps there, a node hoisted at the
// position, which the bare $ref does not build, keeps something, and where
// nothing of key is kept the position lowers as the bare $ref does.
func holdGateToKeeper(t *testing.T, target string, dialect gateDialect, position gatePosition, key, spelling string) {
	t.Helper()
	src := gateDocument(target, dialect, position, "{$ref: '#/components/schemas/T', "+spelling+"}")
	lowerer, _ := schema.LoweredFor(t, src)
	statementValue := lowerer.Ctx.Statements().At(reftable.DocumentPointer{Doc: reftable.Source, Pointer: position.at})
	var kept ir.Unmodeled
	schema.KeepUnknownKeywords(lowerer.Ctx, &kept, statementValue.Schema, position.at, nil)
	assert.Equal(t, len(kept) > 0, schema.KeepsUnknownKeywords(lowerer.Ctx, statementValue.Schema, position.at),
		"the gate reads what KeepUnknownKeywords keeps")

	doc, diags := parseFull(t, src)
	openapitest.RequireNoErrorDiags(t, diags)
	bare, _ := parseFull(t, gateDocument(target, dialect, position, "{$ref: '#/components/schemas/T'}"))
	id := lowerer.Ctx.IDs().ForPointer(position.at)
	if node, hoisted := doc.Types[id]; hoisted && bare.Types[id] == nil {
		assert.NotEmpty(t, node.Common().Unmodeled, "a node hoisted at the position keeps what needed it")
	}
	if !keptFrom(doc, jsonpointer.Append(position.at, key)) {
		assert.Empty(t, cmp.Diff(bare.Types, doc.Types), "keeping nothing, the position lowers as its bare $ref does (-want +got)")
	}
}

// TestAliasGate_AFindingAloneHoistsNoAlias holds the gate to what is kept
// rather than what is reported (holdFindingAlone): a value no JSON renders,
// beside a $ref at each gate position, at each minor for a draft's keywords,
// and beside a string's type at items, under an inline principal or not. An
// extension no JSON holds is left out of what holds it, which then lowers as
// its twin without it.
func TestAliasGate_AFindingAloneHoistsNoAlias(t *testing.T) {
	t.Parallel()
	const ref = "{$ref: '#/components/schemas/T'"
	for _, testCase := range []struct{ spelling, kept string }{
		{"example: .nan", ""}, {"unknownWord: .nan", ""}, {"dependentRequired: {a: [.nan]}", ""},
		{"xml: {x-k: .nan}", ", xml: {}"}, {"discriminator: {propertyName: k, x-k: .nan}", ", discriminator: {propertyName: k}"},
	} {
		for _, position := range gatePositions {
			t.Run(testCase.spelling+" at "+position.name, func(t *testing.T) {
				t.Parallel()
				document := func(written string) string {
					return gateDocument(stringTarget, gateDialect{"3.1.0", ""}, position, written)
				}
				holdFindingAlone(t, document(ref+", "+testCase.spelling+"}"), document(ref+testCase.kept+"}"), position.at, true)
			})
		}
	}
	for _, spelling := range []string{"definitions: .nan", "$recursiveAnchor: .nan", "definitions: {Q: {const: .nan}}"} {
		for _, version := range []string{"3.0.3", "3.1.0", "3.2.0"} {
			for _, position := range []gatePosition{gatePositions[0], gatePositions[2], gatePositions[3], gatePositions[4], gatePositions[5]} {
				t.Run(version+" "+spelling+" at "+position.name, func(t *testing.T) {
					t.Parallel()
					document := func(written string) string {
						return gateDocument(stringTarget, gateDialect{version, ""}, position, written)
					}
					holdFindingAlone(t, document(ref+", "+spelling+"}"), document(ref+"}"), position.at, true)
				})
			}
		}
	}
	for _, spelling := range []string{"required: [.nan]", "minimum: .nan"} {
		for _, version := range []string{"3.0.3", "3.1.0"} {
			t.Run(version+" "+spelling+" under an inline principal", func(t *testing.T) {
				t.Parallel()
				document := func(principal string) string {
					return openapitest.ComponentSpecVer(version, "    S: {type: array, items: {allOf: [{type: string"+principal+"}]}}\n")
				}
				holdFindingAlone(t, document(", "+spelling), document(""), "/components/schemas/S/items", true)
			})
			t.Run(version+" "+spelling+" at items itself", func(t *testing.T) {
				t.Parallel()
				document := func(beside string) string {
					return openapitest.ComponentSpecVer(version, "    S: {type: array, items: {type: string"+beside+"}}\n")
				}
				holdFindingAlone(t, document(", "+spelling), document(""), "/components/schemas/S/items", true)
			})
		}
	}
}

// TestAliasGate_AnObjectTargetHoldsWhatIsKeptAlone holds a position whose
// $ref names an object, which a node of its own would hold as a Model, to the
// gate's rule over a string (holdFindingAlone): a value no JSON renders, or an
// annotation saying nothing, hoists no node.
func TestAliasGate_AnObjectTargetHoldsWhatIsKeptAlone(t *testing.T) {
	t.Parallel()
	const ref = "{$ref: '#/components/schemas/T'"
	own := gateDialect{"3.1.0", ""}
	positions := []gatePosition{gatePositions[0], gatePositions[1], gatePositions[3], gatePositions[4], gatePositions[5]}
	for _, testCase := range []struct {
		spelling string
		reported bool
	}{
		{"example: .nan", true}, {"unknownWord: .nan", true}, {"dependentRequired: {a: [.nan]}", true},
		{"description: ''", false}, {"deprecated: false", false},
	} {
		for _, position := range positions {
			t.Run(testCase.spelling+" at "+position.name, func(t *testing.T) {
				t.Parallel()
				document := func(written string) string { return gateDocument(objectTarget, own, position, written) }
				holdFindingAlone(t, document(ref+", "+testCase.spelling+"}"), document(ref+"}"), position.at, testCase.reported)
			})
		}
	}
}

// TestAliasGate_AnEmptyXMLIsAHintHeld pins the one reading of an empty xml
// beside a $ref, over a string as over an object: it is a hint, so the
// position hoists a node holding it.
func TestAliasGate_AnEmptyXMLIsAHintHeld(t *testing.T) {
	t.Parallel()
	positions := []gatePosition{gatePositions[0], gatePositions[1], gatePositions[3], gatePositions[4], gatePositions[5]}
	for _, target := range []string{stringTarget, objectTarget} {
		for _, position := range positions {
			t.Run(position.name+" over "+target, func(t *testing.T) {
				t.Parallel()
				src := gateDocument(target, gateDialect{"3.1.0", ""}, position, "{$ref: '#/components/schemas/T', xml: {}}")
				doc, _ := parseFull(t, src)
				lowerer, _ := schema.LoweredFor(t, src)
				node, hoisted := doc.Types[lowerer.Ctx.IDs().ForPointer(position.at)]
				require.True(t, hoisted, "an empty xml is a hint a node holds")
				assert.Equal(t, &ir.XMLHints{}, node.Common().XML)
			})
		}
	}
}

// holdFindingAlone compiles src, which writes at the position at a value kept
// nowhere, beside equivalent, src with what a node keeps of that value alone,
// often nothing. src compiles as equivalent does, building no node equivalent
// does not, and draws each finding beyond equivalent's once and within the
// position, some where reported holds.
func holdFindingAlone(t *testing.T, src, equivalent string, at jsontext.Pointer, reported bool) {
	t.Helper()
	doc, diags := parseFull(t, src)
	equivalentDoc, equivalentDiags := parseFull(t, equivalent)
	assert.Empty(t, cmp.Diff(equivalentDoc.Types, doc.Types), "the position compiles as it does without what is kept nowhere (-want +got)")
	findings := findingsBeyond(diags, equivalentDiags)
	assert.Equal(t, reported, len(findings) > 0, "what no JSON renders is reported, and what says nothing is not")
	for found, count := range findings {
		assert.Equal(t, 1, count, "%+v is drawn once", found)
		assert.True(t, strings.HasPrefix(string(found.pointer), string(at)), "%+v sits within the position", found)
	}
}

// finding is a diagnostic as a gate test counts it, without its message.
type finding struct {
	severity ir.Severity
	code     string
	pointer  jsontext.Pointer
}

// findingsBeyond counts each finding of diags beyond those of bare, the
// diagnostics of the same document without what one position writes.
func findingsBeyond(diags, bare []ir.Diagnostic) map[finding]int {
	counted := map[finding]int{}
	for _, diagnostic := range diags {
		counted[finding{diagnostic.Severity, diagnostic.Code, diagnostic.Provenance.Pointer}]++
	}
	for _, diagnostic := range bare {
		key := finding{diagnostic.Severity, diagnostic.Code, diagnostic.Provenance.Pointer}
		if counted[key]--; counted[key] == 0 {
			delete(counted, key)
		}
	}
	return counted
}

// keptFrom reports whether a node or a property of doc keeps verbatim what is
// written at pointer.
func keptFrom(doc *ir.Document, pointer jsontext.Pointer) bool {
	keeps := func(unmodeled ir.Unmodeled) bool {
		for _, entry := range unmodeled {
			if entry.Provenance.Pointer == pointer {
				return true
			}
		}
		return false
	}
	for _, typeDef := range doc.Types {
		if keeps(typeDef.Common().Unmodeled) {
			return true
		}
		if model, ok := typeDef.(*ir.Model); ok {
			for _, property := range model.Properties {
				if keeps(property.Unmodeled) {
					return true
				}
			}
		}
	}
	return false
}
