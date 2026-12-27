// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/promotion"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// KeepDiscriminatorsWithin keeps whole each discriminator written at at or
// beneath it, which a keeping storing the value at at verbatim on unmodeled
// keeps with it. One no model holds is read as the binding reads it
// (schemaast.WrittenDiscriminator).
func KeepDiscriminatorsWithin(loweringContext schemactx.Context, keptMap *ir.Unmodeled, at jsontext.Pointer) []ir.Diagnostic {
	found := discriminatorsWithin(loweringContext, at)
	diags := make([]ir.Diagnostic, 0, len(found))
	for _, written := range found {
		diags = append(diags, keepWritten(loweringContext, keptMap, written)...)
	}
	return diags
}

// discriminatorsWithin returns each discriminator object the walks met written
// at at, or beneath it, in loweringContext's document
// (reftable.Discriminators.Within).
func discriminatorsWithin(loweringContext schemactx.Context, at jsontext.Pointer) reftable.Discriminators {
	position := loweringContext.DocPointer(at)
	return loweringContext.Bindings().Table().Document(position.Doc).Discriminators.Within(position.Pointer)
}

// keepWritten keeps written whole, read as the schema holding it reads it, or,
// where no model holds that schema, as the binding reads it.
func keepWritten(loweringContext schemactx.Context, keptMap *ir.Unmodeled, written reftable.Discriminator) []ir.Diagnostic {
	schemaAt := reftable.DocumentPointer{Doc: written.At.Doc, Pointer: written.At.Pointer.Parent()}
	discriminator := loweringContext.Statements().At(schemaAt).Discriminator()
	if discriminator == nil {
		discriminator = schemaast.WrittenDiscriminator(written.Node, written.At)
	}
	return keepDiscriminator(loweringContext, keptMap, discriminator, schemaAt.Pointer)
}

// keepNodeDiscriminators keeps whole each discriminator unmodeled, the entries
// a node settled on, keeps under an entry of its own: an entry holding it whole
// holds its extensions, so none takes an entry of its own beside it.
func keepNodeDiscriminators(loweringContext schemactx.Context, keptMap *ir.Unmodeled) []ir.Diagnostic {
	source := loweringContext.Place().At("").Source
	var positions []jsontext.Pointer
	for _, entry := range *keptMap {
		if entry.Provenance.Source == source && strings.HasSuffix(string(entry.Provenance.Pointer), "/discriminator") {
			positions = append(positions, entry.Provenance.Pointer)
		}
	}
	slices.Sort(positions)
	var diags []ir.Diagnostic
	for _, pointer := range slices.Compact(positions) {
		for _, written := range discriminatorsWithin(loweringContext, pointer) {
			if written.At.Pointer == pointer {
				diags = append(diags, keepWritten(loweringContext, keptMap, written)...)
			}
		}
	}
	return diags
}

// keepDiscriminator keeps whole discriminator, the one the schema written at
// pointer writes, which its caller keeps verbatim on unmodeled: unmodeled drops
// the entries written within it, and each mapping value and the defaultMapping
// is read as the reference it is (docs/compilers/openapi.md#discriminator). It
// promises nothing itself (promiseKeptTargets), so a settlement may call it.
func keepDiscriminator(loweringContext schemactx.Context, keptMap *ir.Unmodeled, discriminator *schemaast.Discriminator, pointer jsontext.Pointer) []ir.Diagnostic {
	if discriminator == nil {
		return nil
	}
	at := jsonpointer.Append(pointer, "discriminator")
	if keptMap != nil {
		promotion.DropContainedWithin(loweringContext.Promoter(), keptMap, loweringContext.Place().At(at))
	}
	var diags []ir.Diagnostic
	mapping := make(map[string]ir.TypeID, len(discriminator.Mapping))
	for _, entry := range discriminator.Mapping {
		id, ok, entryDiags := keptRoute(loweringContext, discriminator, entry.Target,
			"discriminator mapping "+strconv.Quote(entry.Value), jsonpointer.Append(at, "mapping", entry.Value))
		diags = append(diags, entryDiags...)
		if ok {
			mapping[entry.Value] = id
		}
	}
	var defaultTarget ir.TypeID
	if discriminator.DefaultMapping != "" {
		id, ok, defaultDiags := keptRoute(loweringContext, discriminator, discriminator.DefaultMapping,
			"discriminator defaultMapping", jsonpointer.Append(at, "defaultMapping"))
		diags = append(diags, defaultDiags...)
		if ok {
			defaultTarget = id
		}
	}
	recordKeptDiscriminatorRoutes(loweringContext, at, discriminator, mapping, defaultTarget)
	return diags
}

// keptRoute returns the type value, of the kept discriminator, routes to, as a
// model's routes (hierarchyRoute), and queues its chain's end to be promised a
// node (promiseKeptTargets). A broken chain routes nowhere, its end promised
// all the same.
func keptRoute(loweringContext schemactx.Context, discriminator *schemaast.Discriminator, value, subject string, at jsontext.Pointer,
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

// valueNamingNothing is the report of value, of discriminator, naming no
// schema, worded alike by a node's reader and a kept one's: an entry both read
// is one reference, which the compile reports once.
func valueNamingNothing(loweringContext schemactx.Context, discriminator *schemaast.Discriminator, value, subject string, at jsontext.Pointer) []ir.Diagnostic {
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityError, diag.UnresolvedRef, at,
		"%s references unresolved schema %q%s", subject, value, mappingWhy(loweringContext, discriminator, value))}
}

// promiseKeptTargets promises a node at each position a kept discriminator's
// value led to since it last ran, as a $ref's target is promised (resolveAt).
// One a settlement queues once the registry is fulfilled is promised by no
// one: the node holding the discriminator promised it as it lowered.
func promiseKeptTargets(loweringContext schemactx.Context, types *compilerkit.TypeInterner, trackers *runTrackers) {
	targets := trackers.keptTargets
	trackers.keptTargets = nil
	for _, target := range targets {
		resolveAt(loweringContext, types, target.at, target.decl)
	}
}

// keepValidationOnlyDiscriminators keeps whole each discriminator within the
// keywords the validation-only entries of kept hold, an entry combining several
// being kept at the schema writing them. Its reports are of the discriminator,
// not of the entry's keeping, so they pair with no key.
func keepValidationOnlyDiscriminators(loweringContext schemactx.Context, kept ir.Unmodeled) unmodeled.KeptReports {
	var keys []string
	for key, entry := range kept {
		if entry.Reason == ir.ReasonValidationOnly {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	var reports unmodeled.KeptReports
	for _, key := range keys {
		entry := kept[key]
		keywords := unmodeled.ValidationOnlyKeywordsOf(key)
		if len(keywords) <= 1 {
			reports = append(reports, unmodeled.ReportsOf("", KeepDiscriminatorsWithin(loweringContext, nil, entry.Provenance.Pointer)...)...)
			continue
		}
		for _, keyword := range keywords {
			reports = append(reports, unmodeled.ReportsOf("", KeepDiscriminatorsWithin(loweringContext, nil, jsonpointer.Append(entry.Provenance.Pointer, keyword))...)...)
		}
	}
	return reports
}
