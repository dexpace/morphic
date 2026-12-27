// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/json/jsontext"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/merge"
	"github.com/dexpace/morphic/compilers/openapi/internal/reftable"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemaast"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/compilers/openapi/internal/specrules"
	"github.com/dexpace/morphic/compilers/openapi/internal/unmodeled"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/ir"
)

// patternCacheOf returns the run's shared ir.PatternCache so patternProperties
// and enum-bound checks compile each pattern at most once per run within
// ir.DefaultPatternCompileBudget.
func patternCacheOf(loweringContext schemactx.Context) *ir.PatternCache {
	stores := schemaRunStoresOf(loweringContext)
	if stores.patternCache == nil {
		cache := ir.NewPatternCache(ir.DefaultPatternCompileBudget)
		if table := loweringContext.Bindings().Table(); table != nil {
			total := 0
			for id := range table.DocumentCount() {
				total += len(table.Document(reftable.DocID(id)).Patterns)
			}
			if total > 0 {
				patterns := make([]string, 0, total)
				for id := range table.DocumentCount() {
					patterns = append(patterns, table.Document(reftable.DocID(id)).Patterns...)
				}
				cache.ReserveBudget(patterns)
			}
		}
		stores.patternCache = cache
	}
	return stores.patternCache
}

// enumBoundsReader returns the run's ir.ValueChecker backed by
// patternCacheOf so boundsRefuseEveryMember compiles each enum pattern once.
func enumBoundsReader(loweringContext schemactx.Context) *ir.ValueChecker {
	stores := schemaRunStoresOf(loweringContext)
	if stores.enumBoundsReader == nil {
		stores.enumBoundsReader = ir.NewValueChecker(nil, nil, nil, patternCacheOf(loweringContext))
	}
	return stores.enumBoundsReader
}

// ConstraintsOf returns the value constraints schema and flattenedEntries,
// written at pointer, write for the kinds takes and each conjunct's
// (conjunctTakes) name, nil where none are, and keeps on unmodeled what no
// field holds (docs/compilers/openapi.md#constraints). takes is what the node's
// frame decided its homes hold, or the kinds of its own bounds where it reads
// no flattened entry.
func ConstraintsOf(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, flattenedEntries []annotation.FlattenedAllOfEntry, pointer jsontext.Pointer, takes kindSet) (*ir.Constraints, []ir.Diagnostic) {
	cons, kept, reports := boundsKept(loweringContext, *keptMap, schema, flattenedEntries, pointer, takes)
	*keptMap = unmodeled.MergeUnmodeled(*keptMap, kept)
	return cons, reports.Diagnostics()
}

// boundsKept returns ConstraintsOf's constraints and what no field holds, each
// report paired with its key; a key held already holds is kept by none.
// Conjuncts intersect (merge.Constraints), and of two patterns the first
// conjunct's is taken, the position's own before an inline principal's
// (patternBeside).
func boundsKept(loweringContext schemactx.Context, held ir.Unmodeled, schema *schemaast.Schema, flattenedEntries []annotation.FlattenedAllOfEntry, pointer jsontext.Pointer,
	takes kindSet,
) (*ir.Constraints, ir.Unmodeled, unmodeled.KeptReports) {
	keepsPerConjunct := make([]conjunctKeeps, 1, 1+len(flattenedEntries))
	cons, reports := constraintsAt(loweringContext, &keepsPerConjunct[0].kept, schema, pointer, boundsFor(takes))
	keepsPerConjunct[0].reports, keepsPerConjunct[0].at = reports, pointer
	for _, flattenedAllOfEntry := range flattenedEntries {
		keeps := conjunctKeeps{at: flattenedAllOfEntry.At, beside: flattenedAllOfEntry.IsOuterPosition}
		flattenedConstraints, flattenedReports := constraintsAt(loweringContext, &keeps.kept, flattenedAllOfEntry.Node, flattenedAllOfEntry.At, boundsFor(conjunctTakes(takes, flattenedAllOfEntry.Node)))
		keeps.reports = flattenedReports
		keepsPerConjunct = append(keepsPerConjunct, keeps)
		if flattenedAllOfEntry.IsOuterPosition {
			cons = merge.Constraints(flattenedConstraints, cons)
			continue
		}
		cons = merge.Constraints(cons, flattenedConstraints)
	}
	kept, keptReports := keepsOnce(held, keepsPerConjunct)
	flattenedConjuncts := append([]annotation.FlattenedAllOfEntry{{Node: schema, At: pointer}}, flattenedEntries...)
	counts, countReports := keptCounts(loweringContext, flattenedConjuncts, takes)
	return cons, unmodeled.MergeUnmodeled(kept, counts), append(keptReports, countReports...)
}

// conjunctKeeps is what one conjunct of a node's bounds keeps of them, written
// at at, the position's own schema where beside says so, with the reports of
// its reading, each paired with its key.
type conjunctKeeps struct {
	kept    ir.Unmodeled
	reports unmodeled.KeptReports
	at      jsontext.Pointer
	beside  bool
}

// keepsOnce returns what keepsPerConjunct keep, each key kept and reported
// once, by the outermost conjunct, the position's own schema first, and a key
// held already holds by none; the reports stay in the order the conjuncts read.
func keepsOnce(held ir.Unmodeled, keepsPerConjunct []conjunctKeeps) (ir.Unmodeled, unmodeled.KeptReports) {
	order := make([]int, 0, len(keepsPerConjunct))
	for i, keeps := range keepsPerConjunct {
		if keeps.beside {
			order = append([]int{i}, order...)
			continue
		}
		order = append(order, i)
	}
	var kept ir.Unmodeled
	for _, i := range order {
		for _, key := range slices.Sorted(maps.Keys(keepsPerConjunct[i].kept)) {
			_, before := held[key]
			if _, again := kept[key]; before || again {
				keepsPerConjunct[i].reports = slices.DeleteFunc(keepsPerConjunct[i].reports, func(report unmodeled.KeptReport) bool { return report.Key == key })
				continue
			}
			unmodeled.KeepInto(&kept, key, keepsPerConjunct[i].kept[key].Value, keepsPerConjunct[i].kept[key].Reason, keepsPerConjunct[i].kept[key].Provenance)
		}
	}
	var reports unmodeled.KeptReports
	for _, keeps := range keepsPerConjunct {
		reports = append(reports, keeps.reports...)
	}
	return kept, reports
}

// modelTakes returns the kinds of takes whose value bounds a Model or a Map
// holds: an object's, the property counts. Any other bound applies to instances
// no such node admits, so it bounds nothing there and is kept on it verbatim
// (docs/compilers/openapi.md#constraints), as irverify's
// ir/constraint-type-mismatch requires.
func modelTakes(takes kindSet) kindSet {
	return takes & kindObject
}

// keepTextBounds keeps each of bounds, value bounds schema writes, verbatim on
// unmodeled under openapi:<keyword> with unimplemented, with an info at each, for
// a position whose value is text of another kind, root says which, so its
// Constraints hold none (boundRoot). Only the node or carrier holding the
// position's bounds keeps them.
func keepTextBounds(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, bounds []string, pointer jsontext.Pointer,
	root boundRoot,
) []ir.Diagnostic {
	var diags []ir.Diagnostic
	for _, keyword := range bounds {
		kept, keptDiags := keepSchemaKeyword(loweringContext, keptMap, schema, keyword, ir.ReasonUnimplemented, pointer)
		diags = append(diags, keptDiags...)
		if kept {
			diags = append(diags, textBoundKept(loweringContext, keyword, pointer, root))
		}
	}
	return diags
}

// keepTextBoundAs is keepTextBounds for one bound, keyword, kept under key.
func keepTextBoundAs(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, keyword, key string, pointer jsontext.Pointer,
	root boundRoot,
) []ir.Diagnostic {
	kept, diags := unmodeled.KeepNodeInto(keptMap, key, keyNode(schema, keyword), ir.ReasonUnimplemented, loweringContext.Place().At(jsonpointer.Append(pointer, keyword)))
	if kept {
		diags = append(diags, textBoundKept(loweringContext, keyword, pointer, root))
	}
	return diags
}

// textBoundKept reports keyword, a bound written at pointer of text of root's
// kind, kept verbatim (keepTextBounds).
func textBoundKept(loweringContext schemactx.Context, keyword string, pointer jsontext.Pointer, root boundRoot) ir.Diagnostic {
	return loweringContext.DiagAt(ir.SeverityInfo, diag.UnmodeledConstruct, jsonpointer.Append(pointer, keyword), "%s%s; kept verbatim under Unmodeled", keyword, root.boundsNone(keyword))
}

// keepIntersectedTextBound keeps intersectionValue, the value the conjuncts of
// the bound keyword intersect in that none of them writes, as keepTextBounds
// keeps a written one, with an info naming the value. Provenance points at
// pointer/keyword when schema itself writes keyword, otherwise at pointer so
// the pointer always resolves in the source document.
func keepIntersectedTextBound(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, keyword string, intersectionValue ir.RawValue,
	pointer jsontext.Pointer, root boundRoot,
) []ir.Diagnostic {
	at := pointer
	if hasKey(schema, keyword) {
		at = jsonpointer.Append(pointer, keyword)
	}
	unmodeled.KeepInto(keptMap, unmodeled.EntryKey("", keyword), intersectionValue, ir.ReasonUnimplemented, loweringContext.Place().At(at))
	return []ir.Diagnostic{loweringContext.DiagAt(ir.SeverityInfo, diag.UnmodeledConstruct, at,
		"%s%s; its writers intersect in %s, kept under Unmodeled", keyword, root.boundsNone(keyword), intersectionValue)}
}

// exclusiveIsBoolean reports whether schema spells an exclusive bound as a
// boolean modifying the bound beside it, the shape 3.0's rows and draft 4's
// give exclusiveMinimum, rather than as the bound itself. A keyword's shape is
// the dialect's, which a schema can name, so it is asked of the rows of where
// schema is (rulesOf), as the agreement reads a conjunct's bounds where it has
// schema alone. The exclusiveMaximum row agrees in every row set, so one answer
// reads both (specrules.TestSchemaRules_AnswerAsTheTableDoes).
func exclusiveIsBoolean(loweringContext schemactx.Context, schema *schemaast.Schema) bool {
	return rulesOf(loweringContext, schema).Takes("exclusiveMinimum", specrules.Boolean)
}

// constraintsAt reads what schema, written at pointer, bounds of the groups
// take names.
func constraintsAt(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, pointer jsontext.Pointer, take annotation.Bounds) (*ir.Constraints, unmodeled.KeptReports) {
	if !stated(schema) {
		return nil, nil
	}
	cons, kept, reports := annotation.Constraints(schema, take, exclusiveIsBoolean(loweringContext, schema), pointer, loweringContext.Place())
	*keptMap = unmodeled.MergeUnmodeled(*keptMap, kept)
	for i := range reports {
		reports[i].Diagnostic.Provenance = loweringContext.Place().At(pointer)
	}
	return cons, reports
}

// valueCountKeywords are the counts annotation.Constraints reads, in the order
// keptCounts keeps them.
var valueCountKeywords = []string{"maxLength", "maxProperties", "minLength", "minProperties"}

// keptCounts returns, kept verbatim, each value count that conjuncts, a
// position's schema and its flattened entries, write and no field states
// (keptCount), of those a reader of the kinds takes reads of each
// (conjunctTakes): of several writing one keyword, the one binding the rest
// (bindingCount), so the entry is the same whatever their order. Each
// conjunct's kept counts are reported once, where it was written, the report
// paired with the first count's key (docs/compilers/openapi.md#constraints). A
// count no such reader reads is the node's finishing to keep (keepUnread).
func keptCounts(loweringContext schemactx.Context, flattenedConjuncts []annotation.FlattenedAllOfEntry, takes kindSet) (ir.Unmodeled, unmodeled.KeptReports) {
	binding := make([]int, len(valueCountKeywords))
	for k, keyword := range valueCountKeywords {
		binding[k] = bindingCount(flattenedConjuncts, keyword, takes)
	}
	var out ir.Unmodeled
	var reports unmodeled.KeptReports
	for conjunctIndex, flattenedConjunct := range flattenedConjuncts {
		var kept []string
		for k, keyword := range valueCountKeywords {
			if binding[k] != conjunctIndex {
				continue
			}
			ok, keptDiags := keepSchemaKeyword(loweringContext, &out, flattenedConjunct.Node, keyword, ir.ReasonDegradedLowering, flattenedConjunct.At)
			reports = append(reports, unmodeled.ReportsOf(unmodeled.EntryKey("", keyword), stampConstraintDiags(loweringContext, keptDiags, jsonpointer.Append(flattenedConjunct.At, keyword))...)...)
			if ok {
				kept = append(kept, keyword)
			}
		}
		if len(kept) > 0 {
			reports = append(reports, unmodeled.ReportsOf(unmodeled.EntryKey("", kept[0]), countsKept(loweringContext, kept, flattenedConjunct.At))...)
		}
	}
	return out, reports
}

// countsKept reports the counts kept, which no field states, at pointer.
func countsKept(loweringContext schemactx.Context, kept []string, pointer jsontext.Pointer) ir.Diagnostic {
	return loweringContext.DiagAt(ir.SeverityInfo, diag.DegradedConstruct, pointer,
		"%s is past what a 64-bit integer holds, so no Constraints field states it; kept verbatim under Unmodeled",
		strings.Join(kept, ", "))
}

// bindingCount returns the index of the conjunct whose keyword, a count
// keptCount keeps and a reader of the kinds takes reads of it, binds every
// other such conjunct's: the smallest maximum or the largest minimum, compared
// as the integers they are (compareCounts), the first of one value written
// twice. It returns -1 where no conjunct writes one.
func bindingCount(flattenedConjuncts []annotation.FlattenedAllOfEntry, keyword string, takes kindSet) int {
	best, sign := -1, 1
	if strings.HasPrefix(keyword, "max") {
		sign = -1
	}
	var bound string
	for conjunctIndex, flattenedConjunct := range flattenedConjuncts {
		count, ok := keptLiteral(flattenedConjunct.Node, keyword)
		if ok && taken(conjunctTakes(takes, flattenedConjunct.Node), keyword) && (best < 0 || sign*compareCounts(count, bound) > 0) {
			best, bound = conjunctIndex, count
		}
	}
	return best
}

// keptLiteral returns the decimal literal of the count keyword schema writes,
// where keptCount keeps it: the value YAML resolved it to
// (value.NumericLiteral), or its text where that carries a power of ten no
// ir.DecimalLiteral holds.
func keptLiteral(schema *schemaast.Schema, keyword string) (string, bool) {
	if !keptCount(schema, keyword, countOf(schema, keyword)) {
		return "", false
	}
	node := yamltree.Deref(keyNode(schema, keyword))
	if count, err := value.NumericLiteral(node); err == nil {
		return string(count), true
	}
	return strings.ReplaceAll(node.Value, "_", ""), true
}

// compareCounts returns -1, 0 or +1 as a, a literal of a count past 2^63-1, is
// less than, equal to or greater than b, exactly however large: by the power of
// ten each leading digit carries, then by their digits. An ir.Decimal holds no
// power past ir.MaxDecimalExp, which a count may be written past, and the work
// is linear in the literals, which math/big's parsing is not.
func compareCounts(a, b string) int {
	aPower, aDigits := magnitude(a)
	bPower, bDigits := magnitude(b)
	if order := cmp.Compare(len(aPower), len(bPower)); order != 0 {
		return order
	}
	if order := strings.Compare(aPower, bPower); order != 0 {
		return order
	}
	return strings.Compare(aDigits, bDigits)
}

// magnitude returns the power of ten the leading digit of lit, a literal of a
// count past 2^63-1, carries, as digits with no leading zero, and its
// significant digits, with no leading or trailing zero, so two spellings of one
// value read alike.
func magnitude(lit string) (power, digits string) {
	mantissa, exponent, _ := strings.Cut(strings.ToLower(lit), "e")
	whole, frac, _ := strings.Cut(strings.TrimPrefix(mantissa, "+"), ".")
	digits = strings.TrimLeft(whole+frac, "0")
	leading := len(whole+frac) - len(digits)
	return shifted(exponent, int64(len(whole)-1-leading)), strings.TrimRight(digits, "0")
}

// shifted returns exponent, a decimal integer, plus offset, as digits with no
// leading zero. A count past 2^63-1 carries a power of ten of 18 or more, so an
// exponent of 19 digits or more is positive and past any offset a literal's
// length gives (plus), and a shorter one sums within an int64. An exponent no
// count is written with, one that is no integer or a long negative one, reads
// as 0.
func shifted(exponent string, offset int64) string {
	exponent = strings.TrimPrefix(exponent, "+")
	long := strings.TrimLeft(strings.TrimPrefix(exponent, "-"), "0")
	exponentValue, err := strconv.ParseInt(cmp.Or(exponent, "0"), 10, 64)
	switch {
	case len(long) >= 19 && exponent[0] != '-':
		return plus(long, offset)
	case len(long) >= 19, err != nil:
		exponentValue = 0
	}
	return strconv.FormatInt(exponentValue+offset, 10)
}

// plus returns n, the digits of a number past |offset|, plus offset, carrying
// one digit at a time from the last, so it reads no more of n than the carry
// reaches.
func plus(n string, offset int64) string {
	out := []byte(n)
	carry := offset
	for i := len(out) - 1; i >= 0 && carry != 0; i-- {
		digit := int64(out[i]-'0') + carry
		carry = digit / 10
		if digit%10 < 0 {
			carry--
		}
		out[i] = byte('0' + digit - carry*10)
	}
	return strings.TrimLeft(string(out), "0")
}

// keptCount reports whether keyword, a count schema writes, is one the lowering
// keeps verbatim rather than in Constraints: a non-negative integer, as the
// check reads one (specrules.Natural), that the parser's model does not hold
// exactly, as it does not one past int64 (annotation.CountIsExact). Any other
// literal the model misreads is the load phase's to report, and reaches no
// field.
func keptCount(schema *schemaast.Schema, keyword string, model *int64) bool {
	node := keyNode(schema, keyword)
	return node != nil && specrules.Natural.Admits(node) && !annotation.CountIsExact(schema, keyword, model)
}

// refusedCount reports whether keyword is a count schema writes that is no
// non-negative integer, which the load phase reports and no reader holds.
func refusedCount(schema *schemaast.Schema, keyword string) bool {
	node := keyNode(schema, keyword)
	return isCount(keyword) && node != nil && !specrules.Natural.Admits(node)
}

// isCount reports whether keyword is one of the six counts.
func isCount(keyword string) bool {
	return slices.Contains(valueCountKeywords, keyword) || keyword == "maxItems" || keyword == "minItems"
}

// countOf returns the model's reading of keyword, one of the six counts, that
// schema writes, as its statement holds it, and nil for no schema.
func countOf(schema *schemaast.Schema, keyword string) *int64 {
	switch keyword {
	case "minLength":
		return schema.StringKeywords().MinLength
	case "maxLength":
		return schema.StringKeywords().MaxLength
	case "minItems":
		return schema.ArrayKeywords().MinItems
	case "maxItems":
		return schema.ArrayKeywords().MaxItems
	case "minProperties":
		return schema.ObjectKeywords().MinProperties
	default:
		return schema.ObjectKeywords().MaxProperties
	}
}

// stampConstraintDiags gives every constraint diagnostic the provenance of the
// pointer that read the schema, which is what makes two reads of one sub-schema
// — its owning property and a $ref that hoists it — identical and so deduped by
// Diags.Append rather than reported twice.
func stampConstraintDiags(loweringContext schemactx.Context, diags []ir.Diagnostic, pointer jsontext.Pointer) []ir.Diagnostic {
	for i := range diags {
		diags[i].Provenance = loweringContext.Place().At(pointer)
	}
	return diags
}

// UseSiteConstraints is ConstraintsOf for the carrier of a position of type
// t. A position owning its node leaves every bound to it, held or kept there,
// one home per declaration
// (docs/ir/annotations.md#one-structural-home-per-declaration), so its carrier
// holds none. One owning none holds those a reference does
// (referenceConstraintsOf), since the keeping of unread keywords hoists an
// alias to keep any other. KeepRefSiteKeywords draws the same line.
func UseSiteConstraints(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, flattenedEntries []annotation.FlattenedAllOfEntry, typeRef ir.TypeRef, pointer jsontext.Pointer) (*ir.Constraints, []ir.Diagnostic) {
	if !LoweredToOwnNode(loweringContext, pointer, typeRef) {
		return referenceConstraintsOf(loweringContext, keptMap, schema, flattenedEntries, typeRef, pointer)
	}
	return nil, nil
}

// referenceConstraintsOf is ConstraintsOf for a position that lowered to
// target, a reference, a $ref site, a collapsed union, an expanded $dynamicRef
// or a refinement: no node of its own holds the collection bounds it wrote, so
// they sit with its value bounds on its alias or carrier
// (docs/compilers/openapi.md#constraints), with those its flattened entries
// write where the position holds them (homesAt). Every bound is read by the
// types the position admits, those of the schemas it names among them
// (boundKinds), so a collection bound is held only where they admit an array,
// and one they do not is kept unread (unreadByReference).
func referenceConstraintsOf(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, flattenedEntries []annotation.FlattenedAllOfEntry, target ir.TypeRef, pointer jsontext.Pointer) (*ir.Constraints, []ir.Diagnostic) {
	cons, kept, reports := referenceBoundsKept(loweringContext, *keptMap, schema, flattenedEntries, target, pointer)
	*keptMap = unmodeled.MergeUnmodeled(*keptMap, kept)
	return cons, reports.Diagnostics()
}

// referenceBoundsKept returns referenceConstraintsOf's constraints, and what
// no field holds (boundsKept, heldTextKept), each report paired with its key:
// an unread keyword held holds already is kept by none.
func referenceBoundsKept(loweringContext schemactx.Context, held ir.Unmodeled, schema *schemaast.Schema, flattenedEntries []annotation.FlattenedAllOfEntry,
	target ir.TypeRef, pointer jsontext.Pointer,
) (*ir.Constraints, ir.Unmodeled, unmodeled.KeptReports) {
	if !stated(schema) {
		return nil, nil, nil
	}
	homes := homesAt(loweringContext, schema, target, pointer)
	cons, kept, reports := boundsKept(loweringContext, held, schema, flattenedEntries, pointer, homes.value)
	text, textReports := heldTextKept(loweringContext, schema, flattenedEntries, pointer, homes.heldText, homes.root)
	kept, reports = unmodeled.MergeUnmodeled(kept, text), append(reports, textReports...)
	if !referenceHoldsCollection(homes.value) {
		return cons, kept, reports
	}
	cons = merge.Constraints(cons, heldCollectionBounds(schema))
	return collectionBoundsIntersectedWithFlattenedEntries(cons, flattenedEntries, homes.collection), kept, reports
}

// heldTextKept returns, each report paired with its key, the bounds of
// heldText that schema and the position's own schema beside its allOf
// write, kept as keepTextBounds keeps them. The position, the outermost
// conjunct, takes the plain key; a principal writing a bound otherwise takes
// its entry key. An allOf entry keeps its own (addOwnKeywordPendingKeeps).
func heldTextKept(loweringContext schemactx.Context, schema *schemaast.Schema, flattenedEntries []annotation.FlattenedAllOfEntry, pointer jsontext.Pointer,
	heldText keySet, root boundRoot,
) (ir.Unmodeled, unmodeled.KeptReports) {
	if heldText == 0 {
		return nil, nil
	}
	var kept ir.Unmodeled
	var reports unmodeled.KeptReports
	var plain []string
	besides := slices.DeleteFunc(slices.Clone(flattenedEntries), func(flattenedAllOfEntry annotation.FlattenedAllOfEntry) bool {
		return !flattenedAllOfEntry.IsOuterPosition
	})
	for _, beside := range besides {
		reports = append(reports, textBoundsKept(loweringContext, &kept, beside.Node, writtenKept(beside.Node, heldText), beside.At, root)...)
	}
	for _, keyword := range writtenKept(schema, heldText) {
		at := slices.IndexFunc(besides, func(beside annotation.FlattenedAllOfEntry) bool { return hasKey(beside.Node, keyword) })
		switch {
		case at < 0:
			plain = append(plain, keyword)
		case !keyWrittenAlike(besides[at].Node, schema, keyword):
			key := unmodeled.EntryKey(strings.TrimPrefix(string(pointer), string(besides[at].At)+"/"), keyword)
			reports = append(reports, unmodeled.ReportsOf(key, keepTextBoundAs(loweringContext, &kept, schema, keyword, key, pointer, root)...)...)
		}
	}
	return kept, append(reports, textBoundsKept(loweringContext, &kept, schema, plain, pointer, root)...)
}

// textBoundsKept is keepTextBounds with each report paired with the key of
// the bound it reports.
func textBoundsKept(loweringContext schemactx.Context, keptMap *ir.Unmodeled, schema *schemaast.Schema, bounds []string, pointer jsontext.Pointer,
	root boundRoot,
) unmodeled.KeptReports {
	reports := make(unmodeled.KeptReports, 0, len(bounds))
	for _, keyword := range bounds {
		reports = append(reports, unmodeled.ReportsOf(unmodeled.EntryKey("", keyword),
			keepTextBounds(loweringContext, keptMap, schema, []string{keyword}, pointer, root)...)...)
	}
	return reports
}

// collectionBoundsIntersectedWithFlattenedEntries is cons intersected with the
// collection bounds flattenedEntries write where holdsCollection holds, which
// agree where they speak (allOfEntryFoldingOf).
func collectionBoundsIntersectedWithFlattenedEntries(cons *ir.Constraints, flattenedEntries []annotation.FlattenedAllOfEntry, holdsCollection bool) *ir.Constraints {
	if !holdsCollection {
		return cons
	}
	for _, flattenedAllOfEntry := range flattenedEntries {
		cons = merge.Constraints(cons, heldCollectionBounds(flattenedAllOfEntry.Node))
	}
	return cons
}

// referenceHoldsCollection reports whether the alias or carrier of a position
// lowered to a reference holds the collection bounds the position writes:
// where valueKinds admit an array.
func referenceHoldsCollection(valueKinds kindSet) bool {
	return valueKinds&kindArray != 0
}

// heldCollectionBounds returns the collection bounds of schema that a
// reference's constraints hold (referenceHolds), and nil where it writes none
// of them.
func heldCollectionBounds(schema *schemaast.Schema) *ir.Constraints {
	if !slices.ContainsFunc(collectionBoundKeywords, func(k string) bool { return referenceHolds(schema, k) }) {
		return nil
	}
	cons := &ir.Constraints{UniqueItems: referenceHolds(schema, "uniqueItems")}
	if referenceHolds(schema, "minItems") {
		cons.MinItems = schema.ArrayKeywords().MinItems
	}
	if referenceHolds(schema, "maxItems") {
		cons.MaxItems = schema.ArrayKeywords().MaxItems
	}
	return cons
}

// referenceHolds reports whether referenceConstraintsOf fills the collection
// bound keyword from schema, which is the whole test of what a reference keeps
// unread, so a bound ir.Constraints cannot state stays verbatim: a count the
// parser misread (annotation.CountIsExact). A uniqueItems holds only where
// true: a false says nothing (schemaast.Key), and a plain bool cannot tell it
// from unset.
func referenceHolds(schema *schemaast.Schema, keyword string) bool {
	array := schema.ArrayKeywords()
	switch keyword {
	case "minItems":
		return annotation.CountIsExact(schema, keyword, array.MinItems)
	case "maxItems":
		return annotation.CountIsExact(schema, keyword, array.MaxItems)
	case "uniqueItems":
		return array.UniqueItems != nil && *array.UniqueItems
	default:
		return false
	}
}

// valueConstraintKeywords are the keywords annotation.Constraints reads into an
// ir.Constraints, sorted — which is both the order declaredConstraints walks
// them in and what makes the list comparable to the reader it must keep pace
// with.
//
// One list, read by the predicate that hoists a node for them
// (declaresBound) and by the recorder that keeps the ones no node can
// hold (declaredConstraints), so the two can never disagree about what a schema
// wrote. Collection bounds are absent because they belong to the collection
// nodes, or to what a reference owns, and are read by collectionConstraints or
// referenceConstraintsOf, not here.
var valueConstraintKeywords = []string{
	"exclusiveMaximum", "exclusiveMinimum", "maxLength", "maxProperties",
	"maximum", "minLength", "minProperties", "minimum", "multipleOf", "pattern",
}

// collectionBoundKeywords are the keywords collectionConstraints reads.
var collectionBoundKeywords = []string{"maxItems", "minItems", "uniqueItems"}

// declaredConstraints returns the value-constraint keywords schema writes, in
// valueConstraintKeywords order.
func declaredConstraints(schema *schemaast.Schema) []string {
	out := make([]string, 0, len(valueConstraintKeywords))
	for _, keyword := range valueConstraintKeywords {
		if hasKey(schema, keyword) {
			out = append(out, keyword)
		}
	}
	return out
}
