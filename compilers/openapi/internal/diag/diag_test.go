// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package diag_test

import (
	"encoding/json/v2"
	"go/constant"
	"go/types"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/internal/decls"
	"github.com/dexpace/morphic/ir"
)

// TestNewf_PopulatesEveryField is the reason this constructor exists: severity,
// code and provenance are always set, and the message is formatted rather than
// taken verbatim. A site that built an ir.Diagnostic by hand could omit any of
// them.
func TestNewf_PopulatesEveryField(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		sev         ir.Severity
		code        string
		prov        ir.Provenance
		format      string
		args        []any
		wantMessage string
	}{
		{
			name: "a formatted message", sev: ir.SeverityError, code: diag.UnresolvedRef,
			prov:   ir.Provenance{Source: 0, Pointer: "/components/schemas/A"},
			format: "unresolved $ref %q", args: []any{"#/nope"},
			wantMessage: `unresolved $ref "#/nope"`,
		},
		{
			name: "no arguments leaves the format alone", sev: ir.SeverityInfo,
			code: diag.FalseSchema, format: "boolean false schema matches nothing",
			wantMessage: "boolean false schema matches nothing",
		},
		{
			name: "several arguments in order", sev: ir.SeverityWarning,
			code: diag.ConflictingRedeclaration, format: "%s disagrees with %s at %d",
			args:        []any{"minimum", "exclusiveMinimum", 10},
			wantMessage: "minimum disagrees with exclusiveMinimum at 10",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			diagnostic := diag.Newf(tc.sev, tc.code, tc.prov, tc.format, tc.args...)
			assert.Equal(t, tc.sev, diagnostic.Severity)
			assert.Equal(t, tc.code, diagnostic.Code)
			assert.Equal(t, tc.prov, diagnostic.Provenance)
			assert.Equal(t, tc.wantMessage, diagnostic.Message)
		})
	}
}

// TestNewf_SanitizesInvalidUTF8 pins invariant #7 at the compiler boundary. A
// third-party validator that truncates a multibyte rune hands this constructor
// ill-formed bytes, which Newf must scrub before the message reaches an
// ir.Diagnostic: marshaling refuses invalid UTF-8 outright rather than
// rewriting it, so an unsanitized message would fail to marshal at all, not
// merely lose byte-for-byte fidelity. The exhaustive constructor contract lives
// in ir; this proves Newf is wired to it.
func TestNewf_SanitizesInvalidUTF8(t *testing.T) {
	t.Parallel()
	// "\xe0\xa5" is the truncated lead of U+0965 (E0 A5 A5): one ill-formed byte
	// run, coerced to a single U+FFFD.
	diagnostic := diag.Newf(ir.SeverityError, diag.Validation, ir.Provenance{}, "bad byte %s here", "\xe0\xa5")
	require.True(t, utf8.ValidString(diagnostic.Message), "message must be valid UTF-8")
	assert.Equal(t, "bad byte � here", diagnostic.Message, "ill-formed run collapses to one U+FFFD")

	first, err := json.Marshal(diagnostic)
	require.NoError(t, err)
	var back ir.Diagnostic
	require.NoError(t, json.Unmarshal(first, &back))
	second, err := json.Marshal(back)
	require.NoError(t, err)
	assert.Equal(t, string(first), string(second), "sanitized message round-trips byte-for-byte")
	assert.Equal(t, diagnostic.Message, back.Message, "message survives marshal/unmarshal unchanged")
}

// TestRepeatedParameter_NamesTheFirstSpellingWhereItDiffers pins the words of
// a repeated parameter: the entry it repeats, and that entry's name where it
// is spelled otherwise, as a header's may be.
func TestRepeatedParameter_NamesTheFirstSpellingWhereItDiffers(t *testing.T) {
	t.Parallel()
	assert.Equal(t, `parameter "limit" in "query" repeats the entry at /p/parameters/0`,
		diag.RepeatedParameter("limit", "query", "/p/parameters/0", "limit"))
	assert.Equal(t, `parameter "x-trace" in "header" repeats the entry at /p/parameters/0, spelled "X-Trace", `+
		"as HTTP compares header names in any case",
		diag.RepeatedParameter("x-trace", "header", "/p/parameters/0", "X-Trace"))
}

// TestHasError_Cases pins the gate the load phase uses to tell a refusal from
// advisory findings it must carry forward.
func TestHasError_Cases(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		diags []ir.Diagnostic
		want  bool
	}{
		{name: "no diagnostics is not an error"},
		{
			name: "warnings and hints alone are not an error",
			diags: []ir.Diagnostic{
				{Severity: ir.SeverityWarning}, {Severity: ir.SeverityInfo},
			},
		},
		{
			name: "a single error-severity diagnostic is a refusal",
			diags: []ir.Diagnostic{
				{Severity: ir.SeverityWarning}, {Severity: ir.SeverityError},
			},
			want: true,
		},
		{
			name:  "an error in first position is found too",
			diags: []ir.Diagnostic{{Severity: ir.SeverityError}, {Severity: ir.SeverityInfo}},
			want:  true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, diag.HasError(tc.diags))
		})
	}
}

// codes lists every code this package declares. It is the fixture the two checks
// below share, and adding a code without adding it here leaves the new code
// unchecked — which TestCodes_MatchTheDeclaredSet catches.
func codes() []string {
	return []string{
		diag.Validation, diag.UnsupportedVersion, diag.UnresolvedRef, diag.CyclicRef,
		diag.CycleScanFailed, diag.SourceTooLarge, diag.SourceTooDeep, diag.PointerAmplification, diag.TaggedMapping,
		diag.StreamDocumentsDropped, diag.YAMLVersionMismatch,
		diag.ParseError,
		diag.InvalidOverlay, diag.OverlayFailed,
		diag.OverlayAction, diag.OverlayAnchoredPattern, diag.OverlayReplacedValue, diag.OverlayOriginIncomplete,
		diag.ValidationOnlyKeyword, diag.FalseSchema, diag.EmptyEnum, diag.DuplicateEnumValue, diag.RepeatedEntry,
		diag.InvalidNumericLiteral, diag.InvalidExclusiveBound, diag.InvalidStatusKey,
		diag.DuplicateStatusKey, diag.DuplicateParameter, diag.DuplicateServerName,
		diag.InvalidMethodKey, diag.DegradedConstruct, diag.UnsatisfiableSchema,
		diag.CompositionLowering, diag.DynamicRefExpanded, diag.ConflictingRedeclaration,
		diag.DisjointVisibility,
		diag.AliasAmplification, diag.BudgetExceeded,
		diag.InternalInvariant,
		diag.DuplicateOperationID, diag.ConflictingOperationID, diag.PathItemRefCollision,
		diag.IncompleteSecurityScheme, diag.OAuth2NoFlow, diag.EmptyRequestContent, diag.UnknownEncodingKey,
		diag.UnresolvedSecurityScheme,
		diag.InvalidLink,
		diag.UnmodeledLinkExpression,
		diag.ReservedHeaderName, diag.UnloweredConstruct, diag.UnpreservableConstruct,
		diag.UnknownSchemaKeyword, diag.UnknownObjectKey, diag.UnknownExtension, diag.UnpromotedExtension, diag.UnmodeledConstruct, diag.UnknownKeyLimitExceeded,
		diag.NonObjectFormBody, diag.BodyWithoutSemantics, diag.BodyForbiddenByMethod,
		diag.UnknownKeyUnreachable, diag.UnmodeledKeyCollision,
		diag.InvalidLocationKeyword, diag.InapplicableLocationKeyword,
		diag.MissingArrayItems, diag.LaterVersionConstruct, diag.ItemSchemaOnNonStream,
		diag.InvalidPathKey, diag.InferredNullable, diag.NullableNotApplied, diag.UnsupportedSchemaDialect, diag.InvalidItemsList,
		diag.InferredDiscriminator,
		diag.InferredHTTPDate, diag.AmbiguousIdempotency, diag.AmbiguousReplacement,
		diag.AmbiguousPagination,
	}
}

// TestCodes_AreNamespacedAndDistinct pins what makes a code usable by a consumer
// that allowlists them: each is namespaced to this format, and no two share a
// spelling. A duplicate would make two unrelated findings indistinguishable to
// anything filtering on the code, and the constants themselves cannot collide
// in a way the compiler would notice.
func TestCodes_AreNamespacedAndDistinct(t *testing.T) {
	t.Parallel()
	seen := make(map[string]bool, len(codes()))
	for _, code := range codes() {
		assert.True(t, strings.HasPrefix(code, "openapi/"),
			"%q must be namespaced to the format that emits it", code)
		assert.NotEqual(t, "openapi/", code, "%q carries no name after its namespace", code)
		assert.False(t, seen[code], "two codes share the spelling %q", code)
		seen[code] = true
	}
}

// TestCodes_MatchTheDeclaredSet guards the fixture above against rot. It
// requires codes() to list exactly the exported string constants the package
// declares, so a code added to the package but not to the fixture fails here,
// by name, instead of going unchecked by the two tests that read it.
func TestCodes_MatchTheDeclaredSet(t *testing.T) {
	t.Parallel()
	assert.Empty(t, cmp.Diff(declaredCodes(t), slices.Sorted(slices.Values(codes()))),
		"codes() must list every code the package declares, once each (-declared +listed)")
}

// TestSeries_JoinsItemsAsAnEnglishList pins how Series formats zero, one, two
// and more items without an Oxford comma.
func TestSeries_JoinsItemsAsAnEnglishList(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		items []string
		want  string
	}{
		{name: "nil slice", items: nil, want: ""},
		{name: "empty slice", items: []string{}, want: ""},
		{name: "single item", items: []string{"a"}, want: "a"},
		{name: "single empty item", items: []string{""}, want: ""},
		{name: "two items", items: []string{"a", "b"}, want: "a and b"},
		{name: "three items", items: []string{"a", "b", "c"}, want: "a, b and c"},
		{name: "four items", items: []string{"a", "b", "c", "d"}, want: "a, b, c and d"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, diag.Series(tc.items))
		})
	}
}

// TestQuotedSeries_QuotesAndJoinsItems pins that QuotedSeries wraps each item
// in prefix and suffix, Go-quotes it so control characters and quotes are
// escaped, and joins the results with Series.
func TestQuotedSeries_QuotesAndJoinsItems(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		items          []string
		prefix, suffix string
		want           string
	}{
		{name: "nil slice", items: nil, prefix: "{", suffix: "}", want: ""},
		{name: "empty slice", items: []string{}, want: ""},
		{name: "single item", items: []string{"a"}, want: `"a"`},
		{name: "two items with affixes", items: []string{"b", "a"}, prefix: "{", suffix: "}", want: `"{b}" and "{a}"`},
		{name: "three items", items: []string{" ", "<", ">"}, want: `" ", "<" and ">"`},
		{name: "escapes control characters and quotes", items: []string{"\t", "\x00", `"`}, want: `"\t", "\x00" and "\""`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, diag.QuotedSeries(tc.items, tc.prefix, tc.suffix))
		})
	}
}

// declaredCodes returns, sorted, the value of every exported string constant
// the package declares. The kind is read off the type checker, not the name, so
// an exported constant of another kind is not one and a new code is one
// whatever it is called or however its value is written.
func declaredCodes(t *testing.T) []string {
	t.Helper()
	loadedPackage, err := decls.Load("github.com/dexpace/morphic/compilers/openapi/internal/diag")
	require.NoError(t, err)

	var out []string
	for declaredConst := range loadedPackage.Objects[*types.Const]() {
		if declaredConst.Exported() && declaredConst.Val().Kind() == constant.String {
			out = append(out, constant.StringVal(declaredConst.Val()))
		}
	}
	require.NotEmpty(t, out, "found no declared codes")
	slices.Sort(out)
	return out
}
