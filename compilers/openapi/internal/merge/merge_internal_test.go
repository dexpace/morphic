// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package merge

import (
	"encoding/json/jsontext"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/ir"
)

// ptrAt is the provenance a declaration at pointer carries. MergeProperty reads
// the position off the property rather than taking it alongside, so a test that
// merges one has to say where it was written.
func ptrAt(pointer jsontext.Pointer) ir.Provenance { return ir.Provenance{Pointer: pointer} }

// unread is the source of a redeclaration the merge has no reason to keep: it
// fails the test if rendered, which is how a case asserts that nothing of the
// redeclaration was passed over.
func unread(t *testing.T) func() (ir.RawValue, error) {
	return func() (ir.RawValue, error) {
		t.Helper()
		t.Fatal("the redeclaration's source was rendered, so the merge believes it passed something over")
		return nil, nil
	}
}

// written is the source of a redeclaration spelled as the given JSON.
func written(source string) func() (ir.RawValue, error) {
	return func() (ir.RawValue, error) { return ir.RawValue(source), nil }
}

// declaring returns a model declaring one property, named for it, which a test
// takes where any model will do: a model declaring nothing says nothing but
// object (saysOnlyObject), and two declaring the same are alike
// (typeComparator.models).
func declaring(id ir.TypeID) *ir.Model {
	return &ir.Model{ID: id, Properties: []ir.Property{{WireName: string(id)}}}
}

// sitesAt is the one place a declaration written at pointer holds its type.
func sitesAt(pointer jsontext.Pointer) []ir.Provenance { return []ir.Provenance{ptrAt(pointer)} }

// atRoot is the sites of two declarations each written at its document's
// root, which every node of the document is written under, read by walk.
func atRoot(walk FieldDeclarationContext) declarationSites {
	return declarationSites{walk: walk, written: [2][]ir.Provenance{sitesAt(""), sitesAt("")}}
}

// testRegistryReader builds a registryReader over lookup and walk with fresh
// alias-chain memos and a fold value admission reader.
func testRegistryReader(lookup ir.TypeLookup, walk FieldDeclarationContext) registryReader {
	index := ir.NewAliasChainIndex(lookup)
	return newRegistryReader(lookup, NewAliasChainMemos(lookup, index, walk), NewFoldValueAdmissionReader(lookup, index, nil))
}

// testJudge builds a typeComparator over lookup and sites using testRegistryReader.
func testJudge(lookup ir.TypeLookup, sites declarationSites) typeComparator {
	return typeComparator{registryReader: testRegistryReader(lookup, sites.walk), sites: sites}
}

// judge is the type judgment over the registry stubbed reads, its declarations
// read against one base.
func judge(stubbed *stubbed) typeComparator {
	return testJudge(stubbed.resolve, atRoot(stubbed.walk))
}

// untypedAt reports whether a node of a registry is written under /untyped,
// whose sources state no instance type and so admit every kind.
func untypedAt(provenance ir.Provenance) bool {
	return strings.HasPrefix(string(provenance.Pointer), "/untyped/")
}

// stubbed is a Merger over a plain map and a stub walk, which records what its
// folds report, so the conflict lattice can be driven with no lowerer, parser
// or document in the setup. Its positions are placed in source 0.
type stubbed struct {
	Merger
	walk     *stubWalk
	recorded *[]ir.Diagnostic
}

// fold is Merger.fold, recording what it reports.
func (s *stubbed) fold(decls []declaration) ir.Property {
	merged, _, diags := s.Merger.fold(decls)
	*s.recorded = append(*s.recorded, diags...)
	return merged
}

// stubMerger returns a stubbed Merger over reg, and what its folds report. Its
// alias index and memos read reg live, as a run's read the registry its
// settlement receives.
func stubMerger(reg map[ir.TypeID]ir.TypeDef) (*stubbed, *[]ir.Diagnostic) {
	return stubMergerOver(reg, stubResolve(reg))
}

// stubMergerOver is stubMerger with its alias index and memos built over
// lookup, which a cost test counts.
func stubMergerOver(reg map[ir.TypeID]ir.TypeDef, lookup ir.TypeLookup) (*stubbed, *[]ir.Diagnostic) {
	walk := &stubWalk{reg: reg}
	recorded := &[]ir.Diagnostic{}
	index := ir.NewAliasChainIndex(lookup)
	merger := Merger{Registry: reg, Context: walk, AliasChainMemos: NewAliasChainMemos(lookup, index, walk),
		ValueChecker: NewFoldValueAdmissionReader(lookup, index, nil)}
	return &stubbed{Merger: merger, walk: walk, recorded: recorded}, recorded
}

// stubWalk is the walk a test folds under. SynthesizeType registers a node in reg under
// composedAt's ID and counts it in minted, Interned answers for the schemas
// interned lists, DeclarationsEquivalent reads every two sites against one base unless apart
// says they are read apart, TypesEquivalent reads two nodes alike where they encode
// alike but for their sites, InstanceTypeAcceptance answers untypedAt, exactly, IsComposedOf
// answers composedOf where set and reg's composition otherwise, and
// InDiscriminatorHierarchy answers for the declarations hierarchy lists.
type stubWalk struct {
	reg        map[ir.TypeID]ir.TypeDef
	composedOf func(id, target ir.TypeID) bool
	interned   []jsontext.Pointer
	hierarchy  []jsontext.Pointer
	apart      bool
	// apartAt lists the places a declaration is written apart from every
	// other, as apart does everywhere.
	apartAt      []jsontext.Pointer
	alike        map[[2]ir.TypeID]bool
	minted       int
	partPointers map[ir.TypeID][]jsontext.Pointer
}

// SynthesizeType is FieldDeclarationContext.SynthesizeType.
func (w *stubWalk) SynthesizeType(pointer jsontext.Pointer, node ir.TypeDef, partPointers, _ []jsontext.Pointer) ir.TypeID {
	common := node.Common()
	common.ID = composedAt(pointer)
	w.reg[common.ID] = node
	w.minted++
	if w.partPointers == nil {
		w.partPointers = map[ir.TypeID][]jsontext.Pointer{}
	}
	w.partPointers[common.ID] = partPointers
	return common.ID
}

// Primitive is FieldDeclarationContext.Primitive: the primitive of kind,
// registered where the stub holds none.
func (w *stubWalk) Primitive(kind ir.PrimitiveKind) ir.TypeID {
	id := ir.PrimitiveTypeID(kind)
	if _, held := w.reg[id]; !held {
		w.reg[id] = &ir.Primitive{ID: id, PrimitiveKind: kind}
	}
	return id
}

// Interned is FieldDeclarationContext.Interned.
func (w *stubWalk) Interned(at ir.Provenance) bool {
	return slices.Contains(w.interned, at.Pointer)
}

// IsComposedOf is FieldDeclarationContext.IsComposedOf: composedOf's answer
// where set, and otherwise whether a path along ir.ComposedOf leads from id to
// target in reg, read to its end.
func (w *stubWalk) IsComposedOf(id, target ir.TypeID) bool {
	if w.composedOf != nil {
		return w.composedOf(id, target)
	}
	seen := map[ir.TypeID]bool{id: true}
	queue := []ir.TypeID{id}
	for len(queue) > 0 {
		typeDef, ok := w.reg[queue[len(queue)-1]]
		queue = queue[:len(queue)-1]
		if !ok {
			continue
		}
		for _, part := range ir.ComposedOf(typeDef) {
			if part == target {
				return true
			}
			if !seen[part] {
				seen[part] = true
				queue = append(queue, part)
			}
		}
	}
	return false
}

// DeclarationsEquivalent is FieldDeclarationContext.DeclarationsEquivalent: everywhere but where apart or apartAt
// says otherwise.
func (w *stubWalk) DeclarationsEquivalent(a, b ir.Provenance) bool {
	return !w.apart && !slices.Contains(w.apartAt, a.Pointer) && !slices.Contains(w.apartAt, b.Pointer)
}

// TypesEquivalent is FieldDeclarationContext.TypesEquivalent: two nodes reg holds
// encoded alike but for their sites (siteless), or a pair alike lists.
func (w *stubWalk) TypesEquivalent(a, b ir.TypeID) bool {
	nodeA, heldA := w.reg[a]
	nodeB, heldB := w.reg[b]
	return w.alike[[2]ir.TypeID{a, b}] || heldA && heldB && cmp.Equal(sitelessNode(nodeA), sitelessNode(nodeB))
}

// CompareTypeAnnotations is FieldDeclarationContext.CompareTypeAnnotations: kept and
// other admit alike (TypesEquivalent), and other's own docs, deprecation, and
// examples say nothing or what kept's say.
func (w *stubWalk) CompareTypeAnnotations(kept, other ir.TypeID) AnnotationCarriage {
	type annotations struct {
		Docs        ir.Docs
		Deprecation *ir.Deprecation
		Examples    []ir.Example
	}
	of := func(id ir.TypeID) annotations {
		node, held := w.reg[id]
		if !held {
			return annotations{}
		}
		return annotations{Docs: node.Common().Docs, Deprecation: node.Common().Deprecation, Examples: node.Common().Examples}
	}
	others := of(other)
	switch {
	case !w.TypesEquivalent(kept, other):
		return TypesNotEquivalent
	case cmp.Equal(others, annotations{}) || cmp.Equal(of(kept), others):
		return AnnotationsSubsumed
	default:
		return AnnotationsDiffer
	}
}

// sitelessNode is a copy of node with its TypeCommon siteless.
func sitelessNode(node ir.TypeDef) any {
	copied := reflect.New(reflect.TypeOf(node).Elem())
	copied.Elem().Set(reflect.ValueOf(node).Elem())
	typeDef, _ := reflect.TypeAssert[ir.TypeDef](copied)
	*typeDef.Common() = siteless(*typeDef.Common())
	return typeDef
}

// InstanceTypeAcceptance is FieldDeclarationContext.InstanceTypeAcceptance: every instance under /untyped and
// some under /some, exactly, every one inexactly under /loose, and none
// elsewhere, as a structure stating its instance type admits none of another.
func (w *stubWalk) InstanceTypeAcceptance(at ir.Provenance, _ JSONTypeKeyword) (admits TypeAcceptance, exact bool) {
	switch {
	case untypedAt(at):
		return AdmitsEveryOfKind, true
	case strings.HasPrefix(string(at.Pointer), "/loose/"):
		return AdmitsEveryOfKind, false
	case strings.HasPrefix(string(at.Pointer), "/some/"):
		return AdmitsSomeOfKind, true
	default:
		return AdmitsNoneOfKind, true
	}
}

// InDiscriminatorHierarchy is FieldDeclarationContext.InDiscriminatorHierarchy:
// the declarations hierarchy lists take part, and no other.
func (w *stubWalk) InDiscriminatorHierarchy(at ir.Provenance) bool {
	return slices.Contains(w.hierarchy, at.Pointer)
}

// composedAt is the ID stubMerger mints a composition under, for the field the
// declaration at pointer names.
func composedAt(pointer jsontext.Pointer) ir.TypeID { return "type/composed" + ir.TypeID(pointer) }

// mintedProperty is the ID a field the declaration at pointer names takes where
// another model carries its first declaration (identify).
func mintedProperty(pointer jsontext.Pointer) ir.PropertyID {
	return ids.DocNamespace{}.ComposedProperty(pointer)
}

// foldTwo folds src, rendered by source, into dst, a first declaration
// rendered as firstSource: the pair the walk hands over for one redeclared
// field.
func foldTwo(stubbed *stubbed, dst, src ir.Property, source DeclarationConstructRenderer) ir.Property {
	return stubbed.fold([]declaration{{property: dst, source: written(firstSource)}, {property: src, source: source}})
}

// firstSource is how foldTwo renders its first declaration.
const firstSource = `{"declared":"first"}`

// indexOver returns an index filling model, and settle, which folds what the
// index queued through stubbed, recording what they report, as Finish
// takes the compiler's completions once every lowering has returned.
func indexOver(model *ir.Model, stubbed *stubbed) (idx *ModelPropertyDeclarations, settle func()) {
	idx = NewModelPropertyDeclarations(model)
	return idx, func() {
		*stubbed.recorded = append(*stubbed.recorded, settleFlat(stubbed, idx, stubbed.Registry)...)
	}
}

// TestPropertyIndex_ARedeclarationFoldsOnceTheRegistryIsWhole pins what frees
// the fold from declaration order (GitHub #898): the walk lands a wire name's
// first declaration and records every later one, the model hands its folds over
// once, and the fold reads the registry it settles against, which holds nodes
// the walk had not built when it met the declarations.
func TestPropertyIndex_ARedeclarationFoldsOnceTheRegistryIsWhole(t *testing.T) {
	t.Parallel()
	reg := ir.TypeRegistry{"type/str": &ir.Primitive{ID: "type/str", PrimitiveKind: ir.PrimitiveString}}
	model := &ir.Model{ID: "type/m"}
	idx := NewModelPropertyDeclarations(model)

	w := func(at string) ir.Property {
		return ir.Property{WireName: "w", Type: ir.TypeRef{Target: "type/str"}, Provenance: ptrAt(jsontext.Pointer("/allOf/" + at + "/properties/w"))}
	}
	firsts := make([]bool, 0, 5)
	for _, d := range []struct {
		property ir.Property
		source   DeclarationConstructRenderer
	}{
		{redeclared("type/str", "0"), written(`{"type":"string"}`)}, {w("0"), unread(t)},
		{redeclared("type/uri", "1"), unread(t)}, {w("1"), unread(t)},
		{redeclared("type/bool", "2"), written(`{"type":"boolean"}`)},
	} {
		firsts = append(firsts, idx.MergeProperty(d.property, d.source, ""))
	}

	assert.Equal(t, []bool{false, false, true, false, false}, firsts,
		"one settlement per model, at its first redeclaration, however many fields are redeclared")
	require.Len(t, model.Properties, 2, "a redeclaration adds no property")
	assert.Equal(t, ir.TypeID("type/str"), model.Properties[0].Type.Target, "nothing is taken into one before the settlement runs")
	assert.Empty(t, model.Properties[0].Unmodeled)

	reg["type/uri"] = &ir.Primitive{ID: "type/uri", PrimitiveKind: ir.PrimitiveURL}
	reg["type/bool"] = &ir.Primitive{ID: "type/bool", PrimitiveKind: ir.PrimitiveBool}
	stubbed, _ := stubMerger(reg)
	settled := settleFlat(stubbed, idx, reg)

	assert.Equal(t, ir.TypeID("type/uri"), model.Properties[0].Type.Target,
		"the narrower type wins, judged against a node the walk had not built")
	require.Len(t, settled, 1)
	assert.Equal(t, diag.ConflictingRedeclaration, settled[0].Code)
	assert.Equal(t, ptrAt("/allOf/2/properties/v").Pointer, settled[0].Provenance.Pointer)
	assert.Equal(t, []string{passedOverDeclarationKey + "/allOf/2/properties/v"}, slices.Sorted(maps.Keys(model.Properties[0].Unmodeled)),
		"the passed-over declaration is kept, and only it")
	assert.Equal(t, ir.TypeID("type/str"), model.Properties[1].Type.Target, "a field declared once is left as declared")
}

// TestPropertyIndex_AModelDeclaringEachNameOnceQueuesNothing pins the common
// path: a model whose properties are each declared once has nothing to fold, so
// it hands no settlement over.
func TestPropertyIndex_AModelDeclaringEachNameOnceQueuesNothing(t *testing.T) {
	t.Parallel()
	model := &ir.Model{ID: "type/m"}
	idx := NewModelPropertyDeclarations(model)

	assert.False(t, idx.MergeProperty(ir.Property{WireName: "a", Provenance: ptrAt("/properties/a")}, unread(t), ""))
	assert.False(t, idx.MergeProperty(ir.Property{WireName: "b", Provenance: ptrAt("/properties/b")}, unread(t), ""),
		"a model with no redeclaration queues no fold")

	require.Len(t, model.Properties, 2)
	assert.Equal(t, "a", model.Properties[0].WireName)
	assert.Equal(t, "b", model.Properties[1].WireName)
}

// TestWireNameIndex_KeysEveryPropertyByItsWireName pins the index a
// redeclaration is found through. A property missing from it would be appended a
// second time rather than reconciled, leaving one wire name declared twice in
// one model.
func TestWireNameIndex_KeysEveryPropertyByItsWireName(t *testing.T) {
	t.Parallel()
	got := WireNameIndex([]ir.Property{{WireName: "id"}, {WireName: "name"}, {WireName: "age"}})

	assert.Equal(t, map[string]int{"id": 0, "name": 1, "age": 2}, got)
	assert.Empty(t, WireNameIndex(nil), "no properties index to nothing")
}

// TestMergeProperty_AppendsThenFolds pins the two outcomes the entry point
// chooses between: a wire name not yet present is appended and indexed, and one
// already present is taken into the property that holds it rather than appended
// beside it.
func TestMergeProperty_AppendsThenFolds(t *testing.T) {
	t.Parallel()
	stubbed, recorded := stubMerger(nil)
	model := &ir.Model{}
	idx, settle := indexOver(model, stubbed)

	idx.MergeProperty(ir.Property{WireName: "id", Required: true, Provenance: ptrAt("/p")}, unread(t), "")
	idx.MergeProperty(ir.Property{WireName: "name", Provenance: ptrAt("/p")}, unread(t), "")

	require.Len(t, model.Properties, 2, "two distinct wire names are two properties")
	assert.Equal(t, 0, idx.byWire["id"].pos)
	assert.Equal(t, 1, idx.byWire["name"].pos)

	idx.MergeProperty(ir.Property{WireName: "id", Secret: true, Provenance: ptrAt("/other")}, unread(t), "")
	settle()

	require.Len(t, model.Properties, 2, "a redeclaration folds rather than appending")
	assert.True(t, model.Properties[0].Required, "required is kept from the first declaration")
	assert.True(t, model.Properties[0].Secret, "and OR-ed with the redeclaration's")
	assert.Empty(t, *recorded, "agreeing declarations are not a conflict")
}
