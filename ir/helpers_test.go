// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

// Package ir_test holds the per-source serialization-contract tests for the ir
// package. Shared fixtures live here so no single test file has to reconstruct
// a fully populated Docs, Naming, or Provenance from scratch, and so do the
// helpers more than one file needs — two files listing the package's own
// sources two different ways is how those lists drift apart.
package ir_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/ir"
)

// irPackage is the ir package type-checked, loaded once for every test here
// that reads its declarations.
var irPackage = sync.OnceValues(func() (*decls.Package, error) {
	return decls.Load("github.com/dexpace/morphic/ir")
})

// irDecls returns the ir package, type-checked.
func irDecls(t *testing.T) *decls.Package {
	t.Helper()
	loadedPackage, err := irPackage()
	require.NoError(t, err)
	return loadedPackage
}

// declaredConstsOfType returns every constant of the named type the ir package
// declares, sorted by identifier.
//
// Deriving the set from the source is the point: any list of an enum's members
// written by hand is one commit away from disagreeing with the enum, and
// disagreeing silently. A bare string enum has no other guard — nothing rejects
// an undeclared value on the wire — so the tests that tie one to its Valid
// method all start here.
func declaredConstsOfType(t *testing.T, typeName string) []decls.Const {
	t.Helper()
	consts, err := irDecls(t).StringConsts(typeName)
	require.NoError(t, err)
	slices.SortFunc(consts, func(a, b decls.Const) int { return strings.Compare(a.Name, b.Name) })
	return consts
}

// semver is a MAJOR.MINOR.PATCH version, the one form IRVersion takes.
type semver [3]int

// String spells v as MAJOR.MINOR.PATCH.
func (v semver) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

// parseVersion reads s as MAJOR.MINOR.PATCH: three decimal numbers with no sign
// and no leading zero (semver 2.0.0 §2), and nothing more. Each has at most
// nine digits, so a successor computed from one cannot overflow an int.
func parseVersion(text string) (semver, bool) {
	parts := strings.Split(text, ".")
	if len(parts) != len(semver{}) {
		return semver{}, false
	}
	var version semver
	for i, part := range parts {
		if part == "" || len(part) > 9 || (len(part) > 1 && part[0] == '0') || strings.Trim(part, "0123456789") != "" {
			return semver{}, false
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return semver{}, false
		}
		version[i] = n
	}
	return version, true
}

// compareVersions orders two versions by precedence. One that does not parse
// sorts before any that does, and two that do not, by their spelling.
func compareVersions(a, b string) int {
	va, okA := parseVersion(a)
	vb, okB := parseVersion(b)
	switch {
	case okA && okB:
		return slices.Compare(va[:], vb[:])
	case okA:
		return 1
	case okB:
		return -1
	default:
		return strings.Compare(a, b)
	}
}

// nextGeneration returns the version a bump from v moves to: the next MINOR,
// which before 1.0 is the breaking position (docs/ir/ir-version.md). A v that
// does not parse is returned as it is.
func nextGeneration(v string) string {
	parsed, ok := parseVersion(v)
	if !ok {
		return v
	}
	return semver{parsed[0], parsed[1] + 1, 0}.String()
}

// assertRoundTrip marshals want, unmarshals into a fresh T, and asserts the
// result equals want via cmp.Diff (never reflect.DeepEqual, per CLAUDE.md).
// This is the Class B (populated round-trip) workhorse shared by every
// per-source test file.
func assertRoundTrip[T any](t *testing.T, want T) {
	t.Helper()
	raw, err := json.Marshal(want)
	require.NoError(t, err)
	var got T
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Empty(t, cmp.Diff(want, got), "JSON round-trip must reproduce the original value")
}

// assertZeroValueShape marshals zero and asserts the encoding is exactly
// wantJSON. This is the Class A workhorse: it is the test that fails the
// instant an omitempty tag is added or removed on a field that must always
// (or never) appear on the wire.
func assertZeroValueShape[T any](t *testing.T, zero T, wantJSON string) {
	t.Helper()
	raw, err := json.Marshal(zero)
	require.NoError(t, err)
	assert.Equal(t, wantJSON, string(raw))
}

// determinismTries is the number of repeated marshal calls
// assertDeterministicMarshal compares, per the test specification's Class C
// requirement ("marshal 20 times").
const determinismTries = 20

// assertDeterministicMarshal marshals v determinismTries times and asserts
// every encoding is byte-identical to the first (Class C / invariant #7: maps
// emitted in sorted-key order so golden snapshots and caching are stable).
// json.Deterministic(true) is passed explicitly: unlike v1, v2 sorts map keys
// only on request, and most of v's fields are plain structs with no
// MarshalJSONTo of their own to pin it for them. A *Document argument ignores
// this option — MarshalJSONTo pins CanonicalOptions() regardless of what the
// caller passes — so passing it here is harmless for that case and required
// for every other.
func assertDeterministicMarshal(t *testing.T, v any) string {
	t.Helper()
	first, err := json.Marshal(v, json.Deterministic(true))
	require.NoError(t, err)
	for i := 1; i < determinismTries; i++ {
		next, err := json.Marshal(v, json.Deterministic(true))
		require.NoError(t, err)
		require.Equal(t, string(first), string(next), "marshal run %d diverged from the first", i)
	}
	return string(first)
}

// assertJSONContract merges a type's Class A (zero-value shape) and Class B
// (populated round-trip) checks into one call, running each half in its own
// t.Run subtest rather than inline — assertRoundTrip's require.NoError calls
// t.FailNow, so without the subtest boundary a failure in the zero half would
// abort the function before the round-trip half ever ran. The round-trip half
// first holds populated to every field, bar those zeroOK names.
func assertJSONContract[T any](t *testing.T, zero T, wantZeroJSON string, populated T, zeroOK ...zeroField) {
	t.Helper()
	t.Run("zero", func(t *testing.T) {
		t.Parallel()
		assertZeroValueShape(t, zero, wantZeroJSON)
	})
	t.Run("roundtrip", func(t *testing.T) {
		t.Parallel()
		assertNoFieldZero(t, populated, zeroOK...)
		assertRoundTrip(t, populated)
	})
}

// assertConstantSpellings asserts each tests entry round-trips: the map value
// is the wire spelling, the map key the constant it must convert back to, one
// subtest per entry named after the spelling so one typo can't mask another.
// emptyName names the subtest for the empty-string member, since not every
// K's empty-string spelling is "unspecified" (IdempotencyKind's is
// "unknown"), so callers supply their own rather than the helper guessing.
func assertConstantSpellings[K ~string](t *testing.T, tests map[K]string, emptyName string) {
	t.Helper()
	for kind, want := range tests {
		name := want
		if name == "" {
			name = emptyName
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, K(want), kind)
		})
	}
}

// populatedNaming returns a Naming with every field non-zero, for embedding in
// Class B fixtures.
func populatedNaming() ir.Naming {
	return ir.Naming{
		Source:    "user_id",
		Canonical: "user_id",
		Hint:      "connection_domain",
		Aliases:   []string{"uid", "userId"},
	}
}

// populatedDocs returns a Docs with every field non-zero.
func populatedDocs() ir.Docs {
	return ir.Docs{
		Summary:     "short summary",
		Description: "long CommonMark description naming Pet",
		Refs:        []ir.DocRef{{StartByte: 34, EndByte: 37, Type: "type/x"}},
		ExternalDocs: []ir.ExternalDoc{
			{URL: "https://example.com/a", Description: "doc a"},
			{URL: "https://example.com/b", Description: "doc b"},
		},
	}
}

// populatedProvenance returns a Provenance with every field non-zero.
func populatedProvenance() ir.Provenance {
	return ir.Provenance{
		Source:    3,
		WrittenBy: 4,
		Pointer:   "/paths/~1users/get",
		Position:  ir.Position{Line: 12, Column: 7},
		Node:      "operation/openapi/paths/~1users/get",
		Inferred:  "pagination-name-match",
	}
}

// populatedUnmodeled returns an Unmodeled map with several entries whose
// insertion order differs from sorted order, for Class C determinism checks.
func populatedUnmodeled() ir.Unmodeled {
	return ir.Unmodeled{
		"openapi:z-ext": {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`1`), Targets: map[jsontext.Pointer]ir.TypeID{"/$ref": "type/test/target"}, Provenance: populatedProvenance()},
		"openapi:m-ext": {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`2`), Provenance: populatedProvenance()},
		"openapi:a-ext": {Reason: ir.ReasonVendorExtension, Value: ir.RawValue(`3`), Provenance: populatedProvenance()},
	}
}

// populatedRawConfig returns a RawConfig map with several entries whose
// insertion order differs from sorted order, for Class C determinism checks.
func populatedRawConfig() ir.RawConfig {
	return ir.RawConfig{
		"z-opt": ir.RawValue(`1`),
		"m-opt": ir.RawValue(`2`),
		"a-opt": ir.RawValue(`3`),
	}
}

// populatedDeprecation returns a Deprecation with every field non-zero.
func populatedDeprecation() *ir.Deprecation {
	return &ir.Deprecation{
		Message:        "use v2 instead",
		Since:          "1.2.0",
		RemovalVersion: "2.0.0",
		RemovalDate:    "2026-08-01",
		ReplacedBy:     []ir.EntityRef{{Operation: "operation/v2"}, {Type: "type/v2"}},
	}
}

// populatedAvailability returns an Availability with every field non-zero.
func populatedAvailability() *ir.Availability {
	return &ir.Availability{
		Added:      []string{"v1", "v3"},
		Removed:    []string{"v2"},
		Deprecated: "v3",
		RenamedFrom: []ir.VersionedName{
			{Version: "v1", Name: "oldName"},
			{Version: "v2", Name: "olderName"},
		},
		TypeChangedFrom: []ir.VersionedType{
			{Version: "v1", Type: ir.TypeRef{Target: "type/old", Nullable: true}},
		},
		RequiredChanged: []ir.VersionedRequired{
			{Version: "v1", WasRequired: false},
			{Version: "v2", WasRequired: true},
		},
	}
}

// populatedConstraints returns a Constraints with every field non-zero.
func populatedConstraints() *ir.Constraints {
	minV, err := ir.NewDecimalLiteral("1")
	if err != nil {
		panic(err)
	}
	maxV, err := ir.NewDecimalLiteral("100")
	if err != nil {
		panic(err)
	}
	multV, err := ir.NewDecimalLiteral("5")
	if err != nil {
		panic(err)
	}
	exclMinV, err := ir.NewDecimalLiteral("0")
	if err != nil {
		panic(err)
	}
	exclMaxV, err := ir.NewDecimalLiteral("101")
	if err != nil {
		panic(err)
	}
	return &ir.Constraints{
		Min:            &minV,
		Max:            &maxV,
		ExclusiveMin:   &exclMinV,
		ExclusiveMax:   &exclMaxV,
		MultipleOf:     &multV,
		Precision:      new(int64(10)),
		Scale:          new(int64(2)),
		MinLength:      new(int64(1)),
		MaxLength:      new(int64(255)),
		Pattern:        "^[a-z]+$",
		PatternMessage: "lowercase letters only",
		MinItems:       new(int64(1)),
		MaxItems:       new(int64(10)),
		UniqueItems:    true,
		MinProperties:  new(int64(1)),
		MaxProperties:  new(int64(20)),
	}
}

// populatedEncoding returns an Encoding with every field non-zero.
func populatedEncoding() *ir.Encoding {
	return &ir.Encoding{
		Name:      "rfc3339",
		WireType:  &ir.TypeRef{Target: "type/primitive/string", Nullable: true},
		MediaType: "text/plain",
		Schema:    &ir.TypeRef{Target: "type/openapi/components/schemas/Decoded"},
	}
}

// populatedXMLHints returns an XMLHints with every field non-zero.
func populatedXMLHints() *ir.XMLHints {
	return &ir.XMLHints{
		Name:      "Item",
		Namespace: "https://example.com/ns",
		Prefix:    "ex",
		NodeType:  "element",
		Attribute: new(false),
		Wrapped:   new(true),
	}
}

// populatedTypeRef returns a TypeRef with every field set.
func populatedTypeRef() ir.TypeRef {
	return ir.TypeRef{Target: "type/openapi/components/schemas/User", Nullable: true, Inferred: "nullable-inference"}
}

// errorPayload returns the one-media-type body an ir.ErrorCase fixture carries,
// which is an ir.Payload for the same reason ir.Response's is: the two nodes
// spell a body identically.
func errorPayload() *ir.Payload {
	return &ir.Payload{Contents: []ir.Content{{MediaType: "application/json", Type: populatedTypeRef()}}}
}

// populatedValue returns a fully populated Value of ValueKind list, itself
// containing at least one member of every other ValueKind so a single
// fixture exercises every payload variant (docs/ir/values.md).
func populatedValue() ir.Value {
	return ir.Value{
		Kind: ir.ValueList,
		List: []ir.Value{
			{Kind: ir.ValueNull},
			{Kind: ir.ValueBool, Bool: true},
			{Kind: ir.ValueString, String: "hello"},
			{Kind: ir.ValueSymbol, String: "ok"},
			{Kind: ir.ValueNumber, Number: ir.DecimalLiteral("3.14")},
			{Kind: ir.ValueBytes, Bytes: []byte{0x01, 0x02}},
			{Kind: ir.ValueObject, Object: []ir.ObjectField{
				{Name: "b", Value: ir.Value{Kind: ir.ValueBool, Bool: false}},
				{Name: "a", Value: ir.Value{Kind: ir.ValueString, String: "x"}},
			}},
			{Kind: ir.ValueReference, Ref: &ir.ValueRef{Type: "type/x", Member: "M"}},
			{Kind: ir.ValueConstructor, Constructor: &ir.ConstructorValue{
				Scalar: "type/s",
				Name:   "fromISO",
				Args:   []ir.Value{{Kind: ir.ValueString, String: "2024-05-06"}},
			}},
		},
	}
}

// populatedTypeCommon returns a TypeCommon with every field non-zero, for
// embedding in a concrete TypeDef kind's Class B fixture.
func populatedTypeCommon(id ir.TypeID) ir.TypeCommon {
	return ir.TypeCommon{
		ID:               id,
		Name:             populatedNaming(),
		Namespace:        []string{"com", "example"},
		Anonymous:        true,
		Docs:             populatedDocs(),
		Tags:             []string{"users", "public"},
		Sensitive:        true,
		Access:           "internal",
		Deprecation:      populatedDeprecation(),
		Availability:     populatedAvailability(),
		WireNameByFormat: map[string]string{"xml": "Name", "json": "name"},
		MediaTypeHint:    "application/json",
		XML:              populatedXMLHints(),
		Examples: []ir.Example{
			{Name: "ex1", Value: &ir.Value{Kind: ir.ValueString, String: "v1"}},
		},
		Instantiation: &ir.TemplateInstantiation{
			Template: "Page",
			Args:     []ir.TemplateArg{{Type: &ir.TypeRef{Target: "type/item"}}},
		},
		Unmodeled:  populatedUnmodeled(),
		Provenance: populatedProvenance(),
	}
}

// zeroField names a field a populated value leaves zero on purpose, and why.
type zeroField struct{ name, why string }

// testingT is the part of *testing.T assertNoFieldZero uses, so that its own
// test can record what it reports.
type testingT interface {
	Helper()
	Errorf(format string, args ...any)
	FailNow()
}

// assertNoFieldZero holds a value claimed to be populated in full to every
// field of the struct v holds or points to: a field the struct gains fails here
// until the value sets it, so a round trip of the value cannot pass it unread.
// Each zeroOK entry names a field of the struct's own that the value leaves
// zero, and is asserted in both directions, so it cannot outlive its reason.
// The walk reads the struct's own fields alone, not the fields of a value one
// of them holds.
func assertNoFieldZero(testingT testingT, v any, zeroOK ...zeroField) {
	testingT.Helper()
	rv := reflect.Indirect(reflect.ValueOf(v))
	require.Equal(testingT, reflect.Struct, rv.Kind(), "a populated value must be a struct or a pointer to one")
	require.Positive(testingT, rv.NumField(), "a struct with no fields witnesses nothing")
	exempt := make(map[string]string, len(zeroOK))
	for _, zeroField := range zeroOK {
		field, ok := rv.Type().FieldByName(zeroField.name)
		require.Truef(testingT, ok && len(field.Index) == 1, "%s declares no field %s of its own", rv.Type().Name(), zeroField.name)
		exempt[zeroField.name] = zeroField.why
	}
	require.Len(testingT, exempt, len(zeroOK), "each field is listed once")
	for field, value := range rv.Fields() {
		if why, ok := exempt[field.Name]; ok {
			assert.Truef(testingT, value.IsZero(),
				"%s.%s is listed as deliberately zero (%s) but the value sets it; drop the entry",
				rv.Type().Name(), field.Name, why)
			continue
		}
		assert.Falsef(testingT, value.IsZero(), "%s.%s is left zero, so a round trip of the value says nothing of it",
			rv.Type().Name(), field.Name)
	}
}

// assertTypeDefRoundTrip marshals a concrete TypeDef pointer through its
// MarshalJSONTo — which writes the adjacent "kind" tag — and unmarshals
// through the matching UnmarshalJSONFrom, which refuses a tag naming a
// different kind (json.go), then compares the result with cmp.Diff. Every
// caller claims want populated in full, which assertNoFieldZero holds.
func assertTypeDefRoundTrip[T any](t *testing.T, want *T) {
	t.Helper()
	assertNoFieldZero(t, want)
	raw, err := json.Marshal(want)
	require.NoError(t, err)
	got := new(T)
	require.NoError(t, json.Unmarshal(raw, got))
	assert.Empty(t, cmp.Diff(want, got), "JSON round-trip must reproduce the original value")
}

// outOfOrderProtocolBindings returns a map[string]RawConfig fixture whose
// insertion order is not sorted, shared by every Class C test pinning that a
// "namespace protocol -> raw config" bindings map marshals with sorted keys
// (Server.Bindings, Channel.Bindings, Message.Bindings, MessageBinding.Bindings
// all share this exact shape).
func outOfOrderProtocolBindings() map[string]ir.RawConfig {
	return map[string]ir.RawConfig{
		"z-proto": {"k": ir.RawValue(`1`)},
		"m-proto": {"k": ir.RawValue(`2`)},
		"a-proto": {"k": ir.RawValue(`3`)},
		"q-proto": {"k": ir.RawValue(`4`)},
		"b-proto": {"k": ir.RawValue(`5`)},
	}
}

// sortedProtocolBindingsJSON is outOfOrderProtocolBindings encoded with its
// keys in sorted order — the substring every protocol-bindings determinism
// test above asserts its marshaled fixture contains.
const sortedProtocolBindingsJSON = `"bindings":{"a-proto":{"k":3},"b-proto":{"k":5},"m-proto":{"k":2},"q-proto":{"k":4},"z-proto":{"k":1}}`

// populatedHeader returns a Header with every field non-zero.
func populatedHeader() ir.Header {
	return ir.Header{Property: populatedProperty(), Style: "simple", Explode: new(true), Prefix: new("X-Meta-")}
}

// populatedOperationLink returns an OperationLink with every field non-zero,
// its values spanning a constant, a response header, the request URL and a
// member of a request parameter.
func populatedOperationLink() ir.OperationLink {
	return ir.OperationLink{
		Name:      populatedNaming(),
		Operation: "operation/next",
		Params: []ir.LinkParam{
			{Param: "parameter/next/id", Value: ir.LinkValue{Kind: ir.LinkConstant, Constant: new(populatedValue())}},
			{Param: "parameter/next/etag", Value: ir.LinkValue{
				Kind: ir.LinkResponse, Response: &ir.PropertyPath{Location: "header", Segments: []ir.PropertyID{"property/etag"}},
			}},
			{Param: "parameter/next/from", Value: ir.LinkValue{Kind: ir.LinkURL}},
		},
		Body: &ir.LinkValue{Kind: ir.LinkRequest, Request: &ir.InputPath{
			Param: new(ir.ParameterID("parameter/op/filter")), Segments: []ir.PropertyID{"property/filter/id"},
		}},
		Server:     new(ir.ServerID("server/next")),
		Docs:       populatedDocs(),
		Provenance: populatedProvenance(),
		Unmodeled:  populatedUnmodeled(),
	}
}

// eventPayloadLeftZero is the field populatedProperty leaves zero, and why.
func eventPayloadLeftZero() zeroField {
	return zeroField{"EventPayload", "mutually exclusive with EventHeader, which the fixture sets; " +
		"neither field carries omitempty, so both serialize either way"}
}

// populatedProperty returns a Property with every field non-zero but the one
// eventPayloadLeftZero names, matching the shape docs/ir/properties.md describes
// and the zero-value list in the test specification.
func populatedProperty() ir.Property {
	return ir.Property{
		ID:               "property/openapi/components/schemas/User/properties/id",
		Name:             populatedNaming(),
		WireName:         "id",
		WireNameByFormat: map[string]string{"xml": "Id", "json": "id"},
		WireID:           new(4),
		ExtensionOf:      "pkg.ThirdParty",
		Type:             populatedTypeRef(),
		Required:         true,
		Presence:         ir.PresenceExplicit,
		ClientOptional:   true,
		DefaultAdded:     true,
		Visibility:       ir.Visibility{Only: []ir.Lifecycle{ir.LifecycleRead}, None: false},
		Default:          &ir.Value{Kind: ir.ValueString, String: "default"},
		Constraints:      populatedConstraints(),
		Encoding:         populatedEncoding(),
		Args: []ir.Parameter{
			{Name: ir.Naming{Source: "limit"}, Type: populatedTypeRef(), Required: true},
			{Name: ir.Naming{Source: "offset"}, Type: populatedTypeRef(), Required: false},
		},
		Flatten:      true,
		EventHeader:  true,
		EventPayload: false,
		Secret:       true,
		XML:          populatedXMLHints(),
		Examples: []ir.Example{
			{Name: "ex1", Value: &ir.Value{Kind: ir.ValueString, String: "v1"}},
			{Name: "ex2", Value: &ir.Value{Kind: ir.ValueString, String: "v2"}},
		},
		Docs:         populatedDocs(),
		Deprecation:  populatedDeprecation(),
		Availability: populatedAvailability(),
		Unmodeled:    populatedUnmodeled(),
		Provenance:   populatedProvenance(),
	}
}

// declaredAt is one declaration an ir.IDDeclarations collected, with the path
// it spells for it.
type declaredAt struct {
	ir.IDDeclaration
	Path string
}

// declaredIDs walks doc with an ir.IDDeclarations and returns what it
// collected, each with its path, and whether the walk was cut short.
func declaredIDs(doc *ir.Document) ([]declaredAt, bool) {
	var found ir.IDDeclarations
	truncated := ir.WalkDocument(doc, ir.DocumentPath, &found)
	out := make([]declaredAt, len(found.List()))
	for i, at := range found.Paths() {
		out[i] = declaredAt{IDDeclaration: found.List()[i], Path: at.String()}
	}
	return out, truncated
}

// flatLines renders each member of flattening on one line: the declaration it
// takes as ID@owner, each it overrides after a <, "required" when an instance
// must carry it, "secret" when its value is redacted, and the message of its
// deprecation where it has one.
func flatLines(flattening ir.FlattenedModel) []string {
	out := make([]string, 0, len(flattening.Properties))
	for _, fp := range flattening.Properties {
		line := fmt.Sprintf("%s@%s", fp.Property.ID, fp.Owner)
		for _, propertyDecl := range fp.Overridden {
			line += fmt.Sprintf(" < %s@%s", propertyDecl.Property.ID, propertyDecl.Owner)
		}
		if fp.Required {
			line += " required"
		}
		if fp.Secret {
			line += " secret"
		}
		if fp.Deprecation != nil {
			line += " deprecated " + fp.Deprecation.Message
		}
		out = append(out, line)
	}
	return out
}

// flatRandom is withinRandom with a wire name on every property, its eight
// property IDs sharing three names, Required on two of the IDs, Secret on one
// and a Deprecation naming its declaration on two, and a RequiredProperties on each
// model declaring one property: one name some model may declare, one none
// does. A source of its own, which leaves the composition withinRandom's,
// types each property ID at one of the type IDs withinRandom returns and makes
// some declared types Sensitive.
func flatRandom(seed uint64) (*ir.Document, []ir.TypeID) {
	doc, types, _ := withinRandom(rand.New(rand.NewPCG(seed, seed+11)))

	facets := rand.New(rand.NewPCG(seed, seed+13))
	var typeOf [8]ir.TypeID
	for i := range typeOf {
		typeOf[i] = types[facets.IntN(len(types))]
	}

	for _, id := range types {
		if typeDef := doc.Types[id]; !ir.IsNilTypeDef(typeDef) && facets.IntN(4) == 0 {
			typeDef.Common().Sensitive = true
		}
	}

	for _, typeDef := range doc.Types {
		model, ok := typeDef.(*ir.Model)
		if !ok || model == nil {
			continue
		}
		for i := range model.Properties {
			digit := int(model.Properties[i].ID[len(model.Properties[i].ID)-1] - '0')
			model.Properties[i].WireName = fmt.Sprintf("w%d", digit%3)
			model.Properties[i].Required = digit == 1 || digit == 4
			model.Properties[i].Secret = digit == 6
			model.Properties[i].Type = ir.TypeRef{Target: typeOf[digit]}
			if digit == 3 || digit == 5 {
				model.Properties[i].Deprecation = &ir.Deprecation{Message: fmt.Sprintf("%s@%s", model.Properties[i].ID, model.ID)}
			}
		}
		if len(model.Properties) == 1 {
			model.RequiredProperties = []string{"w2", "zz"}
		}
	}
	return doc, types
}

// reachesSensitive reports whether id names a type that is Sensitive, or
// whose Base, a scalar's or a model's, leads to one, a visited set ending a
// cycle.
func reachesSensitive(types ir.TypeRegistry, id ir.TypeID) bool {
	if id == "" {
		return false
	}
	seen := map[ir.TypeID]bool{}
	for !seen[id] {
		seen[id] = true
		typeDef := types[id]
		if ir.IsNilTypeDef(typeDef) {
			return false
		}
		if typeDef.Common().Sensitive {
			return true
		}

		var base *ir.TypeRef
		switch t := typeDef.(type) {
		case *ir.Scalar:
			base = t.Base
		case *ir.Model:
			base = t.Base
		case *ir.Primitive, *ir.Union, *ir.Enum, *ir.List, *ir.Map, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
			// No other kind has a Base.
		default:
		}
		if base == nil || base.Target == "" {
			return false
		}
		id = base.Target
	}

	return false
}

// composition returns the live models root composes, read through alias
// scalars, root's own included, and the targets of their entries that name no
// model: a breadth-first reading, so it orders nothing.
func composition(types ir.TypeRegistry, root ir.TypeID) (map[ir.TypeID]*ir.Model, map[ir.TypeID]bool) {
	models := map[ir.TypeID]*ir.Model{}
	unflattened := map[ir.TypeID]bool{}
	queue := []ir.TypeID{aliasChainEnd(types, root)}
	if model, ok := types[queue[0]].(*ir.Model); !ok || model == nil {
		return models, unflattened
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if _, seen := models[id]; seen {
			continue
		}
		model := types[id].(*ir.Model)
		models[id] = model
		for _, target := range entries(model) {
			end := aliasChainEnd(types, target)
			if pm, ok := types[end].(*ir.Model); ok && pm != nil {
				queue = append(queue, end)
				continue
			}
			unflattened[target] = true
		}
	}
	return models, unflattened
}

// composedBelow returns the models the model id composes at any distance, id
// itself only when a cycle leads back.
func composedBelow(types ir.TypeRegistry, id ir.TypeID) map[ir.TypeID]bool {
	below := map[ir.TypeID]bool{}
	model, _ := types[id].(*ir.Model)
	queue := entriesOf(types, model)
	for len(queue) > 0 {
		next := queue[0]
		queue = queue[1:]
		if below[next] {
			continue
		}
		below[next] = true
		pm, _ := types[next].(*ir.Model)
		queue = append(queue, entriesOf(types, pm)...)
	}
	return below
}

// entriesOf returns the live models model's entries compose in, read through
// alias scalars.
func entriesOf(types ir.TypeRegistry, model *ir.Model) []ir.TypeID {
	if model == nil {
		return nil
	}
	var out []ir.TypeID
	for _, target := range entries(model) {
		end := aliasChainEnd(types, target)
		if pm, ok := types[end].(*ir.Model); ok && pm != nil {
			out = append(out, end)
		}
	}
	return out
}

// entries returns the targets of model's set Base, Implements and Mixins.
func entries(model *ir.Model) []ir.TypeID {
	var out []ir.TypeID
	if model.Base != nil && model.Base.Target != "" {
		out = append(out, model.Base.Target)
	}
	for _, typeRef := range append(slices.Clone(model.Implements), model.Mixins...) {
		if typeRef.Target != "" {
			out = append(out, typeRef.Target)
		}
	}
	return out
}

// aliasChainEnd follows id's alias scalars to the first type that is none, or to
// the first met twice.
func aliasChainEnd(types ir.TypeRegistry, id ir.TypeID) ir.TypeID {
	seen := map[ir.TypeID]bool{}
	for {
		base, alias := ir.AliasBase(types, id)
		if !alias || seen[id] {
			return id
		}
		seen[id] = true
		id = base
	}
}
