// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts_test

import (
	"cmp"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irfacts"
	"github.com/dexpace/morphic/ir/irtest"
)

// ownerPathGolden lists the path each position that holds a type gives it, one
// per line in sorted order, so a change to how one is named reviews as a diff.
const ownerPathGolden = "testdata/ownerpath.golden.txt"

// noOwnerPositions are the positions of usageRootPositions that give the type
// they name no path, with the reason.
var noOwnerPositions = map[string]string{
	"Content.CatchAllEncoding": "it names a model the content's type already holds, by whose catch-all a part is encoded",
}

// spelledPath joins path's names as a golden line and a test table write them.
func spelledPath(path []ir.Naming) string {
	names := make([]string, len(path))
	for i, naming := range path {
		names[i] = cmp.Or(naming.Canonical, naming.Hint, naming.Source)
	}
	return strings.Join(names, " ")
}

// ownerPathsOf returns the path of each type of doc that has one.
func ownerPathsOf(doc *ir.Document) map[ir.TypeID]string {
	facts := irfacts.New(doc)
	paths := map[ir.TypeID]string{}
	for id := range doc.Types {
		if path, ok := facts.OwnerPath(id); ok {
			paths[id] = spelledPath(path)
		}
	}
	return paths
}

// nameByType gives every Naming value holds, at any depth, the hint its
// holder's Go type spells, so a path says which holders it runs through.
func nameByType(value reflect.Value, holder string) {
	switch value.Kind() {
	case reflect.Struct:
		if naming, ok := reflect.TypeAssert[*ir.Naming](value.Addr()); ok {
			*naming = ir.Naming{Hint: ir.CanonicalWords(holder)}
			return
		}
		for i := range value.NumField() {
			if value.Type().Field(i).IsExported() {
				nameByType(value.Field(i), value.Type().Name())
			}
		}
	case reflect.Pointer:
		if !value.IsNil() {
			nameByType(value.Elem(), holder)
		}
	case reflect.Slice:
		for i := range value.Len() {
			nameByType(value.Index(i), holder)
		}
	case reflect.Map:
		for _, key := range value.MapKeys() {
			entry := reflect.New(value.Type().Elem()).Elem()
			entry.Set(value.MapIndex(key))
			nameByType(entry, holder)
			value.SetMapIndex(key, entry)
		}
	default:
	}
}

// TestOwnerPath_CoversEveryPositionOfTheIR fills every field of a document and
// of each kind of type and asks the path of each type it names. One a value on
// the wire can hold must have a path, and any other none, so a field added to
// the IR fails here until the derivation reads it.
func TestOwnerPath_CoversEveryPositionOfTheIR(t *testing.T) {
	t.Parallel()
	var lines []string
	doc := usageFilledDocument(t)
	positions, _ := usagePositions(doc, usageNotRootFields, usageSkippedSteps)
	nameByType(reflect.ValueOf(doc), "")
	for id := range positions {
		doc.Types[id] = anonymousAny(id)
	}
	facts := irfacts.New(doc)
	for id, at := range positions {
		path, ok := facts.OwnerPath(id)
		_, unnamed := noOwnerPositions[at.path[strings.LastIndex(at.path, "/")+1:]]
		if !assert.Equal(t, at.excluded == "" && !unnamed, ok, "%s: %q (%s)", at.path, spelledPath(path), at.excluded) || !ok {
			continue
		}
		lines = append(lines, at.path+"\t"+spelledPath(path)+"\n")
	}
	for _, typeKind := range declaredKinds(t) {
		partWalk := walkParts(t, typeKind, partRoles, notPartFields)
		nameByType(reflect.ValueOf(partWalk.typeDef), "")
		common := partWalk.typeDef.Common()
		common.ID, common.Anonymous, common.Name = "holder", false, ir.Naming{Source: "Holder", Canonical: "holder"}
		holder := irtest.DocOf(partWalk.typeDef)
		for _, ids := range partWalk.want {
			for _, id := range ids {
				holder.Types[id] = anonymousAny(id)
			}
		}
		paths := ownerPathsOf(holder)
		for role, ids := range partWalk.want {
			for _, id := range ids {
				if assert.NotEmpty(t, paths[id], "a %s's %s", typeKind, role) {
					lines = append(lines, string(typeKind)+" "+role+"\t"+paths[id]+"\n")
				}
			}
		}
		assert.Len(t, paths, len(slices.Concat(slices.Collect(maps.Values(partWalk.want))...)), "a %s names nothing else", typeKind)
	}
	slices.Sort(lines)
	irtest.CompareBytes(t, ownerPathGolden, []byte(strings.Join(slices.Compact(lines), "")))
}

// named is a naming the source spells source, as a compiler derives its words.
func named(source string) ir.Naming {
	return ir.Naming{Source: source, Canonical: ir.CanonicalWords(source)}
}

// modelNamed is a declared model of name holding members.
func modelNamed(id ir.TypeID, name string, members ...ir.Property) *ir.Model {
	return irtest.ModelOf(id, func(model *ir.Model) { model.Name, model.Properties = named(name), members })
}

// memberOf is a member of name typed by id.
func memberOf(name string, id ir.TypeID) ir.Property {
	return ir.Property{Name: named(name), WireName: name, Type: useRef(id)}
}

// inlineModel is an anonymous model hinted hint, holding members.
func inlineModel(id ir.TypeID, hint string, members ...ir.Property) *ir.Model {
	return irtest.ModelOf(id, func(model *ir.Model) {
		model.Anonymous, model.Name, model.Properties = true, ir.Naming{Hint: hint}, members
	})
}

// statusResponse is a response of one status holding a body of the type id.
func statusResponse(status int, hint string, id ir.TypeID) ir.Response {
	return ir.Response{
		Name:       ir.Naming{Hint: hint},
		Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: status, To: status}}},
		Payload:    useBody("application/json", id),
	}
}

func TestOwnerPath_NamesATypeByWhatHoldsIt(t *testing.T) {
	t.Parallel()
	operation := ir.Operation{
		ID: "op", Name: named("getZone"),
		Params:    []ir.Parameter{{Name: named("sort-by"), Type: useRef("sort")}},
		Request:   useBody("application/json", "request"),
		Responses: []ir.Response{statusResponse(202, "202", "accepted"), statusResponse(200, "200", "ok")},
		Default:   &ir.Response{Payload: useBody("application/json", "default")},
		Errors: []ir.ErrorCase{
			{Name: ir.Naming{Hint: "4_xx"}, Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: 400, To: 499}}}, Payload: useBody("application/json", "client")},
			{Name: ir.Naming{Hint: "404"}, Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{{From: 404, To: 404}}}, Payload: useBody("application/json", "missing")},
			{Name: named("ThrottledError"), Payload: useBody("application/json", "throttled")},
			{Payload: useBody("application/json", "bare")},
		},
	}
	defs := []ir.TypeDef{
		modelNamed("zone", "DNSZone", memberOf("planTier", "tier"), memberOf("servers", "servers")),
		&ir.List{ID: "servers", Anonymous: true, ElementType: useRef("server")},
		inlineModel("ok", "response", memberOf("result", "result")),
	}
	defs = withAnonymous(defs, "tier", "server", "sort", "request", "accepted", "result", "default", "client", "missing", "throttled", "bare", "orphan")
	assert.Equal(t, map[ir.TypeID]string{
		"tier": "dns_zone plan_tier", "servers": "dns_zone servers", "server": "dns_zone servers item",
		"sort": "get_zone sort_by", "request": "get_zone request",
		"ok": "get_zone response", "result": "get_zone response result", "accepted": "get_zone 202_response",
		"default": "get_zone default_response", "client": "get_zone error", "missing": "get_zone 404_error",
		"throttled": "get_zone throttled_error", "bare": "get_zone error",
	}, ownerPathsOf(operationsDoc([]ir.Operation{operation}, defs...)),
		"no path for the orphan nothing holds, nor for the zone the source names")

	path, ok := irfacts.New(irtest.DocOf(defs...)).OwnerPath("tier")
	require.True(t, ok)
	assert.Equal(t, []ir.Naming{named("DNSZone"), named("planTier")}, path, "each name keeps its spelling")
}

func TestOwnerPath_OfSeveralTakesTheShortestThenTheLeastByName(t *testing.T) {
	t.Parallel()
	deep := modelNamed("a", "Alpha", memberOf("nested", "nested"))
	nested := inlineModel("nested", "nested", memberOf("held", "shared"))
	long := modelNamed("z", "Zed", memberOf("one", "shared"), memberOf("late", "tied"))
	short := modelNamed("m", "Mid", memberOf("two", "shared"), memberOf("early", "tied"), memberOf("also", "tied"))
	want := map[ir.TypeID]string{"nested": "alpha nested", "shared": "mid two", "tied": "mid also"}
	members := []*[]ir.Property{&long.Properties, &short.Properties}
	for range 8 { // A map's order is drawn afresh by each document.
		assert.Equal(t, want, ownerPathsOf(irtest.DocOf(withAnonymous([]ir.TypeDef{deep, nested, long, short}, "shared", "tied")...)))
		for _, properties := range members {
			slices.Reverse(*properties)
		}
	}

	spelled := func(sources ...string) string {
		defs := make([]ir.TypeDef, 0, len(sources))
		for _, source := range sources {
			defs = append(defs, modelNamed(ir.TypeID("type/"+source), source, memberOf("x", "x")))
		}
		path, ok := irfacts.New(irtest.DocOf(withAnonymous(defs, "x")...)).OwnerPath("x")
		require.True(t, ok)
		return path[0].Source
	}
	assert.Equal(t, "HTTPZone", spelled("HttpZone", "HTTPZone"), "two owners of one word sequence differ by their spelling")
	assert.Equal(t, "HTTPZone", spelled("HTTPZone", "HttpZone"))
}

// TestOwnerPath_HoldersNamedAlikeGiveOnePath compares the paths of two holders
// alike in words and spelling, over enough runs that reading the registry's map
// order would show: of two names apart in one field, one is always taken.
func TestOwnerPath_HoldersNamedAlikeGiveOnePath(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		least, other ir.Naming
	}{
		{"by alias", ir.Naming{Source: "Zone", Canonical: "zone"}, ir.Naming{Source: "Zone", Canonical: "zone", Aliases: []string{"Area"}}},
		{"by hint", ir.Naming{Source: "Zone", Canonical: "zone"}, ir.Naming{Source: "Zone", Canonical: "zone", Hint: "area"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			member := []ir.Property{{ID: "property/plan", Name: ir.Naming{Source: "plan", Canonical: "plan"}, Type: ir.TypeRef{Target: "type/plan"}}}
			doc := &ir.Document{Types: ir.TypeRegistry{
				"type/first":  &ir.Model{ID: "type/first", Name: tc.other, Properties: member},
				"type/second": &ir.Model{ID: "type/second", Name: tc.least, Properties: member},
				"type/plan":   &ir.Enum{ID: "type/plan", Anonymous: true},
			}}
			for range 200 {
				path, ok := irfacts.New(doc).OwnerPath("type/plan")
				require.True(t, ok)
				require.Equal(t, tc.least, path[0])
			}
		})
	}
}

func TestOwnerPath_ABodySeveralOperationsHoldKeepsItsOwnName(t *testing.T) {
	t.Parallel()
	failure := inlineModel("failure", "rulesets_failure", memberOf("errors", "errors"))
	doc := func(operations int, extra ...ir.TypeDef) *ir.Document {
		list := make([]ir.Operation, operations)
		for i := range list {
			name := string(rune('a' + i))
			list[i] = ir.Operation{ID: ir.OperationID(name), Name: named(name), Errors: []ir.ErrorCase{{Payload: useBody("application/json", "failure")}}}
		}
		return operationsDoc(list, withAnonymous(append(extra, failure), "errors")...)
	}
	assert.Equal(t, map[ir.TypeID]string{"failure": "a error", "errors": "a error errors"}, ownerPathsOf(doc(1)), "one operation's")
	for _, operations := range []int{2, 5} {
		assert.Equal(t, map[ir.TypeID]string{"failure": "rulesets_failure", "errors": "rulesets_failure errors"}, ownerPathsOf(doc(operations)),
			"%d operations': one more names it alike", operations)
	}
	assert.Equal(t, map[ir.TypeID]string{"failure": "holder last", "errors": "holder last errors"},
		ownerPathsOf(doc(2, modelNamed("holder", "Holder", memberOf("last", "failure")))), "a declared type's member is held by the type")
	assert.Equal(t, map[ir.TypeID]string{"failure": "a error", "errors": "a error errors"},
		ownerPathsOf(doc(1, modelNamed("holder", "Holder", memberOf("last", "failure")))), "one operation's and a type's, by name")

	failure.Properties = append(failure.Properties, memberOf("cause", "failure"))
	assert.Equal(t, map[ir.TypeID]string{"failure": "rulesets_failure", "errors": "rulesets_failure errors"}, ownerPathsOf(doc(2)),
		"one that holds itself is held by nothing else")

	failure.Name = ir.Naming{}
	assert.Equal(t, map[ir.TypeID]string{"failure": "a error", "errors": "a error errors"}, ownerPathsOf(doc(2)), "one with no name of its own")
}

func TestOwnerPath_ReadsAModelsInPlaceConjunctsAsItsOwn(t *testing.T) {
	t.Parallel()
	conjunct := inlineModel("conjunct", "part", memberOf("status", "status"))
	conjunct.AdditionalProperties = &ir.AdditionalProperties{Value: &ir.TypeRef{Target: "extra"}}
	narrowed := &ir.Union{ID: "narrowed", Anonymous: true, Variants: []ir.Variant{
		{Name: ir.Naming{Hint: "variant_0"}, Type: useRef("first")}, {Name: named("Second"), Type: useRef("second")},
	}}
	model := modelNamed("rule", "Rule")
	model.Mixins = irtest.RefsTo("conjunct", "narrowed")
	assert.Equal(t, map[ir.TypeID]string{
		"conjunct": "rule part", "status": "rule status", "extra": "rule value",
		"narrowed": "rule part", "first": "rule part variant_0", "second": "rule part second",
	}, ownerPathsOf(irtest.DocOf(withAnonymous([]ir.TypeDef{model, conjunct, narrowed}, "status", "extra", "first", "second")...)))
}

func TestOwnerPath_ACycleEndsAndAStepWithNoNameIsLeftOut(t *testing.T) {
	t.Parallel()
	node := inlineModel("node", "node", memberOf("next", "node"), memberOf("leaf", "leaf"))
	doc := irtest.DocOf(withAnonymous([]ir.TypeDef{modelNamed("root", "Root", memberOf("head", "node")), node}, "leaf")...)
	assert.Equal(t, map[ir.TypeID]string{"node": "root head", "leaf": "root head leaf"}, ownerPathsOf(doc))

	unheld := irtest.DocOf(withAnonymous([]ir.TypeDef{node}, "leaf")...)
	assert.Empty(t, ownerPathsOf(unheld), "a cycle nothing named holds")

	nameless := irtest.ModelOf("root", func(model *ir.Model) { model.Properties = []ir.Property{{Type: useRef("node")}} })
	doc = irtest.DocOf(withAnonymous([]ir.TypeDef{nameless, node}, "leaf")...)
	assert.Equal(t, map[ir.TypeID]string{"leaf": "leaf"}, ownerPathsOf(doc), "nothing on the way to node has a name")
}

func TestOwnerPath_AnswersOnlyForAnAnonymousTypeAndHandsOutACopy(t *testing.T) {
	t.Parallel()
	facts := irfacts.New(irtest.DocOf(withAnonymous([]ir.TypeDef{modelNamed("zone", "Zone", memberOf("plan", "plan"))}, "plan")...))
	for _, id := range []ir.TypeID{"zone", "ghost", ""} {
		path, ok := facts.OwnerPath(id)
		assert.False(t, ok, "%q", id)
		assert.Nil(t, path, "%q", id)
	}
	path, ok := facts.OwnerPath("plan")
	require.True(t, ok)
	path[0] = ir.Naming{Hint: "changed"}
	again, _ := facts.OwnerPath("plan")
	assert.Equal(t, "zone plan", spelledPath(again))

	typedNil := irtest.DocOf(modelNamed("zone", "Zone", memberOf("plan", "plan")))
	typedNil.Types["plan"], typedNil.Types["gone"] = (*ir.Model)(nil), nil
	assert.Empty(t, ownerPathsOf(typedNil), "an entry holding no type")
}
