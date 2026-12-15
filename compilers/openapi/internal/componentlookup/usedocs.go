// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package componentlookup

import (
	"slices"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable/typed"
	"github.com/dexpace/morphic/ir"
)

// UseDocs folds the summary and description written beside each `$ref` of ref's
// chain over docs, the declaration's, from it outward, field by field, so the
// use site's own take precedence, an alias's over what it names, and a field a
// hop omits, or writes empty or null, leaves the one beneath in place (GitHub
// #610). Each is read off the mapping writing the $ref, as the model reads it,
// a `<<` included. OpenAPI gives such a sibling "no effect" where the object
// allows none, but the IR has a docs field at each position this serves
// (docs/compilers/openapi.md#reference-object-siblings).
func UseDocs[T, S any, R interface {
	*S
	Referenced[T]
}](bindings *typed.Bindings, ref R, docs ir.Docs) ir.Docs {
	if _, ok := bindings.Reference(ref); !ok {
		return docs
	}
	hops := Hops[T, S](bindings, ref)
	written := append(make([]*yaml.Node, 0, 1+len(hops)), writtenAs(ref))
	for _, hop := range hops {
		written = append(written, writtenAs(hop.Ref))
	}
	for _, node := range slices.Backward(written) {
		if summary, ok := docText(node, "summary"); ok {
			docs.Summary = summary
		}
		if description, ok := docText(node, "description"); ok {
			docs.Description = description
		}
	}
	return docs
}

// writtenAs returns the mapping the wrapper model was read from, which its
// core holds, or nil for one with none.
func writtenAs(model any) *yaml.Node {
	holder, ok := model.(interface{ GetCoreAny() any })
	if !ok {
		return nil
	}
	core, ok := holder.GetCoreAny().(interface{ GetRootNode() *yaml.Node })
	if !ok {
		return nil
	}
	return core.GetRootNode()
}

// docText returns the text the mapping node writes under key, and false where
// it writes none: no such key, or a value that is null, empty or no scalar.
func docText(node *yaml.Node, key string) (string, bool) {
	child := nodeview.Deref(nodeview.Child(node, key))
	if child == nil || child.Kind != yaml.ScalarNode || child.Value == "" || child.ShortTag() == "!!null" {
		return "", false
	}
	return child.Value, true
}
