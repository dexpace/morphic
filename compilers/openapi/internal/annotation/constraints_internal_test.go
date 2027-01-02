// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package annotation

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/speakeasy-api/openapi/jsonschema/oas3"
	"github.com/speakeasy-api/openapi/marshaller"
	"github.com/speakeasy-api/openapi/values"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/openapitest"
	"github.com/dexpace/morphic/ir"
)

func TestConstraints_NilSchema(t *testing.T) {
	t.Parallel()
	constraints, kept, diagsReports := Constraints(nil, AllBounds, false, "/p", sourced(0))
	diags := diagsReports.Diagnostics()
	assert.Nil(t, constraints)
	assert.Nil(t, kept)
	assert.Nil(t, diags)
}

// TestCountIsExact pins each way a count fails to be the number its literal
// states, beside the spellings that are: the model's reading is trusted only
// where it agrees with the raw node.
func TestCountIsExact(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, literal string
		count         int64
		exact         bool
	}{
		{"integer", "3", 3, true},
		{"zero", "0", 0, true},
		{"integral float", "3.0", 3, true},
		{"exponent", "1e3", 1000, true},
		{"integer past int64", "99999999999999999999", 0, false},
		{"float past float64", "1e400", 0, false},
		{"truncated fraction", "1.5", 1, false},
		{"negative", "-1", -1, false},
		{"no number", "many", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			schema := schemaFromYAMLUnvalidated(t, "minItems: "+tc.literal)
			assert.Equal(t, tc.exact, CountIsExact(standaloneSchema(schema), "minItems", &tc.count))
		})
	}
}

// TestCountIsExact_NeedsBothReadings pins the two halves that each hold for a
// keyword not written: no count from the model, and no node to hold it to.
func TestCountIsExact_NeedsBothReadings(t *testing.T) {
	t.Parallel()
	assert.False(t, CountIsExact(standaloneSchema(schemaFromYAMLUnvalidated(t, "minItems: 3")), "minItems", nil))
	assert.False(t, CountIsExact(standaloneSchema(&oas3.Schema{}), "minItems", new(int64(3))))
}

func TestApplyExclusive_NumericWithoutRootNode(t *testing.T) {
	t.Parallel()
	schema := &oas3.Schema{ExclusiveMinimum: &values.EitherValue[bool, bool, float64, float64]{Right: new(5.0)}}
	constraints := &ir.Constraints{}
	keeping := keptBounds{pointer: "/p"}
	statement := standaloneSchema(schema)
	diags := applyExclusive(statement, numericSides(constraints, statement)[0], &keeping, false).Diagnostics()
	// The numeric arm is taken (2020-12 dialect, numeric value) but there is no raw
	// node to read the exact literal from, so nothing is set and no diagnostic.
	assert.Nil(t, diags)
	assert.Nil(t, constraints.ExclusiveMin)
	assert.Empty(t, keeping.kept)
}

// schemaFromYAMLUnvalidated parses body like schemaFromYAML but keeps the
// library's own validation findings instead of requiring none.
//
// A bound whose magnitude is beyond float64's range is the case it exists for.
// The library types these keywords as float64 and reports such a literal as a
// string it could not convert, while the compiler's loader suppresses exactly
// that finding because the bound is still valid and must survive. Requiring a
// clean parse here would put every one of them out of reach.
func schemaFromYAMLUnvalidated(t *testing.T, body string) *oas3.Schema {
	t.Helper()
	var js oas3.JSONSchema[oas3.Referenceable]
	_, err := marshaller.Unmarshal(t.Context(), strings.NewReader(body), &js)
	require.NoError(t, err)
	schema := js.GetSchema()
	require.NotNil(t, schema, "the fixture is a schema, not a bare boolean")
	return schema
}

// TestConstraints_ReadsEveryScalarKeyword pins the whole scalar set in one
// place. A keyword read into the wrong field, or not read at all, is a
// constraint the source declared and the IR does not carry — and the emptiness
// check below can only be right if this list and that one agree.
func TestConstraints_ReadsEveryScalarKeyword(t *testing.T) {
	t.Parallel()
	schema := schemaFromYAML(t, "type: string\nminimum: 1\nmaximum: 9\nmultipleOf: 3\n"+
		"minLength: 2\nmaxLength: 8\npattern: '^a'\nminProperties: 1\nmaxProperties: 4\n")

	got, _, diagsReports := Constraints(standaloneSchema(schema), AllBounds, false, "/p", sourced(0))
	diags := diagsReports.Diagnostics()

	require.Empty(t, diags)
	require.NotNil(t, got)
	assert.Equal(t, new(ir.DecimalLiteral("1")), got.Min)
	assert.Equal(t, new(ir.DecimalLiteral("9")), got.Max)
	assert.Equal(t, new(ir.DecimalLiteral("3")), got.MultipleOf)
	assert.Equal(t, new(int64(2)), got.MinLength)
	assert.Equal(t, new(int64(8)), got.MaxLength)
	assert.Equal(t, "^a", got.Pattern)
	assert.Equal(t, new(int64(1)), got.MinProperties)
	assert.Equal(t, new(int64(4)), got.MaxProperties)
}

// TestConstraints_NothingDeclaredIsNilNotEmpty pins the emptiness check. An
// empty *Constraints on every schema would put a constraint node on nodes that
// declare none, which is a difference the IR would carry and the source never
// wrote.
func TestConstraints_NothingDeclaredIsNilNotEmpty(t *testing.T) {
	t.Parallel()
	got, _, diagsReports := Constraints(standaloneSchema(schemaFromYAML(t, "type: string\n")), AllBounds, false, "/p", sourced(0))
	diags := diagsReports.Diagnostics()
	assert.Nil(t, got)
	assert.Empty(t, diags)

	got, _, diagsReports = Constraints(nil, AllBounds, false, "/p", sourced(0))
	assert.Nil(t, got)
	assert.Nil(t, diagsReports)
}

// TestConstraints_KeepsTheExactLiteral pins the no-float64 invariant at the one
// place it is read: the bound comes off the raw node, so a magnitude beyond
// float64 and a decimal float64 cannot represent both survive as written.
func TestConstraints_KeepsTheExactLiteral(t *testing.T) {
	t.Parallel()
	schema := schemaFromYAML(t, "type: number\nminimum: 9007199254740993\nmaximum: 0.30000000000000004\n")

	got, _, diagsReports := Constraints(standaloneSchema(schema), AllBounds, false, "/p", sourced(0))
	diags := diagsReports.Diagnostics()

	require.Empty(t, diags)
	require.NotNil(t, got)
	assert.Equal(t, new(ir.DecimalLiteral("9007199254740993")), got.Min, "an integer past float64's exact range")
	assert.Equal(t, new(ir.DecimalLiteral("0.30000000000000004")), got.Max, "and a decimal it cannot represent")
}

// TestNumericBounds_AMalformedLiteralIsDropped pins what a bound no decimal
// spells reads as: nothing, rather than half a bound. The rule table's check
// reports it, at every schema it reads (docs/compilers/openapi.md#constraints),
// so a reading here says nothing of it.
func TestNumericBounds_AMalformedLiteralIsDropped(t *testing.T) {
	t.Parallel()
	for _, keyword := range []string{"minimum", "maximum", "multipleOf"} {
		t.Run(keyword, func(t *testing.T) {
			t.Parallel()
			got, _, diagsReports := Constraints(standaloneSchema(schemaFromYAML(t, "type: number\n"+keyword+": .inf\n")), AllBounds, false, "/p", sourced(0))
			diags := diagsReports.Diagnostics()

			assert.Empty(t, diags)
			assert.Nil(t, got, "the bound is dropped rather than half-read")
		})
	}
}

// TestApplyExclusive_BothDialects pins the two spellings of an exclusive bound.
// 3.0 writes a boolean modifying minimum/maximum; the 2020-12 dialect writes the
// bound itself. Reading one as the other loses the bound or invents one.
func TestApplyExclusive_BothDialects(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name             string
		body             string
		exclusiveBoolean bool
		wantMin, wantMax *ir.DecimalLiteral
		wantExclMin      *ir.DecimalLiteral
		wantExclMax      *ir.DecimalLiteral
	}{
		{
			name: "3.0 boolean turns the bound beside it exclusive", exclusiveBoolean: true,
			body:        "minimum: 1\nexclusiveMinimum: true\nmaximum: 9\nexclusiveMaximum: true\n",
			wantExclMin: new(ir.DecimalLiteral("1")), wantExclMax: new(ir.DecimalLiteral("9")),
		},
		{
			name: "3.0 flag the model reads from a string, as it reads yes", exclusiveBoolean: true,
			body:        "minimum: 5\nexclusiveMinimum: yes\n",
			wantExclMin: new(ir.DecimalLiteral("5")),
		},
		{
			name: "3.0 false leaves the bound inclusive", exclusiveBoolean: true,
			body:    "minimum: 1\nexclusiveMinimum: false\n",
			wantMin: new(ir.DecimalLiteral("1")),
		},
		{
			name: "2020-12 numeric carries the bound itself", exclusiveBoolean: false,
			body:        "exclusiveMinimum: 1\nexclusiveMaximum: 9\n",
			wantExclMin: new(ir.DecimalLiteral("1")), wantExclMax: new(ir.DecimalLiteral("9")),
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, _, diagsReports := Constraints(standaloneSchema(schemaFromYAML(t, "type: number\n"+tc.body)), AllBounds, tc.exclusiveBoolean, "/p", sourced(0))
			diags := diagsReports.Diagnostics()

			require.Empty(t, diags)
			require.NotNil(t, got)
			assert.Equal(t, tc.wantMin, got.Min)
			assert.Equal(t, tc.wantMax, got.Max)
			assert.Equal(t, tc.wantExclMin, got.ExclusiveMin)
			assert.Equal(t, tc.wantExclMax, got.ExclusiveMax)
		})
	}
}

// TestApplyExclusive_TheWrongFormForTheDialectIsDropped pins the mismatch. A
// value in the other dialect's form carries no usable bound here, so it sets
// none, and the rule table's check reports it
// (docs/compilers/openapi.md#constraints).
func TestApplyExclusive_TheWrongFormForTheDialectIsDropped(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name             string
		body             string
		exclusiveBoolean bool
	}{
		{
			name: "a number where 3.0 wants a boolean", exclusiveBoolean: true,
			body: "minimum: 1\nexclusiveMinimum: 5\n",
		},
		{
			name: "a boolean where 2020-12 wants a number", exclusiveBoolean: false,
			body: "minimum: 1\nexclusiveMinimum: true\n",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, _, diagsReports := Constraints(standaloneSchema(schemaFromYAML(t, "type: number\n"+tc.body)), AllBounds, tc.exclusiveBoolean, "/p", sourced(0))
			diags := diagsReports.Diagnostics()

			assert.Empty(t, diags)
			require.NotNil(t, got, "the sibling minimum is still read")
			assert.Nil(t, got.ExclusiveMin, "the mismatched value sets no bound")
			assert.Equal(t, new(ir.DecimalLiteral("1")), got.Min, "and it stays inclusive, unmoved")
		})
	}
}

// TestApplyExclusive_AMalformedNumericBoundIsDropped pins the 2020-12 arm, which
// reads its own bound off the raw node and so has the same way to fail as
// minimum and maximum do: the bound is dropped, and the rule table's check
// reports it (docs/compilers/openapi.md#constraints).
func TestApplyExclusive_AMalformedNumericBoundIsDropped(t *testing.T) {
	t.Parallel()
	got, _, diagsReports := Constraints(standaloneSchema(schemaFromYAML(t, "type: number\nexclusiveMaximum: .inf\n")), AllBounds, false, "/p", sourced(0))
	diags := diagsReports.Diagnostics()

	assert.Empty(t, diags)
	assert.Nil(t, got)
}

// TestConstraints_CoDeclaredBoundsBothReachAField pins the 2020-12 rule that a
// side's two keywords are independent and conjunctive: ir.Constraints has a
// field for each, and neither is chosen over the other.
//
// The rows come in pairs that swap which keyword is the tighter while keeping
// the same two magnitudes. One slot per side would answer both rows of a pair
// with the tighter bound alone, so a swap would diff as a different kind of
// change, and a revision moving only the looser keyword as none (GitHub #425).
//
// Nothing is kept verbatim or reported: with both keywords present there is no
// kept bound and no degradation.
func TestConstraints_CoDeclaredBoundsBothReachAField(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		body string
		want ir.Constraints
	}{
		{
			name: "minimum is the tighter of the pair",
			body: "minimum: 10\nexclusiveMinimum: 0\n",
			want: ir.Constraints{Min: new(ir.DecimalLiteral("10")), ExclusiveMin: new(ir.DecimalLiteral("0"))},
		},
		{
			name: "exclusiveMinimum is the tighter of the pair",
			body: "minimum: 0\nexclusiveMinimum: 10\n",
			want: ir.Constraints{Min: new(ir.DecimalLiteral("0")), ExclusiveMin: new(ir.DecimalLiteral("10"))},
		},
		{
			name: "equal minimums are two keywords, not one",
			body: "minimum: 5\nexclusiveMinimum: 5\n",
			want: ir.Constraints{Min: new(ir.DecimalLiteral("5")), ExclusiveMin: new(ir.DecimalLiteral("5"))},
		},
		{
			name: "maximum is the tighter of the pair",
			body: "maximum: 10\nexclusiveMaximum: 100\n",
			want: ir.Constraints{Max: new(ir.DecimalLiteral("10")), ExclusiveMax: new(ir.DecimalLiteral("100"))},
		},
		{
			name: "exclusiveMaximum is the tighter of the pair",
			body: "maximum: 100\nexclusiveMaximum: 10\n",
			want: ir.Constraints{Max: new(ir.DecimalLiteral("100")), ExclusiveMax: new(ir.DecimalLiteral("10"))},
		},
		{
			name: "both sides co-declared keep all four keywords",
			body: "minimum: 10\nexclusiveMinimum: 20\nmaximum: 100\nexclusiveMaximum: 999\n",
			want: ir.Constraints{
				Min: new(ir.DecimalLiteral("10")), ExclusiveMin: new(ir.DecimalLiteral("20")),
				Max: new(ir.DecimalLiteral("100")), ExclusiveMax: new(ir.DecimalLiteral("999")),
			},
		},
		{
			name: "a pair no float64 tells apart keeps both literals",
			body: "minimum: 9007199254740993\nexclusiveMinimum: 9007199254740992\n",
			want: ir.Constraints{Min: new(ir.DecimalLiteral("9007199254740993")), ExclusiveMin: new(ir.DecimalLiteral("9007199254740992"))},
		},
		{
			name: "one value spelled two ways stays two keywords",
			body: "minimum: 1e2\nexclusiveMinimum: 100\n",
			want: ir.Constraints{Min: new(ir.DecimalLiteral("1e2")), ExclusiveMin: new(ir.DecimalLiteral("100"))},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, kept, diagsReports := Constraints(standaloneSchema(schemaFromYAML(t, "type: number\n"+tc.body)), AllBounds, false, "/p", sourced(3))
			diags := diagsReports.Diagnostics()

			require.NotNil(t, got)
			if diff := cmp.Diff(tc.want, *got); diff != "" {
				t.Errorf("constraints (-want +got):\n%s", diff)
			}
			assert.Empty(t, kept, "every keyword written reaches a field of its own")
			assert.Empty(t, diags, "so there is no degradation to report")
		})
	}
}

// TestConstraints_ABoundNoFloatHoldsIsCarriedVerbatim pins that the fields hold
// the literal the source wrote at magnitudes nothing else here could carry.
// math/big will not build 1e2000000 as a rational and float64 has no room for it
// at all, so a lowering that reduced either bound to a number would have to
// round or fail; ir.NewDecimalLiteral keeps the text, and both keywords keep their own.
func TestConstraints_ABoundNoFloatHoldsIsCarriedVerbatim(t *testing.T) {
	t.Parallel()
	got, kept, diagsReports := Constraints(standaloneSchema(schemaFromYAMLUnvalidated(t,
		"type: number\nminimum: 1.0e2000000\nexclusiveMinimum: 5\nmaximum: 1e-1000001\nexclusiveMaximum: 5\n")),
		AllBounds, false, "/p", sourced(0))
	diags := diagsReports.Diagnostics()

	require.NotNil(t, got)
	want := ir.Constraints{
		Min: new(ir.DecimalLiteral("1.0e2000000")), ExclusiveMin: new(ir.DecimalLiteral("5")),
		Max: new(ir.DecimalLiteral("1e-1000001")), ExclusiveMax: new(ir.DecimalLiteral("5")),
	}
	if diff := cmp.Diff(want, *got); diff != "" {
		t.Errorf("constraints (-want +got):\n%s", diff)
	}
	assert.Empty(t, kept)
	assert.Empty(t, diags)
}

// TestConstraints_OneKeywordPerSideKeepsNothing pins the ordinary case. Every
// keyword written reaches a field, so there is nothing to keep verbatim — an
// entry restating one would give a bound two homes — and nothing to report,
// which a diagnostic on every numeric schema would drown anyway.
func TestConstraints_OneKeywordPerSideKeepsNothing(t *testing.T) {
	t.Parallel()
	for _, body := range []string{
		"minimum: 1\nmaximum: 9\n",
		"exclusiveMinimum: 1\nexclusiveMaximum: 9\n",
		"minimum: 1\nexclusiveMaximum: 9\n",
	} {
		t.Run(body, func(t *testing.T) {
			t.Parallel()
			got, kept, diagsReports := Constraints(standaloneSchema(schemaFromYAML(t, "type: number\n"+body)), AllBounds, false, "/p", sourced(0))
			diags := diagsReports.Diagnostics()

			require.NotNil(t, got)
			assert.Empty(t, diags)
			assert.Empty(t, kept)
		})
	}
}

// TestApplyExclusiveFlag_ThreeZeroModifierMovesTheBound pins the 3.0 arm. There
// exclusiveMinimum is a boolean modifying the minimum beside it, so "minimum:
// 10, exclusiveMinimum: true" is "x > 10", which ir.Constraints spells as
// ExclusiveMin. The literal moves into the exclusive field and the inclusive
// one is left empty, so a 3.0 document and its 3.1 translation lower alike.
//
// The second case is exclusive on one side only: flagging the wrong side is
// symmetric when both sides declare the modifier, so only it can tell a
// crossed-over read from a correct one.
func TestApplyExclusiveFlag_ThreeZeroModifierMovesTheBound(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		body string
		want ir.Constraints
	}{
		{
			name: "both sides modified",
			body: "minimum: 10\nexclusiveMinimum: true\nmaximum: 20\nexclusiveMaximum: true\n",
			want: ir.Constraints{ExclusiveMin: new(ir.DecimalLiteral("10")), ExclusiveMax: new(ir.DecimalLiteral("20"))},
		},
		{
			name: "only the side that wrote the modifier moves",
			body: "minimum: 10\nexclusiveMinimum: true\nmaximum: 20\n",
			want: ir.Constraints{ExclusiveMin: new(ir.DecimalLiteral("10")), Max: new(ir.DecimalLiteral("20"))},
		},
		{
			name: "a false modifier leaves the bound where it is",
			body: "minimum: 10\nexclusiveMinimum: false\nmaximum: 20\nexclusiveMaximum: false\n",
			want: ir.Constraints{Min: new(ir.DecimalLiteral("10")), Max: new(ir.DecimalLiteral("20"))},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, kept, diagsReports := Constraints(standaloneSchema(schemaFromYAML(t, "type: number\n"+tc.body)), AllBounds, true, "/p", sourced(0))
			diags := diagsReports.Diagnostics()

			require.NotNil(t, got)
			if diff := cmp.Diff(tc.want, *got); diff != "" {
				t.Errorf("constraints (-want +got):\n%s", diff)
			}
			assert.Empty(t, kept)
			assert.Empty(t, diags)
		})
	}
}

// TestApplyExclusiveFlag_AModifierWithNoBoundIsKeptAndReported pins the 3.0
// modifier that modifies nothing. Draft-4 requires minimum wherever
// exclusiveMinimum appears, but the loader hands the keywords over unchecked,
// so dropping one would lose a declared keyword without a report. It is kept verbatim
// at its own pointer and reported instead.
//
// Both sides are declared because they share one keptBounds: a schema leaving a
// kept bound on each must keep both entries.
func TestApplyExclusiveFlag_AModifierWithNoBoundIsKeptAndReported(t *testing.T) {
	t.Parallel()
	got, kept, diagsReports := Constraints(standaloneSchema(schemaFromYAML(t,
		"type: number\nexclusiveMinimum: true\nexclusiveMaximum: true\n")), AllBounds, true, "/p", sourced(3))
	diags := diagsReports.Diagnostics()

	assert.Nil(t, got, "a modifier that bounds nothing leaves no constraint behind")
	require.Len(t, kept, 2, "each side keeps its own modifier; got %v", kept)
	for _, want := range []struct {
		key     string
		pointer jsontext.Pointer
	}{
		{"openapi:exclusiveMinimum", "/p/exclusiveMinimum"},
		{"openapi:exclusiveMaximum", "/p/exclusiveMaximum"},
	} {
		entry := openapitest.RequireEntry(t, kept, want.key, "%s survives the other side", want.key)
		assert.Equal(t, "true", string(entry.Value), "the boolean is the whole of what it said")
		assert.Equal(t, ir.ReasonDegradedLowering, entry.Reason)
		assert.Equal(t, ir.Provenance{Source: 3, Pointer: want.pointer}, entry.Provenance)
	}

	require.Len(t, diags, 2, "and each side reports its own")
	for _, diagnostic := range diags {
		assert.Equal(t, ir.SeverityWarning, diagnostic.Severity)
		assert.Equal(t, diag.DegradedConstruct, diagnostic.Code)
		assert.Contains(t, diagnostic.Message, "bounds nothing")
	}
	assert.Contains(t, diags[0].Message, "exclusiveMinimum is true with no minimum beside it")
	assert.Contains(t, diags[1].Message, "exclusiveMaximum is true with no maximum beside it")
}

// TestConstraints_AttributesAKeptModifierAtItsKeyword pins GitHub #522: a 3.0
// exclusiveMinimum modifier kept (because no minimum sits beside
// it to make exclusive) is located at its own keyword, so an overlay that
// rewrote just that keyword is who the kept entry names.
func TestConstraints_AttributesAKeptModifierAtItsKeyword(t *testing.T) {
	t.Parallel()
	_, kept, diagsReports := Constraints(standaloneSchema(schemaFromYAML(t, "type: number\nexclusiveMinimum: true\n")),
		AllBounds, true, "/p", overlaid("/p/exclusiveMinimum"))
	diags := diagsReports.Diagnostics()

	entry := openapitest.RequireEntry(t, kept, "openapi:exclusiveMinimum")
	assert.Equal(t, ir.Provenance{Pointer: "/p/exclusiveMinimum", WrittenBy: 1}, entry.Provenance)
	require.Len(t, diags, 1, "the orphaned modifier is still reported")
}

// TestApplyExclusiveFlag_AnUnreadableBoundIsNotAMissingOne pins the difference
// between a minimum nobody wrote and one that would not read. fillDecimal
// leaves the parsed slot nil in both cases, so a modifier reading only the slot
// took the second for the first: it drew a diagnostic asserting the keyword was
// absent, and parked the modifier under Unmodeled as an orphan — on a schema
// that wrote the bound on the line above. The bad literal is the rule table's
// to report (docs/compilers/openapi.md#constraints), so nothing is said here.
func TestApplyExclusiveFlag_AnUnreadableBoundIsNotAMissingOne(t *testing.T) {
	t.Parallel()
	got, kept, diagsReports := Constraints(standaloneSchema(schemaFromYAML(t,
		"type: number\nminimum: .inf\nexclusiveMinimum: true\n")), AllBounds, true, "/p", sourced(3))
	diags := diagsReports.Diagnostics()

	assert.Nil(t, got, "an unreadable bound leaves no constraint behind")
	assert.Empty(t, kept, "the modifier modifies a bound that was written; it is no orphan")
	assert.Empty(t, diags, "the bad literal is the whole complaint, and it is load's")
}

// TestExactCount_StatesOnlyAnExactCount pins what a reader of a count takes
// from the model: its reading where the literal states it, and none where it
// does not, so no bound names a number the source does not write.
func TestExactCount_StatesOnlyAnExactCount(t *testing.T) {
	t.Parallel()
	exact := new(int64(3))
	assert.Same(t, exact, ExactCount(standaloneSchema(schemaFromYAMLUnvalidated(t, "minLength: 3")), "minLength", exact))
	assert.Nil(t, ExactCount(standaloneSchema(schemaFromYAMLUnvalidated(t, "minLength: 99999999999999999999")), "minLength", new(int64(0))))
}
