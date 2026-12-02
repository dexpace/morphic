// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// flattenedEntryNodeKeywords are the node keywords (nodeKeywords) a builder
// reads off whichever conjunct writes them, as it reads a bound: the format,
// the `items` group and the collection bounds. Every other node keyword has a
// reader of its own, the choice's, the in-place merge's or the union's, and
// no fold reads it.
var flattenedEntryNodeKeywords = []string{"format", "items", "prefixItems", "additionalItems", "maxItems", "minItems", "uniqueItems"}

// foldKey returns the entry a position keeps keyword in once schema, an
// inline allOf entry of it, folds, and whether a fold reads keyword: one
// scoped to any conjunct or moving with its group (specrules.KeywordScopeOf),
// read as written beside the allOf
// (docs/compilers/openapi.md#allof-inline-residue), but a node keyword with a
// reader of its own (readApart). A group folds as one entry (foldGroup);
// `example` and `examples` share one home; a draft's spelling folds as its
// twin does (TwinKeyword). A keyword scoped to its own object folds nowhere,
// and a `nullable` alone wherever the nullable-inference policy reads it
// (folds).
func foldKey(loweringContext lowering.Ctx, schema *statement.Schema, keyword string) (string, bool) {
	if keyword == "nullable" {
		return keyword, true
	}
	rules := rulesOf(loweringContext, schema)
	if scope := rules.KeywordScopeOf(keyword); scope != specrules.KeywordScopeAnyConjunct && scope != specrules.KeywordScopeWithGroup {
		return keyword, false
	}
	canonicalKeyword := TwinKeyword(loweringContext, schema, keyword)
	switch {
	case readApart(canonicalKeyword):
		return keyword, false
	case slices.Contains(collectionBoundKeywords, canonicalKeyword):
		// A collection bound ir.Constraints cannot state keeps its entry whole.
		return keyword, referenceHolds(schema, keyword)
	case canonicalKeyword == "example":
		return "examples", true
	}
	return foldGroup(rules, keyword), true
}

// readApart reports whether keyword is a node keyword with a reader of its own,
// no flattened entry of which a builder reads (flattenedEntryNodeKeywords).
func readApart(keyword string) bool {
	return slices.Contains(nodeKeywords, keyword) && !slices.Contains(flattenedEntryNodeKeywords, keyword)
}

// foldGroup returns the entry keyword folds as: the first anchor of the group
// it moves with (specrules.SchemaRules.GroupAnchorKeywords), but where that
// anchor is a bound, which agrees by intersecting (isBound), or is read apart
// (readApart), keyword itself. An anchor heads its own group.
func foldGroup(rules specrules.SchemaRules, keyword string) string {
	anchors := rules.GroupAnchorKeywords(keyword)
	if len(anchors) == 0 || isBound(anchors[0]) || readApart(anchors[0]) {
		return keyword
	}
	return anchors[0]
}

// foldRendering is what a conjunct writes for an entry, rendered to compare
// with another conjunct's as the node's pending keeps compare two writings
// (annotation.CanonicalRendering), read once. One that cannot be rendered
// agrees with nothing, which keeps its entry; a keyword may render to nothing,
// which is no failure.
type foldRendering struct {
	raw       ir.RawValue
	err       error
	canonical string
}

// agrees reports whether r and foldRenderingValue write an entry alike.
func (r foldRendering) agrees(foldRenderingValue foldRendering) bool {
	return r.err == nil && foldRenderingValue.err == nil && r.canonical == foldRenderingValue.canonical
}

// foldValue renders what schema writes for entry, a group's members together
// (groupMembers).
func foldValue(loweringContext lowering.Ctx, schema *statement.Schema, entry string) foldRendering {
	var foldRenderingValue foldRendering
	switch members := groupMembers(loweringContext, schema, entry); {
	case entry == "examples":
		foldRenderingValue.raw, _, foldRenderingValue.err = annotation.ExamplesRaw(schema)
	case entry == "if":
		foldRenderingValue.raw, _, foldRenderingValue.err = annotation.IfThenElseRaw(schema)
	case entry == "contains":
		foldRenderingValue.raw, _, foldRenderingValue.err = annotation.ContainsRaw(schema)
	case len(members) > 1 || len(members) == 1 && members[0] != entry:
		foldRenderingValue.raw, _, foldRenderingValue.err = annotation.CombinedRaw(schema, members...)
	default:
		return keyRendering(schema, entry)
	}
	if foldRenderingValue.err == nil {
		foldRenderingValue.canonical = annotation.CanonicalRendering(foldRenderingValue.raw)
	}
	return foldRenderingValue
}

// keyRendering renders what schema writes under key alone.
func keyRendering(schema *statement.Schema, key string) foldRendering {
	var foldRenderingValue foldRendering
	foldRenderingValue.raw, foldRenderingValue.err = annotation.RawFromNode(keyNode(schema, key))
	if foldRenderingValue.err == nil {
		foldRenderingValue.canonical = annotation.CanonicalRendering(foldRenderingValue.raw)
	}
	return foldRenderingValue
}

// groupMembers returns the keys schema writes that fold as entry, the members
// of entry's group schema writes, in the order written.
func groupMembers(loweringContext lowering.Ctx, schema *statement.Schema, entry string) []string {
	var out []string
	for _, key := range schema.Keys {
		if folded, folds := foldKey(loweringContext, schema, key.Name); folds && folded == entry {
			out = append(out, key.Name)
		}
	}
	return out
}

// allOfMayRefine reports whether schema's conjuncts may refine: it writes them
// (writesConjuncts), an allOf or a reference beside other keys
// (docs/compilers/openapi.md#allof-refinement). A union beside them is one
// more conjunct, and a $dynamicRef the position does not expand masks no kind
// (admissionReader.conjuncts).
func allOfMayRefine(schema *statement.Schema) bool {
	return writesConjuncts(schema)
}

// allOfDecides reports whether s's allOf is what its position lowers: one the
// dispatch of competing keywords made the value, or one refining, whose rival
// there, an enum or a const beside it, is one of its conjuncts. An allOf that
// value set is chosen over otherwise stays verbatim
// (docs/compilers/openapi.md#competing-keywords). A union beside the composing
// allOf or on one of its entries leaves it deciding, composed into each variant
// the union distributes across, or into the Model keeping the union verbatim or
// composing it as a mixin, and so does a $dynamicRef it keeps from expanding.
func allOfDecides(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	if !writesConjuncts(schema) {
		return false
	}
	if dispatchOf(schema).lowered == "allOf" {
		return true
	}
	return decisionOf(loweringContext, schema).refines()
}

// allOfEntryFoldingKey keys what foldingAllOfEntries read of one schema.
type allOfEntryFoldingKey struct {
	schema *statement.Schema
}

// foldingAllOfEntries reports, for each entry of s's flattened allOf, whether
// it folds: it is inline, it writes something for the position, and each such
// keyword agrees with every other conjunct writing it, s's own keywords among
// them (agreement). The answer reads the whole set, so no conjunct takes
// precedence and no order decides. A null keyword writes nothing
// (WritesKeywordLeftOut). Every use of s asks, so it is read once a run.
func foldingAllOfEntries(loweringContext lowering.Ctx, schema *statement.Schema) []bool {
	return allOfEntryFoldingOf(loweringContext, schema).entryFoldsIntoPosition
}

// allOfEntryFolding is what a schema's allOf says for the position holding it:
// whether each entry of the flattened list folds a keyword, whether it lends a
// use a keyword s and the folding entries before it do not write, and whether
// what it folds writes a relative $ref read against another base than the
// position's (readsAtPosition), so nothing it writes folds. apart holds, per
// entry, the entries of foldKey its conjuncts write otherwise, which do not
// fold, nil for none: the rest fold, keyword by keyword or group by group
// (docs/compilers/openapi.md#allof-inline-residue).
type allOfEntryFolding struct {
	entryFoldsIntoPosition          []bool
	addsKeywordNoEarlierEntryWrites []bool
	rebased                         []bool
	apart                           []map[string]bool
}

// apartAt reports whether keyword, a key the entry at index i writes, is one
// its conjuncts write otherwise, so it does not fold (allOfEntryFolding.apart).
func (f allOfEntryFolding) apartAt(loweringContext lowering.Ctx, schema *statement.Schema, i int, keyword string) bool {
	if f.apart == nil || f.apart[i] == nil {
		return false
	}
	entry, fold := foldKey(loweringContext, schema, keyword)
	return fold && f.apart[i][entry]
}

// folds returns whether the entry at index i, writing schema, folds a key: it
// folds, and its conjuncts write the key alike (apartAt).
func (f allOfEntryFolding) folds(loweringContext lowering.Ctx, schema *statement.Schema, i int) func(string) bool {
	return func(key string) bool {
		return f.entryFoldsIntoPosition[i] && !f.apartAt(loweringContext, schema, i, key)
	}
}

// foldsWhole reports whether the entry at index i folds every keyword it
// writes that folds: it folds, and its conjuncts write none of them otherwise.
func (f allOfEntryFolding) foldsWhole(i int) bool {
	return f.entryFoldsIntoPosition != nil && f.entryFoldsIntoPosition[i] && (f.apart == nil || f.apart[i] == nil)
}

// allOfEntryFoldingOf reads schema's folding once a run.
func allOfEntryFoldingOf(loweringContext lowering.Ctx, schema *statement.Schema) allOfEntryFolding {
	return lowering.ReadOncePerRun(loweringContext, allOfEntryFoldingKey{schema}, func() allOfEntryFolding { return readAllOfEntryFolding(loweringContext, schema) })
}

// readAllOfEntryFolding reads what allOfEntryFoldingOf remembers.
func readAllOfEntryFolding(loweringContext lowering.Ctx, schema *statement.Schema) allOfEntryFolding {
	entryAgreement := newAgreement(loweringContext)
	addsKeywordNoEarlierEntryWrites := map[string]bool{}
	for _, entry := range entryAgreement.write(schema) {
		addsKeywordNoEarlierEntryWrites[entry] = true
	}
	comp := allOfEntries(loweringContext, schema, "")
	n := len(comp.entries)
	out := allOfEntryFolding{entryFoldsIntoPosition: make([]bool, n), addsKeywordNoEarlierEntryWrites: make([]bool, n), rebased: make([]bool, n),
		apart: make([]map[string]bool, n)}
	if decisionOf(loweringContext, schema).refinement.cutBy != "" {
		// A read a bound cut keeps each conjunct saying something verbatim,
		// as their comparison was cut (cutRead).
		return out
	}
	writes := make([][]string, n)
	ids := idWrappers(comp)
	for i, entry := range comp.entries {
		if stated(entry.schema.Schema) && entry.schema.Ref == nil {
			if out.rebased[i] = underID(entry, entry.schema.Schema, ids) && foldsReference(loweringContext, entry.schema.Schema) && !readsAtPosition(loweringContext, entry); !out.rebased[i] {
				writes[i] = entryAgreement.write(entry.schema.Schema)
			}
		}
	}
	for i, entries := range writes {
		out.apart[i] = apartEntries(entryAgreement, entries)
		unrendered := entryAgreement.unrendered[comp.entries[i].schema.Schema]
		for _, entry := range entries {
			// Beside what disagrees, a value rendering to none, which reports
			// itself, folds nothing either.
			if out.apart[i][entry] || out.apart[i] != nil && unrendered[entry] {
				continue
			}
			out.entryFoldsIntoPosition[i] = true
			out.addsKeywordNoEarlierEntryWrites[i] = out.addsKeywordNoEarlierEntryWrites[i] || !addsKeywordNoEarlierEntryWrites[entry]
			addsKeywordNoEarlierEntryWrites[entry] = true
		}
	}
	return out
}

// apartEntries returns the entries of entries, what one conjunct writes, its
// conjuncts write otherwise (agreement.apart), nil for none.
func apartEntries(entryAgreement *agreement, entries []string) map[string]bool {
	var out map[string]bool
	for _, entry := range entries {
		if entryAgreement.apart(entry) {
			if out == nil {
				out = map[string]bool{}
			}
			out[entry] = true
		}
	}
	return out
}

// foldingNode returns the schema of the entry at index i of schema's allOf a
// reader of what the position folds reads: the entry's own, less what its
// conjuncts write otherwise where they do (allOfEntryFolding.apart).
func foldingNode(loweringContext lowering.Ctx, schema *statement.Schema, i int, entry *statement.Schema) *statement.Schema {
	folding := allOfEntryFoldingOf(loweringContext, schema)
	if folding.apart[i] == nil {
		return entry
	}
	var apart []string
	for _, key := range entry.Keys {
		if folding.apartAt(loweringContext, entry, i, key.Name) {
			apart = append(apart, key.Name)
		}
	}
	return loweringContext.Statements().Without(entry, apart)
}

// idWrappers returns where the flattened wrappers of comp writing an
// identifier are (writesIdentifier), each one that may give what it holds
// another base than the position's.
func idWrappers(comp allOfComposition) map[jsontext.Pointer]bool {
	out := map[jsontext.Pointer]bool{}
	for _, entry := range comp.entries {
		if entry.wrapper && writesIdentifier(entry.schema.Schema) {
			out[entry.pointer] = true
		}
	}
	return out
}

// underID reports whether entrySchema, the inline allOf entry e, or a wrapper
// holding it writes an identifier. Only one can give the entry another base
// than the position holding the allOf, so an entry under none reads at the
// position without a base being looked up. The wrappers holding e are the
// prefixes of its pointer, as many as statement.MaxFlattenDepth allows, so each
// is looked up.
func underID(allOfEntryValue allOfEntry, entrySchema *statement.Schema, wrappers map[jsontext.Pointer]bool) bool {
	if writesIdentifier(entrySchema) {
		return true
	}
	p := string(allOfEntryValue.pointer)
	for i := strings.LastIndexByte(p, '/'); i > 0; i = strings.LastIndexByte(p[:i], '/') {
		if wrappers[jsontext.Pointer(p[:i])] {
			return true
		}
	}
	return false
}

// writesIdentifier reports whether schema writes `$id`, or `id`, draft 4's
// spelling of it. Either may name a resource, and the base a lookup returns
// says whether it does, so one that names none costs that lookup alone.
func writesIdentifier(schema *statement.Schema) bool {
	return hasKey(schema, "$id") || hasKey(schema, "id")
}

// foldsReference reports whether what entrySchema folds writes a relative $ref,
// the one text a base changes: an entry writing none in it says the same at any
// base.
func foldsReference(loweringContext lowering.Ctx, entrySchema *statement.Schema) bool {
	return slices.ContainsFunc(entrySchema.Keys, func(key statement.Key) bool {
		entry, fold := foldKey(loweringContext, entrySchema, key.Name)
		return fold && annotation.WritesReference(foldValue(loweringContext, entrySchema, entry).raw)
	})
}

// readsAtPosition reports whether the inline allOf entry e reads its $refs
// against the base the position holding the allOf does, so what it writes means
// there what it means where it is written: an identifier at or above it naming
// another URI gives the same spelling another schema. The position is e's site
// less e's path from it, as the allOf may be read where a $ref landed. A base
// the bindings cannot tell is no match.
func readsAtPosition(loweringContext lowering.Ctx, allOfEntryValue allOfEntry) bool {
	site, placed := siteOf(allOfEntryValue.schema.Schema)
	at := reftable.DocumentPointer{Doc: site.Doc, Pointer: jsontext.Pointer(strings.TrimSuffix(string(site.Pointer), string(allOfEntryValue.pointer)))}
	own, known := loweringContext.Bindings().Table().Base(site)
	position, knownAt := loweringContext.Bindings().Table().Base(at)
	return placed && known && knownAt && own == position
}

// disagreedWhy words why an entry that would have folded is kept, as n names
// it: its keywords have homes, and what they say is what is in question. folded
// says it folds what its conjuncts agree on, of which the unread keywords then
// name none.
func disagreedWhy(unreadKeywords []string, entryNamesValue entryNames, folded bool) string {
	outcome := "so nothing it writes folds"
	if folded {
		outcome = "so what they disagree on does not fold, though what they agree on does"
	}
	return "the conjuncts of this allOf disagree on a keyword " + entryNamesValue.this + " writes, " + outcome + "; " +
		entryNamesValue.kept + " (" + strings.Join(unreadKeywords, ", ") + ") is kept verbatim under Unmodeled"
}

// disagreed reports whether the unread keywords, what an entry that did not
// fold keeps of entrySchema, holds a keyword folding reads: foldingAllOfEntries
// passes over an entry for writing none or for a disagreement, and this tells
// them apart.
func disagreed(loweringContext lowering.Ctx, entrySchema *statement.Schema, unreadKeywords []string) bool {
	return slices.ContainsFunc(unreadKeywords, func(keyword string) bool {
		_, fold := foldKey(loweringContext, entrySchema, keyword)
		return fold
	})
}

// folds reports whether an entry that folds consumes keyword: homes says which
// bounds the position has a field for, of which a value bound is read where the
// entry's own types take it too (conjunctTakes), and a `nullable` folds where
// the null reader reads it as declared (declaresNullable), whatever the
// policy, or where the policy reads it (nullableRead), the null answer reading
// it for the conjunction whichever object writes it
// (docs/compilers/openapi.md#nullable).
func folds(loweringContext lowering.Ctx, entrySchema *statement.Schema, keyword string, homes boundHomes) bool {
	if keyword == "nullable" {
		return declaresNullable(loweringContext, entrySchema) || loweringContext.NullableInference.Honours() && nullableRead(loweringContext, entrySchema)
	}
	if slices.Contains(valueConstraintKeywords, keyword) {
		return (homes.textKeeps|homes.textIntersection.consumedFrom(entrySchema))&keyBit(keyword) != 0 || taken(conjunctTakes(homes.value, entrySchema), keyword)
	}
	_, fold := foldKey(loweringContext, entrySchema, keyword)
	switch {
	case slices.Contains(collectionBoundKeywords, keyword):
		return fold && homes.collection
	case slices.Contains(itemsGroup, keyword):
		return homes.elements
	case keyword == "format":
		return homes.format || annotation.DeclaresRedaction(entrySchema)
	case slices.Contains(contentKeywords, keyword):
		return homes.content
	}
	return fold
}

// itemsGroup is the keywords a List or a Tuple reads its elements off, one
// group, as lowerArray reads them off one conjunct (elementConjunct).
var itemsGroup = []string{"items", "prefixItems", "additionalItems"}

// declaresNullable reports whether entrySchema writes a `nullable: true` beside
// its `type` in a dialect defining the keyword, where it adds null to that type
// as a declared fact (declaredTypeAnswer): the null answer reads it into the
// conjunction whatever the policy, so it is never left unread.
func declaresNullable(loweringContext lowering.Ctx, entrySchema *statement.Schema) bool {
	return definesNullableFor(loweringContext, entrySchema) && writesType(entrySchema) && nullableTrue(entrySchema)
}

// positionFlattenedEntries returns the flattened entries of s, written at
// pointer, as a reader of what the position holds takes them, target being what
// the position lowered to. An entry whose own node that is, the alias a $ref
// principal writing keywords beside it sits at its entry, keeps what it writes
// there.
func positionFlattenedEntries(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer, target ir.TypeRef) []annotation.FlattenedAllOfEntry {
	if !allOfDecides(loweringContext, schema) {
		return nil
	}
	comp := allOfEntries(loweringContext, schema, pointer)
	var out []annotation.FlattenedAllOfEntry
	for i, speaks := range foldingAllOfEntries(loweringContext, schema) {
		entry := comp.entries[i]
		if !speaks || LoweredToOwnNode(loweringContext, entry.pointer, target) {
			continue
		}
		flattenedAllOfEntry := flattenedEntryAt(loweringContext, foldingNode(loweringContext, schema, i, entry.schema.Schema), entry.pointer)
		// The entry keeps a `dependencies` that does not fold (entryKeeps).
		flattenedAllOfEntry.Dependencies = flattenedAllOfEntry.Dependencies && !foldsNoDependencies(loweringContext, schema, pointer)
		out = append(out, flattenedAllOfEntry)
	}
	return out
}

// flattenedEntryAt returns the flattened entry of node, written at at, which
// reads its `dependencies` in the dialect node is written in, as a fold of it
// does (TwinKeyword): an allOf entry naming a draft by its own `$schema` keeps
// the draft's keyword beside a position read in 2020-12, as the same schema
// written flat in the draft keeps it
// (docs/compilers/openapi.md#dialect-keywords).
func flattenedEntryAt(loweringContext lowering.Ctx, node *statement.Schema, at jsontext.Pointer) annotation.FlattenedAllOfEntry {
	return annotation.FlattenedAllOfEntry{Node: node, At: at, Dependencies: rulesOf(loweringContext, node).Defines("dependencies")}
}

// lendingEntries returns the entries of s that fold, each at its pointer below
// s, for a use reading what s lends it, but those writing only what s or such
// an entry before them writes: the conjuncts of a keyword a use reads agree
// (foldingAllOfEntries), so a reader taking the nearest takes the same value
// from any of them, and a use of s pays for each keyword once, not for each
// entry repeating it. Bounds, which agree by intersecting, are no such keyword: a
// use never reads them through its $ref.
func lendingEntries(loweringContext lowering.Ctx, schema *statement.Schema) []allOfEntry {
	if !allOfDecides(loweringContext, schema) {
		return nil
	}
	comp := allOfEntries(loweringContext, schema, "")
	var out []allOfEntry
	for i, addsKeyword := range allOfEntryFoldingOf(loweringContext, schema).addsKeywordNoEarlierEntryWrites {
		if addsKeyword {
			entry := comp.entries[i]
			entry.schema = loweringContext.Statements().Read(foldingNode(loweringContext, schema, i, entry.schema.Schema))
			out = append(out, entry)
		}
	}
	return out
}

// declaresScoped reports whether a flattened entry writes what only the
// position can hold, as declaresPositionScoped asks of the schema written
// there.
func declaresScoped(loweringContext lowering.Ctx, flattenedEntries []annotation.FlattenedAllOfEntry) bool {
	return slices.ContainsFunc(flattenedEntries, func(flattenedAllOfEntry annotation.FlattenedAllOfEntry) bool {
		return declaresPositionScoped(loweringContext, flattenedAllOfEntry.Node, flattenedAllOfEntry.At)
	})
}

// recordFlattenedEntryKeeps adds a pending keep of what binds a use that
// flattenedEntries, the flattened entries of schema written at pointer, write
// (recordUseBound), each reported at the keyword it wrote, each entry its own
// conjunct of the node, so the pending keeps keep one writing of what several
// write alike at the nearest.
func recordFlattenedEntryKeeps(loweringContext lowering.Ctx, pendingKeeps *annotation.PendingKeeps, schema *statement.Schema, pointer jsontext.Pointer,
	flattenedEntries []annotation.FlattenedAllOfEntry,
) []ir.Diagnostic {
	if len(flattenedEntries) == 0 {
		return nil
	}
	comp := allOfEntries(loweringContext, schema, pointer)
	diags := make([]ir.Diagnostic, 0, len(flattenedEntries))
	for _, flattenedAllOfEntry := range flattenedEntries {
		site := flattenedEntrySite(loweringContext, schema, comp, flattenedAllOfEntry.At)
		diags = append(diags, addUseBoundPendingKeeps(loweringContext, pendingKeeps, site, flattenedAllOfEntry.Node, flattenedAllOfEntry.At)...)
	}
	return diags
}
