// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package passes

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
	// wireShapes caches per-type wire-shape analysis for the run.
	wireShapes *wireShapeCache
	// typeLevel says the value is an example of the type itself, for which null
	// names an example that is absent and is never judged.
	typeLevel bool
}

// checkValues reports each default and each example whose value its type does
// not admit (pass/invalid-default-value, pass/invalid-example-value,
// docs/ir/values.md): two codes, since a default goes to the code an emitter
// writes and an example to the docs. Past enum members, a literal and null,
// the run's value checker judges the value against the type and the
// bounds the position declares (valueSite.checkAgainstType). What it leaves
// alone, such as a content's examples (#1949), is listed in docs/ir/values.md.
// wireShapes caches per-type wire-shape analysis for the run.
func checkValues(ctx context.Context, doc *ir.Document, chains *aliasChains, admission *valueAdmission, wireShapes *wireShapeCache, live []ir.TypeID) ([]ir.Diagnostic, error) {
	var diags []ir.Diagnostic
	var exampleOrder []int
	for _, id := range live {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		typeCommon := doc.Types[id].Common()
		site := valueSite{
			chains: chains, admission: admission, node: string(id), from: typeCommon.Provenance,
			ref: ir.TypeRef{Target: id}, typeLevel: true,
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
			ref: current.typ, own: current.own, encoded: current.encoded, wireShapes: wireShapes,
		}
		if why := site.validateValue(current.def); why != "" {
			diags = append(diags, site.finding(CodeInvalidDefaultValue, "default "+why))
		}
		// The examples alone: a default is a value of the type.
		site.writtenShapes = current.writtenShapes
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
// value (ir.ValueChecker.Check), the run's value checker takes over
// every value a Validate run judges: a union of many models judged for many
// values costs their product.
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
		if why := s.validateValue(examples[index].Value); why != "" {
			diags = append(diags, s.finding(CodeInvalidExampleValue, "example "+exampleLabel(&examples[index], index)+" "+why))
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
			if why := site.validateValue(&example.Error.Content); why != "" {
				diags = append(diags, site.finding(CodeInvalidExampleValue,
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
		if why := site.validateValue(&value); why != "" {
			diags = append(diags, site.finding(CodeInvalidExampleValue,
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

// validateValue returns why value is not a valid value of the site's type, or
// "" when valid or skipped. Past the membership, null and encoding checks, in
// that order (GitHub #2178), and a scalar that may be a list or object
// serialized in the site's style (matchesSerializedStyle), the run's value
// checker checks the value against the type and position bounds.
func (s *valueSite) validateValue(value *ir.Value) string {
	if value == nil || value.Kind == ir.ValueReference || value.Kind == ir.ValueConstructor {
		return ""
	}
	reading := s.chains.settle(s.ref.Target)
	sh, typeDef := reading.shape, reading.end
	if typeDef == nil || sh == shapeAnything {
		return ""
	}
	nullOK := s.ref.Nullable || s.typeLevel
	bounds := boundSetsOf(s.own).then(reading.bounds)
	switch node := typeDef.(type) {
	case *ir.External:
		return ""
	case *ir.Enum:
		return s.enumRefusal(node, value, reading.encoded, bounds)
	case *ir.Literal:
		return s.literalRefusal(node, value, nullOK, reading.encoded, sh, bounds)
	case *ir.Primitive, *ir.Scalar, *ir.Model, *ir.Union, *ir.List, *ir.Map, *ir.Tuple, *ir.Any:
		// a value of any other type is judged by the checker below
	default:
	}
	if isContainerShape(sh) && !shapeAdmitsKind(sh, value.Kind) && typeDef.Common().Provenance.Inferred != "" {
		return "" // a heuristic gave the node its kind, so the source may admit every kind, null among them
	}
	if value.Kind == ir.ValueNull {
		return s.validateNull(value, sh, nullOK)
	}
	if s.encoded || reading.encoded || s.matchesSerializedStyle(value) {
		return ""
	}
	return s.checkAgainstType(value, sh, bounds)
}

// matchesSerializedStyle reports whether value may be the site's type
// serialized as text in the site's parameter style: a string for any supported
// structured shape (neither item count nor element syntax is parsed, #2367,
// #2311), or a number/boolean as a single-item list where the style supports
// lists (docs/ir/values.md#values-held-to-their-type).
func (s *valueSite) matchesSerializedStyle(value *ir.Value) bool {
	if s.writtenShapes == 0 {
		return false // no style writes the site, and only a position's site has wireShapes
	}
	if value.Kind != ir.ValueString && value.Kind != ir.ValueNumber && value.Kind != ir.ValueBool {
		return false
	}
	serialized := s.wireShapes.serializedShapeOf(s.ref.Target)
	if value.Kind == ir.ValueString {
		return s.writtenShapes&serialized.shapes != 0
	}
	// An optimization: matchesSingleItemList only applies when lists is non-empty.
	return s.writtenShapes&shapeSetList != 0 && len(serialized.lists) != 0 && s.matchesSingleItemList(value, serialized.lists)
}

// matchesSingleItemList reports whether a number or boolean value, as itself or
// as its text, is rejected as a one-item list neither at the site nor at one or
// more of lists: an unknown or over-budget answer rejects nothing.
func (s *valueSite) matchesSingleItemList(value *ir.Value, lists []ir.TypeID) bool {
	written := ir.Value{Kind: ir.ValueString, String: string(value.Number)}
	if value.Kind == ir.ValueBool {
		written.String = strconv.FormatBool(value.Bool)
	}
	for _, item := range [...]ir.Value{*value, written} {
		one := ir.Value{Kind: ir.ValueList, List: []ir.Value{item}}
		if s.rejectsValue(one) {
			continue
		}
		for _, list := range lists {
			if list == s.ref.Target {
				return true // an optimization: the site's own type did not reject it above
			}
			variant := *s
			variant.ref = ir.TypeRef{Target: list}
			if !variant.rejectsValue(one) {
				return true
			}
		}
	}
	return false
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
		return s.checkAgainstType(value, sh, bounds)
	}
}

// validateNull returns why null is not admitted by the site's type of shape
// sh, or "" where nullOK holds. Shapes not pre-checked (such as unions whose
// variants may admit null) are delegated to checkAgainstType.
func (s *valueSite) validateNull(value *ir.Value, sh shape, nullOK bool) string {
	switch {
	case nullOK:
		return ""
	case sh == shapeNotChecked:
		return s.checkAgainstType(value, sh, boundSets{})
	default:
		return "is null, and " + string(s.ref.Target) + " is not nullable here"
	}
}

// isContainerShape reports whether a value of shape sh is a container (list or
// object).
func isContainerShape(sh shape) bool { return sh == shapeList || sh == shapeObject }

// checkAgainstType returns why the run's value checker rejects value
// at the site against its type and own bounds, or "" where admitted, unknown,
// or past budget (maxValueJudgments). bounds are used to word the diagnostic.
func (s *valueSite) checkAgainstType(value *ir.Value, sh shape, bounds boundSets) string {
	if why, handled := checkSpecialCase(value, sh, s.ref.Target); handled {
		return why
	}
	judged := *value
	if sh == shapeText && value.Kind == ir.ValueSymbol {
		judged.Kind = ir.ValueString // a symbol at a text position is judged as the text it holds
	}
	if !s.rejectsValue(judged) {
		return ""
	}
	return refusal(s.admission, &judged, sh, s.ref.Target, bounds)
}

// rejectsValue reports whether the run's value checker rejects value
// at the site against its type and own bounds. Admitted, unknown, and
// over-budget results return false.
func (s *valueSite) rejectsValue(value ir.Value) bool {
	ref := s.ref
	ref.Nullable = ref.Nullable || s.typeLevel
	return s.admission.admits(ref, s.own, value, s.node, s.from) == ir.MatchInvalid
}

// budgetExceededDiagnostic builds the warning emitted when the run's value
// checker exhausts maxValueJudgments.
func budgetExceededDiagnostic(node string, from ir.Provenance) ir.Diagnostic {
	return diagAt(CodeBudgetExceeded, fmt.Sprintf(
		"value admission checks took more than %d judgments of a type against a value; "+
			"this value and every one after it go unjudged; trim large examples or simplify "+
			"complex union variants so every value is judged", maxValueJudgments), node, from)
}

// checkSpecialCase returns why value is refused at a position of shape sh typed
// target, "" where it is not, and whether that answer is final, for the kinds of
// value this package reads otherwise than ir.ValueChecker. At bytes, a string
// is admitted without being decoded and a number or a boolean refused. A number
// no [ir.Decimal] holds is left to irverify.
func checkSpecialCase(value *ir.Value, sh shape, target ir.TypeID) (string, bool) {
	switch {
	case sh == shapeBytes && value.Kind != ir.ValueBytes:
		if shapeAdmitsKind(sh, value.Kind) {
			return "", true
		}
		return "is " + valueKindDescription(value.Kind) + ", and " + string(target) + " holds " + shapeDescription(sh), true
	case (sh == shapeNumber || sh == shapeInteger) && value.Kind == ir.ValueNumber:
		_, err := value.Number.Decimal()
		return "", err != nil
	default:
		return "", false
	}
}

// refusal words why the checker refused value at a position typed target, of
// shape sh.
func refusal(admission *valueAdmission, value *ir.Value, sh shape, target ir.TypeID, bounds boundSets) string {
	switch {
	case sh != shapeNotChecked && value.Kind != ir.ValueNull && !shapeAdmitsKind(sh, value.Kind):
		return "is " + valueKindDescription(value.Kind) + ", and " + string(target) + " holds " + shapeDescription(sh)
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
// value an open enum takes, as the checker judges it (checkAgainstType). A
// flags enum, which may combine members, and a value written in an encoding
// are not judged further. Null is a member only where the site's reference
// admits it.
func (s *valueSite) enumRefusal(enum *ir.Enum, value *ir.Value, encoded bool, bounds boundSets) string {
	nullOK := s.ref.Nullable || s.typeLevel
	listed := slices.ContainsFunc(enum.Members, func(enumMember ir.EnumMember) bool { return same(&enumMember.Value, value) })
	switch {
	case value.Kind == ir.ValueNull && nullOK:
		return ""
	case !listed && (enum.Closed || value.Kind == ir.ValueNull):
		return "is not a member of enum " + string(s.ref.Target)
	case !listed && enum.Flags, s.encoded || encoded:
		return ""
	default:
		return s.checkAgainstType(value, primitiveShape(enum.ValueType), bounds)
	}
}

// shapeAdmitsKind reports whether a value of kind valueKind is admitted by a
// type of shape sh.
func shapeAdmitsKind(sh shape, valueKind ir.ValueKind) bool {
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

// shapeDescription returns the human-readable noun phrase for shape sh.
func shapeDescription(sh shape) string {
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

// valueKindDescription returns the human-readable noun phrase for valueKind.
func valueKindDescription(valueKind ir.ValueKind) string {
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
	case ir.ValueNull, ir.ValueReference, ir.ValueConstructor:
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
