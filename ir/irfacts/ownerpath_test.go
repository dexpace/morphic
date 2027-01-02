// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irfacts_test

import (
	"cmp"
	"reflect"
	"slices"
	"strconv"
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

// routedBy is routes, a filled map of one entry, under tag.
func routedBy(tag string, routes map[string]ir.TypeID) map[string]ir.TypeID {
	keyed := map[string]ir.TypeID{}
	for _, target := range routes {
		keyed[tag] = target
	}
	return keyed
}

// TestOwnerPath_IRTypePositions fills every field of a document and of each
// kind of type and asks the path of each type it names. One a value on the wire
// can hold must have a path, as must one a model's discriminator routes to, and
// any other none, so a field added to the IR fails here until the derivation
// reads it.
func TestOwnerPath_IRTypePositions(t *testing.T) {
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
		typeDef, ok := ir.NewTypeDef(typeKind)
		require.True(t, ok, "no concrete type for kind %q", typeKind)
		irtest.Fill(t, typeDef)
		positionWalk := &positionWalk{types: notParts, fields: notPartFields, out: map[ir.TypeID]position{}}
		positionWalk.walk(reflect.ValueOf(typeDef).Elem(), nil, "")
		delete(positionWalk.out, typeDef.Common().ID)
		nameByType(reflect.ValueOf(typeDef), "")
		if model, ok := typeDef.(*ir.Model); ok {
			model.Discriminator.Mapping = routedBy("tag", model.Discriminator.Mapping)
			model.Discriminator.DecodeOnlyRoutes = routedBy("decode_only_tag", model.Discriminator.DecodeOnlyRoutes)
		}
		common := typeDef.Common()
		common.ID, common.Anonymous, common.Name = "holder", false, ir.Naming{Source: "Holder", Canonical: "holder"}
		holder := irtest.DocOf(typeDef)
		for id := range positionWalk.out {
			holder.Types[id] = anonymousAny(id)
		}
		paths := ownerPathsOf(holder)
		for id, at := range positionWalk.out {
			route := typeKind == ir.KindModel && strings.HasPrefix(at.path, "Model.Discriminator/")
			if assert.Equal(t, at.excluded == "" || route, paths[id] != "", "%s: %q (%s)", at.path, paths[id], at.excluded) && paths[id] != "" {
				lines = append(lines, at.path+"\t"+paths[id]+"\n")
			}
		}
	}
	slices.Sort(lines)
	irtest.CompareBytes(t, ownerPathGolden, []byte(strings.Join(slices.Compact(lines), "")))
}

// modelNamed is a declared model of name holding members.
func modelNamed(id ir.TypeID, name string, members ...ir.Property) *ir.Model {
	return irtest.ModelOf(id, func(model *ir.Model) { model.Name, model.Properties = ir.NamingFor(name), members })
}

// inlineModel is an anonymous model hinted hint, holding members.
func inlineModel(id ir.TypeID, hint string, members ...ir.Property) *ir.Model {
	return irtest.ModelOf(id, func(model *ir.Model) {
		model.Anonymous, model.Name, model.Properties = true, ir.Naming{Hint: hint}, members
	})
}

// statuses is the conditions of a response answering each pair of first and
// last statuses.
func statuses(bounds ...int) ir.ResponseConditions {
	var conditions ir.ResponseConditions
	for i := 0; i < len(bounds); i += 2 {
		conditions.StatusCodes = append(conditions.StatusCodes, ir.StatusRange{From: bounds[i], To: bounds[i+1]})
	}
	return conditions
}

// jsonBody is a JSON body of the type id.
func jsonBody(id ir.TypeID) *ir.Payload { return useBody("application/json", id) }

func TestOwnerPath_ModelAndOperationOwners(t *testing.T) {
	t.Parallel()
	operation := ir.Operation{
		ID: "op", Name: ir.NamingFor("getZone"),
		Params:    []ir.Parameter{{Name: ir.NamingFor("sort-by"), Type: useRef("sort")}},
		Request:   jsonBody("request"),
		Responses: []ir.Response{{Name: ir.Naming{Hint: "200"}, Conditions: statuses(200, 200), Payload: jsonBody("ok")}},
		Default:   &ir.Response{Payload: jsonBody("default")},
	}
	defs := []ir.TypeDef{
		modelNamed("zone", "DNSZone", memberOf("planTier", "tier"), memberOf("servers", "servers"), memberOf("<", "symbol"), memberOf("parent", "zone")),
		&ir.List{ID: "servers", Anonymous: true, ElementType: useRef("server")},
		inlineModel("ok", "response", memberOf("result", "result")),
	}
	defs = withAnonymous(defs, "tier", "server", "symbol", "sort", "request", "result", "default", "orphan")
	assert.Equal(t, map[ir.TypeID]string{
		"tier": "dns_zone plan_tier", "servers": "dns_zone servers", "server": "dns_zone servers item", "symbol": "dns_zone <",
		"sort": "get_zone sort_by", "request": "get_zone request",
		"ok": "get_zone response", "result": "get_zone response result", "default": "get_zone default_response",
	}, ownerPathsOf(operationsDoc([]ir.Operation{operation}, defs...)),
		"no path for the orphan nothing holds, nor for the zone the source names and a member of it holds")

	path, ok := irfacts.New(irtest.DocOf(defs...)).OwnerPath("server")
	require.True(t, ok)
	assert.Equal(t, []ir.Naming{ir.NamingFor("DNSZone"), ir.NamingFor("servers"), {Hint: "item"}}, path,
		"each name keeps its spelling, and a word no source spells is a hint")
}

// TestOwnerPath_SeveralAtOnePosition gives each position that can hold several
// types two, each to be named.
func TestOwnerPath_SeveralAtOnePosition(t *testing.T) {
	t.Parallel()
	pair := &ir.Tuple{ID: "pair", Name: ir.NamingFor("Pair"), ElementTypes: irtest.RefsTo("one", "two")}
	operation := ir.Operation{
		ID: "op", Name: ir.NamingFor("get"),
		Params: []ir.Parameter{{Name: ir.NamingFor("a"), Type: useRef("first")}, {Name: ir.NamingFor("b"), Type: useRef("second")}},
		Request: &ir.Payload{Contents: []ir.Content{{MediaType: "application/json", Type: useRef("json")}, {MediaType: "multipart/form-data", Type: useRef("form"),
			Encoding: map[ir.PropertyID]ir.PartEncoding{"p": {Headers: []ir.Header{{Name: ir.NamingFor("X-P"), Type: useRef("part")}}}}}}},
		Responses: []ir.Response{
			{Name: ir.Naming{Hint: "200"}, Conditions: statuses(200, 200), Headers: []ir.Header{{Name: ir.NamingFor("X-C"), Type: useRef("okHeader")}}},
			{Name: ir.Naming{Hint: "202"}, Conditions: statuses(202, 202), Headers: []ir.Header{{Name: ir.NamingFor("X-C"), Type: useRef("laterHeader")}}},
		},
		Default: &ir.Response{Headers: []ir.Header{{Name: ir.NamingFor("X-A"), Type: useRef("headerA")}, {Name: ir.NamingFor("X-B"), Type: useRef("headerB")}}},
		Errors: []ir.ErrorCase{
			{Name: ir.Naming{Hint: "404"}, Conditions: statuses(404, 404), Payload: jsonBody("missing")},
			{Name: ir.Naming{Hint: "409"}, Conditions: statuses(409, 409), Payload: jsonBody("conflict")},
		},
	}
	assert.Equal(t, map[ir.TypeID]string{
		"one": "pair item_1", "two": "pair item_2", "first": "get a", "second": "get b", "json": "get request", "form": "get request",
		"part": "get request x_p", "okHeader": "get response x_c", "laterHeader": "get 202_response x_c",
		"headerA": "get default_response x_a", "headerB": "get default_response x_b", "missing": "get 404_error", "conflict": "get 409_error",
	}, ownerPathsOf(operationsDoc([]ir.Operation{operation},
		withAnonymous([]ir.TypeDef{pair}, "one", "two", "first", "second", "json", "form", "part", "okHeader", "laterHeader", "headerA", "headerB", "missing", "conflict")...)))
}

// TestOwnerPath_ResponseStatuses asks the path of each response's body, its
// type's ID being its index, in both orders of the responses.
func TestOwnerPath_ResponseStatuses(t *testing.T) {
	t.Parallel()
	hinted := func(hint string, bounds ...int) ir.Response {
		return ir.Response{Name: ir.Naming{Hint: hint}, Conditions: statuses(bounds...)}
	}
	for name, tc := range map[string]struct {
		responses []ir.Response
		want      []string
	}{
		"two successes":                           {[]ir.Response{hinted("202", 202, 202), hinted("200", 200, 200)}, []string{"202_response", "response"}},
		"a status and the range holding it":       {[]ir.Response{hinted("200", 200, 200), hinted("2_xx", 200, 299)}, []string{"response", "2_xx_response"}},
		"a range and a status within it":          {[]ir.Response{hinted("2_xx", 200, 299), hinted("202", 202, 202)}, []string{"response", "202_response"}},
		"an informational status":                 {[]ir.Response{hinted("101", 101, 101), hinted("200", 200, 200)}, []string{"101_response", "response"}},
		"informational statuses alone":            {[]ir.Response{hinted("101", 101, 101), hinted("199", 199, 199)}, []string{"101_response", "199_response"}},
		"no status":                               {[]ir.Response{hinted("done"), hinted("200", 200, 200)}, []string{"response", "200_response"}},
		"several ranges, the lowest last":         {[]ir.Response{hinted("202", 202, 202, 200, 200), hinted("201", 201, 201)}, []string{"response", "201_response"}},
		"the catch-all range after a status":      {[]ir.Response{hinted("200", 200, 200, 0, 0), hinted("100", 0, 0)}, []string{"response", "response"}},
		"a response the source names, the lowest": {[]ir.Response{{Name: ir.NamingFor("GetZoneOutput"), Conditions: statuses(200, 200)}}, []string{"get_zone_output"}},
		"a later response of no name of its own":  {[]ir.Response{{Conditions: statuses(202, 202)}, hinted("200", 200, 200)}, []string{"response", "response"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			operation := ir.Operation{ID: "op", Name: ir.NamingFor("get")}
			want := map[ir.TypeID]string{}
			var ids []string
			for i, response := range tc.responses {
				id := strconv.Itoa(i)
				response.Payload = jsonBody(ir.TypeID(id))
				operation.Responses = append(operation.Responses, response)
				want[ir.TypeID(id)], ids = "get "+tc.want[i], append(ids, id)
			}
			doc := operationsDoc([]ir.Operation{operation}, withAnonymous(nil, ids...)...)
			assert.Equal(t, want, ownerPathsOf(doc))
			slices.Reverse(operation.Responses)
			assert.Equal(t, want, ownerPathsOf(doc), "declared in the other order")
		})
	}
}

func TestOwnerPath_ErrorStatuses(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		errorCase ir.ErrorCase
		want      string
	}{
		"every 4xx":                        {ir.ErrorCase{Name: ir.Naming{Hint: "4_xx"}, Conditions: statuses(400, 499)}, "get error"},
		"every 4xx, named by the source":   {ir.ErrorCase{Name: ir.NamingFor("ClientError"), Conditions: statuses(400, 499)}, "get client_error"},
		"every 4xx and every 5xx":          {ir.ErrorCase{Name: ir.Naming{Hint: "failure"}, Conditions: statuses(400, 499, 500, 599)}, "get failure_error"},
		"one status":                       {ir.ErrorCase{Name: ir.Naming{Hint: "404"}, Conditions: statuses(404, 404)}, "get 404_error"},
		"no status, hinted":                {ir.ErrorCase{Name: ir.Naming{Hint: "throttled"}}, "get throttled_error"},
		"no status, named by the source":   {ir.ErrorCase{Name: ir.NamingFor("ThrottledError")}, "get throttled_error"},
		"no status and no name of its own": {ir.ErrorCase{}, "get error"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tc.errorCase.Payload = jsonBody("failure")
			operation := ir.Operation{ID: "op", Name: ir.NamingFor("get"), Errors: []ir.ErrorCase{tc.errorCase}}
			assert.Equal(t, map[ir.TypeID]string{"failure": tc.want}, ownerPathsOf(operationsDoc([]ir.Operation{operation}, withAnonymous(nil, "failure")...)))
		})
	}
}

func TestOwnerPath_MultipleOwners(t *testing.T) {
	t.Parallel()
	deep := modelNamed("a", "Alpha", memberOf("nested", "nested"))
	nested := inlineModel("nested", "nested", memberOf("held", "shared"))
	zed := modelNamed("z", "Zed", memberOf("one", "shared"), memberOf("late", "tied"))
	mid := modelNamed("m", "Mid", memberOf("two", "shared"), memberOf("early", "tied"), memberOf("also", "tied"))
	want := map[ir.TypeID]string{"nested": "alpha nested", "shared": "mid two", "tied": "mid also"}
	members := []*[]ir.Property{&zed.Properties, &mid.Properties}
	for range 8 { // A map's order is drawn afresh by each document.
		assert.Equal(t, want, ownerPathsOf(irtest.DocOf(withAnonymous([]ir.TypeDef{deep, nested, zed, mid}, "shared", "tied")...)))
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
	assert.Equal(t, "apple", spelled("Zebra", "apple"), "words come before spelling, where an upper-case letter sorts first")
}

// TestOwnerPath_FieldArguments holds one type by an argument of each of two
// members, so the two paths differ at the member and at the argument, and the
// member's name decides.
func TestOwnerPath_FieldArguments(t *testing.T) {
	t.Parallel()
	memberWithArgument := func(member, argument string) ir.Property {
		property := memberOf(member, "zone")
		property.Args = []ir.Parameter{{Name: ir.NamingFor(argument), Type: useRef("held")}}
		return property
	}
	zone := modelNamed("zone", "Zone", memberWithArgument("plans", "after"), memberWithArgument("accounts", "sort"))
	assert.Equal(t, map[ir.TypeID]string{"held": "zone accounts sort"}, ownerPathsOf(irtest.DocOf(withAnonymous([]ir.TypeDef{zone}, "held")...)))

	account := modelNamed("account", "Account", memberOf("nested", "nested"))
	assert.Equal(t, map[ir.TypeID]string{"nested": "account nested", "held": "account nested last"},
		ownerPathsOf(irtest.DocOf(withAnonymous([]ir.TypeDef{zone, account, inlineModel("nested", "nested", memberOf("last", "held"))}, "held")...)),
		"beside a member of an anonymous type as deep")
}

// TestOwnerPath_EqualOwnerWords compares the paths of two owners alike in
// words, over enough runs that reading the registry's map order would show: of
// two names apart in one field, one is always taken, for a type an owner holds
// and for what that type holds.
func TestOwnerPath_EqualOwnerWords(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ least, other ir.Naming }{
		"apart by alias":     {ir.Naming{Source: "Zone", Canonical: "zone"}, ir.Naming{Source: "Zone", Canonical: "zone", Aliases: []string{"Area"}}},
		"apart by hint":      {ir.Naming{Source: "Zone", Canonical: "zone"}, ir.Naming{Source: "Zone", Canonical: "zone", Hint: "area"}},
		"apart by canonical": {ir.Naming{Hint: "zone"}, ir.Naming{Canonical: "zone", Hint: "zone"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := irtest.DocOf(withAnonymous([]ir.TypeDef{
				irtest.ModelOf("first", func(model *ir.Model) {
					model.Name, model.Properties = tc.other, []ir.Property{memberOf("plan", "plan")}
				}),
				irtest.ModelOf("second", func(model *ir.Model) {
					model.Name, model.Properties = tc.least, []ir.Property{memberOf("plan", "plan")}
				}),
				inlineModel("plan", "plan", memberOf("tier", "tier")),
			}, "tier")...)
			for range 200 {
				path, ok := irfacts.New(doc).OwnerPath("tier")
				require.True(t, ok)
				require.Equal(t, []ir.Naming{tc.least, ir.NamingFor("plan"), ir.NamingFor("tier")}, path)
			}
		})
	}
}

// TestOwnerPath_EqualPaths holds three types of one path to sharing one rank
// among the paths of their length, whichever is met first: what all hold is
// named by the least member, not by the one the earliest type declares.
func TestOwnerPath_EqualPaths(t *testing.T) {
	t.Parallel()
	doc := irtest.DocOf(withAnonymous([]ir.TypeDef{
		irtest.ModelOf("rule", func(model *ir.Model) {
			model.Name = ir.NamingFor("Rule")
			model.AdditionalProperties = &ir.AdditionalProperties{Patterns: []ir.PatternProperty{{Value: useRef("one")}, {Value: useRef("two")}, {Value: useRef("three")}}}
		}),
		modelNamed("first", "Area", memberOf("lesser", "lesser")),
		inlineModel("one", "one", memberOf("late", "held")),
		inlineModel("two", "two", memberOf("early", "held")),
		inlineModel("three", "three", memberOf("late", "held")),
	}, "held", "lesser")...)
	for range 200 {
		require.Equal(t, map[ir.TypeID]string{"lesser": "area lesser",
			"one": "rule pattern", "two": "rule pattern", "three": "rule pattern", "held": "rule pattern early"}, ownerPathsOf(doc))
	}
}

// sharedPositions are the kinds of position outside the declared types that hold a
// type, each adding to a document one of an owner of the given name holding the
// type held, and the path one such position alone gives it.
var sharedPositions = map[string]struct {
	path string
	add  func(doc *ir.Document, owner string)
}{
	"a parameter": {"a order", operationHolding(func(operation *ir.Operation) {
		operation.Params = []ir.Parameter{{Name: ir.NamingFor("order"), Type: useRef("held")}}
	})},
	"what a parameter's encoding decodes to": {"a order content", operationHolding(func(operation *ir.Operation) {
		operation.Params = []ir.Parameter{{Name: ir.NamingFor("order"), Encoding: &ir.Encoding{Schema: &ir.TypeRef{Target: "held"}}}}
	})},
	"a request body":     {"a request", operationHolding(func(operation *ir.Operation) { operation.Request = jsonBody("held") })},
	"a response body":    {"a response", operationHolding(func(operation *ir.Operation) { operation.Responses = []ir.Response{{Payload: jsonBody("held")}} })},
	"a default body":     {"a default_response", operationHolding(func(operation *ir.Operation) { operation.Default = &ir.Response{Payload: jsonBody("held")} })},
	"an error body":      {"a error", operationHolding(func(operation *ir.Operation) { operation.Errors = []ir.ErrorCase{{Payload: jsonBody("held")}} })},
	"a response header":  {"a response x_tier", operationHolding(func(operation *ir.Operation) { operation.Responses = []ir.Response{{Headers: heldHeader()}} })},
	"a default's header": {"a default_response x_tier", operationHolding(func(operation *ir.Operation) { operation.Default = &ir.Response{Headers: heldHeader()} })},
	"an error's header":  {"a error x_tier", operationHolding(func(operation *ir.Operation) { operation.Errors = []ir.ErrorCase{{Headers: heldHeader()}} })},
	"a stream item": {"a response item", operationHolding(func(operation *ir.Operation) {
		operation.Responses = []ir.Response{{Payload: contentOf(ir.Content{Item: &ir.TypeRef{Target: "held"}})}}
	})},
	"a file's contents": {"a response file", operationHolding(func(operation *ir.Operation) {
		operation.Responses = []ir.Response{{Payload: contentOf(ir.Content{File: &ir.FileInfo{Contents: &ir.TypeRef{Target: "held"}}})}}
	})},
	"a part's header": {"a request x_tier", operationHolding(func(operation *ir.Operation) {
		operation.Request = contentOf(ir.Content{Encoding: map[ir.PropertyID]ir.PartEncoding{"p": {Headers: heldHeader()}}})
	})},
	"a pattern's part's header": {"a request x_tier", operationHolding(func(operation *ir.Operation) {
		operation.Request = contentOf(ir.Content{CatchAllEncoding: map[ir.TypeID]ir.CatchAllParts{"held": {Patterns: map[string]ir.PartEncoding{"^x": {Headers: heldHeader()}}}}})
	})},
	"a response stream": {"a event", operationHolding(func(operation *ir.Operation) {
		operation.ResponseStream = &ir.StreamDetail{Events: &ir.TypeRef{Target: "held"}}
	})},
	"a request stream's initial message": {"a request_initial", operationHolding(func(operation *ir.Operation) {
		operation.RequestStream = &ir.StreamDetail{Initial: &ir.TypeRef{Target: "held"}}
	})},
	"an RPC input": {"a request", operationHolding(func(operation *ir.Operation) {
		operation.Bindings.RPC = &ir.RPCBinding{InputType: &ir.TypeRef{Target: "held"}}
	})},
	"a long-running result": {"a final", operationHolding(func(operation *ir.Operation) {
		operation.LongRunning = &ir.LongRunning{FinalType: &ir.TypeRef{Target: "held"}}
	})},
	"a service's common error": {"a error", func(doc *ir.Document, owner string) {
		doc.Services = append(doc.Services, ir.Service{ID: ir.ServiceID(owner), Name: ir.NamingFor(owner), CommonErrors: []ir.ErrorCase{{Payload: jsonBody("held")}}})
	}},
	"a message payload": {"a payload", func(doc *ir.Document, owner string) {
		doc.Messages[ir.MessageID(owner)] = ir.Message{Name: ir.NamingFor(owner), Payload: *jsonBody("held")}
	}},
	"a channel parameter": {"a order", func(doc *ir.Document, owner string) {
		doc.Channels[ir.ChannelID(owner)] = ir.Channel{Name: ir.NamingFor(owner), Params: []ir.Parameter{{Name: ir.NamingFor("order"), Type: useRef("held")}}}
	}},
	"an auth scheme's credentials": {"a credentials", func(doc *ir.Document, owner string) {
		doc.Auth[ir.AuthID(owner)] = ir.AuthScheme{Name: ir.NamingFor(owner), Credentials: &ir.TypeRef{Target: "held"}}
	}},
}

// operationHolding adds an operation of a name that fill completes.
func operationHolding(fill func(operation *ir.Operation)) func(doc *ir.Document, owner string) {
	return func(doc *ir.Document, owner string) {
		operation := ir.Operation{ID: ir.OperationID(owner), Name: ir.NamingFor(owner)}
		fill(&operation)
		group := &doc.Services[0].Groups[0]
		group.Operations = append(group.Operations, operation)
	}
}

// heldHeader is a header typed by the type held.
func heldHeader() []ir.Header { return headerOf("held") }

// headerOf is a header typed by the type id.
func headerOf(id ir.TypeID) []ir.Header {
	return []ir.Header{{Name: ir.NamingFor("X-Tier"), Type: useRef(id)}}
}

// contentOf is a payload of content alone.
func contentOf(content ir.Content) *ir.Payload { return &ir.Payload{Contents: []ir.Content{content}} }

// documentHolding is a document whose type held, hinted limited, holds kind,
// beside defs.
func documentHolding(defs ...ir.TypeDef) *ir.Document {
	held := inlineModel("held", "limited", memberOf("kind", "kind"))
	doc := operationsDoc(nil, withAnonymous(append(slices.Clone(defs), held), "kind")...)
	doc.Messages, doc.Channels, doc.Auth = map[ir.MessageID]ir.Message{}, map[ir.ChannelID]ir.Channel{}, map[ir.AuthID]ir.AuthScheme{}
	return doc
}

// TestOwnerPath_SharedPosition adds one owner at a time holding one type at each
// kind of position. The first alone names it, and from the second on its own hint
// does, so no later one renames it, whatever its name.
func TestOwnerPath_SharedPosition(t *testing.T) {
	t.Parallel()
	for name, position := range sharedPositions {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := documentHolding()
			position.add(doc, "a")
			assert.Equal(t, map[ir.TypeID]string{"held": position.path, "kind": position.path + " kind"}, ownerPathsOf(doc), "one owner")
			for _, owner := range []string{"b", "a", "0"} {
				position.add(doc, owner)
				assert.Equal(t, map[ir.TypeID]string{"held": "limited", "kind": "limited kind"}, ownerPathsOf(doc), "then %s", owner)
			}
		})
	}
}

// TestOwnerPath_SharedWithinOperation holds one type at two positions of one
// operation: under two paths it is named by neither, and a stream or a
// long-running result naming what a body holds is no position of its own.
func TestOwnerPath_SharedWithinOperation(t *testing.T) {
	t.Parallel()
	held := &ir.TypeRef{Target: "held"}
	ok := ir.Response{Name: ir.Naming{Hint: "200"}, Conditions: statuses(200, 200), Payload: jsonBody("held")}
	for name, tc := range map[string]struct {
		operation ir.Operation
		want      string
	}{
		"two statuses":                    {ir.Operation{Responses: []ir.Response{ok, {Name: ir.Naming{Hint: "202"}, Conditions: statuses(202, 202), Payload: jsonBody("held")}}}, "limited"},
		"a status and the default":        {ir.Operation{Responses: []ir.Response{ok}, Default: &ir.Response{Payload: jsonBody("held")}}, "limited"},
		"a request and a response's item": {ir.Operation{Request: jsonBody("held"), Responses: []ir.Response{{Payload: contentOf(ir.Content{Item: held})}}}, "limited"},
		"two media types of one response": {ir.Operation{Responses: []ir.Response{{Payload: &ir.Payload{Contents: []ir.Content{
			{MediaType: "application/json", Type: *held}, {MediaType: "text/json", Type: *held}}}}}}, "get response"},
		"a body and its stream":                                    {ir.Operation{Responses: []ir.Response{ok}, ResponseStream: &ir.StreamDetail{Events: held}}, "get response"},
		"an item and its stream":                                   {ir.Operation{Responses: []ir.Response{{Payload: contentOf(ir.Content{Item: held})}}, ResponseStream: &ir.StreamDetail{Events: held}}, "get response item"},
		"a parameter and the response stream":                      {ir.Operation{Params: []ir.Parameter{{Name: ir.NamingFor("order"), Type: *held}}, ResponseStream: &ir.StreamDetail{Events: held}}, "get order"},
		"a parameter and the RPC input":                            {ir.Operation{Params: []ir.Parameter{{Name: ir.NamingFor("order"), Type: *held}}, Bindings: ir.OperationBindings{RPC: &ir.RPCBinding{InputType: held}}}, "limited"},
		"one type as a stream's initial message and its event":     {ir.Operation{ResponseStream: &ir.StreamDetail{Events: held, Initial: held}}, "get event"},
		"one type as the element of both streams":                  {ir.Operation{RequestStream: &ir.StreamDetail{Events: held}, ResponseStream: &ir.StreamDetail{Events: held}}, "get event"},
		"one type as a long-running operation's polling and final": {ir.Operation{LongRunning: &ir.LongRunning{PollingType: held, FinalType: held}}, "get final"},
		"a request and its stream's initial message":               {ir.Operation{Request: jsonBody("held"), RequestStream: &ir.StreamDetail{Initial: held}}, "get request"},
		"a body and the long-running result":                       {ir.Operation{Responses: []ir.Response{ok}, LongRunning: &ir.LongRunning{PollingType: held, FinalType: held}}, "get response"},
		"a body and the RPC input":                                 {ir.Operation{Request: jsonBody("held"), Bindings: ir.OperationBindings{RPC: &ir.RPCBinding{InputType: held}}}, "get request"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tc.operation.ID, tc.operation.Name = "op", ir.NamingFor("get")
			doc := documentHolding()
			doc.Services[0].Groups[0].Operations = []ir.Operation{tc.operation}
			assert.Equal(t, map[ir.TypeID]string{"held": tc.want, "kind": tc.want + " kind"}, ownerPathsOf(doc))
		})
	}

	doc := documentHolding()
	operationHolding(func(operation *ir.Operation) { operation.Responses = []ir.Response{ok} })(doc, "a")
	operationHolding(func(operation *ir.Operation) { operation.ResponseStream = &ir.StreamDetail{Events: held} })(doc, "b")
	assert.Equal(t, "a response", ownerPathsOf(doc)["held"], "one operation's body and another's stream")

	doc = documentHolding()
	sharedPositions["a response body"].add(doc, "a")
	sharedPositions["an auth scheme's credentials"].add(doc, "k")
	assert.Equal(t, "limited", ownerPathsOf(doc)["held"], "an operation's body and an auth scheme's credentials")
}

// TestOwnerPath_StreamWithinBody holds a stream's element and a long-running
// result beneath the operation's body: the body's path names each, as it does
// where the operation states no such stream, whatever another operation's
// stream names and however many operations and statuses hold the body.
func TestOwnerPath_StreamWithinBody(t *testing.T) {
	t.Parallel()
	held := &ir.TypeRef{Target: "held"}
	body := &ir.List{ID: "body", Anonymous: true, Name: ir.Naming{Hint: "response"}, ElementType: *held}
	want := map[ir.TypeID]string{"body": "get response", "held": "get response item", "kind": "get response item kind"}
	for name, state := range map[string]func(operation *ir.Operation){
		"no stream":             func(*ir.Operation) {},
		"a stream":              func(operation *ir.Operation) { operation.ResponseStream = &ir.StreamDetail{Events: held} },
		"a long-running result": func(operation *ir.Operation) { operation.LongRunning = &ir.LongRunning{FinalType: held} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := documentHolding(body)
			operation := operationAnswering("get", "body")
			state(&operation)
			group := &doc.Services[0].Groups[0]
			group.Operations = []ir.Operation{operation}
			assert.Equal(t, want, ownerPathsOf(doc))
			group.Operations = append(group.Operations, ir.Operation{ID: "other", Name: ir.NamingFor("other"), ResponseStream: &ir.StreamDetail{Events: held}})
			assert.Equal(t, want, ownerPathsOf(doc), "beside another operation's stream")

			shared := map[ir.TypeID]string{"body": "response", "held": "response item", "kind": "response item kind"}
			second := operationAnswering("second", "body")
			state(&second)
			group.Operations = []ir.Operation{operation, second}
			assert.Equal(t, shared, ownerPathsOf(doc), "a body two operations use")
			operation.Responses = []ir.Response{
				{Name: ir.Naming{Hint: "200"}, Conditions: statuses(200, 200), Payload: jsonBody("body")},
				{Name: ir.Naming{Hint: "206"}, Conditions: statuses(206, 206), Payload: jsonBody("body")},
			}
			group.Operations = []ir.Operation{operation}
			assert.Equal(t, shared, ownerPathsOf(doc), "a body one operation uses under two statuses")
		})
	}
}

// operationAnswering is an operation of name whose response body is the type id.
func operationAnswering(name string, id ir.TypeID) ir.Operation {
	return ir.Operation{ID: ir.OperationID(name), Name: ir.NamingFor(name), Responses: []ir.Response{{Payload: jsonBody(id)}}}
}

// TestOwnerPath_SharedBeneathPositions holds one type beneath the bodies of
// several operations, at any depth of each. Two owners reaching a type share
// it, and it alone owns what only it reaches.
func TestOwnerPath_SharedBeneathPositions(t *testing.T) {
	t.Parallel()
	list := func(id, element ir.TypeID) *ir.List {
		return &ir.List{ID: id, Anonymous: true, ElementType: useRef(element)}
	}
	for name, tc := range map[string]struct {
		operations []ir.Operation
		defs       []ir.TypeDef
		want       map[ir.TypeID]string
	}{
		"one operation, at two depths": {
			operations: []ir.Operation{operationAnswering("m", "body")},
			defs:       []ir.TypeDef{inlineModel("body", "response", memberOf("all", "list"), memberOf("zone", "held")), list("list", "held")},
			want:       map[ir.TypeID]string{"body": "m response", "list": "m response all", "held": "m response zone", "kind": "m response zone kind"},
		},
		"two operations, at one depth": {
			operations: []ir.Operation{operationAnswering("m", "body"), operationAnswering("a", "other")},
			defs:       []ir.TypeDef{inlineModel("body", "response", memberOf("zone", "held")), inlineModel("other", "response", memberOf("area", "held"))},
			want:       map[ir.TypeID]string{"body": "m response", "other": "a response", "held": "limited", "kind": "limited kind"},
		},
		"two operations, at two depths": {
			operations: []ir.Operation{operationAnswering("m", "body"), operationAnswering("a", "held")},
			defs:       []ir.TypeDef{inlineModel("body", "response", memberOf("all", "list")), list("list", "held")},
			want:       map[ir.TypeID]string{"body": "m response", "list": "m response all", "held": "limited", "kind": "limited kind"},
		},
		"two operations, beneath a type they share": {
			operations: []ir.Operation{operationAnswering("m", "body"), operationAnswering("a", "body")},
			defs:       []ir.TypeDef{inlineModel("body", "page", memberOf("all", "list"), memberOf("zone", "held")), list("list", "held")},
			want:       map[ir.TypeID]string{"body": "page", "list": "page all", "held": "page zone", "kind": "page zone kind"},
		},
		"a type they share and one of them": {
			operations: []ir.Operation{operationAnswering("m", "body"), operationAnswering("a", "body"), operationAnswering("z", "held")},
			defs:       []ir.TypeDef{inlineModel("body", "page", memberOf("zone", "held"))},
			want:       map[ir.TypeID]string{"body": "page", "held": "limited", "kind": "limited kind"},
		},
		"a cycle one operation reaches": {
			operations: []ir.Operation{operationAnswering("m", "node")},
			defs:       []ir.TypeDef{inlineModel("node", "node", memberOf("children", "list")), list("list", "node")},
			want:       map[ir.TypeID]string{"node": "m response", "list": "m response children"},
		},
		"a cycle two operations enter by one type": {
			operations: []ir.Operation{operationAnswering("m", "node"), operationAnswering("a", "node")},
			defs:       []ir.TypeDef{inlineModel("node", "node", memberOf("children", "list"), memberOf("held", "held")), list("list", "node")},
			want:       map[ir.TypeID]string{"node": "node", "list": "node children", "held": "node held", "kind": "node held kind"},
		},
		"a cycle two operations enter by two types": {
			operations: []ir.Operation{operationAnswering("m", "node"), operationAnswering("a", "list")},
			defs: []ir.TypeDef{inlineModel("node", "node", memberOf("children", "list"), memberOf("held", "held")),
				&ir.List{ID: "list", Anonymous: true, Name: ir.Naming{Hint: "nodes"}, ElementType: useRef("node")}},
			want: map[ir.TypeID]string{"node": "node", "list": "nodes", "held": "node held", "kind": "node held kind"},
		},
		"two operations, one of them at two positions": {
			operations: []ir.Operation{operationAnswering("m", "body"), operationAnswering("a", "other")},
			defs: []ir.TypeDef{inlineModel("body", "response", memberOf("zone", "held")),
				inlineModel("other", "response", memberOf("area", "held"), memberOf("all", "list")), list("list", "held")},
			want: map[ir.TypeID]string{"body": "m response", "other": "a response", "list": "a response all", "held": "limited", "kind": "limited kind"},
		},
		"what they share beneath their bodies and one of them": {
			operations: []ir.Operation{operationAnswering("m", "body"), operationAnswering("a", "other")},
			defs: []ir.TypeDef{inlineModel("body", "response", memberOf("zone", "page")), inlineModel("page", "page", memberOf("first", "held")),
				inlineModel("other", "response", memberOf("area", "page"), memberOf("own", "held"))},
			want: map[ir.TypeID]string{"body": "m response", "other": "a response", "page": "page", "held": "limited", "kind": "limited kind"},
		},
		"one operation and a type nothing holds": {
			operations: []ir.Operation{operationAnswering("m", "held")},
			defs:       []ir.TypeDef{inlineModel("orphan", "orphan", memberOf("zone", "held"))},
			want:       map[ir.TypeID]string{"held": "m response", "kind": "m response kind"},
		},
		"two operations of one name": {
			operations: []ir.Operation{operationAnswering("m", "held"), operationAnswering("m", "held")},
			want:       map[ir.TypeID]string{"held": "limited", "kind": "limited kind"},
		},
		"a cycle beneath two bodies, entered by one type": {
			operations: []ir.Operation{operationAnswering("m", "body"), operationAnswering("a", "other")},
			defs: []ir.TypeDef{inlineModel("body", "response", memberOf("zone", "node")), inlineModel("other", "response", memberOf("area", "node")),
				inlineModel("node", "node", memberOf("children", "list")), list("list", "node")},
			want: map[ir.TypeID]string{"body": "m response", "other": "a response", "node": "node", "list": "node children"},
		},
		"what two types of a cycle hold, each entered by an operation": {
			operations: []ir.Operation{operationAnswering("m", "node"), operationAnswering("a", "leaf")},
			defs: []ir.TypeDef{inlineModel("node", "node", memberOf("leaf", "leaf"), memberOf("one", "held")),
				inlineModel("leaf", "leaf", memberOf("node", "node"), memberOf("two", "held"))},
			want: map[ir.TypeID]string{"node": "node", "leaf": "leaf", "held": "limited", "kind": "limited kind"},
		},
		"what the elements of two operations' streams hold": {
			operations: []ir.Operation{
				{ID: "m", Name: ir.NamingFor("m"), ResponseStream: &ir.StreamDetail{Events: &ir.TypeRef{Target: "body"}}},
				{ID: "a", Name: ir.NamingFor("a"), ResponseStream: &ir.StreamDetail{Events: &ir.TypeRef{Target: "other"}}},
			},
			defs: []ir.TypeDef{inlineModel("body", "event", memberOf("zone", "held")), inlineModel("other", "event", memberOf("area", "held"))},
			want: map[ir.TypeID]string{"body": "m event", "other": "a event", "held": "limited", "kind": "limited kind"},
		},
		"a field's argument": {
			operations: []ir.Operation{operationAnswering("m", "body"), operationAnswering("a", "held")},
			defs: []ir.TypeDef{inlineModel("body", "response",
				ir.Property{Name: ir.NamingFor("plans"), Args: []ir.Parameter{{Name: ir.NamingFor("after"), Type: useRef("held")}}})},
			want: map[ir.TypeID]string{"body": "m response", "held": "limited", "kind": "limited kind"},
		},
		"a scalar's base": {
			operations: []ir.Operation{operationAnswering("m", "body"), operationAnswering("a", "held")},
			defs:       []ir.TypeDef{&ir.Scalar{ID: "body", Anonymous: true, Base: &ir.TypeRef{Target: "held"}}},
			want:       map[ir.TypeID]string{"body": "m response", "held": "limited", "kind": "limited kind"},
		},
		"a shared conjunct of a shared model": {
			operations: []ir.Operation{operationAnswering("m", "body"), operationAnswering("a", "body"), operationAnswering("z", "held")},
			defs:       []ir.TypeDef{composingModel("body", "held")},
			want:       map[ir.TypeID]string{"body": "a_response", "held": "limited", "kind": "limited kind"},
		},
		"a discriminator's routes": {
			operations: []ir.Operation{operationAnswering("m", "body"), operationAnswering("a", "other")},
			defs: []ir.TypeDef{
				routingModel("body", ir.Discriminator{Mapping: map[string]ir.TypeID{"cat": "held"}}),
				routingModel("other", ir.Discriminator{DecodeOnlyRoutes: map[string]ir.TypeID{"kitten": "held"}}),
			},
			want: map[ir.TypeID]string{"body": "m response", "other": "a response", "held": "limited", "kind": "limited kind"},
		},
		"a discriminator's default": {
			operations: []ir.Operation{operationAnswering("m", "body"), operationAnswering("a", "held")},
			defs:       []ir.TypeDef{routingModel("body", ir.Discriminator{Default: "held"})},
			want:       map[ir.TypeID]string{"body": "m response", "held": "limited", "kind": "limited kind"},
		},
		"a conjunct of two operations' bodies": {
			operations: []ir.Operation{operationAnswering("m", "body"), operationAnswering("a", "other")},
			defs:       []ir.TypeDef{composingModel("body", "held"), composingModel("other", "held")},
			want:       map[ir.TypeID]string{"body": "m response", "other": "a response", "held": "limited", "kind": "limited kind"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := documentHolding(tc.defs...)
			group := &doc.Services[0].Groups[0]
			for range 64 { // A map's order, drawn afresh each time, is the order owners are met in.
				group.Operations = tc.operations
				assert.Equal(t, tc.want, ownerPathsOf(doc))
				slices.Reverse(tc.operations)
			}
		})
	}
}

// routingModel is an anonymous model whose discriminator routes as given.
func routingModel(id ir.TypeID, discriminator ir.Discriminator) *ir.Model {
	model := inlineModel(id, "response")
	model.Discriminator = &discriminator
	return model
}

// composingModel is an anonymous model composing the type conjunct.
func composingModel(id ir.TypeID, conjunct ...ir.TypeID) *ir.Model {
	model := inlineModel(id, "a_response")
	model.Mixins = irtest.RefsTo(conjunct...)
	return model
}

// TestOwnerPath_OneOwnerAcrossRoles holds one type beneath what each two roles
// of one owner hold: the owner is one whatever the role, so a path names it.
func TestOwnerPath_OneOwnerAcrossRoles(t *testing.T) {
	t.Parallel()
	payload := jsonBody("left")
	for name, tc := range map[string]struct {
		add  func(doc *ir.Document)
		want string
	}{
		"a response and the default": {inOperation(ir.Operation{Responses: []ir.Response{{Payload: payload}}, Default: &ir.Response{Payload: jsonBody("right")}}), "a default_response own"},
		"a response and an error":    {inOperation(ir.Operation{Responses: []ir.Response{{Payload: payload}}, Errors: []ir.ErrorCase{{Payload: jsonBody("right")}}}), "a error own"},
		"a request and a parameter":  {inOperation(ir.Operation{Request: payload, Params: []ir.Parameter{{Name: ir.NamingFor("zone"), Type: useRef("right")}}}), "a request own"},
		"two streams": {inOperation(ir.Operation{RequestStream: &ir.StreamDetail{Events: &ir.TypeRef{Target: "left"}},
			ResponseStream: &ir.StreamDetail{Events: &ir.TypeRef{Target: "right"}}}), "a event own"},
		"a stream and a long-running result": {inOperation(ir.Operation{ResponseStream: &ir.StreamDetail{Events: &ir.TypeRef{Target: "left"}},
			LongRunning: &ir.LongRunning{FinalType: &ir.TypeRef{Target: "right"}}}), "a event own"},
		"a response's body and its header":  {inOperation(ir.Operation{Responses: []ir.Response{{Payload: payload, Headers: headerOf("right")}}}), "a response own"},
		"the default's body and its header": {inOperation(ir.Operation{Default: &ir.Response{Payload: payload, Headers: headerOf("right")}}), "a default_response own"},
		"two common errors of a service": {func(doc *ir.Document) {
			doc.Services[0].Name = ir.NamingFor("a")
			doc.Services[0].CommonErrors = []ir.ErrorCase{{Name: ir.Naming{Hint: "404"}, Payload: payload}, {Name: ir.Naming{Hint: "409"}, Payload: jsonBody("right")}}
		}, "a 404_error own"},
		"a message's payload and headers": {func(doc *ir.Document) {
			doc.Messages["a"] = ir.Message{Name: ir.NamingFor("a"), Payload: *payload, Headers: &ir.TypeRef{Target: "right"}}
		}, "a headers own"},
		"two parameters of a channel": {func(doc *ir.Document) {
			doc.Channels["a"] = ir.Channel{Name: ir.NamingFor("a"), Params: []ir.Parameter{{Name: ir.NamingFor("x"), Type: useRef("left")}, {Name: ir.NamingFor("y"), Type: useRef("right")}}}
		}, "a x own"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc := documentHolding(inlineModel("left", "left", memberOf("own", "held")), inlineModel("right", "right", memberOf("own", "held")))
			tc.add(doc)
			assert.Equal(t, tc.want, ownerPathsOf(doc)["held"])
		})
	}
}

// inOperation adds operation, named a, to a document.
func inOperation(operation ir.Operation) func(doc *ir.Document) {
	return func(doc *ir.Document) {
		operation.ID, operation.Name = "a", ir.NamingFor("a")
		doc.Services[0].Groups[0].Operations = []ir.Operation{operation}
	}
}

// TestOwnerPath_DeclaredTypeAndOperation holds a declared type's path to coming
// before an operation's, however long it is.
func TestOwnerPath_DeclaredTypeAndOperation(t *testing.T) {
	t.Parallel()
	holder := []ir.TypeDef{modelNamed("holder", "Holder", memberOf("last", "audit")), inlineModel("audit", "audit", memberOf("reason", "held"))}
	want := map[ir.TypeID]string{"audit": "holder last", "held": "holder last reason", "kind": "holder last reason kind"}
	doc := documentHolding(holder...)
	for _, owner := range []string{"a", "b"} {
		sharedPositions["a request body"].add(doc, owner)
		assert.Equal(t, want, ownerPathsOf(doc), "held by operation %s too", owner)
	}

	doc = documentHolding(inlineModel("body", "response", memberOf("reason", "held")))
	sharedPositions["an error body"].add(doc, "a")
	sharedPositions["an error body"].add(doc, "b")
	operationHolding(func(operation *ir.Operation) { operation.Responses = []ir.Response{{Payload: jsonBody("body")}} })(doc, "c")
	assert.Equal(t, map[ir.TypeID]string{"body": "c response", "held": "limited", "kind": "limited kind"}, ownerPathsOf(doc),
		"a shared body that an operation's own body holds too")
}

func TestOwnerPath_InlineConjuncts(t *testing.T) {
	t.Parallel()
	inner := inlineModel("inner", "part", memberOf("depth", "depth"))
	conjunct := inlineModel("conjunct", "part", memberOf("status", "status"))
	conjunct.AdditionalProperties = &ir.AdditionalProperties{Value: &ir.TypeRef{Target: "extra"}}
	conjunct.Mixins = irtest.RefsTo("inner")
	narrowed := &ir.Union{ID: "narrowed", Anonymous: true, Variants: []ir.Variant{
		{Name: ir.Naming{Hint: "variant_0"}, Type: useRef("first")}, {Name: ir.NamingFor("Second"), Type: useRef("second")},
	}}
	rule, later := modelNamed("rule", "Rule"), modelNamed("later", "Zone", memberOf("own", "own"))
	rule.Mixins, later.Mixins = irtest.RefsTo("conjunct", "narrowed", "later"), irtest.RefsTo("conjunct")
	defs := withAnonymous([]ir.TypeDef{rule, later, conjunct, inner, narrowed}, "status", "extra", "depth", "own", "first", "second")
	for range 8 { // A map's order is drawn afresh by each document.
		assert.Equal(t, map[ir.TypeID]string{
			"conjunct": "rule mixin", "status": "rule status", "extra": "rule value", "inner": "rule mixin", "depth": "rule depth",
			"own": "zone own", "narrowed": "rule mixin", "first": "rule mixin variant_0", "second": "rule mixin second",
		}, ownerPathsOf(irtest.DocOf(defs...)), "named from the lesser of the models composing them, a declared conjunct's members from it")
	}

	holder := modelNamed("holder", "Holder", memberOf("rule", "conjunct"))
	assert.Equal(t, map[ir.TypeID]string{"conjunct": "holder rule", "status": "holder rule status", "extra": "holder rule value",
		"inner": "holder rule mixin", "depth": "holder rule depth"},
		ownerPathsOf(irtest.DocOf(withAnonymous([]ir.TypeDef{holder, conjunct, inner}, "status", "extra", "depth")...)), "a member holding the conjunct itself")
}

// TestOwnerPath_ConjunctFields composes one anonymous model by each field that
// composes one: what it declares is the composing model's own.
func TestOwnerPath_ConjunctFields(t *testing.T) {
	t.Parallel()
	for step, compose := range map[string]func(model *ir.Model){
		"base":      func(model *ir.Model) { model.Base = &ir.TypeRef{Target: "held"} },
		"mixin":     func(model *ir.Model) { model.Mixins = irtest.RefsTo("held") },
		"interface": func(model *ir.Model) { model.Implements = irtest.RefsTo("held") },
	} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			rule := modelNamed("rule", "Rule")
			compose(rule)
			assert.Equal(t, map[ir.TypeID]string{"held": "rule " + step, "kind": "rule kind"}, ownerPathsOf(documentHolding(rule)))
		})
	}
}

func TestOwnerPath_DiscriminatorRoutes(t *testing.T) {
	t.Parallel()
	pet := modelNamed("pet", "Pet")
	pet.Discriminator = &ir.Discriminator{
		Mapping:          map[string]ir.TypeID{"iOSCat": "cat", "pet": "pet"},
		DecodeOnlyRoutes: map[string]ir.TypeID{"puppy": "dog"},
		Default:          "other",
	}
	cat := inlineModel("cat", "cat", memberOf("mood", "mood"))
	cat.Base = &ir.TypeRef{Target: "pet"}
	doc := irtest.DocOf(withAnonymous([]ir.TypeDef{pet, cat}, "mood", "dog", "other")...)
	assert.Equal(t, map[ir.TypeID]string{"cat": "pet i_os_cat", "mood": "pet i_os_cat mood", "dog": "pet puppy", "other": "pet default"}, ownerPathsOf(doc))
	path, _ := irfacts.New(doc).OwnerPath("cat")
	assert.Equal(t, []ir.Naming{ir.NamingFor("Pet"), ir.NamingFor("iOSCat")}, path, "a tag keeps its spelling")
}

func TestOwnerPath_Cycle(t *testing.T) {
	t.Parallel()
	node := inlineModel("node", "node", memberOf("next", "node"), memberOf("leaf", "leaf"))
	doc := irtest.DocOf(withAnonymous([]ir.TypeDef{modelNamed("root", "Root", memberOf("head", "node")), node}, "leaf")...)
	assert.Equal(t, map[ir.TypeID]string{"node": "root head", "leaf": "root head leaf"}, ownerPathsOf(doc))
	assert.Empty(t, ownerPathsOf(irtest.DocOf(withAnonymous([]ir.TypeDef{node}, "leaf")...)), "a cycle no declaration holds")

	node.Mixins = irtest.RefsTo("node")
	assert.Equal(t, map[ir.TypeID]string{"node": "root head", "leaf": "root head leaf"}, ownerPathsOf(doc), "a model composing itself")
}

func TestOwnerPath_UnnamedStep(t *testing.T) {
	t.Parallel()
	node := inlineModel("node", "node", memberOf("leaf", "leaf"))
	unnamed := irtest.ModelOf("root", func(model *ir.Model) { model.Properties = []ir.Property{{Type: useRef("node")}} })
	doc := irtest.DocOf(withAnonymous([]ir.TypeDef{unnamed, node}, "leaf")...)
	assert.Equal(t, map[ir.TypeID]string{"leaf": "leaf"}, ownerPathsOf(doc), "nothing on the way to node has a name")
}

func TestOwnerPath_NamedOrUndeclaredType(t *testing.T) {
	t.Parallel()
	zone := modelNamed("zone", "Zone", memberOf("plan", "plan"), memberOf("tier", "tier"), memberOf("gone", "ghost"), memberOf("nil", "typedNil"))
	doc := irtest.DocOf(withAnonymous([]ir.TypeDef{zone, modelNamed("tier", "Tier")}, "plan")...)
	doc.Types["typedNil"], doc.Types["nil"] = (*ir.Model)(nil), nil
	zone.Mixins = irtest.RefsTo("typedNil")
	doc.Types["held"] = (*ir.Enum)(nil)
	doc.Services = []ir.Service{{ID: "service/test/0", Groups: []ir.OperationGroup{{ID: "operation-group/default"}}}}
	for _, owner := range []string{"a", "b"} {
		sharedPositions["a request body"].add(doc, owner)
	}
	facts := irfacts.New(doc)
	for _, id := range []ir.TypeID{"zone", "tier", "ghost", "typedNil", "nil", ""} {
		path, ok := facts.OwnerPath(id)
		assert.False(t, ok, "%q", id)
		assert.Nil(t, path, "%q", id)
	}
	assert.Equal(t, map[ir.TypeID]string{"plan": "zone plan"}, ownerPathsOf(doc))
}

func TestOwnerPath_ResultMutation(t *testing.T) {
	t.Parallel()
	facts := irfacts.New(irtest.DocOf(withAnonymous([]ir.TypeDef{modelNamed("zone", "Zone", memberOf("plan", "plan"))}, "plan")...))
	path, ok := facts.OwnerPath("plan")
	require.True(t, ok)
	path[0] = ir.Naming{Hint: "changed"}
	again, _ := facts.OwnerPath("plan")
	assert.Equal(t, "zone plan", spelledPath(again))
}
