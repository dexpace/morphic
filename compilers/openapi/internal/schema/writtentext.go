// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"bytes"

	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// sameText reports whether a and b write the same JSON and say one thing by
// it, each read in its own document (sameMeaning.text), so copies in two
// documents differ where a reference they write lands apart. A schema placed
// nowhere, a nil one among them, is written alike with none.
func sameText(loweringContext schemactx.Context, a, b *schemaast.NormalizedSchema) bool {
	at, placed := siteOf(a.Schema)
	bt, placedB := siteOf(b.Schema)
	if !placed || !placedB {
		return false
	}
	text := writtenText(loweringContext, a)
	if text == nil || !bytes.Equal(text, writtenText(loweringContext, b)) {
		return false
	}
	// The texts are remembered, so comparing them first leaves a base, which
	// walks the document, to the rare pair written alike.
	return newSameMeaning(loweringContext, noneLowered()).text(at, bt, text)
}

// textOf keys what writtenText rendered of one schema.
type textOf struct {
	schema *schemaast.NormalizedSchema
}

// writtenText renders schemaStatement, nil where it cannot be rendered. Every
// position restating a shared schema asks, so it is rendered once a run.
func writtenText(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) ir.RawValue {
	return schemactx.Memoize(loweringContext, textOf{schemaStatement}, func() ir.RawValue {
		raw, err := unmodeled.RawFromNode(schemaStatement.Node)
		if err != nil {
			return nil
		}
		return raw
	})
}
