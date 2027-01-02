// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package servicectx

import (
	"encoding/json/jsontext"
	"strconv"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/ir"
)

// UnmodeledRefSiblings returns what the Reference Objects of ref's chain write beside their
// $ref that the use does not read, keyed "openapi:reference/<i>/<key>": i is 0
// for the use written at usePtr, then counts the aliases the chain passes,
// nearest first. folds says the use folds summary and description into docs.
func UnmodeledRefSiblings[T, S any, R chainable[T, S]](serviceContext Context, ref R, usePtr jsontext.Pointer, folds bool) (ir.Unmodeled, []ir.Diagnostic) {
	if _, isRef := serviceContext.Bindings().Reference(ref); !isRef {
		return nil, nil // an inline entry writes no $ref to sit beside
	}
	var out ir.Unmodeled
	diags := keepRefSiblings(&out, serviceContext, writtenRoot(ref.GetCoreAny()), usePtr, 0, folds)
	for i, hop := range refmodel.Hops[T, S](serviceContext.Bindings(), ref) {
		in, _ := InDocument(serviceContext, hop.At.Doc)
		diags = append(diags, keepRefSiblings(&out, in, writtenRoot(hop.Ref.GetCoreAny()), hop.At.Pointer, i+1, folds)...)
	}
	return out, diags
}

// keepRefSiblings keeps on out every key the mapping node, written at at in
// serviceContext's document, writes beside its $ref, as the model reads the
// mapping, under openapi:reference/<i>/: summary and description only where the
// use does not fold them, as documentation with no home, each reported; any
// other as a key OpenAPI gives no effect, which the rule table reports.
func keepRefSiblings(out *ir.Unmodeled, serviceContext Context, node *yaml.Node, at jsontext.Pointer, i int, folds bool) []ir.Diagnostic {
	if !hasRefSiblings(yamltree.Deref(node)) {
		return nil
	}
	scope := "reference/" + strconv.Itoa(i)
	var diags []ir.Diagnostic
	for _, pair := range yamltree.Pairs(node) {
		docs := pair.Key == "summary" || pair.Key == "description"
		if pair.Key == "$ref" || (docs && folds) {
			continue
		}
		reason, keyAt := ir.ReasonOutOfScope, jsonpointer.Append(at, pair.Key)
		if docs {
			reason = ir.ReasonUnimplemented
		}
		kept, keptDiags := unmodeled.KeepNodeInto(out, unmodeled.EntryKey(scope, pair.Key), pair.Val, reason,
			serviceContext.Place().At(keyAt))
		diags = append(diags, keptDiags...)
		if kept && docs {
			diags = append(diags, serviceContext.DiagAt(ir.SeverityInfo, diag.UnmodeledConstruct, keyAt,
				"%s beside this $ref documents the use, which has no docs to hold it; kept verbatim under Unmodeled",
				pair.Key))
		}
	}
	return diags
}

// hasRefSiblings reports whether the mapping node writes a key other than $ref, a
// merge key among them, read off its own pairs: a bare reference, the common
// case, is answered without building a view.
func hasRefSiblings(node *yaml.Node) bool {
	if node == nil || node.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if keyNode := expanded(node.Content[i]); keyNode == nil || keyNode.Value != "$ref" {
			return true
		}
	}
	return false
}

// writtenRoot returns the node a model's core was read from, as the library's
// own GetRootNode reads it, and nil for a core holding none.
func writtenRoot(core any) *yaml.Node {
	if c, ok := core.(interface{ GetRootNode() *yaml.Node }); ok {
		return c.GetRootNode()
	}
	return nil
}
