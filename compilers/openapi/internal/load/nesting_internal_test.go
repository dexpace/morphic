// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package load

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/doctree"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/provenance"
	"github.com/dexpace/morphic/compilers/openapi/internal/scan"
	"github.com/dexpace/morphic/compilers/openapi/internal/sourcetreestats"
	"github.com/dexpace/morphic/ir"
)

// itemsDeep is a schema nested n levels through items, the shape GitHub #905
// was reported on.
func itemsDeep(n int) string {
	return strings.Repeat("{type: array, items: ", n) + "{type: string}" + strings.Repeat("}", n)
}

// deepSpec is a 3.1 document whose one schema nests n levels through items.
func deepSpec(n int) string {
	return minimal31 + "components:\n  schemas:\n    A: " + itemsDeep(n) + "\n"
}

// TestLoad_RefusesANestingPastTheBoundBeforeBuildingTheModel pins GitHub #905:
// a document nested past scan.MaxNesting is refused as one source-too-deep
// error, before the parser builds the model it would spend seconds and
// gigabytes on, at the first level past the bound. The document just within
// it loads.
func TestLoad_RefusesANestingPastTheBoundBeforeBuildingTheModel(t *testing.T) {
	t.Parallel()
	// The root, components, schemas and A are four levels; each items one more.
	within := scan.MaxNesting - 4
	got, diags, err := Load(t.Context(), 4, openapitest.SourceOf(deepSpec(within)), Options{})
	require.NoError(t, err)
	require.NotNil(t, got, "a document at the bound loads: %+v", diags)
	assert.Zero(t, countErrorsAt(diags, diag.SourceTooDeep))

	got, diags, err = Load(t.Context(), 4, openapitest.SourceOf(deepSpec(within+1)), Options{})
	require.NoError(t, err, "a document too deep is a spec problem, not a Go error")
	assert.Nil(t, got, "nothing is built")
	require.Len(t, diags, 1)
	diagnostic := diags[0]
	assert.Equal(t, diag.SourceTooDeep, diagnostic.Code)
	assert.Equal(t, ir.SeverityError, diagnostic.Severity)
	assert.Equal(t, 4, diagnostic.Provenance.Source)
	want := "/components/schemas/A" + strings.Repeat("/items", within+1)
	assert.Equal(t, jsontext.Pointer(want), diagnostic.Provenance.Pointer, "the first level past the bound")
}

// nestedValue is n mappings, each holding the next under k, around a scalar.
func nestedValue(n int) string {
	return strings.Repeat("{k: ", n) + "1" + strings.Repeat("}", n)
}

// sourceDeepDiag is the one source-too-deep error among diags, which it
// requires.
func sourceDeepDiag(t *testing.T, diags []ir.Diagnostic) ir.Diagnostic {
	t.Helper()
	i := slices.IndexFunc(diags, func(diagnostic ir.Diagnostic) bool { return diagnostic.Code == diag.SourceTooDeep })
	require.GreaterOrEqual(t, i, 0, "diagnostics: %+v", diags)
	require.Equal(t, 1, countErrorsAt(diags, diag.SourceTooDeep))
	return diags[i]
}

// TestLoad_RefusesAnOverlayNestedPastTheBoundBeforeApplyingIt pins that an
// overlay document is held to the bound as the source is, before the library
// applies it: the library clones an update into every node its target
// selects, at a cost growing with the update's depth. The refusal is placed in
// the overlay's own coordinates, where nothing has been grafted.
func TestLoad_RefusesAnOverlayNestedPastTheBoundBeforeApplyingIt(t *testing.T) {
	t.Parallel()
	got, diags, err := Load(t.Context(), 0, openapitest.SourceOf(minimal31),
		overlayOptions("  - target: $.info\n    update: {x-deep: "+nestedValue(scan.MaxNesting)+"}\n"))

	require.NoError(t, err)
	assert.Nil(t, got)
	diagnostic := sourceDeepDiag(t, diags)
	assert.Equal(t, 1, diagnostic.Provenance.Source, "the overlay is the document past the bound")
	assert.True(t, strings.HasPrefix(string(diagnostic.Provenance.Pointer), "/actions/0/update/x-deep/"), "at %s", diagnostic.Provenance.Pointer)
}

// TestLoad_RefusesANestingAnOverlayGrafted pins that the bound covers the tree
// the parser is handed, not only the bytes read: an overlay within the bound
// that grafts onto a deep target leaves a tree past it, refused after it
// applies, at a position the overlay answers for.
func TestLoad_RefusesANestingAnOverlayGrafted(t *testing.T) {
	t.Parallel()
	const deep = 1020 // the overlay's root, actions, its action and the update are four levels more
	source := minimal31 + "components:\n  schemas:\n    A: {type: object, properties: {p: {type: object, properties: {q: {type: string}}}}}\n"
	got, diags, err := Load(t.Context(), 0, openapitest.SourceOf(source),
		overlayOptions("  - target: $.components.schemas.A.properties.p.properties.q\n    update: {x-deep: "+nestedValue(deep)+"}\n"))

	require.NoError(t, err)
	assert.Nil(t, got)
	diagnostic := sourceDeepDiag(t, diags)
	assert.Equal(t, 1, diagnostic.Provenance.WrittenBy, "the overlay grafted what passes the bound")
	// q is the eighth level and x-deep's value the ninth, so the first past the
	// bound is MaxNesting-8 levels below that value.
	want := "/components/schemas/A/properties/p/properties/q/x-deep" + strings.Repeat("/k", scan.MaxNesting-8)
	assert.Equal(t, jsontext.Pointer(want), diagnostic.Provenance.Pointer)
	assert.NotContains(t, diagnostic.Message, "once the overlay applies", "a refusal at a node the overlay grafted is placed at it")
}

// TestLoad_APointerAmplificationAnOverlayGraftedNamesTheOverlay pins where a
// refusal of the whole patched tree is placed: a source of 30 levels under
// 10,000-byte keys passes the pointer bound alone, and an overlay of 3,000
// short entries passes it too, but grafted into the schema at the bottom of
// the source's spine, where each is named, they total past it. The overlay caused it, so the refusal is at the overlay,
// and says it reads the tree the overlay leaves, which the overlay's own
// document does not write.
func TestLoad_APointerAmplificationAnOverlayGraftedNamesTheOverlay(t *testing.T) {
	t.Parallel()
	var source strings.Builder
	source.WriteString(minimal31 + "components:\n  schemas:\n    A:\n")
	indent := 6
	for i := range 30 {
		// A key this long is written explicitly: an implicit one is held to 1,024 characters.
		fmt.Fprintf(&source, "%[1]stype: object\n%[1]sproperties:\n%[1]s  ? %[2]s%[3]d\n%[1]s  :\n",
			strings.Repeat(" ", indent), strings.Repeat("p", 10_000), i%10)
		indent += 4
	}
	fmt.Fprintf(&source, "%[1]stype: object\n%[1]sproperties:\n%[1]s  leaf: {}\n", strings.Repeat(" ", indent))
	var update strings.Builder
	for i := range 3000 {
		fmt.Fprintf(&update, "      k%d: v\n", i)
	}
	alone, _, err := Load(t.Context(), 0, openapitest.SourceOf(source.String()), Options{})
	require.NoError(t, err)
	require.NotNil(t, alone, "the source passes the bound alone")

	got, diags, err := Load(t.Context(), 0, openapitest.SourceOf(source.String()),
		overlayOptions("  - target: $..leaf\n    update:\n"+update.String()))
	require.NoError(t, err)
	assert.Nil(t, got)
	i := slices.IndexFunc(diags, func(diagnostic ir.Diagnostic) bool { return diagnostic.Code == diag.PointerAmplification })
	require.GreaterOrEqual(t, i, 0, "the grafted tree is refused on its pointers: %v", diags)
	assert.Equal(t, ir.Provenance{Source: 1}, diags[i].Provenance, "the overlay grafted what passes the bound")
	assert.True(t, strings.HasSuffix(diags[i].Message, ", once the overlay applies"), diags[i].Message)
}

// TestExternal_AdmitRefusesANestingPastTheBound pins that a document an
// external reference names is held to the source's bound, its finding the
// reason the reference fails.
func TestExternal_AdmitRefusesANestingPastTheBound(t *testing.T) {
	t.Parallel()
	root, err := parseTree(t.Context(), []byte("a: "+itemsDeep(scan.MaxNesting)+"\n"))
	require.NoError(t, err)

	err = newExternal(Options{}, newExternalReads(sourceDocument{}, budget.Unbounded()), &aside{}).admit(t.Context(), "k", doctree.ParsedYAMLDocument{Root: root})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "refused")
	assert.Contains(t, err.Error(),
		fmt.Sprintf("document nests %d levels deep with its aliases expanded, past the %d-level bound", scan.MaxNesting+2, scan.MaxNesting))
}

// placedRefusals runs the pre-parse refusals over src, each finding placed by
// its pointer as the loader places it.
func placedRefusals(t *testing.T, src string) []ir.Diagnostic {
	t.Helper()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(src), &root))
	return refusals(t.Context(), treeOf(t.Context(), provenance.Doc{}, &root), ir.Provenance{}, &root, Options{}, false)
}

// TestRefusals_NamesTheLeastTaggedMapping pins the tagged-mapping refusal's
// site when a document holds several: the least pointer, in either order.
func TestRefusals_NamesTheLeastTaggedMapping(t *testing.T) {
	t.Parallel()
	members := []string{"b: !x {k: 1}\n", "a: !y {k: 1}\n"}
	for _, order := range [][]string{members, {members[1], members[0]}} {
		diags := placedRefusals(t, strings.Join(order, ""))
		require.Len(t, diags, 1)
		assert.Equal(t, diag.TaggedMapping, diags[0].Code)
		assert.Equal(t, jsontext.Pointer("/a"), diags[0].Provenance.Pointer, "in %q", order)
	}
}

// TestRefusals_ReportsEachRefusalAlongsideTheOthers pins that no pre-parse
// refusal hides another: a document too deep, whose aliases add more nodes than
// the alias budget allows, and holding a tagged mapping, draws all three. A
// schema $ref cycle is none of them: the compiler binds it, and reports it,
// once the document loads. A recursive anchor is not either, for the nesting
// refusal leaves it to the anchor-cycle one.
func TestRefusals_ReportsEachRefusalAlongsideTheOthers(t *testing.T) {
	t.Parallel()
	src := "x-a: &a {k: 1}\nx-b: *a\nT: !t {k: 1}\nx-deep: " + itemsDeep(scan.MaxNesting) + "\n"
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(src), &root))

	diags := refusals(t.Context(), treeOf(t.Context(), provenance.Doc{}, &root), ir.Provenance{}, &root, Options{MaxAliasSurplus: budget.AtMost(1)}, false)

	codes := make([]string, 0, len(diags))
	for _, diagnostic := range diags {
		codes = append(codes, diagnostic.Code)
	}
	slices.Sort(codes)
	assert.Equal(t, []string{diag.BudgetExceeded, diag.SourceTooDeep, diag.TaggedMapping}, codes)
}

// TestRefusals_PlaceAWholeDocumentFindingAtWhole pins that a finding about the
// tree as a whole is placed at whole, never where the tree places no node: the
// overlay's re-run of these refusals passes the overlay there
// (patchedRefusals). One row's index stops early, and the other's alias scan
// faults, which no tree Load builds can make it do.
func TestRefusals_PlaceAWholeDocumentFindingAtWhole(t *testing.T) {
	t.Parallel()
	whole := ir.Provenance{Source: 6}
	faulting := func(*yaml.Node) (jsontext.Pointer, bool) { panic("pointers fault") }
	for name, tc := range map[string]struct {
		src      string
		pointers func(*yaml.Node) (jsontext.Pointer, bool)
		opts     Options
		code     string
	}{
		"an index that stops early": {src: "a: 1\n", opts: Options{
			buildIndex: func(ctx context.Context, root *yaml.Node) sourcetreestats.Measurements {
				return sourcetreestats.Build(ctx, root, 1)
			},
		}, code: diag.SourceTooLarge},
		"an alias scan that faults": {src: "a: &x [*x]\n", pointers: faulting, code: diag.CycleScanFailed},
	} {
		var root yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(tc.src), &root), name)
		tree := provenance.Tree{Doc: provenance.Doc{Source: 2}, Pointers: tc.pointers}

		diags := refusals(t.Context(), tree, whole, &root, tc.opts, false)

		require.Len(t, diags, 1, "%s: %+v", name, diags)
		assert.Equal(t, tc.code, diags[0].Code, name)
		assert.Equal(t, whole, diags[0].Provenance, name)
	}
}

// TestNamedWithin_ADocumentThatMayNameADialectIsNotWithin holds the second
// weighing of a source past the pointer bound to documents whose schemas the
// minor's own grammar reads: the same closed document is within its bound
// until it names a dialect, whose keywords may hold schemas that grammar keeps
// raw.
func TestNamedWithin_ADocumentThatMayNameADialectIsNotWithin(t *testing.T) {
	t.Parallel()
	const plain = "openapi: 3.1.0\ninfo: {title: t, version: \"1\"}\npaths: {}\n"
	for text, within := range map[string]bool{
		plain: true,
		plain + "jsonSchemaDialect: https://spec.openapis.org/oas/3.1/dialect/base\n": false,
	} {
		var root yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(text), &root))

		assert.Equal(t, within, namedWithin(t.Context(), defaultIndex(t.Context(), &root)), "%s", text)
	}
}

// TestNamedWithin_ADocumentBreakingTheFormatRulesIsNotWithin holds the second
// weighing of a source past the pointer bound to documents whose keys the
// Format section admits: the check of a document writing a key that is no
// scalar, or a `<<` naming no mapping, spells a pointer for every node, a
// value kept raw among them, so such a document keeps the first total.
func TestNamedWithin_ADocumentBreakingTheFormatRulesIsNotWithin(t *testing.T) {
	t.Parallel()
	const plain = "openapi: 3.1.0\ninfo: {title: t, version: \"1\"}\npaths: {}\n"
	for text, within := range map[string]bool{
		plain + "x-e: {a: {b: 1}}\n":      true,
		plain + "x-e: {a: {? [b] : 1}}\n": false,
		plain + "x-e: {a: {<<: 5}}\n":     false,
	} {
		var root yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(text), &root))

		assert.Equal(t, within, namedWithin(t.Context(), defaultIndex(t.Context(), &root)), "%s", text)
	}
}

// TestUnreportedRepeats_KeepsARepeatNoReachedCheckReported holds the repeats of
// another document to those no reached object's check reported under the same
// code at the same place: that check's wording remains, and every other repeat
// is kept.
func TestUnreportedRepeats_KeepsARepeatNoReachedCheckReported(t *testing.T) {
	t.Parallel()
	at := func(code, pointer string) ir.Diagnostic {
		return ir.Diagnostic{Code: code, Provenance: ir.Provenance{Source: 1, Pointer: jsontext.Pointer(pointer)}}
	}
	said := at("openapi/validation/validation-duplicate-key", "/a/b")
	kept := at("openapi/validation/validation-duplicate-key", "/a/c")

	got := unreportedRepeats([]ir.Diagnostic{said, kept}, []ir.Diagnostic{said})

	assert.Equal(t, []ir.Diagnostic{kept}, got)
}
