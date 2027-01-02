// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"slices"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

// assertEnumString pins a string enum and its one-member form, which is an
// Enum as well: an `enum` keyword lowers to an Enum whatever its member count,
// and only `const` lowers to a Literal (docs/ir/enums.md).
func assertEnumString(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	enum, ok := doc.Types[componentID("Color")].(*ir.Enum)
	require.True(t, ok)
	assert.Equal(t, ir.PrimitiveString, enum.ValueType)
	assert.True(t, enum.Closed)
	require.Len(t, enum.Members, 3)
	assert.Equal(t, "red", enum.Members[0].Value.String)
	assert.Equal(t, "blue", enum.Members[2].Value.String)

	pinned, ok := doc.Types[componentID("Pinned")].(*ir.Enum)
	require.True(t, ok, "a one-member enum is an Enum; got %T", doc.Types[componentID("Pinned")])
	assert.Equal(t, ir.PrimitiveString, pinned.ValueType)
	assert.True(t, pinned.Closed)
	require.Len(t, pinned.Members, 1)
	assert.Equal(t, "only", pinned.Members[0].Value.String)
}

// assertEnumBounds pins where a bound beside an enum lands: an Enum holds the
// bounds of its value kind in its Constraints, closed or open, the Union of
// literals a mixed enum lowers to holds them in its own, and a bound of
// another kind stays kept verbatim (docs/ir/enums.md#bounds).
func assertEnumBounds(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	for name, want := range map[string]*ir.Constraints{
		"Mode":   {MaxLength: new(int64(8))},
		"Region": {MinLength: new(int64(2)), Pattern: "^[a-z]+$"},
		"Port":   {Min: new(ir.DecimalLiteral("1")), Max: new(ir.DecimalLiteral("65535"))},
		"Tags":   nil,
	} {
		enum, ok := doc.Types[componentID(name)].(*ir.Enum)
		require.True(t, ok, "%s is an enum; got %T", name, doc.Types[componentID(name)])
		assert.Equal(t, want, enum.Constraints, name)
	}
	tags, ok := doc.Types[componentID("Tags")].(*ir.Enum)
	require.True(t, ok)
	assert.Equal(t, ir.ReasonDegradedLowering, unmodeledEntry(t, tags.Unmodeled, "openapi:maxItems").Reason)
	mixed, ok := doc.Types[componentID("Mixed")].(*ir.Union)
	require.True(t, ok, "a mixed enum is a union of literals; got %T", doc.Types[componentID("Mixed")])
	assert.Equal(t, &ir.Constraints{MaxLength: new(int64(4))}, mixed.Constraints)
	assert.NotContains(t, mixed.Unmodeled, "openapi:maxLength")
}

// assertStringConstUnion pins what the compiler keeps of a union of string
// values for passes.ConstUnions to normalize (docs/compilers/openapi.md#string-const-union):
// the union, its variants naming the types each branch lowers to, a const's
// Literal holding what its branch says of its value, a constraint it has no
// home for included. A oneOf branch lowers to a union of its own, a branch
// naming a component to that component, and one naming another union's branch
// to the type that branch lowers to, as any $ref does.
func assertStringConstUnion(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	color, ok := doc.Types[componentID("Color")].(*ir.Union)
	require.True(t, ok, "the compiler keeps a oneOf of consts a union")
	require.Len(t, color.Variants, 2)
	red, ok := doc.Types[color.Variants[0].Type.Target].(*ir.Literal)
	require.True(t, ok)
	assert.Equal(t, ir.Value{Kind: ir.ValueString, String: "red"}, red.Value)
	assert.Equal(t, ir.Docs{Summary: "Red", Description: "The colour red."}, red.Docs)
	green, ok := doc.Types[color.Variants[1].Type.Target].(*ir.Literal)
	require.True(t, ok)
	assert.NotNil(t, green.Deprecation, "a branch's deprecation stays on its literal")

	for _, name := range []string{"Level", "Tier", "Size", "Fit", "Plan", "Direction", "Compass", "Shade", "Pinned"} {
		_, ok := doc.Types[componentID(name)].(*ir.Union)
		assert.True(t, ok, "%s lowers to a union", name)
	}
	direction, _ := doc.Types[componentID("Direction")].(*ir.Union)
	require.Len(t, direction.Variants, 2)
	_, ok = doc.Types[direction.Variants[0].Type.Target].(*ir.Union)
	assert.True(t, ok, "a oneOf branch lowers to a union of its own")
	size, _ := doc.Types[componentID("Size")].(*ir.Union)
	fit, _ := doc.Types[componentID("Fit")].(*ir.Union)
	require.NotEmpty(t, size.Variants)
	require.NotEmpty(t, fit.Variants)
	assert.Equal(t, size.Variants[0].Type.Target, fit.Variants[0].Type.Target,
		"a $ref naming another union's branch names the type it lowers to")
	shade, _ := doc.Types[componentID("Shade")].(*ir.Union)
	require.Len(t, shade.Variants, 2)
	assert.Equal(t, componentID("Light"), shade.Variants[1].Type.Target)
	pinned, _ := doc.Types[componentID("Pinned")].(*ir.Union)
	require.Len(t, pinned.Variants, 2)
	a, ok := doc.Types[pinned.Variants[0].Type.Target].(*ir.Literal)
	require.True(t, ok)
	assert.Contains(t, a.Unmodeled, "openapi:pattern", "the Literal keeps the constraint it has no home for")
}

func assertEnumNumeric(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	enum, ok := doc.Types[componentID("BigCodes")].(*ir.Enum)
	require.True(t, ok)
	assert.Equal(t, ir.PrimitiveInteger, enum.ValueType)
	require.Len(t, enum.Members, 2)
	assert.Equal(t, ir.ValueNumber, enum.Members[1].Value.Kind)
	// DecimalLiteral member value preserves the full 64-bit integer.
	assert.Equal(t, ir.DecimalLiteral("9007199254740993"), enum.Members[1].Value.Number)

	sized, ok := doc.Types[componentID("SizedCodes")].(*ir.Enum)
	require.True(t, ok)
	assert.Equal(t, ir.PrimitiveInt64, sized.ValueType)
	assert.NotContains(t, sized.Unmodeled, "openapi:format", "ValueType holds the format")

	oversized, ok := doc.Types[componentID("OversizedCodes")].(*ir.Enum)
	require.True(t, ok)
	assert.Equal(t, ir.PrimitiveInteger, oversized.ValueType, "no int8 holds 1000")
	assert.Contains(t, oversized.Unmodeled, "openapi:format")
}

// assertTypeArrayNumeric pins that a type array's union admits what the array
// does: one naming integer and number is inclusive, as every integer is a number.
func assertTypeArrayNumeric(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	for name, want := range map[string]bool{"Measure": false, "Sized": false, "Label": true} {
		union, ok := doc.Types[componentID(name)].(*ir.Union)
		require.True(t, ok, name)
		require.Len(t, union.Variants, 2, name)
		assert.Equal(t, want, union.Exclusive, name)
	}
}

// assertTypeArrayBounds pins each value bound beside a type array on the variant
// whose type it applies to, a Scalar of its own at <pointer>/type/<index>, none
// on the variant it does not, a format paired with one listed type on that
// variant alone, a length of the text it is written as kept verbatim there,
// one no listed type takes kept on the union, and nothing on the property
// carrying one, a bound on an entry beside it included.
func assertTypeArrayBounds(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	variantOf := func(name string, i int) ir.TypeDef {
		union, ok := doc.Types[componentID(name)].(*ir.Union)
		require.True(t, ok, name)
		require.Len(t, union.Variants, 2, name)
		return doc.Types[union.Variants[i].Type.Target]
	}
	held := func(name string, i int) *ir.Constraints {
		sc, ok := variantOf(name, i).(*ir.Scalar)
		require.True(t, ok, "%s variant %d is a Scalar of its own", name, i)
		assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/"+name+"/type/"+string(rune('0'+i))), sc.ID)
		return sc.Constraints
	}
	one, two := ir.DecimalLiteral("1"), ir.DecimalLiteral("2")
	assert.Equal(t, &ir.Constraints{Min: &one}, held("Measure", 0))
	assert.Equal(t, &ir.Constraints{Min: &one}, held("Measure", 1))
	assert.Equal(t, &ir.Constraints{Min: &two}, held("Mixed", 0))
	assert.Equal(t, &ir.Constraints{MaxLength: new(int64(3))}, held("Mixed", 1))
	assert.Equal(t, &ir.Constraints{MaxLength: new(int64(2))}, held("OnBranch", 1))
	assert.Empty(t, doc.Types[componentID("OnBranch")].Common().Unmodeled, "the entry flattened")
	assert.Equal(t, ir.PrimitiveInteger, primitiveOf(t, variantOf("Dated", 0)))
	assert.Nil(t, held("Dated", 1), "a length of a date's text bounds no date")
	dated, ok := variantOf("Dated", 1).(*ir.Scalar)
	require.True(t, ok)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveDate), dated.Base.Target, "the string variant takes the date")
	assert.Equal(t, ir.ReasonUnimplemented, unmodeledEntry(t, dated.Unmodeled, "openapi:minLength").Reason, "and keeps the length verbatim")
	assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, "openapi/unmodeled-construct", "/components/schemas/Dated/minLength"))

	untaken := doc.Types[componentID("Untaken")]
	assert.Equal(t, ir.RawValue("1"), unmodeledEntry(t, untaken.Common().Unmodeled, "openapi:minProperties").Value)
	assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, "openapi/degraded-construct", "/components/schemas/Untaken"))
	assert.Len(t, diags, 2, "%+v", diags)

	holder, ok := doc.Types[componentID("Holder")].(*ir.Model)
	require.True(t, ok)
	either, ok := propertyByWire(holder, "either")
	require.True(t, ok)
	assert.Nil(t, either.Constraints, "a carrier of a type array holds no bound")
}

// primitiveOf returns the primitive td is, failing on any other node.
func primitiveOf(t *testing.T, td ir.TypeDef) ir.PrimitiveKind {
	t.Helper()
	primitive, ok := td.(*ir.Primitive)
	require.True(t, ok, "got %T", td)
	return primitive.PrimitiveKind
}

// assertEmptyEnum covers `enum: []`: legal JSON Schema whose value space holds
// no member, so the position accepts no instance. The IR says that exactly,
// since a closed Enum admits its members and nothing else. Reading the keyword
// off `len(enum) > 0` cannot tell an empty list from an absent one, so the
// position would widen to what its siblings admit (GitHub #278). Holder's
// `colour` is in the corpus so that a change reaching every enum, not only the
// empty one, reddens this.
func assertEmptyEnum(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	empty := map[string]ir.PrimitiveKind{
		"Nothing":          ir.PrimitiveString,
		"Bare":             ir.PrimitiveAny,
		"BesideProperties": ir.PrimitiveAny,
		"BesideAllOf":      ir.PrimitiveAny,
	}
	for name, valueType := range empty {
		enum, ok := doc.Types[componentID(name)].(*ir.Enum)
		require.True(t, ok, "%s lowers to an Enum, got %T", name, doc.Types[componentID(name)])
		assert.True(t, enum.Closed, "%s admits its members and nothing else", name)
		assert.Empty(t, enum.Members, "%s declares no member", name)
		assert.Equal(t, valueType, enum.ValueType,
			"%s takes the declared scalar type where one is written", name)
		assert.Equal(t, []ir.Severity{ir.SeverityWarning},
			diagsAt(diags, "openapi/empty-enum", "/components/schemas/"+name),
			"%s is reported once, since nobody writes an empty member list on purpose", name)
	}

	// An Enum has no home for a property set, so what the empty enum is written
	// beside stays verbatim rather than being traded for it; a $ref to a schema
	// the empty enum lies within says its own, so nothing of it is kept.
	properties := unmodeledEntry(t, doc.Types[componentID("BesideProperties")].Common().Unmodeled, "openapi:properties")
	assert.Equal(t, ir.ReasonDegradedLowering, properties.Reason)
	assert.JSONEq(t, `{"x":{"type":"string"}}`, string(properties.Value))
	assert.Empty(t, doc.Types[componentID("BesideAllOf")].Common().Unmodeled)

	holder, ok := doc.Types[componentID("Holder")].(*ir.Model)
	require.True(t, ok)
	colour, ok := propertyByWire(holder, "colour")
	require.True(t, ok)
	populated, ok := doc.Types[colour.Type.Target].(*ir.Enum)
	require.True(t, ok, "a populated enum beside the degenerate ones is unaffected")
	require.Len(t, populated.Members, 2)
	assert.Equal(t, ir.PrimitiveString, populated.ValueType)
	assert.Empty(t, diagsAt(diags, "openapi/empty-enum", "/components/schemas/Holder/properties/colour"),
		"and reports nothing")
}

// assertMissingArrayItems pins that a 3.0 schema writing type array and no
// items is reported once, at its own pointer, wherever it sits and whatever it
// lowers to: Choice is a union of literals (GitHub #650). Copy's $ref names
// Holder's property coordinate and is declared first, so the property is
// lowered twice. Holder's typed and empty arrays write items, so the list is
// every report the document draws.
func assertMissingArrayItems(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	var got []string
	for _, diagnostic := range diags {
		if diagnostic.Code == "openapi/missing-array-items" {
			assert.Equal(t, ir.SeverityWarning, diagnostic.Severity, "at %s", diagnostic.Provenance.Pointer)
			got = append(got, string(diagnostic.Provenance.Pointer))
		}
	}
	slices.Sort(got)
	assert.Equal(t, []string{
		"/components/schemas/Bare",
		"/components/schemas/Choice",
		"/components/schemas/Holder/properties/tags",
		"/paths/~1things/get/parameters/0/schema",
	}, got)

	bare, ok := doc.Types[componentID("Bare")].(*ir.List)
	require.True(t, ok, "Bare still lowers to a List, got %T", doc.Types[componentID("Bare")])
	assert.Equal(t, ir.TypeID("type/primitive/any"), bare.ElementType.Target, "over the top type")
}

func assertScalarFormat(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	model, ok := doc.Types[componentID("Holder")].(*ir.Model)
	require.True(t, ok)
	color, ok := propertyByWire(model, "color")
	require.True(t, ok)
	sc, ok := doc.Types[color.Type.Target].(*ir.Scalar)
	require.True(t, ok, "unknown format hoists a named Scalar")
	require.NotNil(t, sc.Encoding)
	assert.Equal(t, "hex-color", sc.Encoding.Name)
	require.NotNil(t, sc.Base)
	assert.Equal(t, ir.TypeID("type/primitive/string"), sc.Base.Target)
	assert.False(t, color.Secret, "an ordinary format asks for no redaction")
	// The bound survives the hoist the unknown format forced (GitHub #147).
	require.NotNil(t, sc.Constraints, "the hoisted format scalar carries its own bounds")
	require.NotNil(t, sc.Constraints.MinLength)
	assert.Equal(t, int64(4), *sc.Constraints.MinLength)

	// format: password asks for the value to be redacted and names no shape, so
	// a property whose schema owns no node holds it, and its type is the bare
	// string's (secret-format covers every other position).
	token, ok := propertyByWire(model, "token")
	require.True(t, ok)
	assert.True(t, token.Secret)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), token.Type.Target)

	assertSelectedPrimitives(t, doc, model)

	// A float format on an integer admits only integral values, which no
	// primitive narrower than integer holds, so it hoists over integer.
	whole, ok := propertyByWire(model, "whole")
	require.True(t, ok)
	ws, ok := doc.Types[whole.Type.Target].(*ir.Scalar)
	require.True(t, ok, "a pairing no primitive holds hoists a Scalar")
	require.NotNil(t, ws.Base)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveInteger), ws.Base.Target)
	require.NotNil(t, ws.Encoding)
	assert.Equal(t, "double", ws.Encoding.Name)

	// time is an RFC 3339 full-time, whose offset the time primitive does not
	// hold, so it keeps its format on a Scalar over string.
	opens, ok := propertyByWire(model, "opens")
	require.True(t, ok)
	ts, ok := doc.Types[opens.Type.Target].(*ir.Scalar)
	require.True(t, ok, "time selects no primitive, so it hoists a Scalar")
	require.NotNil(t, ts.Base)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), ts.Base.Target)
	require.NotNil(t, ts.Encoding)
	assert.Equal(t, "time", ts.Encoding.Name)

	// A number's format on a string: the number is the Base, and the string it
	// travels as the WireType, as byte puts bytes and its string.
	for wire, base := range map[string]ir.PrimitiveKind{"id": ir.PrimitiveInt64, "price": ir.PrimitiveDecimal} {
		property, found := propertyByWire(model, wire)
		require.True(t, found, wire)
		ns, isScalar := doc.Types[property.Type.Target].(*ir.Scalar)
		require.True(t, isScalar, "%s hoists a Scalar", wire)
		require.NotNil(t, ns.Base)
		assert.Equal(t, ir.PrimitiveTypeID(base), ns.Base.Target, wire)
		require.NotNil(t, ns.Encoding)
		require.NotNil(t, ns.Encoding.WireType, wire)
		assert.Equal(t, ir.Encoding{Name: "string", WireType: &ir.TypeRef{Target: ir.PrimitiveTypeID(ir.PrimitiveString)}},
			*ns.Encoding, wire)
	}

	assertEncodedFormats(t, doc, model)
}

// assertEncodedFormats pins the registered formats whose value is of another
// primitive than the JSON type they are written on: each hoists a Scalar over
// that primitive under the encoding the IR names its text by, the JSON type in
// WireType where the primitive's own spelling does not say it, and the bounds
// written beside it kept (docs/compilers/openapi.md#string-formats,
// docs/compilers/openapi.md#numeric-formats).
func assertEncodedFormats(t *testing.T, doc *ir.Document, model *ir.Model) {
	t.Helper()
	wire := func(primitiveKind ir.PrimitiveKind) *ir.TypeRef {
		return &ir.TypeRef{Target: ir.PrimitiveTypeID(primitiveKind)}
	}
	for wireName, want := range map[string]struct {
		base ir.PrimitiveKind
		enc  ir.Encoding
	}{
		"thumbprint": {ir.PrimitiveBytes, ir.Encoding{Name: "base64url", WireType: wire(ir.PrimitiveString)}},
		"modified":   {ir.PrimitiveDatetimeOffset, ir.Encoding{Name: "http-date"}},
		"resetAt":    {ir.PrimitiveDatetimeOffset, ir.Encoding{Name: "unixTimestamp", WireType: wire(ir.PrimitiveInteger)}},
		"seenAt":     {ir.PrimitiveDatetimeOffset, ir.Encoding{Name: "unixTimestamp", WireType: wire(ir.PrimitiveNumber)}},
		"issuedAt":   {ir.PrimitiveDatetimeOffset, ir.Encoding{Name: "unixTimestamp", WireType: wire(ir.PrimitiveString)}},
	} {
		t.Run(wireName, func(t *testing.T) {
			property, ok := propertyByWire(model, wireName)
			require.True(t, ok, "the property is declared")
			sc, ok := doc.Types[property.Type.Target].(*ir.Scalar)
			require.True(t, ok, "the format hoists a Scalar")
			require.NotNil(t, sc.Base)
			assert.Equal(t, ir.PrimitiveTypeID(want.base), sc.Base.Target, "over the primitive the value is")
			require.NotNil(t, sc.Encoding)
			assert.Empty(t, cmp.Diff(want.enc, *sc.Encoding), "under the encoding the IR names")
		})
	}
	modified, ok := propertyByWire(model, "modified")
	require.True(t, ok)
	sc, ok := doc.Types[modified.Type.Target].(*ir.Scalar)
	require.True(t, ok)
	assert.Nil(t, sc.Constraints, "a length of the text an instant is written as bounds no instant")
	minLength := unmodeledEntry(t, sc.Unmodeled, "openapi:minLength")
	assert.Equal(t, ir.ReasonUnimplemented, minLength.Reason, "the Scalar keeps it verbatim")
	assert.Equal(t, ir.RawValue("29"), minLength.Value)
	resetAt, ok := propertyByWire(model, "resetAt")
	require.True(t, ok)
	seconds, ok := doc.Types[resetAt.Type.Target].(*ir.Scalar)
	require.True(t, ok)
	assert.Nil(t, seconds.Constraints, "a minimum of the seconds an instant is written as bounds no instant")
	minimum := unmodeledEntry(t, seconds.Unmodeled, "openapi:minimum")
	assert.Equal(t, ir.ReasonUnimplemented, minimum.Reason, "the Scalar keeps it verbatim")
	assert.Equal(t, ir.RawValue("0"), minimum.Value)
}

// assertSelectedPrimitives pins the table's pairings this spec writes: each
// selects a shared primitive, an integer width whichever numeric type carries
// it, and so holds no node of its own. The primitive node has to be interned
// too, or the reference would dangle.
func assertSelectedPrimitives(t *testing.T, doc *ir.Document, model *ir.Model) {
	t.Helper()
	for wire, want := range map[string]ir.PrimitiveKind{
		"small":  ir.PrimitiveInt8,
		"count":  ir.PrimitiveUint32,
		"i16":    ir.PrimitiveInt16,
		"i32":    ir.PrimitiveInt32,
		"i64":    ir.PrimitiveInt64,
		"u8":     ir.PrimitiveUint8,
		"u16":    ir.PrimitiveUint16,
		"u64":    ir.PrimitiveUint64,
		"f32":    ir.PrimitiveFloat32,
		"f64":    ir.PrimitiveFloat64,
		"amount": ir.PrimitiveDecimal,
		"big":    ir.PrimitiveDecimal128,
		"at":     ir.PrimitiveDatetimeOffset,
		"starts": ir.PrimitiveDatetime,
		"closes": ir.PrimitiveTime,
		"ttl":    ir.PrimitiveDuration,
	} {
		t.Run(wire, func(t *testing.T) {
			property, ok := propertyByWire(model, wire)
			require.True(t, ok, "the property is declared")
			assert.Equal(t, ir.PrimitiveTypeID(want), property.Type.Target, "it selects the shared primitive")
			primitive, ok := doc.Types[property.Type.Target].(*ir.Primitive)
			require.True(t, ok, "the primitive is interned")
			assert.Equal(t, want, primitive.PrimitiveKind, "the node is the primitive it selects")
		})
	}
}

// assertSecretFormat pins where `format: password` lands at every position the
// compiler reaches: Sensitive on the node a position owns, whatever its kind;
// Property.Secret at a property or header owning none; and verbatim on a
// parameter, which has no field. It reads the nodes rather than the golden's
// bytes, so a fact that moved to another carrier still fails (GitHub #579).
func assertSecretFormat(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	pw := requireSensitiveAlias(t, doc, componentID("Pw"), ir.PrimitiveTypeID(ir.PrimitiveString), "component schema")
	require.NotNil(t, pw.Constraints, "the bound written beside the format stays on the node")
	assert.Equal(t, new(int64(8)), pw.Constraints.MinLength)

	assertSecretCarriers(t, doc)
	assertSecretNodes(t, doc)
	assertSecretOperation(t, doc, diags)

	// The guard: a bare string keeps the shared primitive, and a shared node
	// never carries one declaration's annotations (GitHub #116).
	plain, ok := propertyByWire(secretModel(t, doc, "Login"), "plain")
	require.True(t, ok)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), plain.Type.Target)
	assert.False(t, plain.Secret)
	assert.False(t, doc.Types[ir.PrimitiveTypeID(ir.PrimitiveString)].Common().Sensitive)
	assert.False(t, doc.Types[componentID("Plain")].Common().Sensitive, "a referent beside which a use wrote it")
}

// assertSecretCarriers covers the properties of Login that own no node, where
// Property.Secret is the home, and the wrappers whose type reaches the
// Sensitive node instead.
func assertSecretCarriers(t *testing.T, doc *ir.Document) {
	t.Helper()
	login := secretModel(t, doc, "Login")
	for _, tc := range []struct {
		wire   string
		target ir.TypeID
	}{
		{"inline", ir.PrimitiveTypeID(ir.PrimitiveString)},
		{"pin", ir.PrimitiveTypeID(ir.PrimitiveInteger)},
		{"viaRef", componentID("Pw")},      // inherited from the referent, as deprecated is
		{"viaAlias", componentID("Chain")}, // from the end of the $ref chain
		{"beside", componentID("Plain")},   // written beside the $ref, binding the use
		{"refined", componentID("Plain")},  // beside an allOf refining the $ref, or in an entry of it
		{"inBranch", componentID("Plain")},
		{"wrapped", componentID("Pw")}, // an allOf over a string is a use of it, inheriting as viaRef does
	} {
		property, ok := propertyByWire(login, tc.wire)
		require.True(t, ok, tc.wire)
		assert.True(t, property.Secret, "%s: the property is the carrier", tc.wire)
		assert.Equal(t, tc.target, property.Type.Target, "%s: the redaction names no shape", tc.wire)
	}
	inline, ok := propertyByWire(login, "inline")
	require.True(t, ok)
	assert.Equal(t, "shown on the property", inline.Docs.Description, "no node takes the docs away")

	// A wrapper's own schema writes no redaction; its type reaches the node
	// that does, along a nullable reference or a Base.
	nullable, ok := propertyByWire(login, "nullable")
	require.True(t, ok)
	assert.False(t, nullable.Secret, "the node holds it, not a copy on the use")
	assert.Equal(t, ir.TypeRef{Target: componentID("Pw"), Nullable: true}, nullable.Type)
	chain, ok := doc.Types[componentID("Chain")].(*ir.Scalar)
	require.True(t, ok, "an alias component is a Scalar")
	require.NotNil(t, chain.Base)
	assert.Equal(t, componentID("Pw"), chain.Base.Target)

	// A property whose schema owns a node leaves the redaction on it.
	pick, ok := propertyByWire(login, "pick")
	require.True(t, ok)
	assert.False(t, pick.Secret, "one home per declaration")
	assert.Equal(t, ir.KindEnum, requireSensitive(t, doc, pick.Type.Target, "enum property").Kind())
}

// assertSecretNodes covers the positions with no carrier: each owns a node, an
// alias over the bare type where the shape alone would own none.
func assertSecretNodes(t *testing.T, doc *ir.Document) {
	t.Helper()
	arr, ok := propertyByWire(secretModel(t, doc, "Login"), "arr")
	require.True(t, ok)
	list, ok := doc.Types[arr.Type.Target].(*ir.List)
	require.True(t, ok)
	items := requireSensitiveAlias(t, doc, list.ElementType.Target, ir.PrimitiveTypeID(ir.PrimitiveString), "array items")
	require.NotNil(t, items.Constraints)
	assert.Equal(t, new(int64(64)), items.Constraints.MaxLength)

	bag := secretModel(t, doc, "Bag")
	require.NotNil(t, bag.AdditionalProperties)
	requireSensitiveAlias(t, doc, bag.AdditionalProperties.Value.Target, ir.PrimitiveTypeID(ir.PrimitiveString), "additionalProperties")
	require.Len(t, bag.AdditionalProperties.Patterns, 1)
	requireSensitiveAlias(t, doc, bag.AdditionalProperties.Patterns[0].Value.Target, ir.PrimitiveTypeID(ir.PrimitiveString),
		"patternProperties")

	pair, ok := doc.Types[componentID("Pair")].(*ir.Tuple)
	require.True(t, ok)
	require.Len(t, pair.ElementTypes, 1)
	requireSensitiveAlias(t, doc, pair.ElementTypes[0].Target, ir.PrimitiveTypeID(ir.PrimitiveString), "prefixItems")

	tokens, ok := doc.Types[componentID("Tokens")].(*ir.List)
	require.True(t, ok)
	requireSensitiveAlias(t, doc, tokens.ElementType.Target, componentID("Plain"), "items beside a $ref")

	either, ok := doc.Types[componentID("Either")].(*ir.Union)
	require.True(t, ok)
	require.Len(t, either.Variants, 2)
	requireSensitiveAlias(t, doc, either.Variants[0].Type.Target, ir.PrimitiveTypeID(ir.PrimitiveString), "union branch")
	assert.False(t, either.Sensitive, "the branch is redacted, not the union")

	assert.Equal(t, ir.KindLiteral, requireSensitive(t, doc, componentID("Code"), "const").Kind())
	requireSensitiveAlias(t, doc, componentID("Opaque"), ir.PrimitiveTypeID(ir.PrimitiveAny), "untyped")
	encoded, ok := requireSensitive(t, doc, componentID("Encoded"), "beside contentEncoding").(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, encoded.Encoding)
	assert.Equal(t, "base64", encoded.Encoding.Name, "contentEncoding alone names the encoding")
}

// assertSecretOperation covers the parameters, bodies and headers.
func assertSecretOperation(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	t.Helper()
	operation, ok := operationByName(doc, "login")
	require.True(t, ok)

	token, ok := openapitest.ParamBySource(operation, "X-Token")
	require.True(t, ok)
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), token.Type.Target, "a parameter owns no node for it")
	assert.Equal(t, "the session token", token.Docs.Description)
	assert.True(t, token.Secret, "a parameter is a property's kind of carrier (GitHub #578)")
	assert.NotContains(t, token.Unmodeled, "openapi:format", "the field holds it")
	assert.Empty(t, diagsAt(diags, "openapi/degraded-construct", "/paths/~1login/post/parameters/0/schema/format"))
	key, ok := openapitest.ParamBySource(operation, "api_key")
	require.True(t, ok)
	assert.Equal(t, componentID("Pw"), key.Type.Target, "the redaction names no shape")
	assert.True(t, key.Secret, "inherited from the referent, as at a property")
	assert.NotContains(t, key.Unmodeled, "openapi:format")

	stringType := ir.PrimitiveTypeID(ir.PrimitiveString)
	requireSensitiveAlias(t, doc, openapitest.BodyTarget(t, operation.Request), stringType, "request content schema")
	require.Len(t, operation.Responses, 1)
	requireSensitiveAlias(t, doc, openapitest.BodyTarget(t, operation.Responses[0].Payload), stringType, "response content schema")

	require.Len(t, operation.Responses[0].Headers, 2)
	header := operation.Responses[0].Headers[0]
	assert.True(t, header.Secret, "a header is a property carrier")
	assert.Equal(t, ir.PrimitiveTypeID(ir.PrimitiveString), header.Type.Target)
	assert.Equal(t, ir.TypeRef{Target: componentID("Pw"), Nullable: true}, operation.Responses[0].Headers[1].Type)
}

// secretModel returns the secret-format component name as a Model.
func secretModel(t *testing.T, doc *ir.Document, name string) *ir.Model {
	t.Helper()
	model, ok := doc.Types[componentID(name)].(*ir.Model)
	require.True(t, ok, "%s is a model", name)
	return model
}

// requireSensitive requires the node at id to exist and be Sensitive.
func requireSensitive(t *testing.T, doc *ir.Document, id ir.TypeID, position string) ir.TypeDef {
	t.Helper()
	node, ok := doc.Types[id]
	require.True(t, ok, "%s: nothing is interned at %s", position, id)
	assert.True(t, node.Common().Sensitive, "%s: whole-type redaction", position)
	return node
}

// requireSensitiveAlias requires the node at id to be a Sensitive alias: the
// Scalar over base a position owns where its shape alone is that shared base,
// with no encoding, since a redaction is none.
func requireSensitiveAlias(t *testing.T, doc *ir.Document, id, base ir.TypeID, position string) *ir.Scalar {
	t.Helper()
	sc, ok := requireSensitive(t, doc, id, position).(*ir.Scalar)
	require.True(t, ok, "%s: a Scalar", position)
	require.NotNil(t, sc.Base, "%s: a base", position)
	assert.Equal(t, base, sc.Base.Target, "%s: over its shape", position)
	assert.Nil(t, sc.Encoding, "%s: the redaction is no encoding", position)
	return sc
}

// assertXMLHints covers the XML wire shape, whose hints attach at two carriers
// with different scopes: a type node holds the root element shape, a property
// holds a per-use override. A position that owns a node keeps them there, so
// which carrier a hint lands on follows what the position lowered to.
func assertXMLHints(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	book, ok := doc.Types[componentID("Book")].(*ir.Model)
	require.True(t, ok)
	require.NotNil(t, book.XML)
	assert.Equal(t, ir.XMLHints{Name: "book", Namespace: "urn:example:books", Prefix: "bk"}, *book.XML)

	isbn, ok := propertyByWire(book, "isbn")
	require.True(t, ok)
	require.NotNil(t, isbn.XML, "a scalar property has no node of its own, so the property carries them")
	assert.Equal(t, ir.XMLHints{Namespace: "urn:example:books", Prefix: "bk", Attribute: new(true)},
		*isbn.XML, "attribute is kept as written, NodeType holding only 3.2's nodeType")

	lang, ok := doc.Types[componentID("Lang")].(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, lang.XML)
	assert.Equal(t, new(true), lang.XML.Attribute, "a type declares its node an attribute")
	inherited, ok := propertyByWire(book, "lang")
	require.True(t, ok)
	assert.Nil(t, inherited.XML, "a property writing no xml takes its type's hints whole")
	overridden, ok := propertyByWire(book, "title")
	require.True(t, ok)
	require.NotNil(t, overridden.XML)
	assert.Equal(t, ir.XMLHints{Attribute: new(false)}, *overridden.XML,
		"a declared false beside the $ref is kept, so it overrides the type's true field by field")

	authors, ok := propertyByWire(book, "authors")
	require.True(t, ok)
	assert.Nil(t, authors.XML, "an array owns a node, which is where its hints go")
	list, ok := doc.Types[authors.Type.Target].(*ir.List)
	require.True(t, ok)
	require.NotNil(t, list.XML)
	assert.Equal(t, new(true), list.XML.Wrapped, "wrapping is a property of the collection")
	element, ok := doc.Types[list.ElementType.Target]
	require.True(t, ok)
	require.NotNil(t, element.Common().XML)
	assert.Equal(t, "author", element.Common().XML.Name)
}

func assertEncodingByte(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	model, ok := doc.Types[componentID("Holder")].(*ir.Model)
	require.True(t, ok)
	require.Len(t, model.Properties, 1)
	sc, ok := doc.Types[model.Properties[0].Type.Target].(*ir.Scalar)
	require.True(t, ok)
	require.NotNil(t, sc.Encoding)
	assert.Equal(t, "base64", sc.Encoding.Name)
	require.NotNil(t, sc.Encoding.WireType)
	assert.Equal(t, ir.TypeID("type/primitive/string"), sc.Encoding.WireType.Target)
	require.NotNil(t, sc.Base)
	assert.Equal(t, ir.TypeID("type/primitive/bytes"), sc.Base.Target)

	// A scalar that hoists a node because of its format must keep the bounds it
	// wrote beside it: owning the pointer is what stops the shared alias path
	// attaching them afterwards (GitHub #147). A length of the base64 text is
	// no bound of the bytes, so it keeps them verbatim
	// (docs/ir/constraints.md#constraints).
	assert.Nil(t, sc.Constraints, "the bytes' Constraints hold no length of their text")
	for keyword, want := range map[string]string{"minLength": "5", "maxLength": "9"} {
		kept := unmodeledEntry(t, sc.Unmodeled, "openapi:"+keyword)
		assert.Equal(t, ir.RawValue(want), kept.Value, "the hoisted byte scalar keeps its own bounds")
		assert.Equal(t, ir.ReasonUnimplemented, kept.Reason, keyword)
	}
}

// assertXMLNodeType32 pins GitHub #615's xml.nodeType: ir.XMLHints.NodeType
// already existed and its GoDoc already named the version, so the fix is the
// wiring, and the dialect's key is no longer reported as undefined.
func assertXMLNodeType32(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	report, ok := doc.Types[componentID("Report")].(*ir.Model)
	require.True(t, ok)
	id, ok := propertyByWire(report, "id")
	require.True(t, ok)
	require.NotNil(t, id.XML)
	assert.Equal(t, "attribute", id.XML.NodeType)

	body, ok := propertyByWire(report, "body")
	require.True(t, ok)
	require.NotNil(t, body.XML)
	assert.Equal(t, "text", body.XML.NodeType)
	assert.Equal(t, "B", body.XML.Name, "the object's other fields still lower as they did")
	assert.Equal(t, "p", body.XML.Prefix)

	assert.Empty(t, diagsAt(diags, diag.UnknownObjectKey, "/components/schemas/Report/properties/id/xml/nodeType"),
		"a key 3.2 defines is not an undefined key")
}

// assertSecretInference pins the secret policy at each use of its case: a
// parameter, a response header and a member whose name ends in a credential's
// and whose value is text or bytes are redacted and marked; one ending in
// another word, one of another type, and one the document marks either way,
// at the use or on its $ref's target, keep what it says.
func assertSecretInference(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	operation, ok := operationByName(doc, "listLogs")
	require.True(t, ok)
	for name, inferred := range map[string]bool{
		"R2-Secret-Access-Key": true, "api_key": true, "R2-Access-Key-Id": false, "page_token": false, "password": false,
	} {
		parameter, ok := openapitest.ParamBySource(operation, name)
		require.True(t, ok, name)
		assert.Equal(t, inferred, parameter.Secret, name)
		assert.Equal(t, inferred, parameter.Provenance.Inferred == openapi.SecretInferenceHeuristic, "%s marked", name)
	}
	require.Len(t, operation.Responses, 1)
	for wire, inferred := range map[string]bool{"X-Auth-Token": true, "X-Token-Type": false} {
		header, ok := headerByWire(operation.Responses[0].Headers, wire)
		require.True(t, ok, wire)
		assert.Equal(t, inferred, header.Secret, wire)
		assert.Equal(t, inferred, header.Provenance.Inferred == openapi.SecretInferenceHeuristic, "%s marked", wire)
	}
	creds := secretModel(t, doc, "Credentials")
	for wire, tc := range map[string]struct{ secret, marked bool }{
		"client_secret": {true, true}, "privateKey": {true, true}, "session_token": {true, false},
		"secret_id": {false, false}, "has_password": {false, false}, "secret": {false, false},
		"refresh_token": {false, false}, "access_key": {true, true},
		// An HTTP-date is an instant, no text or bytes
		// (docs/compilers/openapi.md#string-formats).
		"bearer_token": {false, false},
	} {
		property, ok := propertyByWire(creds, wire)
		require.True(t, ok, wire)
		assert.Equal(t, tc.secret, property.Secret, wire)
		assert.Equal(t, tc.marked, property.Provenance.Inferred == openapi.SecretInferenceHeuristic, "%s marked", wire)
	}
}
