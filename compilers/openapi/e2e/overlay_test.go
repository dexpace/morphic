// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irverify"
)

// overlaySpec is the document the cases below patch. Its one component schema
// and one operation are enough to show an overlay reaching both halves of the
// compiler, and its `info` block is what the line-preservation case adds to.
const overlaySpec = `openapi: 3.1.0
info:
  title: Pets
  version: "1"
paths:
  /pets:
    get:
      operationId: listPets
      responses:
        '200': {description: ok}
components:
  schemas:
    Pet:
      type: object
      properties:
        name: {type: string}
`

// addTagProperty adds one property to a named schema — the smallest patch whose
// effect is visible as an IR node with a provenance of its own.
const addTagProperty = `overlay: 1.0.0
info: {title: Patch, version: "1"}
actions:
  - target: $.components.schemas.Pet.properties
    update:
      tag: {type: string}
`

// compileWith runs the public entry point over overlaySpec with opts, requiring
// that a document came back.
func compileWith(t *testing.T, opts openapi.Options) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	doc, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{{Path: "spec.yaml", Data: []byte(overlaySpec)}},
		compilers.Options{FormatOptions: opts})
	require.NoError(t, err)
	require.NotNil(t, doc, "compile refused: %+v", diags)
	return doc, diags
}

// TestCompile_OverlayServerNameRepeatsAreCreditedToTheirWriter pins the
// duplicate-server-name rule against the tree the overlay produced rather than
// the bytes on disk. Each repeat is reported at itself, naming the first
// holder, and credited to the document that wrote that entry, as any finding at
// a pointer is: the overlay for an entry it appended, the base for the ones it
// wrote, though an overlay renaming an earlier entry combines them.
func TestCompile_OverlayServerNameRepeatsAreCreditedToTheirWriter(t *testing.T) {
	t.Parallel()
	type report struct {
		at, first string
		source    int
	}
	tests := []struct {
		name, base, patch string
		want              []report
		names             []string // each lowered server's declared name
	}{
		{
			name: "the overlay appends an entry repeating the base's name",
			base: `openapi: 3.2.0
info: {title: Pets, version: "1"}
servers:
  - url: https://prod.example.com
    name: prod
paths: {}
`,
			patch: `overlay: 1.0.0
info: {title: Patch, version: "1"}
actions:
  - target: $.servers
    update:
      - url: https://prod-mirror.example.com
        name: prod
`,
			want:  []report{{at: "/servers/1/name", first: "/servers/0/name", source: 1}},
			names: []string{"prod", "prod"},
		},
		{
			name: "the overlay renames an entry ahead of a repeat the base writes",
			base: `openapi: 3.2.0
info: {title: Pets, version: "1"}
servers:
  - url: https://dev.example.com
    name: dev
  - url: https://a.example.com
    name: prod
  - url: https://b.example.com
    name: prod
paths: {}
`,
			patch: `overlay: 1.0.0
info: {title: Patch, version: "1"}
actions:
  - target: $.servers[0]
    update: {name: prod}
`,
			want: []report{
				{at: "/servers/1/name", first: "/servers/0/name", source: 0},
				{at: "/servers/2/name", first: "/servers/0/name", source: 0},
			},
			names: []string{"prod", "prod", "prod"},
		},
		{
			name: "the overlay appends two entries sharing a name",
			base: `openapi: 3.2.0
info: {title: Pets, version: "1"}
servers:
  - url: https://dev.example.com
    name: dev
paths: {}
`,
			patch: `overlay: 1.0.0
info: {title: Patch, version: "1"}
actions:
  - target: $.servers
    update:
      - {url: https://a.example.com, name: prod}
      - {url: https://b.example.com, name: prod}
`,
			want:  []report{{at: "/servers/2/name", first: "/servers/1/name", source: 1}},
			names: []string{"dev", "prod", "prod"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, diags, err := openapi.New().Compile(t.Context(),
				[]compilers.Source{{Path: "spec.yaml", Data: []byte(tc.base)}},
				compilers.Options{FormatOptions: openapi.Options{
					Overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(tc.patch)},
				}})
			require.NoError(t, err)
			require.NotNil(t, doc, "compile refused: %+v", diags)

			var got []report
			for _, diagnostic := range diags {
				if diagnostic.Code != diag.DuplicateServerName {
					continue
				}
				assert.Equal(t, ir.SeverityWarning, diagnostic.Severity)
				_, first, _ := strings.Cut(diagnostic.Message, " repeats the name at ")
				first, _, _ = strings.Cut(first, ";")
				got = append(got, report{at: string(diagnostic.Provenance.Pointer), first: first, source: diagnostic.Provenance.WrittenBy})
			}
			assert.Equal(t, tc.want, got, "each repeat, in order, credited to its writer: %+v", diags)

			require.Len(t, doc.Services, 1)
			names := make([]string, 0, len(doc.Services[0].Servers))
			for _, id := range doc.Services[0].Servers {
				names = append(names, doc.Servers[id].Name.Source)
			}
			assert.Equal(t, tc.names, names, "every server lowered, each with the name the document wrote")
		})
	}
}

// propertyProvenance finds the named property of the named component schema and
// returns the provenance the compiler stamped on it.
func propertyProvenance(t *testing.T, doc *ir.Document, schema, property string) ir.Provenance {
	t.Helper()
	for _, def := range doc.Types {
		model, ok := def.(*ir.Model)
		if !ok || model.Name.Source != schema {
			continue
		}
		for _, irProperty := range model.Properties {
			if irProperty.Name.Source == property {
				return irProperty.Provenance
			}
		}
		t.Fatalf("schema %q has no property %q", schema, property)
	}
	t.Fatalf("no component schema named %q", schema)
	return ir.Provenance{}
}

// TestCompile_OverlayAppliesBeforeLowering pins the first acceptance criterion:
// the IR reflects the patched document, not the bytes on disk. A property the
// source never declared is in the IR because the overlay put it there before the
// schema walk read the shape.
func TestCompile_OverlayAppliesBeforeLowering(t *testing.T) {
	t.Parallel()
	before, _ := compileWith(t, openapi.Options{})
	after, diags := compileWith(t, openapi.Options{
		Overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(addTagProperty)},
	})

	assert.False(t, ir.HasError(diags), "the overlay applies cleanly: %+v", diags)

	names := func(doc *ir.Document) []string {
		var out []string
		for _, def := range doc.Types {
			if model, ok := def.(*ir.Model); ok && model.Name.Source == "Pet" {
				for _, property := range model.Properties {
					out = append(out, property.Name.Source)
				}
			}
		}
		return out
	}
	assert.Equal(t, []string{"name"}, names(before), "the source declares one property")
	assert.Equal(t, []string{"name", "tag"}, names(after), "and the overlay adds the second")
}

// TestCompile_OverlayWorkAnAliasMountsStaysWhereItWasWritten pins where the
// overlay's writes land when the source shares the node it writes. The overlay
// wrote the anchor's own position, so that one is credited to it, and the
// positions an alias and a `<<` merge key sit at keep the value they
// represented, which the overlay never wrote: they hold no property it added.
func TestCompile_OverlayWorkAnAliasMountsStaysWhereItWasWritten(t *testing.T) {
	t.Parallel()
	const spec = `openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
components:
  schemas:
    A: &a {type: object, properties: {old: {type: string}}}
    B: *a
    C: {type: object, allOf: [{<<: *a}]}
`
	const patch = `overlay: 1.0.0
info: {title: O, version: "1"}
actions:
  - target: $.components.schemas.A.properties
    update: {added: {type: integer}}
`
	doc, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{{Path: "spec.yaml", Data: []byte(spec)}},
		compilers.Options{FormatOptions: openapi.Options{Overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(patch)}}})
	require.NoError(t, err)
	require.NotNil(t, doc, "compile refused: %+v", diags)

	assert.Equal(t, ir.Provenance{Pointer: "/components/schemas/A/properties/added", WrittenBy: 1},
		propertyProvenance(t, doc, "A", "added"), "the overlay wrote the anchor's own position")
	seen := 0
	for _, name := range []string{"B", "C"} {
		for _, def := range doc.Types {
			model, ok := def.(*ir.Model)
			if !ok || model.Name.Source != name {
				continue
			}
			seen++
			_, has := propertyByWire(model, "added")
			assert.False(t, has, "%s keeps the value the anchor had, with nothing the overlay added", name)
			_, kept := propertyByWire(model, "old")
			assert.True(t, kept, "%s still holds the property the source wrote", name)
		}
	}
	assert.Equal(t, 2, seen, "B and C are each a model")
}

// TestCompile_OverlayIsCreditedWithAFieldItRedeclares pins where an allOf fold
// places what it reports: at the declaration it reports at, naming the overlay
// that wrote it, as any finding at a pointer is placed. The fold runs once
// every lowering has returned, apart from the walk, so it is told where its
// model's positions are placed rather than asking the walk.
func TestCompile_OverlayIsCreditedWithAFieldItRedeclares(t *testing.T) {
	t.Parallel()
	const spec = `openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
components:
  schemas:
    X:
      allOf:
        - properties: {q: {type: string}}
        - properties: {p: {type: string}}
`
	const patch = `overlay: 1.0.0
info: {title: O, version: "1"}
actions:
  - target: $.components.schemas.X.allOf[0].properties
    update: {p: {type: integer}}
`
	_, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{{Path: "spec.yaml", Data: []byte(spec)}},
		compilers.Options{FormatOptions: openapi.Options{Overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(patch)}}})
	require.NoError(t, err)

	var got []ir.Provenance
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.ConflictingRedeclaration {
			got = append(got, diagnostic.Provenance)
		}
	}
	assert.Equal(t, []ir.Provenance{{Pointer: "/components/schemas/X/allOf/0/properties/p", WrittenBy: 1}}, got,
		"the conflict is reported at the declaration the overlay wrote")
}

// TestCompile_OverlayIsCreditedWithAMemberOnlyItsEntriesDeclare pins where a
// member a composition settles from its entries is placed: no schema is written
// at its pointer, so it, and a node its fold mints beneath it, name the overlay
// that wrote every entry bringing a declaration, and the document where the
// overlay wrote only some (provenance.Attribution.WriterOf).
func TestCompile_OverlayIsCreditedWithAMemberOnlyItsEntriesDeclare(t *testing.T) {
	t.Parallel()
	const spec = `openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
components:
  schemas:
    X: {type: object, properties: {a: {type: string}}}
    Y: {type: object, properties: {b: {type: string}}}
    A: {type: object, properties: {o: {$ref: '#/components/schemas/X'}}}
    B: {type: object, properties: {o: {$ref: '#/components/schemas/Y'}}}
    Whole: {type: object}
    Part: {allOf: [{$ref: '#/components/schemas/A'}]}
`
	const patch = `overlay: 1.0.0
info: {title: O, version: "1"}
actions:
  - target: $.components.schemas.Whole
    update: {allOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}]}
  - target: $.components.schemas.Part.allOf
    update: [{$ref: '#/components/schemas/B'}]
`
	doc, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{{Path: "spec.yaml", Data: []byte(spec)}},
		compilers.Options{FormatOptions: openapi.Options{Overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(patch)}}})
	require.NoError(t, err)
	openapitest.RequireNoErrorDiags(t, diags)

	for schema, writer := range map[string]int{"Whole": 1, "Part": 0} {
		member := "/components/schemas/" + schema + "/allOf/properties/o"
		assert.Equal(t, ir.Provenance{Pointer: jsontext.Pointer(member), WrittenBy: writer},
			propertyProvenance(t, doc, schema, "o"), "%s's member", schema)
		minted, ok := doc.Types[ir.TypeID("type/composed"+member)]
		require.True(t, ok, "%s's member composes X and Y", schema)
		assert.Equal(t, writer, minted.Common().Provenance.WrittenBy, "%s's minted model", schema)
	}
}

// TestCompile_OverlayIsRecordedAsASource pins the third acceptance criterion.
// A position the overlay introduced names the overlay as its Provenance.Source,
// the positions beside it still name the spec, and both indexes address a real
// entry in Document.Sources — an index naming nothing would be a dangling
// reference that reads as a valid one.
func TestCompile_OverlayIsRecordedAsASource(t *testing.T) {
	t.Parallel()
	doc, _ := compileWith(t, openapi.Options{
		Overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(addTagProperty)},
	})

	require.Len(t, doc.Sources, 2, "the spec and the overlay applied to it")
	assert.Equal(t, "openapi@3.1", doc.Sources[0].Format)
	assert.Equal(t, "spec.yaml", doc.Sources[0].Path)
	assert.Equal(t, "overlay@1.0.0", doc.Sources[1].Format)
	assert.Equal(t, "patch.yaml", doc.Sources[1].Path)
	assert.NotEqual(t, doc.Sources[0].Hash, doc.Sources[1].Hash, "each hashes its own bytes")

	introduced := propertyProvenance(t, doc, "Pet", "tag")
	assert.Equal(t, 1, introduced.WrittenBy, "the overlay introduced this property")
	assert.Equal(t, jsontext.Pointer("/components/schemas/Pet/properties/tag"), introduced.Pointer)

	declared := propertyProvenance(t, doc, "Pet", "name")
	assert.Equal(t, 0, declared.Source, "the spec declared this one")

	// The structural check is what makes the two assertions above more than a
	// pair of numbers: irverify reports every Provenance.Source addressing no
	// declared entry, so an overlay index minted without the Sources entry to
	// match is a dangling reference here rather than a plausible-looking one.
	assert.Empty(t, irverify.Verify(doc), "the second source entry keeps the document valid")
}

// TestCompile_OverlaySetsTheSpecsSelfURI pins where a `$self` an overlay writes
// is recorded: on the spec's entry, replacing the one the spec declared. An
// overlay is not an OpenAPI document and declares no `$self` of its own, so its
// entry records none.
func TestCompile_OverlaySetsTheSpecsSelfURI(t *testing.T) {
	t.Parallel()
	const spec = `openapi: 3.2.0
$self: https://example.com/declared.yaml
info: {title: Pets, version: "1"}
paths: {}
`
	const patch = `overlay: 1.0.0
info: {title: Patch, version: "1"}
actions:
  - target: $
    update:
      $self: https://example.com/patched.yaml
`
	doc, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{{Path: "spec.yaml", Data: []byte(spec)}},
		compilers.Options{FormatOptions: openapi.Options{
			Overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(patch)},
		}})
	require.NoError(t, err)
	require.NotNil(t, doc, "compile refused: %+v", diags)

	require.Len(t, doc.Sources, 2, "the spec and the overlay applied to it")
	assert.Equal(t, "https://example.com/patched.yaml", doc.Sources[0].SelfURI)
	assert.Empty(t, doc.Sources[1].SelfURI)
}

// TestCompile_AnOverlaidDocumentRoundTripsAndIsDeterministic runs the two
// document-level oracles over a patched compile.
//
// internal/harness drives every corpus spec through them, but it takes bytes and
// no options, so no overlay has ever reached them — a check that runs is not a
// check that reaches. The overlay path adds a second Sources entry and decides
// provenance through a map, so both oracles have something new to say here:
// round-tripping pins the entry against invariant 7, and repeating the compile
// is what would surface any output ordered by that map's iteration.
func TestCompile_AnOverlaidDocumentRoundTripsAndIsDeterministic(t *testing.T) {
	t.Parallel()
	marshalled := func() string {
		doc, _ := compileWith(t, openapi.Options{
			Overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(addTagProperty)},
		})
		b, err := json.Marshal(doc)
		require.NoError(t, err)
		return string(b)
	}

	first := marshalled()
	assert.Equal(t, first, marshalled(), "two compiles of one input must agree byte for byte")

	var back ir.Document
	require.NoError(t, json.Unmarshal([]byte(first), &back))
	again, err := json.Marshal(&back)
	require.NoError(t, err)
	assert.JSONEq(t, first, string(again), "the document survives a round trip through JSON")
}

// TestCompile_WithoutAnOverlayRecordsOneSource is the control for
// TestCompile_OverlayIsRecordedAsASource. Without it, an assertion that the
// overlay entry is present would pass on a compiler that appended it
// unconditionally.
func TestCompile_WithoutAnOverlayRecordsOneSource(t *testing.T) {
	t.Parallel()
	doc, _ := compileWith(t, openapi.Options{})

	require.Len(t, doc.Sources, 1)
	assert.Equal(t, "openapi@3.1", doc.Sources[0].Format)
	assert.Equal(t, 0, propertyProvenance(t, doc, "Pet", "name").Source)
}

// primitiveKindsSpec declares properties of several primitive kinds, so the
// rule is held across kinds rather than for one.
const primitiveKindsSpec = `openapi: 3.1.0
info:
  title: Prims
  version: "1"
paths: {}
components:
  schemas:
    Widget:
      type: object
      properties:
        name: {type: string}
        count: {type: integer}
        ratio: {type: number}
        active: {type: boolean}
`

// addBirthProperty overlays a property of another primitive kind, date, onto
// Widget, at a position whose own Provenance names the overlay (1) as its
// WrittenBy. No position the spec declares reaches that kind.
const addBirthProperty = `overlay: 1.0.0
info: {title: Patch, version: "1"}
actions:
  - target: $.components.schemas.Widget.properties
    update:
      born: {type: string, format: date}
`

// primitiveProvenances returns the Provenance of every *ir.Primitive in
// doc.Types, keyed by kind.
func primitiveProvenances(doc *ir.Document) map[ir.PrimitiveKind]ir.Provenance {
	out := make(map[ir.PrimitiveKind]ir.Provenance)
	for _, def := range doc.Types {
		if primitive, ok := def.(*ir.Primitive); ok {
			out[primitive.PrimitiveKind] = primitive.Provenance
		}
	}
	return out
}

// TestCompile_PrimitivesNameNoSource pins GitHub #528: a shared primitive is
// reached by kind from every position of it in every source, so no source is
// its own and its Provenance names none.
//
// The overlaid case adds a kind, date, that only the overlay's position
// reaches, in a document with two sources. Crediting the overlay with it would
// look accurate, but the node is the kind's, shared by any source that uses it,
// so it names no source there either.
func TestCompile_PrimitivesNameNoSource(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		overlay *openapi.Overlay
		kinds   []ir.PrimitiveKind
	}{
		"plain": {
			kinds: []ir.PrimitiveKind{ir.PrimitiveBool, ir.PrimitiveInteger, ir.PrimitiveNumber, ir.PrimitiveString},
		},
		"overlaid": {
			overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(addBirthProperty)},
			kinds:   []ir.PrimitiveKind{ir.PrimitiveBool, ir.PrimitiveDate, ir.PrimitiveInteger, ir.PrimitiveNumber, ir.PrimitiveString},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags, err := openapi.New().Compile(t.Context(),
				[]compilers.Source{{Path: "spec.yaml", Data: []byte(primitiveKindsSpec)}},
				compilers.Options{FormatOptions: openapi.Options{Overlay: tc.overlay}})
			require.NoError(t, err)
			require.NotNil(t, doc, "compile refused: %+v", diags)
			if tc.overlay != nil {
				require.Equal(t, 1, propertyProvenance(t, doc, "Widget", "born").WrittenBy,
					"the one position reaching date is the overlay's")
			}

			want := make(map[ir.PrimitiveKind]ir.Provenance, len(tc.kinds))
			for _, primitiveKind := range tc.kinds {
				want[primitiveKind] = ir.Provenance{Source: ir.NoSource}
			}
			if diff := cmp.Diff(want, primitiveProvenances(doc)); diff != "" {
				t.Errorf("primitive provenance by kind (-want +got):\n%s", diff)
			}
		})
	}
}

// TestCompile_OverlayPreservesSourceLineNumbers pins the reason the overlay is
// applied to the node tree rather than to re-serialised bytes.
//
// The overlay adds a line above the position the diagnostic is about. Under a
// re-serialise-and-reparse the reported line moves, and every diagnostic in the
// document starts naming a position in a file that exists nowhere; applying to
// the tree leaves the untouched nodes exactly where the parser found them. The
// document with no overlay is the reference, so this compares the compiler
// against itself rather than against a number written down here.
func TestCompile_OverlayPreservesSourceLineNumbers(t *testing.T) {
	t.Parallel()
	// A response object spelled as a string: a validation finding sited by
	// position, several lines below the info block the overlay grows.
	const spec = `openapi: 3.1.0
info:
  title: Pets
  version: "1"
paths:
  /pets:
    get:
      responses: "not an object"
`
	const addsALine = `overlay: 1.0.0
info: {title: Patch, version: "1"}
actions:
  - target: $.info
    update: {description: added above the finding}
`
	sited := func(opts openapi.Options) []ir.Diagnostic {
		doc, diags, err := openapi.New().Compile(t.Context(),
			[]compilers.Source{{Path: "spec.yaml", Data: []byte(spec)}},
			compilers.Options{FormatOptions: opts})
		require.NoError(t, err)
		require.NotNil(t, doc)
		var out []ir.Diagnostic
		for _, diagnostic := range diags {
			if diagnostic.Provenance.Position != (ir.Position{}) {
				out = append(out, diagnostic)
			}
		}
		require.NotEmpty(t, out, "the fixture must produce a sited diagnostic to compare")
		return out
	}

	assert.Equal(t, sited(openapi.Options{}),
		sited(openapi.Options{Overlay: &openapi.Overlay{Data: []byte(addsALine)}}),
		"an overlay above a finding must not move it")
}

// noMatch targets a path the spec does not declare — the typo the strict default
// exists to catch.
const noMatch = `overlay: 1.0.0
info: {title: Patch, version: "1"}
actions:
  - target: $.paths['/nope']
    update: {description: x}
`

// TestCompile_StrictRefusesAnActionThatMatchesNothing pins the second acceptance
// criterion. Strict is the default, so a JSONPath that matches nothing is
// reported and the compile refuses rather than quietly producing an SDK missing
// the fix the overlay was written to make. The refusal names the action, at
// its place in the overlay.
func TestCompile_StrictRefusesAnActionThatMatchesNothing(t *testing.T) {
	t.Parallel()
	doc, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{{Path: "spec.yaml", Data: []byte(overlaySpec)}},
		compilers.Options{FormatOptions: openapi.Options{
			Overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(noMatch)},
		}})

	require.NoError(t, err, "a bad overlay is a document problem, not a Go error")
	assert.Nil(t, doc, "nothing is lowered")
	require.Len(t, diags, 1, "the typo is fatal: %+v", diags)
	assert.Equal(t, ir.SeverityError, diags[0].Severity)
	assert.Equal(t, diag.OverlayFailed, diags[0].Code)
	assert.Contains(t, diags[0].Message, "$.paths['/nope']", "the action is named")
	assert.Equal(t, ir.Provenance{Source: 1, Pointer: "/actions/0"}, diags[0].Provenance, "at the action, in the overlay")
}

// TestCompile_LaxWarnsOfAnActionThatMatchesNothing pins the other side of the
// same switch, on the same overlay: what strict refuses, lax compiles, and
// still names the action that changed nothing as a warning, since lax lets a
// document through and does not hide what did not apply. Using the identical
// input is what makes this a test of the flag rather than of two unrelated
// documents.
func TestCompile_LaxWarnsOfAnActionThatMatchesNothing(t *testing.T) {
	t.Parallel()
	doc, diags := compileWith(t, openapi.Options{
		Overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(noMatch), Lax: true},
	})

	require.Len(t, diags, 1, "%+v", diags)
	assert.Equal(t, ir.SeverityWarning, diags[0].Severity)
	assert.Equal(t, diag.OverlayAction, diags[0].Code)
	assert.Contains(t, diags[0].Message, "$.paths['/nope']", "the action is named")
	assert.Len(t, doc.Sources, 2, "the overlay still applied, it just changed nothing")
}

// TestCompile_OverlayIsNotReadFromDisk pins the fourth acceptance criterion, and
// the compiler contract behind it: compilers.Source is the whole input and the
// caller loads the bytes, so an overlay Path is a label rather than a handle.
//
// It observes the behaviour rather than reading the code for it. A file sits at
// the named path holding an overlay that would add a different property, so a
// compiler that opened it would produce a visibly different document — and the
// path is one the process can genuinely read, which a nonexistent path would not
// prove.
func TestCompile_OverlayIsNotReadFromDisk(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "patch.yaml")
	onDisk := `overlay: 1.0.0
info: {title: Decoy, version: "1"}
actions:
  - target: $.components.schemas.Pet.properties
    update:
      fromDisk: {type: string}
`
	require.NoError(t, os.WriteFile(path, []byte(onDisk), 0o600))

	doc, _ := compileWith(t, openapi.Options{
		Overlay: &openapi.Overlay{Path: path, Data: []byte(addTagProperty)},
	})

	assert.Equal(t, path, doc.Sources[1].Path, "the path is recorded")
	for _, def := range doc.Types {
		model, ok := def.(*ir.Model)
		if !ok || model.Name.Source != "Pet" {
			continue
		}
		for _, property := range model.Properties {
			assert.NotEqual(t, "fromDisk", property.Name.Source, "the file at that path was read")
		}
	}
}

// TestCompile_ReportsAReferenceCycleAnOverlayIntroduces pins that the $refs
// are bound in the tree the parser is handed, not the source bytes: the spec
// on its own is acyclic, and the overlay is what closes the loop. The loop is
// reported once, at its least member, and each member lowers to any.
func TestCompile_ReportsAReferenceCycleAnOverlayIntroduces(t *testing.T) {
	t.Parallel()
	const acyclic = `openapi: 3.1.0
info: {title: T, version: "1"}
paths: {}
components:
  schemas:
    A: {$ref: '#/components/schemas/B'}
    B: {type: string}
`
	const closesTheLoop = `overlay: 1.0.0
info: {title: Patch, version: "1"}
actions:
  - target: $.components.schemas.B
    update: {$ref: '#/components/schemas/A'}
`
	clean, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{{Path: "spec.yaml", Data: []byte(acyclic)}}, compilers.Options{})
	require.NoError(t, err)
	require.NotNil(t, clean)
	assert.False(t, ir.HasError(diags), "the source alone is acyclic: %+v", diags)

	doc, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{{Path: "spec.yaml", Data: []byte(acyclic)}},
		compilers.Options{FormatOptions: openapi.Options{
			Overlay: &openapi.Overlay{Data: []byte(closesTheLoop)},
		}})
	require.NoError(t, err)
	require.NotNil(t, doc)

	var errs []ir.Diagnostic
	for _, diagnostic := range diags {
		if diagnostic.Severity == ir.SeverityError {
			errs = append(errs, diagnostic)
		}
	}
	want := []ir.Diagnostic{{Severity: ir.SeverityError, Code: diag.CyclicRef,
		Message: "cyclic $ref: #/components/schemas/A, #/components/schemas/B refer only to each other, by $ref or by an " +
			"allOf of $refs alone, so none of them constrains a value; give one of them a type, properties or " +
			"another constraint",
		Provenance: ir.Provenance{Pointer: "/components/schemas/A"}}}
	assert.Empty(t, cmp.Diff(want, errs))
	// A, on the loop, lowers to the top type; B writes a type beside its $ref,
	// one conjunct of it, so it lowers as the conjunction its read cut short
	// does, whatever that is.
	alias, ok := doc.Types[ir.TypeID("type/openapi/components/schemas/A")].(*ir.Scalar)
	require.True(t, ok)
	assert.Equal(t, ir.TypeID("type/primitive/any"), alias.Base.Target)
	assert.Contains(t, doc.Types, ir.TypeID("type/openapi/components/schemas/B"))
}

// provenanceSpec and provenancePatch exercise GitHub #522's fix on every
// annotation- and unmodeled-package call path a clean 3.1 document reaches, including a path
// item the overlay mounts that no operation reaches. The paths only a 3.0
// document or a failing read reaches are
// TestCompile_OverlayIsCreditedWithAKeptModifierAndAnUnkeptBranchSet's.
//
// They also carry GitHub #534's combined entries. Widget's base declares then
// and the overlay adds if, the arm the combining reader lists first, so a rule
// reading only the first keyword would credit the overlay with the entry. A
// combined entry that will not render is
// TestCompile_OverlayIsCreditedWithAnUnkeptCombinedEntry's.
const provenanceSpec = `openapi: 3.1.0
info:
  title: t
  version: "1"
servers:
  - url: https://{env}.example
    variables:
      env: {default: api}
paths:
  /pets:
    get:
      operationId: listPets
      externalDocs: {url: https://docs.example}
      parameters:
        - name: limit
          in: query
          schema: {type: integer}
      responses:
        '200':
          description: ok
          headers:
            X-Rate: {schema: {type: integer}}
          content:
            application/json:
              schema: {type: string}
              examples:
                one: {value: one}
    post:
      operationId: addPet
      requestBody:
        content:
          multipart/form-data:
            schema:
              type: object
              properties:
                file: {type: string, format: binary}
            encoding:
              file: {contentType: application/octet-stream}
      responses:
        '204': {description: ok}
components:
  schemas:
    Pet:
      type: object
      x-base: 1
      x-rw: 1
      x-obj: {a: 1}
      x-gone: 1
      properties:
        name: {type: string}
    Widget:
      type: object
      then: {required: [w2]}
    Tags:
      type: array
      items: {type: string}
  securitySchemes:
    apiKey:
      type: apiKey
      name: X-Key
      in: header
    oauth:
      type: oauth2
      flows:
        implicit:
          authorizationUrl: https://auth.example
          scopes: {}
`

const provenancePatch = `overlay: 1.0.0
info: {title: o, version: "1"}
actions:
  - target: $.components.schemas.Pet
    update:
      x-added: 1
      x-rw: 2
      x-obj: {b: 2}
      not: {type: integer}
      if: {required: [name]}
      then: {required: [tag]}
      dependentSchemas: {name: {required: [name]}}
      contains: {type: string}
      minContains: 1
      frobnicate: 1
      $id: "https://example.com/pet"
      properties:
        tag: {type: string}
  - target: $.components.schemas.Pet['x-gone']
    remove: true
  - target: $.components.schemas.Pet
    update:
      x-gone: 1
  - target: $.components.schemas.Widget
    update:
      if: {required: [w1]}
  - target: $.components.schemas.Tags
    update:
      unevaluatedItems: {type: string}
  - target: $.paths['/pets'].get.responses['200']
    update:
      bogus: 1
      x-resp: 1
  - target: $.paths['/pets'].get.responses['200'].content['application/json']
    update:
      mediaBogus: 1
  - target: $.paths['/pets'].get.parameters[0]
    update:
      paramBogus: 1
  - target: $.paths['/pets'].get
    update:
      x-op: 1
      opBogus: 1
  - target: $.components.securitySchemes.apiKey
    update:
      x-scheme: 1
      schemeBogus: 1
      bearerFormat: JWT
  - target: $.info
    update:
      x-info: 1
      infoBogus: 1
  - target: $.paths
    update:
      /empty:
        x-pi: 1
        piBogus: {responses: {'200': {description: ok}}}
        servers: [{url: "https://e.example"}]
  - target: $.paths['/pets'].get.externalDocs
    update:
      edBogus: 1
  - target: $.paths['/pets'].get.parameters[0].schema
    update:
      x-ps: 1
  - target: $.paths['/pets'].get.responses['200'].headers['X-Rate']
    update:
      headerBogus: 1
  - target: $.paths['/pets'].get.responses['200'].content['application/json'].examples.one
    update:
      exBogus: 1
  - target: $.paths['/pets'].post.requestBody
    update:
      rbBogus: 1
  - target: $.paths['/pets'].post.requestBody.content['multipart/form-data'].encoding.file
    update:
      encBogus: 1
  - target: $.components.schemas.Pet.properties.name
    update:
      x-prop: 1
  - target: $.components.schemas
    update:
      Closed: {allOf: [{type: object}, false]}
      Narrowed:
        type: object
        properties: {a: {type: string}, b: {type: string}}
        oneOf: [{required: [a]}, {required: [b]}]
  - target: $.components.securitySchemes.oauth.flows
    update:
      x-flows: 1
      flowsBogus: 1
  - target: $.components.securitySchemes.oauth.flows.implicit
    update:
      x-flow: 1
      flowBogus: 1
  - target: $.servers[0]
    update:
      x-srv: 1
      srvBogus: 1
  - target: $.servers[0].variables.env
    update:
      x-var: 1
      varBogus: 1
`

// unmodeledEntriesByPath walks the whole compiled document for every
// ir.UnmodeledEntry it holds, keyed by the full path the walk reached it at.
// Deriving the set from the value graph, rather than naming each carrier, is
// what keeps the table below honest about which map an entry actually landed
// on instead of merely one it could have.
func unmodeledEntriesByPath(doc *ir.Document) map[string]ir.UnmodeledEntry {
	out := map[string]ir.UnmodeledEntry{}
	ir.WalkDocument(doc, ir.DocumentPath, ir.VisitFunc(func(v reflect.Value, at ir.WalkPath) bool {
		path := at.String()
		if !v.CanInterface() {
			return true
		}
		if entry, ok := reflect.TypeAssert[ir.UnmodeledEntry](v); ok {
			out[path] = entry
		}
		return true
	}))
	return out
}

// entryKeyed returns the one Unmodeled entry named key, wherever in the
// document the walk found it: the path down to it is an implementation detail
// this test does not pin, only the map key the reader that wrote it chose.
func entryKeyed(t *testing.T, entries map[string]ir.UnmodeledEntry, key string) ir.UnmodeledEntry {
	t.Helper()
	suffix := "[" + key + "]"
	var at string
	for path := range entries {
		if !strings.HasSuffix(path, suffix) {
			continue
		}
		require.Empty(t, at, "Unmodeled key %q found at two paths: %q and %q", key, at, path)
		at = path
	}
	require.NotEmpty(t, at, "no Unmodeled entry keyed %q anywhere in the document", key)
	return entries[at]
}

// entriesKeyed returns every Unmodeled entry named key, for a key the fixture
// writes on more than one schema, where entryKeyed would refuse the second.
func entriesKeyed(entries map[string]ir.UnmodeledEntry, key string) []ir.UnmodeledEntry {
	suffix := "[" + key + "]"
	var out []ir.UnmodeledEntry
	for path, entry := range entries {
		if strings.HasSuffix(path, suffix) {
			out = append(out, entry)
		}
	}
	return out
}

// diagKey identifies a diagnostic by code and source pointer. The pair is
// unique in these fixtures except at an unmounted path item, whose servers-kept
// note and no-operation warning share both, so diagnosticsByCodeAndPointer
// keeps every diagnostic found at a key instead of only the last.
type diagKey struct {
	code    string
	pointer jsontext.Pointer
}

// diagnosticsByCodeAndPointer groups diags by diagKey, in the order Compile
// returned them.
func diagnosticsByCodeAndPointer(diags []ir.Diagnostic) map[diagKey][]ir.Diagnostic {
	out := map[diagKey][]ir.Diagnostic{}
	for _, diagnostic := range diags {
		diagKeyValue := diagKey{diagnostic.Code, diagnostic.Provenance.Pointer}
		out[diagKeyValue] = append(out[diagKeyValue], diagnostic)
	}
	return out
}

// TestCompile_OverlayIsCreditedWithTheKeysItAdds pins GitHub #522: what an
// overlay adds, and the diagnostics announcing it, name the overlay as their
// source. The annotation readers sit below schemactx.Context, so they take a Locator
// over its attribution rather than the base document's raw source index.
//
// Each row names its call path, so reverting the fix at any one reddens it. The
// controls (x-base, x-obj) stay with the base: crediting the overlay with all
// it touches would be the opposite defect. GitHub #534's combined entries are
// credited by keyword: to the overlay where it wrote every one, otherwise to
// the declaring document.
func TestCompile_OverlayIsCreditedWithTheKeysItAdds(t *testing.T) {
	t.Parallel()
	doc, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{{Path: "spec.yaml", Data: []byte(provenanceSpec)}},
		compilers.Options{FormatOptions: openapi.Options{
			Overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(provenancePatch)},
		}})
	require.NoError(t, err)
	require.NotNil(t, doc, "compile refused: %+v", diags)
	assert.False(t, ir.HasError(diags), "the overlay applies cleanly: %+v", diags)
	for _, diagnostic := range diags {
		assert.NotEqual(t, diag.OverlayAction, diagnostic.Code,
			"an action that silently matched nothing would hollow this test out: %+v", diagnostic)
	}
	assert.Empty(t, irverify.Verify(doc), "the fixture stays structurally valid")

	entries := unmodeledEntriesByPath(doc)
	for _, tc := range []struct {
		name string
		key  string
		want int
	}{
		{"schema extension the overlay adds (declaration.go attachDeclaredAnnotations)", "openapi:x-added", 1},
		{"schema extension the base declares, control", "openapi:x-base", 0},
		{"scalar extension the overlay rewrites in place", "openapi:x-rw", 1},
		{"mapping extension the overlay only merges into", "openapi:x-obj", 0},
		{"extension removed then re-added by a later action", "openapi:x-gone", 1},
		{"validation-only keyword the overlay adds (declaration.go attachDeclaredAnnotations)", "openapi:not", 1},
		{"a second validation-only keyword added beside it", "openapi:dependentSchemas", 1},
		{"combined entry the overlay writes in full (contains + minContains)", "openapi:contains", 1},
		{"combined entry on an array schema (unevaluatedItems alone)", "openapi:unevaluated", 1},
		{"dialect keyword the overlay adds", "openapi:$id", 1},
		{"unknown schema keyword the overlay adds (keep.go KeepUnknownKeywords)", "openapi:frobnicate", 1},
		{"property extension (property.go fillPropertyAnnotations)", "openapi:x-prop", 1},
		{"false allOf entry (allof.go applyFalseEntries)", "openapi:allOf/1", 1},
		{"validation-only oneOf beside a model (union.go keepBranchSets)", "openapi:oneOf", 1},
		{"operation extension (operations.go applyOperationAnnotations)", "openapi:x-op", 1},
		{"operation unknown key (operations.go applyOperationAnnotations)", "openapi:opBogus", 1},
		{"externalDocs unknown key (operations.go applyOperationAnnotations)", "openapi:externalDocs/edBogus", 1},
		{"response unknown key (responses.go keepResponseExtras)", "openapi:bogus", 1},
		{"response extension (responses.go keepResponseExtras)", "openapi:x-resp", 1},
		{"media type unknown key (content.go lowerContent)", "openapi:mediaBogus", 1},
		{"header unknown key (headers.go applyHeaderAnnotations)", "openapi:headerBogus", 1},
		{"example unknown key (examples.go appendPluralExample)", "openapi:exBogus", 1},
		{"request body unknown key (requestbody.go lowerRequestBody)", "openapi:rbBogus", 1},
		{"encoding unknown key (encoding.go encodingUnmodeled)", "openapi:encoding/file/encBogus", 1},
		{"parameter unknown key (params.go fillParamDetail)", "openapi:paramBogus", 1},
		{"parameter schema extension (params.go fillParamSchemaAnnotations)", "openapi:schema/x-ps", 1},
		{"security scheme extension (schemes.go applySchemeAnnotations)", "openapi:x-scheme", 1},
		{"security scheme unknown key (schemes.go lowerSecurityScheme)", "openapi:schemeBogus", 1},
		{"field the scheme's type leaves unread (schemes.go preserveInapplicableFields)", "openapi:bearerFormat", 1},
		{"OAuth flows extension (schemes.go applySchemeAnnotations)", "openapi:flows/x-flows", 1},
		{"OAuth flows unknown key (schemes.go applySchemeAnnotations)", "openapi:flows/flowsBogus", 1},
		{"OAuth flow extension (flows.go applyFlowAnnotations)", "openapi:x-flow", 1},
		{"OAuth flow unknown key (flows.go applyFlowAnnotations)", "openapi:flowBogus", 1},
		{"document info extension (sites.go documentExtensions)", "openapi:info/x-info", 1},
		{"document info unknown key (sites.go documentUnknownKeys)", "openapi:info/infoBogus", 1},
		{"server extension (servers.go lowerServer)", "openapi:x-srv", 1},
		{"server unknown key (servers.go lowerServer)", "openapi:srvBogus", 1},
		{"server variable extension (servers.go serverVariables)", "openapi:x-var", 1},
		{"server variable unknown key (servers.go serverVariables)", "openapi:varBogus", 1},
		{"unmounted path item's own extension (pathitem.go applyPathItem)", "openapi:pathItem/paths/~1empty/x-pi", 1},
		{"unmounted path item's undeclared key (pathitem.go applyPathItem)", "openapi:pathItem/paths/~1empty/piBogus", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := entryKeyed(t, entries, tc.key)
			assert.Equal(t, tc.want, entry.Provenance.WrittenBy, tc.key)
		})
	}

	t.Run("an if/then/else entry names the overlay only where it wrote every arm", func(t *testing.T) {
		// Pet and Widget each carry one under the same key, so the two are
		// told apart by the declaring schema their pointers name
		// (docs/ir/unmodeled.md#keys).
		found := entriesKeyed(entries, "openapi:if-then-else")
		require.Len(t, found, 2, "Pet's entry and Widget's")
		sources := map[jsontext.Pointer]int{}
		for _, entry := range found {
			sources[entry.Provenance.Pointer] = entry.Provenance.WrittenBy
		}
		assert.Equal(t, map[jsontext.Pointer]int{
			"/components/schemas/Pet":    1, // the overlay wrote if and then
			"/components/schemas/Widget": 0, // the base wrote then, the overlay if
		}, sources)
	})

	byCodeAndPointer := diagnosticsByCodeAndPointer(diags)
	for _, tc := range []struct {
		name    string
		code    string
		pointer jsontext.Pointer
		want    int
	}{
		{"dialect keyword diagnostic", diag.DegradedConstruct, "/components/schemas/Pet/$id", 1},
		{"unknown schema keyword diagnostic", diag.UnknownSchemaKeyword, "/components/schemas/Pet/frobnicate", 1},
		{"response unknown key diagnostic", diag.UnknownObjectKey, "/paths/~1pets/get/responses/200/bogus", 1},
		{"media type unknown key diagnostic", diag.UnknownObjectKey,
			"/paths/~1pets/get/responses/200/content/application~1json/mediaBogus", 1},
		{"parameter unknown key diagnostic", diag.UnknownObjectKey,
			"/paths/~1pets/get/parameters/0/paramBogus", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			list := byCodeAndPointer[diagKey{tc.code, tc.pointer}]
			require.Len(t, list, 1)
			assert.Equal(t, tc.want, list[0].Provenance.WrittenBy)
		})
	}

	t.Run("validation-only announcements stay at the enclosing schema", func(t *testing.T) {
		// not, if/then/else, dependentSchemas and contains each announce once,
		// all located at the schema declaration rather than at their own
		// keyword or keywords — the enclosing-object rule — even though the
		// overlay added every keyword they announce. A note reports on the
		// schema rather than on the entry it announces, so it keeps the
		// schema's attribution while the combined entries name the overlay.
		validationOnly := byCodeAndPointer[diagKey{diag.ValidationOnlyKeyword, "/components/schemas/Pet"}]
		require.Len(t, validationOnly, 4)
		for _, diagnostic := range validationOnly {
			assert.Equal(t, 0, diagnostic.Provenance.Source, "%s", diagnostic.Message)
		}
	})

	t.Run("an unmounted path item's finding and its servers name the overlay", func(t *testing.T) {
		// Before the fix, onNearestNode stamped the mount point's carrier
		// with the raw source index while the diagnostic beside it, built
		// through the lowering context, correctly named the overlay — so
		// what the item kept and the no-operation warning disagreed about
		// which document drew an entirely overlay-introduced path item.
		unmounted := byCodeAndPointer[diagKey{diag.DegradedConstruct, "/paths/~1empty"}]
		require.Len(t, unmounted, 1)
		assert.Equal(t, 1, unmounted[0].Provenance.WrittenBy, "%s", unmounted[0].Message)
		server, ok := doc.Servers["server/openapi/paths/~1empty/servers/0"]
		require.True(t, ok, "the item's servers are registered (servers.go LowerServers)")
		assert.Equal(t, 1, server.Provenance.WrittenBy, "and credited to the overlay that wrote them")
	})
}

// TestCompile_OverlayIsCreditedWithAKeptModifierAndAnUnkeptBranchSet covers the
// call paths provenanceSpec cannot reach. annotation.Constraints keeps a 3.0
// exclusiveMinimum or exclusiveMaximum that has no bound beside it to modify,
// which only a 3.0 document reads as a modifier: for a component schema
// (declaration.go homeDeclaration) and for a parameter's schema (params.go
// fillParamSchema), each through schema.ConstraintsOf. And a oneOf that will
// not render, its one branch declaring no shape against the string, is
// reported rather than kept (union.go keepBranchSets), which is an error a
// clean fixture cannot carry.
func TestCompile_OverlayIsCreditedWithAKeptModifierAndAnUnkeptBranchSet(t *testing.T) {
	t.Parallel()
	const spec = `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /n:
    get:
      operationId: getN
      parameters:
        - name: lo
          in: query
          schema: {type: number}
      responses:
        '200': {description: ok}
components:
  schemas:
    Num: {type: number}
    Str: {type: string}
`
	const patch = `overlay: 1.0.0
info: {title: o, version: "1"}
actions:
  - target: $.components.schemas.Num
    update:
      exclusiveMinimum: true
  - target: $.paths['/n'].get.parameters[0].schema
    update:
      exclusiveMaximum: true
  - target: $.components.schemas.Str
    update:
      oneOf: [{example: .nan}]
`
	doc, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{{Path: "spec.yaml", Data: []byte(spec)}},
		compilers.Options{FormatOptions: openapi.Options{
			Overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(patch)},
		}})
	require.NoError(t, err)
	require.NotNil(t, doc, "compile refused: %+v", diags)
	for _, diagnostic := range diags {
		assert.NotEqual(t, diag.OverlayAction, diagnostic.Code, "every action must land: %+v", diagnostic)
	}

	entries := unmodeledEntriesByPath(doc)
	assert.Equal(t, ir.Provenance{Source: 0, Pointer: "/components/schemas/Num/exclusiveMinimum", WrittenBy: 1},
		entryKeyed(t, entries, "openapi:exclusiveMinimum").Provenance,
		"a component schema's kept modifier (declaration.go homeDeclaration)")
	assert.Equal(t, ir.Provenance{Source: 0, Pointer: "/paths/~1n/get/parameters/0/schema/exclusiveMaximum", WrittenBy: 1},
		entryKeyed(t, entries, "openapi:schema/exclusiveMaximum").Provenance,
		"a parameter schema's kept modifier (params.go fillParamSchema)")

	unkept := diagnosticsByCodeAndPointer(diags)[diagKey{diag.UnpreservableConstruct, "/components/schemas/Str/oneOf"}]
	require.Len(t, unkept, 1, "the oneOf that will not render is reported: %+v", diags)
	assert.Equal(t, 1, unkept[0].Provenance.WrittenBy,
		"a branch set the overlay added is reported as the overlay's (union.go keepBranchSets)")
}

// TestCompile_OverlayIsCreditedWithAnUnkeptCombinedEntry is the failure half of
// GitHub #534's rows in TestCompile_OverlayIsCreditedWithTheKeysItAdds: a
// combined entry that will not render is reported instead of kept, and the
// report is attributed as the entry would have been. Widget's failing if is the
// first arm the combining reader reads and the base's then comes after it, so a
// rule that stopped collecting keywords at the failure would credit the overlay.
func TestCompile_OverlayIsCreditedWithAnUnkeptCombinedEntry(t *testing.T) {
	t.Parallel()
	const spec = `openapi: 3.1.0
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Pet: {type: object}
    Widget:
      type: object
      then: {required: [w2]}
`
	const patch = `overlay: 1.0.0
info: {title: o, version: "1"}
actions:
  - target: $.components.schemas.Pet
    update:
      if: {required: [name]}
      then: {const: .nan}
  - target: $.components.schemas.Widget
    update:
      if: {const: .nan}
`
	doc, diags, err := openapi.New().Compile(t.Context(),
		[]compilers.Source{{Path: "spec.yaml", Data: []byte(spec)}},
		compilers.Options{FormatOptions: openapi.Options{
			Overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(patch)},
		}})
	require.NoError(t, err)
	require.NotNil(t, doc, "compile refused: %+v", diags)
	for _, diagnostic := range diags {
		assert.NotEqual(t, diag.OverlayAction, diagnostic.Code, "every action must land: %+v", diagnostic)
	}

	byCodeAndPointer := diagnosticsByCodeAndPointer(diags)
	for _, tc := range []struct {
		name    string
		pointer jsontext.Pointer
		want    int
	}{
		{"the overlay wrote every arm", "/components/schemas/Pet", 1},
		{"the overlay wrote if and the base then", "/components/schemas/Widget", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			unkept := byCodeAndPointer[diagKey{diag.UnpreservableConstruct, tc.pointer}]
			require.Len(t, unkept, 1, "the if/then/else that will not render is reported: %+v", diags)
			assert.Equal(t, tc.want, unkept[0].Provenance.WrittenBy)
		})
	}
}

// addPathReusingTheBaseOperationID overlays a second path onto overlaySpec,
// giving it the operationId the base already declares on /pets. The base
// writes "listPets" once; this overlay writes a second declaration of it, so
// the two must conflict rather than merely remount one declaration.
//
// The new path is named /z rather than the /b a hand-drawn example might reach
// for. Declarations are ordered by the pointer each is written at, and /z sorts
// after /pets where /b would sort before it, which would put the conflict on the
// base's own /pets. /z is what pins it to the declaration the overlay wrote.
const addPathReusingTheBaseOperationID = `overlay: 1.0.0
info: {title: Patch, version: "1"}
actions:
  - target: $.paths
    update:
      /z:
        get:
          operationId: listPets
          responses:
            '200': {description: ok}
`

// operationIDFindings returns the operationId diagnostics in diags, keyed by code.
func operationIDFindings(diags []ir.Diagnostic) map[string][]ir.Diagnostic {
	found := map[string][]ir.Diagnostic{}
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.ConflictingOperationID || diagnostic.Code == diag.DuplicateOperationID {
			found[diagnostic.Code] = append(found[diagnostic.Code], diagnostic)
		}
	}
	return found
}

// TestCompile_OverlayAddingAConflictingOperationIDIsAnError pins where the
// conflict lands when the overlay itself writes the second declaration: the
// pointer the overlay introduced, attributed to the overlay's own source
// index rather than the base spec's.
func TestCompile_OverlayAddingAConflictingOperationIDIsAnError(t *testing.T) {
	t.Parallel()
	doc, diags := compileWith(t, openapi.Options{
		Overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(addPathReusingTheBaseOperationID)},
	})
	require.NotNil(t, doc)

	found := operationIDFindings(diags)
	require.Len(t, found[diag.ConflictingOperationID], 1, "one second declaration of listPets: %+v", diags)
	conflict := found[diag.ConflictingOperationID][0]
	assert.Equal(t, ir.SeverityError, conflict.Severity)
	assert.Equal(t, 1, conflict.Provenance.WrittenBy, "attributed to the overlay that wrote the second declaration")
	assert.Equal(t, jsontext.Pointer("/paths/~1z/get"), conflict.Provenance.Pointer)
	assert.Empty(t, found[diag.DuplicateOperationID], "nothing is mounted twice")
}

// copyPetsPathIntoZ models an Overlay 1.1 `copy` action reusing /pets'
// operationId under a new path. copy merges its source into whatever the
// target already selects rather than minting the key itself, so the first
// action makes an empty mapping at /z for the second to merge into; /z is
// named for the same ordering reason addPathReusingTheBaseOperationID is.
const copyPetsPathIntoZ = `overlay: 1.1.0
info: {title: Patch, version: "1"}
actions:
  - target: $.paths
    update:
      /z: {}
  - target: $.paths['/z']
    copy: $.paths['/pets']
`

// addPostToEveryPath adds a path, then gives every path, the base's and its
// own, a post carrying one operationId: one action writing the id at two
// targets.
const addPostToEveryPath = `overlay: 1.0.0
info: {title: Patch, version: "1"}
actions:
  - target: $.paths
    update:
      /z: {}
  - target: $.paths.*
    update:
      post:
        operationId: createPet
        responses:
          '200': {description: ok}
`

// TestCompile_OverlayWritingAnIDTwiceIsAConflictNotARemount pins the two ways
// an overlay writes one operation into several places against the alias
// reading, which would take each for one declaration mounted twice. An
// Overlay 1.1 `copy` and an `update` whose target selects several nodes both
// clone what they write, so each place gets a node of its own as well as a
// declaration pointer of its own. The overlay has written a second declaration
// into the document it produces, the conflict a hand-written one would be.
func TestCompile_OverlayWritingAnIDTwiceIsAConflictNotARemount(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, overlay string
		at            jsontext.Pointer
	}{
		{name: "a copy of a path item", overlay: copyPetsPathIntoZ, at: "/paths/~1z/get"},
		{name: "an update applied to two paths", overlay: addPostToEveryPath, at: "/paths/~1z/post"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := compileWith(t, openapi.Options{
				Overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(tc.overlay)},
			})
			require.NotNil(t, doc)

			found := operationIDFindings(diags)
			require.Len(t, found[diag.ConflictingOperationID], 1, "a second declaration: %+v", diags)
			conflict := found[diag.ConflictingOperationID][0]
			assert.Equal(t, ir.SeverityError, conflict.Severity)
			assert.Equal(t, 1, conflict.Provenance.WrittenBy, "attributed to the overlay that wrote it")
			assert.Equal(t, tc.at, conflict.Provenance.Pointer)
			assert.Empty(t, found[diag.DuplicateOperationID], "and not a remount of one declaration")
		})
	}
}

// TestCompile_AnExtensionAnOverlayAddsIsCreditedAsWhatHoldsIt holds the
// warning of an extension no JSON holds, which an overlay adds into a schema
// the source writes, to one placement and one writer whichever keeping drops
// it: the keyword kept flat beside a type, and the entry of an allOf whose
// conjuncts disagree on it, kept whole. The overlay only added into what holds
// the extension, so the warning is credited as that is, to the source.
func TestCompile_AnExtensionAnOverlayAddsIsCreditedAsWhatHoldsIt(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ schema, target, at string }{
		"kept flat": {
			schema: "      type: object\n      not: {type: string}\n",
			target: "$.components.schemas.S.not", at: "/components/schemas/S/not",
		},
		"kept whole": {
			schema: "      allOf:\n        - {type: object, not: {type: string}}\n        - {type: object, not: {type: integer}}\n",
			target: "$.components.schemas.S.allOf[0].not", at: "/components/schemas/S/allOf/0/not",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spec := "openapi: 3.1.0\ninfo: {title: t, version: '1'}\npaths: {}\ncomponents:\n  schemas:\n    S:\n" + tc.schema
			patch := "overlay: 1.0.0\ninfo: {title: p, version: '1'}\nactions:\n  - target: " + tc.target + "\n    update: {x-bad: .nan}\n"
			_, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{{Path: "spec.yaml", Data: []byte(spec)}},
				compilers.Options{FormatOptions: openapi.Options{Overlay: &openapi.Overlay{Path: "patch.yaml", Data: []byte(patch)}}})
			require.NoError(t, err)
			var warned []ir.Provenance
			for _, diagnostic := range diags {
				if strings.HasPrefix(diagnostic.Message, `extension "x-bad" could not be serialized: `) {
					warned = append(warned, diagnostic.Provenance)
				}
			}
			assert.Equal(t, []ir.Provenance{{Pointer: jsontext.Pointer(tc.at)}}, warned, "one warning, the source's: %+v", diags)
		})
	}
}
