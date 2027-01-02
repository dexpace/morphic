// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes_test

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
	"github.com/dexpace/morphic/passes"
)

// wide is how many entries each collection of soundDocument holds, past the
// eight a map holds before it allocates.
const wide = 12

// soundDocument returns a document Validate finds nothing wrong with, of n
// entities, each reaching every rule family with collections wider than a map
// holds unallocated: a model of properties, aliases, bounds, defaults and
// examples a value satisfies, and a discriminator routing to its subtypes, a
// union, an enum, a channel on a server with its messages, and an operation
// binding parameters, paginating, with payloads, headers, a scenario and a
// message binding with a reply.
func soundDocument(count int) *ir.Document {
	doc := &ir.Document{
		IRVersion: ir.IRVersion, Name: "t", Version: "1",
		Types:    ir.TypeRegistry{"type/primitive/string": &ir.Primitive{ID: "type/primitive/string", PrimitiveKind: ir.PrimitiveString}},
		Channels: map[ir.ChannelID]ir.Channel{},
		Messages: map[ir.MessageID]ir.Message{},
		Servers:  map[ir.ServerID]ir.Server{"server/x/a": {ID: "server/x/a", Name: ir.Naming{Source: "api"}, URLTemplate: "https://api.example.com"}},
	}
	group := ir.OperationGroup{ID: "operation-group/x"}
	commonErrors := make([]ir.ErrorCase, 0, count)
	for i := range count {
		model := addEntityTypes(doc, i)
		messages := addEntityMessages(doc, i)
		group.Operations = append(group.Operations, entityOperation(i, model, messages))
		commonErrors = append(commonErrors, ir.ErrorCase{Payload: jsonPayload(model.ID)})
	}
	doc.Services = []ir.Service{{ID: "service/x", Servers: []ir.ServerID{"server/x/a"}, CommonErrors: commonErrors, Groups: []ir.OperationGroup{group}}}
	return doc
}

// addEntityTypes adds entity i's model, its subtypes, a union over them and an
// enum to doc, and returns the model.
func addEntityTypes(doc *ir.Document, i int) *ir.Model {
	stringType := ir.TypeRef{Target: "type/primitive/string"}
	model := &ir.Model{ID: ir.TypeID(fmt.Sprintf("type/x/M%d", i)), Discriminator: &ir.Discriminator{Mapping: map[string]ir.TypeID{}}}
	union := &ir.Union{ID: ir.TypeID(fmt.Sprintf("type/x/U%d", i)), Discriminator: &ir.Discriminator{
		PropertyName: "w0", Mapping: map[string]ir.TypeID{},
	}}
	enum := &ir.Enum{ID: ir.TypeID(fmt.Sprintf("type/x/E%d", i))}
	for j := range wide {
		wire := fmt.Sprintf("w%d", j)
		model.Properties = append(model.Properties, ir.Property{
			ID: ir.PropertyID(fmt.Sprintf("property/x/M%d/%s", i, wire)), WireName: wire, Type: stringType, Required: true,
			Name:        ir.Naming{Source: wire, Aliases: []string{wire + "a", wire + "b"}},
			Constraints: &ir.Constraints{MinLength: new(int64(1)), MaxLength: new(int64(10))},
			Default:     &ir.Value{Kind: ir.ValueString, String: "d"},
			Examples:    []ir.Example{{Value: &ir.Value{Kind: ir.ValueString, String: "e"}}},
		})
		sub := &ir.Model{ID: ir.TypeID(fmt.Sprintf("type/x/M%d/S%d", i, j)), Base: &ir.TypeRef{Target: model.ID}}
		doc.Types[sub.ID] = sub
		model.Discriminator.Mapping[wire] = sub.ID
		union.Variants = append(union.Variants, ir.Variant{Type: ir.TypeRef{Target: sub.ID}})
		union.Discriminator.Mapping[wire] = sub.ID
		enum.Members = append(enum.Members, ir.EnumMember{ID: ir.EnumMemberID(fmt.Sprintf("enum-member/x/E%d/%s", i, wire))})
	}
	model.Discriminator.Property = model.Properties[0].ID
	model.Discriminator.Default = model.Discriminator.Mapping["w0"]
	for _, typeDef := range []ir.TypeDef{model, union, enum} {
		doc.Types[typeDef.Common().ID] = typeDef
	}
	return model
}

// addEntityMessages adds entity i's channel and the messages it carries to doc,
// and returns the channel's ID and the messages'.
func addEntityMessages(doc *ir.Document, i int) entityMessages {
	ch := ir.Channel{ID: ir.ChannelID(fmt.Sprintf("c/x/C%d", i)), Servers: []ir.ServerID{"server/x/a"}}
	for j := range wide {
		id := ir.MessageID(fmt.Sprintf("m/x/C%d/M%d", i, j))
		doc.Messages[id] = ir.Message{ID: id, Payload: *jsonPayload("type/primitive/string")}
		ch.Messages = append(ch.Messages, id)
	}
	doc.Channels[ch.ID] = ch
	return entityMessages{channel: ch.ID, messages: ch.Messages}
}

// entityMessages is the channel an entity's operation binds and the messages
// it carries.
type entityMessages struct {
	channel  ir.ChannelID
	messages []ir.MessageID
}

// entityOperation returns entity i's operation over model and the channel of
// messages.
func entityOperation(i int, model *ir.Model, messages entityMessages) ir.Operation {
	operation := ir.Operation{
		ID:        ir.OperationID(fmt.Sprintf("operation/x/O%d", i)),
		Servers:   []ir.ServerID{"server/x/a"},
		Request:   multipartBody(model),
		Responses: []ir.Response{{Payload: jsonPayload(model.ID)}},
		Errors:    []ir.ErrorCase{{Payload: jsonPayload(model.ID)}},
		Default:   &ir.Response{Payload: jsonPayload(model.ID), Conditions: ir.ResponseConditions{StatusCodes: []ir.StatusRange{{}}}},
	}
	operation.Responses[0].Headers = []ir.Header{{
		ID: ir.PropertyID(fmt.Sprintf("property/x/O%d/h", i)), Type: ir.TypeRef{Target: "type/primitive/string"},
		Constraints: &ir.Constraints{MinLength: new(int64(1)), MaxLength: new(int64(10))},
		Default:     &ir.Value{Kind: ir.ValueString, String: "d"},
	}}
	binding := ir.HTTPBinding{SuccessStatus: map[int]int{0: 200}}
	for j := range wide {
		id := ir.ParameterID(fmt.Sprintf("operation/x/O%d/q%d", i, j))
		operation.Params = append(operation.Params, ir.Parameter{ID: id, Name: ir.Naming{Source: fmt.Sprintf("q%d", j)}})
		binding.ParamBindings = append(binding.ParamBindings, ir.HTTPParamBinding{Param: id, Location: ir.HTTPLocationQuery})
	}
	operation.Bindings.HTTP = []ir.HTTPBinding{binding}
	operation.Examples = []ir.Example{{Name: "s", Input: &ir.ScenarioInput{
		Params: map[ir.ParameterID]ir.Value{operation.Params[0].ID: {Kind: ir.ValueString, String: "q"}},
	}}}
	operation.Pagination = &ir.Pagination{
		InputCursor: &ir.InputPath{Param: new(operation.Params[0].ID)}, InputLimit: &ir.InputPath{Param: new(operation.Params[1].ID)},
		Items: &ir.PropertyPath{Segments: []ir.PropertyID{model.Properties[0].ID}},
	}
	operation.Idempotency = ir.Idempotency{Kind: ir.IdempotencyToken, TokenParam: operation.Params[2].ID}
	reply := messages.channel
	operation.Bindings.Message = &ir.MessageBinding{
		Channel: messages.channel, Messages: messages.messages,
		Reply: &ir.Reply{Channel: &reply, Messages: messages.messages},
	}
	return operation
}

// multipartBody returns a request body sending model as multipart parts,
// one encoding per property.
func multipartBody(model *ir.Model) *ir.Payload {
	content := ir.Content{MediaType: "multipart/form-data", Type: ir.TypeRef{Target: model.ID}, Encoding: map[ir.PropertyID]ir.PartEncoding{}}
	for _, property := range model.Properties {
		content.Encoding[property.ID] = ir.PartEncoding{}
	}
	return &ir.Payload{Contents: []ir.Content{content}}
}

// jsonPayload returns a JSON body of the type target.
func jsonPayload(target ir.TypeID) *ir.Payload {
	return &ir.Payload{Contents: []ir.Content{{MediaType: "application/json", Type: ir.TypeRef{Target: target}}}}
}

// TestValidate_ASoundValueCostsNothing holds the walk Validate takes, and each
// rule family once the run's index is built, to costing less than one
// allocation more per entity added when the document doubles, so a location
// or a kept path is spelled, and a list or a map made, only for a diagnostic:
// each entity reaches every family with collections wider than a map holds
// unallocated. A map or a log the run keeps grows in steps, far fewer.
// Building the index is left out, as irfacts' own tests hold it (GitHub
// #1150). It is not run in parallel: AllocsPerRun measures the process.
func TestValidate_ASoundValueCostsNothing(t *testing.T) {
	const entities = 50
	few, many := soundDocument(entities), soundDocument(2*entities)
	require.Empty(t, validatedOnce(t, many), "the document is sound, or what is measured is a report")

	pair := soundDocument(2) // every kind of value the walk meets
	require.NotEmpty(t, passes.KeptPropertyIDs(t, pair), "an item property is kept for its model to settle")
	assert.Empty(t, irtest.AllocatingVisits(pair, passes.WalkVisitors(t, pair)...), "the walk's visits")
	walked := passes.WalkAllocs(t, many) - passes.WalkAllocs(t, few)
	assert.Less(t, walked, float64(entities), "the walk: %v allocations more", walked)
	fewCosts, manyCosts := passes.FamilyAllocs(t, few), passes.FamilyAllocs(t, many)
	require.Len(t, manyCosts, passes.Families())
	for i := range manyCosts {
		assert.Less(t, manyCosts[i]-fewCosts[i], float64(entities), "family %d: %v allocations for %v",
			i, manyCosts[i], fewCosts[i])
	}
}
