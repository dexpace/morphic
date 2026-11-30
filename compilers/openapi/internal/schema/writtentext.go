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
// at both, each read in its own document: the two read schemas alike
// (specrules.SchemaRules.ReadsAlike), and each reference text writes, which a
// relative URI resolves against the base it is read against, lands on one
// target from both (referencesLandAlike), as it does under one base.
func readAlikeAt(loweringContext lowering.Ctx, a, b reftable.DocumentPointer, text ir.RawValue) bool {
	if !loweringContext.Rules().At(a).ReadsAlike(loweringContext.Rules().At(b)) {
		return false
	}
	if !annotation.WritesReference(text) {
		return true
	}
	base, known := loweringContext.Bindings().Table().Base(a)
	other, knownB := loweringContext.Bindings().Table().Base(b)
	if known && knownB && base == other {
		return true
	}
	return referencesLandAlike(loweringContext, a, b, text)
}

// referencesLandAlike reports whether each reference text writes, read where a
// and where b write it, resolves to one target from both, as the reference
// table resolved the one written at each (reftable.ReferenceTargetTable.Entry).
// A reference the table holds no resolved entry for at either, as one written
// as data, and text whose references cannot all be read, land nowhere it can
// compare.
func referencesLandAlike(loweringContext lowering.Ctx, a, b reftable.DocumentPointer, text ir.RawValue) bool {
	sites, read := annotation.ReferenceSites(text)
	table := loweringContext.Bindings().Table()
	for _, site := range sites {
		atA, heldA := table.Entry(reftable.DocumentPointer{Doc: a.Doc, Pointer: a.Pointer + site})
		atB, heldB := table.Entry(reftable.DocumentPointer{Doc: b.Doc, Pointer: b.Pointer + site})
		if !heldA || !heldB || atA.Hop.Status != reftable.Resolved || atB.Hop.Status != reftable.Resolved ||
			atA.Keyword != atB.Keyword || atA.Hop.Target != atB.Hop.Target {
			return false
		}
	}
	return read
}

// textOf keys what writtenText rendered of one schema.
type textOf struct {
	schema *statement.Statement
}

// writtenText renders js, nil where it cannot be rendered. Every position
// restating a shared schema asks, so it is rendered once a run.
func writtenText(loweringContext lowering.Ctx, js *statement.Statement) ir.RawValue {
	return lowering.ReadOncePerRun(loweringContext, textOf{js}, func() ir.RawValue {
		raw, err := annotation.RawFromNode(js.Node)
		if err != nil {
			return nil
		}
		return raw
	})
}
