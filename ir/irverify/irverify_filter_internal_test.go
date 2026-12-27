// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"encoding/json/jsontext"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// withoutFilter adapts a walkCheck constructor to run without its WalkFilter
// through production walkWith, serving as the unfiltered ground-truth oracle.
func withoutFilter(newCheck func(*ir.Document) walkCheck) func(*ir.Document) walkCheck {
	return func(doc *ir.Document) walkCheck {
		check := newCheck(doc)
		check.filter = nil
		return check
	}
}

// unfilteredWalkChecks returns every check in walkChecks with its WalkFilter
// cleared so production walkWith walks them unfiltered.
func unfilteredWalkChecks() []func(*ir.Document) walkCheck {
	checks := walkChecks(true)
	out := make([]func(*ir.Document) walkCheck, len(checks))
	for i, newCheck := range checks {
		out[i] = withoutFilter(newCheck)
	}
	return out
}

// filterProbe is a minimal ir.FilteredVisitor recording whether the shared walk
// showed it the current value.
type filterProbe struct {
	filter  ir.WalkFilter
	matched bool
}

func (p *filterProbe) Visit(reflect.Value, ir.WalkPath) bool {
	p.matched = true
	return true
}

func (p *filterProbe) WalkFilter() ir.WalkFilter { return p.filter }

// filterDifferentialDoc builds a malformed document designed to draw at least
// one violation from every filtered walking check and every type in hand-listed
// multi-type filters, plus a cyclic value and a post-Types anonymous reference.
// Filters derived from replacementCarriers and heldStringListTypes are held
// complete by their own declaration tests.
func filterDifferentialDoc() *ir.Document {
	cyclic := &ir.ConstructorValue{Scalar: "type/x/Missing"}
	cyclic.Args = []ir.Value{{Kind: ir.ValueConstructor, Constructor: cyclic}}

	badValue := ir.Value{Kind: ir.ValueKind("bogus"), Number: ir.DecimalLiteral("not-a-num")}
	duplicatePropertyA := ir.Property{
		ID:          "property/a/Bad/dup",
		Name:        ir.Naming{Source: "BadName", Canonical: "BadName"},
		WireName:    "a",
		Type:        ir.TypeRef{Target: "", Inferred: "x"},
		Constraints: &ir.Constraints{Min: new(ir.DecimalLiteral("")), Max: new(ir.DecimalLiteral("bad"))},
		Default:     &ir.Value{Kind: ir.ValueConstructor, Constructor: cyclic},
		Deprecation: &ir.Deprecation{ReplacedBy: []ir.EntityRef{{Property: "property/a/Bad/dup"}, {}}},
		Availability: &ir.Availability{
			Added: []string{"v99"},
		},
	}
	duplicatePropertyB := ir.Property{
		ID:       "property/a/Bad/dup",
		Name:     ir.Naming{Source: "other", Canonical: "other"},
		WireName: "b",
		Type:     ir.TypeRef{Target: "type/x/Missing"},
	}
	emptyIDProperty := ir.Property{
		ID:   "",
		Name: ir.Naming{Source: "p", Canonical: "p"},
		Type: ir.TypeRef{Target: "type/a/Bad"},
	}

	return &ir.Document{
		IRVersion: ir.IRVersion,
		Name:      "\xff",
		Versions:  []string{"v1"},
		Services: []ir.Service{{
			ID:        "service/x/S",
			Name:      ir.Naming{Source: "S", Canonical: "s"},
			Namespace: []string{""},
			Servers:   []ir.ServerID{""},
			Groups: []ir.OperationGroup{{
				ID:   "operation-group/x/S/G",
				Name: ir.Naming{Source: "G", Canonical: "g"},
				Operations: []ir.Operation{{
					ID:   "operation/x/S/op",
					Name: ir.Naming{Source: "op", Canonical: "op"},
					Request: &ir.Payload{Contents: []ir.Content{{
						MediaType: "multipart/form-data",
						Encoding: map[ir.PropertyID]ir.PartEncoding{
							"property/a/Bad/dup": {Inferred: "b,a,a"},
						},
					}}},
					Responses: []ir.Response{{
						Links: []ir.OperationLink{{
							Operation: "operation/x/S/op",
							Body:      &ir.LinkValue{Kind: ir.LinkValueKind("bogus")},
						}},
					}},
					Examples: []ir.Example{{Value: &badValue}},
					Bindings: ir.OperationBindings{
						HTTP: []ir.HTTPBinding{{
							Method:        "GET",
							Inbound:       ir.HTTPInboundCallback,
							SuccessStatus: map[int]int{5: 200},
						}},
					},
				}},
			}},
		}},
		Channels: map[ir.ChannelID]ir.Channel{
			"channel/x/C": {
				ID:       "channel/x/C",
				Bindings: map[string]ir.RawConfig{"kafka": {"bad": ir.RawValue(`not-json`)}},
			},
		},
		Types: ir.TypeRegistry{
			"type/a/Bad": &ir.Model{
				ID:         "type/a/Bad",
				Name:       ir.Naming{Source: "Bad", Canonical: "bad"},
				Provenance: ir.Provenance{Source: 99, Pointer: "bad"},
				Docs:       ir.Docs{Description: "hi", Refs: []ir.DocRef{{StartByte: 0, EndByte: 99, Type: "type/a/Bad"}}},
				Properties: []ir.Property{duplicatePropertyA, duplicatePropertyB, emptyIDProperty},
				Unmodeled: ir.Unmodeled{
					"openapi:bad": {Reason: ir.ReasonValidationOnly, Value: ir.RawValue(`not-json`)},
				},
			},
			"type/anonymous/live": &ir.Model{
				ID:        "type/anonymous/live",
				Anonymous: true,
				Name:      ir.Naming{Hint: "live"},
			},
			"type/anonymous/orphan": &ir.Model{
				ID:        "type/anonymous/orphan",
				Anonymous: true,
				Name:      ir.Naming{Hint: "orphan"},
			},
		},
		Unmodeled: ir.Unmodeled{
			"openapi:post-types": {
				Reason:  ir.ReasonDegradedLowering,
				Value:   ir.RawValue(`{}`),
				Targets: map[jsontext.Pointer]ir.TypeID{"": "type/anonymous/live"},
			},
		},
		Diagnostics: []ir.Diagnostic{{
			Severity: ir.SeverityWarning,
			Related:  []ir.Related{{Role: ir.RelatedAffectedNode, Provenance: ir.Provenance{Source: ir.NoSource}}},
		}},
	}
}

// TestVerify_FilteredWalkMatchesUnfiltered holds the filtered walk to
// producing identical violations and truncation as the unfiltered walk across
// violation-drawing fixtures for every filtered check, the IR golden corpus,
// and truncated walks, and pins that every value skipped by a filter returns
// true (descend) on the raw inner visitor.
func TestVerify_FilteredWalkMatchesUnfiltered(t *testing.T) {
	t.Parallel()

	t.Run("every filtered check draws violations and matches unfiltered", func(t *testing.T) {
		t.Parallel()
		doc := filterDifferentialDoc()
		var filteredChecks int
		for _, newCheck := range walkChecks(true) {
			if newCheck(doc).filter == nil {
				continue
			}
			filteredChecks++
			name := checkName(newCheck)
			filtered, filteredTruncated := walkWith(doc, doc, ir.DocumentPath, ir.WalkDocument, []func(*ir.Document) walkCheck{newCheck})
			unfiltered, unfilteredTruncated := walkWith(doc, doc, ir.DocumentPath, ir.WalkDocument, []func(*ir.Document) walkCheck{withoutFilter(newCheck)})
			require.NotEmpty(t, filtered, "%s must draw at least one violation on the differential fixture", name)
			assert.Equal(t, unfilteredTruncated, filteredTruncated, "%s truncation", name)
			assert.Empty(t, cmp.Diff(sorted(unfiltered), sorted(filtered)), "%s violations (-unfiltered +filtered)", name)
		}
		require.Positive(t, filteredChecks, "at least one walking check must use a WalkFilter")

		allFiltered, filteredTruncated := walkWith(doc, doc, ir.DocumentPath, ir.WalkDocument, walkChecks(true))
		allUnfiltered, unfilteredTruncated := walkWith(doc, doc, ir.DocumentPath, ir.WalkDocument, unfilteredWalkChecks())
		assert.Equal(t, unfilteredTruncated, filteredTruncated, "all checks combined truncation")
		assert.Empty(t, cmp.Diff(sorted(allUnfiltered), sorted(allFiltered)), "all checks combined (-unfiltered +filtered)")
	})

	t.Run("every skipped value returns true on the raw inner visitor", func(t *testing.T) {
		t.Parallel()
		doc := filterDifferentialDoc()

		type filteredPair struct {
			name   string
			filter ir.WalkFilter
			raw    ir.Visitor
		}
		ids := &ir.IDDeclarations{}
		pairs := []filteredPair{{
			name:   "IDDeclarations",
			filter: ids.WalkFilter(),
			raw:    ids,
		}}
		for _, newCheck := range walkChecks(true) {
			check := newCheck(doc)
			if check.filter == nil {
				continue
			}
			pairs = append(pairs, filteredPair{
				name:   checkName(newCheck),
				filter: *check.filter,
				raw:    &check,
			})
		}

		for _, pair := range pairs {
			probe := &filterProbe{filter: pair.filter}
			skipped := 0
			ir.WalkDocument(doc, ir.DocumentPath, probe, ir.VisitFunc(func(value reflect.Value, at ir.WalkPath) bool {
				if probe.matched {
					probe.matched = false
					return true
				}
				skipped++
				assert.True(t, pair.raw.Visit(value, at), "%s: raw Visit returned false on skipped %s at %s",
					pair.name, value.Type(), at.String())
				return true
			}))
			assert.Positive(t, skipped, "%s must skip at least one value", pair.name)
		}
	})

	t.Run("corpus goldens", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(irtest.RepoRoot(t), "testdata")
		unfilteredChecks := unfilteredWalkChecks()
		for _, relative := range irtest.CorpusGoldens(t) {
			path := filepath.Join(root, filepath.FromSlash(relative))
			doc, err := irtest.ReadGolden(path)
			require.NoError(t, err)
			filtered, filteredTruncated := walkWith(doc, doc, ir.DocumentPath, ir.WalkDocument, walkChecks(true))
			unfiltered, unfilteredTruncated := walkWith(doc, doc, ir.DocumentPath, ir.WalkDocument, unfilteredChecks)
			assert.Equal(t, unfilteredTruncated, filteredTruncated, "%s truncation", relative)
			assert.Empty(t, cmp.Diff(sorted(unfiltered), sorted(filtered)), "%s full walk (-unfiltered +filtered)", relative)
		}
	})

	t.Run("truncated deep and referring documents", func(t *testing.T) {
		t.Parallel()
		unfilteredChecks := unfilteredWalkChecks()
		for name, doc := range map[string]*ir.Document{
			"deep":      deepDoc(),
			"referring": referringDoc(),
		} {
			filtered, filteredTruncated := walkWith(doc, doc, ir.DocumentPath, ir.WalkDocument, walkChecks(true))
			unfiltered, unfilteredTruncated := walkWith(doc, doc, ir.DocumentPath, ir.WalkDocument, unfilteredChecks)
			assert.Equal(t, unfilteredTruncated, filteredTruncated, "%s truncation", name)
			assert.Empty(t, cmp.Diff(sorted(unfiltered), sorted(filtered)), "%s (-unfiltered +filtered)", name)
		}
	})
}

// TestWalkChecks_AFilteredCheckIsShownOnlyWhatItsFilterMatches holds the
// optimization the filters exist for, which no finding shows: each filtered
// check is shown fewer values than the walk reaches.
func TestWalkChecks_AFilteredCheckIsShownOnlyWhatItsFilterMatches(t *testing.T) {
	t.Parallel()
	doc := filterDifferentialDoc()
	reached := 0
	ir.WalkDocument(doc, ir.DocumentPath, ir.VisitFunc(func(reflect.Value, ir.WalkPath) bool {
		reached++
		return true
	}))
	filtered := 0
	for _, newCheck := range walkChecks(true) {
		check := newCheck(doc)
		if check.filter == nil || check.visit == nil {
			continue
		}
		shown, visit := 0, check.visit
		check.visit = func(value reflect.Value, at ir.WalkPath) bool {
			shown++
			return visit(value, at)
		}
		ir.WalkDocument(doc, ir.DocumentPath, check.visitor())
		assert.Less(t, shown, reached, "%s is shown every value the walk reaches", checkName(newCheck))
		filtered++
	}
	require.Positive(t, filtered, "no check declares a filter, so nothing was held")
}
