// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

// valueSite is a place a value is read and what the value is held to: the type
// the place declares, the bounds it declares beside it, and whether its value
// is written in an encoding of its own.
type valueSite struct {
	// chains reads the alias chains the site's type follows.
	chains *aliasChains
	// admission judges values within the run's shared judgment budget.
	admission *valueAdmission
	// node and from place a finding at the entity that holds the value.
	node string
	from ir.Provenance
	ref  ir.TypeRef
	own  *ir.Constraints
	// encoded says the value is written in an encoding, so its kind says
	// nothing of what the type holds.
	encoded bool
	// writtenShapes are the structured shapes the position's style can write
	// as text, so a scalar example of one of them may be that value written
	// out.
	writtenShapes shapeSet
	// nullAbsent says a null value names an example that is absent and is
	// never judged: an example of the type itself, and one of a position whose
	// null example is the value left out (position.nullExampleLeftOut).
	nullAbsent bool
}

// checkValues reports each default and each example whose value its type does
// not admit (pass/default-outside-type, pass/example-outside-type,
// docs/ir/values.md): two codes, since a default goes to the code an emitter
// writes and an example to the docs. Past enum members, a literal and null,
// the run's value admission reader judges the value against the type and the
// bounds the position declares (valueSite.admitted). What it leaves alone,
// such as a content's examples (#1949), is listed in docs/ir/values.md.
func checkValues(ctx context.Context, doc *ir.Document, chains *aliasChains, admission *valueAdmission, live []ir.TypeID) ([]ir.Diagnostic, error) {
	var diags []ir.Diagnostic
	var exampleOrder []int
	for _, id := range live {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		typeCommon := doc.Types[id].Common()
		site := valueSite{
			chains: chains, admission: admission, node: string(id), from: typeCommon.Provenance,
			ref: ir.TypeRef{Target: id}, nullAbsent: true,
		}
		var err error
		diags, err = site.appendExamples(ctx, diags, typeCommon.Examples, &exampleOrder)
		if err != nil {
			return nil, err
		}
	}
	var stopErr error
	eachPosition(doc, live, func(current *position) bool {
		if err := ctx.Err(); err != nil {
			stopErr = err
			return false
		}
		site := valueSite{
			chains: chains, admission: admission, node: current.node, from: current.from,
			ref: current.typ, own: current.own, encoded: current.encoded,
		}
		if why := site.fits(current.def); why != "" {
			diags = append(diags, site.finding("pass/default-outside-type", "default "+why))
		}
		// The examples alone: a default is a value of the type.
		site.encoded = site.encoded || current.mediaTyped
		site.writtenShapes, site.nullAbsent = current.writtenShapes, current.nullExampleLeftOut
		diags, stopErr = site.appendExamples(ctx, diags, current.examples, &exampleOrder)
		return stopErr == nil
	})
	if stopErr != nil {
		return nil, stopErr
	}
	var params []ir.ParameterID
	base := valueSite{chains: chains, admission: admission}
	operations := sortedOperations(doc)
	for i := range operations {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var err error
		diags, err = appendScenarioValues(ctx, diags, base, &operations[i].operation, &params, &exampleOrder)
		if err != nil {
			return nil, err
		}
	}
	return admission.appendUnjudged(diags), nil
}

// maxValueJudgments bounds the judgments, each a type against one node of a
// value (ir.ValueAdmissionReader.Admits), the run's value
// admission reader takes over every value a Validate run judges: a union of
// many models judged for many values costs their product.
const maxValueJudgments = 1 << 22

// finding is the warning a value of the site draws.
func (s *valueSite) finding(code, message string) ir.Diagnostic {
	return diagAt(code, message, s.node, s.from)
}

// sortedExampleIndices fills *order with 0..len(examples)-1 reusing its
// backing array, sorting named examples stably by Name while preserving source
// order among unnamed examples.
func sortedExampleIndices(order *[]int, examples []ir.Example) []int {
	indices := resetIndices(order, len(examples))
	if slices.ContainsFunc(examples, func(example ir.Example) bool { return example.Name != "" }) {
		slices.SortStableFunc(indices, func(a, b int) int {
			return cmp.Compare(examples[a].Name, examples[b].Name)
		})
	}
	return indices
}

// appendExamples reports each of examples whose value the site's type does not
// admit, in canonical named-example order, stopping promptly if ctx is
// cancelled.
func (s *valueSite) appendExamples(ctx context.Context, diags []ir.Diagnostic, examples []ir.Example, order *[]int) ([]ir.Diagnostic, error) {
	for _, index := range sortedExampleIndices(order, examples) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if why := s.fits(examples[index].Value); why != "" {
			diags = append(diags, s.finding("pass/example-outside-type", "example "+exampleLabel(&examples[index], index)+" "+why))
		}
	}
	return diags, nil
}

// exampleLabel names example at index by its name where it has one, and its
// index where not.
func exampleLabel(example *ir.Example, index int) string {
	if example.Name != "" {
		return strconv.Quote(example.Name)
	}
	return strconv.Itoa(index)
}

// appendScenarioValues reports the values of operation's scenarios the type of
// what they name does not admit: each input parameter, against the parameter of
// its ID, and the content of the error a scenario ends in, against the error's
// type. params holds the sorted IDs of one input, and order reuses the example
// index slice.
func appendScenarioValues(ctx context.Context, diags []ir.Diagnostic, base valueSite, operation *ir.Operation, params *[]ir.ParameterID, order *[]int) ([]ir.Diagnostic, error) {
	base.node, base.from = string(operation.ID), operation.Provenance
	for _, index := range sortedExampleIndices(order, operation.Examples) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		example := &operation.Examples[index]
		if example.Input != nil {
			diags = appendInputValues(diags, base, operation, example, index, params)
		}
		if example.Error != nil {
			site := base
			site.ref = example.Error.Type
			if why := site.fits(&example.Error.Content); why != "" {
				diags = append(diags, site.finding("pass/example-outside-type",
					"scenario "+exampleLabel(example, index)+" error "+why))
			}
		}
	}
	return diags, nil
}

// appendInputValues reports each parameter of scenario ex, the ith of
// operation, whose value the parameter's type does not admit, in the order of
// their IDs. An input naming a parameter operation does not declare is skipped:
// pass/param-binding-mismatch has it.
func appendInputValues(diags []ir.Diagnostic, base valueSite, operation *ir.Operation, ex *ir.Example, i int, params *[]ir.ParameterID) []ir.Diagnostic {
	*params = (*params)[:0]
	for id := range ex.Input.Params {
		*params = append(*params, id)
	}
	slices.Sort(*params)
	for _, id := range *params {
		pm := parameterOf(operation, id)
		if pm == nil {
			continue
		}
		site := base
		site.ref, site.own = pm.Type, pm.Constraints
		value := ex.Input.Params[id]
		if why := site.fits(&value); why != "" {
			diags = append(diags, site.finding("pass/example-outside-type",
				"scenario "+exampleLabel(ex, i)+" parameter "+strconv.Quote(string(id))+" "+why))
		}
	}
	return diags
}

// parameterOf returns the parameter of operation with the ID id, or nil.
func parameterOf(operation *ir.Operation, id ir.ParameterID) *ir.Parameter {
	for i := range operation.Params {
		if operation.Params[i].ID == id {
			return &operation.Params[i]
		}
	}
	return nil
}

// fits returns why value is no value of the site's type, or "" when it is one
// or the check leaves it alone. Past the membership, null and encoding checks,
// in that order (GitHub #2178), and a scalar that may be a list or an object
// written out in the site's style, as writtenOut says, the run's value
// admission reader judges the value against the type and the position's own
// bounds (admitted).
func (s *valueSite) fits(value *ir.Value) string {
	if value == nil || value.Kind == ir.ValueRefKind || value.Kind == ir.ValueConstructor {
		return ""
	}
	reading := s.chains.settle(s.ref.Target)
	sh, typeDef := reading.shape, reading.end
	if typeDef == nil || sh == shapeAnything {
		return ""
	}
	nullOK := s.ref.Nullable || s.nullAbsent
	bounds := boundSetsOf(s.own).then(reading.bounds)
	switch node := typeDef.(type) {
	case *ir.External:
		return ""
	case *ir.Enum:
		return s.enumRefusal(node, value, reading.encoded, bounds)
	case *ir.Literal:
		return s.literalRefusal(node, value, nullOK, reading.encoded, sh, bounds)
	case *ir.Primitive, *ir.Scalar, *ir.Model, *ir.Union, *ir.List, *ir.MapT, *ir.Tuple, *ir.Any:
		// a value of any other type is judged by the reader below
	default:
	}
	if holdsParts(sh) && !admits(sh, value.Kind) && typeDef.Common().Provenance.Inferred != "" {
		return "" // a heuristic gave the node its kind, so the source may admit every kind, null among them
	}
	if value.Kind == ir.ValueNull {
		return s.fitsNull(value, sh, nullOK)
	}
	if s.encoded || reading.encoded || s.writtenOut(value, sh, typeDef, bounds) {
		return ""
	}
	return s.admitted(value, sh, bounds)
}

// writtenOut reports whether value may be typeDef, of shape sh, written out in
// a style the site writes sh in, bounds holding typeDef's, where typeDef holds
// leaves alone, as arranged says: a string as its text, never split, so its
// items and count go unjudged and nothing tells it from the value's data
// (#2311); and a number or a bool, holding no delimiter, only as the one item
// of a list whose counts admit one and whose element holds it, as oneItem
// judges (docs/ir/values.md#values-held-to-their-type).
func (s *valueSite) writtenOut(value *ir.Value, sh shape, typeDef ir.TypeDef, bounds boundSets) bool {
	if !s.writtenShapes.has(sh) || !arranged(s.chains, typeDef) {
		return false
	}
	if value.Kind == ir.ValueString {
		return true
	}
	if value.Kind != ir.ValueNumber && value.Kind != ir.ValueBool {
		return false
	}
	list, ok := typeDef.(*ir.List)
	if !ok {
		return false
	}
	if counts := bounds.bounds(); beyond(1, counts.minItems, counts.maxItems) {
		return false
	}
	return s.oneItem(value, list.ElementType.Target)
}

// beyond reports whether n is under the minimum or over the maximum, either of
// which may be unset.
func beyond(n int64, minimum, maximum *int64) bool {
	return (minimum != nil && n < *minimum) || (maximum != nil && n > *maximum)
}

// oneItem reports whether value, a number or a bool, is a value of the element
// type target, as the run's value admission reader judges one (admitted): as
// its text where the element settles to text, and as itself otherwise, so
// bytes hold neither. An element holding anything holds it, and an enum, a
// literal, a union or another type the checks read no further holds none,
// since the check judges no item against such a type.
func (s *valueSite) oneItem(value *ir.Value, target ir.TypeID) bool {
	reading := s.chains.settle(target)
	switch reading.shape {
	case shapeAnything:
		return true
	case shapeNotChecked:
		return false
	case shapeText:
		written := ir.Value{Kind: ir.ValueString, String: string(value.Number)}
		if value.Kind == ir.ValueBool {
			written.String = strconv.FormatBool(value.Bool)
		}
		value = &written
	}
	item := valueSite{chains: s.chains, admission: s.admission, node: s.node, from: s.from, ref: ir.TypeRef{Target: target}}
	return item.admitted(value, reading.shape, reading.bounds) == ""
}

// arranged reports whether typeDef, the list, tuple, map or model a value's
// shape settles to, holds leaves alone, as a style needs to give it a text
// (docs/emitters/refine/text.md#a-value-no-style-arranges): a list's element,
// a tuple's elements and rest, a map's values, and a model's flattened members
// and the values of each catch-all its flattening reads. A model composing an
// entry that names no model holds what its consumer lowers, so not leaves alone.
func arranged(chains *aliasChains, typeDef ir.TypeDef) bool {
	switch node := typeDef.(type) {
	case *ir.List:
		return leaf(chains, node.ElementType.Target)
	case *ir.Tuple:
		return (node.Rest == nil || leaf(chains, node.Rest.Target)) &&
			!slices.ContainsFunc(node.ElementTypes, func(element ir.TypeRef) bool { return !leaf(chains, element.Target) })
	case *ir.MapT:
		return leaf(chains, node.Value.Target)
	case *ir.Model, *ir.Primitive, *ir.Scalar, *ir.Union, *ir.Enum, *ir.Literal, *ir.External, *ir.Any:
		// writtenOut asks only of a kind settle gives a list's or an object's
		// shape: those above, and a model, read below
	default:
	}
	model, ok := typeDef.(*ir.Model)
	return ok && modelOfLeaves(chains, model.ID)
}

// modelOfLeaves reports whether the flattened members of the model id, and the
// values of each catch-all its flattening reads, are leaves.
func modelOfLeaves(chains *aliasChains, id ir.TypeID) bool {
	flattening := ir.FlattenedProperties(chains.types, id)
	if len(flattening.Unflattened) != 0 ||
		slices.ContainsFunc(flattening.Properties, func(member ir.FlatProperty) bool { return !leaf(chains, member.Property.Type.Target) }) {
		return false
	}
	for _, holder := range ir.CatchAllHolders(chains.types, id) {
		// A model's catch-alls are held by models alone.
		if model, ok := chains.types[holder].(*ir.Model); ok && !catchAllOfLeaves(chains, model.AdditionalProperties) {
			return false
		}
	}
	return true
}

// catchAllOfLeaves reports whether the values catchAll admits, under a key no
// pattern matches and under each pattern, are leaves.
func catchAllOfLeaves(chains *aliasChains, catchAll *ir.AdditionalProperties) bool {
	return (catchAll.Value == nil || leaf(chains, catchAll.Value.Target)) &&
		!slices.ContainsFunc(catchAll.Patterns, func(pattern ir.PatternProperties) bool { return !leaf(chains, pattern.Value.Target) })
}

// maxLeafReads bounds how many types leaf reads, the first and each variant of
// a union it reaches counting once each, so a cycle of unions ends.
const maxLeafReads = 256

// leaf reports whether target is a leaf, a type whose value travels as one
// string, number or boolean (docs/emitters/refine/text.md#a-value-no-style-arranges):
// a type that settles to neither a list nor an object and is no union, and a
// union whose variants are leaves. A union reaching more than maxLeafReads
// types is read as no leaf.
func leaf(chains *aliasChains, target ir.TypeID) bool {
	var pending [maxLeafReads]ir.TypeID
	pending[0] = target
	read, count := 1, 1
	for count > 0 {
		count--
		reading := chains.settle(pending[count])
		if reading.shape == shapeList || reading.shape == shapeObject {
			return false
		}
		union, ok := reading.end.(*ir.Union)
		if !ok {
			continue
		}
		if read+len(union.Variants) > maxLeafReads {
			return false
		}
		for i := range union.Variants {
			pending[count] = union.Variants[i].Type.Target
			count++
		}
		read += len(union.Variants)
	}
	return true
}

// literalRefusal returns why value is no value of literal, the type the site
// names, or "" where it is admitted. Null is admitted where nullOK holds; a
// value matching literal's constant is still judged against position and
// alias-chain bounds unless written in an encoding.
func (s *valueSite) literalRefusal(literal *ir.Literal, value *ir.Value, nullOK, encoded bool, sh shape, bounds boundSets) string {
	switch {
	case value.Kind == ir.ValueNull && nullOK:
		return ""
	case !same(&literal.Value, value):
		return "is not the value of literal " + string(s.ref.Target)
	case s.encoded || encoded:
		return ""
	default:
		return s.admitted(value, sh, bounds)
	}
}

// fitsNull returns why null, value, is no value of the site's type, of shape
// sh, or "" where nullOK says the site admits it. A shape the checks read no
// further, as a union's, whose variant may admit null, is the reader's.
func (s *valueSite) fitsNull(value *ir.Value, sh shape, nullOK bool) string {
	switch {
	case nullOK:
		return ""
	case sh == shapeNotChecked:
		return s.admitted(value, sh, boundSets{})
	default:
		return "is null, and " + string(s.ref.Target) + " is not nullable here"
	}
}

// holdsParts reports whether a value of shape sh holds values of its own, a
// list's elements or an object's members.
func holdsParts(sh shape) bool { return sh == shapeList || sh == shapeObject }

// admitted returns why the run's value admission reader refuses value at the
// site, against its type and the bounds the position declares beside it, or
// "" where it admits value, cannot tell or has no judgment left for it
// (maxValueJudgments): a finding rests on a no alone. bounds, the position's
// and its chain's, word the finding (refusal).
func (s *valueSite) admitted(value *ir.Value, sh shape, bounds boundSets) string {
	if why, apart := readApart(value, sh, s.ref.Target); apart {
		return why
	}
	judged := *value
	if sh == shapeText && value.Kind == ir.ValueSymbol {
		judged.Kind = ir.ValueString // a symbol at a text position is judged as the text it holds
	}
	ref := s.ref
	ref.Nullable = ref.Nullable || s.nullAbsent
	if s.admission.admits(ref, s.own, judged, s.node, s.from) != ir.AdmitsNo {
		return ""
	}
	return refusal(s.admission, &judged, sh, s.ref.Target, bounds)
}

// unjudgedFinding is the warning drawn where the run's value admission reader
// has no judgment left (maxValueJudgments): this value and every one after it
// go unjudged.
func unjudgedFinding(node string, from ir.Provenance) ir.Diagnostic {
	return diagAt("pass/budget-exceeded", fmt.Sprintf(
		"value admission checks took more than %d judgments of a type against a value; "+
			"this value and every one after it go unjudged; trim large examples or simplify "+
			"complex union variants so every value is judged", maxValueJudgments), node, from)
}

// readApart returns pass's own answer for value at a position of shape sh
// typed target, where pass and the value admission reader read the value apart
// and which reading holds is not settled, and false for any other value. At
// bytes a string, which an encoding writes, is not measured; a number no
// Decimal holds is irverify's.
func readApart(value *ir.Value, sh shape, target ir.TypeID) (string, bool) {
	switch {
	case sh == shapeBytes && value.Kind != ir.ValueBytes:
		if admits(sh, value.Kind) {
			return "", true
		}
		return "is " + kindWords(value.Kind) + ", and " + string(target) + " holds " + shapeWords(sh), true
	case (sh == shapeNumber || sh == shapeInteger) && value.Kind == ir.ValueNumber:
		_, err := value.Number.Decimal()
		return "", err != nil
	default:
		return "", false
	}
}

// refusal words why the reader refused value at a position typed target, of
// shape sh.
func refusal(admission *valueAdmission, value *ir.Value, sh shape, target ir.TypeID, bounds boundSets) string {
	switch {
	case sh != shapeNotChecked && value.Kind != ir.ValueNull && !admits(sh, value.Kind):
		return "is " + kindWords(value.Kind) + ", and " + string(target) + " holds " + shapeWords(sh)
	case sh == shapeInteger && fraction(value):
		return "is no integer, and " + string(target) + " holds one"
	case bounds.refuse(admission, value):
		return "lies outside the bounds declared for it"
	default:
		return "is no value " + string(target) + " admits"
	}
}

// fraction reports whether value, a number, is shown to be no whole one.
func fraction(value *ir.Value) bool {
	decimal, err := value.Number.Decimal()
	return err == nil && !decimal.IsInt()
}

// enumRefusal returns why value is no value of enum, the type the site names,
// or "" where it is one (docs/ir/enums.md#bounds): a member it lists or a
// value an open enum takes, as the reader judges it (admitted). A flags enum,
// which may combine members, and a value written in an encoding are not judged
// further. Null is admitted only where the site's reference admits it or the
// site reads it as absent (nullAbsent).
func (s *valueSite) enumRefusal(enum *ir.Enum, value *ir.Value, encoded bool, bounds boundSets) string {
	nullOK := s.ref.Nullable || s.nullAbsent
	listed := slices.ContainsFunc(enum.Members, func(enumMember ir.EnumMember) bool { return same(&enumMember.Value, value) })
	switch {
	case value.Kind == ir.ValueNull && nullOK:
		return ""
	case !listed && (enum.Closed || value.Kind == ir.ValueNull):
		return "is not a member of enum " + string(s.ref.Target)
	case !listed && enum.Flags, s.encoded || encoded:
		return ""
	default:
		return s.admitted(value, primitiveShape(enum.ValueType), bounds)
	}
}

// admits reports whether a value of kind valueKind is one a type of shape sh
// holds.
func admits(sh shape, valueKind ir.ValueKind) bool {
	switch sh {
	case shapeBoolean:
		return valueKind == ir.ValueBool
	case shapeText:
		return valueKind == ir.ValueString || valueKind == ir.ValueSymbol
	case shapeBytes:
		return valueKind == ir.ValueBytes || valueKind == ir.ValueString
	case shapeNumber:
		return valueKind == ir.ValueNumber || valueKind == ir.ValueInfinity || valueKind == ir.ValueNegativeInfinity || valueKind == ir.ValueNaN
	case shapeInteger:
		return valueKind == ir.ValueNumber
	case shapeList:
		return valueKind == ir.ValueList
	default:
		return valueKind == ir.ValueObject // shapeObject: no other shape is asked
	}
}

// shapeWords says what a type of shape sh holds.
func shapeWords(sh shape) string {
	switch sh {
	case shapeBoolean:
		return "a bool"
	case shapeText:
		return "a string"
	case shapeBytes:
		return "bytes"
	case shapeNumber:
		return "a number"
	case shapeInteger:
		return "an integer"
	case shapeList:
		return "a list"
	default:
		return "an object"
	}
}

// kindWords says what a value of kind valueKind is. Null and the two kinds that
// name another value are judged before it is asked, and are named by their
// kind.
func kindWords(valueKind ir.ValueKind) string {
	switch valueKind {
	case ir.ValueBool:
		return "a bool"
	case ir.ValueString:
		return "a string"
	case ir.ValueSymbol:
		return "a symbol"
	case ir.ValueNumber:
		return "a number"
	case ir.ValueBytes:
		return "bytes"
	case ir.ValueList:
		return "a list"
	case ir.ValueObject:
		return "an object"
	case ir.ValueInfinity, ir.ValueNegativeInfinity:
		return "an infinity"
	case ir.ValueNaN:
		return "a NaN"
	case ir.ValueNull, ir.ValueRefKind, ir.ValueConstructor:
		return "a " + string(valueKind)
	default:
		return "a " + string(valueKind)
	}
}

// same reports whether two values are the same one, as an enum member is a
// value of the type: two numbers by value, a string and a symbol by their text,
// bytes by content, two of one other kind alike (a container's contents are not
// judged), and two kinds differently. A number that does not parse is
// irverify's, and is not judged.
func same(a, b *ir.Value) bool {
	text := func(valueKind ir.ValueKind) bool { return valueKind == ir.ValueString || valueKind == ir.ValueSymbol }
	switch {
	case text(a.Kind) && text(b.Kind):
		return a.String == b.String
	case a.Kind != b.Kind:
		return false
	case a.Kind == ir.ValueBool:
		return a.Bool == b.Bool
	case a.Kind == ir.ValueBytes:
		return string(a.Bytes) == string(b.Bytes)
	case a.Kind == ir.ValueNumber:
		decimal, errX := a.Number.Decimal()
		irDecimal, errY := b.Number.Decimal()
		return errX != nil || errY != nil || decimal.Cmp(irDecimal) == 0
	default:
		return true
	}
}
