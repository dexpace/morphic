// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/ir/irtest"
)

// messageBindingDoc returns a document whose channel chan/a carries carried and
// whose single operation binds channel using used. Both message ids are
// registered, so nothing but the containment claim can report on them.
func messageBindingDoc(channel ir.ChannelID, carried, used []ir.MessageID) *ir.Document {
	doc := validDoc()
	doc.Messages = map[ir.MessageID]ir.Message{
		"message/a": {ID: "message/a", Name: ir.Naming{Source: "a"}},
		"message/b": {ID: "message/b", Name: ir.Naming{Source: "b"}},
	}
	putChannel(doc, func(channel *ir.Channel) { channel.Messages = carried })
	firstOperation(doc).Bindings.Message = &ir.MessageBinding{Channel: channel, Messages: used}
	return doc
}

// TestValidate_MessageNotCarriedByChannel is the containment claim
// docs/ir/messaging.md makes for MessageBinding.Messages: an operation may use
// only the messages its channel carries. Both ids resolve, so the reference
// walk reports nothing and a publisher for a message the channel contract
// forbids validated clean.
func TestValidate_MessageNotCarriedByChannel(t *testing.T) {
	t.Parallel()
	diags := validated(t, messageBindingDoc("channel/a",
		[]ir.MessageID{"message/a"}, []ir.MessageID{"message/b"}))

	assert.Equal(t, 0, countCode(t, diags, "ir/dangling-message-ref"),
		"both messages are registered, so the reference walk has nothing to say")
	assert.Contains(t, messageForCode(t, diags, "pass/message-not-in-channel"), "message/b")
}

// TestValidate_MessageNotCarriedIsPlacedAtItsPosition pins that a message its
// channel does not carry is reported at its own position in the binding's
// list, the second here, after one the channel carries.
func TestValidate_MessageNotCarriedIsPlacedAtItsPosition(t *testing.T) {
	t.Parallel()
	doc := messageBindingDoc("channel/a", []ir.MessageID{"message/a"}, []ir.MessageID{"message/a", "message/b"})

	assert.Equal(t, []string{"op/bindings/message/messages/1"},
		pointers(withCode(validated(t, doc), "pass/message-not-in-channel")))
}

// TestValidate_MessagesCarriedByChannelAreClean is the report-nothing half. A
// binding using a subset of the channel's messages, and one naming none at all,
// both report nothing — a check that cannot report nothing is no better than
// one that cannot fire.
func TestValidate_MessagesCarriedByChannelAreClean(t *testing.T) {
	t.Parallel()
	carried := []ir.MessageID{"message/a", "message/b"}

	assert.Empty(t, validated(t, messageBindingDoc("channel/a", carried, []ir.MessageID{"message/b"})))
	assert.Empty(t, validated(t, messageBindingDoc("channel/a", carried, nil)),
		"a binding naming no message uses nothing the channel forbids")
}

// TestValidate_MessageBindingWithoutAResolvableChannel pins that an unresolvable
// channel claims nothing here. There is no message set to compare against, so
// the containment check has no answer to give and ir/dangling-channel-ref owns
// the defect on its own.
func TestValidate_MessageBindingWithoutAResolvableChannel(t *testing.T) {
	t.Parallel()
	codes := irtest.DiagnosticCodes(validated(t, messageBindingDoc("channel/ghost",
		[]ir.MessageID{"message/a"}, []ir.MessageID{"message/b"})))

	assert.Contains(t, codes, "ir/dangling-channel-ref")
	assert.NotContains(t, codes, "pass/message-not-in-channel")
}

// TestValidate_OperationWithoutAMessageBindingIsClean covers the arm every HTTP
// operation takes: no MessageBinding at all, so there is no channel to hold it
// to.
func TestValidate_OperationWithoutAMessageBindingIsClean(t *testing.T) {
	t.Parallel()
	assert.NotContains(t, irtest.DiagnosticCodes(validated(t, docWithOperation(ir.Operation{ID: "op"}))),
		"pass/message-not-in-channel")
}

// replyBindingDoc returns a document whose channel chan/a carries carried and
// whose single operation binds it legally, with a reply on replyChannel using
// replyUsed. A nil replyChannel is the dynamic-address spelling.
func replyBindingDoc(replyChannel *ir.ChannelID, carried, replyUsed []ir.MessageID) *ir.Document {
	doc := messageBindingDoc("channel/a", carried, nil)
	firstOperation(doc).Bindings.Message.Reply = &ir.Reply{Channel: replyChannel, Messages: replyUsed}
	return doc
}

// TestValidate_ReplyMessageNotCarriedByChannel holds the reply half of a binding
// to the containment claim its request half already carries. A reply names a
// channel and the payloads travelling back on it, so a reply message the reply
// channel does not carry is as unroutable as a request message the operation's
// channel does not — and every id resolves, so nothing else can catch it.
func TestValidate_ReplyMessageNotCarriedByChannel(t *testing.T) {
	t.Parallel()
	diags := validated(t, replyBindingDoc(new(ir.ChannelID("channel/a")),
		[]ir.MessageID{"message/a"}, []ir.MessageID{"message/b"}))

	assert.Equal(t, 0, countCode(t, diags, "ir/dangling-message-ref"),
		"msg/b is registered, so the reference walk has nothing to say")
	message := messageForCode(t, diags, "pass/message-not-in-channel")
	assert.Contains(t, message, "message/b")
	assert.Contains(t, message, "/bindings/message/reply/messages/0",
		"the reply's own position, not the request set's")
}

// TestValidate_ReplyMessagesCarriedAreClean is the report-nothing half,
// including the reply whose address is dynamic: docs/ir/messaging.md leaves
// such a reply's channel nil, so there is no declared message set to hold it to
// and a check that reported there would refuse legal IR.
func TestValidate_ReplyMessagesCarriedAreClean(t *testing.T) {
	t.Parallel()
	carried := []ir.MessageID{"message/a", "message/b"}

	assert.Empty(t, validated(t, replyBindingDoc(new(ir.ChannelID("channel/a")), carried, []ir.MessageID{"message/b"})))
	assert.Empty(t, validated(t, replyBindingDoc(nil, carried, []ir.MessageID{"message/b"})),
		"a reply with a dynamic address declares no channel to be a subset of")
}

// replyOnItsOwnChannelDoc returns the shape a request-reply pair normally
// takes: the operation binds channel/a carrying message/a, and answers on
// channel/reply carrying message/reply. The two message sets are disjoint, so
// which channel the reply is judged against is observable.
func replyOnItsOwnChannelDoc(replyUsed []ir.MessageID) *ir.Document {
	doc := messageBindingDoc("channel/a", []ir.MessageID{"message/a"}, []ir.MessageID{"message/a"})
	doc.Messages["message/reply"] = ir.Message{ID: "message/reply", Name: ir.Naming{Source: "reply"}}
	doc.Channels["channel/reply"] = ir.Channel{ID: "channel/reply", Messages: []ir.MessageID{"message/reply"}}
	firstOperation(doc).Bindings.Message.Reply = &ir.Reply{Channel: new(ir.ChannelID("channel/reply")), Messages: replyUsed}
	return doc
}

// TestValidate_ReplyIsHeldToItsOwnChannel pins which channel the reply half
// reads, which a reply sharing the operation's channel cannot: with one channel
// both spellings agree, so a check that reused the operation's channel passes
// such a case and still reports the wrong set on every real request-reply pair.
//
// The illegal half is the one that separates them. message/a is carried by the
// operation's channel and not by the reply's, so reading the wrong channel
// reports nothing at all here.
func TestValidate_ReplyIsHeldToItsOwnChannel(t *testing.T) {
	t.Parallel()
	assert.Empty(t, validated(t, replyOnItsOwnChannelDoc([]ir.MessageID{"message/reply"})),
		"the reply channel carries message/reply, so the reply names nothing it forbids")

	message := messageForCode(t, validated(t, replyOnItsOwnChannelDoc([]ir.MessageID{"message/a"})),
		"pass/message-not-in-channel")
	assert.Contains(t, message, "message/a")
	assert.Contains(t, message, "channel/reply",
		"judged against the channel the reply travels on, not the one the operation binds")
}
