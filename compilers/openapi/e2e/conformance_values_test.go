// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package e2e_test

import (
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

func assertDefaults(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	model := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("S")])
	property := requireProperty(t, model, "n")
	require.NotNil(t, property.Default)
	assert.Equal(t, ir.ValueNumber, property.Default.Kind)
	assert.Equal(t, ir.DecimalLiteral("9007199254740993"), property.Default.Number)

	// A declaration-site default reaches the referencing property, and the
	// declaration keeps it verbatim because the type node has no field for it.
	viaRef := requireProperty(t, model, "viaRef")
	require.NotNil(t, viaRef.Default, "the referent's default binds the reference site")
	assert.Equal(t, ir.DecimalLiteral("41"), viaRef.Default.Number)

	decl := openapitest.RequireKind[*ir.Scalar](t, doc.Types[componentID("DeclaredDefault")])
	entry := openapitest.RequireEntry(t, decl.Unmodeled, "openapi:default", "the declaration's own default is kept")
	assert.Equal(t, ir.ReasonUnimplemented, entry.Reason)
	assert.JSONEq(t, `41`, string(entry.Value))

	assertNonScalarDefaults(t, model)
}

// assertNonScalarDefaults pins the Value payloads a default reaches beyond string
// and number: a boolean, a null, a base64 !!binary scalar, and a sequence. Each
// but the null, which has none, selects a different payload field, and Kind is
// what says which one carries meaning.
func assertNonScalarDefaults(t *testing.T, model *ir.Model) {
	t.Helper()
	flag := requireProperty(t, model, "flag")
	assert.Equal(t, &ir.Value{Kind: ir.ValueBool, Bool: true}, flag.Default)

	cleared := requireProperty(t, model, "cleared")
	assert.Equal(t, &ir.Value{Kind: ir.ValueNull}, cleared.Default, "a written null is a default, not the absence of one")
	assert.True(t, cleared.Type.Nullable, "and the type admits it")

	blob := requireProperty(t, model, "blob")
	require.NotNil(t, blob.Default)
	assert.Equal(t, ir.ValueBytes, blob.Default.Kind)
	assert.Equal(t, []byte("hi"), blob.Default.Bytes, "a !!binary default is decoded, not kept as text")

	list := requireProperty(t, model, "list")
	require.NotNil(t, list.Default)
	assert.Equal(t, ir.ValueList, list.Default.Kind)
	require.Len(t, list.Default.List, 2)
	assert.Equal(t, ir.DecimalLiteral("1"), list.Default.List[0].Number)
	assert.Equal(t, ir.DecimalLiteral("2"), list.Default.List[1].Number)
}

// assertYAMLTimestampScalars covers a YAML 1.1 quirk: an unquoted date like
// 2021-01-01 resolves to tag !!timestamp, not !!str. It must survive as the
// literal string everywhere OpenAPI's JSON data model can carry one — enum,
// const, a property default, a schema-level example, a media-type example, and
// a string field (GitHub #1280) — with nothing dropped or degraded to null.
//
// "Everywhere" spans both channels a date can land in. It used to mean only the
// ir.Value one, and the raw-JSON one went on rewriting a date to RFC 3339 with
// this fixture green (GitHub #242); assertRawPreservedDates is the other half.
func assertYAMLTimestampScalars(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	// R's `not` announces the validation-only carve-out. That is the only notice
	// any site here is allowed to say, and it is not about a date: one that was
	// dropped or degraded reports itself as a warning, which is what this fixture
	// exists to catch.
	for _, diagnostic := range diags {
		assert.Equal(t, ir.SeverityInfo, diagnostic.Severity,
			"every unquoted date converts cleanly; nothing is dropped or degraded: %+v", diagnostic)
		assert.Equal(t, "openapi/validation-only-keyword", diagnostic.Code,
			"the validation-only carve-out is the only other notice this fixture expects: %+v", diagnostic)
	}

	enum := openapitest.RequireKind[*ir.Enum](t, doc.Types[componentID("D")],
		"D stays a closed Enum of the real dates, not a union of null literals")
	assert.Equal(t, ir.PrimitiveDate, enum.ValueType)
	require.Len(t, enum.Members, 2)
	assert.Equal(t, ir.Value{Kind: ir.ValueString, String: "2021-01-01"}, enum.Members[0].Value)
	assert.Equal(t, ir.Value{Kind: ir.ValueString, String: "2022-02-02"}, enum.Members[1].Value)

	literal := openapitest.RequireKind[*ir.Literal](t, doc.Types[componentID("K")],
		"K's const hoists a real Literal, not the schemaless top type")
	assert.Equal(t, ir.Value{Kind: ir.ValueString, String: "2021-01-01"}, literal.Value)

	model := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("S")])
	require.Len(t, model.Properties, 1)
	property := model.Properties[0]
	assert.Equal(t, &ir.Value{Kind: ir.ValueString, String: "2021-01-01"}, property.Default,
		"the property default is preserved")
	require.Len(t, property.Examples, 1, "the schema-level example is preserved")
	assert.Equal(t, &ir.Value{Kind: ir.ValueString, String: "2021-01-01"}, property.Examples[0].Value)

	operation := openapitest.FindOperation(t, doc, "getItem")
	require.NotNil(t, operation.Responses[0].Payload)
	require.Len(t, operation.Responses[0].Payload.Contents, 1)
	mediaExamples := operation.Responses[0].Payload.Contents[0].Examples
	require.Len(t, mediaExamples, 1, "the media-type example is preserved")
	assert.Equal(t, &ir.Value{Kind: ir.ValueString, String: "2021-01-01"}, mediaExamples[0].Value)

	assert.Equal(t, "2021-01-01", doc.Version, "a string field holds the date as its text")
	assert.Equal(t, "2021-01-01", operation.Docs.Summary, "a string field holds the date as its text")

	assertRawPreservedDates(t, doc)
}

// assertRawPreservedDates pins the source spelling of a date kept as raw JSON,
// at both sites that channel has: a vendor extension and the validation-only
// validation-only carve-out. Each wants the text the source wrote — resolving
// the tag and re-rendering it hands the construct a padding, a time and a zone
// nobody asked for, and the resolved form cannot be read back to the spelling.
func assertRawPreservedDates(t *testing.T, doc *ir.Document) {
	t.Helper()
	model := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("R")])
	kept := model.Unmodeled

	for _, tc := range []struct{ key, want string }{
		{"openapi:x-effective", `"2021-1-1"`},
		{"openapi:x-window", `{"from":"2021-1-1","to":"2022-2-2"}`},
		{"openapi:not", `{"const":"2021-1-1"}`},
	} {
		entry := openapitest.RequireEntry(t, kept, tc.key, "%s is preserved", tc.key)
		assert.Equal(t, tc.want, string(entry.Value),
			"%s keeps the date as written, not as RFC 3339 spells it", tc.key)
	}
}

// assertRefCollectionBounds holds each position to the one home a collection
// bound written for one use of a shared list has. A uniqueItems written false
// equals the keyword left out, so it says nothing beside the $ref: that
// property is the bare reference, and the document draws no report.
func assertRefCollectionBounds(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	holder := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("Holder")])
	minOne, maxThree := &ir.Constraints{MinItems: new(int64(1))}, &ir.Constraints{MaxItems: new(int64(3))}

	for wire, want := range map[string]*ir.Constraints{"plain": nil, "beside": minOne, "nullable": maxThree, "unstated": nil} {
		property := requireProperty(t, holder, wire)
		assert.Equal(t, want, property.Constraints, wire)
		assert.Empty(t, property.Unmodeled, wire)
	}
	unstated := requireProperty(t, holder, "unstated")
	assert.Equal(t, ir.TypeRef{Target: componentID("Tags")}, unstated.Type, "a false uniqueItems lowers as the keyword left out")

	element := openapitest.RequireKind[*ir.List](t, doc.Types[componentID("Element")])
	alias := openapitest.RequireKind[*ir.Scalar](t, doc.Types[element.ElementType.Target])
	assert.Equal(t, maxThree, alias.Constraints)

	named := openapitest.RequireKind[*ir.Scalar](t, doc.Types[componentID("Named")])
	assert.Equal(t, &ir.Constraints{UniqueItems: true}, named.Constraints)

	operation := openapitest.FindOperation(t, doc, "listTags")
	require.Len(t, operation.Params, 1)
	assert.Equal(t, minOne, operation.Params[0].Constraints)
	require.Len(t, operation.Responses, 1)
	require.Len(t, operation.Responses[0].Headers, 1)
	assert.Equal(t, &ir.Constraints{MaxItems: new(int64(5))}, operation.Responses[0].Headers[0].Constraints)
	body := openapitest.RequireKind[*ir.Scalar](t, doc.Types[operation.Responses[0].Payload.Contents[0].Type.Target])
	assert.Equal(t, &ir.Constraints{UniqueItems: true}, body.Constraints)

	assert.Empty(t, diags, "nothing is left verbatim, so nothing is reported")
}

// assertRefChainConjunction holds each schema naming another beside a pattern,
// a length, a modulus or a content schema of its own to a scalar over the one
// it names, each keeping only what it writes, so neither the named schema's
// pattern, modulus nor media type is moved into the scalar's or dropped.
func assertRefChainConjunction(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	assert.Empty(t, diags)
	contentSchema := &ir.TypeRef{Target: "type/anonymous/components/schemas/JsonObj/contentSchema"}
	for name, want := range map[string]struct {
		base        ir.TypeID
		constraints *ir.Constraints
		encoding    *ir.Encoding
	}{
		"Slug":      {"type/primitive/string", &ir.Constraints{Pattern: "^[a-z0-9-]+$", MaxLength: new(int64(40))}, nil},
		"ShortSlug": {componentID("Slug"), &ir.Constraints{Pattern: "^[a-z]", MaxLength: new(int64(10))}, nil},
		"Even":      {"type/primitive/integer", &ir.Constraints{MultipleOf: new(ir.DecimalLiteral("2"))}, nil},
		"Sixes":     {componentID("Even"), &ir.Constraints{MultipleOf: new(ir.DecimalLiteral("3"))}, nil},
		"Json":      {"type/primitive/string", nil, &ir.Encoding{MediaType: "application/json"}},
		"JsonObj":   {componentID("Json"), nil, &ir.Encoding{Schema: contentSchema}},
	} {
		scalar := openapitest.RequireKind[*ir.Scalar](t, doc.Types[componentID(name)], name)
		require.NotNil(t, scalar.Base, name)
		assert.Equal(t, want.base, scalar.Base.Target, name)
		assert.Equal(t, want.constraints, scalar.Constraints, name)
		assert.Equal(t, want.encoding, scalar.Encoding, name)
	}
}

func assertConstraints(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	model := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("S")])
	ratio := requireProperty(t, model, "ratio")
	constraints := ratio.Constraints
	require.NotNil(t, constraints)
	// Exact decimal strings — a float64 path would corrupt all three.
	require.NotNil(t, constraints.Min)
	require.NotNil(t, constraints.Max)
	require.NotNil(t, constraints.MultipleOf)
	assert.Equal(t, ir.DecimalLiteral("0.30000000000000004"), *constraints.Min)
	assert.Equal(t, ir.DecimalLiteral("9007199254740993"), *constraints.Max)
	assert.Equal(t, ir.DecimalLiteral("0.1"), *constraints.MultipleOf)

	// The object's own cardinality bound lands on the Model, not on a property
	// and not nowhere (GitHub #129).
	require.NotNil(t, model.Constraints)
	require.NotNil(t, model.Constraints.MinProperties)
	require.NotNil(t, model.Constraints.MaxProperties)
	assert.Equal(t, int64(1), *model.Constraints.MinProperties)
	assert.Equal(t, int64(4), *model.Constraints.MaxProperties)

	assertLengthAndCollectionBounds(t, doc, model)
	assertCoDeclaredBounds(t, model, diags)
	assertCoDeclaredBoundKept(t, doc, model)
	assertHugeCountKept(t, doc, diags)
	assertBoundsATypeCannotTake(t, doc, model, diags)
}

// assertBoundsATypeCannotTake pins a value bound beside a type it does not
// apply to: it reaches no Constraints, the property's included, and is kept
// verbatim once, with one info, on the node the position owns, an alias where
// it lowered to a shared primitive, while a bound the type takes beside it
// lands on that node, the property holding none.
func assertBoundsATypeCannotTake(t *testing.T, doc *ir.Document, model *ir.Model, diags []ir.Diagnostic) {
	t.Helper()
	for _, tc := range []struct {
		wire, at string
		held     *ir.Constraints
		kept     []string
	}{
		{"id", "/components/schemas/S/properties/id", &ir.Constraints{Pattern: "^a"}, []string{"openapi:maximum", "openapi:minimum"}},
		{"meta", "/components/schemas/S/properties/meta", nil, []string{"openapi:minLength"}},
		{"list", "/components/schemas/S/properties/list", nil, []string{"openapi:maxLength"}},
	} {
		property := requireProperty(t, model, tc.wire)
		assert.Nil(t, property.Constraints, tc.wire)
		assert.Empty(t, property.Unmodeled, tc.wire)
		node := openapitest.RequireEntry(t, doc.Types, property.Type.Target, tc.wire)
		if sc, isScalar := node.(*ir.Scalar); isScalar {
			assert.Equal(t, tc.held, sc.Constraints, tc.wire)
		} else {
			assert.Nil(t, tc.held, "%s holds its bound on a %T", tc.wire, node)
		}
		assert.Equal(t, ir.TypeID("type/anonymous"+tc.at), node.Common().ID, "%s owns its node", tc.wire)
		assert.Equal(t, tc.kept, slices.Sorted(maps.Keys(node.Common().Unmodeled)), tc.wire)
		assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, "openapi/degraded-construct", tc.at), tc.wire)
	}
	port := openapitest.RequireKind[*ir.Scalar](t, doc.Types[componentID("Port")])
	assert.Nil(t, port.Constraints)
	assert.Equal(t, ir.RawValue("65535"), openapitest.RequireEntry(t, port.Unmodeled, "openapi:maxLength").Value)
	assert.Equal(t, []ir.Severity{ir.SeverityInfo}, diagsAt(diags, "openapi/degraded-construct", "/components/schemas/Port"))
}

// assertHugeCountKept pins a count past 64 bits: no Constraints field states it,
// so it is kept verbatim under its keyword, with one info at its schema, beside
// the count the field does state.
func assertHugeCountKept(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	t.Helper()
	scalar := openapitest.RequireKind[*ir.Scalar](t, doc.Types[componentID("HugeCount")])
	assert.Equal(t, &ir.Constraints{MinLength: new(int64(1))}, scalar.Constraints)
	require.Contains(t, scalar.Unmodeled, "openapi:maxLength")
	assert.Equal(t, ir.RawValue("99999999999999999999"), scalar.Unmodeled["openapi:maxLength"].Value)
	assert.Len(t, diagsUnder(diags, "/components/schemas/HugeCount"), 1)
}

// assertCoDeclaredBounds pins the 2020-12 rule that a side declaring both of
// its keywords carries both: minimum and exclusiveMinimum are independent and
// conjunctive, ir.Constraints has a field for each, and neither is chosen over
// the other (GitHub #33, #425).
//
// Both directions are here on purpose. The property bounded below has the
// inclusive keyword as its tighter bound and the one bounded above the
// exclusive one, so a reader that kept the tighter alone answers the two
// differently — and a reader that always kept the exclusive keyword passes the
// second on its own.
func assertCoDeclaredBounds(t *testing.T, model *ir.Model, diags []ir.Diagnostic) {
	t.Helper()
	low := requireProperty(t, model, "atLeastTen")
	require.NotNil(t, low.Constraints)
	require.NotNil(t, low.Constraints.Min)
	require.NotNil(t, low.Constraints.ExclusiveMin)
	assert.Equal(t, ir.DecimalLiteral("10"), *low.Constraints.Min, "minimum as written")
	assert.Equal(t, ir.DecimalLiteral("0"), *low.Constraints.ExclusiveMin,
		"and the looser exclusiveMinimum beside it, not dropped for being implied")

	high := requireProperty(t, model, "underTen")
	require.NotNil(t, high.Constraints)
	require.NotNil(t, high.Constraints.Max)
	require.NotNil(t, high.Constraints.ExclusiveMax)
	assert.Equal(t, ir.DecimalLiteral("100"), *high.Constraints.Max, "maximum as written")
	assert.Equal(t, ir.DecimalLiteral("10"), *high.Constraints.ExclusiveMax, "and exclusiveMaximum beside it")

	for _, diagnostic := range diags {
		assert.NotContains(t, diagnostic.Message, "exclusiveMinimum",
			"a pair that reaches two fields is not a degradation to report")
	}
}

// assertCoDeclaredBoundKept is the losslessness half of the same rule: with a
// field per keyword there is nothing left over, so neither carrier keeps a bound
// verbatim. Nothing is restated beside constraints that hold it all — an entry
// there would give one bound two homes, and {minimum: 10, exclusiveMinimum: 0}
// is told from {minimum: 10} by the fields themselves (GitHub #286).
func assertCoDeclaredBoundKept(t *testing.T, doc *ir.Document, model *ir.Model) {
	t.Helper()
	low := requireProperty(t, model, "atLeastTen")
	assert.Empty(t, low.Unmodeled, "the property keeps nothing beside its constraints")

	high := requireProperty(t, model, "underTen")
	assert.Empty(t, high.Unmodeled, "and neither does the side settled the other way")

	alias := openapitest.RequireKind[*ir.Scalar](t, doc.Types[componentID("Bounded")],
		"a component reducing to a shared primitive owns an alias node")
	require.NotNil(t, alias.Constraints)
	require.NotNil(t, alias.Constraints.Min)
	assert.Equal(t, new(ir.DecimalLiteral("0")), alias.Constraints.ExclusiveMin,
		"a node carries both bounds, exactly as a property does")
	assert.Empty(t, alias.Unmodeled)
}

// assertLengthAndCollectionBounds pins the non-numeric bounds: a string length
// pair on the declaring property, and a collection bound on the List the array
// position hoisted, which is the node that describes the collection.
func assertLengthAndCollectionBounds(t *testing.T, doc *ir.Document, model *ir.Model) {
	t.Helper()
	label := requireProperty(t, model, "label")
	require.NotNil(t, label.Constraints)
	require.NotNil(t, label.Constraints.MinLength)
	require.NotNil(t, label.Constraints.MaxLength)
	assert.Equal(t, int64(2), *label.Constraints.MinLength)
	assert.Equal(t, int64(8), *label.Constraints.MaxLength)

	tags := requireProperty(t, model, "tags")
	list := openapitest.RequireKind[*ir.List](t, doc.Types[tags.Type.Target], "an array position hoists a List")
	require.NotNil(t, list.Constraints)
	require.NotNil(t, list.Constraints.MinItems)
	require.NotNil(t, list.Constraints.MaxItems)
	assert.Equal(t, int64(1), *list.Constraints.MinItems)
	assert.Equal(t, int64(5), *list.Constraints.MaxItems)
	assert.True(t, list.Constraints.UniqueItems)
}

func assertNumericPrecision(t *testing.T, doc *ir.Document, _ []ir.Diagnostic) {
	model := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("S")])

	// Bounds beyond float64 range and a huge integer beyond int64, exact.
	bounded := requireProperty(t, model, "bounded")
	require.NotNil(t, bounded.Constraints)
	require.NotNil(t, bounded.Constraints.Min)
	require.NotNil(t, bounded.Constraints.Max)
	require.NotNil(t, bounded.Constraints.MultipleOf)
	assert.Equal(t, ir.DecimalLiteral("1.8e308"), *bounded.Constraints.Min)
	assert.Equal(t, ir.DecimalLiteral("123456789012345678901234567890"), *bounded.Constraints.Max)
	assert.Equal(t, ir.DecimalLiteral("1e-30"), *bounded.Constraints.MultipleOf)

	// A leading-dot spelling is canonicalized to JSON form; a high-precision
	// decimal is kept to the last digit.
	exclusive := requireProperty(t, model, "exclusive")
	require.NotNil(t, exclusive.Constraints)
	require.NotNil(t, exclusive.Constraints.ExclusiveMin)
	require.NotNil(t, exclusive.Constraints.ExclusiveMax)
	assert.Equal(t, ir.DecimalLiteral("0.5"), *exclusive.Constraints.ExclusiveMin)
	assert.Equal(t, ir.DecimalLiteral("0.12345678901234567890123456789"), *exclusive.Constraints.ExclusiveMax)

	// A default beyond float64 range is captured as a number, not a string.
	withDefault := requireProperty(t, model, "withDefault")
	require.NotNil(t, withDefault.Default)
	assert.Equal(t, ir.ValueNumber, withDefault.Default.Kind)
	assert.Equal(t, ir.DecimalLiteral("1.8e308"), withDefault.Default.Number)

	// A const beyond float64 range hoists a Literal over the exact number.
	pinned := requireProperty(t, model, "pinned")
	lit := openapitest.RequireKind[*ir.Literal](t, doc.Types[pinned.Type.Target])
	assert.Equal(t, ir.ValueNumber, lit.Value.Kind)
	assert.Equal(t, ir.DecimalLiteral("1.8e308"), lit.Value.Number)

	// Numeric enum members keep their exact value past int64 range.
	choice := requireProperty(t, model, "choice")
	enum := openapitest.RequireKind[*ir.Enum](t, doc.Types[choice.Type.Target])
	require.Len(t, enum.Members, 2)
	assert.Equal(t, ir.DecimalLiteral("123456789012345678901234567890"), enum.Members[1].Value.Number)

	// A leading-dot example is canonicalized losslessly.
	sampled := requireProperty(t, model, "sampled")
	require.Len(t, sampled.Examples, 1)
	require.NotNil(t, sampled.Examples[0].Value)
	assert.Equal(t, ir.DecimalLiteral("0.5"), sampled.Examples[0].Value.Number)

	assertYAMLIntegerBases(t, doc, model)
	assertRawPreservedNumbers(t, model)
}

// assertRawPreservedNumbers pins the second numeric channel: the constructs kept
// verbatim as raw JSON rather than lowered into a Value. It rounded every one of
// these through float64 until GitHub #32 — a 30-digit extension came back as
// 1.2345678901234568e+29 — which no case in this corpus could see, because none
// of them carried a number a float64 cannot hold.
func assertRawPreservedNumbers(t *testing.T, model *ir.Model) {
	t.Helper()
	preserved := requireProperty(t, model, "preserved")
	kept := preserved.Unmodeled

	for _, tc := range []struct{ key, want string }{
		{"openapi:x-precise-limit", "123456789012345678901234567890"},
		{"openapi:x-precise-step", "1.000000000000000000001"},
		{"openapi:x-precise-scale", "1.10"},
		{"openapi:not", `{"const":123456789012345678901234567890}`},
	} {
		entry := openapitest.RequireEntry(t, kept, tc.key, "%s is preserved", tc.key)
		assert.Equal(t, tc.want, string(entry.Value),
			"%s is preserved as written, not as a float64 can spell it", tc.key)
	}
}

// assertYAMLIntegerBases pins the value every numeric site stores for an integer
// whose base comes from its prefix in YAML 1.2's core schema, 0o or 0x. Reading
// the source spelling as base 10 would store 644 where the document said 420,
// and would do it silently.
func assertYAMLIntegerBases(t *testing.T, doc *ir.Document, model *ir.Model) {
	t.Helper()
	mode := requireProperty(t, model, "mode")
	require.NotNil(t, mode.Default)
	assert.Equal(t, ir.DecimalLiteral("420"), mode.Default.Number, "0o644 is octal in YAML 1.2")

	enum := openapitest.RequireKind[*ir.Enum](t, doc.Types[mode.Type.Target])
	require.Len(t, enum.Members, 2)
	assert.Equal(t, ir.DecimalLiteral("420"), enum.Members[0].Value.Number)
	assert.Equal(t, ir.DecimalLiteral("493"), enum.Members[1].Value.Number)

	bounds := requireProperty(t, model, "bounds")
	require.NotNil(t, bounds.Constraints)
	require.NotNil(t, bounds.Constraints.Min)
	require.NotNil(t, bounds.Constraints.Max)
	require.NotNil(t, bounds.Constraints.MultipleOf)
	assert.Equal(t, ir.DecimalLiteral("15"), *bounds.Constraints.Min, "0o17 is octal")
	assert.Equal(t, ir.DecimalLiteral("31"), *bounds.Constraints.Max, "0x1f is hex")
	assert.Equal(t, ir.DecimalLiteral("10"), *bounds.Constraints.MultipleOf, "10 is a plain integer")
	require.Len(t, bounds.Examples, 1)
	require.NotNil(t, bounds.Examples[0].Value)
	assert.Equal(t, ir.DecimalLiteral("30"), bounds.Examples[0].Value.Number, "30 is a plain integer")

	// A plain digit string is the integer it spells, and a leading zero is a
	// base ten integer that still has to come out as a JSON-valid literal.
	counted := requireProperty(t, model, "counted")
	require.NotNil(t, counted.Default)
	assert.Equal(t, ir.DecimalLiteral("1000000"), counted.Default.Number)
	loose := requireProperty(t, model, "loose")
	require.NotNil(t, loose.Default)
	assert.Equal(t, ir.DecimalLiteral("9"), loose.Default.Number)
}

// assertReferenceBounds pins that a bound written beside a schema that names
// another is read by the types the position admits: held where the named type
// takes it, and kept verbatim with one report where it does not. Failure's
// positions each keep what their named type cannot take, and `taken` and
// `open` are the controls that hold theirs.
func assertReferenceBounds(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	const failure = "/components/schemas/Failure/properties/"
	reported := []string{
		failure + "refined", failure + "site", failure + "nullable", failure + "voiced/allOf/1",
		failure + "chained", failure + "inline", failure + "composed", failure + "counted",
		"/components/schemas/Aliased",
		"/paths/~1names~1{name}/get/parameters/0/schema", "/paths/~1names~1{name}/get/parameters/1/schema",
		"/paths/~1names~1{name}/get/responses/200/headers/X-Tags/schema",
	}
	got := make([]string, 0, len(diags))
	for _, diagnostic := range diags {
		assert.Equal(t, diag.DegradedConstruct, diagnostic.Code, "%+v", diagnostic)
		assert.Equal(t, ir.SeverityInfo, diagnostic.Severity, "%+v", diagnostic)
		got = append(got, string(diagnostic.Provenance.Pointer))
	}
	assert.ElementsMatch(t, reported, got)

	holder := openapitest.RequireKind[*ir.Model](t, doc.Types[componentID("Failure")])
	for wire, key := range map[string]string{
		"refined": "openapi:minLength", "site": "openapi:minLength", "nullable": "openapi:minLength",
		"voiced": "openapi:minLength", "chained": "openapi:minLength", "counted": "openapi:minItems",
	} {
		property := requireProperty(t, holder, wire)
		assert.Nil(t, property.Constraints, wire)
		assert.Equal(t, ir.ReasonDegradedLowering, openapitest.RequireEntry(t, property.Unmodeled, key).Reason, wire)
	}
	inline := requireProperty(t, holder, "inline")
	assert.Nil(t, inline.Constraints)
	assert.Empty(t, inline.Unmodeled, "the list the entry builds sits at the property and keeps the bound")
	list := openapitest.RequireKind[*ir.List](t, doc.Types[inline.Type.Target])
	assert.Equal(t, ir.TypeID("type/anonymous/components/schemas/Failure/properties/inline"), list.ID)
	assert.Equal(t, ir.ReasonDegradedLowering, openapitest.RequireEntry(t, list.Unmodeled, "openapi:minLength").Reason)

	composed := requireProperty(t, holder, "composed")
	minProperties := &ir.Constraints{MinProperties: new(int64(2))}
	assert.Nil(t, composed.Constraints, "the property leaves the count to the model it owns")
	model := openapitest.RequireKind[*ir.Model](t, doc.Types[composed.Type.Target])
	assert.Equal(t, minProperties, model.Constraints)
	assert.Contains(t, model.Unmodeled, "openapi:minLength")

	taken := requireProperty(t, holder, "taken")
	assert.Equal(t, &ir.Constraints{MinLength: new(int64(1))}, taken.Constraints)
	assert.Empty(t, taken.Unmodeled)
	open := requireProperty(t, holder, "open")
	assert.Equal(t, &ir.Constraints{Min: new(ir.DecimalLiteral("2")), MinLength: new(int64(1))}, open.Constraints)
	assert.Empty(t, open.Unmodeled)

	aliased := openapitest.RequireKind[*ir.Scalar](t, doc.Types[componentID("Aliased")])
	assert.Nil(t, aliased.Constraints)
	assert.Contains(t, aliased.Unmodeled, "openapi:minimum")

	operation := openapitest.FindOperation(t, doc, "getName")
	name := openapitest.RequireParam(t, operation, "name")
	assert.Equal(t, &ir.Constraints{MinLength: new(int64(2))}, name.Constraints)
	assert.Contains(t, name.Unmodeled, "openapi:schema/minimum")
	tags := openapitest.RequireParam(t, operation, "tags")
	assert.Equal(t, &ir.Constraints{MaxItems: new(int64(3))}, tags.Constraints)
	assert.Contains(t, tags.Unmodeled, "openapi:schema/maxLength")
	require.Len(t, operation.Responses, 1)
	header := requireHeader(t, operation.Responses[0].Headers, "X-Tags")
	assert.Nil(t, header.Constraints)
	assert.Contains(t, header.Unmodeled, "openapi:schema/pattern")
}

// assertUnionCombinedValueSets holds union-joined-value-sets to
// docs/compilers/openapi.md#allof-refinement: a union of value sets is one set
// to the conjunct beside it, the members of its branches, whether they share
// members, nest, or number more than a set combines beside its first. Where
// every member of the set beside it lies within the union, the union says
// nothing, neither kept nor reported; else the position is the Enum of what the
// two share, the union kept once only where a branch shares none, named dead.
func assertUnionCombinedValueSets(t *testing.T, doc *ir.Document, diags []ir.Diagnostic) {
	memberStrings := func(enum *ir.Enum) []string {
		out := make([]string, 0, len(enum.Members))
		for _, enumMember := range enum.Members {
			out = append(out, enumMember.Value.String)
		}
		return out
	}

	nested := openapitest.RequireKind[*ir.Enum](t, typeByName(doc, "Nested"),
		"a set within the nested union's members is the position")
	assert.Equal(t, []string{"s1", "p"}, memberStrings(nested))
	assert.Empty(t, nested.Unmodeled, "the union says nothing, so nothing is kept")

	shared := openapitest.RequireKind[*ir.Enum](t, typeByName(doc, "Shared"),
		"the members the set and the union share are the position")
	assert.Equal(t, []string{"b"}, memberStrings(shared))
	assertKeptRaw(t, shared.Unmodeled, "openapi:enum", `["b","x"]`)
	assert.NotContains(t, shared.Unmodeled, "openapi:anyOf", "the node holds the union whole")

	many := openapitest.RequireKind[*ir.Enum](t, typeByName(doc, "Many"),
		"the one branch the set shares a member with gives the position")
	assert.Equal(t, []string{"v3"}, memberStrings(many))
	assertKeptRaw(t, many.Unmodeled, "openapi:enum", `["v3","zz"]`)
	assert.Contains(t, many.Unmodeled, "openapi:oneOf", "the union is kept once")
	var dead []string
	for _, diagnostic := range diags {
		if diagnostic.Code == diag.UnsatisfiableSchema {
			dead = append(dead, string(diagnostic.Provenance.Pointer)+": "+diagnostic.Message)
		}
	}
	require.Len(t, dead, 1, "the dead branches are named once")
	assert.Contains(t, dead[0], "/components/schemas/Many/allOf/0/oneOf: 9 of the 10 branches")

	assertNoErrorDiags(t, diags)
}
