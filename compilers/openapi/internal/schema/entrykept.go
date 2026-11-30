// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"bytes"
	"encoding/json/jsontext"
	"slices"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// keptEntry is what one inline allOf entry keeps verbatim beside what its
// position lowered to (docs/compilers/openapi.md#allof-inline-residue): each
// keyword nothing read, claimed under the key and reason it has beside the
// allOf, the entry whole where a keyword of it is read against the rest of it,
// and the node's ledger settling what another writer writes alike or otherwise
// (annotation.KeptKeywordClaims).
type keptEntry struct {
	entry allOfEntry
	// residue is what the entry writes that nothing read, in the order written.
	residue []string
	// own is what of residue the entry keeps: residue less what a rule
	// consumes.
	own []string
	// validation is what of own is a union of validation logic
	// (entryUnionReason).
	validation []string
	// whole is why the entry is kept whole for a cause read before lowering,
	// keptApart where none is.
	whole wholeCause
	// folded says the entry folds what its conjuncts agree on, beside what it
	// keeps (allOfEntryFolding).
	folded bool
	// reason is what the entry kept whole is kept as, the reason its claims
	// share once the node settles, for its report.
	reason ir.UnmodeledReason
	// numberText says the position's own node carries a number as text, whose
	// Constraints hold no value bound own keeps (keepTextBounds).
	numberText bool
	// carried keeps each keyword the carrier holding the position has no field
	// for, as it keeps its own, nil at a node.
	carried CarrierKeepers
	// unionWhy says why a union the entry keeps is no variant's, as the same
	// union written beside the allOf says it (lowerCoDeclaredUnion), "" where
	// the entry's position composes.
	unionWhy string
	// setsApart says the position's value sets share no member, which its one
	// warning reports, so the entry's own reports name none of them.
	setsApart bool
	// passedOverAt is the position whose elected const passes over an enum the
	// entry writes, reported there as the same enum written beside it is, ""
	// where no const is elected.
	passedOverAt jsontext.Pointer
}

// CarrierKeepers keep, by keyword, what a carrier has no field for, written by
// schema at pointer, on unmodeled, as the carrier keeps its schema's own.
type CarrierKeepers map[string]func(unmodeled *ir.Unmodeled, schema *statement.Schema, pointer jsontext.Pointer) []ir.Diagnostic

// keeps reports whether k keeps anything.
func (k keptEntry) keeps() bool { return k.keptWhole() || len(k.own) > 0 }

// keptWhole reports whether k is kept whole for a cause read before lowering,
// holding what its entry writes (annotation.KeptEntry.KeptWhole).
func (k keptEntry) keptWhole() bool { return k.whole != keptApart }

// wholeCause is why an inline allOf entry is kept whole.
type wholeCause uint8

const (
	// keptApart marks an entry keeping each keyword under its own key.
	keptApart wholeCause = iota
	// keptWholeBecauseOfClosure marks one writing a closure the position does
	// not type, or an unevaluated keyword: each reads the keywords beside it in
	// the entry.
	keptWholeBecauseOfClosure
	// keptWholeBecauseAllOfNotFlattened marks one whose own allOf is not
	// flattened: past the flattening depth, or empty.
	keptWholeBecauseAllOfNotFlattened
	// keptWholeBecauseReadAgainstAnotherBase marks one reading a relative
	// reference against another base than the position does.
	keptWholeBecauseReadAgainstAnotherBase
	// keptWholeBecauseConjunctsDisagree marks one writing what folds, which
	// another conjunct writes otherwise (foldingAllOfEntries).
	keptWholeBecauseConjunctsDisagree
	// keptWholeBecauseKeywordCannotShareEntry marks one keeping a keyword
	// another conjunct writes otherwise, which one entry under that keyword
	// cannot hold.
	keptWholeBecauseKeywordCannotShareEntry
)

// entryKeeps decides what each inline entry of comp, the allOf schema writes,
// keeps of what residueOf says it left unread, by index: nothing where that is
// nothing a rule does not consume, else each keyword, the entry whole where
// wholeCauseOf names a cause, closure naming a keyword the position types no
// closure from. allOfEntryFoldingValue is schema's folding, nil where its allOf
// does not decide. What another writer of the node writes otherwise the
// node's ledger settles (annotation.KeptKeywordClaims).
func entryKeeps(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition, residueOf func(int) []string,
	allOfEntryFoldingValue allOfEntryFolding, closure func(string) bool,
) []keptEntry {
	out := make([]keptEntry, len(comp.entries))
	for i := range comp.entries {
		out[i] = keptEntry{entry: comp.entries[i], residue: withDraftDependencies(loweringContext, schema, comp, i, residueOf(i))}
		kept := keptOf(loweringContext, out[i])
		if len(kept) == 0 {
			continue
		}
		out[i].whole = wholeCauseOf(loweringContext, comp, i, out[i].residue, allOfEntryFoldingValue, closure, kept)
		out[i].folded = allOfEntryFoldingValue.entryFoldsIntoPosition != nil && allOfEntryFoldingValue.entryFoldsIntoPosition[i]
		out[i].own = kept
		for _, key := range kept {
			if (key == "oneOf" || key == "anyOf") && entryUnionReason(loweringContext, schema, comp, i) == ir.ReasonValidationOnly {
				out[i].validation = append(out[i].validation, key)
			}
		}
	}
	return out
}

// withDraftDependencies returns residue, what the entry at index i of comp
// leaves unread, with the `dependencies` it writes where foldsNoDependencies
// says that does not fold: kept, it is held against the position's as any
// keyword two conjuncts keep is.
func withDraftDependencies(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition, i int, residue []string) []string {
	bs := comp.entries[i].schema.Schema
	if !hasKey(bs, "dependencies") || slices.Contains(residue, "dependencies") || !foldsNoDependencies(loweringContext, schema, comp.pointer) {
		return residue
	}
	return unmergedEntryKeys(bs, func(key string) bool { return key != "dependencies" && !slices.Contains(residue, key) })
}

// foldsNoDependencies reports whether schema, written at pointer, writes a
// `dependencies` its own dialect does not define, kept as a key no dialect
// defines under openapi:dependencies. An allOf entry naming a draft that
// defines the keyword keeps its own under that same key, so the entry's does
// not fold beside it: one key of one node holds one value
// (docs/compilers/openapi.md#allof-inline-residue).
func foldsNoDependencies(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) bool {
	return hasKey(schema, "dependencies") && writesUnknown(loweringContext, schema, "dependencies", pointer)
}

// keptOf is what of keptEntryValue's residue a rule does not consume
// (consumedByRule): what the entry keeps, whole or apart.
func keptOf(loweringContext lowering.Ctx, keptEntryValue keptEntry) []string {
	if len(keptEntryValue.residue) == 0 {
		return nil
	}
	bs := keptEntryValue.entry.schema.Schema
	return slices.DeleteFunc(slices.Clone(keptEntryValue.residue), func(key string) bool {
		return consumedByRule(loweringContext, bs, key, keptEntryValue.entry.pointer)
	})
}

// consumedByRule reports whether key, a key bs writes at pointer, is one the
// dialect reads as a target or drops, beside an allOf and on its entry alike:
// one scoped to its own object (specrules.KeywordReachOf) that says nothing of
// the instance (statement.ReadBeside), a comment, an anchor or the schemas a
// reference reaches, but where the dialect bs is read in defines no such
// keyword (docs/compilers/openapi.md#dialect-keywords).
func consumedByRule(loweringContext lowering.Ctx, bs *statement.Schema, key string, pointer jsontext.Pointer) bool {
	written, ok := bs.Key(key)
	if !ok || rulesOf(loweringContext, bs).KeywordReachOf(key) != specrules.KeywordReachOwnObject || statement.ReadBeside(written, "") {
		return false
	}
	return !writesUnknown(loweringContext, bs, key, pointer)
}

// wholeCauseOf returns why the inline entry at index i of comp, leaving residue
// unread, of which it keeps kept, is kept whole for a cause read before
// lowering, and keptApart where none is: a keyword another writer keeps
// otherwise the node's ledger settles.
func wholeCauseOf(loweringContext lowering.Ctx, comp allOfComposition, i int, residue []string, allOfEntryFoldingValue allOfEntryFolding,
	closure func(string) bool, kept []string,
) wholeCause {
	entry := comp.entries[i]
	switch {
	case slices.ContainsFunc(residue, closure) || slices.ContainsFunc(residue, scopedConstraint(rulesOf(loweringContext, entry.schema.Schema))):
		return keptWholeBecauseOfClosure
	case entry.capped || slices.Contains(residue, "allOf"):
		return keptWholeBecauseAllOfNotFlattened
	case allOfEntryFoldingValue.rebased != nil && allOfEntryFoldingValue.rebased[i] || readsElsewhere(loweringContext, comp, entry, kept):
		return keptWholeBecauseReadAgainstAnotherBase
	case entry.schema.Ref == nil && !allOfEntryFoldingValue.foldsWhole(i) && disagreed(loweringContext, entry.schema.Schema, residue):
		return keptWholeBecauseConjunctsDisagree
	default:
		return keptApart
	}
}

// failedRef reports whether allOfEntryValue is a $ref entry whose reference
// lands on no schema, as resolveSchemaRef finds, a loop of $refs among them: no
// node stands for it, so nothing reads what it writes.
func failedRef(loweringContext lowering.Ctx, allOfEntryValue allOfEntry) bool {
	return allOfEntryValue.schema.Ref != nil && !namesReferent(loweringContext, allOfEntryValue.schema)
}

// failedRefResidue is what the $ref entry e writes that nothing reads, in the
// order written, where its reference names nothing, else nil: every keyword
// beside the reference but `required`, which the composition's members read
// (compositionRequired). Where the reference resolves, its target's alias homes
// the keywords beside it (fillRefEntry).
func failedRefResidue(loweringContext lowering.Ctx, allOfEntryValue allOfEntry) []string {
	if !failedRef(loweringContext, allOfEntryValue) {
		return nil
	}
	keyword, _ := refSpelling(allOfEntryValue.schema)
	return unmergedEntryKeys(allOfEntryValue.schema.Schema, func(key string) bool { return key == keyword || key == "required" })
}

// scopedConstraint returns whether a keyword, read with rules, constrains the
// instance and is scoped to its own object (specrules.KeywordReachOf): an
// unevaluated one, which on an entry holds the instance to what that entry
// alone evaluates. Identifiers and comments are scoped so too and constrain
// nothing, and a key the rows do not define is kept where written.
func scopedConstraint(rules specrules.SchemaRules) func(string) bool {
	return func(keyword string) bool {
		switch specrules.SlotOf(keyword) {
		case specrules.SlotResource, specrules.SlotNotes, specrules.SlotUnknown:
			return false
		default:
			return (rules.Defines(keyword) || rules.Later(keyword)) && rules.KeywordReachOf(keyword) == specrules.KeywordReachOwnObject
		}
	}
}

// readsElsewhere reports whether a keyword the inline entry allOfEntryValue of
// comp keeps, of residue, writes a relative reference at any depth, read
// against another base than the position's: an identifier at or above the entry
// names another URI (underID, readsAtPosition), so the reference, kept apart
// from that identifier, would name another schema. What the entry merges in
// place is lowered where it is written, against its own base.
func readsElsewhere(loweringContext lowering.Ctx, comp allOfComposition, allOfEntryValue allOfEntry, residue []string) bool {
	bs := allOfEntryValue.schema.Schema
	if !underID(allOfEntryValue, bs, idWrappers(comp)) {
		return false
	}
	return slices.ContainsFunc(residue, func(key string) bool {
		raw, err := annotation.RawFromNode(keyNode(bs, key))
		return err != nil || annotation.WritesReference(raw)
	}) && !readsAtPosition(loweringContext, allOfEntryValue)
}

// entryUnionReason is the reason the oneOf or anyOf the inline entry at index i
// of comp, the allOf schema writes, is kept under, as the union beside schema
// would be: validation logic where its branches declare no shape against
// schema, and degraded where they do or the union shares no kind with the rest
// (docs/compilers/openapi.md#union-beside-structure). Where schema refines to
// no union, each kept union is judged with the others, as beside schema
// (keptUnion).
func entryUnionReason(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition, i int) ir.UnmodeledReason {
	holder := comp.entries[i].schema.Schema
	choice := holder.ChoiceKeywords()
	sets := [][]statement.Subschema{choice.OneOf, choice.AnyOf}
	if refinesToNoUnion(loweringContext, schema) {
		sets = entryUnionSets(comp)
	}
	if unionApart(loweringContext, schema, comp, i) || setsDeclareShape(loweringContext, schema, holder, sets...) ||
		keptWithElected(loweringContext, schema, comp.pointer) || pairedWithNullOnly(loweringContext, schema) {
		return ir.ReasonDegradedLowering
	}
	return ir.ReasonValidationOnly
}

// refinesToNoUnion reports whether schema, writing no union, refines to a
// principal writing none, so every union its entries write is kept beside it.
func refinesToNoUnion(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	decision := decisionOf(loweringContext, schema)
	if !decision.refines || declaresUnion(schema) {
		return false
	}
	return decision.principalAt < 0 || !declaresUnion(entryStatement(loweringContext, schema, decision.principalAt).Schema)
}

// entryUnionSets returns the branch sets of every union comp's inline entries
// write, in order.
func entryUnionSets(comp allOfComposition) [][]statement.Subschema {
	var sets [][]statement.Subschema
	for _, entry := range comp.entries {
		if entry.schema.Ref != nil {
			continue
		}
		choice := entry.schema.ChoiceKeywords()
		sets = append(sets, choice.OneOf, choice.AnyOf)
	}
	return sets
}

// pairedWithNullOnly reports whether schema refines to the union one inline
// entry of its allOf writes, of a pair (electsOneOfPair), every branch of which
// is a null branch: the position lowers as null alone, which keeps the union
// passed over as degraded_lowering, as the same two beside the allOf do, a body
// beside them or none (docs/compilers/openapi.md#union-null-only).
func pairedWithNullOnly(loweringContext lowering.Ctx, schema *statement.Schema) bool {
	return electsOneOfPair(loweringContext, schema) && allNullUnion(loweringContext, schema, entryStatement(loweringContext, schema, decisionOf(loweringContext, schema).principalAt).Schema)
}

// keptWithElected reports whether schema, written at pointer, elects the union
// an entry of its allOf writes and keeps it whole on that entry, as the shapes
// of docs/compilers/openapi.md#union-beside-structure do, which keep every
// other union as they keep that one, as degraded_lowering, as beside the allOf.
func keptWithElected(loweringContext lowering.Ctx, schema *statement.Schema, pointer jsontext.Pointer) bool {
	unionAt, _, distributed := entryUnion(loweringContext, schema, pointer)
	return unionAt.holder != nil && !distributed
}

// unionApart reports whether the oneOf and anyOf the inline entry at index i of
// comp writes, with those other inline entries write where schema writes none,
// share no kind with what the rest of schema, the schema writing comp, admits,
// the entries' other keywords among it: no instance satisfies them together, as
// admissionReader.conjuncts reads two unions beside the allOf. A read cut short
// says no.
func unionApart(loweringContext lowering.Ctx, schema *statement.Schema, comp allOfComposition, i int) bool {
	admissionReader := newAdmissionReader(loweringContext)
	bs := comp.entries[i].schema.Schema
	union := unionsIn(&admissionReader, bs)
	rest := admissionReader.written(schema, admissionReader.nullable).and(admissionReader.written(bs, admissionReader.nullable))
	if declaresUnion(schema) {
		rest = rest.and(unionsIn(&admissionReader, schema))
	}
	for j, entry := range comp.entries {
		switch {
		case j == i || !stated(entry.schema.Schema):
		case entry.schema.Ref != nil:
			rest = rest.and(admissionReader.of(entry.schema))
		case !declaresUnion(schema) && declaresUnion(entry.schema.Schema):
			// Unions on two entries are read together, as two beside the
			// allOf are (unionAside).
			union = union.and(unionsIn(&admissionReader, entry.schema.Schema))
			rest = rest.and(admissionReader.written(entry.schema.Schema, admissionReader.nullable))
		default:
			rest = rest.and(inlineConjunct(&admissionReader, entry.schema.Schema))
		}
	}
	return !admissionReader.incomplete() && rest.reachable() && union.kinds&^kindNull != 0 && rest.kinds&union.kinds == 0
}

// claimKeptEntry claims what keptEntryValue, an inline entry of comp written
// as role says it stands to the position, keeps beside what the allOf lowered
// to, shape: the entry, kept whole where its cause or the node's ledger says,
// reported by report, and each keyword it keeps, as written flat
// (claimOwnKeywords), warn turning the report of what has no home into a
// warning.
func claimKeptEntry(loweringContext lowering.Ctx, ts *compile.Types, claims *annotation.KeptKeywordClaims, comp allOfComposition,
	keptEntryValue keptEntry, role annotation.WritingRole, shape string, warn bool, report func(keptEntry) ir.Diagnostic,
) []ir.Diagnostic {
	if !keptEntryValue.keeps() {
		return nil
	}
	site := entrySiteAt(comp, keptEntryValue.entry.pointer, role)
	claims.AddEntry(keptEntrySite(loweringContext, ts, comp, keptEntryValue, site, report))
	var own annotation.KeptKeywordClaims
	diags := claimOwnKeywords(loweringContext, ts, &own, site, keptEntryValue, shape, warn)
	own.AsOneReading()
	claims.Join(own)
	return diags
}

// keptEntrySite is the entry keptEntryValue of comp, written at site, as the
// node's ledger holds it: the entry as written, no entry where no JSON holds
// it, and the reports of what its key holds, whole (report, naming every
// keyword it holds) or apart (otherwiseReport).
func keptEntrySite(loweringContext lowering.Ctx, ts *compile.Types, comp allOfComposition, keptEntryValue keptEntry, site annotation.WritingSite,
	report func(keptEntry) ir.Diagnostic,
) annotation.KeptEntry {
	entry := keptEntryValue.entry
	whole, dropped := renderedWhole(entry.schema.Node)
	return annotation.KeptEntry{
		Site: site, Whole: whole, Provenance: loweringContext.Place().At(entry.pointer), KeptWhole: keptEntryValue.keptWhole(),
		AgainstKept: failedRef(loweringContext, entry),
		ReportWhole: func(held []string, reason ir.UnmodeledReason) []ir.Diagnostic {
			told := keptEntryValue
			told.residue = slices.DeleteFunc(heldOf(keptEntryValue, held), func(keyword string) bool {
				return slices.Contains(dropped, jsontext.Pointer("").AppendToken(keyword))
			})
			if !told.keptWhole() {
				if keptEntryValue.setsApart {
					// What collides is a value set, which the one warning reports.
					return droppedOf(loweringContext, entry.pointer, dropped)
				}
				told.whole = keptWholeBecauseKeywordCannotShareEntry
			}
			told.reason = reason
			diags := append([]ir.Diagnostic{report(told)}, routesKept(loweringContext, ts, entry.schema.Schema, held, entry.pointer)...)
			return append(diags, droppedOf(loweringContext, entry.pointer, dropped)...)
		},
		ReportApart: func(apart []string) []ir.Diagnostic {
			return append([]ir.Diagnostic{otherwiseReport(loweringContext, comp, apart, entry.pointer)},
				routesKept(loweringContext, ts, entry.schema.Schema, apart, entry.pointer)...)
		},
	}
}

// renderedWhole renders node, an entry kept whole, but each vendor extension
// no JSON holds, which it leaves out, returning their pointers from node: nil
// where no JSON holds the rest, or nothing is left of it.
func renderedWhole(node *yaml.Node) (ir.RawValue, []jsontext.Pointer) {
	whole, dropped, err := annotation.RenderDroppingExtensions(node)
	if err != nil || len(dropped) > 0 && bytes.Equal(whole, []byte("{}")) {
		return nil, dropped
	}
	return whole, dropped
}

// droppedOf reports each vendor extension of dropped, pointers from the entry
// written at pointer, left out of it (annotation.ExtensionDroppedDiag).
func droppedOf(loweringContext lowering.Ctx, pointer jsontext.Pointer, dropped []jsontext.Pointer) []ir.Diagnostic {
	diags := make([]ir.Diagnostic, 0, len(dropped))
	for _, at := range dropped {
		diags = append(diags, annotation.ExtensionDroppedDiag(loweringContext.Place().At(pointer+at)))
	}
	return diags
}

// heldOf returns the keywords an entry kept whole holds, what keptEntryValue
// leaves unread and the keywords its writers claimed, in the order written.
func heldOf(keptEntryValue keptEntry, held []string) []string {
	out := slices.Clone(keptEntryValue.residue)
	order := keptEntryValue.entry.schema.Schema
	for _, keyword := range held {
		if !slices.Contains(out, keyword) && keyIndex(order, keyword) < len(order.Keys) {
			out = append(out, keyword)
		}
	}
	slices.SortStableFunc(out, func(a, b string) int { return keyIndex(order, a) - keyIndex(order, b) })
	return out
}

// keyIndex is the index of keyword among the keys schema writes, past every
// one where it writes none.
func keyIndex(schema *statement.Schema, keyword string) int {
	if i := slices.IndexFunc(schema.Keys, func(key statement.Key) bool { return key.Name == keyword }); i >= 0 {
		return i
	}
	return len(schema.Keys)
}

// otherwiseReport reports the keywords apart, which an inline entry of comp
// the position lowers from, written at pointer, writes otherwise than another
// writer keeps them, kept under its entry's key, which every carrier's key
// ends in, so the report names the entry's path. It names those writers as
// written: the keywords beside the allOf, where they write one, else its
// other entries.
func otherwiseReport(loweringContext lowering.Ctx, comp allOfComposition, apart []string, pointer jsontext.Pointer) ir.Diagnostic {
	position, entry := heldAt(loweringContext, comp.pointer).Schema, heldAt(loweringContext, pointer).Schema
	written := func(key string) bool { return hasKey(position, boundUnitOf(entry, key)) }
	beside := slices.ContainsFunc(apart, written)
	elsewhere := slices.ContainsFunc(apart, func(key string) bool { return !written(key) })
	writers, differ := "the keywords beside "+comp.subject(), "otherwise than"
	switch {
	case !beside:
		writers, differ = "the other entries of "+comp.subject(), "differently from"
	case elsewhere:
		writers += " and its other entries"
	}
	return loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
		"%s write %s %s this inline entry, and one Unmodeled entry under a keyword holds one value; the entry's are "+
			"kept verbatim under Unmodeled under the key naming it, %s, the rest of it lowered",
		writers, strings.Join(apart, ", "), differ, comp.entryPath(pointer))
}

// boundUnitOf returns the keyword key, written on schema, settles with: the
// bound a boolean exclusive flag modifies (boundModifiedBy), which writes it
// as one unit, and key itself for any other.
func boundUnitOf(schema *statement.Schema, key string) string {
	if node := keyNode(schema, key); node != nil {
		if bound := boundModifiedBy(key, node); bound != "" {
			return keptKeyword(bound)
		}
	}
	return key
}

// claimOwnKeywords claims each keyword of k.own, written at site, under its
// own key and the reason its slot gives, reported as beside the allOf: an
// unknown, content, dialect, residue or dynamic reference keyword at the
// keyword, a vendor extension in no finding, validation logic as the
// validation-only reader keeps it, and the rest in one finding at the entry
// (recordEntryUnhomed).
func claimOwnKeywords(loweringContext lowering.Ctx, ts *compile.Types, claims *annotation.KeptKeywordClaims, site annotation.WritingSite,
	keptEntryValue keptEntry, shape string, warn bool,
) []ir.Diagnostic {
	bs, at := keptEntryValue.entry.schema.Schema, keptEntryValue.entry.pointer
	var kept ir.Unmodeled
	var diags []ir.Diagnostic
	var unknown, unhomed, text, logic []string
	dialect := dialectIn(loweringContext.Rules().At(loweringContext.Position(at)), bs)
	logical := validationOnlyKeys(loweringContext, bs, at, dialect)
	for _, key := range keptEntryValue.own {
		switch twin := TwinKeyword(loweringContext, bs, key); {
		case keptEntryValue.numberText && slices.Contains(valueConstraintKeywords, key):
			text = append(text, key)
		case annotation.DialectKeyword(twin):
			diags = append(diags, annotation.KeepDialectKeyword(&kept, bs, key, at, loweringContext.Place(), dialect)...)
		case strings.HasPrefix(key, "x-"):
			_, keptDiags := preserveSchemaKeyword(loweringContext, &kept, bs, key, ir.ReasonVendorExtension, at)
			diags = append(diags, keptDiags...)
		case logical[key]:
			logic = append(logic, key)
		case keptEntryValue.carried[key] != nil:
			diags = append(diags, keptEntryValue.carried[key](&kept, bs, at)...)
		case slices.Contains(residueKeywords, key):
			diags = append(diags, recordResidueKeyword(loweringContext, &kept, bs, key, at)...)
		case keptEntryValue.setsApart && (key == "enum" || key == "const"):
			_, keptDiags := preserveSchemaKeyword(loweringContext, &kept, bs, key, ir.ReasonDegradedLowering, at)
			diags = append(diags, keptDiags...)
		case writesUnknown(loweringContext, bs, key, at):
			unknown = append(unknown, key)
		default:
			unhomed = append(unhomed, keptEntryValue.claimElsewhere(loweringContext, &kept, &diags, key)...)
		}
	}
	diags = append(diags, keepUnknownOf(loweringContext, &kept, bs, unknown, at)...)
	diags = append(diags, keepValidationOnly(loweringContext, &kept, bs, logic, at, dialect)...)
	diags = claimKeptAs(loweringContext, claims, site, kept, diags, keptAsResidue)
	diags = append(diags, claimKeeping(loweringContext, claims, site, bs, keeping{keys: text, reason: ir.ReasonNoIRHome,
		keep: func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
			return keepTextBounds(loweringContext, unmodeled, bs, keys, at)
		}})...)
	where := namesOf(keptEntryValue.entry).where
	unhomedKeeping := keeping{keys: unhomed, reason: ir.ReasonDegradedLowering, keep: func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
		return recordEntryUnhomed(loweringContext, ts, unmodeled, keptEntryValue.entry, keys, shape, where, warn)
	}}
	if !warn {
		unhomedKeeping.keepAtPosition = func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic {
			return recordEntryUnhomed(loweringContext, ts, unmodeled, keptEntryValue.entry, keys, shape, "", false)
		}
	}
	return append(diags, claimKeeping(loweringContext, claims, site, bs, unhomedKeeping)...)
}

// claimElsewhere keeps on kept what key, a keyword k keeps, is
// kept as by a keeper of its own, its reports appended to diags: content
// vocabulary, an enum its own election passes over, a union of validation
// logic and a dynamic reference. It returns
// key where no such keeper keeps it, for the report of what has no home.
func (k keptEntry) claimElsewhere(loweringContext lowering.Ctx, kept *ir.Unmodeled, diags *[]ir.Diagnostic, key string) []string {
	bs, at := k.entry.schema.Schema, k.entry.pointer
	switch {
	case key == "enum" && passesOverEnum(bs):
		*diags = append(*diags, recordSkippedFamilies(loweringContext, nil, kept, bs, dispatch{won: "const", skipped: []string{"enum"}}, at)...)
	case key == "enum" && k.passedOverAt != "":
		reports := recordSkippedFamilies(loweringContext, nil, kept, bs, dispatch{won: "const", skipped: []string{"enum"}}, at)
		for i := range reports {
			if reports[i].Provenance.Pointer == at {
				reports[i].Provenance = loweringContext.Place().At(k.passedOverAt)
			}
		}
		*diags = append(*diags, reports...)
	case slices.Contains(contentKeywords, key):
		*diags = append(*diags, keepContentKeyword(loweringContext, kept, bs, key, at, noEncodingField)...)
	case slices.Contains(k.validation, key):
		*diags = append(*diags, preserveValidationOnlyKeyword(loweringContext, kept, bs, key, at)...)
	case unionKeyword(key) && k.unionWhy != "":
		*diags = append(*diags, keepEntryUnion(loweringContext, kept, bs, key, at, k.unionWhy)...)
	case key == "$dynamicRef" || key == "$recursiveRef":
		*diags = append(*diags, keepEntryDynamicRef(loweringContext, kept, bs, key, at)...)
	default:
		return []string{key}
	}
	return nil
}

// validationOnlyKeys returns the keywords the validation-only reader keeps of
// bs, written at pointer in dialect, as written beside an allOf.
func validationOnlyKeys(loweringContext lowering.Ctx, bs *statement.Schema, pointer jsontext.Pointer, dialect annotation.Dialect) map[string]bool {
	written := make([]string, 0, len(bs.Keys))
	for _, key := range bs.Keys {
		written = append(written, key.Name)
	}
	kept, _, _ := annotation.ValidationOnlyOf(bs, written, pointer, loweringContext.Place(), dialect)
	out := map[string]bool{}
	for key := range kept {
		for _, keyword := range annotation.ValidationOnlyKeywordsOf(key) {
			out[keyword] = true
		}
	}
	return out
}

// keepValidationOnly keeps on kept the validation logic of logic, keywords bs
// writes at pointer in dialect, as the validation-only reader keeps it beside
// an allOf, recording what no JSON holds as a discarded site.
func keepValidationOnly(loweringContext lowering.Ctx, kept *ir.Unmodeled, bs *statement.Schema, logic []string, pointer jsontext.Pointer,
	dialect annotation.Dialect,
) []ir.Diagnostic {
	if len(logic) == 0 {
		return nil
	}
	logical, unpreserved, diags := annotation.ValidationOnlyOf(bs, logic, pointer, loweringContext.Place(), dialect)
	recordDiscardedSites(loweringContext, unpreserved)
	*kept = annotation.MergeUnmodeled(*kept, logical)
	return diags
}

// besideRef reports whether allOfEntryValue is what an allOf entry writing a
// $ref beside other keys writes beside it (statement.Schema.WrittenBeside): a
// conjunct of its own, kept as an inline entry's is
// (docs/compilers/openapi.md#allof-classification), though no inline entry.
func besideRef(allOfEntryValue allOfEntry) bool {
	return allOfEntryValue.schema.WrittenBeside != nil
}

// entryNames is how a report names an allOf entry: at the head of a sentence
// (lead), as the entry it is about (this), as what it keeps (kept), and as
// where a keyword it keeps is written (where).
type entryNames struct{ lead, this, kept, where string }

// namesOf returns how a report names e: as an inline entry, or as the
// conjunct written beside its $ref where it is one (besideRef), which holds
// every keyword an entry writes beside a $ref, one naming nothing included.
func namesOf(allOfEntryValue allOfEntry) entryNames {
	if besideRef(allOfEntryValue) {
		return entryNames{lead: "conjunct beside this allOf entry's $ref", this: "the conjunct beside this $ref",
			kept: "the conjunct", where: "beside this $ref"}
	}
	return entryNames{lead: "inline allOf entry", this: "this inline entry", kept: "the entry", where: "on this inline entry"}
}

// keepEntryUnion keeps the union keyword an inline entry bs at pointer writes
// verbatim on unmodeled, as degraded_lowering, and reports it as the same union
// written beside the allOf is reported, why saying why it is no variant's.
func keepEntryUnion(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, bs *statement.Schema, keyword string, pointer jsontext.Pointer, why string) []ir.Diagnostic {
	kept, diags := preserveSchemaKeyword(loweringContext, unmodeled, bs, keyword, ir.ReasonDegradedLowering, pointer)
	if !kept {
		return diags
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
		"%s%s; union branches kept verbatim under Unmodeled", coDeclaredUnionWhyPrefix, why))
}

// keepEntryDynamicRef keeps the dynamic reference keyword the inline entry bs
// at pointer writes verbatim on unmodeled, as degraded_lowering, and reports it
// at the keyword, as recordUnexpandedDynamicRef reports one beside the allOf:
// no entry expands one, as it is a conjunct the IR cannot intersect with the
// rest.
func keepEntryDynamicRef(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, bs *statement.Schema, keyword string, pointer jsontext.Pointer) []ir.Diagnostic {
	kept, diags := preserveSchemaKeyword(loweringContext, unmodeled, bs, keyword, ir.ReasonDegradedLowering, pointer)
	if !kept {
		return diags
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer+ids.Ptr(keyword),
		"%s, read as an entry of this allOf, was not expanded because it is written beside another conjunct, which "+
			"the IR cannot intersect with it; it is kept verbatim under Unmodeled", keyword))
}

// keepUnknownOf keeps the keywords of keys, each one bs, the schema at pointer,
// writes that PreserveUnknownKeywords keeps (writesUnknown), as it keeps them,
// and none of the others bs writes.
func keepUnknownOf(loweringContext lowering.Ctx, unmodeled *ir.Unmodeled, bs *statement.Schema, keys []string, pointer jsontext.Pointer) []ir.Diagnostic {
	if len(keys) == 0 {
		return nil
	}
	var others []string
	for _, key := range bs.Keys {
		if !slices.Contains(keys, key.Name) {
			others = append(others, key.Name)
		}
	}
	undefined := slices.DeleteFunc(undefinedKeywords(loweringContext, bs), func(key string) bool { return !slices.Contains(keys, key) })
	unpreserved, diags := annotation.UnknownKeywordsIn(unmodeled, bs, pointer, loweringContext.Place(), others...)
	recordDiscardedSites(loweringContext, unpreserved)
	return append(diags, annotation.UndefinedKeywordsIn(unmodeled, bs, undefined, pointer, loweringContext.Place())...)
}

// recordEntryUnhomed keeps each of unhomed, keywords the entry e writes that
// no home the position lowered to, shape, holds, as degraded_lowering
// (keepUnreadKeys), and reports them in one finding at the entry, where says how
// they are written: a warning where warn says e declares a type no object is,
// which the composed model asserts it is. A where of "" words them as written
// beside the allOf (recordUnread), for keywords several entries keep alike,
// which the node reports at its position.
func recordEntryUnhomed(loweringContext lowering.Ctx, ts *compile.Types, unmodeled *ir.Unmodeled, allOfEntryValue allOfEntry, unhomed []string,
	shape, where string, warn bool,
) []ir.Diagnostic {
	kept, diags := keepUnreadKeys(loweringContext, ts, unmodeled, allOfEntryValue.schema.Schema, unhomed, allOfEntryValue.pointer)
	if len(kept) == 0 {
		return diags
	}
	if where == "" {
		return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, allOfEntryValue.pointer, unreadReport, shape, strings.Join(kept, ", ")))
	}
	if warn {
		return append(diags, loweringContext.DiagAt(ir.SeverityWarning, diag.UnsatisfiableSchema, allOfEntryValue.pointer,
			"%s declares a type that is not an object, which the composed model asserts it is; "+
				"%s, written on it, kept verbatim under Unmodeled", namesOf(allOfEntryValue).lead, strings.Join(kept, ", ")))
	}
	return append(diags, loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, allOfEntryValue.pointer,
		"this allOf lowered to %s, which has no home for %s written %s; kept verbatim under Unmodeled",
		shape, strings.Join(kept, ", "), where))
}

// wholeWhy words why keptEntryValue is kept whole where its cause says so
// whatever the position lowered to, and is "" where the caller's own wording
// says it.
func wholeWhy(keptEntryValue keptEntry) string {
	names := namesOf(keptEntryValue.entry)
	switch keptEntryValue.whole {
	case keptWholeBecauseReadAgainstAnotherBase:
		return "this " + names.lead + " reads its $refs against another base than the position does, as an " +
			"identifier at or above it names another URI, so nothing it writes folds or is kept apart; " + names.kept +
			" (" + strings.Join(keptEntryValue.residue, ", ") + ") is kept verbatim under Unmodeled"
	case keptWholeBecauseConjunctsDisagree:
		return disagreedWhy(keptEntryValue.residue, names, keptEntryValue.folded)
	case keptWholeBecauseKeywordCannotShareEntry:
		return "another conjunct of this allOf writes a keyword " + names.this + " keeps otherwise, and one Unmodeled entry " +
			"under that keyword holds one value; " + names.kept + " (" + strings.Join(keptEntryValue.residue, ", ") +
			") is kept verbatim under Unmodeled"
	default:
		return ""
	}
}

// wholeCode is the code a report of keptEntryValue, kept whole, takes: the one
// a validation-only keyword's takes where its reason is that, as each of its
// keywords would draw, else the one of a degraded lowering.
func wholeCode(keptEntryValue keptEntry) string {
	if keptEntryValue.reason == ir.ReasonValidationOnly {
		return diag.ValidationOnlyKeyword
	}
	return diag.DegradedConstruct
}

// keepFailedRefs keeps beside the composed model m what the $ref entries of
// comp at the indices failed, each reference of which names nothing, write
// beside the reference: each keyword as an inline entry's is kept
// (entryKeeps), or the entry whole where one is. It returns the entries kept
// apart, whose references keepUncomposedRefs keeps. The failure itself is
// reported where the reference is written (fillRefEntry), so nothing here
// reports it again.
func keepFailedRefs(loweringContext lowering.Ctx, ts *compile.Types, claims *annotation.KeptKeywordClaims, comp allOfComposition, failed []int,
) ([]wholeRefEntry, []ir.Diagnostic) {
	diags := make([]ir.Diagnostic, 0, len(failed))
	var apart []wholeRefEntry
	for _, i := range failed {
		keptEntryValue := comp.kept[i]
		if !keptEntryValue.keptWhole() {
			apart = append(apart, wholeRefEntry{entry: keptEntryValue.entry})
		}
		diags = append(diags, claimKeptEntry(loweringContext, ts, claims, comp, keptEntryValue, annotation.WritesBeside, nodeShape(ir.KindModel), false,
			func(otherKeptEntry keptEntry) ir.Diagnostic {
				return loweringContext.DiagAt(ir.SeverityInfo, wholeCode(otherKeptEntry), otherKeptEntry.entry.pointer, "%s", failedRefWholeWhy(otherKeptEntry))
			})...)
	}
	return apart, diags
}

// failedRefWholeWhy words why the $ref entry keptEntryValue, naming nothing, is
// kept whole.
func failedRefWholeWhy(keptEntryValue keptEntry) string {
	return "this allOf entry's $ref names nothing, so nothing reads what it writes, and a keyword that reads the " +
		"others beside it, or that another conjunct writes otherwise, cannot be kept apart; the entry (" +
		strings.Join(keptEntryValue.residue, ", ") + ") is kept verbatim under Unmodeled"
}
