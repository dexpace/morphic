// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

import (
	"encoding/json/jsontext"
	"slices"
	"strconv"
	"strings"

	yaml "go.yaml.in/yaml/v3"

	"github.com/dexpace/morphic/compilers/openapi/internal/diag"
	"github.com/dexpace/morphic/compilers/openapi/internal/jsonpointer"
	"github.com/dexpace/morphic/compilers/openapi/internal/nodeview"
	"github.com/dexpace/morphic/ir"
)

// tri is the answer to a question about siblings that the document may not
// settle.
type tri uint8

// The answers. unknown, the zero value, means a sibling the question needs is
// not written, or not a scalar: a rule that rests on it does not fire.
const (
	unknown tri = iota
	answerYes
	answerNo
)

// test reports whether every term holds on the object's siblings. One term
// that fails settles it; a term that cannot be read leaves it unknown. A
// Written term fails where the object does not write its field, and holds
// where it does, a mapping included, which no text reads.
func (f frame) test(terms []Term) tri {
	answer := answerYes
	for _, term := range terms {
		if term.Written {
			if _, ok := f.byKey[term.Field]; !ok {
				return answerNo
			}
			continue
		}
		got, ok := f.text(term.Field)
		switch {
		case !ok:
			answer = unknown
		case !slices.Contains(term.In, got):
			return answerNo
		}
	}
	return answer
}

// text reads a sibling as a scalar. The field "$key" is the key the parent
// holds the object under.
func (f frame) text(name string) (string, bool) {
	if name == "$key" {
		return f.at.held, f.at.held != ""
	}
	return textOf(f.byKey[name])
}

// textOf reads a node as a scalar. A null writes no text: a rule reading a
// sibling reads it as unwritten, and the field's own check reports it.
func textOf(node *yaml.Node) (string, bool) {
	dereferenced := nodeview.Deref(node)
	if dereferenced == nil || dereferenced.Kind != yaml.ScalarNode || isNull(dereferenced) {
		return "", false
	}
	return dereferenced.Value, true
}

// rules applies the object's rules that hold at the declared minor, bar those
// another package reports.
func (w *walker) rules(frameValue frame) {
	rulerValue := ruler{w: w, f: frameValue}
	for _, rule := range frameValue.obj.Rules {
		if rule.Span.Holds(w.minor) && rule.Owner == "" {
			rulerValue.apply(rule)
		}
	}
}

// ruler applies rules to one object.
type ruler struct {
	w *walker
	f frame
}

// apply applies one rule.
func (r ruler) apply(rule Rule) {
	switch rule.Kind {
	case RuleExclusive:
		r.exclusive(rule)
	case RuleExactlyOne:
		r.exactlyOne(rule)
	case RuleAnyOf:
		r.anyOf(rule)
	case RuleCount:
		r.count(rule)
	case RuleRequiredWhen:
		r.requiredWhen(rule)
	case RuleForbiddenWhen:
		r.forbiddenWhen(rule)
	case RuleMustBe:
		r.reportFieldWithoutRequiredValue(rule)
	case RuleMember:
		r.member(rule)
	case RuleUnique:
		r.unique(rule)
	case RuleSyntax:
		r.syntax(rule)
	case RuleInapplicable:
		r.inapplicable(rule)
	case RuleMisplaced:
		r.misplaced(rule)
	case RuleCode:
		r.code(rule)
	case RuleReserved:
		reservedNames(r, rule)
	}
}

// fail reports a finding of the rule at ptr, graded by the rule's level and
// naming the object, the minor and the section the rule cites.
func (r ruler) fail(rule Rule, class string, ptr jsontext.Pointer, detail string) {
	r.w.report(severity(rule.Level), class, ptr, "%s %s in %s (%s)",
		r.f.obj.Name, detail, r.f.in(r.w.minor), citeFor(rule.Cites, r.w.minor).Section)
}

// present returns those of names the object writes, in the order given.
func (r ruler) present(names []string) []string {
	var out []string
	for _, n := range names {
		if r.f.writes(n, r.w.minor) {
			out = append(out, n)
		}
	}
	return out
}

// quoted spells names as a list of quoted fields.
func quoted(names []string) string {
	parts := make([]string, len(names))
	for i, n := range names {
		parts[i] = `"` + n + `"`
	}
	return strings.Join(parts, ", ")
}

// exclusive reports an object that writes more than one of the fields.
func (r ruler) exclusive(rule Rule) {
	if got := r.present(rule.Fields); len(got) > 1 {
		r.fail(rule, classExclusive, r.f.at.ptr, "fields "+quoted(got)+" are mutually exclusive")
	}
}

// exactlyOne reports an object that writes none of the fields, or several.
func (r ruler) exactlyOne(rule Rule) {
	switch got := r.present(rule.Fields); {
	case len(got) == 0:
		r.fail(rule, classRequired, r.f.at.ptr, "needs exactly one of the fields "+quoted(rule.Fields))
	case len(got) > 1:
		r.fail(rule, classExclusive, r.f.at.ptr, "fields "+quoted(got)+" are mutually exclusive")
	}
}

// anyOf reports an object that writes none of the fields.
func (r ruler) anyOf(rule Rule) {
	if len(r.present(rule.Fields)) == 0 {
		r.fail(rule, classRequired, r.f.at.ptr, "needs at least one of the fields "+quoted(rule.Fields))
	}
}

// count reports a map or list holding too few or too many entries. The field
// "" is the object itself, its extensions aside.
func (r ruler) count(rule Rule) {
	n, ptr, ok := r.entryCount(rule.Field)
	if !ok {
		return
	}
	switch {
	case n < rule.Min:
		r.fail(rule, classCount, ptr, r.named(rule.Field)+"must hold at least "+plural(rule.Min))
	case rule.Max > 0 && n > rule.Max:
		r.fail(rule, classCount, ptr, r.named(rule.Field)+"must hold at most "+plural(rule.Max))
	}
}

// plural spells n entries.
func plural(n int) string {
	return strconv.Itoa(n) + map[bool]string{true: " entry", false: " entries"}[n == 1]
}

// named spells the thing a count rule counts, ready to precede a verb: the
// field, or nothing where the object itself is counted.
func (r ruler) named(field string) string {
	if field == "" {
		return ""
	}
	return `field "` + field + `" `
}

// entryCount counts the entries of the field, where it is a map or a list of
// the shape the field takes; a value of another is the field's own check's to
// report. A map's entry written null is read as left out, so it is not counted.
// A list's is: the counted lists whose shape admits a null hold schemas, and
// the schema lowering reads one as the empty schema.
func (r ruler) entryCount(field string) (int, jsontext.Pointer, bool) {
	if field == "" {
		return written(r.f.pairs, func(pair nodeview.Pair) bool { return !strings.HasPrefix(pair.Key, "x-") }), r.f.at.ptr, true
	}
	node := nodeview.Deref(r.f.byKey[field])
	ptr := jsonpointer.Append(r.f.at.ptr, field)
	if node == nil {
		return 0, ptr, false
	}
	if _, ok := shapeOf(r.f, r.f.fieldAt(field, r.w.minor), node, r.w.minor); !ok {
		return 0, ptr, false
	}
	switch node.Kind {
	case yaml.MappingNode:
		return written(r.w.view.MappingPairs(node), func(nodeview.Pair) bool { return true }), ptr, true
	case yaml.SequenceNode:
		return len(node.Content), ptr, true
	}
	return 0, ptr, false
}

// written counts the pairs counted keeps whose value is not null.
func written(pairs []nodeview.Pair, counted func(nodeview.Pair) bool) int {
	n := 0
	for _, pair := range pairs {
		if counted(pair) && !isNull(nodeview.Deref(pair.Val)) {
			n++
		}
	}
	return n
}

// requiredWhen reports a field missing where the conditions make it required.
func (r ruler) requiredWhen(rule Rule) {
	if _, ok := r.f.byKey[rule.Field]; ok || r.f.test(rule.When) != answerYes {
		return
	}
	r.fail(rule, classRequired, r.f.at.ptr,
		`field "`+rule.Field+`" is REQUIRED when `+describeTerms(rule.When))
}

// forbiddenWhen reports each of the fields written where the conditions bar it.
func (r ruler) forbiddenWhen(rule Rule) {
	if r.f.test(rule.When) != answerYes {
		return
	}
	where := ""
	if len(rule.When) > 0 {
		where = " when " + describeTerms(rule.When)
	}
	for _, name := range r.present(rule.Fields) {
		r.fail(rule, classForbidden, jsonpointer.Append(r.f.at.ptr, name), `field "`+name+`" MUST NOT be written`+where)
	}
}

// reportFieldWithoutRequiredValue reports a field written with another value
// than the rule demands, where the conditions hold.
func (r ruler) reportFieldWithoutRequiredValue(rule Rule) {
	got, ok := r.f.text(rule.Field)
	if !ok || r.f.test(rule.When) != answerYes || strings.EqualFold(got, rule.Value) {
		return
	}
	r.fail(rule, classValues, jsonpointer.Append(r.f.at.ptr, rule.Field),
		`field "`+rule.Field+`" must be `+rule.Value+` when `+describeTerms(rule.When))
}

// member reports a field whose value is not among the list the rule names.
func (r ruler) member(rule Rule) {
	got, ok := r.f.text(rule.Field)
	list := nodeview.Deref(r.f.byKey[rule.Of])
	if !ok || list == nil || list.Kind != yaml.SequenceNode || len(list.Content) == 0 {
		return
	}
	for _, item := range list.Content {
		if node := nodeview.Deref(item); node != nil && node.Value == got {
			return
		}
	}
	r.fail(rule, classValues, jsonpointer.Append(r.f.at.ptr, rule.Field),
		`field "`+rule.Field+`" must be one of the values of "`+rule.Of+`"`)
}

// syntax reports a field written in a syntax the rule bars, where the
// conditions hold.
func (r ruler) syntax(rule Rule) {
	got, ok := r.f.text(rule.Field)
	if !ok || ValidFormat(rule.Format, got) || r.f.test(rule.When) != answerYes {
		return
	}
	r.fail(rule, classFormat, jsonpointer.Append(r.f.at.ptr, rule.Field),
		`field "`+rule.Field+`" must be `+describeFormat(rule.Format)+` when `+describeTerms(rule.When))
}

// unique reports each item of the list that repeats an earlier one: its key,
// or, for a rule naming none, the item itself.
func (r ruler) unique(rule Rule) {
	list := nodeview.Deref(r.f.byKey[rule.Field])
	if list == nil || list.Kind != yaml.SequenceNode {
		return
	}
	base := jsonpointer.Append(r.f.at.ptr, rule.Field)
	at := func(i int) jsontext.Pointer { return itemPointer(base, i) }
	text, what := textOf, strconv.Quote
	if rule.Key != "" {
		text = func(node *yaml.Node) (string, bool) { return textOf(r.keysOf(node)[rule.Key]) }
		at = func(i int) jsontext.Pointer { return jsonpointer.Append(itemPointer(base, i), rule.Key) }
		what = func(s string) string { return "the " + rule.Key + " " + strconv.Quote(s) }
	}
	repeats(list, text, func(i, first int, s string) {
		r.fail(rule, classDuplicate, at(i), `field "`+rule.Field+`" repeats `+what(s)+" first written at "+string(r.w.placed(at(first))))
	})
}

// repeats calls repeat with each item of list whose text, as text reads it,
// an earlier item has, and the index of the first that has it. An item text
// reads nothing of is passed over.
func repeats(list *yaml.Node, text func(*yaml.Node) (string, bool), repeat func(i, first int, s string)) {
	first := map[string]int{}
	for i, item := range list.Content {
		s, ok := text(item)
		if !ok {
			continue
		}
		if at, seen := first[s]; seen {
			repeat(i, at, s)
			continue
		}
		first[s] = i
	}
}

// keysOf reads a node as the entries of a mapping.
func (r ruler) keysOf(node *yaml.Node) map[string]*yaml.Node {
	out := map[string]*yaml.Node{}
	for _, pair := range r.w.view.MappingPairs(node) {
		out[pair.Key] = pair.Val
	}
	return out
}

// inapplicable warns of a field written where the conditions give it no effect.
func (r ruler) inapplicable(rule Rule) {
	if !r.f.writes(rule.Field, r.w.minor) || r.f.test(rule.When) != answerYes {
		return
	}
	ptr := jsonpointer.Append(r.f.at.ptr, rule.Field)
	r.w.add(diag.Newf(ir.SeverityWarning, diag.InapplicableLocationKeyword, r.w.locate(ptr),
		"%s field %s has no effect for %s in OpenAPI %s, which applies it %s; lowered as declared",
		r.f.obj.noun(), rule.Field, r.place(rule.When), r.w.minor, rule.Scope), ptr)
}

// reservedNames reports a name the rule reserves, where the conditions hold,
// graded by the rule's level: the value of a string field, at the field, or a
// key of a map field, at the key. OpenAPI says a definition under it SHALL be
// ignored, and the message says that and stops: the table runs before any
// lowering decides what becomes of the definition, so it knows nothing of the
// definition's fate, nor of what a later stage does with it.
func reservedNames(rulerValue ruler, rule Rule) {
	node := nodeview.Deref(rulerValue.f.byKey[rule.Field])
	if node == nil || rulerValue.f.test(rule.When) != answerYes {
		return
	}
	ptr := jsonpointer.Append(rulerValue.f.at.ptr, rule.Field)
	if name, ok := textOf(node); ok {
		if reserved, is := reservedName(name, rule.Names); is {
			place := newKeyPlacer(rulerValue.w, rulerValue.f.at.node, rulerValue.f.at.ptr).place(rule.Field)
			rulerValue.w.add(diag.Newf(severity(rule.Level), diag.ReservedHeaderName, place, "header %s %q is reserved: OpenAPI "+
				"says a definition for %s SHALL be ignored", rulerValue.f.obj.noun(), name, reserved), ptr)
		}
		return
	}
	if node.Kind != yaml.MappingNode {
		return
	}
	places := newKeyPlacer(rulerValue.w, node, ptr)
	for _, pair := range rulerValue.w.view.MappingPairs(node) {
		if reserved, is := reservedName(pair.Key, rule.Names); is {
			rulerValue.w.add(diag.Newf(severity(rule.Level), diag.ReservedHeaderName, places.place(pair.Key), "header %q is "+
				"reserved: OpenAPI says a %s entry in a headers map SHALL be ignored", pair.Key, reserved),
				jsonpointer.Append(ptr, pair.Key))
		}
	}
}

// reservedName returns the one of names that name spells in any case, as HTTP
// compares field names, and whether there is one.
func reservedName(name string, names []string) (string, bool) {
	for _, reserved := range names {
		if strings.EqualFold(name, reserved) {
			return reserved, true
		}
	}
	return "", false
}

// misplaced warns of each field written where the conditions bar it.
func (r ruler) misplaced(rule Rule) {
	if r.f.test(rule.When) != answerYes {
		return
	}
	for _, name := range r.present(rule.Fields) {
		ptr := jsonpointer.Append(r.f.at.ptr, name)
		r.w.add(diag.Newf(ir.SeverityWarning, diag.InvalidLocationKeyword, r.w.locate(ptr),
			"%s field %s is not allowed for %s; lowered as declared", r.f.obj.noun(), name, r.place(rule.When)), ptr)
	}
}

// noun names the object in lower case and without "Object", as a message
// about one of its fields begins.
func (o Object) noun() string { return strings.ToLower(strings.TrimSuffix(o.Name, " Object")) }

// place spells where the object stands as the terms read it: the first term as
// the object writes it, the others after "with". A term the object writes with
// a value among those the term lists is the only kind a rule that holds has.
func (r ruler) place(terms []Term) string {
	parts := make([]string, len(terms))
	for i, term := range terms {
		if term.Written {
			parts[i] = "a " + r.f.obj.noun() + " that writes " + term.Field
			continue
		}
		got, _ := r.f.text(term.Field)
		parts[i] = describeTerm(term.Field, got)
	}
	return strings.Join(parts, " with ")
}
