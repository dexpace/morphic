// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// entryRef is the $ref conjunct a value set narrows in the cases below.
const entryRef = "{$ref: '#/components/schemas/T'}"

// entryValueSet is a value set a position writes, and what it lowers to where
// it is the position's own.
type entryValueSet struct {
	name    string
	target  string // the component T the $ref names, one line of YAML
	keyword string // the value set as one YAML member
	only31  bool   // the keyword is a 3.1 one
	apart   bool   // the value set shares no member with its target's
	kind    ir.TypeKind
	check   func(t *testing.T, doc *ir.Document, node ir.TypeDef)
}

// entryValueSets are the value sets the cases write: a string enum and const
// over a string target, an enum outside the values its target holds, which
// shares no member with the target's and so is the closed empty Enum keeping
// both, and an enum and a const of objects over an object target.
func entryValueSets() []entryValueSet {
	stringSchema := "T: {type: string}"
	obj := "T: {type: object, properties: {a: {type: string}}}"
	return []entryValueSet{
		{name: "enum", target: stringSchema, keyword: "enum: [a]", kind: ir.KindEnum, check: requireEntryEnum("a")},
		{name: "const", target: stringSchema, keyword: "const: a", only31: true, kind: ir.KindLiteral, check: requireEntryLiteral("a")},
		{
			name: "enum outside the target", target: "T: {type: string, enum: [low, mid]}", keyword: "enum: [other]",
			apart: true, kind: ir.KindEnum, check: requireEmptyEnumKeeping(`["other"]`),
		},
		{name: "object enum", target: obj, keyword: "enum: [{a: x}]", kind: ir.KindUnion, check: requireEntryObjectUnion},
		{name: "object const", target: obj, keyword: "const: {a: x}", only31: true, kind: ir.KindLiteral, check: requireEntryObjectLiteral},
	}
}

// requireEntryEnum holds a node to be an enum of the one string member given.
func requireEntryEnum(member string) func(t *testing.T, doc *ir.Document, node ir.TypeDef) {
	return func(t *testing.T, _ *ir.Document, node ir.TypeDef) {
		t.Helper()
		enum, ok := node.(*ir.Enum)
		require.True(t, ok, "an enum")
		require.Len(t, enum.Members, 1)
		assert.Equal(t, member, enum.Members[0].Value.String)
		assert.Equal(t, ir.PrimitiveString, enum.ValueType)
	}
}

// requireEmptyEnumKeeping holds a node to be the closed empty Enum of strings
// that value sets sharing no member give, keeping the written set, as JSON,
// verbatim, alone or inside its entry, beside the $ref it narrows.
func requireEmptyEnumKeeping(set string) func(t *testing.T, doc *ir.Document, node ir.TypeDef) {
	return func(t *testing.T, _ *ir.Document, node ir.TypeDef) {
		t.Helper()
		enum, ok := node.(*ir.Enum)
		require.True(t, ok, "an enum")
		assert.Empty(t, enum.Members)
		assert.True(t, enum.Closed)
		assert.Equal(t, ir.PrimitiveString, enum.ValueType)
		var sets, refs int
		for key, entry := range enum.Unmodeled {
			if strings.HasPrefix(key, "openapi:$ref") {
				refs++
			}
			if strings.Contains(string(entry.Value), strings.Trim(set, "[]")) {
				sets++
			}
		}
		assert.Equal(t, 1, sets, "the written set is kept once: %v", enum.Unmodeled)
		assert.Equal(t, 1, refs, "the $ref is kept: %v", enum.Unmodeled)
	}
}

// requireEntryLiteral holds a node to be a literal of the string given.
func requireEntryLiteral(value string) func(t *testing.T, doc *ir.Document, node ir.TypeDef) {
	return func(t *testing.T, _ *ir.Document, node ir.TypeDef) {
		t.Helper()
		literal, ok := node.(*ir.Literal)
		require.True(t, ok, "a literal")
		assert.Equal(t, value, literal.Value.String)
		assert.Equal(t, ir.PrimitiveString, literal.ValueType)
	}
}

// requireEntryObjectLiteral holds a node to be the literal {a: x}.
func requireEntryObjectLiteral(t *testing.T, _ *ir.Document, node ir.TypeDef) {
	t.Helper()
	literal, ok := node.(*ir.Literal)
	require.True(t, ok, "a literal")
	assert.Equal(t, ir.ValueObject, literal.Value.Kind)
	require.Len(t, literal.Value.Object, 1)
	assert.Equal(t, "a", literal.Value.Object[0].Name)
	assert.Equal(t, "x", literal.Value.Object[0].Value.String)
}

// requireEntryObjectUnion holds a node to be the union of the one literal
// {a: x}, which is how an enum of objects lowers.
func requireEntryObjectUnion(t *testing.T, doc *ir.Document, node ir.TypeDef) {
	t.Helper()
	union, ok := node.(*ir.Union)
	require.True(t, ok, "a union of literals")
	require.Len(t, union.Variants, 1)
	requireEntryObjectLiteral(t, doc, kindNode(t, doc, union.Variants[0].Type.Target))
}

// entryIndexAnywhere matches the entry of an allOf a pointer passes through.
var entryIndexAnywhere = regexp.MustCompile(`/allOf/[0-9]+`)

// entryIndexBeneath matches the entries of allOfs a pointer passes through,
// one nested in another included, to something written beneath them.
var entryIndexBeneath = regexp.MustCompile(`(/allOf/[0-9]+)+/`)

// entryPositionID is the ID of the node a schema written at at owns: the
// component's own for a component, the anonymous one at the pointer for any
// other position.
func entryPositionID(at jsontext.Pointer) ir.TypeID {
	if name, ok := strings.CutPrefix(string(at), "/components/schemas/"); ok && !strings.Contains(name, "/") {
		return componentID(name)
	}
	return ir.TypeID("type/anonymous" + string(at))
}

// entryTree is doc as its JSON encodes it, without the hash of its source and
// with each finding rendered as a line, sorted, and every pointer in a value
// written as if no allOf entry stood on it: two documents compiled from one
// conjunction spelt another way then compare equal where they hold the same
// facts. A node keeps the pointer it is written at beneath an entry, so a key
// loses the entries it passes through, but one ending at an entry is left as
// it is, and a node standing at an entry still differs.
func entryTree(t *testing.T, doc *ir.Document) string {
	t.Helper()
	tree, ok := documentTree(t, doc).(map[string]any)
	require.True(t, ok, "a document encodes as an object")
	delete(tree, "sources")
	var findings []string
	if list, ok := tree["diagnostics"].([]any); ok {
		for _, d := range list {
			findings = append(findings, disjointNamesAnywhere.ReplaceAllString(fmt.Sprint(entryIndexless(d)), "share no value"))
		}
	}
	slices.Sort(findings)
	delete(tree, "diagnostics")
	return fmt.Sprint(entryIndexless(tree)) + "\n" + strings.Join(findings, "\n")
}

// entryIndexless is v with every allOf entry its strings name left out, and
// every one its keys pass through, maps and slices copied.
func entryIndexless(v any) any {
	switch v := v.(type) {
	case string:
		return entryIndexAnywhere.ReplaceAllString(v, "")
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = entryIndexless(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, e := range v {
			out[entryIndexBeneath.ReplaceAllString(k, "/")] = entryIndexless(e)
		}
		return out
	default:
		return v
	}
}

// requireEntryModelOf holds the component named to be a Model and returns it.
func requireEntryModelOf(t *testing.T, doc *ir.Document, name string) *ir.Model {
	t.Helper()
	model, ok := kindNode(t, doc, componentID(name)).(*ir.Model)
	require.True(t, ok, "%s is a model", name)
	return model
}

// requireEntryScalarOver holds the component named to be a Scalar whose Base
// is target, and returns it.
func requireEntryScalarOver(t *testing.T, doc *ir.Document, name string, target ir.TypeID) *ir.Scalar {
	t.Helper()
	scalar, ok := kindNode(t, doc, componentID(name)).(*ir.Scalar)
	require.True(t, ok, "%s is a use of its target", name)
	require.NotNil(t, scalar.Base, name)
	assert.Equal(t, target, scalar.Base.Target, name)
	return scalar
}

// entrySpelling is one way to write a value set that narrows a $ref.
type entrySpelling struct {
	name   string
	schema string
	ref    int    // the index of the allOf entry holding the $ref, -1 where it is written on the position
	set    string // the key a value set sharing no member with its target's is kept under
}

// entrySpellings writes keyword beside a $ref in an allOf's entry, whether
// ahead of it or after it or behind another, and beside the allOf.
func entrySpellings(keyword string) []entrySpelling {
	return []entrySpelling{
		{name: "entry after the ref", schema: "{allOf: [" + entryRef + ", {" + keyword + "}]}", ref: 0, set: "openapi:allOf/1"},
		{name: "entry before the ref", schema: "{allOf: [{" + keyword + "}, " + entryRef + "]}", ref: 1, set: "openapi:allOf/0"},
		{
			name: "entry behind another", schema: "{allOf: [{description: d}, " + entryRef + ", {" + keyword + "}]}",
			ref: 1, set: "openapi:allOf/2",
		},
		{name: "beside the allOf", schema: "{allOf: [" + entryRef + "], " + keyword + "}", ref: 0, set: besideKey(keyword)},
	}
}

// besideKey is the key a value set written as keyword, one YAML member, is
// kept under where it is written beside the allOf or the $ref.
func besideKey(keyword string) string {
	name, _, _ := strings.Cut(keyword, ":")
	return "openapi:" + name
}

// keywordName is the name of keyword, one YAML member.
func keywordName(keyword string) string {
	return strings.TrimPrefix(besideKey(keyword), "openapi:")
}

// entryKeptFor is what the node standing at a position keeps, the value set
// kept under set: the $ref the value set narrows and, where the value set
// shares no member with its target's, the set the closed empty Enum elects.
func entryKeptFor(vs entryValueSet, set string) map[string]ir.UnmodeledReason {
	if vs.apart {
		return entryKept("openapi:$ref", set)
	}
	return entryKept("openapi:$ref")
}

// entryTreeOf is entryTree for doc compiled from vs, its value set kept under
// set read as kept beside the allOf where vs shares no member with its target.
func entryTreeOf(t *testing.T, doc *ir.Document, vs entryValueSet) string {
	t.Helper()
	if vs.apart {
		keptSetAsBeside(t, doc, keywordName(vs.keyword))
	}
	return entryTree(t, doc)
}

// entryVersions are the versions of the cases, a 3.1 keyword's among them
// where the case names one.
func entryVersions(vs entryValueSet) []string {
	if vs.only31 {
		return []string{"3.1.0"}
	}
	return []string{"3.0.3", "3.1.0"}
}

// requireEntryNodeAt holds what a position writing a value set over a $ref
// lowers to, where its schema is written at at: the one node the carrier
// names stands at the position, holds the value set, and holds the $ref the
// set narrows under openapi:$ref, which no other node holds and one info
// reports at the entry writing it. A value set sharing no member with its
// target's is kept too, under set, the key it is written at.
func requireEntryNodeAt(
	t *testing.T, doc *ir.Document, diags []ir.Diagnostic, at jsontext.Pointer, vs entryValueSet, ref int, set string,
) {
	t.Helper()
	id := usedAt(t, doc, at)
	require.Equal(t, entryPositionID(at), id, "the node the position names stands at the position")
	node := kindNode(t, doc, id)
	assert.Equal(t, vs.kind, node.Kind(), at)
	assert.Equal(t, at, node.Common().Provenance.Pointer, "the node is lowered from the position")
	vs.check(t, doc, node)

	want := entryKeptFor(vs, set)
	assert.Equal(t, want, keptOn(node), "what the node keeps at %s", at)
	entry, held := node.Common().Unmodeled["openapi:$ref"]
	require.True(t, held, at)
	assert.JSONEq(t, `"#/components/schemas/T"`, string(entry.Value), "the reference's text")
	assert.Len(t, entryKeptUnder(doc, at), len(want), "no other node holds what the position keeps at %s", at)
	if ref < 0 {
		return
	}
	refAt := at + jsontext.Pointer(fmt.Sprintf("/allOf/%d", ref))
	assert.Equal(t, refAt, entry.Provenance.Pointer, "the entry kept is the one writing the $ref")
	n := 0
	for _, pointer := range degradedUnder(diags, at) {
		if pointer == refAt {
			n++
		}
	}
	assert.Equal(t, 1, n, "one info at the $ref the value set narrows, at %s", at)
}

// TestEntryValueSet_TheNodeStandsAtThePositionInEverySpelling holds that where
// a value set narrows a $ref, the enum or literal is the position's own node,
// whether the value set is written beside the allOf or in an entry ahead of
// the $ref, after it or behind another: at a component, a property, a list's
// element and a parameter's schema its ID and its pointer are the position's,
// the kept $ref is on it and on no other node, and no type of the document
// stands at an entry of an allOf.
func TestEntryValueSet_TheNodeStandsAtThePositionInEverySpelling(t *testing.T) {
	t.Parallel()
	for _, vs := range entryValueSets() {
		for _, version := range entryVersions(vs) {
			for _, sp := range entrySpellings(vs.keyword) {
				t.Run(fmt.Sprintf("%s/%s/%s", version, vs.name, sp.name), func(t *testing.T) {
					t.Parallel()
					inBothMappingOrders(t, conjunctionSpec(version, sp.schema, vs.target), func(t *testing.T, spec string) {
						doc, diags := compileAnnotationSpec(t, "stands", spec)
						requireErrorsAndWarnings(t, diags, entryWarnings(vs))
						requireNoEntryIndexedType(t, doc)
						for _, at := range conjunctionPositions {
							requireEntryNodeAt(t, doc, diags, at, vs, sp.ref, sp.set)
						}
					})
				})
			}
		}
	}
}

// TestEntryValueSet_TheEntryOrderLeavesTheDocumentAlone holds that the same
// value set and $ref written in the one order and in the other compile to one
// document but for the index each entry is written at: the nodes keep their
// IDs, since none stands at an entry, and what is kept is keyed by what it is,
// but for a value set sharing no member with its target's, which the closed
// empty Enum keeps under the key of the entry writing it.
func TestEntryValueSet_TheEntryOrderLeavesTheDocumentAlone(t *testing.T) {
	t.Parallel()
	for _, vs := range entryValueSets() {
		for _, version := range entryVersions(vs) {
			t.Run(fmt.Sprintf("%s/%s", version, vs.name), func(t *testing.T) {
				t.Parallel()
				after := entrySpellings(vs.keyword)[0]
				before := entrySpellings(vs.keyword)[1]
				first, _ := compileAnnotationSpec(t, "order", conjunctionSpec(version, after.schema, vs.target))
				second, _ := compileAnnotationSpec(t, "order", conjunctionSpec(version, before.schema, vs.target))
				assert.Equal(t, entryTreeOf(t, first, vs), entryTreeOf(t, second, vs), "the entry order decided the document")
			})
		}
	}
}

// TestEntryValueSet_TheWrapAndTheEntrySpellingsCompileAlike holds that a value
// set written beside an allOf over a $ref and one written in an entry after
// the $ref compile to one document, since both are the one conjunction, but
// for the key a value set sharing no member with its target's is kept under:
// its own beside the allOf, its entry's on an entry.
func TestEntryValueSet_TheWrapAndTheEntrySpellingsCompileAlike(t *testing.T) {
	t.Parallel()
	for _, vs := range entryValueSets() {
		for _, version := range entryVersions(vs) {
			t.Run(fmt.Sprintf("%s/%s", version, vs.name), func(t *testing.T) {
				t.Parallel()
				spellings := entrySpellings(vs.keyword)
				entry, _ := compileAnnotationSpec(t, "alike", conjunctionSpec(version, spellings[0].schema, vs.target))
				wrap, _ := compileAnnotationSpec(t, "alike", conjunctionSpec(version, spellings[3].schema, vs.target))
				assert.Equal(t, entryTreeOf(t, wrap, vs), entryTreeOf(t, entry, vs), "the spelling decided the document")
			})
		}
	}
}

// TestEntryValueSet_AReferenceToThePositionReadsItsNode holds that a $ref to
// the pointer of a position holding a narrowing, and a $ref to the component
// holding one, name the enum standing at that position, as a use does, in
// either order of the components.
func TestEntryValueSet_AReferenceToThePositionReadsItsNode(t *testing.T) {
	t.Parallel()
	const at = "/components/schemas/Holder/properties/p"
	for _, version := range []string{"3.0.3", "3.1.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			inBothOrders(t, []string{
				"T: {type: string}",
				"Comp: {allOf: [" + entryRef + ", {enum: [a]}]}",
				"Holder: {type: object, properties: {p: {allOf: [" + entryRef + ", {enum: [a]}]}}}",
				"ToPosition: {$ref: '#/components/schemas/Holder/properties/p'}",
				"ToComp: {$ref: '#/components/schemas/Comp'}",
				"Uses: {type: object, properties: {q: {$ref: '#/components/schemas/Holder/properties/p'}, r: {$ref: '#/components/schemas/Comp'}}}",
			}, func(t *testing.T, schemas []string) {
				doc, diags := compileAnnotationSpec(t, "reads", admissionSpec(version, "", schemas...))
				requireErrorsAndWarnings(t, diags, nil)
				requireNoEntryIndexedType(t, doc)

				position := entryPositionID(at)
				assert.Equal(t, ir.KindEnum, kindNode(t, doc, position).Kind(), "the position's node")
				assert.Equal(t, ir.KindEnum, kindNode(t, doc, componentID("Comp")).Kind(), "the component is the enum")
				holder := requireEntryModelOf(t, doc, "Holder")
				property, ok := propertyByWire(holder, "p")
				require.True(t, ok)
				assert.Equal(t, position, property.Type.Target)
				assert.Empty(t, property.Unmodeled, "the property keeps nothing the enum holds")

				requireEntryScalarOver(t, doc, "ToPosition", position)
				requireEntryScalarOver(t, doc, "ToComp", componentID("Comp"))
				uses := requireEntryModelOf(t, doc, "Uses")
				irProperty, _ := propertyByWire(uses, "q")
				propertyValue, _ := propertyByWire(uses, "r")
				assert.Equal(t, position, irProperty.Type.Target)
				assert.Equal(t, componentID("Comp"), propertyValue.Type.Target)
			})
		})
	}
}

// TestEntryValueSet_AReferenceToAnEntryNamesTheEntryAlone holds that a $ref
// to an entry of an allOf names that entry as a schema of its own, an enum of
// the entry's values with the $ref the position narrows not among them, and
// that it is a second node beside the position's, with an ID of its own, in
// whichever order the entries are written.
func TestEntryValueSet_AReferenceToAnEntryNamesTheEntryAlone(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"3.0.3", "3.1.0"} {
		for _, swapped := range []bool{false, true} {
			list, enumAt := "["+entryRef+", {enum: [a]}]", 1
			if swapped {
				list, enumAt = "[{enum: [a]}, "+entryRef+"]", 0
			}
			t.Run(fmt.Sprintf("%s-swapped-%t", version, swapped), func(t *testing.T) {
				t.Parallel()
				inBothOrders(t, []string{
					"T: {type: string}",
					"Comp: {allOf: " + list + "}",
					"ToEntry: {$ref: '#/components/schemas/Comp/allOf/" + fmt.Sprint(enumAt) + "'}",
				}, func(t *testing.T, schemas []string) {
					doc, _ := compileAnnotationSpec(t, "entry", admissionSpec(version, "", schemas...))

					position := kindNode(t, doc, componentID("Comp"))
					assert.Equal(t, ir.KindEnum, position.Kind(), "the position is the enum")
					assert.Contains(t, keptOn(position), "openapi:$ref")

					entry := ir.TypeID(fmt.Sprintf("type/anonymous/components/schemas/Comp/allOf/%d", enumAt))
					alias := requireEntryScalarOver(t, doc, "ToEntry", entry)
					require.NotNil(t, alias)
					node := kindNode(t, doc, entry)
					assert.NotEqual(t, componentID("Comp"), entry, "the entry is a node of its own")
					assert.Equal(t, ir.KindEnum, node.Kind())
					assert.Empty(t, keptOn(node), "the entry holds what it writes and nothing narrowed")
				})
			})
		}
	}
}

// TestEntryValueSet_SeveralRefsAreKeptByTheirReferenceText holds that where a
// value set narrows several $refs, each is kept under openapi:$ref/<i> with i
// the rank of its reference text, so the keys and their values are the same
// whichever order the $refs, the value set and the components are written in.
func TestEntryValueSet_SeveralRefsAreKeptByTheirReferenceText(t *testing.T) {
	t.Parallel()
	const (
		a = "{$ref: '#/components/schemas/A'}"
		b = "{$ref: '#/components/schemas/B'}"
	)
	for _, version := range []string{"3.0.3", "3.1.0"} {
		for name, schema := range map[string]string{
			"entries a b":  "{allOf: [" + a + ", " + b + ", {enum: [a]}]}",
			"entries b a":  "{allOf: [" + b + ", " + a + ", {enum: [a]}]}",
			"entries last": "{allOf: [{enum: [a]}, " + b + ", " + a + "]}",
			"beside a b":   "{allOf: [" + a + ", " + b + "], enum: [a]}",
			"beside b a":   "{allOf: [" + b + ", " + a + "], enum: [a]}",
		} {
			t.Run(fmt.Sprintf("%s/%s", version, name), func(t *testing.T) {
				t.Parallel()
				inBothOrders(t, []string{
					"A: {type: string}",
					"B: {type: string, maxLength: 5}",
					"Pos: " + schema,
				}, func(t *testing.T, schemas []string) {
					doc, diags := compileAnnotationSpec(t, "refs", admissionSpec(version, "", schemas...))
					requireErrorsAndWarnings(t, diags, nil)
					requireNoEntryIndexedType(t, doc)

					node := kindNode(t, doc, componentID("Pos"))
					assert.Equal(t, ir.KindEnum, node.Kind())
					assert.Equal(t, entryKept("openapi:$ref/0", "openapi:$ref/1"), keptOn(node))
					first := unmodeledEntry(t, node.Common().Unmodeled, "openapi:$ref/0")
					second := unmodeledEntry(t, node.Common().Unmodeled, "openapi:$ref/1")
					assert.JSONEq(t, `"#/components/schemas/A"`, string(first.Value))
					assert.JSONEq(t, `"#/components/schemas/B"`, string(second.Value))
				})
			})
		}
	}
}

// TestEntryValueSet_AnObjectValueSetIsElectedBeforeTheComposition holds that
// a position whose $ref names an object and whose value set is of objects
// lowers to the value set in every spelling: a union of literals for an enum
// and a literal for a const at the position, never a model whose base is the
// target, the $ref kept under openapi:$ref as for a scalar.
func TestEntryValueSet_AnObjectValueSetIsElectedBeforeTheComposition(t *testing.T) {
	t.Parallel()
	for _, vs := range entryValueSets() {
		if vs.target != entryValueSets()[3].target {
			continue
		}
		for _, version := range entryVersions(vs) {
			for _, sp := range entrySpellings(vs.keyword) {
				t.Run(fmt.Sprintf("%s/%s/%s", version, vs.name, sp.name), func(t *testing.T) {
					t.Parallel()
					doc, _ := compileAnnotationSpec(t, "object", conjunctionSpec(version, sp.schema, vs.target))
					for _, at := range conjunctionPositions {
						node := kindNode(t, doc, usedAt(t, doc, at))
						assert.NotEqual(t, ir.KindModel, node.Kind(), "a model at %s", at)
						assert.NotContains(t, keptOn(node), "openapi:allOf", at)
						assert.Contains(t, keptOn(node), "openapi:$ref", at)
					}
					assert.Equal(t, ir.KindModel, kindNode(t, doc, componentID("T")).Kind(), "the target is still a model")
				})
			}
		}
	}
}

// TestEntryValueSet_AValueSetWrittenTwiceIsOneNodeInEveryOrder holds that a
// value set two entries write alike beside a $ref is one conjunct whose node
// stands at the position: written ahead of the $ref, after it or around it,
// the documents are one but for the index each entry is written at, where the
// node stood at whichever copy came first. A value set sharing no member with
// its target's is kept once, under the key of the copy written first.
func TestEntryValueSet_AValueSetWrittenTwiceIsOneNodeInEveryOrder(t *testing.T) {
	t.Parallel()
	for _, vs := range entryValueSets() {
		for _, version := range entryVersions(vs) {
			t.Run(fmt.Sprintf("%s/%s", version, vs.name), func(t *testing.T) {
				t.Parallel()
				set := "{" + vs.keyword + "}"
				var trees []string
				for _, order := range []struct{ entries, first string }{
					{entryRef + ", " + set + ", " + set, "openapi:allOf/1"},
					{set + ", " + entryRef + ", " + set, "openapi:allOf/0"},
					{set + ", " + set + ", " + entryRef, "openapi:allOf/0"},
				} {
					doc, diags := compileAnnotationSpec(t, "twice", conjunctionSpec(version, "{allOf: ["+order.entries+"]}", vs.target))
					requireErrorsAndWarnings(t, diags, entryWarnings(vs))
					requireNoEntryIndexedType(t, doc)
					node := kindNode(t, doc, componentID("Pos"))
					vs.check(t, doc, node)
					assert.Equal(t, entryKeptFor(vs, order.first), keptOn(node), order.entries)
					trees = append(trees, entryTreeOf(t, doc, vs))
				}
				assert.Equal(t, trees[0], trees[1], "the order decided the document")
				assert.Equal(t, trees[0], trees[2], "the order decided the document")
			})
		}
	}
}
