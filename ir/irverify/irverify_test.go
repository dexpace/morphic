// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irverify"
)

// validDoc is a minimal structurally-sound document: one model whose registry
// key matches its own Common().ID.
func validDoc() *ir.Document {
	model := &ir.Model{ID: "type/x/Model", Name: ir.Naming{Source: "Model", Canonical: "model"}}
	return &ir.Document{
		IRVersion: ir.IRVersion,
		Types:     ir.TypeRegistry{model.ID: model},
	}
}

// named is the naming of an entity whose source spelling is already a neutral
// word sequence, so the grammar check recomputes the same canonical from it. It
// exists so a fixture built to exercise some other check can satisfy the
// presence rule without spelling a Naming literal at every node.
func named(source string) ir.Naming {
	return ir.Naming{Source: source, Canonical: source}
}

func TestVerify_CleanDocHasNoViolations(t *testing.T) {
	got := verifyDeclared(validDoc())
	assert.Empty(t, got)
}

func TestVerify_NilDocIsAViolation(t *testing.T) {
	got := verifyDeclared(nil)
	require.NotEmpty(t, got)
	assert.Equal(t, "ir/nil-document", got[0].Code)
}

func TestVerify_RegistryKeyMismatchIsAViolation(t *testing.T) {
	doc := validDoc()
	// Re-key the model under an ID that disagrees with its Common().ID. The
	// model's own ID is its declaration and no reference, so the mismatch is
	// the one code drawn.
	typeDef := doc.Types["type/x/Model"]
	delete(doc.Types, "type/x/Model")
	doc.Types["type/x/WrongKey"] = typeDef

	got := verifyDeclared(doc)
	require.NotEmpty(t, got)
	assert.Contains(t, codesOf(got), "ir/type-id-mismatch")
	assert.NotContains(t, codesOf(got), "ir/dangling-type-ref")
}

func TestVerify_SortsSameCodeByPath(t *testing.T) {
	// Eleven properties dangle distinct missing targets, yielding violations that
	// share the ir/dangling-type-ref code. The walk reports them by index, but as
	// bytes Properties[10] sorts before Properties[1], so walk order and Path
	// order part at the second entry. With fewer than eleven the two orders agree
	// and the sort's equal-code tiebreaker would go unexercised.
	const count = 11
	holder := &ir.Model{ID: "type/x/Holder"}
	for i := range count {
		n := strconv.Itoa(i)
		holder.Properties = append(holder.Properties, ir.Property{
			ID:   ir.PropertyID("property/x/Holder/" + n),
			Type: ir.TypeRef{Target: ir.TypeID("type/x/Missing" + n)},
		})
	}
	doc := &ir.Document{Types: ir.TypeRegistry{holder.ID: holder}}

	var got []string
	for _, violation := range verifyDeclared(doc) {
		if violation.Code == "ir/dangling-type-ref" {
			got = append(got, violation.Path)
		}
	}
	require.Len(t, got, count)

	want := make([]string, 0, count)
	for _, i := range []int{0, 10, 1, 2, 3, 4, 5, 6, 7, 8, 9} {
		want = append(want, "document.Types[type/x/Holder].Properties["+strconv.Itoa(i)+"].Type.Target")
	}
	assert.Equal(t, want, got, "same-code violations are ordered by Path as bytes")
}

// codesOf extracts the Code of each violation for order-independent assertions.
func codesOf(vs []irverify.Violation) []string {
	codes := make([]string, len(vs))
	for i, violation := range vs {
		codes[i] = violation.Code
	}
	return codes
}

func TestVerify_NilTypeDefIsAViolation(t *testing.T) {
	// An untyped nil in the Types registry must be reported, not dereferenced:
	// Verify stays a report-only oracle that never panics on a malformed document.
	doc := &ir.Document{Types: ir.TypeRegistry{"type/x/nil": nil}}
	got := verifyDeclared(doc)
	require.NotEmpty(t, got)
	assert.Contains(t, codesOf(got), "ir/nil-type")
}

// TestVerify_TypedNilTypeDefIsAViolation holds a typed nil of every kind, a
// non-nil interface whose Common() and fields still panic, to ir/nil-type
// rather than a crash: a check that asserts one kind and reads it needs the
// guard as much as one reading Common().
func TestVerify_TypedNilTypeDefIsAViolation(t *testing.T) {
	t.Parallel()
	for _, typeDef := range []ir.TypeDef{
		(*ir.Primitive)(nil), (*ir.Scalar)(nil), (*ir.Model)(nil), (*ir.Union)(nil), (*ir.Enum)(nil), (*ir.List)(nil),
		(*ir.Map)(nil), (*ir.Tuple)(nil), (*ir.Literal)(nil), (*ir.External)(nil), (*ir.Any)(nil),
	} {
		doc := &ir.Document{Types: ir.TypeRegistry{"type/x/typednil": typeDef}}
		var got []irverify.Violation
		require.NotPanics(t, func() { got = verifyDeclared(doc) }, "%T", typeDef)
		assert.Contains(t, codesOf(got), "ir/nil-type", "%T", typeDef)
	}
}

func TestVerify_EmptyTypeIDIsAViolation(t *testing.T) {
	doc := &ir.Document{Types: ir.TypeRegistry{"": &ir.Any{}}}
	got := verifyDeclared(doc)
	require.NotEmpty(t, got)
	assert.Equal(t, "ir/empty-type-id", got[0].Code)
}

func TestVerify_EmptyChannelIDIsAViolation(t *testing.T) {
	doc := &ir.Document{Channels: map[ir.ChannelID]ir.Channel{"": {}}}
	got := verifyDeclared(doc)
	require.NotEmpty(t, got)
	assert.Equal(t, "ir/empty-channel-id", got[0].Code)
}

func TestVerify_EmptyMessageIDIsAViolation(t *testing.T) {
	doc := &ir.Document{Messages: map[ir.MessageID]ir.Message{"": {}}}
	got := verifyDeclared(doc)
	require.NotEmpty(t, got)
	assert.Equal(t, "ir/empty-message-id", got[0].Code)
}

func TestVerify_EmptyAuthIDIsAViolation(t *testing.T) {
	doc := &ir.Document{Auth: map[ir.AuthID]ir.AuthScheme{"": {}}}
	got := verifyDeclared(doc)
	require.NotEmpty(t, got)
	assert.Equal(t, "ir/empty-auth-id", got[0].Code)
}

func TestVerify_ChannelIDMismatchIsAViolation(t *testing.T) {
	// Key the channel under an ID that disagrees with its node ID. The node's
	// own ID is no reference, so the mismatch is the one code drawn.
	doc := &ir.Document{Channels: map[ir.ChannelID]ir.Channel{
		"c/x/WrongKey": {ID: "c/x/Ch"},
	}}
	got := verifyDeclared(doc)
	require.NotEmpty(t, got)
	assert.Contains(t, codesOf(got), "ir/channel-id-mismatch")
	assert.NotContains(t, codesOf(got), "ir/dangling-channel-ref")
}

// malformedFindings is a finding breaking each invariant Verify holds a
// document's findings to, read against a table of a spec and a document it
// read, neither an overlay.
func malformedFindings() []ir.Diagnostic {
	finding := func(prov ir.Provenance) ir.Diagnostic {
		return ir.Diagnostic{Severity: ir.SeverityWarning, Code: "c/x", Message: "m", Provenance: prov}
	}
	return []ir.Diagnostic{
		finding(ir.Provenance{Pointer: "components"}),
		finding(ir.Provenance{Position: ir.Position{Line: 0, Column: 3}}),
		finding(ir.Provenance{Source: ir.NoSource, Pointer: "/a"}),
		finding(ir.Provenance{Source: 2}),
		finding(ir.Provenance{WrittenBy: 1}),
		finding(ir.Provenance{Inferred: "b,a,a"}),
		{Severity: ir.SeverityWarning, Code: "c/x", Message: "\xff"},
	}
}

// findingsTable is the source table malformedFindings is read against.
func findingsTable() []ir.SourceInfo {
	return []ir.SourceInfo{{Format: "openapi@3.1", Path: "spec.yaml"}, {Format: "openapi@3.1", Path: "other.yaml"}}
}

// TestVerifyDiagnostics_ReportsWhatVerifyReportsOfADocumentsFindings holds the two
// readings of a finding to one answer: each malformed finding, verified alone,
// draws what Verify reports beneath document.Diagnostics of a document holding
// it, the path rebased onto diagnostics, and all of them at once draw it in
// Verify's order. Each row must draw something, so a finding neither reports
// cannot pass for agreement.
func TestVerifyDiagnostics_ReportsWhatVerifyReportsOfADocumentsFindings(t *testing.T) {
	t.Parallel()
	all := malformedFindings()
	for i, diagnostic := range all {
		want := verifiedFindings([]ir.Diagnostic{diagnostic})
		require.NotEmpty(t, want, "finding %d breaks no invariant Verify reports", i)
		assert.Equal(t, want, irverify.VerifyDiagnostics([]ir.Diagnostic{diagnostic}, findingsTable()), "finding %d", i)
	}
	assert.Equal(t, verifiedFindings(all), irverify.VerifyDiagnostics(all, findingsTable()), "every finding at once")
}

// verifiedFindings returns what Verify reports beneath document.Diagnostics of
// a sound document holding diags, read against findingsTable, each path rebased
// onto findings.
func verifiedFindings(diags []ir.Diagnostic) []irverify.Violation {
	doc := validDoc()
	doc.Sources = findingsTable()
	doc.Diagnostics = diags
	var under []irverify.Violation
	for _, violation := range irverify.Verify(doc) {
		if rest, ok := strings.CutPrefix(violation.Path, "document.Diagnostics"); ok {
			violation.Path = "diagnostics" + rest
			under = append(under, violation)
		}
	}
	return under
}

// TestVerifyDiagnostics_PlacesEachViolationAtItsFinding pins the paths: diagnostics[i]
// is the i-th finding, and a sound one draws nothing.
func TestVerifyDiagnostics_PlacesEachViolationAtItsFinding(t *testing.T) {
	t.Parallel()
	sound := ir.Diagnostic{Severity: ir.SeverityError, Code: "c/x", Message: "m",
		Provenance: ir.Provenance{Source: 1, Pointer: "/a", Position: ir.Position{Line: 2, Column: 1}}}
	broken := sound
	broken.Provenance.Pointer = "a"

	got := irverify.VerifyDiagnostics([]ir.Diagnostic{sound, broken, sound}, findingsTable())
	require.Len(t, got, 1)
	assert.Equal(t, "ir/provenance-pointer-malformed", got[0].Code)
	assert.Equal(t, "diagnostics[1].Provenance", got[0].Path)

	assert.Empty(t, irverify.VerifyDiagnostics([]ir.Diagnostic{sound}, findingsTable()))
	assert.Empty(t, irverify.VerifyDiagnostics(nil, nil))
}

// TestVerifyDiagnostics_ReadsTheSourcesItIsHanded holds the source range to the
// table handed in: a finding in range of one table is out of range of a
// shorter one.
func TestVerifyDiagnostics_ReadsTheSourcesItIsHanded(t *testing.T) {
	t.Parallel()
	diagnostics := []ir.Diagnostic{{Severity: ir.SeverityError, Code: "c/x", Message: "m", Provenance: ir.Provenance{Source: 1}}}
	assert.Empty(t, irverify.VerifyDiagnostics(diagnostics, findingsTable()))
	assert.Equal(t, []string{"ir/provenance-source-out-of-range"}, codesOf(irverify.VerifyDiagnostics(diagnostics, findingsTable()[:1])))
}

// TestVerifyDiagnostics_AnEmptyTableAdmitsOnlyNoSource holds findings read against
// an empty source table to ir.NoSource. Verify admits source 0 there because
// ir/sources-absent reports the table once; findings read alone have no document
// to report it, so source 0, a finding's own or a related entry's, addresses
// nothing and is reported where it stands.
func TestVerifyDiagnostics_AnEmptyTableAdmitsOnlyNoSource(t *testing.T) {
	t.Parallel()
	onSource := func(source int) ir.Diagnostic {
		return ir.Diagnostic{
			Severity: ir.SeverityError, Code: "c/x", Message: "m",
			Provenance: ir.Provenance{Source: source},
			Related:    []ir.Related{{Role: ir.RelatedPrevailing, Provenance: ir.Provenance{Source: source, Node: "t"}}},
		}
	}
	tests := []struct {
		name    string
		sources []ir.SourceInfo
	}{
		{"nil", nil},
		{"empty", []ir.SourceInfo{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := irverify.VerifyDiagnostics([]ir.Diagnostic{onSource(0)}, tc.sources)
			assert.Equal(t, []string{"ir/provenance-source-out-of-range", "ir/provenance-source-out-of-range"}, codesOf(got))
			assert.Equal(t, []string{"diagnostics[0].Provenance", "diagnostics[0].Related[0].Provenance"},
				violationPaths(got, "ir/provenance-source-out-of-range"))

			assert.Empty(t, irverify.VerifyDiagnostics([]ir.Diagnostic{onSource(ir.NoSource)}, tc.sources))
		})
	}
}
