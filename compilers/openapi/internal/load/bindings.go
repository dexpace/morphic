// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package load

import (
	"context"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"

	soa "github.com/speakeasy-api/openapi/openapi"
	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/budget"
	refscope "github.com/dexpace/morphic/compilers/openapi/internal/componentlookup"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable/typed"
	"github.com/dexpace/morphic/ir"
)

// bound is what binding the source's references found: the bindings the
// lowering reads, the objects built for the table's object landings, the
// schemas built for its landings, and every document a reference read beside
// the source.
type bound struct {
	bindings *typed.Bindings
	objects  []builtObject
	built    []typed.Built
	faults   mediaFaults
	others   Others
}

// bindTable resolves every $ref of the source in the compiler
// (internal/reftable), never through the parser's resolver, which overflows the
// stack on a cycle of schemas (docs/parser-library.md#schema-cycle-overflow)
// and reads a Reference Object otherwise than RFC 6901 and the model do, by
// declaration order (docs/parser-library.md#reference-object-cycle,
// docs/parser-library.md#trailing-empty-token,
// docs/parser-library.md#duplicate-key). doc is the source's model, reader
// reads other documents, or is nil, and dialectsValue reads each dialect's rows
// (dialectRuleOf).
func bindTable(ctx context.Context, doc *soa.OpenAPI, self sourceDocument, reader *external, refuse func(uri string) error,
	dialectsValue *dialects,
) *reftable.ReferenceTargetTable {
	opened := map[string]*yaml.Node{}
	cfg := reftable.Config{Self: self.path, Locate: self.locate, Map: self.mapTo, Refuse: refuse,
		Limit: budget.AtMost(reftable.MaxSteps),
		// Read off the model, as the lowering reads the names a mapping value
		// may spell (lowering.Ctx.DeclaresSchema), so the two cannot disagree.
		Components:      slices.Collect(doc.Components.GetSchemas().Keys()),
		SecuritySchemes: slices.Collect(doc.Components.GetSecuritySchemes().Keys()),
		Dialect: func(name, dialect string) reftable.DialectRule {
			_, _, rows := dialectsValue.of(declaredIn(doc, opened, self, name), dialect)
			return dialectRuleOf(rows.Schema, dialect)
		},
		KeysByURI: func(name string) bool {
			_, _, rows := dialectsValue.of(declaredIn(doc, opened, self, name), "")
			return rows.Security.NamesByURI()
		}}
	if reader != nil {
		cfg.Open = func(name, from string) (*yaml.Node, error) {
			tree, err := reader.document(ctx, name, from)
			if err == nil {
				opened[name] = tree
			}
			return tree, err
		}
	}
	return reftable.Bind(ctx, self.root, cfg)
}

// bindAll indexes the model's schemas and wrappers where table places them,
// then builds an object or a schema for each landing. doc is the source's
// model, and media yields the media types the parser does not model. It
// returns the context's error where a cancel cut any of that short, as what a
// cancel left unbuilt is reported by no one.
func bindAll(ctx context.Context, table *reftable.ReferenceTargetTable, doc *soa.OpenAPI, sibs *Siblings, media MediaTypes) (bound, error) {
	bd := typed.NewBuilder(table)
	faults := mediaFaults{}
	indexWalk(bd, walkSource(ctx, doc, *sibs, media), reftable.DocumentPointer{}, faults)
	objects := buildObjects(ctx, bd, table, media, faults, sibs)
	built := bd.Build(ctx)
	if err := ctx.Err(); err != nil {
		return bound{}, err
	}
	return bound{bindings: bd.Bindings(), objects: objects, built: built, faults: faults}, nil
}

// declaredIn returns the OpenAPI version the document named name declares: the
// source's, or that of one opened for a reference.
func declaredIn(doc *soa.OpenAPI, opened map[string]*yaml.Node, self sourceDocument, name string) string {
	if name != self.path {
		return declaredVersion(opened[name])
	}
	return doc.GetOpenAPI()
}

// indexWalk tells bd where each schema and reference-or-inline wrapper of
// items was read: at base, where the walk starts, followed by the item's
// location. It notes in faults where it meets each content entry the
// parser faulted building a reference from.
func indexWalk(bd *typed.Builder, items iter.Seq[soa.WalkItem], base reftable.DocumentPointer, faults mediaFaults) {
	// One matcher reads every item, at the location set before each: built for
	// each item, its closures were allocated for each.
	var at soa.Locations
	matcher := soa.Matcher{
		Schema: func(js *schemaRef) error { bd.Schema(js, typed.PositionOf(base, at)); return nil },
		Any: func(model any) error {
			kind, isObject := refKindOf(model)
			mediaFaultValue, isFault := model.(mediaFault)
			if !isObject && !isFault {
				return nil // an optimization: no position is spelled that nothing reads
			}
			position := typed.PositionOf(base, at)
			if isObject {
				bd.Object(model, kind, position)
			}
			if isFault {
				faults.note(position, mediaFaultValue)
			}
			return nil
		},
	}
	for item := range items {
		at = item.Location
		// Match returns only what its matcher does, and this one never fails.
		_ = item.Match(matcher)
	}
}

// mediaFaults is each content entry the parser faulted building a reference
// from, by the mapping it is written as, with the first position a walk met it
// at, where it is reported once.
type mediaFaults map[*yaml.Node]placedFault

// placedFault is a fault, and where it is reported.
type placedFault struct {
	at  reftable.DocumentPointer
	err error
}

// note records mediaFaultValue at at, unless a walk met its mapping before.
func (m mediaFaults) note(at reftable.DocumentPointer, mediaFaultValue mediaFault) {
	if _, met := m[mediaFaultValue.node]; !met {
		m[mediaFaultValue.node] = placedFault{at: at, err: mediaFaultValue.err}
	}
}

// diags reports each fault once, where it was first met, in order of position.
func (m mediaFaults) diags(sites places, table *reftable.ReferenceTargetTable) []ir.Diagnostic {
	order := reftable.PositionOrder(table)
	faults := slices.SortedFunc(maps.Values(m), func(placedFaultValue, otherPlacedFault placedFault) int {
		return order(placedFaultValue.at, otherPlacedFault.at)
	})
	diags := make([]ir.Diagnostic, 0, len(faults))
	for _, placedFault := range faults {
		diags = append(diags, diag.Newf(ir.SeverityError, diag.Validation, sites.position(placedFault.at),
			"this media type's $ref could not be read: %s", placedFault.err.Error()))
	}
	return diags
}

// locate is reftable.Config.Locate for the source: the document uri names when
// written in the one named base (componentlookup.Locate), named as bind names
// the source when it is the source. A URL keeps its URL here, as an identifier
// does: a caller's mapping is applied where the document is opened (mapTo).
func (s sourceDocument) locate(uri, base string) (string, bool) {
	named, ok := refscope.Locate(uri, base)
	if !ok {
		return "", false
	}
	return s.nameOf(named), true
}

// mapTo is reftable.Config.Map for the source: where the document a located
// name names is read, put where the caller mapped its URL (mapped) before
// anything judges or reads it, or name itself. A URL a mapping puts at no
// location is kept, and its read refused (external.unnamed).
func (s sourceDocument) mapTo(name string) string {
	if at, mapped, err := s.mapped(name); mapped && err == nil {
		return s.nameOf(at)
	}
	return name
}

// nameOf is the name reftable reads the document name names under: the source's
// path for the source, however it is spelled (refscope.Places.SameDocument),
// for a file the path where it lies, whether a path or a file URI names it
// (refscope.Places.FileOf), so a file is one document however a reference
// spells it, through a link to its directory included, and any other name
// itself.
func (s sourceDocument) nameOf(name string) string {
	if s.places.SameDocument(s.path, name) {
		return s.path
	}
	if path, ok := s.places.FileOf(name); ok {
		return path
	}
	return name
}

// bindingDiags reports what the table found: each $ref whose own hop fails, a
// Reference Object's and then a schema's, at the $ref, in whichever document,
// worded with the keyword it is written under (reftable.ReferenceSite.Keyword),
// so a chain failing past its first hop is reported once, where it fails; each
// loop of $refs once, where the table places it; and the budget or the merge
// bound, if either stopped the reading.
func bindingDiags(sites places, table *reftable.ReferenceTargetTable) []ir.Diagnostic {
	var diags []ir.Diagnostic
	for _, reference := range table.References() {
		// A requirement key that resolves to nothing is the security
		// lowering's to report (auth.Registry.Requirements).
		if reference.Hop.Status == reftable.Unresolved && !reference.IsSecurityRequirementKey {
			diags = append(diags, diag.Newf(ir.SeverityError, diag.UnresolvedRef, sites.position(reference.Site),
				"unresolved $ref %q: %s", reference.Hop.Ref, reference.Hop.Why()))
		}
	}
	for _, referenceSite := range table.ReferenceSites() {
		if referenceSite.Hop.Status == reftable.Unresolved {
			diags = append(diags, diag.Newf(ir.SeverityError, diag.UnresolvedRef, sites.position(referenceSite.Site),
				"unresolved %s %q: %s", referenceSite.Keyword, referenceSite.Hop.Ref, referenceSite.Hop.Why()))
		}
	}
	for _, loop := range table.Loops() {
		diags = append(diags, diag.Newf(ir.SeverityError, diag.CyclicRef, sites.position(loop.Site),
			"cyclic $ref: %s", loopAdvice(loop, spellLoop(loop, table))))
	}
	at := sites.position(reftable.DocumentPointer{})
	if table.Exhausted() {
		diags = append(diags, diag.Newf(ir.SeverityError, diag.BudgetExceeded, at,
			"resolving the $refs takes more than %d steps; the $refs past them are left unresolved",
			table.Limit().Cap()))
	}
	if table.Truncated() {
		diags = append(diags, diag.Newf(ir.SeverityWarning, diag.DegradedConstruct, at,
			"a mapping merges through `<<` deeper than %d levels, which resolving the $refs does not "+
				"expand; a $ref past that, or one that reads a key past it, is left unresolved, and where that "+
				"mapping is a schema, no $dynamicRef in its document is expanded", nodeview.MergeDepthLimit))
	}
	return diags
}

// loopAdvice says what is wrong with a loop of $refs whose members are named
// by members, and what to do.
func loopAdvice(loop reftable.Loop, members string) string {
	alone := len(loop.Members) == 1
	if loop.Kind == 0 {
		if alone {
			return members + " refers only to itself, by $ref or by an allOf of $refs alone, so it constrains " +
				"no value; give it a type, properties or another constraint"
		}
		return members + " refer only to each other, by $ref or by an allOf of $refs alone, so none of them " +
			"constrains a value; give one of them a type, properties or another constraint"
	}
	kind := loop.Kind.String()
	if alone {
		return members + ", a " + kind + ", refers only to itself by $ref, so it defines none; " +
			"give it a definition of its own"
	}
	return members + ", each a " + kind + ", refer only to each other by $ref, so none of them defines one; " +
		"give one of them a definition of its own"
}

// buildFailures reports each landing no schema could be built for, and each
// object landing no object could, at the least position whose chain reaches
// it, in whichever document, with why.
func buildFailures(sites places, built []typed.Built, objects []builtObject) []ir.Diagnostic {
	var diags []ir.Diagnostic
	for _, b := range built {
		if b.Err != nil && b.Landing.Reached {
			diags = append(diags, buildFailure(sites, b.Landing.At, b.Landing.Site, b.Landing.Name, "schema", b.Err))
		}
	}
	for _, builtObject := range objects {
		if builtObject.err != nil && builtObject.landing.Reached {
			diags = append(diags, buildFailure(sites, builtObject.landing.At, builtObject.landing.Site, builtObject.landing.Name,
				builtObject.landing.Kind.String(), builtObject.err))
		}
	}
	return diags
}

// buildFailure reports, at site, that no object of kind could be built at at,
// in the document named name, with why.
func buildFailure(sites places, at, site reftable.DocumentPointer, name, kind string, err error) ir.Diagnostic {
	where := "#" + string(at.Pointer)
	if at.Doc != site.Doc {
		where += " in " + name
	}
	return diag.Newf(ir.SeverityError, diag.Validation, sites.position(site),
		"the $ref here reaches %s, where no %s could be built: %s", where, kind, err.Error())
}

// spellLoop names loop's members, in order: one in the document loop is
// reported in by its pointer, and another document's by its pointer in that
// document's name.
func spellLoop(loop reftable.Loop, table *reftable.ReferenceTargetTable) string {
	parts := make([]string, len(loop.Members))
	for i, documentPointer := range loop.Members {
		parts[i] = "#" + string(documentPointer.Pointer)
		if documentPointer.Doc != loop.Site.Doc {
			parts[i] += " in " + table.Document(documentPointer.Doc).Name
		}
	}
	return strings.Join(parts, ", ")
}

// document is reftable.Config.Open: the tree of the document named name, as a
// reference in the document named from reads it, read once in the compile,
// under its budgets (see externalReads.once), and prepared as the source is. A
// name that is a URL (refscope.IsURL), spelled as it is located
// (componentlookup.Locate), is read at that name; any other is read as the file
// it names (see fileNamed).
func (e external) document(ctx context.Context, name, from string) (*yaml.Node, error) {
	var a answer
	if refscope.IsURL(name) {
		a = e.readAs(ctx, e.documentID(name), name, name, from)
	} else {
		a = e.readAs(ctx, e.documentID(name), name, fileNamed(name), from)
	}
	if a.err != nil {
		return nil, a.err
	}
	tree, ok := e.read.preparedFor(name)
	if !ok {
		return nil, fmt.Errorf("internal: no tree was prepared for %s", name)
	}
	return tree, nil
}
