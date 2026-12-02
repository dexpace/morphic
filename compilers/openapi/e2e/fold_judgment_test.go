// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"encoding/json/jsontext"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/engine/reader"
	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/pass"
)

// allOfReversed is spec with every allOf's entries in the opposite order, the
// one change JSON Schema gives no meaning to.
func allOfReversed(t *testing.T, spec string) string {
	t.Helper()
	var root yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(spec), &root))
	stack := []*yaml.Node{&root}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node.Kind == yaml.MappingNode {
			for i := 0; i+1 < len(node.Content); i += 2 {
				if node.Content[i].Value == "allOf" && node.Content[i+1].Kind == yaml.SequenceNode {
					slices.Reverse(node.Content[i+1].Content)
				}
			}
		}
		stack = append(stack, node.Content...)
	}
	out, err := yaml.Marshal(&root)
	require.NoError(t, err)
	return string(out)
}

// inBothAllOfOrders runs check over spec as written and with every allOf
// reversed.
func inBothAllOfOrders(t *testing.T, spec string, check func(t *testing.T, spec string)) {
	t.Helper()
	t.Run("as written", func(t *testing.T) { check(t, spec) })
	t.Run("allOf reversed", func(t *testing.T) { check(t, allOfReversed(t, spec)) })
}

// compiledAndValidated is spec compiled, written to compile, and the findings
// of the compile and of pass.Validate over the document, as morphic compile
// reports both.
func compiledAndValidated(t *testing.T, spec string) (*ir.Document, []ir.Diagnostic) {
	t.Helper()
	doc, diags := compileUnrefused(t, spec)
	validated, err := pass.Validate(t.Context(), doc)
	require.NoError(t, err)
	return doc, append(slices.Clone(diags), validated...)
}

// componentMemberOf is the property of the model the component name declares
// whose wire name is wire.
func componentMemberOf(t *testing.T, doc *ir.Document, name, wire string) ir.Property {
	t.Helper()
	model, ok := doc.Types[ir.TypeID("type/openapi/components/schemas/"+name)].(*ir.Model)
	require.True(t, ok, "%s is a model", name)
	for _, property := range model.Properties {
		if property.WireName == wire {
			return property
		}
	}
	require.Failf(t, "no member", "%s declares no %s", name, wire)
	return ir.Property{}
}

// fieldComparisonReports lists the findings of diags saying how declarations
// of a field compare, each as its code and pointer: a report about two, which
// lists the place whose say it kept, or a refusal of a value one gives.
func fieldComparisonReports(diags []ir.Diagnostic) []string {
	var out []string
	for _, diagnostic := range diags {
		aboutTwo := slices.ContainsFunc(diagnostic.Related, func(related ir.Related) bool { return related.Role == ir.RelatedChosen })
		if aboutTwo || strings.Contains(diagnostic.Message, "the merge cannot show that the type its declarations merge to") {
			out = append(out, diagnostic.Code+" "+string(diagnostic.Provenance.Pointer))
		}
	}
	return out
}

// chainEnd is the primitive kind the alias chain from ref ends at, and false
// where it ends at a node of another kind.
func chainEnd(doc *ir.Document, ref ir.TypeRef) (ir.PrimitiveKind, bool) {
	for range len(doc.Types) + 1 {
		switch node := doc.Types[ref.Target].(type) {
		case *ir.Primitive:
			return node.PrimitiveKind, true
		case *ir.Scalar:
			if node.Base == nil {
				return "", false
			}
			ref = *node.Base
		default:
			return "", false
		}
	}
	return "", false
}

// TestFoldJudgment_NullAloneIsNarrowerThanAnythingAdmittingNull holds GitHub
// #1857's reproduction and its counterpart: a declaration admitting null
// alone, enum or const, is narrower than one admitting null, so the member
// takes its type with nothing reported in either order, and disjoint from one
// admitting no null, a conflict whose member takes the later declaration's
// type.
func TestFoldJudgment_NullAloneIsNarrowerThanAnythingAdmittingNull(t *testing.T) {
	t.Parallel()
	for _, nullOnly := range []string{"{enum: [null]}", "{const: null}"} {
		spec := admissionSpec("3.1.0", "",
			"A: {type: object, properties: {r: "+nullOnly+"}}",
			`D: {allOf: [{$ref: '#/components/schemas/A'}, {type: object, properties: {r: {type: [string, "null"]}}}]}`,
			`E: {allOf: [{type: object, properties: {r: {type: [string, "null"]}}}, {$ref: '#/components/schemas/A'}]}`,
			"H: {allOf: [{$ref: '#/components/schemas/A'}, {type: object, properties: {r: {}}}]}",
			"J: {allOf: [{$ref: '#/components/schemas/A'}, {type: object, properties: {r: {type: string}}}]}",
			"K: {allOf: [{type: object, properties: {r: {type: string}}}, {$ref: '#/components/schemas/A'}]}")
		doc, diags := compiledAndValidated(t, spec)
		nullType := componentMemberOf(t, doc, "A", "r").Type
		require.True(t, nullType.Nullable, "%s: a null-only declaration admits null through its reference", nullOnly)
		for _, name := range []string{"D", "E", "H"} {
			assert.Equal(t, nullType, componentMemberOf(t, doc, name, "r").Type, "%s: %s.r admits null alone", nullOnly, name)
		}
		assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), componentMemberOf(t, doc, "J", "r").Type.Target, "%s: J.r, the later's", nullOnly)
		assert.Equal(t, nullType, componentMemberOf(t, doc, "K", "r").Type, "%s: K.r, the later's", nullOnly)
		var conflicts []string
		for _, diagnostic := range diags {
			if diagnostic.Code != diag.ConflictingRedecl {
				continue
			}
			for _, related := range diagnostic.Related {
				if related.Role == ir.RelatedDecided {
					conflicts = append(conflicts, related.Provenance.Node)
				}
			}
		}
		slices.Sort(conflicts)
		assert.Equal(t, []string{"property/openapi/components/schemas/J/allOf/1/properties/r", string(componentMemberOf(t, doc, "K", "r").ID)},
			conflicts, "%s: one conflict for each disjoint pair, none for a narrower one", nullOnly)
	}
}

// TestFoldJudgment_TwoValueSetsSharingOnlyNullIntersectAtNull holds GitHub
// #1894's reproduction: two declarations each admitting null beside a member
// the other does not list intersect at null alone, a closed enum of no member
// keyed on the declarations, behind a nullable reference, with nothing
// reported, in either order and at 3.0 too.
func TestFoldJudgment_TwoValueSetsSharingOnlyNullIntersectAtNull(t *testing.T) {
	t.Parallel()
	for version, sets := range map[string][2]string{
		"3.1.0": {"{enum: [a, null]}", "{enum: [b, null]}"},
		"3.0.3": {"{type: string, enum: [a], nullable: true}", "{type: string, enum: [b], nullable: true}"},
	} {
		spec := admissionSpec(version, "",
			"F: {allOf: [{type: object, properties: {f: "+sets[0]+"}}, {type: object, properties: {f: "+sets[1]+"}}]}")
		t.Run(version, func(t *testing.T) {
			inBothAllOfOrders(t, spec, func(t *testing.T, spec string) {
				doc, diags := compiledAndValidated(t, spec)
				member := componentMemberOf(t, doc, "F", "f")
				assert.Equal(t, ir.TypeID("type/composed/components/schemas/F/allOf/properties/f"), member.Type.Target, version)
				assert.True(t, member.Type.Nullable, version)
				enum, ok := doc.Types[member.Type.Target].(*ir.Enum)
				require.True(t, ok, "%s: the intersection is an enum", version)
				assert.Empty(t, enum.Members, version)
				assert.True(t, enum.Closed, version)
				assert.Empty(t, fieldComparisonReports(diags), version)
				for _, entry := range []string{"allOf/0/properties/f", "allOf/1/properties/f"} {
					kept, held := enum.Unmodeled["openapi:"+entry]
					if assert.True(t, held, "%s: the set at %s is kept on the enum", version, entry) {
						assert.Equal(t, ir.ReasonDegradedLowering, kept.Reason, version)
						assert.Equal(t, jsontext.Pointer("/components/schemas/F/"+entry), kept.Provenance.Pointer, version)
					}
				}
				assert.Len(t, codedPointers(diags, diag.DegradedConstruct), 2, "%s: one info for each set kept", version)
			})
		})
	}
}

// TestFoldJudgment_NotesAndKeywordsSayingNothingDecideNothing holds GitHub
// #1889's, #2005's and #2040's reproductions, and two aliases of one type
// differing in their examples: the judgment compares what two declarations
// admit, so a note, a use-bound keyword or a keyword applying to none of the
// other side's kinds says nothing, one applying to the narrower kind intersects
// with it, and the member takes the same type in either order with no report.
func TestFoldJudgment_NotesAndKeywordsSayingNothingDecideNothing(t *testing.T) {
	t.Parallel()
	text, integer, uuid := ir.PrimitiveString, ir.PrimitiveInteger, ir.PrimitiveUUID
	for _, tc := range []struct {
		name, first, second string
		want                ir.PrimitiveKind
	}{
		{"two strings keeping a minimum", "{type: string, minimum: 1}", "{type: string, minimum: 2}", text},
		{"a string and a bare items", "{type: string}", "{items: {type: string}}", text},
		{"a string and a bare prefixItems", "{type: string}", "{prefixItems: [{type: string}]}", text},
		{"an integer and a bare items", "{type: integer}", "{items: {type: string}}", integer},
		{"a string and a bare format of text", "{type: string}", "{format: uuid}", uuid},
		{"an integer and a union bounding only text", "{type: integer}", "{anyOf: [{type: string}, {type: integer}], maxLength: 5}", integer},
	} {
		spec := admissionSpec("3.1.0", "",
			"T: {allOf: [{type: object, properties: {p: "+tc.first+"}}, {type: object, properties: {p: "+tc.second+"}}]}")
		t.Run(tc.name, func(t *testing.T) {
			inBothAllOfOrders(t, spec, func(t *testing.T, spec string) {
				doc, diags := compiledAndValidated(t, spec)
				kind, ok := chainEnd(doc, componentMemberOf(t, doc, "T", "p").Type)
				assert.True(t, ok, tc.name)
				assert.Equal(t, tc.want, kind, tc.name)
				assert.Empty(t, fieldComparisonReports(diags), tc.name)
			})
		})
	}
}

// TestFoldJudgment_AliasesDifferingInExamplesAreOneType holds the two folds of
// the golden spec's firewall_anomaly_package: aliases of string differing only
// in their examples are one type, the field taking the least target, with no
// overlap reported, in either order.
func TestFoldJudgment_AliasesDifferingInExamplesAreOneType(t *testing.T) {
	t.Parallel()
	spec := admissionSpec("3.1.0", "",
		"AName: {type: string, example: x, readOnly: true, description: the name}",
		"Name: {type: string, example: y, readOnly: true, description: the name}",
		"Def: {type: object, properties: {name: {$ref: '#/components/schemas/Name'}}}",
		"Pkg: {allOf: [{$ref: '#/components/schemas/Def'}, {type: object, properties: {name: {$ref: '#/components/schemas/AName'}}}]}")
	inBothAllOfOrders(t, spec, func(t *testing.T, spec string) {
		doc, diags := compiledAndValidated(t, spec)
		assert.Equal(t, ir.TypeID("type/openapi/components/schemas/AName"), componentMemberOf(t, doc, "Pkg", "name").Type.Target)
		assert.Empty(t, fieldComparisonReports(diags))
	})
}

// TestFoldJudgment_AlikeNodesDeclaredApartNameTheOneWrittenFirst holds which
// of two nodes alike, declared apart, a fold names: the one whose pointer
// sorts first token by token (provenance.ComparePointers), in either order of
// the declarations, not the one whose ID sorts first: an index-like name is
// read as a number, and a component written before the schema holding a
// node another declaration reaches is named over it.
func TestFoldJudgment_AlikeNodesDeclaredApartNameTheOneWrittenFirst(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, first, second string
		want                ir.TypeID
	}{
		{"two components named by numbers", "'#/components/schemas/10'", "'#/components/schemas/9'",
			"type/openapi/components/schemas/9"},
		{"a component and a node within another", "'#/components/schemas/A'", "'#/components/schemas/B/properties/p'",
			"type/openapi/components/schemas/A"},
	} {
		spec := admissionSpec("3.1.0", "",
			"'10': {type: string, maxLength: 3}", "'9': {type: string, maxLength: 3}",
			"A: {type: string, maxLength: 3}", "B: {type: object, properties: {p: {type: string, maxLength: 3}}}",
			"T: {allOf: [{type: object, properties: {f: {$ref: "+tc.first+"}}}, {type: object, properties: {f: {$ref: "+tc.second+"}}}]}")
		t.Run(tc.name, func(t *testing.T) {
			inBothAllOfOrders(t, spec, func(t *testing.T, spec string) {
				doc, diags := compiledAndValidated(t, spec)
				member := componentMemberOf(t, doc, "T", "f")
				assert.Equal(t, tc.want, member.Type.Target)
				assert.Len(t, member.Unmodeled, 1, "the other declaration is kept")
				assert.Empty(t, fieldComparisonReports(diags))
			})
		})
	}
}

// TestFoldJudgment_AlikeNodesIntersectingAnotherKeepTheOneNotNamed holds a
// declaration naming a node declared apart that admits what the node the field
// names does, beside a third declaration both intersect: the intersection names
// the one written first of the two, and keeps the other's declaration verbatim
// with one info, in every order of the three, whichever declaration's type is
// chosen.
func TestFoldJudgment_AlikeNodesIntersectingAnotherKeepTheOneNotNamed(t *testing.T) {
	t.Parallel()
	entries := map[string]string{
		"top": "{type: object, properties: {v: {type: array, items: {}}}}",
		"10":  "{type: object, properties: {v: {$ref: '#/components/schemas/10'}}}",
		"9":   "{type: object, properties: {v: {$ref: '#/components/schemas/9'}}}",
	}
	for _, order := range [][3]string{{"top", "10", "9"}, {"top", "9", "10"}, {"10", "top", "9"}, {"10", "9", "top"},
		{"9", "top", "10"}, {"9", "10", "top"}} {
		spec := admissionSpec("3.1.0", "",
			"E1: {type: string, enum: [a, b, c]}",
			"NE1: {anyOf: [{$ref: '#/components/schemas/E1'}, {type: 'null'}]}",
			"'10': {type: array, items: {$ref: '#/components/schemas/NE1'}}",
			"'9': {type: array, items: {$ref: '#/components/schemas/NE1'}}",
			"T: {allOf: ["+entries[order[0]]+", "+entries[order[1]]+", "+entries[order[2]]+"]}")
		doc, diags := compiledAndValidated(t, spec)
		member := componentMemberOf(t, doc, "T", "v")
		assert.Equal(t, ir.TypeID("type/openapi/components/schemas/9"), member.Type.Target, "%v", order)
		kept := "allOf/" + strconv.Itoa(slices.Index(order[:], "10")) + "/properties/v"
		assert.Equal(t, []string{"openapi:" + kept}, slices.Collect(maps.Keys(member.Unmodeled)), "%v: the declaration naming 10 is kept", order)
		assert.Equal(t, []string{"/components/schemas/T/" + kept}, codedPointers(diags, diag.DegradedConstruct), "%v", order)
	}
}

// TestFoldJudgment_AlikeComponentsUnderTwoBasesOverlap holds the limit of that
// reading: two components written alike, each keeping a not whose $ref reads
// against its own document's base, may name two schemas, so nothing shows
// they admit the same values and they overlap as at the base, in either
// order: the field keeps the later and the earlier declaration is kept and
// reported.
func TestFoldJudgment_AlikeComponentsUnderTwoBasesOverlap(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	const written = "{type: string, not: {$ref: '#/components/schemas/A'}}"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "other.yaml"), []byte("openapi: 3.1.0\ninfo: {title: O, version: \"1\"}\n"+
		"paths: {}\ncomponents:\n  schemas:\n    A: {type: string, maxLength: 1}\n    N: "+written+"\n"), 0o600))
	local, other := "{$ref: '#/components/schemas/N'}", "{$ref: './other.yaml#/components/schemas/N'}"
	for _, order := range [][2]string{{local, other}, {other, local}} {
		root := "openapi: 3.1.0\ninfo: {title: T, version: \"1\"}\npaths: {}\ncomponents:\n  schemas:\n" +
			"    A: {type: string, minLength: 5}\n    N: " + written + "\n    S:\n      allOf:\n" +
			"        - {type: object, properties: {x: " + order[0] + "}}\n" +
			"        - {type: object, properties: {x: " + order[1] + "}}\n"
		path := filepath.Join(dir, "root.yaml")
		require.NoError(t, os.WriteFile(path, []byte(root), 0o600))

		doc, diags, err := openapi.New().Compile(t.Context(), []compilers.Source{{Path: path, Data: []byte(root)}},
			compilers.Options{Reader: reader.Disk{}, FormatOptions: openapi.Options{AllowExternalRefs: true}})

		require.NoError(t, err)
		openapitest.RequireNoErrorDiags(t, diags)
		later := ir.TypeID("type/openapi/components/schemas/N")
		if order[1] == other {
			later = "type/openapi@other.yaml/components/schemas/N"
		}
		got := componentMemberOf(t, doc, "S", "x")
		assert.Equal(t, later, got.Type.Target, "%v: the later", order)
		assert.Contains(t, got.Unmodeled, "openapi:conflicting-redeclaration/components/schemas/S/allOf/0/properties/x", "%v", order)
		assert.Equal(t, []string{"openapi/degraded-construct /components/schemas/S/allOf/0/properties/x"}, fieldComparisonReports(diags), "%v", order)
	}
}

// TestFoldJudgment_TwoUnionsAlikeIntersectTheirBounds holds GitHub #2041's
// reproduction: two declarations of one union, each with a bound beside it, are
// one type holding the intersection of both bounds, as two scalars of one base
// are, in either order, with nothing reported.
func TestFoldJudgment_TwoUnionsAlikeIntersectTheirBounds(t *testing.T) {
	t.Parallel()
	union := "{oneOf: [{type: string}, {type: integer}]"
	for _, tc := range []struct {
		name          string
		first, second string
		want          *ir.Constraints
	}{
		{"a minimum and a maximum", union + ", minLength: 2}", union + ", maxLength: 8}", &ir.Constraints{MinLength: new(int64(2)), MaxLength: new(int64(8))}},
		{"two minimums", union + ", minLength: 4}", union + ", minLength: 2}", &ir.Constraints{MinLength: new(int64(4))}},
		{"one bounded", union + ", minLength: 2}", union + "}", &ir.Constraints{MinLength: new(int64(2))}},
	} {
		spec := admissionSpec("3.1.0", "",
			"T: {allOf: [{type: object, properties: {p: "+tc.first+"}}, {type: object, properties: {p: "+tc.second+"}}]}")
		t.Run(tc.name, func(t *testing.T) {
			inBothAllOfOrders(t, spec, func(t *testing.T, spec string) {
				doc, diags := compiledAndValidated(t, spec)
				node, ok := doc.Types[componentMemberOf(t, doc, "T", "p").Type.Target].(*ir.Union)
				require.True(t, ok, "%s: the member is the union", tc.name)
				assert.Equal(t, tc.want, node.Constraints, tc.name)
				assert.Empty(t, fieldComparisonReports(diags), tc.name)
			})
		})
	}
}

// TestFoldJudgment_ReadsNotAndIfAsTheKindsTheyAdmit holds GitHub #1671's
// reproduction: a structure refusing some kinds only through a not of a type,
// a union or an if, read through its allOf, beside an integer declaration, in
// either order. One admitting every integer makes the integer narrower, with
// nothing reported; one admitting none is a conflict; one admitting some, an
// overlap. An if is read per kind: one holding for every integer sends each to
// its then, one holding for none to its else, and one holding for some to
// either.
func TestFoldJudgment_ReadsNotAndIfAsTheKindsTheyAdmit(t *testing.T) {
	t.Parallel()
	const narrower = ""
	rows := []struct{ holder, source, written, want string }{
		{"T", "NotStr", "{not: {type: string}}", narrower},
		{"U", "ObjOrInt", "{anyOf: [{type: object}, {type: integer}]}", narrower},
		{"V", "ObjElseInt", "{if: {required: [k]}, then: {type: object}, else: {type: integer}}", diag.ConflictingRedecl},
		{"W", "NotInt", "{not: {type: integer}}", diag.ConflictingRedecl},
		{"X", "IntUnderThree", "{if: {minimum: 3}, then: {type: object}, else: {type: integer}}", diag.DegradedConstruct},
		{"Y", "StrElseInt", "{if: {type: string}, then: {type: string}, else: {type: integer}}", narrower},
		{"Z", "ObjUnlessStr", "{if: {type: string}, then: {type: integer}, else: {type: object}}", diag.ConflictingRedecl},
	}
	schemas := make([]string, 0, 2*len(rows))
	want := make([]string, 0, len(rows))
	for _, row := range rows {
		structure := "{allOf: [{$ref: '#/components/schemas/" + row.source + "'}], properties: {a: {type: string}}}"
		schemas = append(schemas, row.source+": "+row.written,
			row.holder+": {allOf: [{properties: {f: {type: integer}}}, {properties: {f: "+structure+"}}]}")
		if row.want != narrower {
			want = append(want, row.want+" /components/schemas/"+row.holder+"/allOf/0/properties/f")
		}
	}
	inBothAllOfOrders(t, admissionSpec("3.1.0", "", schemas...), func(t *testing.T, spec string) {
		doc, diags := compiledAndValidated(t, spec)
		for _, row := range rows {
			if row.want == narrower {
				assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveInteger), componentMemberOf(t, doc, row.holder, "f").Type.Target, row.holder)
			}
		}
		assert.Equal(t, want, fieldComparisonReports(diags))
	})
}

// TestFoldJudgment_AFieldsCompositionChoosesItsBaseAsAWrittenAllOfDoes holds
// GitHub #1901's reproduction: a member redeclared as two models composes them
// as a written allOf of them does, its Base the one whose source takes part in
// a discriminator hierarchy, though that one lowers to a union holding no
// discriminator, in either order.
func TestFoldJudgment_AFieldsCompositionChoosesItsBaseAsAWrittenAllOfDoes(t *testing.T) {
	t.Parallel()
	spec := admissionSpec("3.1.0", "",
		"A: {type: object, required: [kind], properties: {kind: {type: string}, a: {type: string}}}",
		"B: {type: object, required: [kind], properties: {kind: {type: string}, b: {type: string}}}",
		"S: {type: object, properties: {s: {type: string}}}",
		"T: {type: object, properties: {t: {type: string}}}",
		"URoot: {oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}], discriminator: {propertyName: kind}}",
		"Y: {allOf: [{$ref: '#/components/schemas/URoot'}], oneOf: [{$ref: '#/components/schemas/S'}, {$ref: '#/components/schemas/T'}]}",
		"Other: {type: object, properties: {x: {type: string}}}",
		"Written: {allOf: [{$ref: '#/components/schemas/Other'}, {$ref: '#/components/schemas/Y'}]}",
		"Holder: {allOf: [{type: object, properties: {p: {$ref: '#/components/schemas/Other'}}}, {type: object, properties: {p: {$ref: '#/components/schemas/Y'}}}]}")
	inBothAllOfOrders(t, spec, func(t *testing.T, spec string) {
		doc, _ := compiledAndValidated(t, spec)
		written, ok := doc.Types["type/openapi/components/schemas/Written"].(*ir.Model)
		require.True(t, ok)
		require.NotNil(t, written.Base)
		assert.Equal(t, ir.TypeID("type/openapi/components/schemas/Y"), written.Base.Target)
		minted, ok := doc.Types[componentMemberOf(t, doc, "Holder", "p").Type.Target].(*ir.Model)
		require.True(t, ok, "the member is a model composing both")
		require.NotNil(t, minted.Base, "it chooses a Base as Written does")
		assert.Equal(t, written.Base.Target, minted.Base.Target)
		assert.Equal(t, []ir.TypeRef{{Target: "type/openapi/components/schemas/Other"}}, minted.Mixins)
	})
}

// TestValueAdmission_PassJudgesAPositionByItsTypeAndItsOwnBounds holds pass
// to the value admission reader at a position: the default an int32 range, a
// date's grammar, a step, uniqueItems, an element type or a minimum refuses
// is reported at its property, each judged against the type and the bounds
// written beside it, and the nearest one each admits is not.
func TestValueAdmission_PassJudgesAPositionByItsTypeAndItsOwnBounds(t *testing.T) {
	t.Parallel()
	refused := map[string]string{
		"i32":   "{type: integer, format: int32, default: 3000000000}",
		"step":  "{type: integer, multipleOf: 2, default: 3}",
		"date":  "{type: string, format: date, default: '2020-13-45'}",
		"uniq":  "{type: array, items: {type: integer}, uniqueItems: true, default: [1, 1]}",
		"items": "{type: array, items: {type: integer}, default: [a]}",
		"min":   "{type: integer, minimum: 0, default: -1}",
	}
	admitted := map[string]string{
		"i32":   "{type: integer, format: int32, default: 2147483647}",
		"step":  "{type: integer, multipleOf: 2, default: 4}",
		"date":  "{type: string, format: date, default: '2020-12-31'}",
		"uniq":  "{type: array, items: {type: integer}, uniqueItems: true, default: [1, 2]}",
		"items": "{type: array, items: {type: integer}, default: [1]}",
		"min":   "{type: integer, minimum: 0, default: 0}",
	}
	members := func(properties map[string]string) string {
		written := make([]string, 0, len(properties))
		for _, name := range slices.Sorted(maps.Keys(properties)) {
			written = append(written, name+": "+properties[name])
		}
		return "{type: object, properties: {" + strings.Join(written, ", ") + "}}"
	}
	_, diags := compiledAndValidated(t, admissionSpec("3.1.0", "", "Refused: "+members(refused), "Admitted: "+members(admitted)))
	want := make([]string, 0, len(refused))
	for _, name := range slices.Sorted(maps.Keys(refused)) {
		want = append(want, "/components/schemas/Refused/properties/"+name)
	}
	got := codedPointers(diags, "pass/default-outside-type")
	slices.Sort(got)
	assert.Equal(t, want, got)
}

// TestValueAdmission_ACycleOfUnionsJudgesAlikeWhereverItIsEntered holds the
// union cycle A anyOf [B, C], B anyOf [A, integer], C anyOf [B, string]: a
// default judged through A and through C draws the same answer, and the two
// orders of a union over A and C do too.
func TestValueAdmission_ACycleOfUnionsJudgesAlikeWhereverItIsEntered(t *testing.T) {
	t.Parallel()
	spec := admissionSpec("3.1.0", "",
		"A: {anyOf: [{$ref: '#/components/schemas/B'}, {$ref: '#/components/schemas/C'}]}",
		"B: {anyOf: [{$ref: '#/components/schemas/A'}, {type: integer}]}",
		"C: {anyOf: [{$ref: '#/components/schemas/B'}, {type: string}]}",
		"P: {type: object, properties: {"+strings.Join([]string{
			"viaA: {$ref: '#/components/schemas/A', default: x}",
			"viaC: {$ref: '#/components/schemas/C', default: x}",
			"ac: {anyOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/C'}], default: true}",
			"ca: {anyOf: [{$ref: '#/components/schemas/C'}, {$ref: '#/components/schemas/A'}], default: true}",
		}, ", ")+"}}")
	_, diags := compiledAndValidated(t, spec)
	refused := map[string]bool{}
	for _, diagnostic := range diags {
		if diagnostic.Code == "pass/default-outside-type" {
			refused[strings.TrimPrefix(diagnostic.Provenance.Node, "property/openapi/components/schemas/P/properties/")] = true
		}
	}
	assert.Equal(t, refused["viaA"], refused["viaC"], "entered at A or at C: %v", refused)
	assert.Equal(t, refused["ac"], refused["ca"], "either variant order: %v", refused)
	assert.Empty(t, refused, "each member of a cycle answers unknown, so nothing is refused")
}

// TestFoldJudgment_AHierarchyIsReadInTheDeclarationsOwnDocument holds GitHub
// #1901's shape with the declarations another document writes: whether a
// declaration takes part in a discriminator hierarchy is read where it is
// written, so the field composes as in one document, its Base the union the
// source composes a hierarchy through, in either order of the entries.
func TestFoldJudgment_AHierarchyIsReadInTheDeclarationsOwnDocument(t *testing.T) {
	t.Parallel()
	const other = `openapi: 3.1.0
info: {title: o, version: "1"}
paths: {}
components:
  schemas:
    A: {type: object, required: [kind], properties: {kind: {type: string}, a: {type: string}}}
    B: {type: object, required: [kind], properties: {kind: {type: string}, b: {type: string}}}
    S: {type: object, properties: {s: {type: string}}}
    T: {type: object, properties: {t: {type: string}}}
    URoot: {oneOf: [{$ref: '#/components/schemas/A'}, {$ref: '#/components/schemas/B'}], discriminator: {propertyName: kind}}
    Y: {allOf: [{$ref: '#/components/schemas/URoot'}], oneOf: [{$ref: '#/components/schemas/S'}, {$ref: '#/components/schemas/T'}]}
    Other: {type: object, properties: {x: {type: string}}}
    HOther: {type: object, properties: {p: {$ref: '#/components/schemas/Other'}}}
    HY: {type: object, properties: {p: {$ref: '#/components/schemas/Y'}}}
`
	main := admissionSpec("3.1.0", "",
		"Holder: {allOf: [{$ref: './other.yaml#/components/schemas/HOther'}, {$ref: './other.yaml#/components/schemas/HY'}]}")
	inBothAllOfOrders(t, main, func(t *testing.T, spec string) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "other.yaml"), []byte(other), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "main.yaml"), []byte(spec), 0o600))
		doc, diags := compileDir(t, dir, openapi.Options{})
		openapitest.RequireNoErrorDiags(t, diags)
		minted, ok := doc.Types[componentMemberOf(t, doc, "Holder", "p").Type.Target].(*ir.Model)
		require.True(t, ok, "the member is a model composing both")
		require.NotNil(t, minted.Base, "it chooses a Base as one document does")
		assert.Equal(t, ir.TypeID("type/openapi@other.yaml/components/schemas/Y"), minted.Base.Target)
		assert.Equal(t, []ir.TypeRef{{Target: "type/openapi@other.yaml/components/schemas/Other"}}, minted.Mixins)
	})
}

// TestFoldJudgment_AKeptEntryIsJudgedByTheFoldsSourceFormat holds the fold's
// source format over what the base judged typed: a length kept beside a
// uuid is read by its keyword, a default it admits adopted and one it refuses
// reported and kept, and a kept pattern, which it cannot read, refuses
// nothing, in either order of the entries.
func TestFoldJudgment_AKeptEntryIsJudgedByTheFoldsSourceFormat(t *testing.T) {
	t.Parallel()
	const id = "'00000000-0000-0000-0000-000000000000'"
	field := func(name, kept string) string {
		return name + ": {allOf: [{type: object, properties: {p: {type: string, format: uuid, " + kept + "}}}, " +
			"{type: object, properties: {p: {type: string, format: uuid, default: " + id + "}}}]}"
	}
	spec := admissionSpec("3.1.0", "",
		field("LengthMet", "maxLength: 40"),
		field("LengthBroken", "minLength: 37"),
		field("Pattern", "pattern: '^0'"))
	inBothAllOfOrders(t, spec, func(t *testing.T, spec string) {
		doc, diags := compiledAndValidated(t, spec)
		for name, adopted := range map[string]bool{"LengthMet": true, "LengthBroken": false, "Pattern": true} {
			member := componentMemberOf(t, doc, name, "p")
			assert.Equal(t, adopted, member.Default != nil, "%s: the default is adopted", name)
			assert.Equal(t, map[bool]int{true: 0, false: 1}[adopted],
				infosAt(diags, diag.DegradedConstruct, "/components/schemas/"+name, "admits the default"), "%s: and reported where not", name)
		}
	})
}

// TestFoldJudgment_ADefaultItsFieldsEnumBoundRefusesIsNotAdopted holds the
// fold to the value admission reader on a member another declaration types
// with an enum whose own bound refuses one of its members: the default 2 a
// declaration writes alone is not adopted, and is reported and kept, in
// either order of the entries, so pass finds no default to report.
func TestFoldJudgment_ADefaultItsFieldsEnumBoundRefusesIsNotAdopted(t *testing.T) {
	t.Parallel()
	spec := admissionSpec("3.1.0", "",
		"E: {type: integer, enum: [1, 2], maximum: 1}",
		"X: {allOf: [{properties: {p: {$ref: '#/components/schemas/E'}}}, {properties: {p: {default: 2}}}]}")
	inBothAllOfOrders(t, spec, func(t *testing.T, spec string) {
		doc, diags := compiledAndValidated(t, spec)
		member := componentMemberOf(t, doc, "X", "p")
		assert.Equal(t, ir.TypeID("type/openapi/components/schemas/E"), member.Type.Target)
		assert.Nil(t, member.Default, "the default the enum's bound refuses")
		assert.Equal(t, 1, infosAt(diags, diag.DegradedConstruct, "/components/schemas/X", "admits the default"))
		assert.Empty(t, codedPointers(diags, "pass/default-outside-type"))
	})
}

// TestFoldJudgment_AValueItsOwnTypeRefusesIsNotAdopted holds the fold to the
// value admission reader where a declaration writes a value beside the type
// the field keeps: a default the enum's own bound or a pattern the reader reads
// refuses is not adopted, and is reported and kept, while one only a pattern
// the reader cannot read might refuse is adopted, in either order of the
// entries.
func TestFoldJudgment_AValueItsOwnTypeRefusesIsNotAdopted(t *testing.T) {
	t.Parallel()
	field := func(name, target, value string) string {
		ref := "$ref: '#/components/schemas/" + target + "'"
		return name + ": {allOf: [{properties: {p: {" + ref + ", default: " + value + "}}}, {properties: {p: {" + ref + "}}}]}"
	}
	spec := admissionSpec("3.1.0", "",
		"E: {type: integer, enum: [1, 2], maximum: 1}",
		"S: {type: string, pattern: '^(?=a)'}",
		"P: {type: string, pattern: '^a'}",
		field("Refused", "E", "2"),
		field("PatternRefused", "P", "b"),
		field("Unjudged", "S", "b"))
	inBothAllOfOrders(t, spec, func(t *testing.T, spec string) {
		doc, diags := compiledAndValidated(t, spec)
		refused := componentMemberOf(t, doc, "Refused", "p")
		assert.Nil(t, refused.Default, "the default the enum's bound refuses")
		assert.Equal(t, 1, infosAt(diags, diag.DegradedConstruct, "/components/schemas/Refused", "admits the default"))
		assert.Len(t, refused.Unmodeled, 1, "the declaration writing it is kept")
		patternRefused := componentMemberOf(t, doc, "PatternRefused", "p")
		assert.Nil(t, patternRefused.Default, "the default a pattern the reader reads refuses")
		assert.Equal(t, 1, infosAt(diags, diag.DegradedConstruct, "/components/schemas/PatternRefused", "admits the default"))
		assert.Len(t, patternRefused.Unmodeled, 1, "the declaration writing it is kept")
		unjudged := componentMemberOf(t, doc, "Unjudged", "p")
		assert.Equal(t, &ir.Value{Kind: ir.ValueString, String: "b"}, unjudged.Default, "a default only a pattern might refuse")
		assert.Zero(t, infosAt(diags, diag.DegradedConstruct, "/components/schemas/Unjudged", "admits the default"))
		assert.Empty(t, codedPointers(diags, "pass/default-outside-type"))
	})
}

// TestFoldJudgment_ABroaderDeclarationsOwnBoundJudgesItsValue holds a value a
// declaration broader than the field's type writes to the bound it states on its
// property as to the same bound on its own node, in either order of the entries.
// On the node the bound makes that type the narrower, so the field keeps it; on
// the property the field keeps the other's type. Either way a length or a
// pattern refusing the value keeps it off the field, reported at the
// declaration, and a pattern outside the subset the reader reads does not.
func TestFoldJudgment_ABroaderDeclarationsOwnBoundJudgesItsValue(t *testing.T) {
	t.Parallel()
	field := func(name, valued string) string {
		return name + ": {allOf: [{properties: {p: {$ref: '#/components/schemas/Host'}}}, {properties: {p: {" + valued + ", default: abc}}}]}"
	}
	spec := admissionSpec("3.1.0", "",
		"Host: {type: string, description: a host name}",
		"ShortText: {type: string, maxLength: 2}",
		"PrefixedText: {type: string, pattern: '^x'}",
		"LookaheadText: {type: string, pattern: '^(?=x)'}",
		field("LengthOnNode", "$ref: '#/components/schemas/ShortText'"),
		field("LengthOnProperty", "type: string, maxLength: 2"),
		field("PatternOnNode", "$ref: '#/components/schemas/PrefixedText'"),
		field("PatternOnProperty", "type: string, pattern: '^x'"),
		field("UnreadOnNode", "$ref: '#/components/schemas/LookaheadText'"),
		field("UnreadOnProperty", "type: string, pattern: '^(?=x)'"))
	inBothAllOfOrders(t, spec, func(t *testing.T, spec string) {
		doc, diags := compiledAndValidated(t, spec)
		host := ir.TypeID("type/openapi/components/schemas/Host")
		assert.Equal(t, host, componentMemberOf(t, doc, "LengthOnProperty", "p").Type.Target, "the field keeps the narrower type")
		assert.Equal(t, host, componentMemberOf(t, doc, "PatternOnProperty", "p").Type.Target, "the field keeps the narrower type")
		assert.Equal(t, host, componentMemberOf(t, doc, "UnreadOnProperty", "p").Type.Target, "the field keeps the narrower type")
		for name, taken := range map[string]*ir.Value{
			"LengthOnNode": nil, "LengthOnProperty": nil,
			"PatternOnNode": nil, "PatternOnProperty": nil,
			"UnreadOnNode": {Kind: ir.ValueString, String: "abc"}, "UnreadOnProperty": {Kind: ir.ValueString, String: "abc"},
		} {
			assert.Equal(t, taken, componentMemberOf(t, doc, name, "p").Default, name)
			refusals := 0
			if taken == nil {
				refusals = 1
			}
			assert.Equal(t, refusals, infosAt(diags, diag.DegradedConstruct, "/components/schemas/"+name, "admits the default"), name)
		}
		assert.Empty(t, codedPointers(diags, "pass/default-outside-type"))
	})
}

// TestFoldJudgment_AValueInAUnionIsCountedAcrossItsVariants holds a default
// written beside a union to each variant's own bounds, those a variant writes
// beside its $ref included, counted across the variants, in either order of
// the entries: a oneOf refuses a value two variants admit or none does, and
// takes one exactly one admits while every other refuses it; one a variant's
// pattern leaves unknown is not refused; an anyOf takes a value any variant
// admits.
func TestFoldJudgment_AValueInAUnionIsCountedAcrossItsVariants(t *testing.T) {
	t.Parallel()
	ref := func(target string) string { return "$ref: '#/components/schemas/" + target + "'" }
	field := func(name, union, value string) string {
		return name + ": {allOf: [{properties: {p: {" + ref(union) + ", default: " + value + "}}}, {properties: {p: {" + ref(union) + "}}}]}"
	}
	spec := admissionSpec("3.1.0", "",
		"Text: {type: string, description: text}",
		"One: {oneOf: [{"+ref("Text")+", maxLength: 5}, {"+ref("Text")+", minLength: 3}]}",
		"Any: {anyOf: [{"+ref("Text")+", maxLength: 5}, {"+ref("Text")+", minLength: 3}]}",
		"OnePattern: {oneOf: [{type: string, pattern: '^a'}, {type: integer}]}",
		field("OneTwoAdmit", "One", "abcd"),
		field("OneOneAdmits", "One", "ab"),
		field("AnyTwoAdmit", "Any", "abcd"),
		field("OneNoneAdmits", "OnePattern", "true"),
		field("OneUnknown", "OnePattern", "abc"))
	inBothAllOfOrders(t, spec, func(t *testing.T, spec string) {
		doc, diags := compiledAndValidated(t, spec)
		for name, taken := range map[string]*ir.Value{
			"OneTwoAdmit":   nil,
			"OneOneAdmits":  {Kind: ir.ValueString, String: "ab"},
			"AnyTwoAdmit":   {Kind: ir.ValueString, String: "abcd"},
			"OneNoneAdmits": nil,
			"OneUnknown":    {Kind: ir.ValueString, String: "abc"},
		} {
			assert.Equal(t, taken, componentMemberOf(t, doc, name, "p").Default, name)
			refusals := 0
			if taken == nil {
				refusals = 1
			}
			assert.Equal(t, refusals, infosAt(diags, diag.DegradedConstruct, "/components/schemas/"+name, "admits the default"), name)
		}
	})
}

// componentFindings lists each finding of diags at or below the component name,
// as its severity, code, pointer and message with the component's own pointer
// written as one placeholder, so two components' findings compare.
func componentFindings(diags []ir.Diagnostic, name string) []string {
	component := "/components/schemas/" + name
	var out []string
	for _, diagnostic := range diags {
		at := string(diagnostic.Provenance.Pointer)
		if at != component && !strings.HasPrefix(at, component+"/") {
			continue
		}
		line := fmt.Sprintf("%s %s %s %s", diagnostic.Severity, diagnostic.Code, at, diagnostic.Message)
		named := regexp.MustCompile(regexp.QuoteMeta(component) + `([/:,) ]|$)`)
		out = append(out, named.ReplaceAllString(line, "/components/schemas/<component>$1"))
	}
	slices.Sort(out)
	return out
}

// TestFoldJudgment_ABroaderValueTheReaderCannotJudgeIsAdopted holds a value a
// declaration broader than the field's type writes to a refusal only where the
// value admission reader says no, in either order of the entries: a default a
// lookahead pattern on the narrower node leaves unjudged is adopted, and one
// the node's length refuses is reported and kept.
func TestFoldJudgment_ABroaderValueTheReaderCannotJudgeIsAdopted(t *testing.T) {
	t.Parallel()
	field := func(name, narrower string) string {
		return name + ": {allOf: [{properties: {p: {type: string, default: abc}}}, " +
			"{properties: {p: {$ref: '#/components/schemas/" + narrower + "'}}}]}"
	}
	spec := admissionSpec("3.1.0", "",
		"Lookahead: {type: string, pattern: '^(?=a)', description: starts with a}",
		"Short: {type: string, maxLength: 2, description: two at most}",
		field("Unjudged", "Lookahead"),
		field("Refused", "Short"))
	inBothAllOfOrders(t, spec, func(t *testing.T, spec string) {
		doc, diags := compiledAndValidated(t, spec)
		unjudged := componentMemberOf(t, doc, "Unjudged", "p")
		assert.Equal(t, ir.TypeID("type/openapi/components/schemas/Lookahead"), unjudged.Type.Target, "the narrower type")
		assert.Equal(t, &ir.Value{Kind: ir.ValueString, String: "abc"}, unjudged.Default)
		assert.Zero(t, infosAt(diags, diag.DegradedConstruct, "/components/schemas/Unjudged", "admits the default"))
		refused := componentMemberOf(t, doc, "Refused", "p")
		assert.Equal(t, ir.TypeID("type/openapi/components/schemas/Short"), refused.Type.Target, "the narrower type")
		assert.Nil(t, refused.Default)
		assert.Equal(t, 1, infosAt(diags, diag.DegradedConstruct, "/components/schemas/Refused", "admits the default"))
	})
}

// TestFoldJudgment_ValueSetsSharingNullAloneKeepEachDeclarationOnce holds the
// enum of no member two value sets sharing null alone intersect in: each
// declaration is kept whole under its own key, which a keyword the two keep
// apart writes nothing more under, with one info each.
func TestFoldJudgment_ValueSetsSharingNullAloneKeepEachDeclarationOnce(t *testing.T) {
	t.Parallel()
	spec := admissionSpec("3.1.0", "",
		"F: {allOf: [{type: object, properties: {f: {type: [string, 'null'], enum: [a, null], minimum: 1}}}, "+
			"{type: object, properties: {f: {type: [string, 'null'], enum: [b, null], minimum: 2}}}]}")
	inBothAllOfOrders(t, spec, func(t *testing.T, spec string) {
		doc, diags := compiledAndValidated(t, spec)
		member := componentMemberOf(t, doc, "F", "f")
		enum, ok := doc.Types[member.Type.Target].(*ir.Enum)
		require.True(t, ok, "the intersection is an enum")
		assert.Empty(t, enum.Members)
		assert.ElementsMatch(t, []string{"openapi:allOf/0/properties/f", "openapi:allOf/1/properties/f"}, slices.Collect(maps.Keys(enum.Unmodeled)))
		for key, entry := range enum.Unmodeled {
			assert.Contains(t, string(entry.Value), `"enum"`, "%s keeps the declaration whole", key)
		}
		for _, diagnostic := range diags {
			assert.False(t, strings.HasPrefix(diagnostic.Message, `field "f": the other declarations write `), diagnostic.Message)
		}
	})
}
