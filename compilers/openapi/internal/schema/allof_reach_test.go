// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// nestedAllOf is schema wrapped in depth allOfs of one entry each.
func nestedAllOf(schema string, depth int) string {
	for range depth {
		schema = "{allOf: [" + schema + "]}"
	}
	return schema
}

// keptWithoutRefs is what typeDef keeps, as key, reason and value, with each
// kept $ref taken out: a key of its own, or a member of an entry kept whole.
func keptWithoutRefs(t *testing.T, typeDef ir.TypeDef) []string {
	t.Helper()
	require.NotNil(t, typeDef)
	var out []string
	for key, entry := range typeDef.Common().Unmodeled {
		if strings.HasPrefix(key, "openapi:$ref") {
			continue
		}
		value := entry.Value
		var members map[string]jsontext.Value
		if json.Unmarshal(value, &members) == nil && members["$ref"] != nil {
			delete(members, "$ref")
			raw, err := json.Marshal(members, json.Deterministic(true))
			require.NoError(t, err)
			value = raw
		}
		out = append(out, key+" "+string(entry.Reason)+" "+string(value))
	}
	slices.Sort(out)
	return out
}

// findingSites is each of diags as its severity, code and pointer, sorted.
func findingSites(diags []ir.Diagnostic) []string {
	out := make([]string, 0, len(diags))
	for _, diagnostic := range diags {
		out = append(out, string(diagnostic.Severity)+" "+diagnostic.Code+" "+string(diagnostic.Provenance.Pointer))
	}
	slices.Sort(out)
	return out
}

// withoutCode is diags but those carrying code.
func withoutCode(diags []ir.Diagnostic, code string) []ir.Diagnostic {
	return slices.DeleteFunc(slices.Clone(diags), func(diagnostic ir.Diagnostic) bool { return diagnostic.Code == code })
}

// TestAllOf_ARefToATypeListHoldingNoObjectSharingNullIsTheNull holds a $ref
// entry landing on a type list that names no object, beside an object entry
// the two share null alone with: the position is the null type, as
// `{type: 'null'}` is, the $ref kept verbatim with the info saying why, and no
// node takes one of the list's variants as its base.
func TestAllOf_ARefToATypeListHoldingNoObjectSharingNullIsTheNull(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    SIN: {type: [string, integer, 'null']}
    P: {allOf: [{$ref: '#/components/schemas/SIN'}, {type: [object, 'null'], properties: {a: {type: string}}}]}
`))

	openapitest.RequireNoErrorDiags(t, diags)
	kept := openapitest.RequireEntry(t, typeByName(doc, "P").Common().Unmodeled, "openapi:$ref", "the $ref is kept")
	assert.Equal(t, ir.ReasonDegradedLowering, kept.Reason)
	assert.JSONEq(t, `"#/components/schemas/SIN"`, string(kept.Value))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/P/allOf/0"),
		"admit null alone together")
	_, isEnum := typeByName(doc, "P").(*ir.Enum)
	assert.True(t, isEnum, "the null type: got %T", typeByName(doc, "P"))
	for id, typeDef := range doc.Types {
		if model, isModel := typeDef.(*ir.Model); isModel && model.Base != nil {
			assert.NotContains(t, string(model.Base.Target), "components/schemas/SIN", "%s composes a variant of the list", id)
		}
	}
}

// TestAllOf_ARefToATypeListHoldingNoObjectBesideAUnionIsKept holds the same
// entries beside a union, whose rules weigh the null they share: the list has
// no object variant to compose, so the $ref is kept verbatim with the info
// saying why, and no node takes one of the list's variants as its base.
func TestAllOf_ARefToATypeListHoldingNoObjectBesideAUnionIsKept(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    SIN: {type: [string, integer, 'null']}
    P:
      allOf: [{$ref: '#/components/schemas/SIN'}, {type: [object, 'null'], properties: {a: {type: string}}}]
      anyOf: [{required: [a]}, {required: [b]}]
`))

	openapitest.RequireNoErrorDiags(t, diags)
	kept := openapitest.RequireEntry(t, typeByName(doc, "P").Common().Unmodeled, "openapi:$ref", "the $ref is kept")
	assert.JSONEq(t, `"#/components/schemas/SIN"`, string(kept.Value))
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/P/allOf/0"),
		"not an object alone")
	for id, typeDef := range doc.Types {
		if model, isModel := typeDef.(*ir.Model); isModel && model.Base != nil {
			assert.NotContains(t, string(model.Base.Target), "components/schemas/SIN", "%s composes a variant of the list", id)
		}
	}
}

// TestAllOf_ACappedEntryNotAnObjectNamesItsUnflattenedAllOf holds an entry
// nested past the flattening depth that declares a string beside the closed
// composition a `false` entry leaves: its warning that it is no object also
// says that its own allOf, nested past the depth, was not flattened.
func TestAllOf_ACappedEntryNotAnObjectNamesItsUnflattenedAllOf(t *testing.T) {
	t.Parallel()
	capped := nestedAllOf("{type: string, allOf: [{$ref: '#/components/schemas/A'}]}", 32)
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    A: {type: object, properties: {a: {type: string}}}
    Capped: {allOf: [false, `+capped+`]}
`))

	openapitest.RequireNoErrorDiags(t, diags)
	require.NotNil(t, typeByName(doc, "Capped"))
	var said []string
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.UnsatisfiableSchema && strings.Contains(diagnostic.Message, "declares a type that is not an object") {
			said = append(said, diagnostic.Message)
		}
	}
	require.Len(t, said, 1, "%+v", diags)
	assert.Contains(t, said[0], ", and its own allOf, nested past the flattening depth of 32, was not flattened")
}

// TestUnion_APairReadPastTheCapsDrawsNoDisjointReport holds a oneOf beside an
// anyOf whose branches share a kind and no value: read within the caps the
// pair draws the warning that no instance satisfies it, and read past them,
// three hundred branches wide, it decides nothing and draws none, as a read a
// bound cuts draws no disjoint report.
func TestUnion_APairReadPastTheCapsDrawsNoDisjointReport(t *testing.T) {
	t.Parallel()
	var targets strings.Builder
	refs := make([]string, 0, 300)
	for i := range 300 {
		targets.WriteString("    S" + strconv.Itoa(i) + ": {type: string, enum: [s" + strconv.Itoa(i) + "]}\n")
		refs = append(refs, "{$ref: '#/components/schemas/S"+strconv.Itoa(i)+"'}")
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", targets.String()+
		"    Wide: {oneOf: ["+strings.Join(refs, ", ")+"], anyOf: [{type: string, enum: [zz]}]}\n"+
		"    Narrow: {oneOf: ["+strings.Join(refs[:3], ", ")+"], anyOf: [{type: string, enum: [zz]}]}\n"))

	openapitest.RequireNoErrorDiags(t, diags)
	assert.Len(t, diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/Narrow"), 1, "the control reads the pair")
	assert.Empty(t, diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/Wide"), "a cut read decides nothing")
	union := openapitest.RequireKind[*ir.Union](t, typeByName(doc, "Wide"), "got")
	assert.Len(t, union.Variants, 300)
	assert.Contains(t, union.Unmodeled, "openapi:anyOf")
}

// TestAllOf_TwoValueSetsInACutReadChooseNeither holds an allOf whose conjuncts
// pass the choice's bound, two of them inline value sets: no one value set
// is chosen, so the position is what the kinds name, a string, keeping each
// conjunct saying more verbatim, with the one info naming the bound.
func TestAllOf_TwoValueSetsInACutReadChooseNeither(t *testing.T) {
	t.Parallel()
	entries := strings.Repeat("{type: string, minLength: 1}, ", 65) + "{enum: [a]}, {enum: [a, b]}"
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    M: {allOf: ["+entries+"]}\n"))

	openapitest.RequireNoErrorDiags(t, diags)
	scalar := openapitest.RequireKind[*ir.Scalar](t, typeByName(doc, "M"), "got")
	require.NotNil(t, scalar.Base)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), scalar.Base.Target)
	assert.Len(t, scalar.Unmodeled, 67, "each conjunct is kept")
	assert.Contains(t, scalar.Unmodeled, "openapi:allOf/65")
	assert.Contains(t, scalar.Unmodeled, "openapi:allOf/66")
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/M"),
		"passed the 64 conjuncts one choice compares")
}

// TestAllOf_ACutReadNamingAnObjectAndAStringIsTheirUnion holds an allOf whose
// conjuncts pass the choice's bound, each naming an object or a string: the
// kinds are no object alone, so the position is what they name, the union of
// the two, keeping each conjunct verbatim, with the one info naming the bound.
func TestAllOf_ACutReadNamingAnObjectAndAStringIsTheirUnion(t *testing.T) {
	t.Parallel()
	entries := strings.TrimSuffix(strings.Repeat("{type: [object, string], minLength: 1}, ", 65), ", ")
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    U: {allOf: ["+entries+"]}\n"))

	openapitest.RequireNoErrorDiags(t, diags)
	union := openapitest.RequireKind[*ir.Union](t, typeByName(doc, "U"), "got")
	kinds := make([]ir.TypeKind, 0, len(union.Variants))
	for _, variant := range union.Variants {
		kinds = append(kinds, doc.Types[variant.Type.Target].Kind())
	}
	assert.ElementsMatch(t, []ir.TypeKind{ir.KindModel, ir.KindPrimitive}, kinds, "an object and a string")
	assert.Len(t, union.Unmodeled, 65, "each conjunct is kept")
	assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/U"),
		"passed the 64 conjuncts one choice compares")
}

// TestUnreachableBranch_ARestCutShortDecidesNothing holds an object rest
// beside a oneOf one of whose branches is a string, and an allOf nested past
// the flattening depth: the rest's read is cut short, so it decides nothing,
// and the string branch, though no object, is not reported as admitting nothing.
func TestUnreachableBranch_ARestCutShortDecidesNothing(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    W1: {type: object, properties: {a: {type: string}}, oneOf: [{type: string}, {type: object}], allOf: ["+
			nestedAllOf("{type: object}", 33)+"]}\n"))

	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, openapitest.PointersOf(diags, diag.UnsatisfiableSchema), "nothing is reported dead")
	_, ok := typeByName(doc, "W1").(*ir.Union)
	assert.True(t, ok, "got %T", typeByName(doc, "W1"))
}

// TestAllOf_ARefWithNotesOverABottomIsItsAlias holds a $ref with a description
// beside it whose target admits nothing: one reference with notes is the
// reference whatever its target admits, so the position is the alias of the
// target, which alone reports that it is empty.
func TestAllOf_ARefWithNotesOverABottomIsItsAlias(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    T: {type: string}
    C: {allOf: [{$ref: '#/components/schemas/T'}, {type: integer}]}
    U: {$ref: '#/components/schemas/C', description: d}
`))

	openapitest.RequireNoErrorDiags(t, diags)
	scalar := openapitest.RequireKind[*ir.Scalar](t, typeByName(doc, "U"), "the alias")
	require.NotNil(t, scalar.Base)
	assert.Equal(t, componentID("C"), scalar.Base.Target)
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/C"}, openapitest.PointersOf(diags, diag.UnsatisfiableSchema),
		"the target alone reports that it is empty")
}

// TestAllOf_AChoicePastTheMemberBoundChoosesTheValueSet holds an entry whose
// value set holds more members than the choice compares, beside a string:
// the read is cut, and the value set, chosen by its keyword before any read,
// is the node, a string Enum of every member keeping the entry's integer type,
// each member drawing its own finding.
func TestAllOf_AChoicePastTheMemberBoundChoosesTheValueSet(t *testing.T) {
	t.Parallel()
	members := make([]string, 0, 2100)
	for i := range 2100 {
		members = append(members, "s"+strconv.Itoa(i))
	}
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
		"    B1: {allOf: [{type: integer, enum: ["+strings.Join(members, ", ")+"]}, {type: string}]}\n"))

	openapitest.RequireNoErrorDiags(t, diags)
	enum := openapitest.RequireKind[*ir.Enum](t, typeByName(doc, "B1"), "got")
	assert.Len(t, enum.Members, 2100)
	assert.Equal(t, ir.PrimitiveString, enum.ValueType)
	assert.Equal(t, []string{"openapi:type"}, unmodeledKeys(enum.Unmodeled))
	assert.Len(t, openapitest.PointersOf(diags, diag.UnsatisfiableSchema), 2100, "each member draws its finding")
}

// TestAllOf_RefValueSetsSharingNoMemberAreTheClosedEmptyEnum holds two $ref
// entries whose targets are string value sets sharing no member: the closed
// empty Enum of strings, keeping each $ref, which names its set, under
// its own key, and the one warning that no instance satisfies the schema, no
// entry reporting the set it names, as the flat twin's sets draw nothing
// beside its warning.
func TestAllOf_RefValueSetsSharingNoMemberAreTheClosedEmptyEnum(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    EA: {enum: [a, c]}
    EB: {enum: [b, d]}
    R: {allOf: [{$ref: '#/components/schemas/EA'}, {$ref: '#/components/schemas/EB'}]}
`))

	openapitest.RequireNoErrorDiags(t, diags)
	assert.Empty(t, openapitest.PointersOf(diags, diag.DegradedConstruct), "no entry reports its set: %+v", diags)
	assert.Equal(t, []jsontext.Pointer{"/components/schemas/R"}, openapitest.PointersOf(diags, diag.UnsatisfiableSchema))
	enum := openapitest.RequireKind[*ir.Enum](t, typeByName(doc, "R"), "the closed empty enum")
	assert.Empty(t, enum.Members)
	assert.True(t, enum.Closed)
	assert.Equal(t, ir.PrimitiveString, enum.ValueType)
	assert.Equal(t, []string{"openapi:$ref/0", "openapi:$ref/1"}, unmodeledKeys(enum.Unmodeled), "each set is kept")
}

// TestAllOf_AnEntryValueSetNoReadingConvertsIsReported holds an inline entry
// whose value set holds a value no JSON holds beside a string: the set is no
// conjunct of the reading, so the position is the string. An entry with no
// cause to be kept whole keeps keyword by keyword, so the value set, which
// reaches the IR in no form, is refused at its keyword, where it is written.
func TestAllOf_AnEntryValueSetNoReadingConvertsIsReported(t *testing.T) {
	t.Parallel()
	for name, entry := range map[string]string{"enum": "{enum: [.nan]}", "const": "{const: .nan}"} {
		at := "/components/schemas/Q/allOf/0/" + name
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Q: {allOf: ["+entry+", {type: string}]}\n"))
		scalar := openapitest.RequireKind[*ir.Scalar](t, typeByName(doc, "Q"), "%s", name)
		require.NotNil(t, scalar.Base, name)
		assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), scalar.Base.Target, name)
		assert.Equal(t, []jsontext.Pointer{jsontext.Pointer(at)}, openapitest.PointersOf(diags, diag.UnpreservableConstruct),
			"%s: the value no JSON holds is refused at its keyword: %+v", name, diags)
		assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.UnpreservableConstruct, ir.SeverityError, at), "openapi:"+name, name)
	}
}

// TestAllOf_TwoRefsWrittenAlikeAreOneConjunct holds an allOf writing one $ref
// twice beside a bound: the two read alike, so the position is the use of
// the target holding the bound, keeping nothing and reporting nothing.
func TestAllOf_TwoRefsWrittenAlikeAreOneConjunct(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Str: {type: string}
    T1: {allOf: [{$ref: '#/components/schemas/Str'}, {$ref: '#/components/schemas/Str'}, {maxLength: 3}]}
`))

	assert.Empty(t, diags)
	scalar := openapitest.RequireKind[*ir.Scalar](t, typeByName(doc, "T1"), "got")
	require.NotNil(t, scalar.Base)
	assert.Equal(t, componentID("Str"), scalar.Base.Target)
	assert.Equal(t, &ir.Constraints{MaxLength: new(int64(3))}, scalar.Constraints)
	assert.Empty(t, scalar.Unmodeled)
}

// TestAllOf_TiedRefsChooseTheLeastEntryTextInEitherOrder holds two $ref entries
// writing one reference text that their $ids resolve to two alike schemas:
// each lies within as many conjuncts, so the tie goes to the least text of the
// entry, the one under .../a/, in either order the entries are written.
func TestAllOf_TiedRefsChooseTheLeastEntryTextInEitherOrder(t *testing.T) {
	t.Parallel()
	const (
		underA = "{$id: 'https://ex.test/a/', $ref: n.json}"
		underB = "{$id: 'https://ex.test/b/', $ref: n.json}"
	)
	for _, entries := range []string{underA + ", " + underB, underB + ", " + underA} {
		doc := parseClean(t, openapitest.ComponentSpecVer("3.1.0", `    A: {$id: 'https://ex.test/a/n.json', type: string, maxLength: 5}
    B: {$id: 'https://ex.test/b/n.json', type: string, maxLength: 5}
    T: {allOf: [`+entries+`, {maxLength: 9}]}
`))
		scalar := openapitest.RequireKind[*ir.Scalar](t, typeByName(doc, "T"), "%s", entries)
		require.NotNil(t, scalar.Base, entries)
		assert.Equal(t, componentID("A"), scalar.Base.Target, "the least entry text wins, written %s", entries)
	}
}

// TestAllOf_AGhostRefEntryKeepingAKeyLowersAsWithoutIt holds an allOf entry
// writing a $ref that names nothing beside a key the position keeps: the
// position lowers as the same schema without the $ref, which is kept, and the
// unresolved reference is the one report added. Where another conjunct writes
// the key otherwise, the entry is kept whole, saying that its $ref names
// nothing.
func TestAllOf_AGhostRefEntryKeepingAKeyLowersAsWithoutIt(t *testing.T) {
	t.Parallel()
	const ghost = "$ref: '#/components/schemas/Ghost', "
	for name, schema := range map[string]string{
		"the key kept apart": "{allOf: [{" + ghost + "$recursiveAnchor: true}, {type: object, properties: {b: {type: string}}}]}",
		"the entry kept whole": "{allOf: [{" + ghost + "$recursiveAnchor: true}, " +
			"{type: object, $recursiveAnchor: false, properties: {b: {type: string}}}]}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Y: "+schema+"\n"))
			equivalent, equivalentDiags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", "    Y: "+strings.Replace(schema, ghost, "", 1)+"\n"))
			assert.Equal(t, keptWithoutRefs(t, typeByName(equivalent, "Y")), keptWithoutRefs(t, typeByName(doc, "Y")))
			assert.Equal(t, typeByName(equivalent, "Y").Kind(), typeByName(doc, "Y").Kind())
			assert.Equal(t, findingSites(equivalentDiags), findingSites(withoutCode(diags, diag.UnresolvedRef)), "no other report")
			assert.Len(t, withCode(diags, diag.UnresolvedRef), 1)
			if strings.Contains(schema, "$recursiveAnchor: false") {
				assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/Y/allOf/0"),
					"this allOf entry's $ref names nothing")
			}
		})
	}
}

// TestMembers_AModelOverAModelInAnotherDocumentReadsThroughIt holds a model
// composing a model another document declares, the composition a $dynamicRef
// there expands to, beside a schema redeclaring that composition's member: the
// redeclaration is read against the member the model leads to, settled, and
// its report names the type that member settled to, as its $ref twin's does.
func TestMembers_AModelOverAModelInAnotherDocumentReadsThroughIt(t *testing.T) {
	t.Parallel()
	doc, diags, _ := compileFiles(t, map[string]string{"other.yaml": openapitest.ComponentSpec(`    Base: {type: object, properties: {children: {type: array, items: {type: string}}, b: {type: integer}}}
    Tree:
      $dynamicAnchor: node
      allOf:
        - {$ref: '#/components/schemas/Base'}
        - {type: object, properties: {children: {type: array, maxItems: 3}, b: {type: integer, minimum: 1}}}
    Leaf: {$dynamicRef: "#node"}
`)}, openapitest.ComponentSpecVer("3.1.0", `    Leaf: {$ref: "./other.yaml#/components/schemas/Leaf"}
    Sub: {allOf: [{$ref: "./other.yaml#/components/schemas/Leaf"}, {type: object, properties: {children: {type: string}, b: {type: integer, maximum: 9}}}]}
`), openapi.Options{AllowExternalRefs: true})

	openapitest.RequireNoErrorDiags(t, diags)
	require.NotNil(t, typeByName(doc, "Leaf"))
	redeclared := withCode(diags, diag.DegradedConstruct)
	require.Len(t, redeclared, 1, "the redeclared member is read through the alias: %+v", diags)
	assert.Contains(t, redeclared[0].Message, "/components/schemas/Tree/allOf/1/allOf/properties/children give types string and a list "+
		"that the merge cannot show to share a value or to share none")
}

// TestMembers_AModelOverAnAliasSettlesAfterTheModelItNames holds a model
// composing the nullable alias a lone allOf of a model admitting null lowers
// to, beside a schema redeclaring that model's member: the model the alias
// names settles first, whatever the names sort as, so the redeclaration is
// read against its settled member and reported once, naming the type that
// member settled to, minted at the fold's key, and no reading of the alias's
// chain is left behind for the alias to be reported rewritten.
func TestMembers_AModelOverAnAliasSettlesAfterTheModelItNames(t *testing.T) {
	t.Parallel()
	for _, composer := range []string{"Alpha", "Zulu"} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", `    Root:
      type: [object, "null"]
      properties: {children: {type: array, items: {type: string}}}
    Zed:
      type: [object, "null"]
      allOf: [{$ref: '#/components/schemas/Root'}]
      properties: {children: {type: array, maxItems: 3}}
    Wrap: {allOf: [{$ref: '#/components/schemas/Zed'}]}
    `+composer+`:
      allOf:
        - $ref: '#/components/schemas/Wrap'
        - {type: object, properties: {children: {type: string}}}
`))
		openapitest.RequireNoErrorDiags(t, diags)
		assert.Empty(t, withCode(diags, compilerkit.AliasBaseRewritten), composer)
		alias := openapitest.RequireKind[*ir.Scalar](t, typeByName(doc, "Wrap"),
			"%s: the lone allOf lowers to an alias", composer)
		require.NotNil(t, alias.Base, composer)
		assert.Equal(t, typeByName(doc, "Zed").Common().ID, alias.Base.Target, composer)
		redeclared := withCode(diags, diag.DegradedConstruct)
		require.Len(t, redeclared, 1, "%s: %+v", composer, diags)
		assert.Equal(t, jsontext.Pointer("/components/schemas/Zed/allOf/properties/children"), redeclared[0].Provenance.Pointer, composer)
		assert.Equal(t, `field "children" of /components/schemas/`+
			composer+": /components/schemas/"+composer+"/allOf/1/properties/children and "+
			"/components/schemas/Zed/allOf/properties/children give types string and a list that the merge cannot show to share a value "+
			"or to share none; chose the type /components/schemas/"+composer+"/allOf/1/properties/children gives; "+
			"/components/schemas/Zed/allOf/properties/children stays declared on its model", redeclared[0].Message, composer)
	}
}

// TestAllOf_AnUnconvertedConstBesideKindsSharingNoneIsTheBottom holds a const
// no reading converts beside an allOf whose kinds share none: the const is no
// conjunct of the reading, so the position is the bottom, a closed Model with
// no member keeping each entry, the const reported where it is written as at
// the base, for an enum alike.
func TestAllOf_AnUnconvertedConstBesideKindsSharingNoneIsTheBottom(t *testing.T) {
	t.Parallel()
	for _, keyword := range []string{"const: .nan", "enum: [.nan]"} {
		doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0",
			"    K: {"+keyword+", allOf: [{type: integer}, {type: boolean}]}\n"))
		model := openapitest.RequireKind[*ir.Model](t, typeByName(doc, "K"), "%s: the bottom", keyword)
		assert.Empty(t, model.Properties, keyword)
		assert.Equal(t, ir.AdditionalClosed, model.AdditionalPropertiesMode, keyword)
		assert.Equal(t, []string{"openapi:allOf/0", "openapi:allOf/1"}, unmodeledKeys(model.Unmodeled), keyword)
		name, _, _ := strings.Cut(keyword, ":")
		at := "/components/schemas/K/" + name
		assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnpreservableConstruct, at), "%s: %+v", keyword, diags)
		assert.Len(t, diagsAtPointer(diags, diag.UnsatisfiableSchema, "/components/schemas/K"), 1, keyword)
	}
}
