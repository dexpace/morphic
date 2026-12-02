// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"fmt"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/scratchstate"
)

// checkMessageBindings reports operations whose message binding uses a message
// the channel it binds does not carry.
//
// Channel.Messages is the channel's contract, which messages may travel on it
// (docs/ir/messaging.md), and an operation names the subset it uses. A binding
// naming one outside that set is a well-formed reference, so the reference walk
// has nothing to say, while an emitter generates a publisher for a message the
// channel forbids. The code keeps the pass/ namespace: this is a containment
// judgement the pass owns outright, not a broken reference.
//
// It inherits ir.ForEachOperation's bounds, whose stop Validate reports.
func checkMessageBindings(doc *ir.Document) []ir.Diagnostic {
	var diags []ir.Diagnostic
	var carried scratchstate.Map[ir.MessageID, bool]
	ir.ForEachOperation(doc, func(operation ir.Operation) {
		diags = append(diags, checkBoundMessages(doc, operation, &carried)...)
	})
	return diags
}

// checkBoundMessages holds every message set a binding names to the message set
// of the channel that set travels on. A binding names two: its own Messages, on
// Channel, and a reply's, on the reply channel. Both are the same containment
// claim — a reply payload the reply channel does not carry is as unroutable as a
// request the operation's channel does not — so neither is checked alone.
//
// A reply with no channel of its own is left alone: its address is dynamic, so
// there is no declared message set to hold it to (docs/ir/messaging.md). Each
// channel's messages are read through carried.
func checkBoundMessages(doc *ir.Document, operation ir.Operation, carried *scratchstate.Map[ir.MessageID, bool]) []ir.Diagnostic {
	message := operation.Bindings.Message
	if message == nil {
		return nil
	}
	diags := appendUncarriedMessageDiags(nil, doc, message.Channel, message.Messages, messagesAt{operation.ID, "messages"}, carried)
	if message.Reply == nil || message.Reply.Channel == nil {
		return diags
	}
	return appendUncarriedMessageDiags(diags, doc, *message.Reply.Channel, message.Reply.Messages,
		messagesAt{operation.ID, "reply/messages"}, carried)
}

// messagesAt is where a binding's message list sits: the operation, and the
// list's field below its message binding. It is spelled only for a diagnostic.
type messagesAt struct {
	operation ir.OperationID
	field     string
}

// appendUncarriedMessageDiags appends to dst a diagnostic per message in used
// that channel does not carry, in declaration order; at is where used sits, and
// carried what the channel's messages are read through.
//
// A channel that resolves nowhere is left alone: there is no set to compare
// against. One that names no declared channel is ir/dangling-channel-ref
// already (checkDanglingRefs), so a second diagnostic here would restate a
// defect rather than add a claim. An empty channel or message names none at
// all, which checkEmptyRefs reports.
func appendUncarriedMessageDiags(dst []ir.Diagnostic, doc *ir.Document,
	channel ir.ChannelID, used []ir.MessageID, at messagesAt, carried *scratchstate.Map[ir.MessageID, bool]) []ir.Diagnostic {
	ch, declared := doc.Channels[channel]
	if !declared {
		return dst
	}
	carries := carried.Emptied()
	for _, id := range ch.Messages {
		carries[id] = true
	}
	for i, id := range used {
		if id == "" || carries[id] {
			continue
		}
		site := fmt.Sprintf("%s/bindings/message/%s/%d", at.operation, at.field, i)
		dst = append(dst, diag(ir.SeverityError, "pass/message-not-in-channel",
			fmt.Sprintf("message %q at %s is not carried by channel %q", id, site, channel), site))
	}
	return dst
}
