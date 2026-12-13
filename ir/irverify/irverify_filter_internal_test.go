// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"encoding/json/jsontext"
	"io/fs"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// unfilteredWalkWith runs checks over root using raw, unwrapped visitors (no
// ir.FilterVisitor), as the ground-truth oracle for filtered walks.
func unfilteredWalkWith(doc *ir.Document, root any, path string, walk walkFunc,
	checks []func(*ir.Document) walkCheck,
) ([]Violation, bool) {
	ids := &ir.IDDeclarations{}
	built := make([]walkCheck, len(checks))
	visitors := make([]ir.Visitor, 0, 1+len(checks))
	visitors = append(visitors, ids)
	for i, newCheck := range checks {
		built[i] = newCheck(doc)
		visitors = append(visitors, &built[i])
	}
	decls := declarations{collected: ids, truncated: walk(root, path, visitors...)}
	reports := make([][]Violation, len(built))
	for i := range built {
		reports[i] = built[i].report(decls)
	}
	return slices.Concat(reports...), decls.truncated
}

// unfilteredRunWalkChecks mirrors runWalkChecks using unfilteredWalkWith.
func unfilteredRunWalkChecks(doc *ir.Document, walk walkFunc) []Violation {
	vs, truncated := unfilteredWalkWith(doc, doc, ir.DocumentPath, walk, walkChecks())
	if truncated {
		vs = append(vs, Violation{
			Code:    "ir/walk-truncated",
			Message: "document nests deeper or unfolds larger than the bounded walk reads; part of it went unchecked",
			Path:    ir.DocumentPath,
		})
	}
	return sorted(vs)
}

// filterDifferentialDoc builds a malformed document designed to draw at least
// one violation from every filtered walking check and every type in hand-listed
// multi-type filters, plus a cyclic value and a post-Types anonymous reference.
// Filters derived from replacementCarriers and heldStringListTypes are held
// complete by their own declaration tests.
func filterDifferentialDoc() *ir.Document {
	cyclic := &ir.ConstructorValue{Scalar: "type/x/Missing"}
	cyclic.Args = []ir.Value{{Kind: ir.ValueConstructor, Constructor: cyclic}}

	badValue := ir.Value{Kind: ir.ValueKind("bogus"), Number: ir.BigVal("not-a-num")}
	dupPropA := ir.Property{
		ID:          "property/a/Bad/dup",
		Name:        ir.Naming{Source: "BadName", Canonical: "BadName"},
		WireName:    "a",
		Type:        ir.TypeRef{Target: "", Inferred: "x"},
		Constraints: &ir.Constraints{Min: new(ir.BigVal("")), Max: new(ir.BigVal("bad"))},
		Default:     &ir.Value{Kind: ir.ValueConstructor, Constructor: cyclic},
		Deprecation: &ir.Deprecation{ReplacedBy: []ir.EntityRef{{Property: "property/a/Bad/dup"}, {}}},
		Availability: &ir.Availability{
			Added: []string{"v99"},
		},
	}
	dupPropB := ir.Property{
		ID:       "property/a/Bad/dup",
		Name:     ir.Naming{Source: "other", Canonical: "other"},
		WireName: "b",
		Type:     ir.TypeRef{Target: "type/x/Missing"},
	}
	emptyIDProp := ir.Property{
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
				Properties: []ir.Property{dupPropA, dupPropB, emptyIDProp},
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
			Related:  []ir.Related{{Role: ir.RelatedDecided, Provenance: ir.Provenance{Source: ir.NoSource}}},
		}},
	}
}

// TestVerify_FilteredWalkMatchesUnfiltered holds the filtered walk to
// producing identical violations and truncation as the raw unfiltered walk
// across violation-drawing fixtures for every filtered check, the IR golden
// corpus, and cut/truncated walks, and verifies every value skipped by a filter
// would have returned true (descend) on the raw inner visitor.
func TestVerify_FilteredWalkMatchesUnfiltered(t *testing.T) {
	t.Parallel()

	t.Run("every filtered check draws violations and matches unfiltered", func(t *testing.T) {
		t.Parallel()
		doc := filterDifferentialDoc()
		var filteredChecks int
		for _, newCheck := range walkChecks() {
			if newCheck(doc).filter == nil {
				continue
			}
			filteredChecks++
			name := checkName(newCheck)
			filtered, filteredCut := walkWith(doc, doc, ir.DocumentPath, ir.WalkValues, []func(*ir.Document) walkCheck{newCheck})
			unfiltered, unfilteredCut := unfilteredWalkWith(doc, doc, ir.DocumentPath, ir.WalkValues, []func(*ir.Document) walkCheck{newCheck})
			require.NotEmpty(t, filtered, "%s must draw at least one violation on the differential fixture", name)
			assert.Equal(t, unfilteredCut, filteredCut, "%s truncation", name)
			assert.Empty(t, cmp.Diff(sorted(unfiltered), sorted(filtered)), "%s violations (-unfiltered +filtered)", name)
		}
		require.Positive(t, filteredChecks, "at least one walking check must use a WalkFilter")

		allFiltered := sorted(runWalkChecks(doc, doc, ir.DocumentPath, ir.WalkValues))
		allUnfiltered := unfilteredRunWalkChecks(doc, ir.WalkValues)
		assert.Empty(t, cmp.Diff(allUnfiltered, allFiltered), "all checks combined (-unfiltered +filtered)")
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
			filter: ir.WalkFilter{Kinds: ir.WalkStructs},
			raw:    ids,
		}}
		for _, newCheck := range walkChecks() {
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
			var matched bool
			matcher := ir.FilterVisitor(ir.VisitFunc(func(reflect.Value, ir.WalkPath) bool {
				matched = true
				return true
			}), pair.filter)
			skipped := 0
			ir.WalkValues(doc, ir.DocumentPath, ir.VisitFunc(func(value reflect.Value, at ir.WalkPath) bool {
				matched = false
				matcher.Visit(value, at)
				if matched {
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

	t.Run("corpus goldens and cut points", func(t *testing.T) {
		t.Parallel()
		var docs int
		err := filepath.WalkDir("../../testdata", func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".golden.json") {
				return err
			}
			doc, err := irtest.ReadGolden(path)
			if err != nil {
				return err
			}
			docs++
			filtered := sorted(runWalkChecks(doc, doc, ir.DocumentPath, ir.WalkValues))
			unfiltered := unfilteredRunWalkChecks(doc, ir.WalkValues)
			assert.Empty(t, cmp.Diff(unfiltered, filtered), "%s full walk (-unfiltered +filtered)", path)

			shown := shownAll(doc)
			if shown > 4 {
				limit := shown / 2
				cutFiltered := sorted(runWalkChecks(doc, doc, ir.DocumentPath, cutAt(limit)))
				cutUnfiltered := unfilteredRunWalkChecks(doc, cutAt(limit))
				assert.Empty(t, cmp.Diff(cutUnfiltered, cutFiltered), "%s cut at %d (-unfiltered +filtered)", path, limit)
			}
			return nil
		})
		require.NoError(t, err)
		require.Positive(t, docs, "corpus must contain IR goldens")
	})

	t.Run("truncated deep and referring documents", func(t *testing.T) {
		t.Parallel()
		for name, doc := range map[string]*ir.Document{
			"deep":      deepDoc(),
			"referring": referringDoc(),
		} {
			filtered := sorted(runWalkChecks(doc, doc, ir.DocumentPath, ir.WalkValues))
			unfiltered := unfilteredRunWalkChecks(doc, ir.WalkValues)
			assert.Empty(t, cmp.Diff(unfiltered, filtered), "%s (-unfiltered +filtered)", name)
		}
	})
}

// TestCheckUnreferenced_DeepCleanTreeCostsNoAllocation holds
// checkUnreferencedAnonymousTypes to allocating nothing during visits even on a
// deeply nested value tree whose rendered path exceeds 512 bytes. It is not run
// in parallel: AllocsPerRun measures the process.
func TestCheckUnreferenced_DeepCleanTreeCostsNoAllocation(t *testing.T) {
	const (
		rootID ir.TypeID = "type/a/Root"
		deepID ir.TypeID = "type/anonymous/deep"
		leafID ir.TypeID = "type/anonymous/leaf"
	)
	node := &ir.ConstructorValue{Scalar: leafID}
	for range 60 {
		node = &ir.ConstructorValue{
			Scalar: rootID,
			Args:   []ir.Value{{Kind: ir.ValueConstructor, Constructor: node}},
		}
	}
	doc := &ir.Document{
		Types: ir.TypeRegistry{
			rootID: &ir.Model{
				ID: rootID,
				Properties: []ir.Property{{
					ID:   "property/a/Root/deep",
					Type: ir.TypeRef{Target: deepID},
				}},
			},
			deepID: &ir.Model{
				ID:        deepID,
				Anonymous: true,
				Properties: []ir.Property{{
					ID:      "property/anonymous/deep/value",
					Default: &ir.Value{Kind: ir.ValueConstructor, Constructor: node},
				}},
			},
			leafID: &ir.Model{
				ID:        leafID,
				Anonymous: true,
			},
		},
	}
	check := checkUnreferencedAnonymousTypes(doc)
	assert.Empty(t, irtest.AllocatingVisits(doc, check.visitor()))
	assert.Empty(t, check.report(declarations{}), "leaf is reached through deep constructor chain")
}
