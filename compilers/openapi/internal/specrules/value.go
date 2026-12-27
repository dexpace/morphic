// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/value"
	"github.com/dexpace/morphic/compilers/openapi/internal/yamltree"
	"github.com/dexpace/morphic/ir"
)

// value checks the value a field is written with: its shape, then what its
// shape allows, then the objects it holds. A value of a Schema Object field
// whose reading its dialect decides beyond its shape is judged as read
// instead (dialectShape).
func (w *walker) value(current frame, specField Field, raw *yaml.Node, depth int) {
	defer w.path.Pop(w.path.Push(specField.Name))
	node := yamltree.Deref(raw)
	shared := current.shared || sharedNode(raw)
	if current.rows.rows != nil && dialectShape(w, current, specField, node) {
		w.accept(shared, node)
		return
	}
	shape, ok := shapeOf(current, specField, node, w.minor)
	if !ok {
		w.refuse(node)
		w.mismatch(current, specField, node)
		return
	}
	// A field of any shape reads no type: its value is the values' to render as
	// written (yamltree.UnmaskOriginal), so it has no say in a node another place
	// refuses.
	if specField.Shape != AnyShapeUnchecked {
		w.accept(shared, node)
	}
	if shape == String {
		w.text(current, fmt.Sprintf("field %q", specField.Name), specField, node)
	}
	w.scalar(current, specField, node)
	w.entries(current, specField, shape, node, depth)
}

// dialectShape judges a value of a Schema Object field that the schema lowering
// reads otherwise than its shape says, read with current's rows, and reports
// whether it did: a numeric bound, read as the decimal it spells, quoted or not
// (decimalBound), bar a null, read as left out, and a number its range refuses,
// such as a multipleOf of 0; and an `items` written as a list where the rows
// read no tuple, which a JSON Schema draft reads as one, an error saying what
// the document's version writes instead.
func dialectShape(check *walker, current frame, specField Field, node *yaml.Node) bool {
	switch {
	case specField.Decimal && !isNull(node) && !outsideRuleset(node) && (matches(specField.Shape, node) || !outOfRange(specField.Shape, node)):
		decimalBound(check, current, specField, node)
		return true
	case specField.Name == "items" && node.Kind == yaml.SequenceNode && !current.rows.Takes("items", List):
		at := check.path.Pointer()
		check.add(diag.Newf(ir.SeverityError, diag.InvalidItemsList, check.locate(at),
			"items must be a schema in this schema's dialect, not a list; %s", itemsListRemedy(current.rows)), at)
		return true
	default:
		return false
	}
}

// decimalBound reports an exclusive bound written in the other form than
// current's rows give it, a boolean modifying the bound beside it or a
// number of its own, and a bound, a boolean exclusive bound aside, no decimal
// spells, quoted or not (value.NumericLiteral), each an error at the value.
func decimalBound(check *walker, current frame, specField Field, node *yaml.Node) {
	if specField.Name == "exclusiveMinimum" || specField.Name == "exclusiveMaximum" {
		boolean := current.rows.Takes(specField.Name, Boolean)
		if isBoolean := matches(Boolean, node); isBoolean != boolean {
			want := map[bool]string{true: "a boolean", false: "a number"}[boolean]
			at := check.path.Pointer()
			check.add(diag.Newf(ir.SeverityError, diag.InvalidExclusiveBound, check.locate(at),
				"%s must be %s in this schema's dialect", specField.Name, want), at)
			return
		}
		if boolean {
			return
		}
	}
	if _, err := value.NumericLiteral(node); err != nil {
		at := check.path.Pointer()
		check.add(diag.Newf(ir.SeverityError, diag.InvalidNumericLiteral, check.locate(at),
			"%s literal %q: %s", specField.Name, node.Value, err.Error()), at)
	}
}

// itemsListRemedy says what a writer can do about an `items` list where rules
// read no tuple: write it as `prefixItems`, or name by `$schema` a draft that
// reads one, where the rows define `prefixItems`, as 3.1's and 3.2's own rows
// do; else move to 3.1, as 3.0's rows do not.
func itemsListRemedy(rules SchemaRules) string {
	if rules.Defines("prefixItems") {
		return "write a tuple as prefixItems, or name a JSON Schema draft that reads a list as one by $schema"
	}
	return "OpenAPI 3.0 writes no tuple, which 3.1 writes as prefixItems"
}

// text warns of a number or a boolean written where a string belongs: the
// document breaks its version's typing, which is JSON's, while the text it
// writes says what it means, which a string field reads. label names the
// value: a field, or an item or entry of one.
func (w *walker) text(current frame, label string, specField Field, node *yaml.Node) {
	what := map[string]string{"!!int": "the number", "!!float": "the number", "!!bool": "the boolean"}[node.Tag]
	if what == "" {
		return
	}
	w.report(ir.SeverityWarning, classType, w.path.Pointer(), "%s %s must be a string in %s (%s); it is %s %s",
		current.obj.Name, label, current.in(w.minor), citeFor(specField.Cites, w.minor).Section, what, node.Value)
}

// mismatch reports a value that has none of the shapes its field admits, an
// error unless it is a null read otherwise (frame.nullRead).
func (w *walker) mismatch(current frame, specField Field, node *yaml.Node) {
	sev, null := ir.SeverityError, ""
	if isNull(node) {
		switch current.nullRead(specField, w.minor) {
		case leftOut:
			sev, null = ir.SeverityWarning, "; it is null, which is read as the field left out"
		case noScopes:
			sev, null = ir.SeverityWarning, "; it is null, which is read as listing no scopes"
		case missingElsewhere:
			return
		}
	}
	if tagged := taggedOutside(node); tagged != nil {
		null = fmt.Sprintf("; it is tagged %q, outside YAML 1.2's JSON schema ruleset, to which OpenAPI %s limits tags (Format)",
			tagged.Tag, w.minor)
	}
	w.report(sev, classType, w.path.Pointer(), "%s field %q must be %s in %s (%s)%s",
		current.obj.Name, specField.Name, describeShape(specField), current.in(w.minor), citeFor(specField.Cites, w.minor).Section, null)
}

// taggedOutside returns node, or for a list the first item, that is tagged
// outside the ruleset (outsideRuleset), or nil for none.
func taggedOutside(node *yaml.Node) *yaml.Node {
	if outsideRuleset(node) {
		return node
	}
	if node == nil || node.Kind != yaml.SequenceNode {
		return nil
	}
	for _, item := range node.Content {
		if item = yamltree.Deref(item); outsideRuleset(item) {
			return item
		}
	}
	return nil
}

// outsideRuleset reports whether node is a scalar or a sequence under a tag
// YAML 1.2's JSON schema ruleset lacks, which OpenAPI limits a document's tags
// to (Format): it has no shape a typed field admits. A tagged mapping is
// refused before the check reads the tree.
func outsideRuleset(node *yaml.Node) bool {
	switch {
	case node == nil:
		return false
	case node.Kind == yaml.SequenceNode:
		return node.ShortTag() != "!!seq"
	case node.Kind != yaml.ScalarNode || node.Style&yaml.TaggedStyle == 0:
		return false
	}
	switch node.ShortTag() {
	case "!!null", "!!bool", "!!int", "!!float", "!!str":
		return false
	default:
		return true
	}
}

// nullReading is how the compiler reads a null written for a field.
type nullReading uint8

const (
	// wrong: as a value of the wrong shape, an error.
	wrong nullReading = 1 + iota
	// leftOut: as the field left out, a warning.
	leftOut
	// missingElsewhere: as a missing field, which another package reports.
	missingElsewhere
	// noScopes: as a security requirement's name listing no scopes, a warning.
	// The name is no field to leave out: it remains whatever its value
	// (docs/compilers/openapi.md#security-requirements).
	noScopes
)

// nullRead says how a null written for the field is read at minor minor. The
// schema lowering reads one for another object's schema as the empty schema, a
// value of the wrong shape, and one for any keyword of a Schema Object as left
// out. A null for an optional field is otherwise left out; for a required field
// it is the value that is missing, reported by whichever package owns the rule.
func (f frame) nullRead(specField Field, minor Minor) nullReading {
	if specField.Shape == Nested && specField.Of == Schema && f.obj.Kind != Schema {
		return wrong
	}
	if specField.Required.Holds(minor) {
		return wrong
	}
	for _, rule := range f.obj.Rules {
		if rule.Kind != RuleRequiredWhen || rule.Field != specField.Name || !rule.Span.Holds(minor) || f.test(rule.When) != answerYes {
			continue
		}
		if rule.Owner != "" {
			return missingElsewhere
		}
		return wrong
	}
	// A requirement's name remains whatever its value, so it is no optional
	// field.
	if f.obj.Kind == SecurityRequirement {
		return noScopes
	}
	return leftOut
}

// writes reports whether the object writes the field name at minor minor. A
// null the field's own check reads as left out, or as a field missing
// (nullRead), writes nothing, so no rule holds it against the object either;
// one the field takes as its value, as only a field of any shape does, or as a
// value of the wrong shape, is written.
func (f frame) writes(name string, minor Minor) bool {
	node := yamltree.Deref(f.byKey[name])
	switch {
	case node == nil:
		return false
	case !isNull(node):
		return true
	}
	specField := f.fieldAt(name, minor)
	return matches(specField.Shape, node) || f.nullRead(specField, minor) == wrong
}

// fieldAt returns the field named name f's object defines at minor minor, else
// a later minor's, or for a Schema Object the dialect the compiler reads
// natively (SchemaRules.Later), else the zero Field (Object.fieldAt).
func (f frame) fieldAt(name string, minor Minor) Field {
	if specField := f.obj.fieldAt(name, minor); specField.Name != "" || f.rows.rows == nil {
		return specField
	}
	return f.rows.rows.later[name]
}

// isNull reports whether the node is a null.
func isNull(node *yaml.Node) bool {
	return node != nil && node.Kind == yaml.ScalarNode && node.Tag == "!!null"
}

// shapeOf finds the shape, among the field's own and the alternatives that hold
// at the declared minor, that the node has. A node tagged outside the ruleset
// has none, but where the field takes any value (outsideRuleset).
func shapeOf(current frame, specField Field, node *yaml.Node, minor Minor) (Shape, bool) {
	if specField.Shape != AnyShapeUnchecked && outsideRuleset(node) {
		return specField.Shape, false
	}
	if matches(specField.Shape, node) {
		return specField.Shape, true
	}
	for _, alt := range specField.Alts {
		if alt.Span.Holds(minor) && matches(alt.Shape, node) {
			return alt.Shape, true
		}
	}
	// Only the Schema Object is a boolean, where a field holds one: a
	// schema decides for the schemas it holds, as for an entry of a list or a
	// map of them (frame.holdsBoolean), and one no schema holds is read as the
	// object it is, so the rows it is read with decide (walker.notMapping),
	// where the minor admits one at all.
	if specField.Shape == Nested && specField.Of == Schema && current.booleans && matches(Boolean, node) {
		if current.rows.rows != nil {
			return Boolean, true
		}
		return Nested, true
	}
	return specField.Shape, false
}

// holdsBoolean reports whether node, an entry of the list or map of schemas
// specField holds, is true or false that f, a Schema Object, admits as a
// schema there: by its rows, or as 2020-12 reads a keyword it added
// (frame.asLater). A schema decides for the schemas it holds, as they are read
// in its dialect.
func (f frame) holdsBoolean(specField Field, node *yaml.Node) bool {
	return specField.Of == Schema && f.rows.rows != nil && f.booleans && matches(Boolean, yamltree.Deref(node))
}

// booleanHeld reports whether the kind admits a boolean in its place at minor
// minor.
func (s Spec) booleanHeld(kind Kind, minor Minor) bool {
	obj, ok := s.object(kind)
	return ok && obj.Boolean.Holds(minor)
}

// scalar checks a scalar value: that it is not empty where the grammar refuses
// that, that it is one the field enumerates, and that it has its syntax. The
// empty string is judged as any text is, so a format it breaks, as an absolute
// URI's, refuses it, and one admitting it says so in ValidFormat.
func (w *walker) scalar(current frame, specField Field, node *yaml.Node) {
	if node.Kind != yaml.ScalarNode {
		return
	}
	section := citeFor(specField.Cites, w.minor).Section
	switch {
	case specField.NonEmpty.Holds(w.minor) && node.Value == "":
		w.report(ir.SeverityError, classEmpty, w.path.Pointer(), "%s field %q must not be empty in %s (%s)",
			current.obj.Name, specField.Name, current.in(w.minor), section)
	case len(specField.Values) > 0:
		w.enumerated(current, specField, node.Value)
	case specField.Format != FormatNone && !ValidFormat(specField.Format, node.Value):
		w.report(ir.SeverityError, classFormat, w.path.Pointer(), "%s field %q must be %s in %s (%s)",
			current.obj.Name, specField.Name, describeFormat(specField.Format), current.in(w.minor), section)
	}
}

// enumerated checks text against the values the field admits; a field
// enumerating none admits any text.
func (w *walker) enumerated(current frame, specField Field, text string) {
	for _, allowed := range specField.Values {
		if allowed.Name != text || current.test(allowed.When) == answerNo {
			continue
		}
		if allowed.Span.Holds(w.minor) {
			return
		}
		if allowed.Span.Later(w.minor) {
			w.laterField(current.obj, specField.Name, text, allowed.Span.Since, w.path.Pointer())
			return
		}
	}
	// None is admitted where the field enumerates none, or where the sibling
	// the values depend on names none, which that sibling reports itself.
	admitted := current.admitted(specField, w.minor)
	if admitted == "" {
		return
	}
	w.report(ir.SeverityError, classValues, w.path.Pointer(), "%s field %q must be one of %s in %s (%s)",
		current.obj.Name, specField.Name, admitted, current.in(w.minor), citeFor(specField.Cites, w.minor).Section)
}

// admitted lists the values the field admits at minor minor, as the object's
// own fields hold.
func (f frame) admitted(specField Field, minor Minor) string {
	var names []string
	for _, allowed := range specField.Values {
		if allowed.Span.Holds(minor) && f.test(allowed.When) != answerNo {
			names = append(names, strconv.Quote(allowed.Name))
		}
	}
	return strings.Join(names, ", ")
}

// entries checks what a container value holds: the object, or the objects of a
// map or list, each read as the kind the field names.
func (w *walker) entries(current frame, specField Field, shape Shape, node *yaml.Node, depth int) {
	switch shape {
	case Nested:
		w.object(objectToCheck{kind: specField.Of, node: node, held: specField.Name, rows: current.rows, in: current.obj.Kind,
			shared: current.shared}, depth+1)
	case Map:
		w.repeated(node, "field "+strconv.Quote(specField.Name)+" of the "+current.obj.Name)
		pairs := w.view.MappingPairs(node)
		places := newKeyPlacer(w, node)
		for _, finding := range keyFindings(current.obj, specField, pairs, w.minor) {
			w.add(diag.Newf(finding.sev, diag.Validation+"/"+finding.class, places.place(finding.key), "%s", finding.message),
				w.path.Child(finding.key))
		}
		for index := 0; !w.cancelled && index < len(pairs); index++ {
			pair := pairs[index]
			if !current.holdsBoolean(specField, pair.Val) {
				mark := w.path.Push(pair.Key)
				w.object(objectToCheck{kind: specField.Of, node: pair.Val, held: pair.Key, rows: current.rows,
					in: current.obj.Kind, shared: current.shared}, depth+1)
				w.path.Pop(mark)
			}
		}
	case List:
		for index := 0; !w.cancelled && index < len(node.Content); index++ {
			item := node.Content[index]
			if !current.holdsBoolean(specField, item) {
				mark := w.path.PushIndex(index)
				w.object(objectToCheck{kind: specField.Of, node: item, rows: current.rows, in: current.obj.Kind,
					shared: current.shared}, depth+1)
				w.path.Pop(mark)
			}
		}
	case StringList:
		for i, item := range node.Content {
			mark := w.path.PushIndex(i)
			dereferenced := yamltree.Deref(item)
			w.text(current, fmt.Sprintf("field %q item %d", specField.Name, i), specField, dereferenced)
			w.enumerated(current, specField, dereferenced.Value)
			w.path.Pop(mark)
		}
	case StringMap:
		for _, pair := range w.view.MappingPairs(node) {
			mark := w.path.Push(pair.Key)
			w.text(current, fmt.Sprintf("field %q entry %q", specField.Name, pair.Key), specField, yamltree.Deref(pair.Val))
			w.path.Pop(mark)
		}
	default:
		// A scalar, or a container of values the table leaves unread, which the
		// lowering keeps verbatim or reads as a value.
		rawRepeats(w, node, depth+1)
	}
}

// rawRepeats warns of each key a mapping written in a value the table reads as
// no object writes more than once, at its later copy, as repeated warns of one
// an object writes: the lowering reads such a value at the copy the model
// reads. It spends the walk's own budget, one unit a mapping or list, and
// spells no pointer but where it places a finding: the pointer bound counts
// such a value by its root alone (docs/compilers/openapi.md#source-budgets).
func rawRepeats(check *walker, raw *yaml.Node, depth int) {
	node := yamltree.Deref(raw)
	if node == nil || node.Kind != yaml.MappingNode && node.Kind != yaml.SequenceNode {
		return
	}
	if !check.charge(depth) {
		return
	}
	if node.Kind == yaml.SequenceNode {
		for i, item := range node.Content {
			if check.cancelled {
				return
			}
			mark := check.path.PushIndex(i)
			rawRepeats(check, item, depth+1)
			check.path.Pop(mark)
		}
		return
	}
	if len(yamltree.RepeatedKeys(node)) > 0 {
		check.repeated(node, "a mapping")
	}
	for _, pair := range check.view.MappingPairs(node) {
		if check.cancelled {
			return
		}
		mark := check.path.Push(pair.Key)
		rawRepeats(check, pair.Val, depth+1)
		check.path.Pop(mark)
	}
}

// keyFinding is one finding about a key of a map (keyFindings).
type keyFinding struct {
	sev     ir.Severity
	class   string
	key     string
	message string
}

// keyFindings checks the keys of the map field specField of obj holds, pairs,
// against the syntax the table gives them at minor: a component name, which
// the specification writes as a pattern every key must match, and a media
// type, which a content map's key is, are held to it by a warning, and an HTTP
// field name by an error, as a header parameter's name is, beside what
// fieldNames finds.
func keyFindings(obj Object, specField Field, pairs []yamltree.Pair, minor Minor) []keyFinding {
	switch specField.Keys {
	case ComponentName, MediaTypeKey, FieldName:
	default:
		return nil
	}
	var found []keyFinding
	sev, class := ir.SeverityWarning, classSyntax
	if specField.Keys == FieldName {
		sev, class = ir.SeverityError, classFormat
	}
	for _, pair := range pairs {
		if !ValidFormat(specField.Keys, pair.Key) {
			found = append(found, keyFinding{sev: sev, class: class, key: pair.Key,
				message: fmt.Sprintf("%s field %q has the key %q, which must be %s in OpenAPI %s (%s)", obj.Name,
					specField.Name, pair.Key, describeFormat(specField.Keys), minor, citeFor(specField.Cites, minor).Section)})
		}
	}
	if specField.Keys == FieldName {
		found = append(found, fieldNames(obj, specField, pairs, minor)...)
	}
	return found
}

// fieldNames finds each key of the map field specField of obj holds, pairs,
// that names the header a key spelled lower in byte order names in another
// case, a warning: HTTP reads the two as one, and the model as two. Which key
// draws it follows the spellings rather than the order the map writes them in.
func fieldNames(obj Object, specField Field, pairs []yamltree.Pair, minor Minor) []keyFinding {
	lowest := make(map[string]string, len(pairs))
	for _, pair := range pairs {
		folded := strings.ToLower(pair.Key)
		if spelled, ok := lowest[folded]; !ok || pair.Key < spelled {
			lowest[folded] = pair.Key
		}
	}
	var found []keyFinding
	for _, pair := range pairs {
		if first := lowest[strings.ToLower(pair.Key)]; first != pair.Key {
			found = append(found, keyFinding{sev: ir.SeverityWarning, class: classDuplicate, key: pair.Key,
				message: fmt.Sprintf("%s field %q has the keys %q and %q, which name one header, as HTTP compares "+
					"field names in any case, and both are read in OpenAPI %s (%s)", obj.Name, specField.Name, first, pair.Key,
					minor, citeFor(specField.Cites, minor).Section)})
		}
	}
	return found
}

// Admits reports whether node, a field's value, has the shape s as the check
// reads one, an alias read as the node it names, so a package reading a value
// the check owns can tell one it passed from one it reported. Only a scalar
// tagged !!bool is a Boolean, where the model reads a string as one
// (docs/parser-library.md#string-as-boolean).
func (s Shape) Admits(node *yaml.Node) bool {
	dereferenced := yamltree.Deref(node)
	return dereferenced != nil && matches(s, dereferenced)
}

// matches reports whether the node has the shape.
func matches(shape Shape, node *yaml.Node) bool {
	switch shape {
	case AnyShapeUnchecked:
		return true
	case String:
		return node.Kind == yaml.ScalarNode && node.Tag != "!!null"
	case Boolean:
		return node.Kind == yaml.ScalarNode && node.Tag == "!!bool"
	case Number, PositiveNumber, Natural:
		return numberOf(shape, node)
	case Nested, Map, StringMap, RawMap:
		return node.Kind == yaml.MappingNode && (shape != StringMap || allScalar(node))
	}
	// List, RawList and StringList.
	return node.Kind == yaml.SequenceNode && (shape != StringList || allScalar(node))
}

// allScalar reports whether every entry or item of the container is a scalar
// that is neither null nor tagged outside the ruleset (outsideRuleset).
func allScalar(node *yaml.Node) bool {
	for i, child := range node.Content {
		if node.Kind == yaml.MappingNode && i%2 == 0 {
			continue
		}
		child = yamltree.Deref(child)
		if child == nil || child.Kind != yaml.ScalarNode || child.Tag == "!!null" || outsideRuleset(child) {
			return false
		}
	}
	return true
}

// stringStyles marks the styles that write a string whatever its text.
const stringStyles = yaml.DoubleQuotedStyle | yaml.SingleQuotedStyle | yaml.LiteralStyle | yaml.FoldedStyle

// numberOf reports whether the node is a number of the shape: any number, one
// above zero, or an integer from zero up. A float that holds a whole number,
// 1.0, is an integer. A plain scalar is judged by its text, not its tag: the
// YAML resolver tags a number past float64's range a string, which JSON admits.
func numberOf(shape Shape, node *yaml.Node) bool {
	if node.Kind != yaml.ScalarNode || node.Style&stringStyles != 0 {
		return false
	}
	number := parseNumber(node.Value)
	return number.ok && inRange(shape, number.sign, number.integral)
}

// outOfRange reports whether the node's text, quoted or not, is a number the
// shape's range refuses: one at or below zero for PositiveNumber, a fraction or
// a negative number for Natural.
func outOfRange(shape Shape, node *yaml.Node) bool {
	if node.Kind != yaml.ScalarNode {
		return false
	}
	number := parseNumber(node.Value)
	return number.ok && !inRange(shape, number.sign, number.integral)
}

// inRange reports whether a number of the given sign and integrality falls in the
// range of the shape: above zero, an integer from zero up, or, for any other
// shape, anything.
func inRange(shape Shape, sign int, integral bool) bool {
	switch shape {
	case PositiveNumber:
		return sign > 0
	case Natural:
		return integral && sign >= 0
	default:
		return true
	}
}

// parseNumber reads the sign and integrality of a YAML number without
// materializing it. The decimal grammar is ir's, so 1e1000001 reads as the
// integer it is, and so does a literal past the range a DecimalLiteral holds: the spec's
// validity does not hang on that range. A based integer is YAML 1.2's core
// schema's, 0o17 or 0x10 (docs/parser-library.md#scalar-resolution): 0b1010,
// 1_000 and +0x10 are text, as a fraction such as 4/2 or a binary exponent is.
func parseNumber(text string) yamlNumber {
	decimal, err := ir.ParseDecimal(text)
	if err == nil {
		return yamlNumber{sign: decimal.Sign(), integral: decimal.IsInt(), ok: true}
	}
	if past, isPast := errors.AsType[*ir.ExponentRangeError](err); isPast {
		return yamlNumber{sign: past.Sign(), integral: past.IsInt(), ok: true}
	}
	if coreInteger, isCore := yamltree.ParseCoreInteger(text); isCore {
		return yamlNumber{sign: coreInteger.Sign(), integral: true, ok: true}
	}
	return yamlNumber{}
}

// yamlNumber is the sign and integrality of a YAML number (parseNumber), and
// whether the text is a number.
type yamlNumber struct {
	sign     int
	integral bool
	ok       bool
}

// describeShape says what a field's value must be.
func describeShape(specField Field) string {
	forms := make([]string, 1, 1+len(specField.Alts))
	forms[0] = shapeName(specField.Shape)
	for _, alt := range specField.Alts {
		forms = append(forms, shapeName(alt.Shape))
	}
	return strings.Join(slices.Compact(forms), " or ")
}

// shapeNames spell each shape with its article.
func shapeNames() map[Shape]string {
	return map[Shape]string{
		String: "a string", Boolean: "a boolean", Number: "a number", PositiveNumber: "a number above zero",
		Natural: "a non-negative integer", Nested: "an object", Map: "an object", StringMap: "an object",
		RawMap: "an object", List: "a list", RawList: "a list", StringList: "a list of strings",
	}
}

// shapeName spells a shape with its article.
func shapeName(shape Shape) string { return shapeNames()[shape] }
