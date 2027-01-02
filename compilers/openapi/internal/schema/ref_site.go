// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"maps"
	"slices"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/refmodel"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/ir"
)

// refSiteRef resolves a $ref position, a schema writing its reference beside
// nothing it reads but what a reference leaves unsaid: any key read beside a
// $ref makes a conjunction (schemaast.SchemaCache), lowered as its
// allOf spelling is, and an allOf entry whose reference names nothing, read
// whole, is no position a reference reaches, as one to it reads on through its
// own. So such a site writes nothing beside its target for a node to keep.
func refSiteRef(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schemaStatement *schemaast.NormalizedSchema, schema *schemaast.Schema, pointer jsontext.Pointer, home annotation.Owner,
) (ir.TypeRef, []ir.Diagnostic) {
	target, diags := refTypeRef(loweringContext, types, schemaStatement, pointer)
	_, ref, homeDiags := homeDeclaration(loweringContext, types, schema, target, pointer, home, false)
	return ref, append(diags, homeDiags...)
}

// KeepRefSiteKeywords adds, to a carrier's pending keeps, the keywords a
// position lowered to a reference declares that the reference cannot hold: a
// collapsed union, an expanded $dynamicRef and a refinement. carried keeps
// what an entry writes that the carrier has no field for.
func KeepRefSiteKeywords(loweringContext schemactx.Context, types *compilerkit.TypeInterner, pendingKeeps *unmodeled.Collector,
	schemaStatement *schemaast.NormalizedSchema, typeRef ir.TypeRef, pointer jsontext.Pointer, carried UseSiteKeywordPreserver,
) []ir.Diagnostic {
	// The one check covers an absent position, a boolean one, a $ref site and a
	// caller passing nil.
	if schemaStatement == nil || !stated(schemaStatement.Schema) || schemaStatement.Ref != nil || LoweredToOwnNode(loweringContext, pointer, typeRef) {
		return nil
	}
	return keepsAtOutcome(loweringContext, schemaStatement.Schema, typeRef, pointer).record(loweringContext, pendingKeeps, schemaStatement.Schema, pointer, nil, "", carried)
}

// refTypeRef resolves a $ref position to its target's stable ID, carrying the
// combined ref-site and target nullability. A top-level component target keeps
// its stable named ID (lowered where it is defined); a sub-schema target, in
// whichever document it lies, is hoisted at its pointer-derived ID so the
// reference never dangles. A target in no document this compilation read, or
// one landing on no schema, is diagnosed and dropped to any. A $ref on a loop of $refs is
// dropped to any too, with nothing of its own to report: the load phase reports
// the loop once.
func refTypeRef(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schemaStatement *schemaast.NormalizedSchema, pointer jsontext.Pointer) (ir.TypeRef, []ir.Diagnostic) {
	id, ok := resolveSchemaRef(loweringContext, types, schemaStatement)
	if ok {
		return refNullRef(loweringContext, id, schemaStatement, pointer)
	}
	if onLoop(schemaStatement) {
		return types.PrimitiveRef(ir.PrimitiveAny), nil
	}
	return types.PrimitiveRef(ir.PrimitiveAny), []ir.Diagnostic{unresolvedRefReport(loweringContext, pointer, schemaStatement, "unresolved %s %q%s")}
}

// unresolvedRefKey names the $ref a source writes at a pointer, whose report
// the run draws once (unresolvedRefReport).
type unresolvedRefKey struct {
	pointer jsontext.Pointer
	source  int
}

// unresolvedRefReport returns the report of the $ref schemaStatement writes at
// pointer, which resolves to nothing: the one its first reader drew, worded by
// format, so every reader returns one report the run holds once (GitHub #1570).
func unresolvedRefReport(loweringContext schemactx.Context, pointer jsontext.Pointer, schemaStatement *schemaast.NormalizedSchema, format string) ir.Diagnostic {
	at := loweringContext.Place().At(pointer)
	return schemactx.Memoize(loweringContext, unresolvedRefKey{pointer: at.Pointer, source: at.Source}, func() ir.Diagnostic {
		keyword, ref := refSpelling(schemaStatement)
		return loweringContext.DiagAt(ir.SeverityError, diag.UnresolvedRef, pointer, format, keyword, ref, unresolvedWhy(loweringContext, schemaStatement))
	})
}

// refSpelling is the keyword and the value of the reference schemaStatement
// writes, as the load phase reports one landing nowhere: the table's entry's,
// else the model's $ref, which the budget left unread.
func refSpelling(schemaStatement *schemaast.NormalizedSchema) (keyword, value string) {
	switch {
	case schemaStatement.Ref == nil:
		return "$ref", ""
	case schemaStatement.Ref.Bound:
		return schemaStatement.Ref.Entry.Keyword, schemaStatement.Ref.Entry.Hop.Ref
	default:
		return "$ref", schemaStatement.Ref.Text
	}
}

// unresolvedWhy is the reason the $ref at schemaStatement reports when it
// resolves to no type here: why its own hop lands on no schema
// (reftable.Hop.FailureReason), or why the table never read it (unreadWhy). It is empty
// for any other, a target declaring nothing to lower. The position may well
// exist, so without it the report reads as though it named nothing.
func unresolvedWhy(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) string {
	if schemaStatement.Ref != nil && schemaStatement.Ref.Bound {
		return hopWhy(schemaStatement.Ref.Entry.Hop)
	}
	return unreadWhy(loweringContext.Bindings())
}

// unreadWhy is why the table holds nothing for a schema or a discriminator it
// read: the budget or the merge bound stopped the reading
// (reftable.ReferenceTargetTable.IncompleteReason).
func unreadWhy(refs *refmodel.Bindings) string {
	if why := refs.Table().IncompleteReason(); why != "" {
		return ": " + why
	}
	return ""
}

// hopWhy is the reason unresolvedWhy and mappingWhy give for the hop hop, or
// nothing for one that resolved. It names no document: a finding about a
// reference is placed in the document that writes it.
func hopWhy(hop reftable.Hop) string {
	if hop.Status == reftable.Resolved {
		return ""
	}
	return ": " + hop.FailureReason()
}

// resolveSchemaRef resolves a schema-position $ref to the TypeID of what it
// names, in whichever document (resolveAt). It returns ok=false for a $ref that
// lands on no schema (landsAt) and for a reference to an
// undeclared component.
func resolveSchemaRef(loweringContext schemactx.Context, types *compilerkit.TypeInterner, schemaStatement *schemaast.NormalizedSchema) (ir.TypeID, bool) {
	at, ok := landsAt(schemaStatement)
	if !ok {
		return "", false
	}
	decl, _ := declaredOf(loweringContext, schemaStatement)
	return resolveAt(loweringContext, types, at, decl)
}

// resolveAt is resolvePointer at a position of the bindings' table, read at
// its own document's coordinates (schemactx.InDocument).
func resolveAt(loweringContext schemactx.Context, types *compilerkit.TypeInterner, at reftable.DocumentPointer, decl *schemaast.NormalizedSchema) (ir.TypeID, bool) {
	loweringContext, ok := schemactx.InDocument(loweringContext, at.Doc)
	if !ok {
		return "", false
	}
	return resolvePointer(loweringContext, types, at.Pointer, decl)
}

// runTrackers holds run-scoped tracking state for post-lowering attachment and
// seeded pruning: kept verbatim discriminator routes, the positions their
// values lead to yet to be promised, explicitly reached schema positions
// (hoisted targets and external schemas), the active reference reserver, and
// TypeIDs or dropped provenances explicitly superseded during lowering and
// settlement.
type runTrackers struct {
	keptDiscriminatorRoutes map[UnmodeledTargetSite][]UnmodeledTarget
	keptTargets             []chainNode
	reachedSchemas          map[reftable.DocumentPointer]bool
	pendingReached          []reftable.DocumentPointer
	reserver                *refReserver
	discarded               map[ir.TypeID]bool
	discardedSites          []ir.Provenance
	settlementHandlers      pendingSettlementHandlers
}

// runTrackersOf returns the run's runTrackers store.
func runTrackersOf(loweringContext schemactx.Context) *runTrackers {
	return schemactx.FixupStore(loweringContext, func() *runTrackers {
		return &runTrackers{
			keptDiscriminatorRoutes: map[UnmodeledTargetSite][]UnmodeledTarget{},
			reachedSchemas:          map[reftable.DocumentPointer]bool{},
			discarded:               map[ir.TypeID]bool{},
		}
	})
}

// recordReachedSchema marks pos as a reached position for this compile.
func recordReachedSchema(loweringContext schemactx.Context, pos reftable.DocumentPointer) {
	trackers := runTrackersOf(loweringContext)
	if !trackers.reachedSchemas[pos] {
		trackers.reachedSchemas[pos] = true
		trackers.pendingReached = append(trackers.pendingReached, pos)
	}
}

// KeptVerbatimAt marks pointer in loweringContext's document as a position
// lowering kept verbatim, so ReserveNodesAtReferenceTargets reserves the $ref
// targets reachable beneath it, and keeps whole each discriminator written
// within it, returning what that reports.
func KeptVerbatimAt(loweringContext schemactx.Context, pointer jsontext.Pointer) []ir.Diagnostic {
	recordReachedSchema(loweringContext, loweringContext.DocPointer(pointer))
	return KeepDiscriminatorsWithin(loweringContext, nil, pointer)
}

// recordDiscarded records id as explicitly superseded or dropped during this
// compile so post-settlement pruning removes only seeded unreachable anonymous
// nodes and leaves any accidental orphan for irverify to catch.
func recordDiscarded(loweringContext schemactx.Context, id ir.TypeID) {
	runTrackersOf(loweringContext).discarded[id] = true
}

// RecordDiscarded records id as explicitly superseded or dropped during this
// compile so post-settlement pruning removes it when nothing else reaches it.
func RecordDiscarded(loweringContext schemactx.Context, id ir.TypeID) {
	recordDiscarded(loweringContext, id)
}

// RecordDiscardedSite records a source provenance whose lowered Unmodeled
// container was dropped (such as an unpreservable construct or a header
// discarded when a form part's encoding is kept whole) so landings written
// beneath it are seeded for post-settlement pruning when nothing else reaches
// them.
func RecordDiscardedSite(loweringContext schemactx.Context, prov ir.Provenance) {
	trackers := runTrackersOf(loweringContext)
	trackers.discardedSites = append(trackers.discardedSites, prov)
}

// recordDiscardedSites appends every provenance in sites to the run's
// discarded-site list.
func recordDiscardedSites(loweringContext schemactx.Context, sites []ir.Provenance) {
	trackers := runTrackersOf(loweringContext)
	trackers.discardedSites = append(trackers.discardedSites, sites...)
}

// DiscardedTypes returns the set of TypeIDs explicitly superseded or dropped
// during lowering and settlement. Call after compilerkit.TypeInterner.Finish.
func DiscardedTypes(loweringContext schemactx.Context) map[ir.TypeID]bool {
	return maps.Clone(runTrackersOf(loweringContext).discarded)
}

// DiscardedSites returns the source provenances explicitly dropped during
// lowering and settlement. Call after compilerkit.TypeInterner.Finish.
func DiscardedSites(loweringContext schemactx.Context) []ir.Provenance {
	return slices.Clone(runTrackersOf(loweringContext).discardedSites)
}

// refReserver holds the linear reachability index built by
// ReserveNodesAtReferenceTargets so schemas reached later while fulfilling
// promised sub-schemas (such as kept discriminator routes or dynamic
// expansions) also reserve their transitive $ref landings.
type refReserver struct {
	table      *reftable.ReferenceTargetTable
	sites      []reftable.SchemaRef
	byAncestor map[reftable.DocumentPointer][]int
	visited    map[reftable.DocumentPointer]bool
	reserved   []bool
}

// ReserveNodesAtReferenceTargets promises a node at each position a reachable
// schema $ref of the bindings' table lands on, hop by hop, so positions named
// only by verbatim keywords (`not`, `if`) or alias chains lower where their
// hops land (reftable.SchemaRef.Resolves). Reachability starts from positions
// visited or kept verbatim by lowering and propagates along a linear worklist
// without entering unreferenced $defs or definitions tables, so unvisited
// reusable components and unreferenced definitions never mint orphan nodes.
func ReserveNodesAtReferenceTargets(loweringContext schemactx.Context, types *compilerkit.TypeInterner) {
	promiseKeptTargets(loweringContext, types, runTrackersOf(loweringContext))
	table := loweringContext.Bindings().Table()
	var sites []reftable.SchemaRef
	for _, entry := range table.SchemaRefs() {
		if entry.Resolves() {
			sites = append(sites, entry)
		}
	}
	if len(sites) == 0 {
		return
	}
	reserver := &refReserver{
		table:      table,
		sites:      sites,
		byAncestor: indexSitesByAncestor(table, sites),
		visited:    make(map[reftable.DocumentPointer]bool),
		reserved:   make([]bool, len(sites)),
	}
	trackers := runTrackersOf(loweringContext)
	trackers.reserver = reserver
	reserver.drain(loweringContext, types, trackers)
}

// drain propagates reachability from every position queued in
// trackers.pendingReached since the previous drain.
func (r *refReserver) drain(loweringContext schemactx.Context, types *compilerkit.TypeInterner, trackers *runTrackers) {
	pending := trackers.pendingReached
	trackers.pendingReached = nil
	worklist := make([]reftable.DocumentPointer, 0, len(pending))
	for _, pos := range pending {
		if !r.visited[pos] {
			r.visited[pos] = true
			worklist = append(worklist, pos)
		}
	}
	if len(worklist) == 0 {
		return
	}
	reftable.SortPositions(r.table, worklist)
	for head := 0; head < len(worklist); head++ {
		for _, i := range r.byAncestor[worklist[head]] {
			if r.reserved[i] {
				continue
			}
			r.reserved[i] = true
			target := r.sites[i].Hop.Target
			resolveAt(loweringContext, types, target, loweringContext.Statements().At(target))
			if !r.visited[target] {
				r.visited[target] = true
				worklist = append(worklist, target)
			}
		}
	}
}

// indexSitesByAncestor maps each ancestor DocumentPointer at or beneath a
// site's definitions ceiling (reftable.DefinitionsCeiling) to the indices in
// sites that reaching that ancestor activates.
func indexSitesByAncestor(table *reftable.ReferenceTargetTable, sites []reftable.SchemaRef) map[reftable.DocumentPointer][]int {
	byAncestor := make(map[reftable.DocumentPointer][]int, len(sites))
	for i, site := range sites {
		ceiling := reftable.DefinitionsCeiling(table, site.Site)
		for ptr := site.Site.Pointer; ; ptr = ptr.Parent() {
			pos := reftable.DocumentPointer{Doc: site.Site.Doc, Pointer: ptr}
			byAncestor[pos] = append(byAncestor[pos], i)
			if ptr == ceiling {
				break
			}
		}
	}
	return byAncestor
}

// UnmodeledTargetSite locates a source construct carrying type references: the input
// document's index in Document.Sources and the JSON Pointer within it.
type UnmodeledTargetSite struct {
	Source  int
	Pointer jsontext.Pointer
}

// UnmodeledTarget is one resolved type target written at an UnmodeledTargetSite: ID is the
// lowered ir.TypeID, Path is the RFC 6901 JSON Pointer from UnmodeledTargetSite.Pointer
// to the reference string (such as "/$ref", "/mapping/cat", "/defaultMapping"),
// Ref is the reference string written in the source, and Discriminator marks
// routes originating from a kept discriminator.
type UnmodeledTarget struct {
	ID            ir.TypeID
	Path          jsontext.Pointer
	Ref           string
	Discriminator bool
}

// recordKeptDiscriminatorRoutes saves every type ID resolved for a verbatim
// discriminator at pointer so post-settlement attachment records them on its
// UnmodeledEntry.
func recordKeptDiscriminatorRoutes(loweringContext schemactx.Context, pointer jsontext.Pointer, discriminator *schemaast.Discriminator, mapping map[string]ir.TypeID, def ir.TypeID) {
	if len(mapping) == 0 && def == "" {
		return
	}
	written := make(map[string]string, len(discriminator.Mapping))
	for _, entry := range discriminator.Mapping {
		written[entry.Value] = entry.Target
	}
	site := UnmodeledTargetSite{Source: loweringContext.Place().Source, Pointer: pointer}
	landings := make([]UnmodeledTarget, 0, len(mapping)+1)
	for _, tag := range slices.Sorted(maps.Keys(mapping)) {
		landings = append(landings, UnmodeledTarget{
			ID:            mapping[tag],
			Path:          jsonpointer.Append("", "mapping", tag),
			Ref:           written[tag],
			Discriminator: true,
		})
	}
	if def != "" {
		landings = append(landings, UnmodeledTarget{
			ID:            def,
			Path:          jsonpointer.Append("", "defaultMapping"),
			Ref:           discriminator.DefaultMapping,
			Discriminator: true,
		})
	}
	// Assigned, not appended: a keeping asked twice of one discriminator, as a
	// dry run of an alias's keeping steps asks before the alias is hoisted,
	// records its routes once.
	runTrackersOf(loweringContext).keptDiscriminatorRoutes[site] = landings
}

// ReferenceLandings returns every resolved schema $ref landing in the run's
// bindings table together with every kept discriminator's resolved routes,
// keyed by the writing position's UnmodeledTargetSite. Call it after
// compilerkit.TypeInterner.Finish so every deferred route is recorded.
func ReferenceLandings(loweringContext schemactx.Context) map[UnmodeledTargetSite][]UnmodeledTarget {
	out := map[UnmodeledTargetSite][]UnmodeledTarget{}
	for _, referenceSite := range loweringContext.Bindings().Table().SchemaRefs() {
		if !referenceSite.Resolves() {
			continue
		}
		fromCtx, fromOK := schemactx.InDocument(loweringContext, referenceSite.Site.Doc)
		targetCtx, targetOK := schemactx.InDocument(loweringContext, referenceSite.Hop.Target.Doc)
		if fromOK && targetOK {
			decl := loweringContext.Statements().At(referenceSite.Hop.Target)
			if id, _, ok := declaredIn(targetCtx, referenceSite.Hop.Target.Pointer, decl); ok {
				site := UnmodeledTargetSite{Source: fromCtx.Place().Source, Pointer: referenceSite.Site.Pointer}
				out[site] = append(out[site], UnmodeledTarget{
					ID:   id,
					Path: jsonpointer.Append("", referenceSite.Keyword),
					Ref:  referenceSite.Hop.Ref,
				})
			}
		}
	}
	for site, routes := range runTrackersOf(loweringContext).keptDiscriminatorRoutes {
		out[site] = append(out[site], routes...)
	}
	return out
}

// resolvePointer resolves a pointer in loweringContext's document to the ID of
// the schema it addresses: a source component by its stable ID, any other
// position by the ID its pointer derives there. A reference never builds what
// it names, so no node is built in a reference's context: it promises the node
// (compilerkit.TypeInterner.ReserveNodeAtCoordinate), which hoistSubSchema builds from
// decl, the schema the bindings hold there, only where no declaration interned
// one. A decl it cannot hoist resolves to nothing.
//
// A $ref and a discriminator mapping target meet here once each has its
// pointer, so they cannot drift apart.
func resolvePointer(loweringContext schemactx.Context, types *compilerkit.TypeInterner, pointer jsontext.Pointer, decl *schemaast.NormalizedSchema) (ir.TypeID, bool) {
	id, hoisted, ok := declaredIn(loweringContext, pointer, decl)
	if hoisted {
		recordReachedSchema(loweringContext, loweringContext.DocPointer(pointer))
		types.ReserveNodeAtCoordinate(loweringContext.IDs().Coordinate(pointer), func() []ir.Diagnostic { return hoistSubSchema(loweringContext, types, decl, pointer) })
	}
	return id, ok
}

// declaredIn returns the ID of the type declared at pointer in
// loweringContext's document, holding decl, as resolvePointer resolves it, and
// whether it is a position hoisted where a reference reaches it, which a
// reference promises a node. It reads no registry, so no answer turns on which
// schema lowered first.
func declaredIn(loweringContext schemactx.Context, pointer jsontext.Pointer, decl *schemaast.NormalizedSchema) (id ir.TypeID, hoisted, ok bool) {
	// The source's components alone are lowered whole and named by name;
	// another document's are hoisted where a reference reaches them, as any
	// other position of it is.
	if loweringContext.IDs().IsRootDocument() {
		if named, state := loweringContext.RefScope().ComponentRef(pointer); state.ByName() {
			return named, false, state == ids.NamedComponent
		}
	}
	// Any value the model holds is hoisted: a schema object, a boolean one
	// (GitHub #861), and one written as no schema, which a $ref names as it names `{}`
	// (docs/compilers/openapi.md#null-schema).
	if decl == nil || !decl.HasParsedNode() {
		return "", false, false
	}
	return loweringContext.IDs().ForPointer(pointer), true, true
}

// resolvesAt reports whether a reference to at, a position of the bindings'
// table, resolves, as resolveAt resolves one, without promising its node
// (declaredAt).
func resolvesAt(loweringContext schemactx.Context, at reftable.DocumentPointer) bool {
	_, ok := declaredAt(loweringContext, at, loweringContext.Statements().At(at))
	return ok
}

// namesReferent reports whether the reference schemaStatement writes resolves,
// as resolveSchemaRef resolves it, without promising its node.
func namesReferent(loweringContext schemactx.Context, schemaStatement *schemaast.NormalizedSchema) bool {
	at, ok := landsAt(schemaStatement)
	return ok && resolvesAt(loweringContext, at)
}

// hoistSubSchema builds the node at pointer from decl, the schema written there,
// where a $ref names a position no declaration interned a node at, once every
// declaration has lowered (compilerkit.TypeInterner.Finish). It aliases where the schema
// reduces to a shared target, so a $ref always resolves (invariants 1, 2), a
// boolean schema included (GitHub #861), keeping the position's constraints
// and examples.
//
// It lowers in the position's own context, whichever reference promised it:
// from TopLevelDepth, as a walk of its own, in decl's document. A $ref with
// siblings is aliased, keeping them.
func hoistSubSchema(loweringContext schemactx.Context, types *compilerkit.TypeInterner, decl *schemaast.NormalizedSchema, pointer jsontext.Pointer) []ir.Diagnostic {
	defer func() {
		trackers := runTrackersOf(loweringContext)
		promiseKeptTargets(loweringContext, types, trackers)
		if trackers.reserver != nil {
			trackers.reserver.drain(loweringContext, types, trackers)
		}
	}()
	schemaPositionAnnotationSources := annotation.At(decl)
	// loweringContext reads the document that declares pointer already
	// (resolveAt), which is where the bindings place decl.
	ref, diags := LowerTypeRef(loweringContext, types, TopLevelDepth, decl, pointer)
	if LoweredToOwnNode(loweringContext, pointer, ref) {
		return diags
	}
	// As in lowerComponentSchema: this node is the first the pointer owns, so
	// the annotations LowerTypeRef had nowhere to put now have a home, which its build
	// gives them.
	built, ownDiags := internOwnNode(loweringContext, types, decl, pointer, ref)
	diags = append(diags, ownDiags...)
	if built.node != nil && stated(schemaPositionAnnotationSources.Node) {
		diags = append(diags, attachDeclaredAnnotations(loweringContext, schemaPositionAnnotationSources.Node, pointer, ref, &built)...)
		diags = append(diags, settleNode(loweringContext, schemaPositionAnnotationSources.Node, ref, pointer, &built)...)
	}
	return diags
}

// onLoop reports whether the $ref at reference lies on a loop of $refs, which
// the load phase reports once and the lowering drops to any without a report of
// its own.
func onLoop(reference *schemaast.NormalizedSchema) bool {
	return reference.Ref != nil && reference.Ref.Bound && reference.Ref.Entry.Chain.PositionLiesOnReferenceCycle
}
