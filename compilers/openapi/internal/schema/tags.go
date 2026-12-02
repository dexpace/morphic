// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"context"
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers/compile"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/ids"
	"github.com/dexpace/morphic/compilers/openapi/internal/lowering"
	"github.com/dexpace/morphic/ir"
)

// maxReportedTags bounds how many variants the inferred-discriminator report
// names, so a union of hundreds says what it means in one line.
const maxReportedTags = 3

// deferUnionTags queues the discriminator-inference policy's reading of the
// union union, unionSite lowered at pointer, where the policy is on: for the
// discriminator standing with it, of the variants its mapping leaves out, all
// of them where it declares none, or for none at all
// (docs/compilers/openapi.md#discriminator-inference). It reads what each
// variant's type says of its tag, which only a registry every node is interned
// in answers in any declaration order, so it is a settlement. A discriminator
// union cannot hold (tagLocated) leaves union untagged, so nothing is read.
func deferUnionTags(loweringContext lowering.Ctx, types *compile.Types, unionSite loweredUnionSite, union *ir.Union, pointer jsontext.Pointer) {
	if !loweringContext.DiscriminatorInference.Honours() {
		return
	}
	if unionSite.discriminator != nil && union.Discriminator == nil {
		return
	}
	tags := unionTags{loweringContext: loweringContext, id: union.ID, pointer: pointer}
	if unionSite.discriminator != nil {
		tags.at = unionSite.discriminatorPointer + ids.Ptr("discriminator")
		tags.implicit = implicitRoutes(loweringContext, unionSite)
		for _, entry := range unionSite.discriminator.Mapping {
			tags.entries = append(tags.entries, entry.Value)
		}
	}
	types.Defer(tags)
}

// unionTags settles the tag of the union id under the discriminator-inference
// policy, from the strings each variant admits for its tag property: a mapping
// for the discriminator written at at, which declares none, or, where at is
// empty, a discriminator for a union declaring none. What it reads no
// settlement after it changes (tagReadings), so the settling order changes no
// answer.
type unionTags struct {
	loweringContext lowering.Ctx
	id              ir.TypeID
	pointer         jsontext.Pointer // where the union is written
	at              jsontext.Pointer // the discriminator's, "" for none
	implicit        []implicitRoute  // per variant; nil for no discriminator
	entries         []string         // the keys the declared mapping writes
}

// Settle reads the union's tags, and writes them where the policy reads one.
func (t unionTags) Settle(_ context.Context, reg ir.TypeRegistry, aliases *ir.AliasChainIndex) []ir.Diagnostic {
	union, ok := reg[t.id].(*ir.Union)
	if !ok || union == nil {
		return t.invariant("is not registered as one")
	}
	types := aliasedTypes{registry: reg, aliases: aliases}
	switch {
	case t.at != "" && len(t.entries) > 0:
		return t.mapLeftOut(types, union)
	case t.at != "":
		return t.mapDeclared(types, union)
	default:
		return t.inferUndeclared(types, union)
	}
}

// invariant reports a union the settlement finds otherwise than its lowering
// left it, a compiler bug: the reading is not taken.
func (t unionTags) invariant(why string) []ir.Diagnostic {
	return []ir.Diagnostic{t.loweringContext.DiagAt(ir.SeverityError, diag.InternalInvariant, t.pointer,
		"internal: union %q %s, so the discriminator inference deferred for it is not taken", t.id, why)}
}

// mapDeclared maps the declared discriminator of union by the strings each
// variant admits for its tag property, where every variant pins a set no
// other shares and the implicit mapping does not route each by all it admits:
// one rejecting the component name it routes by, one admitting another
// string, or one naming no component. Where each admits that name alone, the
// implicit mapping already says it. Each name the reading replaces stays a
// route, decode-only, unless it is one of the strings mapped to its variant.
func (t unionTags) mapDeclared(types aliasedTypes, union *ir.Union) []ir.Diagnostic {
	discriminator := union.Discriminator
	if discriminator == nil {
		return t.invariant("holds no discriminator, though its source declares one")
	}
	if len(t.implicit) != len(union.Variants) {
		return t.invariant("has a variant no branch stands for")
	}
	tagReadings := readingsOf(t.loweringContext)
	tags, ok := pinnedTags(types, tagReadings, flattenVariants(types.registry, union.Variants), discriminator.PropertyName, false /* required */)
	if !ok || routedByName(tags, t.implicit) {
		return nil
	}
	discriminator.Mapping = tagMapping(tags, union.Variants)
	discriminator.DecodeOnlyRoutes = nil
	t.replacedNames(discriminator, union.Variants, allVariants(len(union.Variants)))
	union.Provenance.Inferred = ir.JoinInferred(union.Provenance.Inferred, lowering.DiscriminatorInferenceHeuristic)
	return []ir.Diagnostic{t.loweringContext.DiagAt(ir.SeverityInfo, diag.InferredDiscriminator, t.at,
		"the discriminator declares no mapping, and OpenAPI's implicit mapping routes each variant only by the "+
			"name of the component it names, not by what it admits for %q (%s); "+
			"mapped by the values each admits, marked inferred",
		discriminator.PropertyName, disagreements(tags, t.implicit))}
}

// mapLeftOut maps the variants the declared mapping of union leaves out by
// the strings each admits for its tag property (GitHub #1798), where every one
// of them pins a set no other variant admits and no entry spells, and the
// implicit mapping does not route each by all it admits. Their implied routes
// are replaced; each name replaced stays a route, decode-only, unless it is
// one of the strings mapped to its variant or an entry keys it.
func (t unionTags) mapLeftOut(types aliasedTypes, union *ir.Union) []ir.Diagnostic {
	discriminator := union.Discriminator
	if discriminator == nil {
		return t.invariant("holds no discriminator, though its source declares one")
	}
	if len(t.implicit) != len(union.Variants) {
		return t.invariant("has a variant no branch stands for")
	}
	leftOut := t.leftOut(discriminator, union.Variants)
	if len(leftOut) == 0 {
		return nil
	}
	tags, ok := t.leftOutTags(types, union, leftOut)
	if !ok {
		return nil
	}
	for i, variant := range leftOut {
		if route := t.implicit[variant]; route.named && discriminator.Mapping[route.name] == union.Variants[variant].Type.Target {
			delete(discriminator.Mapping, route.name)
		}
		for _, tag := range tags[i] {
			addRoute(&discriminator.Mapping, tag, union.Variants[variant].Type.Target)
		}
	}
	t.replacedNames(discriminator, union.Variants, leftOut)
	union.Provenance.Inferred = ir.JoinInferred(union.Provenance.Inferred, lowering.DiscriminatorInferenceHeuristic)
	implicit := make([]implicitRoute, len(leftOut))
	for i, variant := range leftOut {
		implicit[i] = t.implicit[variant]
	}
	return []ir.Diagnostic{t.loweringContext.DiagAt(ir.SeverityInfo, diag.InferredDiscriminator, t.at,
		"the discriminator's mapping leaves variants out, which OpenAPI's implicit mapping routes only by the "+
			"name of the component each names, not by what it admits for %q (%s); "+
			"mapped by the values each admits, marked inferred",
		discriminator.PropertyName, disagreements(tags, implicit))}
}

// leftOut returns the index of each variant of variants no entry of the
// declared mapping routes, in variant order.
func (t unionTags) leftOut(discriminator *ir.Discriminator, variants []ir.Variant) []int {
	byEntry := map[ir.TypeID]bool{}
	for _, key := range t.entries {
		if target, ok := discriminator.Mapping[key]; ok {
			byEntry[target] = true
		}
	}
	var out []int
	for i, variant := range variants {
		if !byEntry[variant.Type.Target] {
			out = append(out, i)
		}
	}
	return out
}

// leftOutTags returns the strings each left-out variant pins for the tag, in
// the order of leftOut, and false unless each pins a set no other variant
// admits and no entry spells, and the implicit mapping routes some left-out
// variant by other than all it admits.
func (t unionTags) leftOutTags(types aliasedTypes, union *ir.Union, leftOut []int) ([][]string, bool) {
	tagReadings := readingsOf(t.loweringContext)
	flats := flattenVariants(types.registry, union.Variants)
	property := union.Discriminator.PropertyName
	read := make([]tagSet, len(flats))
	for i, flat := range flats {
		member, declared := flat.byName[property]
		read[i] = tagReadings.object(types, flat.flat, member, declared, property)
	}
	tags := make([][]string, 0, len(leftOut))
	byName := true
	for _, variant := range leftOut {
		if !read[variant].fixesTags() || !t.pinnedAlone(read, variant) {
			return nil, false
		}
		tags = append(tags, read[variant].strings)
		byName = byName && t.implicit[variant].routesExactly(read[variant].strings)
	}
	return tags, !byName
}

// pinnedAlone reports whether no variant but the one at variant admits a
// string it pins, and no entry spells one.
func (t unionTags) pinnedAlone(read []tagSet, variant int) bool {
	for _, tag := range read[variant].strings {
		if slices.Contains(t.entries, tag) {
			return false
		}
		for other, set := range read {
			if other != variant && set.admits(tag) {
				return false
			}
		}
	}
	return true
}

// replacedNames routes each name the policy's reading replaced, the implied
// route of each variant at replaced, decode-only, unless it is one of the
// strings mapped to its variant, an entry keys it, or two branches name it.
func (t unionTags) replacedNames(discriminator *ir.Discriminator, variants []ir.Variant, replaced []int) {
	count := map[string]int{}
	for _, route := range t.implicit {
		if route.named {
			count[route.name]++
		}
	}
	for _, variant := range replaced {
		route := t.implicit[variant]
		if !route.named || count[route.name] != 1 || slices.Contains(t.entries, route.name) {
			continue
		}
		if _, mapped := discriminator.Mapping[route.name]; mapped {
			continue
		}
		addRoute(&discriminator.DecodeOnlyRoutes, route.name, variants[variant].Type.Target)
	}
}

// allVariants returns the index of each of n variants.
func allVariants(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

// routedByName reports whether the implicit mapping routes each variant by all
// it admits: the name of the component it names, and nothing else.
func routedByName(tags [][]string, implicit []implicitRoute) bool {
	for i, set := range tags {
		if !implicit[i].routesExactly(set) {
			return false
		}
	}
	return true
}

// inferUndeclared gives union, a closed union of two or more variants declaring
// no discriminator, the one its variants carry in all but name: the first
// property of the first variant, in layout order, that every variant requires
// and pins to a set no other shares. A payload then names its variant by that
// value, as validation would find it. An open union may meet a variant carrying
// any tag. The other variants are flattened once, and only where the first pins
// one, each keyed by wire name, so a candidate costs the same however many
// members a variant has.
func (t unionTags) inferUndeclared(types aliasedTypes, union *ir.Union) []ir.Diagnostic {
	if union.Discriminator != nil {
		return t.invariant("holds a discriminator, though its source declares none")
	}
	if !union.Closed || len(union.Variants) < 2 ||
		slices.ContainsFunc(union.Variants, func(variant ir.Variant) bool { return variant.Type.Nullable }) {
		return nil
	}
	tagReadings := readingsOf(t.loweringContext)
	first := ir.FlattenedProperties(types.registry, union.Variants[0].Type.Target)
	var flats []variantFlat
	for _, flatProperty := range first.Properties {
		const declared = true // the flattening lists it
		if !flatProperty.Required || !tagReadings.object(types, first, flatProperty, declared, flatProperty.Property.EffectiveWireName()).fixesTags() {
			continue
		}
		if flats == nil {
			flats = flattenVariants(types.registry, union.Variants)
		}
		name := flatProperty.Property.EffectiveWireName()
		tags, ok := pinnedTags(types, tagReadings, flats, name, true /* required */)
		if !ok {
			continue
		}
		union.Discriminator = &ir.Discriminator{PropertyName: name, Mapping: tagMapping(tags, union.Variants), Inferred: true}
		union.WireTagged = true
		union.Provenance.Inferred = ir.JoinInferred(union.Provenance.Inferred, lowering.DiscriminatorInferenceHeuristic)
		return nil
	}
	return nil
}

// variantFlat is one variant's flattening and its members keyed by wire name.
type variantFlat struct {
	flat   ir.Flattening
	byName map[string]ir.FlatProperty
}

// flattenVariants returns the flattening of each variant across its
// composition (ir.FlattenedProperties), its members keyed by wire name, in
// variant order.
func flattenVariants(reg ir.TypeRegistry, variants []ir.Variant) []variantFlat {
	flats := make([]variantFlat, len(variants))
	for i, variant := range variants {
		flat := ir.FlattenedProperties(reg, variant.Type.Target)
		byName := make(map[string]ir.FlatProperty, len(flat.Properties))
		for _, flatProperty := range flat.Properties {
			byName[flatProperty.Property.EffectiveWireName()] = flatProperty
		}
		flats[i] = variantFlat{flat: flat, byName: byName}
	}
	return flats
}

// pinnedTags returns the strings each variant admits for the property name, in
// variant order, read as tagReadings.object reads them, and false unless every
// one fixes the tags of a set (tagSet.fixesTags) and no two share a string: a
// mapping routes a tag to one variant. Where required is set, each variant must
// require the property too, as a tag no payload need carry names no variant.
func pinnedTags(types aliasedTypes, tagReadingsValue *tagReadings, flats []variantFlat, name string, required bool) ([][]string, bool) {
	tags := make([][]string, 0, len(flats))
	seen := map[string]bool{}
	for _, variantFlat := range flats {
		flatProperty, declared := variantFlat.byName[name]
		if required && !flatProperty.Required {
			return nil, false
		}
		got := tagReadingsValue.object(types, variantFlat.flat, flatProperty, declared, name)
		if !got.fixesTags() {
			return nil, false
		}
		for _, tag := range got.strings {
			if seen[tag] {
				return nil, false
			}
			seen[tag] = true
		}
		tags = append(tags, got.strings)
	}
	return tags, true
}

// tagMapping maps each string of each set to the variant admitting it, the
// sets being in variant order.
func tagMapping(tags [][]string, variants []ir.Variant) map[string]ir.TypeID {
	mapping := map[string]ir.TypeID{}
	for i, set := range tags {
		for _, tag := range set {
			mapping[tag] = variants[i].Type.Target
		}
	}
	return mapping
}

// disagreements names the first maxReportedTags variants the implicit mapping
// does not route by all they admit (routedByName), with a few of what each
// admits, and how many more there are.
func disagreements(tags [][]string, implicit []implicitRoute) string {
	var named []string
	var more int
	for i, set := range tags {
		if implicit[i].routesExactly(set) {
			continue
		}
		if len(named) == maxReportedTags {
			more++
			continue
		}
		route := "names none"
		if implicit[i].named {
			route = "routes by " + strconv.Quote(implicit[i].name)
		}
		named = append(named, fewQuoted(set)+" where it "+route)
	}
	if more > 0 {
		named = append(named, strconv.Itoa(more)+" more")
	}
	return strings.Join(named, ", ")
}

// fewQuoted quotes the first maxReportedTags of tags and says how many more
// there are.
func fewQuoted(tags []string) string {
	return quotedOf(tags[:min(len(tags), maxReportedTags)], len(tags))
}

// quotedOf quotes shown, the first of total strings, and says how many more
// there are, for a caller that builds only the ones it shows.
func quotedOf(shown []string, total int) string {
	named := make([]string, 0, len(shown))
	for _, s := range shown {
		named = append(named, strconv.Quote(s))
	}
	list := strings.Join(named, ", ")
	if more := total - len(shown); more > 0 {
		list += " and " + strconv.Itoa(more) + " more"
	}
	return list
}
