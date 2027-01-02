// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package load

import (
	"context"
	"iter"

	soa "github.com/speakeasy-api/openapi/openapi"

	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
)

// walk is the parser library's walk of start, stopped once ctx is done. The
// library's walk reads no context (docs/parser-library.md#context-unread), so
// every walk of a model the load phase makes goes through this one, asking ctx
// before each item. A phase whose walk was cut short is never built on: the
// next phase is refused before it starts (Options.enter). A media type
// reference, which the library's walk does not know, is walked by
// mediaTypeWalk.
func walk[T any](ctx context.Context, start *T) iter.Seq[soa.WalkItem] {
	if model, ok := any(start).(*refmodel.ReferencedMediaType); ok {
		return mediaTypeWalk(ctx, model)
	}
	return func(yield func(soa.WalkItem) bool) {
		for item := range soa.Walk(ctx, start) {
			if ctx.Err() != nil || !yield(item) {
				return
			}
		}
	}
}
