// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package pass

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/dexpace/morphic/ir"
)

// valueSite is a place a value is read and what the value is held to: the type
// the place declares, the bounds it declares beside it, and whether its value
// is written in an encoding of its own.
type valueSite struct {
	// chains reads the alias chains the site's type reaches.
	chains *aliasChains
	// node and from place a finding at the entity that holds the value.
	node string
	from ir.Provenance
	ref  ir.TypeRef
	own  *ir.Constraints
	// encoded says the value is written in an encoding, so its kind says
	// nothing of what the type holds.
	encoded bool
	// typeLevel says the value is an example of the type itself, for which
	// null stands for an example that is absent and is never judged.
	typeLevel bool
}

// checkValues reports each default and each example whose value its type does
// not admit (pass/default-outside-type, pass/example-outside-type,
// docs/ir/values.md): two codes, since a default reaches the code an emitter
// writes and an example the docs. Past enum members, a literal and null, the
// run's value admission reader judges the value against the type and the
// bounds the position declares (valueSite.admitted). What it leaves alone,
// such as a content's examples (#1949), is listed in docs/ir/values.md.
func checkValues(doc *ir.Document, chains *aliasChains, live []ir.TypeID) []ir.Diagnostic {
	var diags []ir.Diagnostic
	for _, id := range live {
		typeCommon := doc.Types[id].Common()
		site := valueSite{chains: chains, node: string(id), from: typeCommon.Provenance, ref: ir.TypeRef{Target: id}, typeLevel: true}
		diags = site.appendExamples(diags, typeCommon.Examples)
	}
	var keys []ir.PropertyID
	eachPosition(doc, live, &keys, func(positionValue *position) {
		site := valueSite{chains: chains, node: positionValue.node, from: positionValue.from, ref: positionValue.typ, own: positionValue.own, encoded: positionValue.encoded}
		if why := site.fits(positionValue.def); why != "" {
			diags = append(diags, site.finding("pass/default-outside-type", "default "+why))
		}
		diags = site.appendExamples(diags, positionValue.examples)
	})
	var params []ir.ParameterID
	ir.ForEachOperation(doc, func(operation ir.Operation) {
		diags = appendScenarioValues(diags, chains, &operation, &params)
	})
	if chains.unjudged != nil {
		diags = append(diags, *chains.unjudged)
	}
	return diags
}

// maxValueJudgments bounds the judgments the run's value admission reader
// takes for every value a Validate run judges, one a type judged against one
// node of a value (ir.ValueAdmissionReader.AdmitsAtPositionWithin), as a
// union of many models judged for many values costs their product
// (styleguide bounded-everything rule).
const maxValueJudgments = 1 << 22

// finding is the warning a value of the site draws.
func (s *valueSite) finding(code, message string) ir.Diagnostic {
	return diagAt(code, message, s.node, s.from)
}

// appendExamples reports each of examples whose value the site's type does not
// admit.
func (s *valueSite) appendExamples(diags []ir.Diagnostic, examples []ir.Example) []ir.Diagnostic {
	for i := range examples {
		if why := s.fits(examples[i].Value); why != "" {
			diags = append(diags, s.finding("pass/example-outside-type", "example "+exampleLabel(&examples[i], i)+" "+why))
		}
	}
	return diags
}

// exampleLabel names example i by its name where it has one, and its index
// where not.
func exampleLabel(ex *ir.Example, i int) string {
	if ex.Name != "" {
		return strconv.Quote(ex.Name)
	}
	return strconv.Itoa(i)
}

// appendScenarioValues reports the values of operation's scenarios the type of
// what they stand for does not admit: each input parameter, against the
// parameter of its ID, and the content of the error a scenario ends in, against
// the error's type. params holds the sorted IDs of one input.
func appendScenarioValues(diags []ir.Diagnostic, chains *aliasChains, operation *ir.Operation, params *[]ir.ParameterID) []ir.Diagnostic {
	for i := range operation.Examples {
		ex := &operation.Examples[i]
		if ex.Input != nil {
			diags = appendInputValues(diags, chains, operation, ex, i, params)
		}
		if ex.Error != nil {
			site := valueSite{chains: chains, node: string(operation.ID), from: operation.Provenance, ref: ex.Error.Type}
			if why := site.fits(&ex.Error.Content); why != "" {
				diags = append(diags, site.finding("pass/example-outside-type",
					"scenario "+exampleLabel(ex, i)+" error "+why))
			}
		}
	}
	return diags
}

// appendInputValues reports each parameter of scenario ex, the ith of
// operation, whose value the parameter's type does not admit, in the order of
// their IDs. An input naming a parameter operation does not declare is skipped:
// pass/param-binding-mismatch has it.
func appendInputValues(diags []ir.Diagnostic, chains *aliasChains, operation *ir.Operation, ex *ir.Example, i int,
	params *[]ir.ParameterID,
) []ir.Diagnostic {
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
		site := valueSite{chains: chains, node: string(operation.ID), from: operation.Provenance, ref: pm.Type, own: pm.Constraints}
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
// or the check leaves it alone: a value that is a reference or a constructor, a
// type nothing declares, one holding anything or an external type, a value
// written in an encoding, and one of another kind than a container or model a
// heuristic shaped (Provenance.Inferred). Past the membership, null and
// encoding checks, in that order (GitHub #2178), the run's value admission
// reader judges the value against the type and the position's own bounds
// (admitted).
func (s *valueSite) fits(value *ir.Value) string {
	if value == nil || value.Kind == ir.ValueRefKind || value.Kind == ir.ValueConstructor {
		return ""
	}
	reading := s.chains.settle(s.ref.Target)
	sh, typeDef := reading.shape, reading.end
	if typeDef == nil || sh == shapeAnything {
		return ""
	}
	nullOK := s.ref.Nullable || s.typeLevel
	bounds := boundSetsOf(s.own).then(reading.bounds)
	switch t := typeDef.(type) {
	case *ir.External:
		return ""
	case *ir.Enum:
		return s.enumRefusal(t, value, reading.encoded, bounds)
	case *ir.Literal:
		if same(&t.Value, value) || (value.Kind == ir.ValueNull && nullOK) {
			return ""
		}
		return "is not the value of literal " + string(s.ref.Target)
	default:
		// a value of any other type is judged by the reader below
	}
	if holdsParts(sh) && !admits(sh, value.Kind) && typeDef.Common().Provenance.Inferred != "" {
		return "" // a heuristic gave the node its kind, so the source may admit every kind, null among them
	}
	if value.Kind == ir.ValueNull {
		return s.fitsNull(value, sh, nullOK)
	}
	if s.encoded || reading.encoded {
		return ""
	}
	return s.admitted(value, sh, bounds)
}

// fitsNull returns why null, value, is no value of the site's type, of shape
// sh: "" where nullOK says the site admits it, the reader's answer for a type
// it alone judges, a union whose variant may admit null (admitted), and
// otherwise that the type is not nullable here.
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
// site, or "" where it admits value, cannot tell or has no judgment left for
// it (maxValueJudgments): a finding rests on a no alone. The reader judges the type, its alias chain's bounds among them, and
// the bounds the position declares beside it: a primitive by its grammar, a
// union by its variants, null included, which a variant may admit, a Model by
// its composition, a container by its parts. bounds, the position's and its
// chain's, word the finding (refusal).
func (s *valueSite) admitted(value *ir.Value, sh shape, bounds boundSets) string {
	if why, apart := readApart(value, sh, s.ref.Target); apart {
		return why
	}
	judged := *value
	if sh == shapeText && value.Kind == ir.ValueSymbol {
		judged.Kind = ir.ValueString // a symbol at a text position is judged as the text it holds
	}
	ref := s.ref
	ref.Nullable = ref.Nullable || s.typeLevel
	if s.chains.unjudged != nil {
		return "" // past the run's judgments, no value is judged
	}
	admission, spent, ok := s.chains.admission.AdmitsAtPositionWithin(ref, s.own, judged, s.chains.judgments)
	s.chains.judgments -= spent
	if !ok {
		s.chains.unjudged = new(s.unjudgedFinding())
		return ""
	}
	if admission != ir.AdmitsNo {
		return ""
	}
	return refusal(&judged, sh, s.ref.Target, bounds)
}

// unjudgedFinding is the error the site's value draws where the run's value
// admission reader has no judgment left for it (maxValueJudgments): it and
// every value after it go unjudged.
func (s *valueSite) unjudgedFinding() ir.Diagnostic {
	from := s.from
	from.Node = s.node
	return ir.NewDiagnostic(ir.SeverityError, "pass/budget-exceeded", fmt.Sprintf(
		"the defaults and examples judged against their types took more than %d judgments of a type against "+
			"a value; this value and every one after it go unjudged", maxValueJudgments), from)
}

// readApart returns pass's own answer for value at a position of shape sh
// typed target, where pass and the value admission reader read the value
// apart and which reading stands is not settled, and false for any other
// value, which the reader judges: at bytes, a value of another kind than
// bytes or a string is refused and a string, which an encoding writes, is not
// measured; a number no Decimal holds, which irverify reports, is not judged.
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

// refusal says why value, which the reader refused at a position typed
// target, of shape sh, is none of its values: its kind, where the shape holds
// another; a fraction, where it holds integers; the bounds the position and
// its chain declare, where ir refuses value by them (ir.ConstraintsAdmit);
// and otherwise that the type does not admit it.
func refusal(value *ir.Value, sh shape, target ir.TypeID, bounds boundSets) string {
	switch {
	case sh != shapeNotChecked && value.Kind != ir.ValueNull && !admits(sh, value.Kind):
		return "is " + kindWords(value.Kind) + ", and " + string(target) + " holds " + shapeWords(sh)
	case sh == shapeInteger && fraction(value):
		return "is no integer, and " + string(target) + " holds one"
	case bounds.refuse(value):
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

// enumRefusal returns why value is no value of enum, the type the site names, or
// "" where it is one (docs/ir/enums.md#bounds): a member it lists, or a value
// an open enum takes, each as the reader judges it against the enum, its
// bounds and the position's (admitted). A closed enum refuses any other, and a
// flags enum, which may combine members, is not judged further, nor is a value
// written in an encoding. Null is a member only where the site's reference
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
// stand for another value are judged before it is asked, and are named by their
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
