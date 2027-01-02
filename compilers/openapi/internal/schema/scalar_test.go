// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema_test

import (
	"encoding/json/jsontext"
	"fmt"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/compilers/openapi/internal/schema"
	"github.com/dexpace/morphic/ir"
)

func TestScalar_UnknownFormatPerBaseType(t *testing.T) {
	t.Parallel()
	spec := openapitest.ComponentSpec(`    S:
      type: object
      properties:
        i: {type: integer, format: weird}
        n: {type: number, format: weird}
        b: {type: boolean, format: weird}
        s: {type: string, format: weird}
`)
	doc, diags := schema.LowerSpec(t, spec)
	openapitest.RequireNoErrorDiags(t, diags)
	model := typeByName(doc, "S").(*ir.Model)
	bases := map[string]ir.PrimitiveKind{}
	for _, property := range model.Properties {
		sc, ok := doc.Types[property.Type.Target].(*ir.Scalar)
		require.True(t, ok, "prop %s hoisted as scalar", property.WireName)
		require.NotNil(t, sc.Base)
		bases[property.WireName] = doc.Types[sc.Base.Target].(*ir.Primitive).PrimitiveKind
		assert.Equal(t, "weird", sc.Encoding.Name)
	}
	assert.Equal(t, ir.PrimitiveInteger, bases["i"])
	assert.Equal(t, ir.PrimitiveNumber, bases["n"])
	assert.Equal(t, ir.PrimitiveBool, bases["b"])
	assert.Equal(t, ir.PrimitiveString, bases["s"])
}

// TestScalar_NumericFormatPairings pins which numeric (type, format) pairings
// select a shared primitive and which hoist a Scalar that keeps the format. An
// integer width selects its primitive under either numeric type. A float or
// decimal format on an integer admits only integral values, which no primitive
// narrower than integer holds, so it hoists as an unknown format does.
func TestScalar_NumericFormatPairings(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		typ, format string
		primitive   ir.PrimitiveKind // the primitive the pairing selects; "" = it hoists
		base        ir.PrimitiveKind // the hoisted Scalar's base
	}{
		{typ: "integer", format: "int8", primitive: ir.PrimitiveInt8},
		{typ: "integer", format: "int16", primitive: ir.PrimitiveInt16},
		{typ: "integer", format: "int32", primitive: ir.PrimitiveInt32},
		{typ: "integer", format: "int64", primitive: ir.PrimitiveInt64},
		{typ: "integer", format: "uint8", primitive: ir.PrimitiveUint8},
		{typ: "integer", format: "uint16", primitive: ir.PrimitiveUint16},
		{typ: "integer", format: "uint32", primitive: ir.PrimitiveUint32},
		{typ: "integer", format: "uint64", primitive: ir.PrimitiveUint64},
		{typ: "number", format: "int8", primitive: ir.PrimitiveInt8},
		{typ: "number", format: "int16", primitive: ir.PrimitiveInt16},
		{typ: "number", format: "int32", primitive: ir.PrimitiveInt32},
		{typ: "number", format: "int64", primitive: ir.PrimitiveInt64},
		{typ: "number", format: "uint8", primitive: ir.PrimitiveUint8},
		{typ: "number", format: "uint16", primitive: ir.PrimitiveUint16},
		{typ: "number", format: "uint32", primitive: ir.PrimitiveUint32},
		{typ: "number", format: "uint64", primitive: ir.PrimitiveUint64},
		{typ: "number", format: "float", primitive: ir.PrimitiveFloat32},
		{typ: "number", format: "double", primitive: ir.PrimitiveFloat64},
		{typ: "number", format: "decimal", primitive: ir.PrimitiveDecimal},
		{typ: "number", format: "decimal128", primitive: ir.PrimitiveDecimal128},

		// A pairing no primitive holds hoists over its type's primitive.
		{typ: "integer", format: "float", base: ir.PrimitiveInteger},
		{typ: "integer", format: "double", base: ir.PrimitiveInteger},
		{typ: "integer", format: "decimal", base: ir.PrimitiveInteger},
		{typ: "integer", format: "decimal128", base: ir.PrimitiveInteger},
		{typ: "integer", format: "Int8", base: ir.PrimitiveInteger},     // a format name is case-sensitive
		{typ: "number", format: "double-int", base: ir.PrimitiveNumber}, // a registry format with no primitive
		{typ: "number", format: "float16", base: ir.PrimitiveNumber},    // a width no PrimitiveKind names
		{typ: "string", format: "double-int", base: ir.PrimitiveString}, // no number's format the table pairs
	} {
		t.Run(testCase.typ+"/"+testCase.format, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(
				"    H:\n      type: object\n      properties:\n        p: {type: %s, format: %s}\n",
				testCase.typ, testCase.format)))
			assert.Empty(t, diags, "the format is homed either way, so nothing is reported")
			model, ok := typeByName(doc, "H").(*ir.Model)
			require.True(t, ok, "H lowers to a model")
			require.Len(t, model.Properties, 1)
			assert.Empty(t, model.Properties[0].Unmodeled, "the format is homed either way, so nothing is kept")
			target := model.Properties[0].Type.Target

			if testCase.primitive != "" {
				assert.Equal(t, ir.PrimitiveTypeID(testCase.primitive), target, "the position resolves to the shared primitive")
				primitive, ok := doc.Types[target].(*ir.Primitive)
				require.True(t, ok, "the primitive is interned")
				assert.Equal(t, testCase.primitive, primitive.PrimitiveKind)
				for id, typeDef := range doc.Types {
					assert.NotEqual(t, ir.KindScalar, typeDef.Kind(), "%s: no node is hoisted for the position", id)
				}
				return
			}
			sc, ok := doc.Types[target].(*ir.Scalar)
			require.True(t, ok, "the position hoists a Scalar")
			require.NotNil(t, sc.Base)
			assert.Equal(t, ir.PrimitiveTypeID(testCase.base), sc.Base.Target)
			require.NotNil(t, sc.Encoding)
			assert.Equal(t, testCase.format, sc.Encoding.Name, "the format is kept verbatim")
		})
	}
}

// TestScalar_EncodedFormatPairings pins the pairings whose value is of another
// primitive than the JSON type they are written on: each hoists a Scalar over
// that primitive, under the encoding the IR names its text by, with the JSON
// type in WireType where the primitive's own spelling does not say it
// (docs/compilers/openapi.md#string-formats,
// docs/compilers/openapi.md#numeric-formats). A format on another type lowers
// as an unknown format does, over the type's primitive and named as written.
func TestScalar_EncodedFormatPairings(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		typ, format string
		base        ir.PrimitiveKind
		encoding    string
		wire        ir.PrimitiveKind // "" = no WireType
	}{
		{typ: "string", format: "byte", base: ir.PrimitiveBytes, encoding: "base64", wire: ir.PrimitiveString},
		{typ: "string", format: "base64url", base: ir.PrimitiveBytes, encoding: "base64url", wire: ir.PrimitiveString},
		{typ: "string", format: "http-date", base: ir.PrimitiveDatetimeOffset, encoding: "http-date"},
		{typ: "integer", format: "unixtime", base: ir.PrimitiveDatetimeOffset, encoding: "unixTimestamp", wire: ir.PrimitiveInteger},
		{typ: "number", format: "unixtime", base: ir.PrimitiveDatetimeOffset, encoding: "unixTimestamp", wire: ir.PrimitiveNumber},
		{typ: "string", format: "unixtime", base: ir.PrimitiveDatetimeOffset, encoding: "unixTimestamp", wire: ir.PrimitiveString},

		// A format the registry names on another type, or a name it does not
		// register, is an unknown format.
		{typ: "integer", format: "http-date", base: ir.PrimitiveInteger, encoding: "http-date"},
		{typ: "integer", format: "base64url", base: ir.PrimitiveInteger, encoding: "base64url"},
		{typ: "boolean", format: "unixtime", base: ir.PrimitiveBool, encoding: "unixtime"},
		{typ: "string", format: "unixtimes", base: ir.PrimitiveString, encoding: "unixtimes"},
		{typ: "string", format: "HTTP-date", base: ir.PrimitiveString, encoding: "HTTP-date"},
	} {
		t.Run(testCase.typ+"/"+testCase.format, func(t *testing.T) {
			t.Parallel()
			doc, diags := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(
				"    H:\n      type: object\n      properties:\n        p: {type: %s, format: %s}\n",
				testCase.typ, testCase.format)))
			assert.Empty(t, diags, "the format is homed, so nothing is reported")
			property := propertyOf(t, doc, "H", "p")
			assert.Empty(t, property.Unmodeled, "the format is homed, so nothing is kept")

			sc, ok := doc.Types[property.Type.Target].(*ir.Scalar)
			require.True(t, ok, "the position hoists a Scalar")
			assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/H/properties/p"), sc.ID, "at its own pointer")
			require.NotNil(t, sc.Base)
			assert.Equal(t, ir.PrimitiveTypeID(testCase.base), sc.Base.Target)
			assert.Contains(t, doc.Types, sc.Base.Target, "the base is interned")
			want := ir.Encoding{Name: testCase.encoding}
			if testCase.wire != "" {
				want.WireType = &ir.TypeRef{Target: ir.PrimitiveTypeID(testCase.wire)}
				assert.Contains(t, doc.Types, want.WireType.Target, "the wire type is interned")
			}
			require.NotNil(t, sc.Encoding)
			assert.Empty(t, cmp.Diff(want, *sc.Encoding))
		})
	}
}

// TestScalar_AnEncodedFormatKeepsTheBoundsWrittenBesideIt pins that a scalar
// hoisted for an encoded pairing keeps the bounds written beside its format
// verbatim with no IR home and one info at each, as a bound binds only the
// kind its node's value is: a length of the text an instant or bytes are
// written as, and a bound of the seconds an instant is written as
// (docs/compilers/openapi.md#string-formats,
// docs/compilers/openapi.md#numeric-formats).
func TestScalar_AnEncodedFormatKeepsTheBoundsWrittenBesideIt(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		schema string
		want   *ir.Constraints
		kept   string
	}{
		{"{type: string, format: http-date, minLength: 3}", nil, "minLength"},
		{"{type: integer, format: unixtime, minimum: 0}", nil, "minimum"},
		{"{type: number, format: unixtime, exclusiveMaximum: 4102444800.5}", nil, "exclusiveMaximum"},
		{"{type: string, format: base64url, maxLength: 9}", nil, "maxLength"},
	} {
		t.Run(testCase.schema, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec("    A: "+testCase.schema+"\n"))
			sc, ok := doc.Types[componentID("A")].(*ir.Scalar)
			require.True(t, ok, "the format hoists a Scalar")
			require.NotNil(t, sc.Encoding, "carrying the format")
			assert.Empty(t, cmp.Diff(testCase.want, sc.Constraints), "and the bounds beside it it holds (-want +got)")
			if testCase.kept == "" {
				assert.Empty(t, diags)
				assert.Empty(t, sc.Unmodeled)
				return
			}
			assert.Equal(t, ir.ReasonUnimplemented, sc.Unmodeled["openapi:"+testCase.kept].Reason, "a bound of its written form kept with no home")
			require.Len(t, diags, 1)
			assert.Equal(t, diag.UnmodeledConstruct, diags[0].Code)
			assert.Equal(t, jsontext.Pointer("/components/schemas/A/"+testCase.kept), diags[0].Provenance.Pointer)
		})
	}
}

// TestScalar_AnEncodedFormatBesideContentEncodingReadsTheText pins a
// contentEncoding naming another encoding beside an encoded pairing: on a
// string it takes Encoding.Name, as beside byte, and a format read from the
// text names the text inside the encoding, not the decoded bytes, so the base
// stays the string with no WireType (GitHub #1908), while byte keeps its bytes;
// on an integer, which it does not apply to, it takes nothing, and the
// primitive and the wire type the format selects stay
// (docs/compilers/openapi.md#string-formats).
// TestContentVocabulary_KeptWhereNoEncodingHolds holds what each keeps.
func TestScalar_AnEncodedFormatBesideContentEncodingReadsTheText(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		schema string
		base   ir.PrimitiveKind
		want   ir.Encoding
	}{
		{"{type: string, format: byte, contentEncoding: base64url}", ir.PrimitiveBytes,
			ir.Encoding{Name: "base64url", WireType: &ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)}}},
		{"{type: string, format: http-date, contentEncoding: base64}", ir.PrimitiveString,
			ir.Encoding{Name: "base64"}},
		{"{type: string, format: unixtime, contentEncoding: base64}", ir.PrimitiveString,
			ir.Encoding{Name: "base64"}},
		{"{type: integer, format: unixtime, contentEncoding: base64}", ir.PrimitiveDatetimeOffset,
			ir.Encoding{Name: "unixTimestamp", WireType: &ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveInteger)}}},
	} {
		t.Run(testCase.schema, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec("    A: "+testCase.schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			sc, ok := doc.Types[componentID("A")].(*ir.Scalar)
			require.True(t, ok, "the format hoists a Scalar")
			require.NotNil(t, sc.Base)
			assert.Equal(t, ir.PrimitiveTypeID(testCase.base), sc.Base.Target, "the base the encoding leaves the format to select")
			require.NotNil(t, sc.Encoding)
			assert.Empty(t, cmp.Diff(testCase.want, *sc.Encoding), "contentEncoding names the encoding (-want +got)")
		})
	}
}

// TestScalar_AnEncodedFormatBesideAValueSetLowersAsByteDoes pins an enum or a
// const beside an encoded pairing: the values lower as written, typed by the
// JSON type the format is written on, never as values of the primitive the
// format reads, and the format is kept verbatim as it is beside byte
// (docs/compilers/openapi.md#enum-const).
func TestScalar_AnEncodedFormatBesideAValueSetLowersAsByteDoes(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		schema string
		kind   ir.TypeKind
		value  ir.PrimitiveKind
	}{
		{`{type: string, format: byte, enum: [YWJj]}`, ir.KindEnum, ir.PrimitiveString},
		{`{type: string, format: base64url, enum: [YWJj]}`, ir.KindEnum, ir.PrimitiveString},
		{`{type: string, format: http-date, enum: ["Sun, 06 Nov 1994 08:49:37 GMT"]}`, ir.KindEnum, ir.PrimitiveString},
		{`{type: integer, format: unixtime, enum: [0, 1700000000]}`, ir.KindEnum, ir.PrimitiveInteger},
		{`{type: string, format: unixtime, const: "1700000000"}`, ir.KindLiteral, ir.PrimitiveString},
		{`{type: number, format: unixtime, const: 1.5}`, ir.KindLiteral, ir.PrimitiveNumber},
		{`{type: string, format: http-date, const: "Sun, 06 Nov 1994 08:49:37 GMT"}`, ir.KindLiteral, ir.PrimitiveString},
	} {
		t.Run(testCase.schema, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec("    A: "+testCase.schema+"\n"))
			openapitest.RequireNoErrorDiags(t, diags)
			node := doc.Types[componentID("A")]
			require.NotNil(t, node)
			require.Equal(t, testCase.kind, node.Kind())
			switch n := node.(type) {
			case *ir.Enum:
				assert.Equal(t, testCase.value, n.ValueType, "typed by the JSON type")
			case *ir.Literal:
				assert.Equal(t, testCase.value, n.ValueType, "typed by the JSON type")
			case nil, *ir.Primitive, *ir.Scalar, *ir.Model, *ir.Union, *ir.List, *ir.Map, *ir.Tuple, *ir.External, *ir.Any:
				t.Fatalf("unexpected node %T", n)
			default:
			}
			entry, ok := node.Common().Unmodeled["openapi:format"]
			require.True(t, ok, "the format is kept verbatim")
			assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
			openapitest.AssertInfoDiagAt(t, diags, "/components/schemas/A")
		})
	}
}

// TestScalar_ANumberAsTextIsItsNumberOnAString pins a numeric format written on
// a `type: string`: the number it selects under `number` is the Scalar's Base,
// the logical type, its Encoding names a number written as its text, and the
// string it travels as is the WireType, as byte's bytes and string are
// (docs/compilers/openapi.md#string-formats). A contentEncoding naming another
// encoding says the string is that encoding's text, so the format selects
// nothing and is kept, and the Scalar is over the string with no WireType; a
// media type or a schema of the content beside it leaves the format lowered.
func TestScalar_ANumberAsTextIsItsNumberOnAString(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		format, extra string
		base          ir.PrimitiveKind
		name          string
		kept          bool
		wire          bool
	}{
		{format: "int8", base: ir.PrimitiveInt8, name: "string", wire: true},
		{format: "int16", base: ir.PrimitiveInt16, name: "string", wire: true},
		{format: "int32", base: ir.PrimitiveInt32, name: "string", wire: true},
		{format: "int64", base: ir.PrimitiveInt64, name: "string", wire: true},
		{format: "uint8", base: ir.PrimitiveUint8, name: "string", wire: true},
		{format: "uint16", base: ir.PrimitiveUint16, name: "string", wire: true},
		{format: "uint32", base: ir.PrimitiveUint32, name: "string", wire: true},
		{format: "uint64", base: ir.PrimitiveUint64, name: "string", wire: true},
		{format: "float", base: ir.PrimitiveFloat32, name: "string", wire: true},
		{format: "double", base: ir.PrimitiveFloat64, name: "string", wire: true},
		{format: "decimal", base: ir.PrimitiveDecimal, name: "string", wire: true},
		{format: "decimal128", base: ir.PrimitiveDecimal128, name: "string", wire: true},
		{format: "int64", extra: ", contentEncoding: base64", base: ir.PrimitiveString, name: "base64", kept: true},
		{format: "double", extra: ", contentEncoding: base32, contentMediaType: text/plain", base: ir.PrimitiveString,
			name: "base32", kept: true},
		{format: "int64", extra: ", contentEncoding: string", base: ir.PrimitiveInt64, name: "string", wire: true},
		{format: "int64", extra: ", contentMediaType: text/plain", base: ir.PrimitiveInt64, name: "string", wire: true},
		{format: "int64", extra: ", contentSchema: {type: integer}", base: ir.PrimitiveInt64, name: "string", wire: true},
	} {
		t.Run(testCase.format+testCase.extra, func(t *testing.T) {
			t.Parallel()
			doc, _ := schema.LowerSpec(t, openapitest.ComponentSpec(fmt.Sprintf(
				"    H:\n      type: object\n      properties:\n        p: {type: string, format: %s%s}\n", testCase.format, testCase.extra)))
			model, ok := typeByName(doc, "H").(*ir.Model)
			require.True(t, ok)
			sc, ok := doc.Types[model.Properties[0].Type.Target].(*ir.Scalar)
			require.True(t, ok, "the position hoists a Scalar")
			require.NotNil(t, sc.Base)
			assert.Equal(t, ir.PrimitiveTypeID(testCase.base), sc.Base.Target, "the base is the number the format selects, or the string an encoding overrides it with")
			require.NotNil(t, sc.Encoding)
			assert.Equal(t, testCase.name, sc.Encoding.Name)
			if testCase.wire {
				require.NotNil(t, sc.Encoding.WireType, "the number travels as a string")
				assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), sc.Encoding.WireType.Target)
			} else {
				assert.Nil(t, sc.Encoding.WireType, "the string is the encoded text already")
			}
			_, kept := sc.Unmodeled["openapi:format"]
			assert.Equal(t, testCase.kept, kept)
		})
	}
}

// TestScalar_ANumberAsTextKeepsItsBoundsVerbatim pins the value bounds beside a
// number carried as text. Its Constraints speak of the number, and none of them
// does: a length or a pattern bounds the text, and a numeric bound no string
// instance. Each is kept verbatim on the Scalar under unimplemented, with an
// unmodeled-construct info at it, neither the Scalar nor a property or
// parameter carrying it holds a bound, and the carrier keeps no copy. A length
// beside a date, whose value is no text either, its carrier keeps verbatim,
// and an alias an allOf refinement lowers to loses none of its own.
func TestScalar_ANumberAsTextKeepsItsBoundsVerbatim(t *testing.T) {
	t.Parallel()
	const bounds = `pattern: "^[0-9]+$", minLength: 1, maxLength: 20, minimum: 5, exclusiveMaximum: 100, multipleOf: 5`
	keywords := []string{"exclusiveMaximum", "maxLength", "minLength", "minimum", "multipleOf", "pattern"}
	doc, diags := parseFull(t, `openapi: 3.1.0
info: {title: T, version: "1"}
paths:
  /n:
    get:
      parameters:
        - {name: q, in: query, schema: {type: string, format: int64, `+bounds+`}}
      responses: {"204": {description: ok}}
components:
  schemas:
    N: {type: string, format: decimal, `+bounds+`}
    R: {allOf: [{$ref: '#/components/schemas/N'}], type: string, format: int64, minimum: 5}
    H:
      type: object
      properties:
        p: {type: string, format: int64, `+bounds+`}
        d: {type: string, format: date, maxLength: 10}
`)
	openapitest.RequireNoErrorDiags(t, diags)
	model, ok := typeByName(doc, "H").(*ir.Model)
	require.True(t, ok)
	properties := openapitest.PropertiesByWire(model.Properties)
	params := doc.Services[0].Groups[0].Operations[0].Params
	require.Len(t, params, 1)
	for at, carrier := range map[jsontext.Pointer]*ir.Constraints{
		"/components/schemas/N":              nil,
		"/components/schemas/H/properties/p": properties["p"].Constraints,
		"/paths/~1n/get/parameters/0/schema": params[0].Constraints,
	} {
		assert.Nil(t, carrier, "%s: what carries the number holds no bound", at)
		sc, ok := nodeAt(doc, at).(*ir.Scalar)
		require.True(t, ok, "%s hoists a Scalar", at)
		assert.Nil(t, sc.Constraints, "%s: the number's Constraints hold no bound of its text", at)
		for _, keyword := range keywords {
			entry, kept := sc.Unmodeled["openapi:"+keyword]
			if assert.True(t, kept, "%s: %s is kept", at, keyword) {
				assert.Equal(t, ir.ReasonUnimplemented, entry.Reason)
				assert.Equal(t, at+jsontext.Pointer("/"+keyword), entry.Provenance.Pointer)
			}
			assert.True(t, openapitest.HasDiagCodeAt(diags, diag.UnmodeledConstruct, string(at)+"/"+keyword),
				"%s: keeping %s is reported at it", at, keyword)
		}
		assert.Len(t, sc.Unmodeled, len(keywords), "%s keeps nothing else", at)
	}
	assert.Empty(t, properties["p"].Unmodeled, "the property keeps no copy of what its node keeps")
	assert.Empty(t, params[0].Unmodeled, "the parameter keeps no copy of what its node keeps")
	assert.Nil(t, properties["d"].Constraints, "a date holds no length of its text")
	assert.Equal(t, ir.ReasonUnimplemented, properties["d"].Unmodeled["openapi:maxLength"].Reason, "its carrier keeps it verbatim")

	scalar, ok := typeByName(doc, "R").(*ir.Scalar)
	require.True(t, ok, "the refinement owns an alias")
	_, kept := scalar.Unmodeled["openapi:minimum"]
	assert.True(t, kept || (scalar.Constraints != nil && scalar.Constraints.Min != nil), "the alias holds its bound somewhere")
}

// nodeAt returns the type node lowered at the source pointer at.
func nodeAt(doc *ir.Document, at jsontext.Pointer) ir.TypeDef {
	for _, typeDef := range doc.Types {
		if typeDef.Common().Provenance.Pointer == at {
			return typeDef
		}
	}
	return nil
}

// TestContentVocabulary_LowersToEncoding pins where the 2020-12 content
// vocabulary lands: contentEncoding on Encoding.Name, contentMediaType on
// Encoding.MediaType and contentSchema on Encoding.Schema, on the Scalar node
// the position hoists rather than on the shared primitive every other
// declaration of that type also resolves to.
func TestContentVocabulary_LowersToEncoding(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, schemas string
		at            ir.TypeID
		want          ir.Encoding
	}{
		{
			name:    "component",
			schemas: "    A: {type: string, contentEncoding: base64, contentMediaType: image/png}\n",
			at:      componentID("A"),
			want:    ir.Encoding{Name: "base64", MediaType: "image/png"},
		},
		{
			name:    "property",
			schemas: "    A: {type: object, properties: {p: {type: string, contentMediaType: text/csv}}}\n",
			at:      "type/anonymous/components/schemas/A/properties/p",
			want:    ir.Encoding{MediaType: "text/csv"},
		},
		{
			name:    "items",
			schemas: "    A: {type: array, items: {type: string, contentEncoding: base32}}\n",
			at:      "type/anonymous/components/schemas/A/items",
			want:    ir.Encoding{Name: "base32"},
		},
		{
			name:    "beside a known format",
			schemas: "    A: {type: string, format: date-time, contentMediaType: text/plain}\n",
			at:      componentID("A"),
			want:    ir.Encoding{MediaType: "text/plain"},
		},
		{
			name:    "format byte agrees with contentEncoding",
			schemas: "    A: {type: string, format: byte, contentEncoding: base64}\n",
			at:      componentID("A"),
			want:    ir.Encoding{Name: "base64", WireType: &ir.TypeRef{Target: "type/primitive/string"}},
		},
		{
			name:    "contentSchema beside contentMediaType",
			schemas: "    A: {type: string, contentMediaType: application/json, contentSchema: {type: object, properties: {id: {type: string}}}}\n",
			at:      componentID("A"),
			want: ir.Encoding{
				MediaType: "application/json",
				Schema:    &ir.TypeRef{Target: "type/anonymous/components/schemas/A/contentSchema"},
			},
		},
		{
			name:    "contentSchema alone still hoists the scalar that holds it",
			schemas: "    A: {type: array, items: {type: string, contentSchema: {type: object}}}\n",
			at:      "type/anonymous/components/schemas/A/items",
			want: ir.Encoding{
				Schema: &ir.TypeRef{Target: "type/anonymous/components/schemas/A/items/contentSchema"},
			},
		},
		{
			name: "contentSchema naming a component resolves to it",
			schemas: "    A: {type: string, contentSchema: {$ref: '#/components/schemas/B'}}\n" +
				"    B: {type: object, properties: {id: {type: string}}}\n",
			at:   componentID("A"),
			want: ir.Encoding{Schema: &ir.TypeRef{Target: componentID("B")}},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec(testCase.schemas))
			openapitest.RequireNoErrorDiags(t, diags)

			sc, ok := doc.Types[testCase.at].(*ir.Scalar)
			require.True(t, ok, "the content vocabulary needs a Scalar of its own at %s", testCase.at)
			require.NotNil(t, sc.Encoding)
			assert.Empty(t, cmp.Diff(testCase.want, *sc.Encoding), "(-want +got)")
			assert.Empty(t, sc.Unmodeled, "a keyword with a field is lowered, never also kept raw")
			if testCase.want.Schema != nil {
				assert.Contains(t, doc.Types, testCase.want.Schema.Target,
					"contentSchema reaches the registry as a type, not a raw blob")
			}
		})
	}
}

// TestContentVocabulary_KeepsTheBoundsWrittenBesideIt pins that hoisting a node
// for the content vocabulary does not cost the position its value constraints.
// Owning a node is what stops homeDeclaration hoisting the alias that
// carries them, so the node the content vocabulary lands on has to carry them
// itself — otherwise adding contentEncoding to a bounded string deletes its
// bounds, which is a lossy lowering nothing reports (invariant 2).
func TestContentVocabulary_KeepsTheBoundsWrittenBesideIt(t *testing.T) {
	t.Parallel()
	five, nine := int64(5), int64(9)
	cases := []struct {
		name, schemas string
		at            ir.TypeID
		want          ir.Constraints
	}{
		{
			name:    "a component",
			schemas: "    A: {type: string, contentEncoding: base64, minLength: 5, maxLength: 9, pattern: '^[a-z]+$'}\n",
			at:      componentID("A"),
			want:    ir.Constraints{MinLength: &five, MaxLength: &nine, Pattern: "^[a-z]+$"},
		},
		{
			name:    "an inline position",
			schemas: "    A: {type: array, items: {type: string, contentMediaType: text/csv, minLength: 5}}\n",
			at:      "type/anonymous/components/schemas/A/items",
			want:    ir.Constraints{MinLength: &five},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec(testCase.schemas))
			openapitest.RequireNoErrorDiags(t, diags)

			sc, ok := doc.Types[testCase.at].(*ir.Scalar)
			require.True(t, ok, "the content vocabulary hoists a Scalar at %s", testCase.at)
			require.NotNil(t, sc.Encoding, "and lowers the keyword onto it")
			require.NotNil(t, sc.Constraints, "while keeping the bounds written beside it")
			assert.Empty(t, cmp.Diff(testCase.want, *sc.Constraints), "(-want +got)")
		})
	}
}

// TestHoistedScalar_ReportsABoundItCannotConvert pins that every way a scalar
// hoists a node of its own (format: byte, a format the IR does not place, the
// content vocabulary) has a numeric bound that is no decimal reported, at the
// keyword that wrote it, and keeps no constraints in its place.
func TestHoistedScalar_ReportsABoundItCannotConvert(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, schema string }{
		{"format byte", "{type: string, format: byte, minimum: .inf}"},
		{"an unplaced format", "{type: number, format: custom, minimum: .inf}"},
		{"the content vocabulary", "{type: string, contentEncoding: base64, minimum: .inf}"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec("    A: "+testCase.schema+"\n"))
			sc, ok := doc.Types[componentID("A")].(*ir.Scalar)
			require.True(t, ok, "the position hoists a Scalar of its own")
			require.NotNil(t, sc.Encoding, "carrying what it wrote")
			assert.True(t, openapitest.HasDiagCodeAt(diags, diag.InvalidNumericLiteral, "/components/schemas/A/minimum"))
			assert.Nil(t, sc.Constraints, "and no bound it could not read")
		})
	}
}

// TestContentVocabulary_KeptWhereNoEncodingHolds covers the other half of
// TestContentVocabulary_LowersToEncoding: a position that lowered to a shape
// with no Encoding field to fill keeps every content keyword verbatim,
// contentSchema included — the three share one home, so they are kept or
// lowered together — and a format that loses Encoding.Name to contentEncoding
// is kept beside it.
func TestContentVocabulary_KeptWhereNoEncodingHolds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, schemas, key, wantJSON string
		at                           ir.TypeID
	}{
		{
			name:    "array position has no Encoding",
			schemas: "    A: {type: array, items: {type: string}, contentMediaType: application/zip}\n",
			key:     "openapi:contentMediaType", wantJSON: `"application/zip"`, at: componentID("A"),
		},
		{
			name:    "object position has no Encoding for contentSchema either",
			schemas: "    A: {type: object, properties: {p: {type: string}}, contentSchema: {type: object}}\n",
			key:     "openapi:contentSchema", wantJSON: `{"type":"object"}`, at: componentID("A"),
		},
		{
			name:    "format loses Encoding.Name to contentEncoding",
			schemas: "    A: {type: string, format: iban, contentEncoding: base64}\n",
			key:     "openapi:format", wantJSON: `"iban"`, at: componentID("A"),
		},
		{
			name:    "an integer takes no content vocabulary",
			schemas: "    A: {type: integer, contentEncoding: base64}\n",
			key:     "openapi:contentEncoding", wantJSON: `"base64"`, at: componentID("A"),
		},
		{
			name:    "an integer's format keeps Encoding.Name",
			schemas: "    A: {type: integer, format: x-mine, contentMediaType: application/zip}\n",
			key:     "openapi:contentMediaType", wantJSON: `"application/zip"`, at: componentID("A"),
		},
		{
			name:    "an encoded format loses Encoding.Name to contentEncoding",
			schemas: "    A: {type: string, format: http-date, contentEncoding: base64}\n",
			key:     "openapi:format", wantJSON: `"http-date"`, at: componentID("A"),
		},
		{
			name:    "an integer's encoded format keeps Encoding.Name",
			schemas: "    A: {type: integer, format: unixtime, contentEncoding: base64}\n",
			key:     "openapi:contentEncoding", wantJSON: `"base64"`, at: componentID("A"),
		},
		{
			name: "a union of one type's branches has no Encoding",
			schemas: "    A: {type: string, contentMediaType: application/zip, " +
				"oneOf: [{type: string, format: uuid}, {type: string, format: email}]}\n",
			key: "openapi:contentMediaType", wantJSON: `"application/zip"`, at: componentID("A"),
		},
		{
			name: "a union of one type's branches beside an entry has no Encoding",
			schemas: "    A: {allOf: [{type: string, contentMediaType: application/zip}], " +
				"oneOf: [{type: string, format: uuid}, {type: string, format: email}]}\n",
			key: "openapi:contentMediaType", wantJSON: `"application/zip"`, at: componentID("A"),
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec(testCase.schemas))
			openapitest.RequireNoErrorDiags(t, diags)

			typeDef, ok := doc.Types[testCase.at]
			require.True(t, ok)
			entry, ok := typeDef.Common().Unmodeled[testCase.key]
			require.True(t, ok, "%s must be kept verbatim under Unmodeled", testCase.key)
			assert.JSONEq(t, testCase.wantJSON, string(entry.Value))
			assert.Equal(t, ir.ReasonUnimplemented, entry.Reason)
			openapitest.AssertInfoDiagAt(t, diags, string(entry.Provenance.Pointer))
		})
	}
}

// TestContentVocabulary_ANumberTakesNone pins the content vocabulary beside a
// type it does not apply to, at every site: a number's Scalar hoisted for its
// format keeps the format as its encoding name and reads no content keyword,
// which is kept verbatim with one info, as one beside a bare number is.
func TestContentVocabulary_ANumberTakesNone(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, atEverySite("3.1.0", "{type: number, format: x-mine, contentEncoding: base64}"))
	openapitest.RequireNoErrorDiags(t, diags)
	for _, site := range sitesOf(t, doc) {
		sc, ok := site.node.(*ir.Scalar)
		require.True(t, ok, "%s: got %T", site.pointer, site.node)
		assert.Equal(t, &ir.Encoding{Name: "x-mine"}, sc.Encoding, site.pointer)
		assert.Equal(t, []string{"openapi:contentEncoding"}, unmodeledKeys(sc.Unmodeled), site.pointer)
		openapitest.AssertInfoDiagAt(t, diags, site.pointer+"/contentEncoding")
	}
	assert.Len(t, diags, 4)
}

// TestContentVocabulary_KeptOnACarrierWithNoNode covers the position whose
// schema owns no node at all: a property whose declared shape reduced to a shared
// primitive, where the ir.Property is the only home the keyword has.
func TestContentVocabulary_KeptOnACarrierWithNoNode(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    A: {type: object, properties: {p: {contentMediaType: application/json}}}\n"))
	openapitest.RequireNoErrorDiags(t, diags)

	property := propertyOf(t, doc, "A", "p")
	assert.Equal(t, ir.TypeID("type/primitive/any"), property.Type.Target, "an untyped schema stays schemaless")
	entry, ok := property.Unmodeled["openapi:contentMediaType"]
	require.True(t, ok, "the carrier is the only home when the schema hoisted no node")
	assert.Equal(t, ir.ReasonUnimplemented, entry.Reason)
	openapitest.AssertInfoDiagAt(t, diags, string(entry.Provenance.Pointer))
}

// TestRedactionFormat_SensitiveOnWhateverNodeThePositionOwns pins that
// `format: password` is an annotation rather than a shape: the position lowers
// as it would without it, and the node it owns, of any kind, is Sensitive. A
// component whose shape is a shared primitive owns an alias over it, as every
// component does, with no Encoding, since a redaction names none. Nothing is
// reported: the format reached its field everywhere (GitHub #579).
func TestRedactionFormat_SensitiveOnWhateverNodeThePositionOwns(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name, schema string
		kind         ir.TypeKind
		base         ir.TypeID // the alias's base, for a Scalar
	}{
		{"string", "{type: string, format: password}", ir.KindScalar, "type/primitive/string"},
		{"integer", "{type: integer, format: password}", ir.KindScalar, "type/primitive/integer"},
		{"untyped", "{format: password}", ir.KindScalar, "type/primitive/any"},
		{"nullable", "{type: [string, 'null'], format: password}", ir.KindScalar, "type/primitive/string"},
		{"enum", "{type: string, enum: [a, b], format: password}", ir.KindEnum, ""},
		{"const", "{const: abc, format: password}", ir.KindLiteral, ""},
		{"object", "{type: object, properties: {a: {type: string}}, format: password}", ir.KindModel, ""},
		{"array", "{type: array, items: {type: string}, format: password}", ir.KindList, ""},
		{"tuple", "{type: array, prefixItems: [{type: string}], format: password}", ir.KindTuple, ""},
		{"multi-typed", "{type: [string, integer], format: password}", ir.KindUnion, ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			doc, diags := parseFull(t, openapitest.ComponentSpec("    Secret: "+testCase.schema+"\n"))
			assert.Empty(t, diags, "the format reached its field, so nothing is kept or reported")

			node := typeByName(doc, "Secret")
			require.NotNil(t, node)
			assert.Equal(t, testCase.kind, node.Kind())
			assert.True(t, node.Common().Sensitive, "whole-type redaction")
			assert.NotContains(t, node.Common().Unmodeled, "openapi:format")
			sc, ok := node.(*ir.Scalar)
			if !ok {
				return
			}
			require.NotNil(t, sc.Base)
			assert.Equal(t, testCase.base, sc.Base.Target, "the shape it would have had without the format")
			assert.Nil(t, sc.Encoding, "a redaction is no encoding")
		})
	}
}

// TestRedactionFormat_HoistsAnAliasWhereTheShapeOwnsNone pins the hoist at a
// position with neither a carrier nor a node of its own: array items whose
// shape is the shared primitive own an alias over it to hold the redaction,
// while items writing none keep the primitive.
func TestRedactionFormat_HoistsAnAliasWhereTheShapeOwnsNone(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Secrets: {type: array, items: {type: string, format: password}}\n"+
			"    Plain: {type: array, items: {type: string}}\n"))
	assert.Empty(t, diags)

	secrets, ok := typeByName(doc, "Secrets").(*ir.List)
	require.True(t, ok)
	item, ok := doc.Types[secrets.ElementType.Target].(*ir.Scalar)
	require.True(t, ok, "the items own an alias")
	assert.True(t, item.Sensitive)
	require.NotNil(t, item.Base)
	assert.Equal(t, ir.TypeID("type/primitive/string"), item.Base.Target)

	plain, ok := typeByName(doc, "Plain").(*ir.List)
	require.True(t, ok)
	assert.Equal(t, ir.TypeID("type/primitive/string"), plain.ElementType.Target, "no redaction, no alias")
}

// TestRedactionFormat_APropertyOwningNoNodeIsSecret pins the carrier half: a
// property whose schema keeps the shared primitive holds the redaction itself,
// as it holds the schema's docs, and no node is hoisted at its pointer. A
// property whose schema owns a node leaves it on the node, one home per
// declaration, as fillPropertyAnnotations draws the line.
func TestRedactionFormat_APropertyOwningNoNodeIsSecret(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Holder:\n      type: object\n      properties:\n"+
			"        token: {type: string, format: password, description: the token}\n"+
			"        choice: {type: string, enum: [a, b], format: password}\n"))
	assert.Empty(t, diags)

	token := propertyOf(t, doc, "Holder", "token")
	assert.True(t, token.Secret)
	assert.Equal(t, ir.TypeID("type/primitive/string"), token.Type.Target, "the shape is the bare string's")
	assert.Equal(t, "the token", token.Docs.Description, "the docs stay on the property")
	assert.NotContains(t, doc.Types, ir.TypeID("type/anonymous/components/schemas/Holder/properties/token"),
		"no node is hoisted for the redaction at a carrier")

	choice := propertyOf(t, doc, "Holder", "choice")
	assert.False(t, choice.Secret, "the enum node holds it")
	node, ok := doc.Types[choice.Type.Target]
	require.True(t, ok)
	assert.True(t, node.Common().Sensitive)
}

// TestRedactionFormat_SharedPrimitiveStaysNotSensitive pins that the fact lands
// on the position's own node and never on type/primitive/string, which every
// other plain string declaration resolves to: a shared node never carries one
// declaration's annotations (GitHub #116).
func TestRedactionFormat_SharedPrimitiveStaysNotSensitive(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Pw: {type: string, format: password}\n"+
			"    Plain: {type: string}\n"+
			"    Holder: {type: object, properties: {token: {type: string, format: password}}}\n"))
	openapitest.RequireNoErrorDiags(t, diags)

	assert.False(t, typeByName(doc, "Plain").Common().Sensitive)
	shared, ok := doc.Types[ir.TypeID("type/primitive/string")]
	require.True(t, ok, "the shared string primitive is registered")
	assert.False(t, shared.Common().Sensitive, "the shared primitive is never sensitive")
}

// TestRedactionFormat_BesideContentEncoding pins that the two keywords no longer
// compete for Encoding.Name: contentEncoding names the encoding, and the
// redaction is Sensitive, so neither is kept verbatim or reported.
func TestRedactionFormat_BesideContentEncoding(t *testing.T) {
	t.Parallel()
	doc, diags := parseFull(t, openapitest.ComponentSpec(
		"    Encoded: {type: string, format: password, contentEncoding: base64, contentMediaType: text/plain}\n"))
	assert.Empty(t, diags)

	sc, ok := typeByName(doc, "Encoded").(*ir.Scalar)
	require.True(t, ok)
	assert.True(t, sc.Sensitive)
	require.NotNil(t, sc.Encoding)
	assert.Equal(t, "base64", sc.Encoding.Name)
	assert.Equal(t, "text/plain", sc.Encoding.MediaType)
	assert.NotContains(t, sc.Unmodeled, "openapi:format")
}
