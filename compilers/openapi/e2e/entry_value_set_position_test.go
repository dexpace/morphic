// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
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
// written as if no allOf entry sat on it: two documents compiled from one
// conjunction spelt another way then compare equal where they hold the same
// facts. A node keeps the pointer it is written at beneath an entry, so a key
// loses the entries it passes through, but one ending at an entry is left as it
// is, and a node sitting at an entry still differs.
func entryTree(t *testing.T, doc *ir.Document) string {
	t.Helper()
	raw := []byte(encodedWithoutSourcesOrFindings(t, doc))
	findings := make([]string, 0, len(doc.Diagnostics))
	for _, diagnostic := range doc.Diagnostics {
		encoded, err := json.Marshal(&diagnostic, json.Deterministic(true))
		require.NoError(t, err)
		findings = append(findings, disjointNamesAnywhere.ReplaceAllString(entryIndexlessJSON(t, encoded), "named apart"))
	}
	slices.Sort(findings)
	return entryIndexlessJSON(t, raw) + "\n" + strings.Join(findings, "\n")
}

// entryIndexlessRewriter strips allOf entry indices from string values and
// intermediate object keys through the shared jsonViewRewriter.
var entryIndexlessRewriter = jsonViewRewriter{
	label: "entryIndexlessJSON",
	copyVerbatim: func(raw []byte) bool {
		return !bytes.Contains(raw, []byte("/allOf/")) &&
			!bytes.Contains(raw, []byte(`"unmodeled"`)) &&
			!bytes.Contains(raw, []byte(`"bindings"`)) &&
			!bytes.Contains(raw, []byte(`"options"`))
	},
	renameKey: func(key string) string {
		if !strings.Contains(key, "/allOf/") {
			return key
		}
		return entryIndexBeneath.ReplaceAllString(key, "/")
	},
	renameString: func(value string) string {
		return entryIndexAnywhere.ReplaceAllString(value, "")
	},
}

// entryIndexlessJSON returns canonical JSON raw with every allOf entry its
// string values name left out (entryIndexAnywhere) and every allOf entry its
// object member names pass through left out (entryIndexBeneath), re-sorting any
// object whose member names changed and failing if renaming collides two keys.
func entryIndexlessJSON(t *testing.T, raw []byte) string {
	t.Helper()
	got, err := entryIndexlessRewriter.rewrite(raw)
	require.NoError(t, err)
	return got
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
	ref    int // the index of the allOf entry holding the $ref, -1 where it is written on the position
}

// entrySpellings writes keyword beside a $ref in an allOf's entry, whether
// ahead of it or after it or behind another, and beside the allOf.
func entrySpellings(keyword string) []entrySpelling {
	return []entrySpelling{
		{name: "entry after the ref", schema: "{allOf: [" + entryRef + ", {" + keyword + "}]}", ref: 0},
		{name: "entry before the ref", schema: "{allOf: [{" + keyword + "}, " + entryRef + "]}", ref: 1},
		{name: "entry behind another", schema: "{allOf: [{description: d}, " + entryRef + ", {" + keyword + "}]}", ref: 1},
		{name: "beside the allOf", schema: "{allOf: [" + entryRef + "], " + keyword + "}", ref: 0},
	}
}

// besideKey is the key a value set written as keyword, one YAML member, is
// kept under where it is written beside the allOf or the $ref.
func besideKey(keyword string) string {
	name, _, _ := strings.Cut(keyword, ":")
	return "openapi:" + name
}

// entryKeptFor is what the node at a position keeps: the $ref the value set
// narrows and, where the value set shares no member with its target's, the set
// the closed empty Enum chooses, under its keyword in every spelling, as no
// other writer writes that keyword.
func entryKeptFor(vs entryValueSet) map[string]ir.UnmodeledReason {
	if vs.apart {
		return entryKept("openapi:$ref", besideKey(vs.keyword))
	}
	return entryKept("openapi:$ref")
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
// lowers to, where its schema is written at positionPointer: the one node the
// carrier names sits at the position, holds the value set, and holds the $ref
// the set narrows under openapi:$ref, which no other node holds and one info
// reports at the entry writing it. A value set sharing no member with its
// target's is kept too, under its keyword (entryKeptFor).
func requireEntryNodeAt(t *testing.T, doc *ir.Document, diags []ir.Diagnostic, positionPointer jsontext.Pointer, vs entryValueSet, ref int) {
	t.Helper()
	id := usedAt(t, doc, positionPointer)
	require.Equal(t, entryPositionID(positionPointer), id, "the node the position names sits at the position")
	node := kindNode(t, doc, id)
	assert.Equal(t, vs.kind, node.Kind(), positionPointer)
	assert.Equal(t, positionPointer, node.Common().Provenance.Pointer, "the node is lowered from the position")
	vs.check(t, doc, node)

	want := entryKeptFor(vs)
	assert.Equal(t, want, keptOn(node), "what the node keeps at %s", positionPointer)
	entry, held := node.Common().Unmodeled["openapi:$ref"]
	require.True(t, held, positionPointer)
	assert.JSONEq(t, `"#/components/schemas/T"`, string(entry.Value), "the reference's text")
	assert.Len(t, entryKeptUnder(doc, positionPointer), len(want), "no other node holds what the position keeps at %s", positionPointer)
	if ref < 0 {
		return
	}
	refAt := positionPointer + jsontext.Pointer(fmt.Sprintf("/allOf/%d", ref))
	assert.Equal(t, refAt, entry.Provenance.Pointer, "the entry kept is the one writing the $ref")
	n := 0
	for _, pointer := range degradedUnder(diags, positionPointer) {
		if pointer == refAt {
			n++
		}
	}
	infos := 1
	if vs.apart {
		// Sets sharing no member draw the one warning, and no entry's info.
		infos = 0
	}
	assert.Equal(t, infos, n, "the infos at the $ref the value set narrows, at %s", positionPointer)
}

// TestEntryValueSet_TheNodeIsAtThePositionInEverySpelling holds that where a
// value set narrows a $ref, the enum or literal is the position's own node,
// whether the value set is written beside the allOf or in an entry ahead of the
// $ref, after it or behind another: at a component, a property, a list's
// element and a parameter's schema its ID and its pointer are the position's,
// the kept $ref is on it and on no other node, and no type of the document sits
// at an entry of an allOf.
func TestEntryValueSet_TheNodeIsAtThePositionInEverySpelling(t *testing.T) {
	t.Parallel()
	for _, vs := range entryValueSets() {
		for _, version := range entryVersions(vs) {
			for _, sp := range entrySpellings(vs.keyword) {
				t.Run(fmt.Sprintf("%s/%s/%s", version, vs.name, sp.name), func(t *testing.T) {
					t.Parallel()
					inBothMappingOrders(t, conjunctionSpec(version, sp.schema, vs.target), func(t *testing.T, spec string) {
						doc, diags := compileAnnotationSpec(t, "sits", spec)
						requireErrorsAndWarnings(t, diags, entryWarnings(vs))
						requireNoEntryIndexedType(t, doc)
						for _, at := range conjunctionPositions {
							requireEntryNodeAt(t, doc, diags, at, vs, sp.ref)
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
// IDs, since none sits at an entry, and what is kept is keyed by what it is, a
// value set sharing no member with its target's under its keyword.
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
				assert.Equal(t, entryTree(t, first), entryTree(t, second), "the entry order decided the document")
			})
		}
	}
}

// TestEntryValueSet_TheWrapAndTheEntrySpellingsCompileAlike holds that a value
// set written beside an allOf over a $ref and one written in an entry after
// the $ref compile to one document, since both are the one conjunction, a
// value set sharing no member with its target's kept under its keyword in both.
func TestEntryValueSet_TheWrapAndTheEntrySpellingsCompileAlike(t *testing.T) {
	t.Parallel()
	for _, vs := range entryValueSets() {
		for _, version := range entryVersions(vs) {
			t.Run(fmt.Sprintf("%s/%s", version, vs.name), func(t *testing.T) {
				t.Parallel()
				spellings := entrySpellings(vs.keyword)
				entry, _ := compileAnnotationSpec(t, "alike", conjunctionSpec(version, spellings[0].schema, vs.target))
				wrap, _ := compileAnnotationSpec(t, "alike", conjunctionSpec(version, spellings[3].schema, vs.target))
				assert.Equal(t, entryTree(t, wrap), entryTree(t, entry), "the spelling decided the document")
			})
		}
	}
}

// TestEntryValueSet_AReferenceToThePositionReadsItsNode holds that a $ref to
// the pointer of a position holding a narrowing, and a $ref to the component
// holding one, name the enum at that position, as a use does, in either order
// of the components.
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

// TestEntryValueSet_AnObjectValueSetIsChosenBeforeTheComposition holds that
// a position whose $ref names an object and whose value set is of objects
// lowers to the value set in every spelling: a union of literals for an enum
// and a literal for a const at the position, never a model whose base is the
// target, the $ref kept under openapi:$ref as for a scalar.
func TestEntryValueSet_AnObjectValueSetIsChosenBeforeTheComposition(t *testing.T) {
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
// sits at the position: written ahead of the $ref, after it or around it, the
// documents are one but for the index each entry is written at, where the node
// sat at whichever copy came first. A value set sharing no member with its
// target's is one value its two writers write alike, so it is kept once, under
// its keyword.
func TestEntryValueSet_AValueSetWrittenTwiceIsOneNodeInEveryOrder(t *testing.T) {
	t.Parallel()
	for _, vs := range entryValueSets() {
		for _, version := range entryVersions(vs) {
			t.Run(fmt.Sprintf("%s/%s", version, vs.name), func(t *testing.T) {
				t.Parallel()
				set := "{" + vs.keyword + "}"
				var trees []string
				for _, entries := range []string{
					entryRef + ", " + set + ", " + set,
					set + ", " + entryRef + ", " + set,
					set + ", " + set + ", " + entryRef,
				} {
					doc, diags := compileAnnotationSpec(t, "twice", conjunctionSpec(version, "{allOf: ["+entries+"]}", vs.target))
					requireErrorsAndWarnings(t, diags, entryWarnings(vs))
					requireNoEntryIndexedType(t, doc)
					node := kindNode(t, doc, componentID("Pos"))
					vs.check(t, doc, node)
					assert.Equal(t, entryKeptFor(vs), keptOn(node), entries)
					trees = append(trees, entryTree(t, doc))
				}
				assert.Equal(t, trees[0], trees[1], "the order decided the document")
				assert.Equal(t, trees[0], trees[2], "the order decided the document")
			})
		}
	}
}
