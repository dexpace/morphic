// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes

import (
	"strconv"

	"github.com/dexpace/morphic/ir"
)

// headers reads the headers of each response and error case as a scope of its
// own: those of a service's common errors, placed at the service, and those of
// an operation's responses, its default and its errors, placed at the
// operation. A target renders the headers of one response alike into one
// namespace, and no two responses share one. A part's headers wait for the way
// they are written (GitHub #1786). Operations past ir.ForEachOperation's bounds
// go unread, which validate reports as ir/walk-truncated.
func (c *nameCheck) headers(doc *ir.Document) {
	for _, svc := range doc.Services {
		for j := range svc.CommonErrors {
			errorCase := &svc.CommonErrors[j]
			c.headerScope("service", string(svc.ID), errorCase.Headers, func() string { return "common error " + nameLabel(errorCase.Name) })
		}
	}
	ir.ForEachOperation(doc, func(operation ir.Operation) {
		id := string(operation.ID)
		for i := range operation.Responses {
			resp := &operation.Responses[i]
			c.headerScope("operation", id, resp.Headers, func() string { return "response " + nameLabel(resp.Name) })
		}
		if operation.Default != nil {
			c.headerScope("operation", id, operation.Default.Headers, func() string { return "the default response" })
		}
		for i := range operation.Errors {
			errorCase := &operation.Errors[i]
			c.headerScope("operation", id, errorCase.Headers, func() string { return "error " + nameLabel(errorCase.Name) })
		}
	})
}

// headerScope reads headers, those of the part of in's id that of spells, as
// one scope. A header is named by its index, as a property is, beside its
// quoted spelling. of is called only for a finding.
func (c *nameCheck) headerScope(in, id string, headers []ir.Header, of func() string) {
	if c.reader.readScope(byWords, len(headers), func(i int) ir.Naming { return headers[i].Name }) {
		c.reader.report(scope{in: in, id: id, of: of(), one: "header", many: "headers"})
	}
}

// nameLabel quotes the first of naming's source, canonical and hint spellings
// that is set, and the empty string where none is.
func nameLabel(naming ir.Naming) string {
	for _, spelling := range []string{naming.Source, naming.Canonical, naming.Hint} {
		if spelling != "" {
			return strconv.Quote(spelling)
		}
	}
	return `""`
}
