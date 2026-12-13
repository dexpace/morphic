// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"context"
	"fmt"
	"slices"

	"github.com/dexpace/morphic/ir"
	"github.com/dexpace/morphic/scratchstate"
)

// variantTagReads is what checkVariantTags reads every union through, kept for
// the run: the variants of the union read so far, the walks over a composition
// and their marks, each variant's answer for each tag, each part's evaluated
// result, and the member reader made at the first variant needing one.
type variantTagReads struct {
	memo          map[taggedVariant]*tagReading
	evaluatedMemo map[ir.TypeID]bool
	members       *ir.MemberReader
	listed        scratchstate.Map[ir.TypeID, bool]
	visited       visits
	evaluating    visits
	parts         []ir.TypeID
	evaluators    []ir.TypeID
}

// taggedVariant is a variant read for the member named tag.
type taggedVariant struct {
	variant ir.TypeID
	tag     string
}

// tagReading is what the composition of a variant whose flattening holds no
// member of a tag's name says of one: the first type refusing it whatever tag
// it carries, and why, or the types whose catch-all value types the tags
// routing to the variant are judged by, in walk order.
type tagReading struct {
	refuser        ir.TypeID
	why            string
	catchAlls      []ir.TypeID
	targetHoldsTag bool
}

// checkVariantTags warns at each variant of a union locating its tag by
// property name, inline, that no payload carrying the tag can be
// (docs/ir/unions.md#tag-modes): its flattening holds no member of the tag's
// name, and a model of its composition refuses one by its closure. Each type
// is read once however many variants name it, stopping promptly once ctx is
// done. live is the run's sorted live types.
func checkVariantTags(ctx context.Context, chains *aliasChains, admission *valueAdmission, live []ir.TypeID,
	union *ir.Union, read *variantTagReads,
) ([]ir.Diagnostic, error) {
	discriminator := union.Discriminator
	if discriminator == nil || discriminator.PropertyName == "" || discriminator.Envelope != "" {
		return nil, nil
	}
	var diags []ir.Diagnostic
	var byTarget map[ir.TypeID][]string
	listed := read.listed.Emptied()
	for _, variant := range union.Variants {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		target := variant.Type.Target
		if listed[target] {
			continue
		}
		listed[target] = true
		reading := read.readingOf(chains, admission, live, target, discriminator.PropertyName, union)
		if reading == nil {
			continue
		}
		refuser, why := reading.refuser, reading.why
		if refuser == "" {
			refuser, why = read.routedRefuser(chains.types, admission, union, target, reading.catchAlls, &byTarget)
		}
		if refuser != "" {
			diags = append(diags, diagAt("pass/discriminator-variant-refuses-tag",
				variantRefusesTagMessage(target, union.ID, discriminator.PropertyName, refuser, why, reading.targetHoldsTag),
				string(union.ID), union.Provenance))
		}
	}
	return diags, nil
}

// variantRefusesTagMessage formats the warning for a union variant whose own
// model or composed ancestor refuses the discriminator's tag property.
func variantRefusesTagMessage(target, unionID ir.TypeID, tag string, refuser ir.TypeID, why string, targetHoldsTag bool) string {
	if targetHoldsTag {
		return fmt.Sprintf("variant %s of union %s composes %s, which holds no member %q, where its discriminator reads the tag, "+
			"and %s %s, so no payload carrying the tag is a value of it; add %q to %s or widen its catch-all",
			target, unionID, refuser, tag, refuser, why, tag, refuser)
	}
	return fmt.Sprintf("variant %s of union %s holds no member %q, where its discriminator reads the tag, "+
		"and %s %s, so no payload carrying the tag is a value of it; add %q to %s or widen its catch-all",
		target, unionID, tag, refuser, why, tag, refuser)
}

// readingOf returns the reading of variant for tag, read once for the run, nil
// where its composition holds no closure that could refuse a member, or every
// composed part holding a closure already declares tag in its own flattening.
// The composition is screened first, so a variant composing no closure is
// never flattened.
func (read *variantTagReads) readingOf(chains *aliasChains, admission *valueAdmission, live []ir.TypeID,
	variant ir.TypeID, tag string, union *ir.Union,
) *tagReading {
	if read.memo == nil {
		read.memo, read.members = map[taggedVariant]*tagReading{}, ir.NewMemberReader(chains.types)
	}
	key := taggedVariant{variant: variant, tag: tag}
	if reading, readBefore := read.memo[key]; readBefore {
		return reading
	}
	var reading *tagReading
	read.parts = composition(chains, live, variant, &read.visited, read.parts)
	if slices.ContainsFunc(read.parts, func(part ir.TypeID) bool { return holdsClosure(chains.types[part]) }) {
		reading = read.readParts(chains, admission, live, variant, tag, union)
	}
	read.memo[key] = reading
	return reading
}

// readParts reads the closure of each type of read.parts whose own flattening
// declares no member named tag, as docs/ir/models.md#catch-alls states it, and
// returns the reading, nil where none could refuse one. It stops at the first
// unconditional refuser; a catch-all with a pattern is not read, as the
// pattern might match the name.
func (read *variantTagReads) readParts(chains *aliasChains, admission *valueAdmission, live []ir.TypeID,
	variant ir.TypeID, tag string, union *ir.Union,
) *tagReading {
	_, variantHolds := read.members.Member(variant, tag)
	var catchAlls []ir.TypeID
	for _, part := range read.parts {
		if !holdsClosure(chains.types[part]) {
			continue
		}
		if _, holds := read.members.Member(part, tag); holds {
			continue
		}
		catchAll, additional := closureOf(chains.types[part])
		switch {
		case catchAll != nil && len(catchAll.Patterns) > 0:
		case catchAll != nil && catchAll.Value != nil:
			if catchAll.Key != nil && admitsText(admission, *catchAll.Key, tag, union) == ir.AdmitsNo {
				return &tagReading{refuser: part, why: "types its catch-all's keys so that none is the tag's name", targetHoldsTag: variantHolds}
			}
			catchAlls = append(catchAlls, part)
		case additional == ir.AdditionalClosed:
			return &tagReading{refuser: part, why: "is closed", targetHoldsTag: variantHolds}
		case additional == ir.AdditionalClosedAfterComposition && !read.evaluated(chains, live, part):
			return &tagReading{refuser: part, why: "is closed after composition, and nothing it composes evaluates a member of that name", targetHoldsTag: variantHolds}
		default:
		}
	}
	if len(catchAlls) == 0 {
		return nil
	}
	return &tagReading{catchAlls: catchAlls, targetHoldsTag: variantHolds}
}

// routedRefuser returns the first of catchAlls whose catch-all's value type
// refuses every tag the discriminator of union routes to variant, and why, or
// nothing where each admits one or no tag is listed. byTarget indexes the
// union's routes lazily once on the first variant needing it.
func (read *variantTagReads) routedRefuser(types ir.TypeRegistry, admission *valueAdmission, union *ir.Union,
	variant ir.TypeID, catchAlls []ir.TypeID, byTarget *map[ir.TypeID][]string,
) (ir.TypeID, string) {
	discriminator := union.Discriminator
	if discriminator.Default == variant {
		return "", ""
	}
	if *byTarget == nil {
		*byTarget = routedTagsByTarget(discriminator)
	}
	tags := (*byTarget)[variant]
	if name, byName := ir.VariantNameRoute(union, types[variant]); byName {
		tags = append(slices.Clip(tags), name)
	}
	if len(tags) == 0 {
		return "", ""
	}
	for _, part := range catchAlls {
		catchAll, _ := closureOf(types[part])
		if !slices.ContainsFunc(tags, func(tag string) bool { return admitsText(admission, *catchAll.Value, tag, union) != ir.AdmitsNo }) {
			return part, "types its catch-all's values so that none is a tag routing to the variant"
		}
	}
	return "", ""
}

// routedTagsByTarget builds a reverse index from route target to sorted tag
// names across discriminator's Mapping and DecodeOnlyRoutes.
func routedTagsByTarget(discriminator *ir.Discriminator) map[ir.TypeID][]string {
	byTarget := make(map[ir.TypeID][]string, len(discriminator.Mapping)+len(discriminator.DecodeOnlyRoutes))
	for _, routes := range []map[string]ir.TypeID{discriminator.Mapping, discriminator.DecodeOnlyRoutes} {
		for tag, target := range routes {
			byTarget[target] = append(byTarget[target], tag)
		}
	}
	for _, tags := range byTarget {
		slices.Sort(tags)
	}
	return byTarget
}

// admitsText judges text, as a string value, against the type ref names,
// spending from the run's shared value judgment budget.
func admitsText(admission *valueAdmission, ref ir.TypeRef, text string, union *ir.Union) ir.Admission {
	return admission.admits(ref, nil, ir.Value{Kind: ir.ValueString, String: text}, string(union.ID), union.Provenance)
}

// composition returns parts holding the types the composition of root walks
// along Base and Mixins, each read through its alias scalars, root's first,
// marking each live one in marks so it is listed once. Only a live model is
// walked further, so the walk ends within the registry, a cyclic composition
// included.
func composition(chains *aliasChains, live []ir.TypeID, root ir.TypeID, marks *visits, parts []ir.TypeID) []ir.TypeID {
	marks.start(len(live))
	appendTarget := func(target ir.TypeID) {
		target = chains.end(target)
		if vertex, isLive := slices.BinarySearch(live, target); isLive && !marks.first(vertex) {
			return
		}
		parts = append(parts, target)
	}
	parts = parts[:0]
	appendTarget(root)
	for head := 0; head < len(parts); {
		current := parts[head]
		head++
		model, isModel := chains.types[current].(*ir.Model)
		if !isModel || model == nil {
			continue
		}
		if model.Base != nil {
			appendTarget(model.Base.Target)
		}
		for _, mixin := range model.Mixins {
			appendTarget(mixin.Target)
		}
	}
	return parts
}

// holdsClosure reports whether typeDef can refuse a member it does not
// declare: a map, or a model with a catch-all or a closure.
func holdsClosure(typeDef ir.TypeDef) bool {
	switch node := typeDef.(type) {
	case *ir.MapT:
		return node != nil
	case *ir.Model:
		return node != nil && (node.AdditionalProperties != nil || node.Additional != ir.AdditionalUnspecified)
	case *ir.Primitive, *ir.Scalar, *ir.Union, *ir.Enum, *ir.List, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return false
}

// closureOf returns what bounds the members typeDef does not declare: a map's
// key and value types as a catch-all, and a model's catch-all and openness.
func closureOf(typeDef ir.TypeDef) (*ir.AdditionalProperties, ir.AdditionalMode) {
	switch node := typeDef.(type) {
	case *ir.MapT:
		if node != nil {
			return &ir.AdditionalProperties{Key: node.Key, Value: &node.Value}, ir.AdditionalUnspecified
		}
	case *ir.Model:
		if node != nil {
			return node.AdditionalProperties, node.Additional
		}
	case *ir.Primitive, *ir.Scalar, *ir.Union, *ir.Enum, *ir.List, *ir.Tuple, *ir.Literal, *ir.External, *ir.Any:
	default:
	}
	return nil, ir.AdditionalUnspecified
}

// evaluated reports whether the composition of the model at id holds what may
// evaluate an undeclared member: a catch-all (or map), a union, or a kept
// schema-bearing Unmodeled entry (such as if-then-else or dependentSchemas).
// Results are memoized per type for the run.
func (read *variantTagReads) evaluated(chains *aliasChains, live []ir.TypeID, id ir.TypeID) bool {
	if answer, known := read.evaluatedMemo[id]; known {
		return answer
	}
	if read.evaluatedMemo == nil {
		read.evaluatedMemo = map[ir.TypeID]bool{}
	}
	answer := read.computeEvaluated(chains, live, id)
	read.evaluatedMemo[id] = answer
	return answer
}

// computeEvaluated walks the composition of id once for evaluated, including
// any intermediate alias scalars on Base or Mixins edges carrying
// schema-bearing Unmodeled entries.
func (read *variantTagReads) computeEvaluated(chains *aliasChains, live []ir.TypeID, id ir.TypeID) bool {
	read.evaluators = composition(chains, live, id, &read.evaluating, read.evaluators)
	for _, part := range read.evaluators {
		typeDef := chains.types[part]
		if ir.IsNilTypeDef(typeDef) {
			continue
		}
		if _, isUnion := typeDef.(*ir.Union); isUnion {
			return true
		}
		if catchAll, _ := closureOf(typeDef); catchAll != nil {
			return true
		}
		if holdsUnmodeledEvaluator(typeDef) || composedAliasesEvaluate(chains, typeDef) {
			return true
		}
	}
	return false
}

// composedAliasesEvaluate reports whether any Base or Mixins alias chain
// leaving a Model carries a schema-bearing Unmodeled entry.
func composedAliasesEvaluate(chains *aliasChains, typeDef ir.TypeDef) bool {
	model, isModel := typeDef.(*ir.Model)
	if !isModel {
		return false
	}
	if model.Base != nil && hasAliasEvaluator(chains, model.Base.Target) {
		return true
	}
	for _, mixin := range model.Mixins {
		if hasAliasEvaluator(chains, mixin.Target) {
			return true
		}
	}
	return false
}

// hasAliasEvaluator reports whether any alias scalar on target's chain carries
// an Unmodeled entry that may evaluate properties.
func hasAliasEvaluator(chains *aliasChains, target ir.TypeID) bool {
	has, _ := chains.aliasEvaluators.ValueFor(target)
	return has
}

// holdsUnmodeledEvaluator reports whether typeDef carries a validation-only or
// degraded-lowering Unmodeled entry that may evaluate properties under
// AdditionalClosedAfterComposition, matching ir's admission reader.
func holdsUnmodeledEvaluator(typeDef ir.TypeDef) bool {
	for _, entry := range typeDef.Common().Unmodeled {
		switch entry.Reason {
		case ir.ReasonValidationOnly, ir.ReasonDegradedLowering:
			return true
		case ir.ReasonNoIRHome, ir.ReasonVendorExtension, ir.ReasonOutOfScope:
		default:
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
