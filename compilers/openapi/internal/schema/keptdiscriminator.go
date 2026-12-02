// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// KeepDiscriminatorWhole keeps whole the discriminator schema, written at
// pointer, writes, which its caller keeps verbatim, on unmodeled where that is
// the node or carrier holding it: unmodeled keeps none of the entries written
// within it that a kept entry holds, and each mapping value and the
// defaultMapping is read as the reference it is
// (docs/compilers/openapi.md#discriminator), the type it names promised a node
// and recorded on the kept entry, a value naming no schema reported at its entry.
// It promises nothing itself (promiseKeptTargets), so a settlement may call it.
func KeepDiscriminatorWhole(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic {
	return keepDiscriminator(loweringContext, unmodeled, schema.Discriminator(), pointer)
}

// KeepDiscriminatorsWithin keeps whole, as KeepDiscriminatorWhole does, each
// discriminator the grammar reads written at at, or beneath it, in
// loweringContext's document (discriminatorsWithin): what a keeper keeping the
// value written at at verbatim, on unmodeled, keeps with it. One no model
// holds, beneath a field whose content none holds, is read as the binding
// reads it (statement.WrittenDiscriminator).
func KeepDiscriminatorsWithin(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, at jsontext.Pointer) []ir.Diagnostic {
	found := discriminatorsWithin(loweringContext, at)
	diags := make([]ir.Diagnostic, 0, len(found))
	for _, written := range found {
		diags = append(diags, keepWritten(loweringContext, unmodeled, written)...)
	}
	return diags
}

// discriminatorsWithin returns each discriminator object the walks met written
// at at, or beneath it, in loweringContext's document
// (reftable.Discriminators.Within).
func discriminatorsWithin(loweringContext lowering.Ctx, at jsontext.Pointer) reftable.Discriminators {
	position := loweringContext.Position(at)
	return loweringContext.Bindings().Table().Document(position.Doc).Discriminators.Within(position.Pointer)
}

// keepWritten keeps written whole, read as the schema holding it reads it, or,
// where no model holds that schema, as the binding reads it.
func keepWritten(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, written reftable.Discriminator) []ir.Diagnostic {
	schemaAt := reftable.DocumentPointer{Doc: written.At.Doc, Pointer: written.At.Pointer.Parent()}
	if held := loweringContext.Statements().At(schemaAt); held.Discriminator() != nil {
		return KeepDiscriminatorWhole(loweringContext, unmodeled, held.Schema, schemaAt.Pointer)
	}
	return keepDiscriminator(loweringContext, unmodeled, statement.WrittenDiscriminator(written.Node, written.At), schemaAt.Pointer)
}

// keepNodeDiscriminators keeps whole each discriminator unmodeled, the entries
// a node settled on, keeps under an entry of its own, at the discriminator's
// position, the node's own or an allOf entry's: an entry holding it whole holds
// its extensions, so none takes an entry of its own beside it.
func keepNodeDiscriminators(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled) []ir.Diagnostic {
	source := loweringContext.Place().At("").Source
	var positions []jsontext.Pointer
	for _, entry := range *unmodeled {
		if entry.Provenance.Source == source && strings.HasSuffix(string(entry.Provenance.Pointer), "/discriminator") {
			positions = append(positions, entry.Provenance.Pointer)
		}
	}
	slices.Sort(positions)
	var diags []ir.Diagnostic
	for _, pointer := range slices.Compact(positions) {
		for _, written := range discriminatorsWithin(loweringContext, pointer) {
			if written.At.Pointer == pointer {
				diags = append(diags, keepWritten(loweringContext, unmodeled, written)...)
			}
		}
	}
	return diags
}

// keepDiscriminator is KeepDiscriminatorWhole for discriminator, the one the
// schema written at pointer writes, nil for none, which keeps nothing.
func keepDiscriminator(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, discriminator *statement.Discriminator, pointer jsontext.Pointer) []ir.Diagnostic {
	if discriminator == nil {
		return nil
	}
	at := pointer + ids.Ptr("discriminator")
	if unmodeled != nil {
		promotion.DropContainedWithin(loweringContext.Promoter(), unmodeled, loweringContext.Place().At(at))
	}
	var diags []ir.Diagnostic
	mapping := make(map[string]ir.TypeID, len(discriminator.Mapping))
	for _, entry := range discriminator.Mapping {
		id, ok, entryDiags := keptRoute(loweringContext, discriminator, entry.Target,
			"discriminator mapping "+strconv.Quote(entry.Value), at+ids.Ptr("mapping", entry.Value))
		diags = append(diags, entryDiags...)
		if ok {
			mapping[entry.Value] = id
		}
	}
	var def ir.TypeID
	if discriminator.DefaultMapping != "" {
		id, ok, defaultDiags := keptRoute(loweringContext, discriminator, discriminator.DefaultMapping,
			"discriminator defaultMapping", at+ids.Ptr("defaultMapping"))
		diags = append(diags, defaultDiags...)
		if ok {
			def = id
		}
	}
	recordKeptDiscriminatorRoutes(loweringContext, at, discriminator, mapping, def)
	return diags
}

// keptRoute returns the type value, a value of the kept discriminator written
// as subject at at, routes to, as a model's routes (hierarchyRoute): the one
// declared where its chain ends, which it queues to be promised a node
// (promiseKeptTargets). A broken chain routes nowhere, its end promised all
// the same and recorded as discarded; a value naming no schema is reported
// (valueNamingNothing).
func keptRoute(loweringContext lowering.Ctx, discriminator *statement.Discriminator, value, subject string, at jsontext.Pointer,
) (ir.TypeID, bool, []ir.Diagnostic) {
	chain, ok := chainOf(loweringContext, discriminator, value)
	if !ok {
		return "", false, valueNamingNothing(loweringContext, discriminator, value, subject, at)
	}
	end := chain.end()
	trackers := runTrackersOf(loweringContext)
	trackers.keptTargets = append(trackers.keptTargets, end)
	if chain.broken {
		recordDiscarded(loweringContext, end.id)
		return "", false, nil
	}
	return end.id, true, nil
}

// valueNamingNothing is the report of value, a value of discriminator written
// as subject at at, naming no schema, worded alike by every reader of one, a
// node's and a keeper's: an entry two of them read is one reference, which the
// compile reports once.
func valueNamingNothing(loweringContext lowering.Ctx, discriminator *statement.Discriminator, value, subject string, at jsontext.Pointer) []ir.Diagnostic {
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityError, diag.UnresolvedRef, at,
		"%s references unresolved schema %q%s", subject, value, mappingWhy(loweringContext, discriminator, value))}
}

// promiseKeptTargets promises a node at each position a kept discriminator's
// value led to since it last ran (keptRoute), as a $ref's target is promised
// (resolveAt): once every lowering has returned, and after each node a promise
// builds, as ReserveNodesAtReferenceTargets reserves a kept $ref's. One queued
// once the registry is fulfilled, by a settlement, is promised by no one: the
// node holding the discriminator promised it as it lowered.
func promiseKeptTargets(loweringContext lowering.Ctx, types *compile.Types, trackers *runTrackers) {
	targets := trackers.keptTargets
	trackers.keptTargets = nil
	for _, target := range targets {
		resolveAt(loweringContext, types, target.at, target.decl)
	}
}

// keepValidationOnlyDiscriminators keeps whole each discriminator the
// validation-only entries of kept hold (KeepDiscriminatorsWithin): within the
// keyword an entry is kept at, or within each keyword an entry combining
// several, kept at the schema writing them, holds
// (annotation.ValidationOnlyKeywordsOf). Its reports are of the discriminator,
// no keeping of the entry, and paired with no key.
func keepValidationOnlyDiscriminators(loweringContext lowering.Ctx, kept ir.Unmodeled) annotation.KeptReports {
	var keys []string
	for key, entry := range kept {
		if entry.Reason == ir.ReasonValidationOnly {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	var reports annotation.KeptReports
	for _, key := range keys {
		entry := kept[key]
		keywords := annotation.ValidationOnlyKeywordsOf(key)
		if len(keywords) <= 1 {
			reports = append(reports, annotation.ReportsOf("", KeepDiscriminatorsWithin(loweringContext, nil, entry.Provenance.Pointer)...)...)
			continue
		}
		for _, keyword := range keywords {
			reports = append(reports, annotation.ReportsOf("", KeepDiscriminatorsWithin(loweringContext, nil, entry.Provenance.Pointer+ids.Ptr(keyword))...)...)
		}
	}
	return reports
}
