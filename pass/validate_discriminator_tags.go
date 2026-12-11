// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"fmt"
	"math"
	"slices"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/scratchstate"
)

// variantTagReads is what checkVariantTags reads every union through, kept for
// the run: the variants of the union read so far, the walks over a composition
// and their marks, each variant's answer for each tag, made once, and the
// member reader made at the first variant needing one.
type variantTagReads struct {
	listed     scratchstate.Map[ir.TypeID, bool]
	reached    visits
	evaluating visits
	parts      []ir.TypeID
	evaluators []ir.TypeID
	memo       map[taggedVariant]*tagReading
	members    *ir.MemberReader
}

// taggedVariant is a variant read for the member named tag.
type taggedVariant struct {
	variant ir.TypeID
	tag     string
}

// tagReading is what the composition of a variant whose flattening holds no
// member of a tag's name says of one: the first type refusing it whatever tag
// it carries, and why, and the types whose catch-all value types the tags
// routing to the variant are judged by, in walk order.
type tagReading struct {
	refuser   ir.TypeID
	why       string
	catchAlls []ir.TypeID
}

// refuse records part as the reading's refuser, for why, unless an earlier
// type of the walk refused first.
func (reading *tagReading) refuse(part ir.TypeID, why string) {
	if reading.refuser == "" {
		reading.refuser, reading.why = part, why
	}
}

// checkVariantTags warns at each variant of a union locating its tag by
// property name, inline, that no payload carrying the tag can be
// (docs/ir/unions.md#tag-modes): its flattening holds no member of the tag's
// name, and a model of its composition refuses one by its closure. Each type
// is read once however many variants name it. live is the run's sorted live
// types.
func checkVariantTags(chains *aliasChains, live []ir.TypeID, union *ir.Union, read *variantTagReads) []ir.Diagnostic {
	discriminator := union.Discriminator
	if discriminator == nil || discriminator.PropertyName == "" || discriminator.Envelope != "" {
		return nil
	}
	var diags []ir.Diagnostic
	listed := read.listed.Emptied()
	for _, variant := range union.Variants {
		target := variant.Type.Target
		if listed[target] {
			continue
		}
		listed[target] = true
		reading := read.readingOf(chains, live, target, discriminator.PropertyName)
		if reading == nil {
			continue
		}
		refuser, why := reading.refuser, reading.why
		if refuser == "" {
			refuser, why = read.routedRefuser(chains, union, target, reading.catchAlls)
		}
		if refuser != "" {
			diags = append(diags, diag(ir.SeverityWarning, "pass/discriminator-variant-refuses-tag",
				fmt.Sprintf("variant %s of union %s holds no member %q, where its discriminator reads the tag, "+
					"and %s %s, so no payload carrying the tag is a value of it",
					target, union.ID, discriminator.PropertyName, refuser, why),
				string(union.ID)))
		}
	}
	return diags
}

// readingOf returns the reading of variant for tag, read once for the run, nil
// where its composition holds no closure that could refuse a member, or its
// flattening holds one named tag. The composition is screened first, so a
// variant composing no closure is never flattened.
func (read *variantTagReads) readingOf(chains *aliasChains, live []ir.TypeID, variant ir.TypeID, tag string) *tagReading {
	if read.memo == nil {
		read.memo, read.members = map[taggedVariant]*tagReading{}, ir.NewMemberReader(chains.types)
	}
	key := taggedVariant{variant: variant, tag: tag}
	if reading, readBefore := read.memo[key]; readBefore {
		return reading
	}
	var reading *tagReading
	read.parts = composition(chains, live, variant, &read.reached, read.parts)
	if slices.ContainsFunc(read.parts, func(part ir.TypeID) bool { return holdsClosure(chains.types[part]) }) {
		if _, holds := read.members.Member(variant, tag); !holds {
			reading = read.readParts(chains, live, tag)
		}
	}
	read.memo[key] = reading
	return reading
}

// readParts reads the closure of each type of read.parts for a member named
// tag none of them declares, as docs/ir/models.md#catch-alls states it, and
// returns the reading, nil where none could refuse one. A catch-all with a
// pattern is not read, as the pattern might match the name.
func (read *variantTagReads) readParts(chains *aliasChains, live []ir.TypeID, tag string) *tagReading {
	reading := &tagReading{}
	for _, part := range read.parts {
		catchAll, additional := closureOf(chains.types[part])
		switch {
		case catchAll != nil && len(catchAll.Patterns) > 0:
		case catchAll != nil && catchAll.Value != nil:
			if catchAll.Key != nil && admitsText(chains, *catchAll.Key, tag) == ir.AdmitsNo {
				reading.refuse(part, "types its catch-all's keys so that none is the tag's name")
				continue
			}
			reading.catchAlls = append(reading.catchAlls, part)
		case additional == ir.AdditionalClosed:
			reading.refuse(part, "is closed")
		case additional == ir.AdditionalClosedAfterComposition && !read.evaluated(chains, live, part):
			reading.refuse(part, "is closed after composition, and nothing it composes evaluates a member of that name")
		default:
		}
	}
	if reading.refuser == "" && len(reading.catchAlls) == 0 {
		return nil
	}
	return reading
}

// routedRefuser returns the first of catchAlls whose catch-all's value type
// refuses every tag the discriminator of union routes to variant, and why, or
// nothing where each admits one or no tag is listed.
func (read *variantTagReads) routedRefuser(chains *aliasChains, union *ir.Union,
	variant ir.TypeID, catchAlls []ir.TypeID,
) (ir.TypeID, string) {
	tags := routedTags(chains, union, variant)
	if len(tags) == 0 {
		return "", ""
	}
	for _, part := range catchAlls {
		catchAll, _ := closureOf(chains.types[part])
		if !slices.ContainsFunc(tags, func(tag string) bool { return admitsText(chains, *catchAll.Value, tag) != ir.AdmitsNo }) {
			return part, "types its catch-all's values so that none is a tag routing to the variant"
		}
	}
	return "", ""
}

// admitsText judges text, as a string value, against the type ref names,
// through the run's admission reader.
func admitsText(chains *aliasChains, ref ir.TypeRef, text string) ir.Admission {
	admission, _, _ := chains.admission.Admits(ref, nil, ir.Value{Kind: ir.ValueString, String: text}, math.MaxInt)
	return admission
}

// routedTags lists the tags the discriminator of union routes to variant:
// each key of its Mapping or DecodeOnlyRoutes naming it, and the name its type
// routes it by (ir.VariantNameRoute). It is empty where Default names the
// variant, which takes every tag no route lists.
func routedTags(chains *aliasChains, union *ir.Union, variant ir.TypeID) []string {
	discriminator := union.Discriminator
	if discriminator.Default == variant {
		return nil
	}
	var tags []string
	for _, routes := range []map[string]ir.TypeID{discriminator.Mapping, discriminator.DecodeOnlyRoutes} {
		for tag, target := range routes {
			if target == variant {
				tags = append(tags, tag)
			}
		}
	}
	if name, byName := ir.VariantNameRoute(union, chains.types[variant]); byName {
		tags = append(tags, name)
	}
	return tags
}

// composition returns parts holding the types the composition of root reaches
// along Base and Mixins, each read through its alias scalars, root's first,
// marking each live one in marks so it is listed once. Only a live model is
// walked further, so the walk ends within the registry, a cyclic composition
// included.
func composition(chains *aliasChains, live []ir.TypeID, root ir.TypeID, marks *visits, parts []ir.TypeID) []ir.TypeID {
	marks.start(len(live))
	parts = appendPart(chains, live, marks, parts[:0], root)
	for i := 0; i < len(parts); i++ {
		model, isModel := chains.types[parts[i]].(*ir.Model)
		if !isModel || model == nil {
			continue
		}
		if model.Base != nil {
			parts = appendPart(chains, live, marks, parts, model.Base.Target)
		}
		for _, mixin := range model.Mixins {
			parts = appendPart(chains, live, marks, parts, mixin.Target)
		}
	}
	return parts
}

// appendPart appends the type target names, its alias chain's end, to parts
// unless it is a live type marks holds.
func appendPart(chains *aliasChains, live []ir.TypeID, marks *visits, parts []ir.TypeID, target ir.TypeID) []ir.TypeID {
	target = chains.end(target)
	if vertex, isLive := slices.BinarySearch(live, target); isLive && !marks.first(vertex) {
		return parts
	}
	return append(parts, target)
}

// holdsClosure reports whether typeDef can refuse a member it does not
// declare: a map, or a model with a catch-all or a closure.
func holdsClosure(typeDef ir.TypeDef) bool {
	switch t := typeDef.(type) {
	case *ir.MapT:
		return t != nil
	case *ir.Model:
		return t != nil && (t.AdditionalProperties != nil || t.Additional != ir.AdditionalUnspecified)
	case *ir.Primitive, *ir.Scalar, *ir.Union, *ir.Enum, *ir.List, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return false
}

// closureOf returns what bounds the members typeDef does not declare: a map's
// key and value types as a catch-all, and a model's catch-all and openness.
func closureOf(typeDef ir.TypeDef) (*ir.AdditionalProperties, ir.AdditionalMode) {
	switch t := typeDef.(type) {
	case *ir.MapT:
		if t != nil {
			return &ir.AdditionalProperties{Key: t.Key, Value: &t.Value}, ir.AdditionalUnspecified
		}
	case *ir.Model:
		if t != nil {
			return t.AdditionalProperties, t.Additional
		}
	case *ir.Primitive, *ir.Scalar, *ir.Union, *ir.Enum, *ir.List, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return nil, ir.AdditionalUnspecified
}

// evaluated reports whether the composition of the model at id, it and what
// it composes along Base and Mixins, holds what evaluates a member none of it
// declares: a catch-all, which a map is, or a union, a variant of which may.
func (read *variantTagReads) evaluated(chains *aliasChains, live []ir.TypeID, id ir.TypeID) bool {
	read.evaluators = composition(chains, live, id, &read.evaluating, read.evaluators)
	for _, part := range read.evaluators {
		if _, isUnion := chains.types[part].(*ir.Union); isUnion {
			return true
		}
		if catchAll, _ := closureOf(chains.types[part]); catchAll != nil {
			return true
		}
	}
	return false
}

// visits marks the live types a walk reaches with the walk's number, so no
// walk clears what the one before it marked.
type visits struct {
	marks []int32
	walk  int32
}

// start begins a walk over count live types.
func (v *visits) start(count int) {
	if len(v.marks) != count {
		v.marks = make([]int32, count)
	}
	v.walk++
}

// first marks vertex reached by the walk, and reports whether the walk had
// not reached it before.
func (v *visits) first(vertex int) bool {
	if v.marks[vertex] == v.walk {
		return false
	}
	v.marks[vertex] = v.walk
	return true
}
