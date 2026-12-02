// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"bytes"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// sameText reports whether a and b write the same JSON and say one thing by
// it, each read in its own document (readAlikeAt): two copies in two
// documents restate each other where they read alike, and not where a
// reference they write lands apart. A schema placed nowhere, a nil one among
// them, is written alike with none.
func sameText(loweringContext lowering.Ctx, a, b *statement.Statement) bool {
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
	return readAlikeAt(loweringContext, at, bt, text)
}

// readAlikeAt reports whether text, written alike at a and at b, says the same
// at both, each read in its own document (sameMeaning.text), before any node is
// lowered: each reference it writes names one schema from both.
func readAlikeAt(loweringContext lowering.Ctx, a, b reftable.DocumentPointer, text ir.RawValue) bool {
	return newSameMeaning(loweringContext, noneLowered()).text(a, b, text)
}

// textOf keys what writtenText rendered of one schema.
type textOf struct {
	schema *statement.Statement
}

// writtenText renders schemaStatement, nil where it cannot be rendered. Every
// position restating a shared schema asks, so it is rendered once a run.
func writtenText(loweringContext lowering.Ctx, schemaStatement *statement.Statement) ir.RawValue {
	return lowering.ReadOncePerRun(loweringContext, textOf{schemaStatement}, func() ir.RawValue {
		raw, err := annotation.RawFromNode(schemaStatement.Node)
		if err != nil {
			return nil
		}
		return raw
	})
}
