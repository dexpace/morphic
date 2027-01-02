// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package ir_test

import (
	"encoding/json/v2"
	"reflect"
	"slices"
	"testing"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
)

// TestNewDiagnostic_CoercesMessageToValidUTF8 covers the constructor's message
// contract: valid input is preserved exactly, and each ill-formed byte run is
// replaced by a single U+FFFD. Coercion is what keeps invariant #7 honest for
// diagnostics — see TestNewDiagnostic_RoundTripsByteForByte.
func TestNewDiagnostic_CoercesMessageToValidUTF8(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "plain ascii", in: "no problem here", want: "no problem here"},
		{name: "valid multibyte", in: "café ☕ 音", want: "café ☕ 音"},
		{name: "empty", in: "", want: ""},
		// "\xe0\xa5" is the truncated lead of U+0965 (E0 A5 A5): one ill-formed run.
		{name: "truncated rune", in: "bad \xe0\xa5 here", want: "bad \uFFFD here"},
		// Two separate ill-formed runs → two replacements.
		{name: "two bad runs", in: "\xff a \xfe", want: "\uFFFD a \uFFFD"},
		{name: "trailing bad byte", in: "tail \xc3", want: "tail \uFFFD"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			diagnostic := ir.NewDiagnostic(ir.SeverityError, "openapi/validation", tt.in, ir.Provenance{})
			assert.Equal(t, tt.want, diagnostic.Message)
			assert.True(t, utf8.ValidString(diagnostic.Message), "coerced message must be valid UTF-8")
		})
	}
}

// TestNewDiagnostic_PreservesOtherFields confirms the constructor only touches
// the message: severity, code, and provenance pass through verbatim.
func TestNewDiagnostic_PreservesOtherFields(t *testing.T) {
	t.Parallel()
	prov := ir.Provenance{Source: 2, Pointer: "/paths/~1x", Inferred: "pagination-name-match"}
	diagnostic := ir.NewDiagnostic(ir.SeverityWarning, "openapi/degraded-construct", "fine", prov)
	assert.Equal(t, ir.SeverityWarning, diagnostic.Severity)
	assert.Equal(t, "openapi/degraded-construct", diagnostic.Code)
	assert.Equal(t, "fine", diagnostic.Message)
	assert.Equal(t, prov, diagnostic.Provenance)
}

// TestNewDiagnostic_RoundTripsByteForByte is the invariant #7 property: a
// constructed diagnostic survives marshal → unmarshal → marshal unchanged.
// Without coercion, marshaling the raw ill-formed bytes would fail outright —
// encoding/json/v2 refuses invalid UTF-8 rather than substituting U+FFFD — so
// the round trip depends entirely on NewDiagnostic having already made
// diagnostic.Message valid before either marshal runs.
func TestNewDiagnostic_RoundTripsByteForByte(t *testing.T) {
	t.Parallel()
	diagnostic := ir.NewDiagnostic(ir.SeverityError, "openapi/validation", "bad \xe0\xa5 byte", ir.Provenance{})

	first, err := json.Marshal(diagnostic)
	require.NoError(t, err)
	var back ir.Diagnostic
	require.NoError(t, json.Unmarshal(first, &back))
	second, err := json.Marshal(back)
	require.NoError(t, err)

	assert.Equal(t, string(first), string(second), "re-encoding is byte-for-byte stable")
	assert.Equal(t, diagnostic, back, "the in-memory diagnostic survives a JSON round-trip")
}

// TestProvenance_JSONEncodesEachLocatorUnderItsOwnKey pins the wire shape
// docs/ir/provenance.md promises: each kind of locator sits under its own JSON
// member, so a consumer can tell a pointer from a position from a node by the
// key alone rather than by parsing the value. The pointer-only row is
// byte-identical to what 0.5.0 wrote — the field was already a string on the
// wire, so the type change underneath it is invisible to a consumer reading
// JSON.
func TestProvenance_JSONEncodesEachLocatorUnderItsOwnKey(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		prov ir.Provenance
		want string
	}{
		{
			name: "pointer only",
			prov: ir.Provenance{Source: 0, Pointer: "/paths/~1x"},
			want: `{"source":0,"pointer":"/paths/~1x"}`,
		},
		{
			name: "position with line and column",
			prov: ir.Provenance{Source: 0, Position: ir.Position{Line: 5, Column: 1}},
			want: `{"source":0,"position":{"line":5,"column":1}}`,
		},
		{
			name: "position with line only",
			prov: ir.Provenance{Source: 0, Position: ir.Position{Line: 5}},
			want: `{"source":0,"position":{"line":5}}`,
		},
		{
			name: "node only",
			prov: ir.Provenance{Source: ir.NoSource, Node: "operation/x"},
			want: `{"source":-1,"node":"operation/x"}`,
		},
		{
			name: "zero value",
			prov: ir.Provenance{},
			want: `{"source":0}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			raw, err := json.Marshal(tt.prov, json.Deterministic(true))
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(raw))

			var back ir.Provenance
			require.NoError(t, json.Unmarshal(raw, &back))
			assert.Equal(t, tt.prov, back, "each locator survives a decode round-trip")
		})
	}
}

// TestSourceInfo_JSONEncodesSelfURI pins SelfURI's wire shape byte for byte: a
// `selfURI` member after the other three when one was declared, and no member
// at all when none was, since empty is the one spelling of none. Each row
// decodes back to the value it encoded.
func TestSourceInfo_JSONEncodesSelfURI(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		info ir.SourceInfo
		want string
	}{
		{
			name: "a declared $self writes selfURI",
			info: ir.SourceInfo{
				Format:  "openapi@3.2",
				Path:    "openapi.yaml",
				Hash:    "abc123",
				SelfURI: "https://example.com/api/openapi.yaml",
			},
			want: `{"format":"openapi@3.2","path":"openapi.yaml","hash":"abc123",` +
				`"selfURI":"https://example.com/api/openapi.yaml"}`,
		},
		{
			name: "no $self writes no key",
			info: ir.SourceInfo{Format: "openapi@3.2", Path: "openapi.yaml", Hash: "abc123"},
			want: `{"format":"openapi@3.2","path":"openapi.yaml","hash":"abc123"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			raw, err := json.Marshal(tt.info, json.Deterministic(true))
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(raw))

			var back ir.SourceInfo
			require.NoError(t, json.Unmarshal(raw, &back))
			assert.Equal(t, tt.info, back, "the source survives a decode round-trip")
		})
	}
}

// TestSeverities_ListsEveryConstant holds the one ranked list of severities to
// the constants this package declares, both ways. A severity declared and not
// listed would be refused as unknown by every reader that checks or ranks one,
// the engine's verdict among them, while a stage's own tests stayed green.
func TestSeverities_ListsEveryConstant(t *testing.T) {
	t.Parallel()
	consts := declaredConstsOfType(t, "Severity")
	require.NotEmpty(t, consts, "the ir sources must declare Severity constants")
	declared := make([]ir.Severity, 0, len(consts))
	for _, declaredConst := range consts {
		declared = append(declared, ir.Severity(declaredConst.Value))
	}
	slices.Sort(declared)

	listed := ir.Severities()
	slices.Sort(listed)
	assert.Empty(t, cmp.Diff(declared, listed),
		"Severities must name every Severity constant, once each (-declared +listed)")
}

// TestSeverity_RankOrdersLeastSevereFirst pins the order a threshold compares
// by: each severity ranks at its position in Severities, info lowest, and is
// Valid.
func TestSeverity_RankOrdersLeastSevereFirst(t *testing.T) {
	t.Parallel()
	ranked := []ir.Severity{ir.SeverityInfo, ir.SeverityWarning, ir.SeverityError}
	assert.Empty(t, cmp.Diff(ranked, ir.Severities()))
	for want, sev := range ranked {
		got, ok := sev.Rank()
		require.True(t, ok, "%s", sev)
		assert.Equal(t, want, got, "%s", sev)
		assert.True(t, sev.Valid(), "%s", sev)
	}
}

// TestSeverity_UnknownIsInvalid pins the other direction: a value no constant
// declares ranks nowhere and is not Valid, the empty one and the near misses a
// stage writes by hand instead of the constant among them.
func TestSeverity_UnknownIsInvalid(t *testing.T) {
	t.Parallel()
	for _, sev := range []ir.Severity{"", "fatal", "Error", "warn", " info"} {
		_, ok := sev.Rank()
		assert.False(t, ok, "%q", sev)
		assert.False(t, sev.Valid(), "%q", sev)
	}
}

// TestSeverityNames_SpellsMostSevereFirst pins the order a message naming the
// severities lists them in, the reverse of their rank.
func TestSeverityNames_SpellsMostSevereFirst(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"error", "warning", "info"}, ir.SeverityNames())
}

// TestFirstError_Cases covers the shapes call sites depend on: no
// diagnostics, diagnostics with no error severity, and diagnostics carrying
// more than one error — where the first, not the last, must be returned.
func TestFirstError_Cases(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		diags  []ir.Diagnostic
		want   ir.Diagnostic
		wantOK bool
	}{
		{name: "nil", diags: nil, want: ir.Diagnostic{}, wantOK: false},
		{
			name: "no errors",
			diags: []ir.Diagnostic{
				{Severity: ir.SeverityWarning, Code: "w"},
				{Severity: ir.SeverityInfo, Code: "i"},
			},
			want:   ir.Diagnostic{},
			wantOK: false,
		},
		{
			name: "returns the first error, not the last",
			diags: []ir.Diagnostic{
				{Severity: ir.SeverityWarning, Code: "w"},
				{Severity: ir.SeverityError, Code: "first"},
				{Severity: ir.SeverityError, Code: "second"},
			},
			want:   ir.Diagnostic{Severity: ir.SeverityError, Code: "first"},
			wantOK: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := ir.FirstError(tt.diags)
			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestHasError_Cases covers HasError's boolean-only form over the same shapes
// TestFirstError_Cases exercises, confirming it agrees with FirstError's ok
// value without exposing the matched Diagnostic.
func TestHasError_Cases(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		diags []ir.Diagnostic
		want  bool
	}{
		{name: "nil", diags: nil, want: false},
		{name: "no errors", diags: []ir.Diagnostic{{Severity: ir.SeverityWarning}}, want: false},
		{name: "has an error", diags: []ir.Diagnostic{{Severity: ir.SeverityError}}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, ir.HasError(tt.diags))
		})
	}
}

// TestSourceHash_IsTheLowercaseHexSHA256 pins the spelling against published
// SHA-256 vectors rather than against the standard library it calls, so a
// change of case or encoding fails here before any hash it wrote is compared.
func TestSourceHash_IsTheLowercaseHexSHA256(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", ir.SourceHash(nil))
	assert.Equal(t, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", ir.SourceHash([]byte("abc")))
}

// TestMergeDiagnostics_KeepsEachFindingOnceInOrder pins the union both of a
// compiler's channels are read through: the stored list first, then each
// produced finding it does not hold, a repeat within produced kept as it is.
func TestMergeDiagnostics_KeepsEachFindingOnceInOrder(t *testing.T) {
	t.Parallel()
	a := ir.NewDiagnostic(ir.SeverityError, "x/a", "a", ir.Provenance{})
	b := ir.NewDiagnostic(ir.SeverityWarning, "x/b", "b", ir.Provenance{})
	diagnostic := ir.NewDiagnostic(ir.SeverityInfo, "x/c", "c", ir.Provenance{Source: 1})

	assert.Equal(t, []ir.Diagnostic{a, b, diagnostic}, ir.MergeDiagnostics([]ir.Diagnostic{a, b}, []ir.Diagnostic{b, diagnostic}))
	assert.Equal(t, []ir.Diagnostic{diagnostic, a}, ir.MergeDiagnostics(nil, []ir.Diagnostic{diagnostic, a}))
	stored := []ir.Diagnostic{a}
	assert.Equal(t, stored, ir.MergeDiagnostics(stored, nil), "nothing produced leaves the stored list as it is")
}

// TestMergeDiagnostics_NeverWritesThroughAnAliasedList covers the two lists
// sharing one backing array, as a compiler returning the slice it stored makes
// them: appending to stored in place would overwrite produced before it is read.
// produced opens with a finding stored holds, so a write in place lands on an
// entry that differs from what it writes.
func TestMergeDiagnostics_NeverWritesThroughAnAliasedList(t *testing.T) {
	t.Parallel()
	a := ir.NewDiagnostic(ir.SeverityError, "x/a", "a", ir.Provenance{})
	diagnostic := ir.NewDiagnostic(ir.SeverityError, "x/c", "c", ir.Provenance{})
	backing := []ir.Diagnostic{a, a, diagnostic}

	merged := ir.MergeDiagnostics(backing[:1], backing[1:])

	assert.Equal(t, []ir.Diagnostic{a, diagnostic}, merged)
	assert.Equal(t, []ir.Diagnostic{a, a, diagnostic}, backing, "the lists merged from are left as they were")
}

// TestProvenance_InTableAdmitsTheTableAndTheSentinelAlone pins both edges of a
// table and the one sentinel the IR declares: any other negative index is a
// second, undeclared sentinel.
func TestProvenance_InTableAdmitsTheTableAndTheSentinelAlone(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		source, n int
		want      bool
	}{
		{0, 1, true},
		{1, 2, true},
		{ir.NoSource, 0, true},
		{ir.NoSource, 3, true},
		{0, 0, false},
		{1, 1, false},
		{ir.NoSource - 1, 3, false},
	} {
		assert.Equal(t, tc.want, ir.Provenance{Source: tc.source}.InTable(tc.n), "source %d of %d", tc.source, tc.n)
	}
}

// TestFirstOutsideTable_NamesTheFirstFindingNoEntryHolds pins the finding a
// holder of a table reports: the first whose index the table lacks, past a
// sentinel and an in-range one, and none when each indexes an entry.
func TestFirstOutsideTable_NamesTheFirstFindingNoEntryHolds(t *testing.T) {
	t.Parallel()
	at := func(source int) ir.Diagnostic {
		return ir.NewDiagnostic(ir.SeverityWarning, "x/at", "m", ir.Provenance{Source: source})
	}

	got, out := ir.FirstOutsideTable([]ir.Diagnostic{at(ir.NoSource), at(1), at(2), at(-2)}, 2)
	assert.True(t, out)
	assert.Equal(t, at(2), got, "the first past the table, not a later one")

	got, out = ir.FirstOutsideTable([]ir.Diagnostic{at(0), at(-2), at(2)}, 2)
	assert.True(t, out)
	assert.Equal(t, at(-2), got, "a sentinel the IR does not declare is outside every table")

	got, out = ir.FirstOutsideTable([]ir.Diagnostic{at(0), at(ir.NoSource), at(1)}, 2)
	assert.False(t, out)
	assert.Equal(t, ir.Diagnostic{}, got)

	_, out = ir.FirstOutsideTable(nil, 0)
	assert.False(t, out, "no finding indexes nothing")
}

// TestSourceInfo_IsOverlayReadsTheFormatTag pins how an overlay's entry is
// told from the spec's and from another document's: by the format before the
// version, whatever the version, and never by a format that only starts alike.
func TestSourceInfo_IsOverlayReadsTheFormatTag(t *testing.T) {
	t.Parallel()
	for format, want := range map[string]bool{
		"overlay@1.0.0": true,
		"overlay@1.1.0": true,
		"openapi@3.1":   false,
		"overlay":       false,
		"overlays@1.0":  false,
		"":              false,
	} {
		assert.Equal(t, want, ir.SourceInfo{Format: format}.IsOverlay(), format)
	}
}

// relatedDiagnostic is a finding concerning a second place and two nodes.
func relatedDiagnostic() ir.Diagnostic {
	diagnostic := ir.NewDiagnostic(ir.SeverityWarning, "x/conflict", "m", ir.Provenance{Pointer: "/a"})
	diagnostic.Related = []ir.Related{
		{Role: ir.RelatedPrevailing, Provenance: ir.Provenance{Pointer: "/b", WrittenBy: 1, Position: ir.Position{Line: 2, Column: 3}}},
		{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Source: ir.NoSource, Node: "property/x/m"}},
		{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Source: ir.NoSource, Node: "property/x/n", Inferred: "h"}},
	}
	return diagnostic
}

// TestDiagnostic_RelatedRoundTripsAndIsAbsentWhenEmpty pins the member's
// encoding: its entries in order, each with its role, and no member at all for
// a finding about one place, nil or empty.
func TestDiagnostic_RelatedRoundTripsAndIsAbsentWhenEmpty(t *testing.T) {
	t.Parallel()
	want := relatedDiagnostic()
	encoded, err := json.Marshal(want, json.Deterministic(true))
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"related":[{"role":"prevailing","provenance":{"source":0,"pointer":"/b","writtenBy":1,`)
	var back ir.Diagnostic
	require.NoError(t, json.Unmarshal(encoded, &back))
	assert.Equal(t, want, back)

	for _, none := range [][]ir.Related{nil, {}} {
		want.Related = none
		encoded, err := json.Marshal(want, json.Deterministic(true))
		require.NoError(t, err)
		assert.NotContains(t, string(encoded), "related")
	}
}

// TestRelatedRole_ValidHoldsTheDeclaredRoles pins the set a consumer switches
// on, in the order a finding lists its entries by.
func TestRelatedRole_ValidHoldsTheDeclaredRoles(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []ir.RelatedRole{ir.RelatedPrevailing, ir.RelatedAffectedNode}, ir.RelatedRoles())
	for _, role := range ir.RelatedRoles() {
		assert.True(t, role.Valid(), "%q", role)
	}
	assert.False(t, ir.RelatedRole("").Valid())
	assert.False(t, ir.RelatedRole("Kept").Valid())
}

// TestDiagnostic_KeyIsTheWholeValue changes each field of a finding and of a
// related entry alone, and moves text between two neighbouring fields: every
// one is another key, and an equal value is the same one.
func TestDiagnostic_KeyIsTheWholeValue(t *testing.T) {
	t.Parallel()
	base := relatedDiagnostic()
	same := relatedDiagnostic()
	assert.Equal(t, base.Key(), same.Key())
	plain := ir.Diagnostic{Code: "x/y"}
	assert.Equal(t, plain.Key(), ir.Diagnostic{Code: "x/y", Related: []ir.Related{}}.Key(), "no entry and an empty list are one")

	changes := map[string]func(*ir.Diagnostic){
		"severity":        func(diagnostic *ir.Diagnostic) { diagnostic.Severity = ir.SeverityInfo },
		"code":            func(diagnostic *ir.Diagnostic) { diagnostic.Code = "x/other" },
		"message":         func(diagnostic *ir.Diagnostic) { diagnostic.Message = "n" },
		"provenance":      func(diagnostic *ir.Diagnostic) { diagnostic.Provenance.Pointer = "/c" },
		"no entries":      func(diagnostic *ir.Diagnostic) { diagnostic.Related = nil },
		"one entry fewer": func(diagnostic *ir.Diagnostic) { diagnostic.Related = diagnostic.Related[:2] },
		"entries swapped": func(diagnostic *ir.Diagnostic) {
			diagnostic.Related[1], diagnostic.Related[2] = diagnostic.Related[2], diagnostic.Related[1]
		},
		"role":             func(diagnostic *ir.Diagnostic) { diagnostic.Related[0].Role = ir.RelatedAffectedNode },
		"related source":   func(diagnostic *ir.Diagnostic) { diagnostic.Related[0].Provenance.Source = 1 },
		"related pointer":  func(diagnostic *ir.Diagnostic) { diagnostic.Related[0].Provenance.Pointer = "/c" },
		"related writer":   func(diagnostic *ir.Diagnostic) { diagnostic.Related[0].Provenance.WrittenBy = 2 },
		"related line":     func(diagnostic *ir.Diagnostic) { diagnostic.Related[0].Provenance.Position.Line = 9 },
		"related column":   func(diagnostic *ir.Diagnostic) { diagnostic.Related[0].Provenance.Position.Column = 9 },
		"related node":     func(diagnostic *ir.Diagnostic) { diagnostic.Related[1].Provenance.Node = "property/x/o" },
		"related inferred": func(diagnostic *ir.Diagnostic) { diagnostic.Related[2].Provenance.Inferred = "g" },
		"text moved between fields": func(diagnostic *ir.Diagnostic) {
			diagnostic.Related[1].Provenance.Pointer, diagnostic.Related[1].Provenance.Node = "p", "/x/m"
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			changed := relatedDiagnostic()
			change(&changed)
			assert.NotEqual(t, base.Key(), changed.Key())
		})
	}

	spaced := func(node string, inferred ir.Inferred) ir.DiagnosticKey {
		return ir.Diagnostic{Related: []ir.Related{{Provenance: ir.Provenance{Node: node, Inferred: inferred}}}}.Key()
	}
	assert.NotEqual(t, spaced("p/x b", "c"), spaced("property/x", "b c"), "a space between two neighbouring fields is no boundary")
}

// TestMergeDiagnostics_TellsFindingsApartByTheirRelatedEntries holds the merge
// to the whole value: two findings alike but for what else they concern are
// both kept, and one held already is not added again.
func TestMergeDiagnostics_TellsFindingsApartByTheirRelatedEntries(t *testing.T) {
	t.Parallel()
	a := relatedDiagnostic()
	b := relatedDiagnostic()
	b.Related = b.Related[:1]
	assert.Equal(t, []ir.Diagnostic{a, b}, ir.MergeDiagnostics([]ir.Diagnostic{a}, []ir.Diagnostic{relatedDiagnostic(), b}))
}

// TestDiagnostic_KeyReadsEveryFieldOfARelatedEntry sets each field an entry
// holds alone, however deep, and requires another key for each: a field
// Provenance gains is one the key must read, and this fails if it does not.
func TestDiagnostic_KeyReadsEveryFieldOfARelatedEntry(t *testing.T) {
	t.Parallel()
	var leaves [][]int
	var walk func(typ reflect.Type, at []int)
	walk = func(typ reflect.Type, at []int) {
		for i := range typ.NumField() {
			next := append(slices.Clone(at), i)
			if typ.Field(i).Type.Kind() == reflect.Struct {
				walk(typ.Field(i).Type, next)
				continue
			}
			leaves = append(leaves, next)
		}
	}
	walk(reflect.TypeFor[ir.Related](), nil)
	require.NotEmpty(t, leaves)

	base := ir.Diagnostic{Related: []ir.Related{{}}}
	for _, at := range leaves {
		changed := ir.Diagnostic{Related: []ir.Related{{}}}
		field := reflect.ValueOf(&changed.Related[0]).Elem().FieldByIndex(at)
		switch field.Kind() {
		case reflect.String:
			field.SetString("x")
		case reflect.Int:
			field.SetInt(7)
		default:
			require.Failf(t, "a kind the test cannot set", "field %v is a %s", at, field.Kind())
		}
		assert.NotEqual(t, base.Key(), changed.Key(), "field %v", at)
	}
}
