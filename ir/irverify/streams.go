// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package irverify

import (
	"reflect"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

var contentType = reflect.TypeFor[ir.Content]()

// checkContentStreams asserts that the contents that stream and an operation's
// summary of them agree (docs/ir/payloads.md#a-content-that-streams): a content
// declaring an Item streams (ir/content-item-without-stream), and one that
// streams in a request or a success response has its side's StreamDetail
// (ir/content-stream-without-detail). The converse is not held, as a side may
// stream with no content, its input folded into its parameters, and nor is an
// error's or the default's content, which no StreamDetail summarizes.
func checkContentStreams(*ir.Document) walkCheck {
	var vs []Violation
	return walkCheck{
		visit: func(value reflect.Value, at ir.WalkPath) bool {
			switch value.Type() {
			case operationType:
				if operation, ok := reflect.TypeAssert[ir.Operation](value); ok {
					vs = appendUnsummarizedStreams(vs, &operation, at)
				}
				return true
			case contentType:
				if content, ok := reflect.TypeAssert[ir.Content](value); ok && content.Item != nil && content.Stream == nil {
					vs = append(vs, Violation{
						Code:    "ir/content-item-without-stream",
						Message: "content declares a stream item and is not marked as streaming",
						Path:    at.String() + ".Stream",
					})
				}
				return false
			default:
				return contentHolders[value.Type()]
			}
		},
		report: reporting(&vs),
	}
}

// appendUnsummarizedStreams reports each content of operation, the operation at
// at, that streams in its request or a success response while that side carries
// no StreamDetail.
func appendUnsummarizedStreams(vs []Violation, operation *ir.Operation, at ir.WalkPath) []Violation {
	if operation.RequestStream == nil && operation.Request != nil {
		vs = appendUnsummarized(vs, operation.Request.Contents, at, ".Request", "request")
	}
	if operation.ResponseStream != nil {
		return vs
	}
	for i := range operation.Responses {
		if payload := operation.Responses[i].Payload; payload != nil {
			vs = appendUnsummarized(vs, payload.Contents, at, ".Responses["+strconv.Itoa(i)+"].Payload", "response")
		}
	}
	return vs
}

// appendUnsummarized reports each of contents, the payload at owner's path and
// then payload, that streams, on a side of the operation at owner that has no
// StreamDetail.
func appendUnsummarized(vs []Violation, contents []ir.Content, owner ir.WalkPath, payload, side string) []Violation {
	for i := range contents {
		if contents[i].Stream == nil {
			continue
		}
		vs = append(vs, Violation{
			Code:    "ir/content-stream-without-detail",
			Message: "a " + side + " content streams, and the operation carries no " + side + " stream",
			Path:    owner.String() + payload + ".Contents[" + strconv.Itoa(i) + "].Stream",
		})
	}
	return vs
}
