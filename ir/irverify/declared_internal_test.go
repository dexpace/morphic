// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// declaredIDViolations runs the empty-identity check and drops the truncation
// flag, which the cases below assert nothing about.
func declaredIDViolations(doc *ir.Document) []Violation {
	vs, _ := runCheck(checkDeclaredIDs, doc)
	return vs
}

// idBearingDoc holds one node of every type in the IR that declares an ID of its
// own. present says whether the classes Document keys no map by carry theirs;
// the map-keyed ones always do, because an empty key is checkRegistryKeys'
// business and a fixture that left one empty would be testing that rule instead.
func idBearingDoc(present bool) *ir.Document {
	model := &ir.Model{
		ID: "type/x/M",
		Properties: []ir.Property{{
			ID:   pick(present, ir.PropertyID("property/x/M/f")),
			Type: ir.TypeRef{Target: "type/x/M"},
		}},
	}
	enum := &ir.Enum{
		ID:      "type/x/E",
		Members: []ir.EnumMember{{ID: pick(present, ir.EnumMemberID("enum-member/x/E/string:a"))}},
	}
	return &ir.Document{
		Types:    ir.TypeRegistry{model.ID: model, enum.ID: enum},
		Channels: map[ir.ChannelID]ir.Channel{"c/x/C": {ID: "c/x/C"}},
		Messages: map[ir.MessageID]ir.Message{"m/x/M": {ID: "m/x/M"}},
		Auth:     map[ir.AuthID]ir.AuthScheme{"auth/x/A": {ID: "auth/x/A"}},
		Services: []ir.Service{{
			ID: pick(present, ir.ServiceID("service/x/S")),
			Groups: []ir.OperationGroup{{
				ID: pick(present, ir.GroupID("operation-group/x/S/G")),
				Operations: []ir.Operation{{
					ID:     pick(present, ir.OperationID("operation/x/S/op")),
					Params: []ir.Parameter{{ID: pick(present, ir.ParameterID("parameter/x/S/op/p"))}},
				}},
			}},
		}},
	}
}

// pick returns want when present and the zero identity otherwise, so one fixture
// spells both halves of the comparison below.
func pick[T ~string](present bool, want T) T {
	if present {
		return want
	}
	return ""
}

// TestCheckDeclaredIDs_ReachesEveryIDDeclaringNode is the guard on this check's
// reach. ir.IDDeclarations answers only for the non-empty identities, so the
// check reads the value graph itself, through an ir.IDLookup, and a change to
// what that recognizes has to move both sides together or this test fails.
//
// The two are compared on the same fixture read two ways: every declaration
// ir.IDDeclarations collects for a class with no registry must be reported when
// that same node carries nothing, at the same path. Nothing here is
// hand-listed, so a new ID-bearing node type joins both sides at once.
func TestCheckDeclaredIDs_ReachesEveryIDDeclaringNode(t *testing.T) {
	t.Parallel()
	filled := idBearingDoc(true)
	var found ir.IDDeclarations
	require.False(t, ir.WalkDocument(filled, ir.DocumentPath, &found))
	decls := found.List()
	require.NotEmpty(t, decls)

	keyed := ir.RegistryIDTypes()
	var want []string
	for i, path := range found.Paths() {
		if idDeclaration := decls[i]; !keyed[idDeclaration.IDType] {
			want = append(want, "ir/empty-"+ir.EntityKindName(idDeclaration.IDType)+"-id "+path.String())
		}
	}
	require.NotEmpty(t, want, "the fixture must declare a class Document keys no map by")

	reported := declaredIDViolations(idBearingDoc(false))
	got := make([]string, 0, len(reported))
	for _, violation := range reported {
		got = append(got, violation.Code+" "+violation.Path)
	}
	assert.Empty(t, cmp.Diff(want, got),
		"this check and ir.IDDeclarations must find the same declarations (-ir +irverify)")
}

// TestCheckDeclaredIDs_PopulatedIDsAreClean is the report-nothing half. The
// fixture differs from the one above only in whether the identities are there,
// so nothing but the identity can be what the check reads.
func TestCheckDeclaredIDs_PopulatedIDsAreClean(t *testing.T) {
	t.Parallel()
	assert.Empty(t, declaredIDViolations(idBearingDoc(true)))
}

// TestCheckDeclaredIDs_EmptyOperationServiceAndGroupIDs is the reported shape:
// no such class has a registry key for checkRegistryKeys to read, and
// ir.IDDeclarations drops an empty ID before checkDuplicateIDs could see it, so
// before this check nothing said anything about any of them.
func TestCheckDeclaredIDs_EmptyOperationServiceAndGroupIDs(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{Services: []ir.Service{{
		Groups: []ir.OperationGroup{{Operations: []ir.Operation{{}, {}}}},
	}}}

	got := declaredIDViolations(doc)
	require.Len(t, got, 4, "one service, one group and both operations declare nothing")
	assert.Equal(t, "ir/empty-service-id", got[0].Code)
	assert.Equal(t, "document.Services[0]", got[0].Path)
	assert.Equal(t, "ir/empty-group-id", got[1].Code)
	assert.Equal(t, "document.Services[0].Groups[0]", got[1].Path)
	assert.Equal(t, "ir/empty-operation-id", got[2].Code)
	assert.Equal(t, "document.Services[0].Groups[0].Operations[0]", got[2].Path)
	assert.Equal(t, "document.Services[0].Groups[0].Operations[1]", got[3].Path)
}

// TestCheckDeclaredIDs_EmptyPropertyID covers the third class with no registry
// key. A property is a position inside its model rather than a document-level
// entry, but its ID is minted from a source pointer like any other and every
// PropertyID reference in the document — a PropertyPath segment, an encoding
// key, a discriminator's tag — resolves against it.
func TestCheckDeclaredIDs_EmptyPropertyID(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{Types: ir.TypeRegistry{"type/x/M": &ir.Model{
		ID:         "type/x/M",
		Properties: []ir.Property{{Type: ir.TypeRef{Target: "type/x/M"}}},
	}}}

	got := declaredIDViolations(doc)
	require.Len(t, got, 1)
	assert.Equal(t, "ir/empty-property-id", got[0].Code)
	assert.Equal(t, "document.Types[type/x/M].Properties[0]", got[0].Path)
}

// TestCheckDeclaredIDs_MapKeyedClassesAreLeftToTheRegistryRule pins the
// exclusion. checkRegistryKeys already reports an empty identity in these four
// classes from the registry key, so reporting it again here would give one
// defect two reports under one code.
func TestCheckDeclaredIDs_MapKeyedClassesAreLeftToTheRegistryRule(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{
		Types:    ir.TypeRegistry{"": &ir.Any{}},
		Channels: map[ir.ChannelID]ir.Channel{"": {}},
		Messages: map[ir.MessageID]ir.Message{"": {}},
		Auth:     map[ir.AuthID]ir.AuthScheme{"": {}},
	}
	assert.Empty(t, declaredIDViolations(doc))

	codes := map[string]bool{}
	for _, violation := range Verify(doc) {
		codes[violation.Code] = true
	}
	for _, noun := range []string{"type", "channel", "message", "auth"} {
		assert.True(t, codes["ir/empty-"+noun+"-id"],
			"checkRegistryKeys must still be the one reporting an empty %s identity", noun)
	}
}

// TestVerify_ReportsEmptyDeclaredIDs pins that Verify runs the check, not just
// the test: a node with no identity has to reach a caller that only ever calls
// Verify.
func TestVerify_ReportsEmptyDeclaredIDs(t *testing.T) {
	t.Parallel()
	doc := &ir.Document{Services: []ir.Service{{
		Name:   ir.Naming{Source: "svc", Canonical: "svc"},
		Groups: []ir.OperationGroup{{Name: ir.Naming{Source: "g", Canonical: "g"}}},
	}}}

	found := Verify(doc)
	codes := make([]string, 0, len(found))
	for _, violation := range found {
		codes = append(codes, violation.Code)
	}
	assert.Contains(t, codes, "ir/empty-service-id")
	assert.Contains(t, codes, "ir/empty-group-id")
}

// TestCheckDeclaredIDs_VisitingCostsNoAllocation holds the check's per-value
// cost at nothing for a value it has nothing to report on, of a type met before:
// it reads each struct type's rule once, through one ir.IDLookup, rather than
// for every value. Each value is handed the walk's own path, so rendering one
// for a value not reported would count. It is not run in parallel: AllocsPerRun
// measures the process.
func TestCheckDeclaredIDs_VisitingCostsNoAllocation(t *testing.T) {
	doc := idBearingDoc(true)
	check := checkDeclaredIDs(doc)
	assert.Empty(t, irtest.AllocatingVisits(doc, check.visitor()))
	assert.Empty(t, check.report(declarations{}), "no identity the document declares is a defect")
}
