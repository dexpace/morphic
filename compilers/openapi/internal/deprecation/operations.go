// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package deprecation

import (
	"github.com/dexpace/morphic/compilers/openapi/internal/irindex"
	"github.com/dexpace/morphic/ir"
)

// service fills the replacements of every operation of the document, of its
// parameters, and of the headers its responses and its bodies' encodings
// declare.
func (r *resolver) service() []ir.Diagnostic {
	operations := r.w.Operations
	byName := map[string][]ir.OperationID{}
	for _, operation := range operations {
		if name := operation.Name.Source; name != "" {
			byName[name] = append(byName[name], operation.ID)
		}
	}
	operation := func(name string) (ir.EntityRef, int) {
		found := byName[name]
		if len(found) != 1 {
			return ir.EntityRef{}, len(found)
		}
		return ir.EntityRef{Operation: found[0]}, 1
	}
	var diags []ir.Diagnostic
	for _, irOperation := range operations {
		diags = append(diags, r.fill(irOperation.Unmodeled, irOperation.Deprecation, &irOperation.Provenance, ir.EntityRef{Operation: irOperation.ID},
			"operation", operation)...)
		diags = append(diags, r.params(irOperation)...)
		headers := irindex.PartHeaders(irOperation.Request)
		for _, response := range irindex.Responses(irOperation) {
			headers = append(append(headers, response.Headers), irindex.PartHeaders(response.Payload)...)
		}
		for _, hs := range headers {
			diags = append(diags, r.headers(hs)...)
		}
	}
	return diags
}

// params fills each parameter's replacements, among operation's parameters.
func (r *resolver) params(operation *ir.Operation) []ir.Diagnostic {
	param := r.paramFinder(operation)
	diags := make([]ir.Diagnostic, 0, len(operation.Params))
	for i := range operation.Params {
		parameter := &operation.Params[i]
		diags = append(diags, r.fill(parameter.Unmodeled, parameter.Deprecation, &parameter.Provenance, ir.EntityRef{Param: parameter.ID}, "parameter", param)...)
	}
	return diags
}

// paramFinder returns what finds a parameter of operation by name, as a link's
// key names one (irindex.ParamIndex.Named).
func (r *resolver) paramFinder(operation *ir.Operation) func(string) (ir.EntityRef, int) {
	return func(name string) (ir.EntityRef, int) {
		id, matched := r.w.Params(operation).Named(name)
		return ir.EntityRef{Param: id}, matched
	}
}
