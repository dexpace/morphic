// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"cmp"
	"encoding/json/jsontext"
	"slices"
	"strings"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/annotation"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/compilers/openapi/internal/statement"
	"github.com/dexpace/morphic/ir"
)

// keeping is what one reader keeps verbatim of a schema on the node it lowered
// to: keys, for reason, each under its own key by keep, which reports them as
// the same keywords written flat are reported, naming the node shape where the
// reader names one, and by keepAtPosition where the node reports them at its
// position, worded as written beside the allOf, nil where keep words them so.
type keeping struct {
	keys           []string
	reason         ir.UnmodeledReason
	shape          string
	keep           func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic
	keepAtPosition func(unmodeled *ir.Unmodeled, keys []string) []ir.Diagnostic
}

// keepAround records keepingValue for one reader of schema, written at pointer,
// on built. On the schema's own node it keeps immediately. On the node standing
// for st's position the reader claims what it keeps, which the frame owning
// that node settles with what every other writer of it claims
// (docs/compilers/openapi.md#allof-inline-residue).
func keepAround(loweringContext lowering.Ctx, ts *compile.Types, st stand, built *builtPosition, schema *statement.Schema, pointer jsontext.Pointer, keepingValue keeping) []ir.Diagnostic {
	if st.of == nil {
		return keepingValue.keep(&built.node.Common().Unmodeled, keepingValue.keys)
	}
	built.shape = cmp.Or(keepingValue.shape, built.shape)
	if len(keepingValue.keys) == 0 {
		return nil
	}
	return claimKeeping(loweringContext, &built.claims, principalSite(loweringContext, ts, st, &built.claims, pointer), schema, keepingValue)
}

// principalSite is the writing site of the inline principal written at
// pointer of the allOf st's position writes, an entry the position lowers
// from, recorded on claims with the report of what it keeps apart.
func principalSite(loweringContext lowering.Ctx, ts *compile.Types, st stand, claims *annotation.KeptKeywordClaims, pointer jsontext.Pointer) annotation.WritingSite {
	comp := allOfEntries(loweringContext, st.of, st.at)
	site := entrySiteAt(comp, pointer, annotation.WritesLoweredFrom)
	if site.Order >= 0 {
		claims.AddEntry(loweredEntrySite(loweringContext, ts, comp, comp.entries[site.Order], site))
	}
	return site
}

// loweredEntrySite is the entry allOfEntryValue of comp, one the position
// lowers from, written at site, as the node's ledger holds it before the
// position says whether it keeps it whole: the entry as written and the report
// of what it keeps apart.
func loweredEntrySite(loweringContext lowering.Ctx, ts *compile.Types, comp allOfComposition, allOfEntryValue allOfEntry, site annotation.WritingSite) annotation.KeptEntry {
	whole, _ := renderedWhole(allOfEntryValue.schema.Node)
	return annotation.KeptEntry{
		Site: site, Whole: whole, Provenance: loweringContext.Place().At(allOfEntryValue.pointer),
		ReportApart: func(apart []string) []ir.Diagnostic {
			return append([]ir.Diagnostic{otherwiseReport(loweringContext, comp, apart, allOfEntryValue.pointer)},
				routesKept(loweringContext, ts, allOfEntryValue.schema.Schema, apart, allOfEntryValue.pointer)...)
		},
	}
}

// holdBuiltAround takes off built.node what the build of the inline principal
// schema, written at pointer, kept on it, each entry claimed by its writer, the
// principal where written under pointer, with the reports the build drew of it,
// taken out of diags, so the node settles them with every other writer's.
func holdBuiltAround(loweringContext lowering.Ctx, ts *compile.Types, st stand, built *builtPosition, pointer jsontext.Pointer, diags []ir.Diagnostic) []ir.Diagnostic {
	unmodeled := &built.node.Common().Unmodeled
	if len(*unmodeled) == 0 {
		return diags
	}
	comp := allOfEntries(loweringContext, st.of, st.at)
	reports, rest := reportsByKey(*unmodeled, diags)
	for _, key := range reportOrder(*unmodeled, reports, len(diags)) {
		entry := (*unmodeled)[key]
		site := writerOf(comp, entry.Provenance.Pointer, pointer)
		if site.Order >= 0 {
			built.claims.AddEntry(loweredEntrySite(loweringContext, ts, comp, comp.entries[site.Order], site))
		}
		var keyReports []ir.Diagnostic
		for _, i := range reports[key] {
			keyReports = append(keyReports, diags[i])
		}
		claimBuilt(loweringContext, &built.claims, site, key, keptKeyword(key), entry, keyReports)
	}
	*unmodeled = nil
	return rest
}

// writerOf returns the writing site of what is written at at, among the
// entries of comp, principal being the inline principal's pointer: the entry
// written at or above at, else the position.
func writerOf(comp allOfComposition, at, principal jsontext.Pointer) annotation.WritingSite {
	best := -1
	for i, entry := range comp.entries {
		if (at == entry.pointer || strings.HasPrefix(string(at), string(entry.pointer)+"/")) && (best < 0 || len(entry.pointer) > len(comp.entries[best].pointer)) {
			best = i
		}
	}
	switch {
	case best < 0:
		return positionSite(comp.pointer)
	case lowersFromPointer(principal, comp.entries[best]):
		return entrySiteAt(comp, comp.entries[best].pointer, annotation.WritesLoweredFrom)
	default:
		return entrySiteAt(comp, comp.entries[best].pointer, annotation.WritesBeside)
	}
}

// lowersFromPointer reports whether allOfEntryValue is the inline principal
// written at principal, or a wrapper around it (lowersFrom).
func lowersFromPointer(principal jsontext.Pointer, allOfEntryValue allOfEntry) bool {
	return principal == allOfEntryValue.pointer || allOfEntryValue.wrapper && strings.HasPrefix(string(principal), string(allOfEntryValue.pointer)+"/")
}

// keptKeyword is the keyword an Unmodeled key names: what follows the prefix,
// up to the first path separator.
func keptKeyword(key string) string {
	keyword := strings.TrimPrefix(key, annotation.EntryKey("", ""))
	if i := strings.IndexByte(keyword, '/'); i > 0 {
		return keyword[:i]
	}
	return keyword
}

// reportsKept reports whether diagnostic reports what is kept at at under
// keyword: it is drawn there, or at the schema writing it naming keyword.
func reportsKept(diagnostic ir.Diagnostic, at jsontext.Pointer, keyword string) bool {
	where := diagnostic.Provenance.Pointer
	return where == at || where == at.Parent() && namesWord(diagnostic.Message, keyword)
}

// namesWord reports whether message names word whole, bounded by no letter,
// digit or keyword character.
func namesWord(message, word string) bool {
	if word == "" {
		return false
	}
	for from := 0; ; {
		i := strings.Index(message[from:], word)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(word)
		if (start == 0 || !wordByte(message[start-1])) && (end == len(message) || !wordByte(message[end])) {
			return true
		}
		from = start + 1
	}
}

// wordByte reports whether b may be part of a keyword.
func wordByte(b byte) bool {
	return b == '$' || b == '-' || b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// keyWrittenAlike reports whether a and b write key with one value, as the
// ledger compares two writings (annotation.RenderedAlike); one that cannot
// render is alike to nothing.
func keyWrittenAlike(a, b *statement.Schema, key string) bool {
	if !hasKey(a, key) || !hasKey(b, key) {
		return false
	}
	x, errA := annotation.RawFromNode(keyNode(a, key))
	y, errB := annotation.RawFromNode(keyNode(b, key))
	return errA == nil && errB == nil && annotation.RenderedAlike(x, y)
}

// routesKept resolves the mapping of the discriminator s, written at pointer,
// writes where kept, keywords kept another way than keepUnreadKeys keeps them,
// holds it: a discriminator kept verbatim resolves its routes wherever it is
// kept, as keepUnreadKeys resolves the one it keeps (resolveDiscriminatorRoutes).
func routesKept(loweringContext lowering.Ctx, ts *compile.Types, schema *statement.Schema, kept []string, pointer jsontext.Pointer) []ir.Diagnostic {
	if !slices.Contains(kept, "discriminator") {
		return nil
	}
	return resolveDiscriminatorRoutes(loweringContext, ts, schema, pointer)
}

// outcome returns what st's position keeps, having lowered to the node it owns.
func (st stand) outcome(loweringContext lowering.Ctx) outcomeKeeps {
	return keepsAtOutcome(loweringContext, st.of, ir.TypeRef{Target: loweringContext.IDs().ForPointer(st.at)}, st.at)
}

// heldWhole reports whether st's position keeps the inline principal written at
// pointer whole, under its entry's key, for a cause read before lowering. A
// type list asks before it builds its variants, before the union node exists.
func (st stand) heldWhole(loweringContext lowering.Ctx, pointer jsontext.Pointer) bool {
	return st.of != nil && st.outcome(loweringContext).holdsWhole(pointer)
}

// holdsWhole reports whether k keeps the entry written at pointer whole.
func (k outcomeKeeps) holdsWhole(pointer jsontext.Pointer) bool {
	return slices.ContainsFunc(k.entries, func(keptEntryValue keptEntry) bool {
		return keptEntryValue.entry.pointer == pointer && keptEntryValue.keptWhole()
	})
}
