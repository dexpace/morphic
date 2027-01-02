// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package schema

import (
	"context"
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	"github.com/dexpace/morphic/compilers/compilerkit"
	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/schemactx"
	"github.com/dexpace/morphic/ir"
)

// maxReportedTags bounds how many variants the inferred-discriminator report
// names, so a union of hundreds says what it means in one line.
const maxReportedTags = 3

// deferUnionTags queues the discriminator-inference policy's reading of the
// union union, unionSite lowered at pointer, where the policy is on: for the
// discriminator beside it, of the variants its mapping leaves out, all
// of them where it declares none, or for none at all
// (docs/compilers/openapi.md#discriminator-inference). It reads what each
// variant's type says of its tag, which only a registry every node is interned
// in answers in any declaration order, so it is a settlement. A discriminator
// union cannot hold (tagLocated) leaves union untagged, so nothing is read.
func deferUnionTags(loweringContext schemactx.Context, types *compilerkit.TypeInterner, unionSite loweredUnionSite, union *ir.Union, pointer jsontext.Pointer) {
	if !loweringContext.DiscriminatorInference.Enabled() {
		return
	}
	if unionSite.discriminator != nil && union.Discriminator == nil {
		return
	}
	tags := unionTags{loweringContext: loweringContext, id: union.ID, pointer: pointer}
	if unionSite.discriminator != nil {
		tags.at = jsonpointer.Append(unionSite.discriminatorPointer, "discriminator")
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
// settlement after it changes (tagSetMemo), so the settling order changes no
// answer.
type unionTags struct {
	loweringContext schemactx.Context
	id              ir.TypeID
	pointer         jsontext.Pointer // where the union is written
	at              jsontext.Pointer // the discriminator's, "" for none
	implicit        []implicitRoute  // per variant; nil for no discriminator
	entries         []string         // the keys the declared mapping writes
}

// Apply reads the union's tags, and writes them where the policy reads one.
func (t unionTags) Apply(_ context.Context, registry ir.TypeRegistry, aliases *ir.AliasChainIndex) []ir.Diagnostic {
	union, ok := registry[t.id].(*ir.Union)
	if !ok || union == nil {
		return t.invariant("is not registered as one")
	}
	types := aliasedTypes{registry: registry, aliases: aliases}
	if t.at == "" {
		return t.inferUndeclared(types, union)
	}
	return t.mapLeftOut(types, union)
}

// invariant reports a union the settlement finds otherwise than its lowering
// left it, a compiler bug: the reading is not taken.
func (t unionTags) invariant(why string) []ir.Diagnostic {
	return []ir.Diagnostic{t.loweringContext.DiagAt(ir.SeverityError, diag.InternalInvariant, t.pointer,
		"internal: union %q %s, so the discriminator inference deferred for it is not taken", t.id, why)}
}

// mapLeftOut maps the variants the declared mapping of union leaves out, every
// one where its discriminator declares none, by the strings each admits for its
// tag property (GitHub #1798), where leftOutTags reads them, replacing their
// implied routes (replacedNames).
func (t unionTags) mapLeftOut(types aliasedTypes, union *ir.Union) []ir.Diagnostic {
	discriminator := union.Discriminator
	if discriminator == nil {
		return t.invariant("holds no discriminator, though its source declares one")
	}
	if len(t.implicit) != len(union.Variants) {
		return t.invariant("has a variant no branch represents")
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
	union.Provenance.Inferred = ir.JoinInferred(union.Provenance.Inferred, schemactx.DiscriminatorInferenceHeuristic)
	implicit := make([]implicitRoute, len(leftOut))
	for i, variant := range leftOut {
		implicit[i] = t.implicit[variant]
	}
	why := "the discriminator's mapping leaves variants out, which OpenAPI's implicit mapping routes only by the " +
		"name of the component each names"
	if len(t.entries) == 0 {
		why = "the discriminator declares no mapping, and OpenAPI's implicit mapping routes each variant only by the " +
			"name of the component it names"
	}
	return []ir.Diagnostic{t.loweringContext.DiagAt(ir.SeverityInfo, diag.InferredDiscriminator, t.at,
		"%s, not by what it admits for %q (%s); mapped by the values each admits, marked inferred",
		why, discriminator.PropertyName, disagreements(tags, implicit))}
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
// the order of leftOut, and false unless each pins them alone, no other variant
// admitting one and no entry spelling one, and the implicit mapping fails to
// route one of them by all it admits: where each admits the name it routes by
// alone, that mapping already says it.
func (t unionTags) leftOutTags(types aliasedTypes, union *ir.Union, leftOut []int) ([][]string, bool) {
	memo := tagSetMemoOf(t.loweringContext)
	flats := flattenVariants(types.registry, union.Variants)
	property := union.Discriminator.PropertyName
	read := make([]tagSet, len(flats))
	spelled := map[string]int{}
	for _, key := range t.entries {
		spelled[key]++
	}
	for i, flat := range flats {
		member, declared := flat.byName[property]
		read[i] = memo.object(types, flat.flat, member, declared, property)
		if !read[i].closed {
			return nil, false // it admits every string, one a left-out variant pins among them
		}
		for _, tag := range read[i].strings {
			spelled[tag]++
		}
	}
	tags := make([][]string, 0, len(leftOut))
	byName := true
	for _, variant := range leftOut {
		if !read[variant].fixesTags() || slices.ContainsFunc(read[variant].strings, func(tag string) bool { return spelled[tag] > 1 }) {
			return nil, false
		}
		tags = append(tags, read[variant].strings)
		byName = byName && t.implicit[variant].routesExactly(read[variant].strings)
	}
	return tags, !byName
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
	memo := tagSetMemoOf(t.loweringContext)
	first := ir.FlattenedProperties(types.registry, union.Variants[0].Type.Target)
	var flats []variantFlat
	for _, flatProperty := range first.Properties {
		const declared = true // the flattening lists it
		if !flatProperty.Required || !memo.object(types, first, flatProperty, declared, flatProperty.Property.EffectiveWireName()).fixesTags() {
			continue
		}
		if flats == nil {
			flats = flattenVariants(types.registry, union.Variants)
		}
		name := flatProperty.Property.EffectiveWireName()
		tags, ok := pinnedTags(types, memo, flats, name)
		if !ok {
			continue
		}
		union.Discriminator = &ir.Discriminator{PropertyName: name, Mapping: tagMapping(tags, union.Variants), IsInferred: true}
		union.WireTagged = true
		union.Provenance.Inferred = ir.JoinInferred(union.Provenance.Inferred, schemactx.DiscriminatorInferenceHeuristic)
		return nil
	}
	return nil
}

// variantFlat is one variant's flattening and its members keyed by wire name.
type variantFlat struct {
	flat   ir.FlattenedModel
	byName map[string]ir.FlatProperty
}

// flattenVariants returns the flattening of each variant across its
// composition (ir.FlattenedProperties), its members keyed by wire name, in
// variant order.
func flattenVariants(registry ir.TypeRegistry, variants []ir.Variant) []variantFlat {
	flats := make([]variantFlat, len(variants))
	for i, variant := range variants {
		flat := ir.FlattenedProperties(registry, variant.Type.Target)
		byName := make(map[string]ir.FlatProperty, len(flat.Properties))
		for _, flatProperty := range flat.Properties {
			byName[flatProperty.Property.EffectiveWireName()] = flatProperty
		}
		flats[i] = variantFlat{flat: flat, byName: byName}
	}
	return flats
}

// pinnedTags returns the strings each variant admits for the property name, in
// variant order, read as tagSetMemo.object reads them, and false unless every
// one requires it, as a tag no payload need carry names no variant, fixes the
// tags of a set (tagSet.fixesTags), and no two share a string: a mapping routes
// a tag to one variant.
func pinnedTags(types aliasedTypes, readings *tagSetMemo, flats []variantFlat, name string) ([][]string, bool) {
	tags := make([][]string, 0, len(flats))
	seen := map[string]bool{}
	for _, variantFlat := range flats {
		flatProperty, declared := variantFlat.byName[name]
		if !flatProperty.Required {
			return nil, false
		}
		got := readings.object(types, variantFlat.flat, flatProperty, declared, name)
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
// does not route by all they admit (routesExactly), with a few of what each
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
