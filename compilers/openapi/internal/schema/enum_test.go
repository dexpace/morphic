// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

func TestEnum_StringClosed(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    E:
      type: string
      enum: [a, b]
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	enum, ok := doc.Types[componentID("E")].(*ir.Enum)
	require.True(t, ok, "E should be an enum")
	assert.True(t, enum.Closed, "JSON Schema enum is closed")
	assert.Equal(t, ir.PrimitiveString, enum.ValueType)
	require.Len(t, enum.Members, 2)
	assert.Equal(t, "a", enum.Members[0].Name.Source)
	assert.Equal(t, ir.Value{Kind: ir.ValueString, String: "a"}, enum.Members[0].Value)
	assert.Equal(t, "b", enum.Members[1].Name.Source)
}

// TestEnum_NullMemberNormalizesToNullable pins
// docs/ir/type-graph.md#type-references for the canonical spelling of a
// nullable enum: on a schema that admits null in its own right, the `null`
// member is stripped and carried by the enclosing reference's Nullable bit,
// leaving a closed Enum of the scalar members (GitHub #44).
//
// The leading-null rows are not duplicates of the trailing-null ones: member
// kinds were reconciled against the member at index 0, so a leading `null`
// fixed a kind no scalar member could match. The rows differ only in where the
// null sits.
func TestEnum_NullMemberNormalizesToNullable(t *testing.T) {
	t.Parallel()
	const enumID = ir.TypeID("type/anonymous/components/schemas/S/properties/p")
	stringMembers := []ir.Value{
		{Kind: ir.ValueString, String: "red"},
		{Kind: ir.ValueString, String: "green"},
	}
	numberMembers := []ir.Value{
		{Kind: ir.ValueNumber, Number: ir.DecimalLiteral("1")},
		{Kind: ir.ValueNumber, Number: ir.DecimalLiteral("2")},
	}
	cases := []struct {
		name, version, schema string
		wantValueType         ir.PrimitiveKind
		wantMembers           []ir.Value
	}{
		{
			name:          "3.1 type array, trailing null",
			version:       "3.1.0",
			schema:        `{type: [string, "null"], enum: [red, green, null]}`,
			wantValueType: ir.PrimitiveString,
			wantMembers:   stringMembers,
		},
		{
			name:          "3.1 type array, leading null",
			version:       "3.1.0",
			schema:        `{type: [string, "null"], enum: [null, red, green]}`,
			wantValueType: ir.PrimitiveString,
			wantMembers:   stringMembers,
		},
		{
			name:          "3.0 nullable keyword, trailing null",
			version:       "3.0.3",
			schema:        `{type: string, nullable: true, enum: [red, green, null]}`,
			wantValueType: ir.PrimitiveString,
			wantMembers:   stringMembers,
		},
		{
			// No type keyword to read a value type from, so the Enum's ValueType
			// comes from the members that were kept — never from the null that a
			// leading position would otherwise have classified the set by.
			name:          "3.0 nullable keyword with no type, leading null",
			version:       "3.0.3",
			schema:        `{nullable: true, enum: [null, 1, 2]}`,
			wantValueType: ir.PrimitiveNumber,
			wantMembers:   numberMembers,
		},
		{
			// A bare enum: nothing beside the members says whether null is in the
			// value space, so the members say it themselves and the set normalizes
			// exactly as its type-array spelling does. It used to keep the whole
			// enum on the union-of-literals fallback (GitHub #265).
			name:          "bare enum, trailing null",
			version:       "3.1.0",
			schema:        `{enum: [red, green, null]}`,
			wantValueType: ir.PrimitiveString,
			wantMembers:   stringMembers,
		},
		{
			name:          "bare enum, leading null",
			version:       "3.1.0",
			schema:        `{enum: [null, 1, 2]}`,
			wantValueType: ir.PrimitiveNumber,
			wantMembers:   numberMembers,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, enumPropertySpec(testCase.version, testCase.schema))
			openapitest.RequireNoErrorDiags(t, diags)
			assert.False(t, openapitest.HasDiag(diags, diag.DegradedConstruct),
				"a normalized nullable enum is not a degradation; got %+v", diags)

			model, ok := doc.Types[componentID("S")].(*ir.Model)
			require.True(t, ok, "S is a model")
			require.Len(t, model.Properties, 1)
			assert.True(t, model.Properties[0].Type.Nullable,
				"the stripped null member is carried by the property's reference")
			assert.Equal(t, enumID, model.Properties[0].Type.Target)

			enum, ok := doc.Types[enumID].(*ir.Enum)
			require.True(t, ok, "the property lowers to an Enum, not a union of literals")
			assert.True(t, enum.Closed, "a JSON Schema enum stays closed")
			assert.Equal(t, testCase.wantValueType, enum.ValueType)

			got := make([]ir.Value, 0, len(enum.Members))
			for _, member := range enum.Members {
				assert.NotEmpty(t, member.Name.Source, "every kept member is named")
				got = append(got, member.Value)
			}
			if diff := cmp.Diff(testCase.wantMembers, got); diff != "" {
				t.Errorf("enum members (-want +got):\n%s", diff)
			}
		})
	}
}

// TestEnum_NullIsNeverAMember pins docs/compilers/openapi.md#enum-const for a
// `null` entry beside members an Enum cannot hold, or beside none: the null is
// no variant and no member, but the reference's Nullable bit, as the `oneOf`
// spelling of the same set lowers (GitHub #618). Where a keyword beside the enum
// excludes null, the entry admits nothing: it is dropped with a warning at it,
// and the reference stays non-nullable.
//
// Each position of the null is a row, since a reading by index could keep one
// and not another, and a repeated null leaves the union exclusive.
func TestEnum_NullIsNeverAMember(t *testing.T) {
	t.Parallel()
	one := ir.Value{Kind: ir.ValueNumber, Number: ir.DecimalLiteral("1")}
	a := ir.Value{Kind: ir.ValueString, String: "a"}
	cases := []struct {
		name, version, schema string
		wantVariants          []ir.Value // nil: an Enum, of wantMembers
		wantMembers           []ir.Value
		wantNullable          bool
		wantDropped           string // the pointer, under the property, of the null reported as admitting nothing
	}{
		{name: "heterogeneous, null last", version: "3.1.0", schema: `{type: [integer, string, "null"], enum: [1, a, null]}`,
			wantVariants: []ir.Value{one, a}, wantNullable: true},
		{name: "heterogeneous, null first", version: "3.1.0", schema: `{enum: [null, 1, a]}`,
			wantVariants: []ir.Value{one, a}, wantNullable: true},
		{name: "heterogeneous, null between", version: "3.0.3", schema: `{enum: [1, null, a]}`,
			wantVariants: []ir.Value{one, a}, wantNullable: true},
		{name: "heterogeneous, null repeated", version: "3.1.0", schema: `{enum: [1, null, a, null]}`,
			wantVariants: []ir.Value{one, a}, wantNullable: true},
		{name: "heterogeneous, a type excludes null", version: "3.1.0", schema: `{type: [integer, string], enum: [1, a, null]}`,
			wantVariants: []ir.Value{one, a}, wantDropped: "/enum/2"},
		{name: "one kind, a type excludes null", version: "3.1.0", schema: `{type: string, enum: [a, null]}`,
			wantMembers: []ir.Value{a}, wantDropped: "/enum/1"},
		{name: "one kind, 3.0 with no nullable", version: "3.0.3", schema: `{type: string, enum: [a, null]}`,
			wantMembers: []ir.Value{a}, wantDropped: "/enum/1"},
		{name: "null alone, 3.0 nullable object", version: "3.0.3", schema: `{type: object, enum: [null], nullable: true}`,
			wantMembers: []ir.Value{}, wantNullable: true},
		{name: "null alone, 3.1 type array", version: "3.1.0", schema: `{type: [object, "null"], enum: [null]}`,
			wantMembers: []ir.Value{}, wantNullable: true},
		{name: "null alone, no type", version: "3.1.0", schema: `{enum: [null, null]}`,
			wantMembers: []ir.Value{}, wantNullable: true},
		{name: "null alone, a type excludes it", version: "3.1.0", schema: `{type: object, enum: [null]}`,
			wantMembers: []ir.Value{}, wantDropped: "/enum/0"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, enumPropertySpec(testCase.version, testCase.schema))
			openapitest.RequireNoErrorDiags(t, diags)
			const at = "/components/schemas/S/properties/p"

			owner, ok := doc.Types[componentID("S")].(*ir.Model)
			require.True(t, ok, "S is a model")
			require.Len(t, owner.Properties, 1)
			assert.Equal(t, testCase.wantNullable, owner.Properties[0].Type.Nullable,
				"the reference alone says whether the position admits null")

			got, isUnion := enumValuesAt(t, doc, ir.TypeID("type/anonymous"+at))
			assert.Equal(t, testCase.wantVariants != nil, isUnion, "an Enum unless the non-null members are of several kinds")
			want := testCase.wantMembers
			if testCase.wantVariants != nil {
				want = testCase.wantVariants
			}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("no member or variant holds the null (-want +got):\n%s", diff)
			}
			assert.Equal(t, isUnion, openapitest.HasDiagAt(diags, diag.DegradedConstruct, ir.SeverityInfo),
				"only a union reports its kind; got %+v", diags)

			var wantDropped []jsontext.Pointer
			if testCase.wantDropped != "" {
				wantDropped = []jsontext.Pointer{jsontext.Pointer(at + testCase.wantDropped)}
			}
			assert.Equal(t, wantDropped, unsatisfiableWarnings(diags),
				"a null the schema excludes is reported at itself, and only it")
		})
	}
}

// TestEnum_NullAgreesWithTheOneOfSpelling holds the two spellings of one value
// set, an enum and a oneOf of consts and null, to one reading: a union of the
// same values whose reference alone admits null (GitHub #618).
func TestEnum_NullAgreesWithTheOneOfSpelling(t *testing.T) {
	t.Parallel()
	read := func(body string) ([]ir.Value, bool) {
		doc, diags := schema.LowerSpec(t, enumPropertySpec("3.1.0", body))
		openapitest.RequireNoErrorDiags(t, diags)
		owner, ok := doc.Types[componentID("S")].(*ir.Model)
		require.True(t, ok)
		got, isUnion := enumValuesAt(t, doc, owner.Properties[0].Type.Target)
		require.True(t, isUnion, "%s lowers to a union", body)
		return got, owner.Properties[0].Type.Nullable
	}
	enumValues, enumNull := read(`{enum: [1, x, null]}`)
	oneOfValues, oneOfNull := read(`{oneOf: [{const: 1}, {const: x}, {type: "null"}]}`)
	if diff := cmp.Diff(oneOfValues, enumValues); diff != "" {
		t.Errorf("the two spellings hold different values (-oneOf +enum):\n%s", diff)
	}
	assert.True(t, enumNull, "the null is the reference's")
	assert.Equal(t, oneOfNull, enumNull)
}

// TestConst_NullLowersAsAnEnumOfNullAlone holds `const: null` to the node
// `enum: [null]` lowers to beside the same keywords: a closed Enum with no
// member, typed alike, behind a reference that alone says whether the position
// admits null, and the same warning where a keyword beside it excludes null. No
// Literal holds a null (docs/ir/containers.md#literals). A union branch of
// either is the union's null (TestNullBranch_EverySpellingLowersAlike).
func TestConst_NullLowersAsAnEnumOfNullAlone(t *testing.T) {
	t.Parallel()
	read := func(t *testing.T, body string) (*ir.Enum, bool, []jsontext.Pointer) {
		t.Helper()
		doc, diags := schema.LowerSpec(t, enumPropertySpec("3.1.0", body))
		openapitest.RequireNoErrorDiags(t, diags)
		for id, typeDef := range doc.Types {
			lit, isLit := typeDef.(*ir.Literal)
			assert.False(t, isLit && lit.Value.Kind == ir.ValueNull, "%s is a Literal of null", id)
		}
		owner, ok := doc.Types[componentID("S")].(*ir.Model)
		require.True(t, ok)
		ref := owner.Properties[0].Type
		enum, ok := doc.Types[ref.Target].(*ir.Enum)
		require.True(t, ok, "%s lowers to an Enum, got %T", body, doc.Types[ref.Target])
		return enum, ref.Nullable, unsatisfiableWarnings(diags)
	}
	for _, testCase := range []struct {
		name, beside string
		nullable     bool
	}{
		{name: "alone", nullable: true},
		{name: "a null type", beside: `type: "null", `, nullable: true},
		{name: "a nullable string", beside: `type: [string, "null"], `, nullable: true},
		{name: "a string excluding null", beside: `type: string, `},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			body := func(set string) string { return "{" + testCase.beside + set + "}" }
			got, gotNull, gotWarned := read(t, body("const: null"))
			want, wantNull, wantWarned := read(t, body("enum: [null]"))
			assert.Empty(t, got.Members, "no member holds the null")
			assert.True(t, got.Closed)
			assert.Empty(t, got.Unmodeled, "the const and a type beside it are read, so nothing is kept verbatim")
			assert.Equal(t, want.ValueType, got.ValueType, "typed as the enum spelling is")
			assert.Equal(t, testCase.nullable, gotNull, "the reference alone admits the null")
			assert.Equal(t, wantNull, gotNull)
			assert.Len(t, gotWarned, len(wantWarned), "warned where the enum spelling is")
			for _, at := range gotWarned {
				assert.True(t, strings.HasSuffix(string(at), "/const"), "the warning is at the const, got %s", at)
			}
			assert.Equal(t, !testCase.nullable, len(gotWarned) == 1, "a null the type excludes is reported")
		})
	}
}

// enumValuesAt returns the values the enum lowered at id holds: an Enum's
// members, or the values of a Union's Literal variants, and whether it is the
// Union.
func enumValuesAt(t *testing.T, doc *ir.Document, id ir.TypeID) ([]ir.Value, bool) {
	t.Helper()
	got := []ir.Value{}
	td := doc.Types[id]
	switch n := td.(type) {
	case *ir.Enum:
		for _, enumMember := range n.Members {
			got = append(got, enumMember.Value)
		}
		return got, false
	case *ir.Union:
		for _, variant := range n.Variants {
			lit, ok := doc.Types[variant.Type.Target].(*ir.Literal)
			require.True(t, ok, "every variant is a hoisted Literal")
			got = append(got, lit.Value)
		}
		assert.True(t, n.Exclusive, "no two variants hold one value")
		return got, true
	case *ir.Primitive, *ir.Scalar, *ir.Model, *ir.List, *ir.Map, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	require.Failf(t, "the enum lowers to an Enum or a Union", "got %T", td)
	return nil, false
}

// unsatisfiableWarnings returns the pointers of diags' openapi/unsatisfiable-schema
// warnings, in order.
func unsatisfiableWarnings(diags []ir.Diagnostic) []jsontext.Pointer {
	var out []jsontext.Pointer
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.UnsatisfiableSchema && diagnostic.Severity == ir.SeverityWarning {
			out = append(out, diagnostic.Provenance.Pointer)
		}
	}
	return out
}

// TestEnum_EmptyMemberListMatchesNoValue pins what `enum: []` lowers to. It is
// legal JSON Schema and matches no instance, so the position it is written at
// accepts nothing: a closed Enum with no member, reported once (GitHub #278).
//
// The rows are the positions the keyword can sit at, since what the position
// admits otherwise depends on its siblings: a type keyword, a property set, a
// composition, a nullable type array. The last row is the control: a populated
// enum must lower as before, so a fix reaching every enum rather than the empty
// one fails here.
func TestEnum_EmptyMemberListMatchesNoValue(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, schema  string
		wantValueType ir.PrimitiveKind
		wantMembers   int
		wantEmpty     bool
		wantKept      string
	}{
		{
			name:          "bare",
			schema:        `    S: {enum: []}`,
			wantValueType: ir.PrimitiveAny,
			wantEmpty:     true,
		},
		{
			name:          "beside a type keyword",
			schema:        `    S: {type: string, enum: []}`,
			wantValueType: ir.PrimitiveString,
			wantEmpty:     true,
		},
		{
			name: "beside a property set",
			schema: `    S:
      type: object
      properties: {x: {type: string}}
      enum: []`,
			wantValueType: ir.PrimitiveAny,
			wantEmpty:     true,
			wantKept:      "openapi:properties",
		},
		{
			name: "beside an allOf",
			schema: `    Base: {type: object, properties: {x: {type: string}}}
    S:
      allOf: [{$ref: '#/components/schemas/Base'}]
      enum: []`,
			wantValueType: ir.PrimitiveAny,
			wantEmpty:     true,
		},
		{
			name:          "beside a nullable type array",
			schema:        `    S: {type: [string, "null"], enum: []}`,
			wantValueType: ir.PrimitiveString,
			wantEmpty:     true,
		},
		{
			name:          "a populated enum is untouched",
			schema:        `    S: {type: string, enum: [red, green]}`,
			wantValueType: ir.PrimitiveString,
			wantMembers:   2,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(testCase.schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)

			enum, ok := typeByName(doc, "S").(*ir.Enum)
			require.True(t, ok, "the enum keyword lowers to an Enum, got %T", typeByName(doc, "S"))
			assert.True(t, enum.Closed, "an enum admits its members and nothing else")
			assert.Len(t, enum.Members, testCase.wantMembers, "the member list is the declared one")
			assert.Equal(t, testCase.wantValueType, enum.ValueType)

			want := 0
			if testCase.wantEmpty {
				want = 1
			}
			assert.Equal(t, want, openapitest.CountDiagsAt(diags, diag.EmptyEnum, ir.SeverityWarning),
				"a value space with no member is reported once; got %+v", diags)

			if testCase.wantKept == "" {
				return
			}
			assert.Contains(t, enum.Unmodeled, testCase.wantKept,
				"the keyword the dispatch passed over stays beside the enum")
		})
	}
}

// TestEnum_EmptyMemberListIsAUnionSibling pins the same keyword at the one
// position that reads it through a different predicate. A oneOf/anyOf can be
// the whole type only when nothing structural is written beside it, and an
// empty enum is a value set like any other, so the union conjoins with a set
// holding no member and lowering the union alone would state the opposite of
// the source.
//
// It is a second case rather than a second row because siblingKeywordTable and
// the dispatch (declaresFamily) test the keyword themselves, through
// enumWritten, and a union beside it is classified by them before lower() runs.
func TestEnum_EmptyMemberListIsAUnionSibling(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    S:
      enum: []
      oneOf: [{type: string}, {type: integer}]
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	enum, ok := typeByName(doc, "S").(*ir.Enum)
	require.True(t, ok, "the empty value set is the shape the position lowers to, got %T",
		typeByName(doc, "S"))
	assert.Empty(t, enum.Members)
	assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.EmptyEnum, ir.SeverityWarning),
		"reported once here too; got %+v", diags)
	assert.Contains(t, enum.Unmodeled, "openapi:oneOf",
		"the union the enum cannot carry stays beside it rather than replacing it")
}

func TestConst_BecomesLiteral(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    K:
      const: "fixed"
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	literal, ok := doc.Types[componentID("K")].(*ir.Literal)
	require.True(t, ok, "K should be a literal")
	assert.Equal(t, ir.Value{Kind: ir.ValueString, String: "fixed"}, literal.Value)
}

func TestHoistLiteral_UnconvertibleConstBecomesAny(t *testing.T) {
	t.Parallel()
	// A custom tag is structurally unconvertible (no scalarValue case resolves
	// it), forcing hoistLiteral's fallback. Before the fix this silently
	// produced a Literal asserting the value is null, which the spec never said.
	spec := openapitest.ComponentSpec("    K:\n      const: !foo bar\n")
	doc, diags := schema.LowerSpec(t, spec)
	irAny, ok := doc.Types[componentID("K")].(*ir.Any)
	require.True(t, ok, "an unconvertible const hoists the schemaless top type at its own pointer")
	assert.Equal(t, ir.KindAny, irAny.Kind())
	for _, typeDef := range doc.Types {
		_, isLiteral := typeDef.(*ir.Literal)
		assert.False(t, isLiteral, "no Literal is produced anywhere; nothing lies about the value being null")
	}
	require.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.DegradedConstruct, ir.SeverityWarning),
		"exactly one warning fires for the unconvertible value")
	diagnostic, ok := openapitest.FirstDegradedWarning(diags)
	require.True(t, ok)
	assert.Equal(t, jsontext.Pointer("/components/schemas/K"), diagnostic.Provenance.Pointer)
}

func TestEnumAsUnion_UnconvertibleMemberBecomesAny(t *testing.T) {
	t.Parallel()
	// The convertible member ("ok") must still hoist a real Literal; only the
	// genuinely unconvertible member ("!foo bar") falls back to the top type.
	spec := openapitest.ComponentSpec("    M:\n      enum: [ok, !foo bar]\n")
	doc, diags := schema.LowerSpec(t, spec)
	union, ok := doc.Types[componentID("M")].(*ir.Union)
	require.True(t, ok, "heterogeneous enum still lowers to a union of literals")
	require.Len(t, union.Variants, 2)

	member0, ok := doc.Types[union.Variants[0].Type.Target].(*ir.Literal)
	require.True(t, ok, "the convertible member still hoists a Literal")
	assert.Equal(t, ir.Value{Kind: ir.ValueString, String: "ok"}, member0.Value)

	firstMember, ok := doc.Types[union.Variants[1].Type.Target].(*ir.Any)
	require.True(t, ok, "the unconvertible member hoists the schemaless top type, not a lying null Literal")
	assert.Equal(t, ir.KindAny, firstMember.Kind())

	require.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.DegradedConstruct, ir.SeverityWarning),
		"exactly one warning for the unconvertible member, distinct from the heterogeneous-enum info diagnostic")
	diagnostic, ok := openapitest.FirstDegradedWarning(diags)
	require.True(t, ok)
	assert.Equal(t, jsontext.Pointer("/components/schemas/M/enum/1"), diagnostic.Provenance.Pointer)
}

func TestEnum_UnquotedDatesStayClosedEnum(t *testing.T) {
	t.Parallel()
	// The exact issue repro: YAML 1.1 resolves an unquoted date to !!timestamp.
	// Before the fix, scalarValue had no case for it, so both enum members failed
	// to convert, enumMembers bailed to enumAsUnion, and the union fallback turned
	// every member into a null literal — the actual dates never survived. One
	// diagnostic sits beside that, not about a date: the component-level default
	// is kept as an unread keyword (it binds a use of the type, so the type node
	// has no field for it; see TestProperty_UnquotedDateDefaultPreserved for the
	// default path).
	spec := openapitest.ComponentSpec(`    D:
      type: string
      format: date
      default: 2021-01-01
      enum: [2021-01-01, 2022-02-02]
`)
	doc, diags := schema.LowerSpec(t, spec)
	require.Len(t, diags, 1, "the dates convert cleanly: no diagnostic is about a member")
	assert.Equal(t, jsontext.Pointer("/components/schemas/D/default"), diags[0].Provenance.Pointer)
	enum, ok := doc.Types[componentID("D")].(*ir.Enum)
	require.True(t, ok, "D stays a closed Enum, never degrades to a Union of literals")
	assert.True(t, enum.Closed)
	assert.Equal(t, ir.PrimitiveDate, enum.ValueType)
	require.Len(t, enum.Members, 2)
	assert.Equal(t, ir.Value{Kind: ir.ValueString, String: "2021-01-01"}, enum.Members[0].Value)
	assert.Equal(t, ir.Value{Kind: ir.ValueString, String: "2022-02-02"}, enum.Members[1].Value)
}

// TestEnum_ValueTypeReadsTheFormatItsMembersFit holds an Enum's ValueType to the
// table scalars read (GitHub #607), and the format to one home: the ValueType
// that took it, or else Unmodeled with a report. A format the members do not fit
// is not taken, since no target could back the enum with it.
func TestEnum_ValueTypeReadsTheFormatItsMembersFit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		schema string
		want   ir.PrimitiveKind
		kept   bool
	}{
		{"a sized integer", `{type: integer, format: int64, enum: [1, 2]}`, ir.PrimitiveInt64, false},
		{"a date", `{type: string, format: date, enum: ["2020-01-01"]}`, ir.PrimitiveDate, false},
		{"a width under number", `{type: number, format: int32, enum: [1]}`, ir.PrimitiveInt32, false},
		{"a float that rounds", `{type: number, format: float, enum: [0.1]}`, ir.PrimitiveFloat32, false},
		{"a nullable type", `{type: [integer, "null"], format: int64, enum: [1, null]}`, ir.PrimitiveInt64, false},
		{"no members to fit", `{type: integer, format: int64, enum: []}`, ir.PrimitiveInt64, false},
		{"a format the table lacks", `{type: string, format: email, enum: [a@b.c]}`, ir.PrimitiveString, true},
		{"byte, read before the table", `{type: string, format: byte, enum: [YWJj]}`, ir.PrimitiveString, true},
		{"a pairing the table lacks", `{type: integer, format: float, enum: [1]}`, ir.PrimitiveInteger, true},
		{"binary, which no member's value is", `{type: string, format: binary, enum: [abc]}`, ir.PrimitiveString, true},
		{"a member past the width", `{type: integer, format: int8, enum: [1, 1000]}`, ir.PrimitiveInteger, true},
		{"a fraction under a width", `{type: number, format: int32, enum: [1.5]}`, ir.PrimitiveNumber, true},
		{"a member no date", `{type: string, format: date, enum: [soon]}`, ir.PrimitiveString, true},
		{"no declared type", `{format: int64, enum: [1, 2]}`, ir.PrimitiveNumber, true},
		{"several declared types", `{type: [integer, string], format: int64, enum: [1, 2]}`, ir.PrimitiveNumber, true},
		{"no format", `{type: integer, enum: [1, 2]}`, ir.PrimitiveInteger, false},
		{"a redaction", `{type: string, format: password, enum: [a]}`, ir.PrimitiveString, false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec("    E: "+testCase.schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			enum, ok := doc.Types[componentID("E")].(*ir.Enum)
			require.True(t, ok)
			assert.Equal(t, testCase.want, enum.ValueType)
			_, kept := enum.Unmodeled["openapi:format"]
			assert.Equal(t, testCase.kept, kept)
			assert.Equal(t, testCase.kept, openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/E"),
				"the format is reported exactly where it is kept: %+v", diags)
		})
	}
}

// TestEnum_AMemberNoTypeAdmitsIsReportedAndKept pins
// docs/compilers/openapi.md#enum-const for a member the declared type rejects:
// JSON Schema conjoins the two, so no instance matches it, which is a warning at
// the member (GitHub #619). The members lower as written, and the Enum's
// ValueType is theirs, never a type they are not values of, which is kept
// unread, verbatim, instead. A YAML !!binary is a string's text to the type and
// bytes to the ValueType, a format of string (GitHub #1453).
func TestEnum_AMemberNoTypeAdmitsIsReportedAndKept(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		schema   string
		want     ir.PrimitiveKind // "" for a union of literals
		rejected []string         // the entries reported, under the schema
	}{
		{"strings under integer", `{type: integer, enum: [a, b]}`, ir.PrimitiveString, []string{"/enum/0", "/enum/1"}},
		{"numbers under string", `{type: string, enum: [1, 2]}`, ir.PrimitiveNumber, []string{"/enum/0", "/enum/1"}},
		{"binary under string", `{type: string, enum: [!!binary aGk=]}`, ir.PrimitiveBytes, nil},
		{"binary beside a string", `{type: string, enum: [a, !!binary aGk=]}`, "", nil},
		{"binary under integer", `{type: integer, enum: [!!binary aGk=]}`, ir.PrimitiveBytes, []string{"/enum/0"}},
		{"a fraction and a string under integer", `{type: integer, enum: [1, 2, three, 4.5]}`, "",
			[]string{"/enum/2", "/enum/3"}},
		{"a type array", `{type: [string, integer], enum: [a, 1, true]}`, "", []string{"/enum/2"}},
		{"an object under string", `{type: string, enum: [a, {b: 1}]}`, "", []string{"/enum/1"}},
		{"an integer written with a point", `{type: integer, enum: [1.0, 2]}`, ir.PrimitiveInteger, nil},
		{"binary with no type", `{enum: [!!binary aGk=, !!binary aG8=]}`, ir.PrimitiveBytes, nil},
		{"members of their type", `{type: number, enum: [1, 2.5]}`, ir.PrimitiveNumber, nil},
		{"a string under a nullable integer", `{type: [integer, "null"], enum: [a, null]}`, ir.PrimitiveString,
			[]string{"/enum/0"}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec("    E: "+testCase.schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			const at = "/components/schemas/E"
			var want []jsontext.Pointer
			for _, r := range testCase.rejected {
				want = append(want, jsontext.Pointer(at+r))
			}
			assert.Equal(t, want, unsatisfiableWarnings(diags), "each member no type admits, and only it")

			enum, isEnum := doc.Types[componentID("E")].(*ir.Enum)
			assert.Equal(t, testCase.want != "", isEnum, "got %T", doc.Types[componentID("E")])
			if isEnum {
				assert.Equal(t, testCase.want, enum.ValueType, "the members' primitive")
				_, kept := enum.Unmodeled["openapi:type"]
				assert.Equal(t, testCase.rejected != nil, kept, "a type the members are not values of stays verbatim")
			}
			if isEnum && testCase.rejected != nil {
				assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, at),
					"lowered to an enum whose members are not all values of its declared type,", "the keeping says why")
			}
		})
	}
}

// TestEnum_ATypeOfNullAloneDecidesOverItsMembers pins
// docs/compilers/openapi.md#null-alone for an enum beside a type of null
// alone: the type decides, so the position is the closed Enum with no member,
// each member it excludes reported at itself, and the enum, not the type, is
// kept verbatim, as no node holds what it lists.
func TestEnum_ATypeOfNullAloneDecidesOverItsMembers(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		schema   string
		rejected []string
	}{
		"a string under null alone": {`{type: "null", enum: [a, null]}`, []string{"/enum/0"}},
		"numbers under a null list": {`{type: ["null"], enum: [1, 2]}`, []string{"/enum/0", "/enum/1"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec("    E: "+testCase.schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			var want []jsontext.Pointer
			for _, r := range testCase.rejected {
				want = append(want, jsontext.Pointer("/components/schemas/E"+r))
			}
			assert.Equal(t, want, unsatisfiableWarnings(diags), "each member the type excludes, and only it")
			enum, isEnum := doc.Types[componentID("E")].(*ir.Enum)
			require.True(t, isEnum, "got %T", doc.Types[componentID("E")])
			assert.Empty(t, enum.Members)
			assert.True(t, enum.Closed)
			assert.Contains(t, enum.Unmodeled, "openapi:enum")
			assert.Equal(t, ir.ReasonDegradedLowering, enum.Unmodeled["openapi:enum"].Reason)
			assert.NotContains(t, enum.Unmodeled, "openapi:type", "the type is read")
		})
	}
}

// TestEnum_ReportsWhyAFormatStayedVerbatim holds the report to the cause that
// fired. An Enum's ValueType is a home for what the table pairs, so a format the
// members do not fit says so, and only one with no pairing has no home at all.
func TestEnum_ReportsWhyAFormatStayedVerbatim(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		schema string
		want   string
	}{
		{"past a width", `{type: integer, format: int8, enum: [1, 1000]}`, "an enum whose members are not all values of int8,"},
		{"no date", `{type: string, format: date, enum: [soon]}`, "an enum whose members are not all values of date,"},
		{"binary", `{type: string, format: binary, enum: [abc]}`, "an enum whose members are not all values of bytes,"},
		{"a format the table lacks", `{type: string, format: email, enum: [a@b.c]}`, `a node of kind "enum",`},
		{"a pairing the table lacks", `{type: integer, format: float, enum: [1]}`, `a node of kind "enum",`},
		{"no declared type", `{format: int64, enum: [1, 2]}`, `a node of kind "enum",`},
		{"a fit beside a homeless keyword", `{type: integer, format: int8, enum: [1], maxItems: 2}`, `a node of kind "enum",`},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			_, diags := schema.LowerSpec(t, openapitest.ComponentSpec("    E: "+testCase.schema+"\n"))
			assert.Contains(t, openapitest.DiagMessageAt(t, diags, diag.DegradedConstruct, ir.SeverityInfo, "/components/schemas/E"),
				"lowered to "+testCase.want+" which has no home for")
		})
	}
}

// TestEnum_NarrowsARedeclaredPrimitiveInEitherOrder holds the allOf judge's reading
// of ValueType: a field redeclared as an enum whose format the members fit narrows
// the primitive it restates, whichever entry declares it. With the format left
// verbatim the two orders kept different declarations.
func TestEnum_NarrowsARedeclaredPrimitiveInEitherOrder(t *testing.T) {
	t.Parallel()
	const (
		enum  = `{type: object, properties: {f: {type: integer, format: int8, enum: [1]}}}`
		plain = `{type: object, properties: {f: {type: integer, format: int64}}}`
	)
	for name, entries := range map[string]string{"enum first": enum + ", " + plain, "enum last": plain + ", " + enum} {
		doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec("    M: {allOf: ["+entries+"]}\n"))
		assert.Empty(t, diags, name)
		model, ok := doc.Types[componentID("M")].(*ir.Model)
		require.True(t, ok, name)
		require.Len(t, model.Properties, 1, name)
		enum, ok := doc.Types[model.Properties[0].Type.Target].(*ir.Enum)
		require.True(t, ok, name)
		assert.Equal(t, ir.PrimitiveInt8, enum.ValueType, name)
	}
}

// TestEnumAsUnion_ExclusiveWhereNoInstanceMatchesTwoEntries holds the union an
// enum lowers to to what Exclusive states: a repeated entry matches an instance
// twice, and so does the top type an unconvertible entry lowers to.
func TestEnumAsUnion_ExclusiveWhereNoInstanceMatchesTwoEntries(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		schema string
		want   bool
	}{
		{"distinct entries", `{enum: [1, "a"]}`, true},
		{"a repeated entry", `{enum: [1, "a", 1]}`, false},
		{"one value spelled two ways", `{enum: [1, "a", 1.0]}`, false},
		{"a repeated composite", `{enum: [[1], "a", [1.0]]}`, false},
		{"an unconvertible entry", `{enum: [1, !foo bar]}`, false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, _ := schema.LowerSpec(t, openapitest.ComponentSpec("    E: "+testCase.schema+"\n"))
			union, ok := doc.Types[componentID("E")].(*ir.Union)
			require.True(t, ok)
			assert.Equal(t, testCase.want, union.Exclusive)
		})
	}
}

func TestEnum_ValueTypeVariants(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    EInt: {type: integer, enum: [1, 2]}
    ENum: {type: number, enum: [1.5, 2.5]}
    EBool: {type: boolean, enum: [true, false]}
    ENoTypeBool: {enum: [true, false]}
    ENoTypeNum: {enum: [1, 2]}
    ENoTypeStr: {enum: [a, b]}
    EBytes: {enum: [!!binary aGk=, !!binary Ynll]}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	want := map[string]ir.PrimitiveKind{
		"EInt": ir.PrimitiveInteger, "ENum": ir.PrimitiveNumber, "EBool": ir.PrimitiveBool,
		"ENoTypeBool": ir.PrimitiveBool, "ENoTypeNum": ir.PrimitiveNumber,
		"ENoTypeStr": ir.PrimitiveString, "EBytes": ir.PrimitiveBytes,
	}
	for name, primitive := range want {
		enum, ok := typeByName(doc, name).(*ir.Enum)
		require.True(t, ok, "%s is an enum", name)
		assert.Equal(t, primitive, enum.ValueType, "%s value type", name)
	}
}

// TestEnum_ByteMembersAreNamedAndTyped pins the pair of defects an undeclared
// ValueKind produced: a !!binary member is a ValueBytes, which the old
// classification described as a string and gave no text form at all, so every
// byte member of an enum arrived with an empty source name — two members, one
// name, no diagnostic.
func TestEnum_ByteMembersAreNamedAndTyped(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec("    EBytes: {enum: [!!binary aGk=, !!binary Ynll]}\n")
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)

	enum, ok := typeByName(doc, "EBytes").(*ir.Enum)
	require.True(t, ok, "a homogeneous byte enum stays an enum")
	assert.Equal(t, ir.PrimitiveBytes, enum.ValueType, "byte members declare the byte primitive, not string")
	require.Len(t, enum.Members, 2)
	assert.Equal(t, "aGk=", enum.Members[0].Name.Source, "a byte member is named by its base64 text")
	assert.Equal(t, "Ynll", enum.Members[1].Name.Source)
	assert.NotEqual(t, enum.Members[0].Name.Source, enum.Members[1].Name.Source,
		"distinct byte members must not collapse onto one name")
	assert.NotEmpty(t, enum.Members[0].Name.Canonical, "a named member has canonical words")
}

func TestEnum_HeterogeneousBecomesUnionWithBadValue(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec("    Mixed:\n      enum: [active, .inf]\n")
	doc, diags := schema.LowerSpec(t, spec)
	union, ok := typeByName(doc, "Mixed").(*ir.Union)
	require.True(t, ok, "heterogeneous enum lowers to a union of literals")
	assert.Len(t, union.Variants, 2)
	assert.True(t, openapitest.HasDiagAt(diags, diag.DegradedConstruct, ir.SeverityInfo),
		"heterogeneous-enum info diagnostic")
	assert.True(t, openapitest.HasDiagAt(diags, diag.DegradedConstruct, ir.SeverityWarning),
		"unconvertible literal value warning")
}

func TestEnum_NonScalarAndMidListMismatch(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    ObjEnum:
      enum:
        - {a: 1}
        - {b: 2}
    MidMismatch:
      enum: [alpha, beta, 3]
`)
	doc, diags := schema.LowerSpec(t, spec)
	require.NotNil(t, doc)
	_, objIsUnion := typeByName(doc, "ObjEnum").(*ir.Union)
	assert.True(t, objIsUnion, "object-valued enum degrades to a union")
	_, midIsUnion := typeByName(doc, "MidMismatch").(*ir.Union)
	assert.True(t, midIsUnion, "kind change mid-list degrades to a union")
	_ = diags
}

func TestEnumMemberIDs_SharedCanonicalNameStillDistinct(t *testing.T) {
	t.Parallel()
	doc, _ := schema.LowerSpec(t, openapitest.ComponentSpec(`    E:
      type: string
      enum: [a-b, a_b, "A B"]
`))
	members := enumOf(t, doc, componentID("E"))
	require.Len(t, members, 3)
	assert.Equal(t, members[0].Name.Canonical, members[1].Name.Canonical, "the names render from the same words")
	assert.Equal(t, members[0].Name.Canonical, members[2].Name.Canonical)
	assert.Equal(t, []string{"string:a-b", "string:a_b", "string:A B"}, memberKeys(members))
}

func TestEnumMemberIDs_SignedNumbersAreThreeIDs(t *testing.T) {
	t.Parallel()
	doc, _ := schema.LowerSpec(t, openapitest.ComponentSpec(`    N:
      type: integer
      enum: [-1, 1, 0]
`))
	assert.Equal(t, []string{"number:-1e0", "number:1e0", "number:0"}, memberKeys(enumOf(t, doc, componentID("N"))))
}

// TestEnumMemberIDs_OneNumberSpelledTwiceIsARepeat holds a number's key to its
// value: 10, 10.0 and 1e1 are one number, so the second and third are repeats,
// each keeping the spelling it was written with.
func TestEnumMemberIDs_OneNumberSpelledTwiceIsARepeat(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    N:
      type: number
      enum: [10, 10.0, 1e1, 100]
`))
	members := enumOf(t, doc, componentID("N"))
	assert.Equal(t, []string{"number:1e1", "number:1e1/2", "number:1e1/3", "number:1e2"}, memberKeys(members))
	spelled := make([]ir.DecimalLiteral, 0, len(members))
	for _, enumMember := range members {
		spelled = append(spelled, enumMember.Value.Number)
	}
	assert.Equal(t, []ir.DecimalLiteral{"10", "10.0", "1e1", "100"}, spelled, "the value is kept as written")
	assert.Equal(t, 2, openapitest.CountDiagsAt(diags, diag.DuplicateEnumValue, ir.SeverityWarning))
}

// TestEnumMemberIDs_ANumberPastABinaryFloatIsANumber holds a literal no binary
// float scales to as the number it is: 1e2000000000 and 10e1999999999 are one
// value, so they key as numbers, the second a repeat of the first, and not as
// the strings YAML leaves a literal past float64 as.
func TestEnumMemberIDs_ANumberPastABinaryFloatIsANumber(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    N:
      type: number
      enum: [1e2000000000, 10e1999999999]
`))
	assert.Equal(t, []string{"number:1e2000000000", "number:1e2000000000/2"}, memberKeys(enumOf(t, doc, componentID("N"))))
	assert.Equal(t, 1, openapitest.CountDiagsAt(diags, diag.DuplicateEnumValue, ir.SeverityWarning))
}

func TestEnumMemberIDs_NamesThatCanonicalizeToNothingStillGetIDs(t *testing.T) {
	t.Parallel()
	doc, _ := schema.LowerSpec(t, openapitest.ComponentSpec(`    E:
      type: string
      enum: ["", "-", "!"]
`))
	members := enumOf(t, doc, componentID("E"))
	require.Len(t, members, 3)
	for _, enumMember := range members {
		assert.Empty(t, enumMember.Name.Canonical, "%q has no words", enumMember.Name.Source)
	}
	assert.Equal(t, []string{"string:", "string:-", "string:!"}, memberKeys(members))
}

func TestEnumMemberIDs_StringAndNumberOfEqualTextDiffer(t *testing.T) {
	t.Parallel()
	doc, _ := schema.LowerSpec(t, openapitest.ComponentSpec(`    S:
      type: string
      enum: ["1"]
    N:
      type: integer
      enum: [1]
    B:
      type: string
      enum: ["true"]
    T:
      type: boolean
      enum: [true]
`))
	keys := map[string]bool{}
	for _, name := range []string{"S", "N", "B", "T"} {
		keys[memberKeys(enumOf(t, doc, componentID(name)))[0]] = true
	}
	assert.Equal(t, map[string]bool{"string:1": true, "number:1e0": true, "string:true": true, "bool:true": true}, keys)
}

func TestEnumMemberIDs_ReorderKeepsTheIDSet(t *testing.T) {
	t.Parallel()
	byValue := func(order string) map[string]ir.EnumMemberID {
		doc, _ := schema.LowerSpec(t, openapitest.ComponentSpec(`    E:
      type: string
      enum: `+order+"\n"))
		out := map[string]ir.EnumMemberID{}
		for _, enumMember := range enumOf(t, doc, componentID("E")) {
			out[enumMember.Value.String] = enumMember.ID
		}
		return out
	}
	assert.Equal(t, byValue("[x, y, z]"), byValue("[z, x, y]"), "reordering renames no member")
}

func TestEnumMemberIDs_RepeatedValueIsKeptSuffixedAndWarned(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    E:
      type: string
      enum: [a, b, a, a]
`))
	assert.Equal(t, []string{"string:a", "string:b", "string:a/2", "string:a/3"}, memberKeys(enumOf(t, doc, componentID("E"))))

	var at []string
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.DuplicateEnumValue {
			assert.Equal(t, ir.SeverityWarning, diagnostic.Severity)
			at = append(at, string(diagnostic.Provenance.Pointer))
		}
	}
	assert.Equal(t, []string{"/components/schemas/E/enum/2", "/components/schemas/E/enum/3"}, at)
	message := openapitest.DiagMessageAt(t, diags, diag.DuplicateEnumValue, ir.SeverityWarning, "/components/schemas/E/enum/3")
	assert.Contains(t, message, "the entry at index 0;", "the third a repeats the first, not the second")
}

// TestEnumMemberIDs_RepeatIsReportedAtItsSourceIndex covers a nullable enum,
// whose null is not a member: the pointer a repeat is reported at, and the index
// it names, are positions in the enum as written, not in the member list.
func TestEnumMemberIDs_RepeatIsReportedAtItsSourceIndex(t *testing.T) {
	t.Parallel()
	doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    E:
      type: [string, "null"]
      enum: [null, a, b, a]
`))
	assert.Equal(t, []string{"string:a", "string:b", "string:a/2"}, memberKeys(enumOf(t, doc, componentID("E"))))
	message := openapitest.DiagMessageAt(t, diags, diag.DuplicateEnumValue, ir.SeverityWarning, "/components/schemas/E/enum/3")
	assert.Contains(t, message, "the entry at index 1;")
}

// TestEnumRepeats_AreReportedWhateverTheSetLowersTo pins the report to the list
// as written: a repeat is reported where the set degrades to a union, numbers
// compare by value there too, and a repeated null is reported where a nullable
// enum keeps no null member. A list or an object compares as an instance does:
// by its elements' values, an object regardless of member order.
func TestEnumRepeats_AreReportedWhateverTheSetLowersTo(t *testing.T) {
	t.Parallel()
	_, diags := schema.LowerSpec(t, openapitest.ComponentSpec(`    Mixed: {enum: [a, 1, a, 1.0]}
    Nullable: {type: [string, "null"], enum: [a, null, null]}
    Nulls: {enum: [null, null]}
    Lists: {enum: [[1, 2], [2, 1], [1, 2.0]]}
    Objects: {enum: [{x: 1, y: [a]}, {y: [a], x: 1.0}, {x: 1}, {x: "1"}]}
`))
	var at []string
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.DuplicateEnumValue {
			assert.Equal(t, ir.SeverityWarning, diagnostic.Severity)
			at = append(at, string(diagnostic.Provenance.Pointer))
		}
	}
	assert.ElementsMatch(t, []string{
		"/components/schemas/Mixed/enum/2", "/components/schemas/Mixed/enum/3",
		"/components/schemas/Nullable/enum/2", "/components/schemas/Nulls/enum/1",
		"/components/schemas/Lists/enum/2", "/components/schemas/Objects/enum/1",
	}, at)
	message := openapitest.DiagMessageAt(t, diags, diag.DuplicateEnumValue, ir.SeverityWarning, "/components/schemas/Mixed/enum/3")
	assert.Contains(t, message, "the entry at index 1;", "1.0 repeats 1, not the a between them")
}

func TestEnumMemberIDs_AreScopedToTheirEnum(t *testing.T) {
	t.Parallel()
	doc, _ := schema.LowerSpec(t, openapitest.ComponentSpec(`    A:
      type: string
      enum: [x]
    B:
      type: string
      enum: [x]
    Holder:
      type: object
      properties:
        p: {type: string, enum: [x]}
`))
	a := enumOf(t, doc, componentID("A"))[0].ID
	b := enumOf(t, doc, componentID("B"))[0].ID
	inline := enumOf(t, doc, "type/anonymous/components/schemas/Holder/properties/p")[0].ID
	assert.Equal(t, ir.EnumMemberID("enum-member/openapi/components/schemas/A/string:x"), a)
	assert.Equal(t, ir.EnumMemberID("enum-member/openapi/components/schemas/B/string:x"), b)
	assert.Equal(t, ir.EnumMemberID("enum-member/anonymous/components/schemas/Holder/properties/p/string:x"), inline)
}

// enumPropertySpec puts a schema at one property of a model S, so a test can
// read both the node the schema lowers to and the reference the position holds.
func enumPropertySpec(version, body string) string {
	return openapitest.ComponentSpecVer(version, `    S:
      type: object
      properties:
        p: `+body+"\n")
}

// enumOf returns the members of the enum at id.
func enumOf(t *testing.T, doc *ir.Document, id ir.TypeID) []ir.EnumMember {
	t.Helper()
	enum, ok := doc.Types[id].(*ir.Enum)
	require.True(t, ok, "%s is an enum", id)
	return enum.Members
}

// memberKeys returns each member's ID past its enum's path: the key, and a
// repeat's occurrence number after it.
func memberKeys(members []ir.EnumMember) []string {
	keys := make([]string, 0, len(members))
	for _, enumMember := range members {
		_, key, _ := strings.Cut(strings.TrimPrefix(string(enumMember.ID), "enum-member/openapi/components/schemas/"), "/")
		keys = append(keys, key)
	}
	return keys
}

// TestLiteral_ValueTypeReadsTheTypeAndFormatItsValueFits pins a const's
// ValueType as an enum's is read: the type and format a value fits, else the
// type, else the value's own kind. A type or format the value does not fit is
// kept verbatim and reported, and a type a composite value already is, is not.
func TestLiteral_ValueTypeReadsTheTypeAndFormatItsValueFits(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		schema   string
		want     ir.PrimitiveKind
		kept     string
		rejected bool // no instance matches the const, which is reported at it
	}{
		{"an integer written with a point", `{type: integer, const: 80.0}`, ir.PrimitiveInteger, "", false},
		{"a number written as an integer", `{type: number, const: 80}`, ir.PrimitiveNumber, "", false},
		{"a date", `{type: string, format: date, const: "2020-01-01"}`, ir.PrimitiveDate, "", false},
		{"a sized integer", `{type: integer, format: int64, const: 1}`, ir.PrimitiveInt64, "", false},
		{"no declared type", `{const: 80}`, ir.PrimitiveNumber, "", false},
		{"a bool", `{type: boolean, const: true}`, ir.PrimitiveBool, "", false},
		{"a value no date", `{type: string, format: date, const: soon}`, ir.PrimitiveString, "openapi:format", false},
		{"a value the type is not", `{type: integer, const: x}`, ir.PrimitiveString, "openapi:type", true},
		{"a fraction under integer", `{type: integer, const: 1.5}`, ir.PrimitiveNumber, "openapi:type", true},
		{"several declared types", `{type: [integer, string], const: 1}`, ir.PrimitiveNumber, "openapi:type", false},
		{"an object", `{type: object, const: {a: 1}}`, "", "", false},
		{"a list", `{type: array, const: [1]}`, "", "", false},
		{"a binary under string", `{type: string, const: !!binary aGk=}`, ir.PrimitiveBytes, "", false},
		{"a number under null alone", `{type: "null", const: 5}`, ir.PrimitiveNumber, "openapi:type", true},
		{"an object the type is not", `{type: array, const: {a: 1}}`, "", "openapi:type", true},
		{"a list the type is not", `{type: object, const: [1]}`, "", "openapi:type", true},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec("    L: "+testCase.schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			lit, ok := doc.Types[componentID("L")].(*ir.Literal)
			require.True(t, ok, "got %T", doc.Types[componentID("L")])
			assert.Equal(t, testCase.want, lit.ValueType)
			var kept []string
			for key := range lit.Unmodeled {
				kept = append(kept, key)
			}
			if testCase.kept == "" {
				assert.Empty(t, kept)
			} else {
				assert.Equal(t, []string{testCase.kept}, kept)
			}
			assert.Equal(t, testCase.kept != "", openapitest.HasDiagCodeAt(diags, diag.DegradedConstruct, "/components/schemas/L"),
				"a keyword is reported exactly where it is kept: %+v", diags)
			var want []jsontext.Pointer
			if testCase.rejected {
				want = []jsontext.Pointer{"/components/schemas/L/const"}
			}
			assert.Equal(t, want, unsatisfiableWarnings(diags),
				"a const no instance matches is reported at it, and only then")
		})
	}
}

// TestEnum_ATypeEveryListedMemberHasRestatesTheUnionOfLiterals pins a type
// beside an enum lowering to a union of literals: every member a value of a
// kind it names, flat or beside the allOf whose entry writes the enum, it
// restates the union and is kept nowhere; one a member is no value of is kept;
// and beside the bottom a const and an enum sharing no list lower to, it is
// kept as the bottom keeps the position's own keywords.
func TestEnum_ATypeEveryListedMemberHasRestatesTheUnionOfLiterals(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpecVer("3.1.0", ""+
		"    Flat: {type: [array, object], enum: [[1], {a: 1}]}\n"+
		"    Beside: {allOf: [{enum: [[1], [2]]}], type: array}\n"+
		"    Lacking: {type: array, enum: [[1], {a: 1}]}\n"+
		"    Bottom: {allOf: [{const: [1], enum: [[2]]}], type: array}\n"))
	openapitest.RequireNoErrorDiags(t, diags)
	for name, kept := range map[string]bool{"Flat": false, "Beside": false, "Lacking": true, "Bottom": true} {
		_, keeps := typeByName(doc, name).Common().Unmodeled["openapi:type"]
		assert.Equal(t, kept, keeps, name)
	}
	_, isModel := typeByName(doc, "Bottom").(*ir.Model)
	assert.True(t, isModel, "a const and an enum sharing no list lower to the bottom")
}
