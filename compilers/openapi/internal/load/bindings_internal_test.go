// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package load

import (
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	soa "github.com/speakeasy-api/openapi/openapi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/engine/docloader"
	"github.com/dexpace/morphic/internal/ctxtest"
	"github.com/dexpace/morphic/ir"
)

// TestBindSchemas_HoldsTheTableToMaxSteps pins the binder's bound where the
// load phase sets it: left unset, as the zero budget.Limit is, the table's work
// would be unbounded, and only a document built to multiply it would show.
func TestBindSchemas_HoldsTheTableToMaxSteps(t *testing.T) {
	t.Parallel()
	doc, diags, err := Load(t.Context(), 0, openapitest.SourceOf(minimal31), Options{})
	require.NoError(t, err)
	require.NotNil(t, doc, "%+v", diags)
	assert.Equal(t, budget.AtMost(reftable.MaxSteps), doc.Bindings.Table().Limit())
}

// TestBindingDiags_ReportsTheBudgetOnce pins that a table whose work ran out is
// reported once, at the document, with the bound it crossed, and that a $ref it
// left unread is not reported unresolved: it was not found wanting.
func TestBindingDiags_ReportsTheBudgetOnce(t *testing.T) {
	t.Parallel()
	root := buildTree(t, schemaRoot("#/components/schemas/B")+"    B: {type: string}\n")
	table := reftable.Build(t.Context(), root, reftable.Config{Self: "spec.yaml", Limit: budget.AtMost(2)})
	require.True(t, table.Exhausted(), "sanity: two steps are not enough to bind the document")

	diags := bindingDiags(places{}, table)

	require.Len(t, diags, 1, "%+v", diags)
	assert.Equal(t, diag.BudgetExceeded, diags[0].Code)
	assert.Equal(t, ir.SeverityError, diags[0].Severity)
	assert.Empty(t, diags[0].Provenance.Pointer, "at the document")
	assert.Contains(t, diags[0].Message, "takes more than 2 steps", "the bound the table crossed")
}

// TestBindAll_ResolvesAKeyWrittenTwiceToItsLastCopy pins where a reference
// object into raw YAML writing a key twice ends: at the key's last copy, as
// the model reads one, wherever the reference is, so the objects the table
// builds there, and every schema and discriminator in them, are held where it
// places them (GitHub #1574).
func TestBindAll_ResolvesAKeyWrittenTwiceToItsLastCopy(t *testing.T) {
	t.Parallel()
	doc, _, err := Load(t.Context(), 0, openapitest.SourceOf(`openapi: 3.1.0
info: {title: t, version: '1'}
paths:
  /a: {get: {parameters: [{$ref: '#/x-params/q'}], responses: {'200': {description: ok}}}}
  /b: {get: {parameters: [{$ref: '#/x-params/q'}], responses: {'200': {description: ok}}}}
x-params:
  q: {name: q, in: query}
  q: {name: r, in: query, schema: {oneOf: [{type: string}], discriminator: {propertyName: k}}}
`), Options{})
	require.NoError(t, err)
	for _, path := range []string{"/a", "/b"} {
		operation := doc.Doc.Paths.GetOrZero(path).GetObject().Get()
		require.NotNil(t, operation, path)
		p := refmodel.ResolveObject[soa.Parameter](doc.Bindings, operation.GetParameters()[0])
		require.NotNil(t, p, path)
		assert.Equal(t, "r", p.GetName(), "%s ends at the last copy", path)
		site, ok := doc.Bindings.Site(p.GetSchema())
		require.True(t, ok, path)
		assert.Equal(t, reftable.DocumentPointer{Pointer: "/x-params/q/schema"}, site, path)
	}
}

// TestBindingDiags_ReportsAFailedRefOnceWhereItIsWrittenAtEveryBudget pins
// the report of a $ref failing in another document's content: at each limit
// the budget cuts the table at, it is reported at most once, at the $ref in
// that document and not at the source $refs whose chains reach it, and a
// table cut before the walk read it reports the budget instead.
func TestBindingDiags_ReportsAFailedRefOnceWhereItIsWrittenAtEveryBudget(t *testing.T) {
	t.Parallel()
	root := buildTree(t, schemaRoot("other.yaml#/X")+"    B: {$ref: 'other.yaml#/P'}\n")
	var other yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("X: {$ref: '#/Y'}\nY: {$ref: '#/Missing'}\nP: {$ref: '#/X'}\n"), &other))
	cfg := reftable.Config{Self: "spec.yaml", Open: func(string, string) (*yaml.Node, error) { return &other, nil }}
	want := []ir.Diagnostic{diag.Newf(ir.SeverityError, diag.UnresolvedRef, ir.Provenance{Source: 1, Pointer: "/Y"},
		`unresolved $ref "#/Missing": it names nothing in the document it points into`)}
	reported, unreported := 0, 0
	// Every limit up to the first the reading fits in, which a table so small
	// reaches well within the cap.
	for limit, exhausted := 1, true; exhausted; limit++ {
		require.Less(t, limit, 1<<12, "the reading fits some limit")
		cfg.Limit = budget.AtMost(limit)
		table := reftable.Build(t.Context(), root, cfg)
		exhausted = table.Exhausted()
		var failed []ir.Diagnostic
		crossed := false
		for _, diagnostic := range bindingDiags(byDocument(table), table) {
			switch diagnostic.Code {
			case diag.UnresolvedRef:
				failed = append(failed, diagnostic)
			case diag.BudgetExceeded:
				crossed = true
			}
		}
		assert.Equal(t, table.Exhausted(), crossed, "a cut table reports the budget, limit %d", limit)
		if len(failed) == 0 {
			unreported++
			continue
		}
		reported++
		assert.Empty(t, cmp.Diff(want, failed), "limit %d", limit)
	}
	assert.Positive(t, reported, "some limit cut short of the full table reports the failure")
	assert.Positive(t, unreported, "and some limit cuts the table before the walk that reads it")
}

// TestBindingDiags_NamesALoopsMembersByTheirDocument pins how a loop is
// reported: once, at its least member, in whichever document holds it, naming
// a member in another document than that one by its pointer in that document's
// name, never by the number the table reads it under. A $ref leading into a
// loop is not reported for it.
func TestBindingDiags_NamesALoopsMembersByTheirDocument(t *testing.T) {
	t.Parallel()
	root := buildTree(t, schemaRoot("other.yaml#/X")+"    B: {$ref: '#/components/schemas/B'}\n"+
		"    C: {$ref: 'other.yaml#/P'}\n    D: {$ref: 'other.yaml#/Q'}\n")
	docs := map[string]string{
		"other.yaml": "X: {$ref: '#/Y'}\nY: {$ref: '#/X'}\nP: {$ref: 'spec.yaml#/components/schemas/C'}\n" +
			"Q: {$ref: 'third.yaml#/R'}\n",
		"third.yaml": "R: {$ref: 'other.yaml#/Q'}\n",
	}
	table := reftable.Build(t.Context(), root, reftable.Config{Self: "spec.yaml", Open: func(name, _ string) (*yaml.Node, error) {
		var node yaml.Node
		return &node, yaml.Unmarshal([]byte(docs[name]), &node)
	}})
	require.Equal(t, 3, table.DocumentCount(), "sanity: the source and the two documents it leads into")

	diags := bindingDiags(byDocument(table), table)
	got := make([]string, 0, len(diags))
	for _, diagnostic := range diags {
		got = append(got, fmt.Sprintf("%d%s: %s", diagnostic.Provenance.Source, diagnostic.Provenance.Pointer, diagnostic.Message))
	}

	const (
		alone    = " refers only to itself, by $ref or by an allOf of $refs alone, so it constrains no value; give it a type, properties or another constraint"
		together = " refer only to each other, by $ref or by an allOf of $refs alone, so none of them constrains a value; give one of them a type, properties or another constraint"
	)
	assert.Empty(t, cmp.Diff([]string{
		"0/components/schemas/B: cyclic $ref: #/components/schemas/B" + alone,
		"0/components/schemas/C: cyclic $ref: #/components/schemas/C, #/P in other.yaml" + together,
		"1/Q: cyclic $ref: #/Q, #/R in third.yaml" + together,
		"1/X: cyclic $ref: #/X, #/Y" + together,
	}, got), "in the order of where each is reported (-want +got)")
}

// TestLoopAdvice_SaysWhatToDoForEachKindAndSize pins the wording of a loop's
// report for a schema and for another object, alone and with others: it names
// the members, says they refer only to each other, and says what to give one.
func TestLoopAdvice_SaysWhatToDoForEachKindAndSize(t *testing.T) {
	t.Parallel()
	one := []reftable.DocumentPointer{{Pointer: "/a"}}
	two := []reftable.DocumentPointer{{Pointer: "/a"}, {Pointer: "/b"}}
	tests := []struct {
		name    string
		loop    reftable.Loop
		members string
		want    string
	}{
		{"a schema alone", reftable.Loop{Members: one}, "#/a",
			"#/a refers only to itself, by $ref or by an allOf of $refs alone, so it constrains no value; " +
				"give it a type, properties or another constraint"},
		{"schemas together", reftable.Loop{Members: two}, "#/a, #/b",
			"#/a, #/b refer only to each other, by $ref or by an allOf of $refs alone, so none of them " +
				"constrains a value; give one of them a type, properties or another constraint"},
		{"a response alone", reftable.Loop{Kind: reftable.RefResponse, Members: one}, "#/a",
			"#/a, a response, refers only to itself by $ref, so it defines none; give it a definition of its own"},
		{"responses together", reftable.Loop{Kind: reftable.RefResponse, Members: two}, "#/a, #/b",
			"#/a, #/b, each a response, refer only to each other by $ref, so none of them defines one; " +
				"give one of them a definition of its own"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, loopAdvice(tt.loop, tt.members))
		})
	}
}

// TestBindSchemas_AChainEndsInTheDocumentItEndsIn pins where the bindings end a
// schema $ref's chain: in the document its last hop lands in, not the one it
// first leaves for, on a schema built for the landing where the model holds
// none there, a boolean one included, which its use site is lent, whichever
// documents the chain passes.
func TestBindSchemas_AChainEndsInTheDocumentItEndsIn(t *testing.T) {
	t.Parallel()
	dir := externalDir(t, map[string]string{"other.yaml": reachedFixtureOther, "third.yaml": reachedFixtureThird})
	got, _ := loadExternal(t, dir, reachedFixtureRoot, Options{})
	doc, bindings := got.Doc, got.Bindings
	table := bindings.Table()
	for name, want := range map[string]struct {
		doc     string
		pointer jsontext.Pointer
	}{
		"S":       {filepath.Join(dir, "other.yaml"), "/components/schemas/Obj"},
		"Bool":    {filepath.Join(dir, "other.yaml"), "/components/schemas/AnyBool"},
		"Chained": {filepath.Join(dir, "third.yaml"), "/components/schemas/Leaf"},
		"ToS":     {filepath.Join(dir, "other.yaml"), "/components/schemas/Obj"},
		"ToLocal": {filepath.Join(dir, "root.yaml"), "/components/schemas/Local"},
	} {
		js, ok := doc.Components.Schemas.Get(name)
		require.True(t, ok, name)
		referenceSite, ok := bindings.ReferenceSiteAt(js)
		require.True(t, ok, name)
		require.Equal(t, reftable.Resolved, referenceSite.Chain.Status, name)
		assert.Equal(t, want.doc, table.Document(referenceSite.Chain.End.Doc).Name, name)
		assert.Equal(t, want.pointer, referenceSite.Chain.End.Pointer, name)
		held := bindings.SchemaAt(referenceSite.Chain.End)
		assert.NotNil(t, held, "%s ends on a schema held for it", name)
		assert.Same(t, held, bindings.ResolvedTarget(js), name)
	}
}

// reachedFixtureOther, reachedFixtureThird and reachedFixtureRoot hold schema
// $refs across documents: one to an object, one to a boolean schema (nothing
// but its value), a chain through two documents, and internal $refs that stay
// in the source or leave it.
const reachedFixtureOther = `openapi: 3.1.0
info: {title: O, version: "1"}
paths: {}
components:
  schemas:
    Obj: {type: object, properties: {inner: {type: string}}}
    AnyBool: true
    Hop: {$ref: "./third.yaml#/components/schemas/Leaf"}
`

const reachedFixtureThird = `components:
  schemas:
    Leaf: {type: string}
`

const reachedFixtureRoot = `openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
components:
  schemas:
    S: {$ref: "./other.yaml#/components/schemas/Obj"}
    Bool: {$ref: "./other.yaml#/components/schemas/AnyBool"}
    Chained: {$ref: "./other.yaml#/components/schemas/Hop"}
    Local: {type: string}
    ToLocal: {$ref: "#/components/schemas/Local"}
    ToS: {$ref: "#/components/schemas/S"}
`

// TestBindAll_HoldsEveryEndPastOneAlreadyWalked pins that the ends of reference
// objects are each held where the table places them, however many references
// before them resolved to one object already walked: R's schema, after the
// second reference to Q, is held at R.
func TestBindAll_HoldsEveryEndPastOneAlreadyWalked(t *testing.T) {
	t.Parallel()
	doc, _, err := Load(t.Context(), 0, openapitest.SourceOf(`openapi: 3.1.0
info: {title: t, version: '1'}
paths:
  /a: {get: {parameters: [{$ref: '#/components/parameters/Q'}], responses: {'200': {description: ok}}}}
  /b:
    get:
      parameters: [{$ref: '#/components/parameters/Q'}, {$ref: '#/components/parameters/R'}]
      responses: {'200': {description: ok}}
components:
  parameters:
    Q: {name: q, in: query, schema: {type: string}}
    R: {name: r, in: query, schema: {type: integer}}
`), Options{})
	require.NoError(t, err)
	r, ok := doc.Doc.Components.GetParameters().Get("R")
	require.True(t, ok)
	js := r.GetObject().GetSchema()
	require.NotNil(t, js)
	site, ok := doc.Bindings.Site(js)
	require.True(t, ok)
	assert.Equal(t, reftable.DocumentPointer{Pointer: "/components/parameters/R/schema"}, site)
}

// TestBindingDiags_ReportsAChainBackIntoTheSourceWhereItFails pins that a
// source $ref whose chain leaves the source and fails back in it is not
// reported for that failure: B's $ref is, where it is written.
func TestBindingDiags_ReportsAChainBackIntoTheSourceWhereItFails(t *testing.T) {
	t.Parallel()
	root := buildTree(t, schemaRoot("other.yaml#/S")+"    B: {$ref: '#/components/schemas/Gone'}\n")
	var other yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("S: {$ref: 'spec.yaml#/components/schemas/B'}\n"), &other))
	table := reftable.Build(t.Context(), root, reftable.Config{Self: "spec.yaml",
		Open: func(string, string) (*yaml.Node, error) { return &other, nil }})

	diags := bindingDiags(places{}, table)
	require.Len(t, diags, 1, "%+v", diags)
	assert.Equal(t, jsontext.Pointer("/components/schemas/B"), diags[0].Provenance.Pointer)
	assert.Equal(t, diag.UnresolvedRef, diags[0].Code)
}

// TestExternal_DocumentReportsAReadWithNoTreeAsAFault pins the invariant
// document holds the reads to: a document read without error has a tree
// prepared for it, so one with none is the compiler's fault, said so.
func TestExternal_DocumentReportsAReadWithNoTreeAsAFault(t *testing.T) {
	t.Parallel()
	ext := newExternal(Options{Reader: &fakeReader{}}, newExternalReads(sourceDocument{}, budget.Unbounded()), &aside{})
	ext.read.once("doc.yaml", compilers.AddressSpaceUnspecified, func() answer { return answer{body: []byte("a: 1\n")} })

	tree, err := ext.document(t.Context(), "doc.yaml", "spec.yaml")

	assert.Nil(t, tree)
	require.EqualError(t, err, "internal: no tree was prepared for doc.yaml")
}

// TestLoad_ASchemaRefIsUnresolvedWhereItsDocumentCannotBeRead pins what a
// schema $ref reports when the document it names cannot be read, by the reason
// the read gave: a URL that answers an error, 300 being the least, and a
// location the source's own URL, or its own path, gives no document for; and
// when it was read and is no YAML, by the parser's reason, its line included.
func TestLoad_ASchemaRefIsUnresolvedWhereItsDocumentCannotBeRead(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/garbage.yaml":
			_, err := w.Write([]byte("a: [\n"))
			assert.NoError(t, err)
		case "/choices.yaml":
			w.WriteHeader(http.StatusMultipleChoices)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	dir := externalDir(t, map[string]string{"bad.yaml": "a: [\n"})
	const unread, unparsed = "the document it names could not be read: ", "the document it names does not parse: yaml: line 1: "
	for _, c := range []struct {
		name, path, ref, phrase, says string
	}{
		{"a URL answering an error", "", srv.URL + "/missing.yaml#/x", unread, "404 Not Found"},
		{"a URL answering the least status past success", "", srv.URL + "/choices.yaml#/x", unread, "300 Multiple Choices"},
		{"a URL serving no YAML", "", srv.URL + "/garbage.yaml#/x", unparsed, "did not find expected node content"},
		{"a file holding no YAML", "", "./bad.yaml#/x", unparsed, "did not find expected node content"},
		{"a location the source's URL cannot be joined with", "https://example.com/api/spec.yaml", "%zz.yaml#/x",
			unread, "it names no document a reference can"},
		{"a source whose path is no URL reference", "spec%zz.yaml", "./other.yaml#/x",
			unread, "it names no document a reference can"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			path := c.path
			if path == "" {
				path = dir + "/root.yaml"
			}
			_, diags, err := Load(t.Context(), 0, compilers.Source{Path: path, Data: []byte(schemaRoot(c.ref))},
				Options{Reader: docloader.Default{}})

			require.NoError(t, err)
			var unresolved []ir.Diagnostic
			for _, diagnostic := range diags {
				if diagnostic.Code == diag.UnresolvedRef {
					unresolved = append(unresolved, diagnostic)
				}
			}
			require.Len(t, unresolved, 1, "%+v", diags)
			assert.Equal(t, "/components/schemas/A", string(unresolved[0].Provenance.Pointer))
			assert.Contains(t, unresolved[0].Message, c.phrase)
			assert.Contains(t, unresolved[0].Message, c.says)
		})
	}
}

// TestBindingDiags_ReportsTheMergeBound pins the warning a table cut short by
// a merge chain past the bound draws, at the document, beside the report each
// $ref past it draws where the lowering meets it.
func TestBindingDiags_ReportsTheMergeBound(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString("openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\nx-c0: &c0 {$ref: '#/components/schemas/T'}\n")
	for i := 1; i <= 70; i++ {
		fmt.Fprintf(&b, "x-c%d: &c%d {<<: *c%d}\n", i, i, i-1)
	}
	b.WriteString("components:\n  schemas:\n    T: {type: string}\n    A: {<<: *c70}\n")
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(b.String()), &root))
	want := []ir.Diagnostic{diag.Newf(ir.SeverityWarning, diag.DegradedConstruct, ir.Provenance{},
		"a mapping merges through `<<` deeper than 64 levels, which resolving the $refs does not "+
			"expand; a $ref past that, or one that reads a key past it, is left unresolved, and where that "+
			"mapping is a schema, no $dynamicRef in its document is expanded")}
	assert.Empty(t, cmp.Diff(want, bindingDiags(places{}, reftable.Build(t.Context(), &root, reftable.Config{Self: "spec.yaml"}))))
}

// TestBuildFailures_ReportsALandingNoSchemaWasBuiltFor pins where a landing
// the decoder could not build is reported: at the least source position
// reaching it, with why, and not at all for one only another document's
// content reaches, or one that was built, whichever comes first. One whose
// least position another document writes is reported in that document.
func TestBuildFailures_ReportsALandingNoSchemaWasBuiltFor(t *testing.T) {
	t.Parallel()
	failed := refmodel.DecodeResult{Landing: reftable.ExternalSchemaTarget{At: reftable.DocumentPointer{Pointer: "/x-lib/S"},
		Site: reftable.DocumentPointer{Pointer: "/components/schemas/A"}, Reached: true}, Err: errors.New("it failed")}
	elsewhere := refmodel.DecodeResult{Landing: reftable.ExternalSchemaTarget{At: reftable.DocumentPointer{Doc: 1, Pointer: "/S"}, Name: "other.yaml",
		Site: reftable.DocumentPointer{Pointer: "/components/schemas/B"}, Reached: true}, Err: errors.New("it failed")}
	foreign := failed
	foreign.Landing.Reached = false
	built := refmodel.DecodeResult{Landing: failed.Landing}

	want := []ir.Diagnostic{
		diag.Newf(ir.SeverityError, diag.Validation+"/unreadable-object", ir.Provenance{Pointer: "/components/schemas/A"},
			"the $ref here reaches #/x-lib/S, where no schema could be built: it failed"),
		diag.Newf(ir.SeverityError, diag.Validation+"/unreadable-object", ir.Provenance{Pointer: "/components/schemas/B"},
			"the $ref here reaches #/S in other.yaml, where no schema could be built: it failed"),
	}
	assert.Empty(t, cmp.Diff(want, buildFailures(places{}, []refmodel.DecodeResult{built, failed, foreign, elsewhere}, nil)))

	object := builtObject{landing: reftable.ExternalObjectTarget{At: reftable.DocumentPointer{Pointer: "/x-params/q"}, Kind: reftable.RefParameter,
		Site: reftable.DocumentPointer{Pointer: "/paths/~1a/get/parameters/0"}, Reached: true}, err: errors.New("it failed")}
	unreached := object
	unreached.landing.Reached = false
	assert.Empty(t, cmp.Diff([]ir.Diagnostic{diag.Newf(ir.SeverityError, diag.Validation+"/unreadable-object",
		ir.Provenance{Pointer: "/paths/~1a/get/parameters/0"},
		"the $ref here reaches #/x-params/q, where no parameter could be built: it failed")},
		buildFailures(places{}, nil, []builtObject{object, unreached})), "an object landing, as its kind")

	doc, codes := loadReferencing(t, "./ext.yaml#/X")
	require.Empty(t, codes)
	away := refmodel.DecodeResult{Landing: reftable.ExternalSchemaTarget{At: reftable.DocumentPointer{Doc: 1, Pointer: "/S"},
		Site: reftable.DocumentPointer{Doc: 1, Pointer: "/X/y"}, Reached: true}, Err: errors.New("it failed")}
	got := buildFailures(places{others: doc.ExternalDocs, table: doc.Bindings.Table()}, []refmodel.DecodeResult{away}, nil)
	require.Len(t, got, 1)
	assert.Equal(t, ir.Provenance{Source: 1, Pointer: "/X/y"}, got[0].Provenance)
}

// TestLoad_AMergeFanOutPastTheMergeBoundIsRefusedForItsAliases pins GitHub
// #1011: merges fanning out past the merge bound, each level merging the one
// below twice, are refused as the alias expansion they are, before anything
// reads a mapping through them. Read for $refs first, each mapping past the
// bound expanded again on every path to it, and the load never returned.
func TestLoad_AMergeFanOutPastTheMergeBoundIsRefusedForItsAliases(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString("openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\nx-anchors:\n  m0: &m0 {type: object}\n")
	for i := 1; i <= 65; i++ {
		fmt.Fprintf(&b, "  m%d: &m%d {<<: [*m%d, *m%d], p%d: %d}\n", i, i, i-1, i-1, i, i)
	}
	b.WriteString("components:\n  schemas:\n    S: {properties: {x: *m65}}\n")

	doc, diags, err := Load(t.Context(), 0, compilers.Source{Path: "spec.yaml", Data: []byte(b.String())}, Options{})

	require.NoError(t, err)
	assert.Nil(t, doc, "the document is refused")
	require.Len(t, diags, 1, "%+v", diags)
	assert.Equal(t, diag.AliasAmplification, diags[0].Code)
}

// byDocument places a finding at a position of table, which read other
// documents: Source is the number the table reads the position's document
// under, which indexes ir.Document.Sources in the order these tests
// read them.
func byDocument(table *reftable.ReferenceTargetTable) places {
	others := ExternalDocs{byName: map[string]int{}}
	for id := range reftable.DocID(table.DocumentCount()) {
		if id != reftable.Source {
			others.byName[table.Document(id).Name] = len(others.list)
			others.list = append(others.list, ExternalDoc{Index: int(id)})
		}
	}
	return places{others: others, table: table}
}

// TestPlaces_PositionPlacesAFindingInTheDocumentThatHoldsIt pins where a
// finding at a position of the bindings' table is placed: the source's where
// the source places its pointer, another document's in that document's
// ir.Document.Sources entry, and one in a document no entry lists,
// which a load never produces, at the source's root rather than nowhere.
func TestPlaces_PositionPlacesAFindingInTheDocumentThatHoldsIt(t *testing.T) {
	t.Parallel()
	doc, codes := loadReferencing(t, "./ext.yaml#/X")
	require.Empty(t, codes)
	source := provenance.DocLocator{Source: 5}
	table := doc.Bindings.Table()
	ext := reftable.DocumentPointer{Doc: 1, Pointer: "/X"}

	listed := places{source: source, others: doc.ExternalDocs, table: table}
	assert.Equal(t, ir.Provenance{Source: 5, Pointer: "/components"}, listed.position(reftable.DocumentPointer{Pointer: "/components"}))
	assert.Equal(t, ir.Provenance{Source: 1, Pointer: "/X"}, listed.position(ext))

	unlisted := places{source: source, table: table}
	assert.Equal(t, ir.Provenance{Source: 5}, unlisted.position(ext))
}

// TestBindSchemas_ReadsTheComponentNamesTheModelReads pins the names a
// mapping value is read by rather than bound: the source's schema components
// as the model reads them, so the table binds no value the lowering reads as a
// name. Cat is merged in through `<<`, which a read of the keys the tree
// writes would miss, and the table would then read Cat as a document beside
// the source. A value naming no component is bound, with no '#' as with one.
func TestBindSchemas_ReadsTheComponentNamesTheModelReads(t *testing.T) {
	t.Parallel()
	got, diags, err := Load(t.Context(), 0, openapitest.SourceOf(`openapi: 3.1.0
info: {title: t, version: '1'}
paths: {}
x-cats: &cats
  Cat: {type: object}
components:
  schemas:
    <<: *cats
    Pet:
      oneOf: [{$ref: '#/components/schemas/Cat'}]
      discriminator: {propertyName: kind, mapping: {c: Cat, n: Pet, f: cat.yaml}}
`), Options{})
	require.NoError(t, err)
	require.NotNil(t, got, "%+v", diags)
	disc := reftable.DocumentPointer{Pointer: "/components/schemas/Pet/discriminator"}
	for value, bound := range map[string]bool{"Cat": false, "Pet": false, "cat.yaml": true} {
		_, ok := got.Bindings.Table().Mapping(disc, value)
		assert.Equal(t, bound, ok, value)
	}
}

// TestBindAll_ReportsACancelThatCutsItShort refuses the context at each ask a
// whole binding makes: each returns the context's error, the last of the
// object builds among them, so nothing a cancel left unbuilt is reported.
func TestBindAll_ReportsACancelThatCutsItShort(t *testing.T) {
	t.Parallel()
	doc, table := boundExtensionLandings(t)
	whole := &ctxtest.Countdown{Context: t.Context(), Left: math.MaxInt}
	boundValue, err := bindAll(whole, table, doc, &PathItemSiblings{}, MediaTypes{})
	require.NoError(t, err)
	landing := table.ExternalObjectTargets()[0]
	require.NotNil(t, boundValue.bindings.ObjectAt(landing.At, landing.Kind), "the landings are built")

	for left := range whole.Calls {
		_, err := bindAll(&ctxtest.Countdown{Context: t.Context(), Left: left}, table, doc, &PathItemSiblings{}, MediaTypes{})

		require.ErrorIs(t, err, context.Canceled, "ask %d of %d", left+1, whole.Calls)
	}
}

// TestIndexWalk_CostsNothingForAnItemItDoesNotIndex pins indexWalk's cost over
// items it indexes none of, tags here, beside the walk's own: a few
// allocations for the walk and none for each item, for no position is spelled
// that nothing reads and one matcher reads them all. It is not parallel, as
// the count is the process's.
func TestIndexWalk_CostsNothingForAnItemItDoesNotIndex(t *testing.T) {
	overheads := make([]float64, 0, 2)
	for _, tags := range []int{1, 200} {
		doc := modelOf(t, "openapi: 3.1.0\ninfo: {title: T, version: '1'}\npaths: {}\ntags: ["+strings.Repeat("{name: t}, ", tags)+"]\n")
		bd := refmodel.NewBuilder(reftable.Build(t.Context(), doc.GetRootNode(), reftable.Config{Self: "spec.yaml"}))
		walked := testing.AllocsPerRun(10, func() { drain(walkSource(t.Context(), doc, PathItemSiblings{}, MediaTypes{})) })
		indexed := testing.AllocsPerRun(10, func() {
			indexWalk(bd, walkSource(t.Context(), doc, PathItemSiblings{}, MediaTypes{}), reftable.DocumentPointer{}, mediaFaults{})
		})
		overheads = append(overheads, indexed-walked)
	}
	assert.Equal(t, overheads[0], overheads[1], "a tag costs indexWalk nothing beside the walk")
}
