// Copyright (c) 2026 dexpace.
// Licensed under the MIT License. See LICENSE in the repository root for details.

package specrules

// The constructors the table files are written in. A row is a call chain
// read left to right: the field and its first citation, then what the
// specification adds about it.

// citeFunc builds a specification citation under one section heading.
type citeFunc func(Minor, string) Cite

// sectioned returns a constructor of citations under one heading.
func sectioned(section string) citeFunc {
	return func(minor Minor, sentence string) Cite {
		return Cite{Minor: minor, Section: section, Sentence: sentence}
	}
}

// field returns a field defined at every minor, optional, citing cites.
func field(name string, shape Shape, cites ...Cite) Field {
	return Field{Name: name, Shape: shape, Defined: Always(), Cites: cites}
}

// objectOf returns a field holding one object of kind kind.
func objectOf(name string, kind Kind, cites ...Cite) Field {
	specField := field(name, Nested, cites...)
	specField.Of = kind
	return specField
}

// mapOf returns a field holding a map of objects of kind kind.
func mapOf(name string, kind Kind, cites ...Cite) Field {
	specField := field(name, Map, cites...)
	specField.Of = kind
	return specField
}

// listOf returns a field holding a list of objects of kind kind.
func listOf(name string, kind Kind, cites ...Cite) Field {
	specField := field(name, List, cites...)
	specField.Of = kind
	return specField
}

// during narrows the minors that define the field.
func (f Field) during(minorVersionRange MinorVersionRange) Field {
	f.Defined = minorVersionRange
	return f
}

// required sets the minors at which the field must be present.
func (f Field) required(minorVersionRange MinorVersionRange) Field {
	f.Required = minorVersionRange
	return f
}

// nonEmpty sets the minors whose grammar refuses the empty string.
func (f Field) nonEmpty(minorVersionRange MinorVersionRange, cites ...Cite) Field {
	f.NonEmpty = minorVersionRange
	f.Cites = append(f.Cites, cites...)
	return f
}

// admits lists the values the field admits.
func (f Field) admits(values ...Value) Field {
	f.Values = values
	return f
}

// also adds a shape the field admits from the minors in minorVersionRange.
func (f Field) also(shape Shape, minorVersionRange MinorVersionRange) Field {
	f.Alts = append(f.Alts, Alt{Shape: shape, Span: minorVersionRange})
	return f
}

// formatted sets the syntax of the field's string value, citing cites for
// what it adds to the field's own.
func (f Field) formatted(format Format, cites ...Cite) Field {
	f.Format = format
	f.Cites = append(f.Cites, cites...)
	return f
}

// keyed sets the syntax of the field's map keys.
func (f Field) keyed(format Format, cites ...Cite) Field {
	f.Keys = format
	f.Cites = append(f.Cites, cites...)
	return f
}

// ownedBy names the package that reports the field's missing-field finding.
func (f Field) ownedBy(pkg string) Field {
	f.Owner = pkg
	return f
}

// decimal marks the field a numeric bound read as the decimal it spells.
func (f Field) decimal() Field {
	f.Decimal = true
	return f
}

// within adds a media type under which the field takes effect at the minors
// in minorVersionRange.
func (f Field) within(mediaType string, minorVersionRange MinorVersionRange, cites ...Cite) Field {
	f.Within = append(f.Within, Within{MediaType: mediaType, Span: minorVersionRange, Cites: cites})
	return f
}

// keyword marks the field a JSON Schema keyword.
func (f Field) keyword() Field {
	f.IsJSONSchemaKeyword = true
	return f
}

// val returns a value every minor admits.
func val(name string) Value { return Value{Name: name, Span: Always()} }

// vals returns the values every minor admits.
func vals(names ...string) []Value {
	out := make([]Value, len(names))
	for i, name := range names {
		out[i] = val(name)
	}
	return out
}

// valFrom returns a value admitted from minor minor.
func valFrom(name string, minor Minor) Value { return Value{Name: name, Span: From(minor)} }

// valWhen returns a value admitted when the terms hold.
func valWhen(name string, minorVersionRange MinorVersionRange, cond ...Term) Value {
	return Value{Name: name, Span: minorVersionRange, When: cond}
}

// term returns the condition that sibling field name holds one of in.
func term(name string, in ...string) Term { return Term{Field: name, In: in} }

// writing returns a term: the object writes name, as a mapping or any value.
func writing(name string) Term { return Term{Field: name, Written: true} }

// pattern returns a family of keys every minor admits.
func pattern(name string, shape Shape, kind Kind, cites ...Cite) Pattern {
	return Pattern{Name: name, Shape: shape, Of: kind, Span: Always(), Cites: cites}
}

// keyed sets the syntax of the pattern's keys.
func (p Pattern) keyed(format Format) Pattern {
	p.Keys = format
	return p
}

// during narrows the minors that admit the pattern.
func (p Pattern) during(minorVersionRange MinorVersionRange) Pattern {
	p.Span = minorVersionRange
	return p
}

// byURI marks a key that may be the URI of the object it names.
func (p Pattern) byURI() Pattern {
	p.ByURI = true
	return p
}

// exclusive returns a rule: at most one of names.
func exclusive(minorVersionRange MinorVersionRange, names []string, cites ...Cite) Rule {
	return Rule{Kind: RuleExclusive, Span: minorVersionRange, Fields: names, Cites: cites}
}

// exactlyOne returns a rule: one of names, and only one.
func exactlyOne(minorVersionRange MinorVersionRange, names []string, cites ...Cite) Rule {
	return Rule{Kind: RuleExactlyOne, Span: minorVersionRange, Fields: names, Cites: cites}
}

// anyOf returns a rule: at least one of names.
func anyOf(minorVersionRange MinorVersionRange, names []string, cites ...Cite) Rule {
	return Rule{Kind: RuleAnyOf, Span: minorVersionRange, Fields: names, Cites: cites}
}

// count returns a rule: field holds at least one entry and at most hi; zero
// is no cap.
func count(minorVersionRange MinorVersionRange, lv Level, name string, hi int, cites ...Cite) Rule {
	return Rule{Kind: RuleCount, Span: minorVersionRange, Level: lv, Field: name, Min: 1, Max: hi, Cites: cites}
}

// requiredWhen returns a rule: name is present when the terms hold.
func requiredWhen(minorVersionRange MinorVersionRange, name string, cond []Term, cites ...Cite) Rule {
	return Rule{Kind: RuleRequiredWhen, Span: minorVersionRange, Field: name, When: cond, Cites: cites}
}

// forbiddenWhen returns a rule: none of names is present when the terms hold.
func forbiddenWhen(minorVersionRange MinorVersionRange, names []string, cond []Term, cites ...Cite) Rule {
	return Rule{Kind: RuleForbiddenWhen, Span: minorVersionRange, Fields: names, When: cond, Cites: cites}
}

// ruleRequiringFieldValue returns a rule: name is value when the terms hold.
func ruleRequiringFieldValue(minorVersionRange MinorVersionRange, name, value string, cond []Term, cites ...Cite) Rule {
	return Rule{Kind: RuleMustBe, Span: minorVersionRange, Field: name, Value: value, When: cond, Cites: cites}
}

// member returns a rule: name's value is among the strings of list.
func member(minorVersionRange MinorVersionRange, lv Level, name, list string, cites ...Cite) Rule {
	return Rule{Kind: RuleMember, Span: minorVersionRange, Level: lv, Field: name, Of: list, Cites: cites}
}

// uniqueNames returns a rule: the items of list have names that differ.
func uniqueNames(minorVersionRange MinorVersionRange, list string, cites ...Cite) Rule {
	return Rule{Kind: RuleUnique, Span: minorVersionRange, Field: list, Key: "name", Cites: cites}
}

// distinct returns a rule: the items of list differ.
func distinct(minorVersionRange MinorVersionRange, list string, cites ...Cite) Rule {
	return Rule{Kind: RuleUnique, Span: minorVersionRange, Field: list, Cites: cites}
}

// syntax returns a rule: name, when written, has the format when the terms hold.
func syntax(minorVersionRange MinorVersionRange, name string, format Format, cond []Term, cites ...Cite) Rule {
	return Rule{Kind: RuleSyntax, Span: minorVersionRange, Field: name, Format: format, When: cond, Cites: cites}
}

// inapplicable returns a rule: name has no effect when the terms hold, the
// specification applying it only where scope says.
func inapplicable(minorVersionRange MinorVersionRange, name string, cond []Term, scope string, cites ...Cite) Rule {
	return Rule{Kind: RuleInapplicable, Span: minorVersionRange, Level: Should, Field: name, When: cond, Scope: scope, Cites: cites}
}

// misplaced returns a rule: none of names is written when the terms hold, and
// one that is lowers as declared, so it is warned of.
func misplaced(minorVersionRange MinorVersionRange, names []string, cond []Term, cites ...Cite) Rule {
	return Rule{Kind: RuleMisplaced, Span: minorVersionRange, Level: Should, Fields: names, When: cond, Cites: cites}
}

// reserved returns a rule: name, when the terms hold, names none of names in
// any case, as HTTP compares field names; a string field by its value, a map
// field by each of its keys.
func reserved(minorVersionRange MinorVersionRange, name string, cond []Term, names []string, cites ...Cite) Rule {
	return Rule{Kind: RuleReserved, Span: minorVersionRange, Level: Should, Field: name, When: cond, Names: names, Cites: cites}
}

// code returns a rule written in Go, reported by owner when it is not empty.
func code(minorVersionRange MinorVersionRange, name, owner string, cites ...Cite) Rule {
	return Rule{Kind: RuleCode, Span: minorVersionRange, Name: name, Owner: owner, Cites: cites}
}

// softened grades rules down to SHOULD: they rest on a sentence's wording by
// analogy, not on a sentence of their own, so a finding is a warning.
func softened(rules []Rule) []Rule {
	for i := range rules {
		rules[i].Level = Should
	}
	return rules
}

// owned marks a rule another package already reports.
func (r Rule) owned(pkg string) Rule {
	r.Owner = pkg
	return r
}

// fields lists names.
func fields(names ...string) []string { return names }

// when lists terms.
func when(terms ...Term) []Term { return terms }

// The packages that report a rule the table also states.
const (
	ownerOperation  = "operation"
	ownerLoad       = "load"
	ownerAuth       = "auth"
	ownerSchema     = "schema"
	ownerAnnotation = "annotation"
)

// contentTypeDefault returns the value an Encoding Object's contentType takes
// where the object leaves it unwritten, for a value of case defaultCase, at the
// minors minorVersionRange holds.
func contentTypeDefault(defaultCase DefaultCase, value string, minorVersionRange MinorVersionRange, cites ...Cite) Default {
	return Default{Field: "contentType", Value: value, Cites: cites, Span: minorVersionRange, Case: defaultCase}
}
